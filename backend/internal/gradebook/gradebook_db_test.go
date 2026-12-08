package gradebook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// school is a throwaway institution with a term covering November 2026 and one
// grade of two sections. A teacher is assigned Mathematics in section A; a
// second teacher teaches nothing. Section A has three students, B one, and a
// parent is the first student's guardian.
type school struct {
	institutionID int32
	termID        int32
	gradeID       int32
	sectionA      int64
	sectionB      int64
	mathID        int32
	englishID     int32
	adminID       int64
	teacherID     int64
	otherTeacher  int64
	parentUserID  int64
	studentIDs    []int64 // section A
	studentUserID int64   // the first student's account
	studentB      int64
}

func (s school) admin() Actor {
	return Actor{InstitutionID: s.institutionID, UserID: s.adminID, Role: "admin", Permissions: role.DefaultPermissionsFor("admin")}
}

func (s school) teacher() Actor {
	return Actor{InstitutionID: s.institutionID, UserID: s.teacherID, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}
}

// openTestDB needs TEST_DATABASE_URL pointing at a disposable database, which
// is migrated first; without it the test is skipped.
func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	goose.SetBaseFS(schema.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

// newSchool creates a school that is deleted, with everything in it, afterwards.
func newSchool(t *testing.T, pool *pgxpool.Pool) school {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("t%d", time.Now().UnixNano())
	var s school
	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}

	scan("institution", &s.institutionID, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test")
	t.Cleanup(func() {
		// Assessments and results name their author with ON DELETE RESTRICT, so they go first
		if _, err := pool.Exec(context.Background(), "DELETE FROM assessments WHERE institution_id = $1", s.institutionID); err != nil {
			t.Errorf("cleanup assessments: %v", err)
		}
		if _, err := pool.Exec(context.Background(), "DELETE FROM institutions WHERE id = $1", s.institutionID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})

	user := func(role, name string) int64 {
		var id int64
		scan(role, &id, `INSERT INTO users (institution_id, full_name, email, role) VALUES ($1, $2, $3, $4) RETURNING id`,
			s.institutionID, name, fmt.Sprintf("%s.%s@%s.test", strings.ToLower(strings.ReplaceAll(name, " ", ".")), role, tag), role)
		return id
	}
	s.adminID = user("admin", "Test Admin")
	s.teacherID = user("teacher", "Maths Teacher")
	s.otherTeacher = user("teacher", "Other Teacher")
	s.parentUserID = user("parent", "Asha Parent")

	scan("term", &s.termID, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Test Year', 'TY', '2026-06-01', '2027-05-31', TRUE) RETURNING id`, s.institutionID)
	scan("grade", &s.gradeID, `INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 1', 'G1') RETURNING id`, s.institutionID)
	section := func(name string) int64 {
		var id int64
		scan("section", &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			s.institutionID, s.termID, s.gradeID, "Grade 1 - "+name, name)
		return id
	}
	s.sectionA, s.sectionB = section("A"), section("B")
	scan("math", &s.mathID, `INSERT INTO courses (institution_id, name, code, credits) VALUES ($1, 'Mathematics', 'MATH', 2) RETURNING id`, s.institutionID)
	scan("english", &s.englishID, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'English', 'ENG') RETURNING id`, s.institutionID)
	exec("assignment", `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.institutionID, s.termID, s.mathID, s.sectionA, s.teacherID)

	student := func(i int, name string, sectionID int64) (int64, int64) {
		userID := user("student", name)
		var id int64
		scan("student", &id, `
			INSERT INTO students (institution_id, user_id, admission_number, roll_number, grade_id, section_id)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			s.institutionID, userID, fmt.Sprintf("ADM-%d", i), fmt.Sprint(i), s.gradeID, sectionID)
		return id, userID
	}
	for i, name := range []string{"Asha Iyer", "Ben Ortiz", "Chen Wu"} {
		id, userID := student(i+1, name, s.sectionA)
		if i == 0 {
			s.studentUserID = userID
		}
		s.studentIDs = append(s.studentIDs, id)
	}
	s.studentB, _ = student(4, "Dev Rao", s.sectionB)

	var guardianID int64
	scan("guardian", &guardianID, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '1') RETURNING id`, s.institutionID, s.parentUserID)
	exec("guardian link", `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, s.studentIDs[0], guardianID)
	return s
}

var nov16 = time.Date(2026, time.November, 16, 0, 0, 0, 0, time.UTC)

func (s school) assessment(sectionID *int64, courseID int32, title string, total, weight float64) CreateAssessmentRequest {
	return CreateAssessmentRequest{
		AcademicTermID: s.termID, GradeID: s.gradeID, SectionID: sectionID, CourseID: courseID,
		AssessmentDetails: AssessmentDetails{
			Title: title, AssessmentType: TypeExam, TotalMarks: total, PassingMarks: total * 0.4,
			WeightPercentage: weight, AssessmentDate: nov16.Format(dateLayout),
		},
	}
}

func create(t *testing.T, svc *Service, actor Actor, req CreateAssessmentRequest) *RosterResponse {
	t.Helper()
	roster, err := svc.CreateAssessment(context.Background(), actor, req, nov16)
	if err != nil {
		t.Fatalf("create %s: %v", req.Title, err)
	}
	return roster
}

func save(t *testing.T, svc *Service, actor Actor, assessmentID int64, marks map[int64]*float64) *SaveMarksResponse {
	t.Helper()
	req := SaveMarksRequest{AssessmentID: assessmentID}
	for id, m := range marks {
		req.Marks = append(req.Marks, MarkEntryItem{StudentID: id, MarksObtained: m, IsAbsent: m == nil})
	}
	resp, err := svc.SaveMarks(context.Background(), actor, req)
	if err != nil {
		t.Fatalf("save marks: %v", err)
	}
	return resp
}

// publish releases an assessment's results through the service, which needs
// every student on it to have a result.
func publish(t *testing.T, svc *Service, actor Actor, assessmentID int64) {
	t.Helper()
	if _, err := svc.PublishAssessmentResults(context.Background(), actor, assessmentID); err != nil {
		t.Fatalf("publish %d: %v", assessmentID, err)
	}
}

// release marks an assessment's results released at a given time, straight in
// the database, for fixtures that leave some students without a result.
func release(t *testing.T, pool *pgxpool.Pool, assessmentID int64, at time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), "UPDATE assessments SET status = 'completed', results_released_at = $2 WHERE id = $1", assessmentID, at); err != nil {
		t.Fatalf("release %d: %v", assessmentID, err)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func countResults(t *testing.T, pool *pgxpool.Pool, assessmentID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT COUNT(*) FROM assessment_results WHERE assessment_id = $1", assessmentID).Scan(&n); err != nil {
		t.Fatalf("count results: %v", err)
	}
	return n
}

func TestSaveMarksUpsert(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]

	created := create(t, svc, s.teacher(), s.assessment(&s.sectionA, s.mathID, "Unit Test", 50, 100))
	id := created.Assessment.ID
	if len(created.Students) != 3 || created.Metrics.Pending != 3 || created.Metrics.Average != nil {
		t.Fatalf("fresh gradebook: %+v", created)
	}

	resp := save(t, svc, s.teacher(), id, map[int64]*float64{a: new(46.0), b: new(31.0), c: new(12.5)})
	m := resp.Roster.Metrics
	if resp.Saved != 3 || m.Graded != 3 || *m.Average != 59.7 || *m.Highest != 92 || *m.Lowest != 25 || *m.PassingRate != 66.7 {
		t.Errorf("metrics after first save: %+v", m)
	}

	// Re-grading updates in place: still one result per student
	resp = save(t, svc, s.admin(), id, map[int64]*float64{b: new(41.0), c: nil})
	if n := countResults(t, pool, id); n != 3 {
		t.Errorf("got %d results after regrade, want 3", n)
	}
	for _, st := range resp.Roster.Students {
		switch st.StudentID {
		case b:
			if *st.MarksObtained != 41 || st.Grade != "A" || st.GradedByName == nil || *st.GradedByName != "Test Admin" {
				t.Errorf("regraded student: %+v", st)
			}
		case c:
			if !st.IsAbsent || st.MarksObtained != nil || st.Grade != GradeAbsent || st.Passed == nil || *st.Passed {
				t.Errorf("absent student: %+v", st)
			}
		case a:
			if *st.MarksObtained != 46 || st.Grade != "A+" {
				t.Errorf("untouched student: %+v", st)
			}
		}
	}
	if m := resp.Roster.Metrics; m.Graded != 2 || m.Absent != 1 || m.Pending != 0 {
		t.Errorf("metrics after regrade: %+v", m)
	}

	// Marks over the total, or a student off the roster, roll the whole batch back
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: id, Marks: []MarkEntryItem{
		{StudentID: a, MarksObtained: new(10.0)}, {StudentID: b, MarksObtained: new(51.0)},
	}}); !errors.Is(err, ErrMarksOutOfRange) {
		t.Errorf("marks over total: got %v", err)
	}
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: id, Marks: []MarkEntryItem{
		{StudentID: a, MarksObtained: new(10.0)}, {StudentID: s.studentB, MarksObtained: new(20.0)},
	}}); !errors.Is(err, ErrStudentNotOnRoster) {
		t.Errorf("student of another section: got %v", err)
	}
	roster, err := svc.GetRoster(ctx, s.admin(), id)
	if err != nil {
		t.Fatalf("roster: %v", err)
	}
	if *roster.Students[0].MarksObtained != 46 {
		t.Errorf("partial batch was saved: %+v", roster.Students[0])
	}

	// The database refuses marks over the total even when the service is bypassed
	if _, err := pool.Exec(ctx, "UPDATE assessment_results SET marks_obtained = 50.5 WHERE assessment_id = $1 AND student_id = $2", id, a); !isCheckViolation(err) {
		t.Errorf("trigger let marks over the total through: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE assessments SET total_marks = 40 WHERE id = $1", id); !isCheckViolation(err) {
		t.Errorf("trigger let the total drop below recorded marks: %v", err)
	}

	// Clearing a result deletes its row rather than leaving an empty one
	resp, err = svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: id, Marks: []MarkEntryItem{{StudentID: a}}})
	if err != nil {
		t.Fatalf("clear marks: %v", err)
	}
	if n := countResults(t, pool, id); n != 2 {
		t.Errorf("got %d results after clearing one, want 2", n)
	}
	if m := resp.Roster.Metrics; m.Graded != 1 || m.Absent != 1 || m.Pending != 1 {
		t.Errorf("metrics after clearing: %+v", m)
	}
	for _, st := range resp.Roster.Students {
		if st.StudentID == a && (st.ResultID != nil || st.MarksObtained != nil || st.Grade != "") {
			t.Errorf("cleared student: %+v", st)
		}
	}

	list, err := svc.ListAssessments(ctx, s.admin(), nil, &s.sectionA, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Assessments) != 1 || list.Assessments[0].GradedCount != 2 || list.Assessments[0].StudentCount != 3 || list.Term.ID != s.termID {
		t.Errorf("list: %+v", list)
	}
}

func TestAssessmentLifecycle(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b := s.studentIDs[0], s.studentIDs[1]

	created := create(t, svc, s.teacher(), s.assessment(&s.sectionA, s.mathID, "Unit Test", 50, 100))
	id := created.Assessment.ID
	save(t, svc, s.teacher(), id, map[int64]*float64{a: new(45.0), b: new(30.0)})

	details := func(title string, total float64, date time.Time) AssessmentDetails {
		return AssessmentDetails{Title: title, AssessmentType: TypeQuiz, TotalMarks: total, PassingMarks: 20, WeightPercentage: 25, AssessmentDate: date.Format(dateLayout)}
	}
	// The total cannot drop below a recorded mark, nor the date leave the term
	if _, err := svc.UpdateAssessment(ctx, s.teacher(), id, details("Unit Test", 40, nov16), nov16); !errors.Is(err, ErrMarksOutOfRange) {
		t.Errorf("total below recorded marks: got %v", err)
	}
	may1 := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)
	if _, err := svc.UpdateAssessment(ctx, s.teacher(), id, details("Unit Test", 50, may1), may1); !errors.Is(err, ErrDateOutsideTerm) {
		t.Errorf("date outside term: got %v", err)
	}
	// Raising the total re-derives the grades: 45/50 A+ becomes 45/100 F
	nov20 := time.Date(2026, time.November, 20, 0, 0, 0, 0, time.UTC)
	roster, err := svc.UpdateAssessment(ctx, s.teacher(), id, details("Unit Test 1", 100, nov20), nov20)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if as := roster.Assessment; as.Title != "Unit Test 1" || as.TotalMarks != 100 || as.WeightPercentage != 25 || as.AssessmentType != TypeQuiz || as.AssessmentDate != "2026-11-20" {
		t.Errorf("updated assessment: %+v", as)
	}
	for _, st := range roster.Students {
		if st.StudentID == a && (st.Grade != "F" || *st.Passed != true) {
			t.Errorf("regraded student: %+v", st)
		}
	}

	// Results reach the report card only once released: not while published
	// and being graded, nor as a draft
	student := Actor{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")}
	if card, err := svc.GetReportCard(ctx, student, nil, nil); err != nil || len(card.Subjects) != 0 {
		t.Errorf("unreleased results on report card: %v %+v", err, card)
	}
	// Nor can they be released before every student has a result
	if _, err := svc.PublishAssessmentResults(ctx, s.teacher(), id); !errors.Is(err, ErrResultsIncomplete) || !strings.Contains(err.Error(), "1 student has nothing recorded") {
		t.Errorf("publish with a student ungraded: got %v", err)
	}
	if _, err := svc.UpdateAssessmentStatus(ctx, s.teacher(), id, StatusCompleted); !errors.Is(err, ErrResultsIncomplete) {
		t.Errorf("complete with a student ungraded: got %v", err)
	}
	if roster, err := svc.GetRoster(ctx, s.admin(), id); err != nil || roster.Assessment.Status != StatusPublished {
		t.Errorf("refused release changed the status: %v %+v", err, roster)
	}
	save(t, svc, s.teacher(), id, map[int64]*float64{s.studentIDs[2]: nil})
	released, err := svc.PublishAssessmentResults(ctx, s.teacher(), id)
	if err != nil || released.Assessment.Status != StatusCompleted {
		t.Fatalf("publish results: %v", err)
	}
	var releasedAt time.Time
	if err := pool.QueryRow(ctx, "SELECT results_released_at FROM assessments WHERE id = $1", id).Scan(&releasedAt); err != nil {
		t.Fatalf("released at: %v", err)
	}
	if card, err := svc.GetReportCard(ctx, student, nil, nil); err != nil || len(card.Subjects) != 1 {
		t.Errorf("released results not on report card: %v %+v", err, card)
	}
	// Publishing again keeps the date they were released
	publish(t, svc, s.teacher(), id)
	var again time.Time
	if err := pool.QueryRow(ctx, "SELECT results_released_at FROM assessments WHERE id = $1", id).Scan(&again); err != nil || !again.Equal(releasedAt) {
		t.Errorf("republished: released at %v, then %v (%v)", releasedAt, again, err)
	}
	// Withdrawn, or moved to draft, they are off it again
	for _, status := range []string{StatusPublished, StatusDraft} {
		if _, err := svc.UpdateAssessmentStatus(ctx, s.teacher(), id, status); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
		if card, err := svc.GetReportCard(ctx, student, nil, nil); err != nil || len(card.Subjects) != 0 {
			t.Errorf("%s results on report card: %v %+v", status, err, card)
		}
	}
	var cleared *time.Time
	if err := pool.QueryRow(ctx, "SELECT results_released_at FROM assessments WHERE id = $1", id).Scan(&cleared); err != nil || cleared != nil {
		t.Errorf("withdrawn results still dated %v (%v)", cleared, err)
	}

	// Its section cannot be deleted from under it
	if _, err := pool.Exec(ctx, "DELETE FROM classes WHERE id = $1", s.sectionA); err == nil || !strings.Contains(err.Error(), "assessments_section_id_fkey") {
		t.Errorf("section with assessments deleted: %v", err)
	}

	// Nor can the assessment be deleted while it has results; cleared, it can
	if err := svc.DeleteAssessment(ctx, s.teacher(), id); !errors.Is(err, ErrAssessmentHasResults) {
		t.Errorf("delete with results: got %v", err)
	}
	if _, err := svc.SaveMarks(ctx, s.teacher(), SaveMarksRequest{AssessmentID: id, Marks: []MarkEntryItem{{StudentID: a}, {StudentID: b}, {StudentID: s.studentIDs[2]}}}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	// With nothing recorded there is nothing to release
	if _, err := svc.PublishAssessmentResults(ctx, s.teacher(), id); !errors.Is(err, ErrResultsIncomplete) {
		t.Errorf("publish with no results: got %v", err)
	}
	if err := svc.DeleteAssessment(ctx, s.teacher(), id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.GetRoster(ctx, s.admin(), id); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("deleted assessment: got %v", err)
	}
	if err := svc.DeleteAssessment(ctx, s.admin(), id); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("delete twice: got %v", err)
	}
}

func TestTeacherScope(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	other := Actor{InstitutionID: s.institutionID, UserID: s.otherTeacher, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}

	// Only the course and section taught
	if _, err := svc.CreateAssessment(ctx, s.teacher(), s.assessment(&s.sectionA, s.englishID, "Essay", 20, 100), nov16); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("untaught course: got %v", err)
	}
	if _, err := svc.CreateAssessment(ctx, s.teacher(), s.assessment(&s.sectionB, s.mathID, "Quiz", 20, 100), nov16); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("untaught section: got %v", err)
	}
	if _, err := svc.CreateAssessment(ctx, other, s.assessment(nil, s.mathID, "Grade Test", 20, 100), nov16); !errors.Is(err, ErrGradeWideNotAllowed) {
		t.Errorf("grade-wide by a teacher of none of it: got %v", err)
	}
	// Teaching section A alone does not let a teacher set a test for section B too
	if _, err := svc.CreateAssessment(ctx, s.teacher(), s.assessment(nil, s.mathID, "Grade Test", 20, 100), nov16); !errors.Is(err, ErrGradeWideNotAllowed) {
		t.Errorf("grade-wide by a teacher of one section: got %v", err)
	}
	// Bad references and dates
	if _, err := svc.CreateAssessment(ctx, s.admin(), s.assessment(&s.sectionA, s.mathID, "Too Early", 20, 100), time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ErrDateOutsideTerm) {
		t.Errorf("date before term: got %v", err)
	}
	wrongGrade := s.assessment(&s.sectionA, s.mathID, "Mismatch", 20, 100)
	wrongGrade.GradeID = s.gradeID + 100000
	if _, err := svc.CreateAssessment(ctx, s.admin(), wrongGrade, nov16); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("unknown grade: got %v", err)
	}

	// A grade-wide assessment set by an administrator: the teacher grades only
	// the section they teach, and cannot change or delete it
	gradeWide := create(t, svc, s.admin(), s.assessment(nil, s.mathID, "Grade Test", 20, 100))
	teacherRoster, err := svc.GetRoster(ctx, s.teacher(), gradeWide.Assessment.ID)
	if err != nil || len(teacherRoster.Students) != 3 {
		t.Errorf("teacher's grade-wide roster: %v, want section A's 3 students", err)
	}
	if _, err := svc.UpdateAssessmentStatus(ctx, s.teacher(), gradeWide.Assessment.ID, StatusDraft); !errors.Is(err, ErrGradeWideNotAllowed) {
		t.Errorf("teacher changing a grade-wide assessment: got %v", err)
	}
	if _, err := svc.PublishAssessmentResults(ctx, s.teacher(), gradeWide.Assessment.ID); !errors.Is(err, ErrGradeWideNotAllowed) {
		t.Errorf("teacher publishing a grade-wide assessment's results: got %v", err)
	}
	// Publishing it, the administrator is told which sections are not yet marked
	save(t, svc, s.admin(), gradeWide.Assessment.ID, map[int64]*float64{s.studentIDs[0]: new(15.0), s.studentIDs[1]: nil})
	_, err = svc.PublishAssessmentResults(ctx, s.admin(), gradeWide.Assessment.ID)
	if !errors.Is(err, ErrResultsIncomplete) ||
		!strings.Contains(err.Error(), "a grade-wide assessment needs every section of the grade marked, and 2 students have nothing recorded (Grade 1 - A: 1, Grade 1 - B: 1)") {
		t.Errorf("grade-wide publish with sections unmarked: got %v", err)
	}
	save(t, svc, s.admin(), gradeWide.Assessment.ID, map[int64]*float64{s.studentIDs[2]: new(12.0), s.studentB: nil})
	publish(t, svc, s.admin(), gradeWide.Assessment.ID)
	if err := svc.DeleteAssessment(ctx, s.teacher(), gradeWide.Assessment.ID); !errors.Is(err, ErrGradeWideNotAllowed) {
		t.Errorf("teacher deleting a grade-wide assessment: got %v", err)
	}
	if _, err := svc.SaveMarks(ctx, s.teacher(), SaveMarksRequest{AssessmentID: gradeWide.Assessment.ID, Marks: []MarkEntryItem{
		{StudentID: s.studentB, MarksObtained: new(10.0)},
	}}); !errors.Is(err, ErrStudentNotOnRoster) {
		t.Errorf("teacher grading another section: got %v", err)
	}
	adminRoster, err := svc.GetRoster(ctx, s.admin(), gradeWide.Assessment.ID)
	if err != nil {
		t.Fatalf("admin roster: %v", err)
	}
	if len(adminRoster.Students) != 4 {
		t.Errorf("admin's grade-wide roster has %d students, want 4", len(adminRoster.Students))
	}

	// The other teacher cannot see or grade it, and sees no classes to assess
	english := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.englishID, "Essay", 20, 100))
	if _, err := svc.GetRoster(ctx, other, english.Assessment.ID); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("other teacher roster: got %v", err)
	}
	list, err := svc.ListAssessments(ctx, s.teacher(), nil, nil, nil)
	if err != nil {
		t.Fatalf("teacher list: %v", err)
	}
	if len(list.Assessments) != 1 || list.Assessments[0].ID != gradeWide.Assessment.ID {
		t.Errorf("teacher sees %+v, want only the grade-wide mathematics test", list.Assessments)
	}
	// Filtering by section B keeps the grade-wide assessment and drops section A's
	if list, err := svc.ListAssessments(ctx, s.admin(), nil, &s.sectionB, nil); err != nil || len(list.Assessments) != 1 {
		t.Errorf("section B list: %v %+v", err, list)
	}

	classes, err := svc.ListClasses(ctx, s.teacher(), nil)
	if err != nil {
		t.Fatalf("classes: %v", err)
	}
	if len(classes.Sections) != 1 || classes.Sections[0].SectionID != s.sectionA || len(classes.Sections[0].Courses) != 1 || classes.Sections[0].Courses[0].ID != s.mathID {
		t.Errorf("teacher classes: %+v", classes.Sections)
	}
	if none, err := svc.ListClasses(ctx, other, nil); err != nil || len(none.Sections) != 0 {
		t.Errorf("other teacher classes: %v %+v", err, none)
	}
	// A class teacher gets their section, to look its students up, though they
	// teach no course there to assess
	if _, err := pool.Exec(ctx, "UPDATE classes SET teacher_id = $1 WHERE id = $2", s.otherTeacher, s.sectionB); err != nil {
		t.Fatalf("set class teacher: %v", err)
	}
	if homeroom, err := svc.ListClasses(ctx, other, nil); err != nil || len(homeroom.Sections) != 1 || homeroom.Sections[0].SectionID != s.sectionB ||
		homeroom.Sections[0].Courses == nil || len(homeroom.Sections[0].Courses) != 0 {
		t.Errorf("class teacher's classes: %v %+v", err, homeroom)
	}
	// Teaching mathematics in their own section too, they get just that course there
	if _, err := pool.Exec(ctx, `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.institutionID, s.termID, s.mathID, s.sectionB, s.otherTeacher); err != nil {
		t.Fatalf("assign class teacher: %v", err)
	}
	if homeroom, err := svc.ListClasses(ctx, other, nil); err != nil || len(homeroom.Sections) != 1 || len(homeroom.Sections[0].Courses) != 1 ||
		homeroom.Sections[0].Courses[0].ID != s.mathID {
		t.Errorf("class teacher teaching in their section: %v %+v", err, homeroom)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM course_assignments WHERE teacher_id = $1", s.otherTeacher); err != nil {
		t.Fatalf("unassign class teacher: %v", err)
	}
	if all, err := svc.ListClasses(ctx, s.admin(), nil); err != nil || len(all.Sections) != 2 || len(all.Sections[0].Courses) != 2 {
		t.Errorf("admin classes: %v %+v", err, all)
	}

	// Once they teach every section of the grade, they may set grade-wide assessments
	if _, err := pool.Exec(ctx, `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.institutionID, s.termID, s.mathID, s.sectionB, s.teacherID); err != nil {
		t.Fatalf("assign section B: %v", err)
	}
	if ownGradeWide := create(t, svc, s.teacher(), s.assessment(nil, s.mathID, "Grade Quiz", 20, 100)); len(ownGradeWide.Students) != 4 {
		t.Errorf("teacher of every section's grade-wide roster has %d students, want 4", len(ownGradeWide.Students))
	}
}

func TestReportCardAndAnalytics(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]

	midterm := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Midterm", 100, 40))
	final := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Final", 100, 60))
	essay := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.englishID, "Essay", 50, 100))
	save(t, svc, s.admin(), midterm.Assessment.ID, map[int64]*float64{a: new(70.0), b: new(90.0), c: new(50.0)})
	save(t, svc, s.admin(), final.Assessment.ID, map[int64]*float64{a: new(90.0), b: new(80.0), c: nil})
	save(t, svc, s.admin(), essay.Assessment.ID, map[int64]*float64{a: new(40.0), b: new(35.0), c: new(30.0)})
	for _, id := range []int64{midterm.Assessment.ID, final.Assessment.ID, essay.Assessment.ID} {
		publish(t, svc, s.admin(), id)
	}
	// A quiz still being graded counts nowhere: not for the student, not for the rank
	quiz := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Quiz", 10, 100))
	save(t, svc, s.admin(), quiz.Assessment.ID, map[int64]*float64{a: new(0.0), b: new(10.0), c: new(10.0)})

	// A student sees their own report card, with no student_id needed
	student := Actor{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")}
	card, err := svc.GetReportCard(ctx, student, nil, nil)
	if err != nil {
		t.Fatalf("report card: %v", err)
	}
	// Overall percentages weigh each subject by its credits: Asha (80 + 2×82) / 3 = 81.3%,
	// Ben (70 + 2×84) / 3 = 79.3%, Chen (60 + 2×20) / 3 = 33.3%. On raw marks Ben's
	// 205/250 would have beaten Asha's 200/250.
	if card.StudentID != a || card.TotalMarks != 200 || card.MaxMarks != 250 || card.Percentage != 81.3 || card.OverallGrade != "A" ||
		card.ClassRank != 1 || card.TotalCohort != 3 || card.TermID == nil || *card.TermID != s.termID || len(card.Subjects) != 2 {
		t.Fatalf("report card: %+v", card)
	}
	// English 80% (A, 3.7 × 1 credit); Mathematics weighted 0.4×70 + 0.6×90 = 82% (A, 3.7 × 2 credits)
	eng, math := card.Subjects[0], card.Subjects[1]
	if eng.CourseName != "English" || eng.Percentage != 80 || math.Percentage != 82 || math.Grade != "A" || card.GPA != 3.7 {
		t.Errorf("subjects: %+v %+v gpa %v", eng, math, card.GPA)
	}

	// Analytics build on the same standings, measured against the bands alone
	perf, err := svc.GetPerformanceAnalytics(ctx, student, nil, nil)
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if perf.OverallAverage != 81.3 || len(perf.SubjectInsights) != 2 || perf.TargetMilestone != "8.0 pts to Mastery Band in Mathematics" {
		t.Errorf("analytics: %+v", perf)
	}
	if len(perf.ProgressionTrend) != 1 || perf.ProgressionTrend[0].Label != "Nov 2026" || perf.ProgressionTrend[0].Term != "Test Year" ||
		perf.GrowthVelocity != 0 || perf.GrowthMonths != 0 {
		t.Errorf("progression: %+v", perf.ProgressionTrend)
	}

	// A parent sees their child's, and only their child's
	parent := Actor{InstitutionID: s.institutionID, UserID: s.parentUserID, Role: "parent", Permissions: role.DefaultPermissionsFor("parent")}
	if card, err := svc.GetReportCard(ctx, parent, nil, nil); err != nil || card.StudentID != a || len(card.Wards) != 1 {
		t.Errorf("parent report card: %v %+v", err, card)
	}
	if _, err := svc.GetReportCard(ctx, parent, &b, nil); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("parent asking for another child: got %v", err)
	}
	// A student cannot ask for someone else's: student_id is ignored
	if card, err := svc.GetReportCard(ctx, student, &b, nil); err != nil || card.StudentID != a {
		t.Errorf("student asking for another student: %v %+v", err, card)
	}
	// A second child with nothing published yet still has a report card (empty),
	// analytics and a feed, each naming both children to switch between
	if _, err := pool.Exec(ctx, `
		INSERT INTO student_guardians (student_id, guardian_id)
		SELECT $1, id FROM guardians WHERE user_id = $2`, s.studentB, s.parentUserID); err != nil {
		t.Fatalf("link second child: %v", err)
	}
	if card, err := svc.GetReportCard(ctx, parent, &s.studentB, nil); err != nil || card.StudentID != s.studentB || len(card.Subjects) != 0 ||
		len(card.Wards) != 2 || card.ClassRank != 0 {
		t.Errorf("second child's report card: %v %+v", err, card)
	}
	if perf, err := svc.GetPerformanceAnalytics(ctx, parent, &s.studentB, nil); err != nil || len(perf.Wards) != 2 || len(perf.SubjectInsights) != 0 {
		t.Errorf("second child's analytics: %v %+v", err, perf)
	}
	if feed, err := svc.GetStudentTestFeed(ctx, parent, &s.studentB, nil, nil, ""); err != nil || feed.StudentID != s.studentB || len(feed.Wards) != 2 {
		t.Errorf("second child's feed: %v %+v", err, feed)
	}
	// Faculty must name the student
	if _, err := svc.GetReportCard(ctx, s.admin(), nil, nil); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("faculty without student_id: got %v", err)
	}
	if card, err := svc.GetReportCard(ctx, s.admin(), &b, nil); err != nil || card.ClassRank != 2 || card.Percentage != 79.3 {
		t.Errorf("second student: %v %+v", err, card)
	}

	// A subject teacher sees only their course of a student's: the report card
	// and analytics span every course, so they are the class teacher's alone
	if _, err := svc.GetReportCard(ctx, s.teacher(), &b, nil); !errors.Is(err, ErrClassTeacherOnly) {
		t.Errorf("subject teacher's report card: got %v", err)
	}
	if _, err := svc.GetPerformanceAnalytics(ctx, s.teacher(), &b, nil); !errors.Is(err, ErrClassTeacherOnly) {
		t.Errorf("subject teacher's analytics: got %v", err)
	}
	if _, err := svc.GetReportCard(ctx, s.teacher(), &s.studentB, nil); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("teacher asking for another section's student: got %v", err)
	}
	other := Actor{InstitutionID: s.institutionID, UserID: s.otherTeacher, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}
	if _, err := svc.GetPerformanceAnalytics(ctx, other, &a, nil); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("teacher of nothing asking for analytics: got %v", err)
	}
	// A class teacher sees every course of their section's students, without
	// teaching any of them
	if _, err := pool.Exec(ctx, "UPDATE classes SET teacher_id = $1 WHERE id = $2", s.otherTeacher, s.sectionA); err != nil {
		t.Fatalf("set class teacher: %v", err)
	}
	if card, err := svc.GetReportCard(ctx, other, &a, nil); err != nil || len(card.Subjects) != 2 {
		t.Errorf("class teacher: %v %+v", err, card)
	}
	if _, err := svc.GetPerformanceAnalytics(ctx, other, &a, nil); err != nil {
		t.Errorf("class teacher's analytics: %v", err)
	}

	// The cohort counts every active student of the section, graded or not;
	// the class average is over those with results
	if _, err := pool.Exec(ctx, "UPDATE students SET section_id = $1 WHERE id = $2", s.sectionA, s.studentB); err != nil {
		t.Fatalf("move student: %v", err)
	}
	if card, err := svc.GetReportCard(ctx, student, nil, nil); err != nil || card.ClassRank != 1 || card.TotalCohort != 4 {
		t.Errorf("cohort with an ungraded student: %v %+v", err, card)
	}
}

func TestClassRankFairness(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]

	// A final worth 90% and a quiz worth 10%. Chen is excused the final and
	// aces the quiz: 100% of what he sat, but only a tenth of the term.
	final := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Final", 100, 90))
	quiz := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Quiz", 10, 10))
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: final.Assessment.ID, Marks: []MarkEntryItem{
		{StudentID: a, MarksObtained: new(80.0)}, {StudentID: b, MarksObtained: new(80.0)}, {StudentID: c, IsAbsent: true, IsExcused: true},
	}}); err != nil {
		t.Fatalf("final marks: %v", err)
	}
	save(t, svc, s.admin(), quiz.Assessment.ID, map[int64]*float64{a: new(8.0), b: new(8.0), c: new(10.0)})
	publish(t, svc, s.admin(), final.Assessment.ID)
	publish(t, svc, s.admin(), quiz.Assessment.ID)

	card := func(student int64) *StudentReportCardResponse {
		t.Helper()
		got, err := svc.GetReportCard(ctx, s.admin(), &student, nil)
		if err != nil {
			t.Fatalf("report card %d: %v", student, err)
		}
		return got
	}
	// Chen keeps his own 100% but is not ranked on it, so it cannot top the class
	if got := card(c); got.Percentage != 100 || got.ClassRank != 0 || !got.RankWithheld || got.TotalCohort != 3 {
		t.Errorf("excused student: %+v", got)
	}
	// Asha and Ben, at 80% each, share first place, and know it
	for _, student := range []int64{a, b} {
		if got := card(student); got.Percentage != 80 || got.ClassRank != 1 || !got.RankTied || got.RankWithheld || got.TotalCohort != 3 {
			t.Errorf("tied student %d: %+v", student, got)
		}
	}
	// Regraded below her, Ben is second, and neither is tied
	save(t, svc, s.admin(), final.Assessment.ID, map[int64]*float64{b: new(70.0)})
	if got := card(a); got.ClassRank != 1 || got.RankTied {
		t.Errorf("first after regrade: %+v", got)
	}
	if got := card(b); got.ClassRank != 2 || got.RankTied {
		t.Errorf("second after regrade: %+v", got)
	}
	// Sitting half the weight is enough: excused only the quiz, Chen is ranked
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: final.Assessment.ID, Marks: []MarkEntryItem{{StudentID: c, MarksObtained: new(50.0)}}}); err != nil {
		t.Fatalf("regrade: %v", err)
	}
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: quiz.Assessment.ID, Marks: []MarkEntryItem{{StudentID: c, IsAbsent: true, IsExcused: true}}}); err != nil {
		t.Fatalf("excuse quiz: %v", err)
	}
	if got := card(c); got.Percentage != 50 || got.ClassRank != 3 || got.RankWithheld {
		t.Errorf("student excused a little: %+v", got)
	}
}

func TestInstitutionalReports(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]

	// A second grade, of one section and one student
	var grade2 int32
	var section2, studentX int64
	if err := pool.QueryRow(ctx, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 2', 'G2', 2) RETURNING id`, s.institutionID).Scan(&grade2); err != nil {
		t.Fatalf("grade 2: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
		VALUES ($1, $2, $3, 'Grade 2 - A', 'A') RETURNING id`, s.institutionID, s.termID, grade2).Scan(&section2); err != nil {
		t.Fatalf("grade 2 section: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		WITH u AS (INSERT INTO users (institution_id, full_name, email, role) VALUES ($1, 'Xia Lin', $2, 'student') RETURNING id)
		INSERT INTO students (institution_id, user_id, admission_number, roll_number, grade_id, section_id)
		SELECT $1, u.id, 'ADM-9', '9', $3, $4 FROM u RETURNING id`,
		s.institutionID, fmt.Sprintf("xia.%d@test.test", time.Now().UnixNano()), grade2, section2).Scan(&studentX); err != nil {
		t.Fatalf("grade 2 student: %v", err)
	}

	// Mathematics (2 credits) in every section; English (no credits, so 1) in
	// section A, where Chen misses the maths (zero) and is excused the essay
	maths := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Maths A", 100, 100))
	save(t, svc, s.admin(), maths.Assessment.ID, map[int64]*float64{a: new(90.0), b: new(70.0), c: nil})
	essay := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.englishID, "Essay", 50, 100))
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: essay.Assessment.ID, Marks: []MarkEntryItem{
		{StudentID: a, MarksObtained: new(40.0)}, {StudentID: b, MarksObtained: new(25.0)}, {StudentID: c, IsAbsent: true, IsExcused: true},
	}}); err != nil {
		t.Fatalf("essay marks: %v", err)
	}
	mathsB := create(t, svc, s.admin(), s.assessment(&s.sectionB, s.mathID, "Maths B", 100, 100))
	save(t, svc, s.admin(), mathsB.Assessment.ID, map[int64]*float64{s.studentB: new(60.0)})
	reqX := s.assessment(&section2, s.mathID, "Maths G2", 50, 100)
	reqX.GradeID = grade2
	mathsX := create(t, svc, s.admin(), reqX)
	save(t, svc, s.admin(), mathsX.Assessment.ID, map[int64]*float64{studentX: new(45.0)})
	for _, id := range []int64{maths.Assessment.ID, essay.Assessment.ID, mathsB.Assessment.ID, mathsX.Assessment.ID} {
		publish(t, svc, s.admin(), id)
	}
	// Still being graded, so counted nowhere
	quiz := create(t, svc, s.admin(), s.assessment(&s.sectionA, s.mathID, "Pop Quiz", 10, 100))
	save(t, svc, s.admin(), quiz.Assessment.ID, map[int64]*float64{a: new(0.0), b: new(0.0), c: new(0.0)})

	// Each student as their report card has it: Asha (2×90 + 80) / 3 = 86.7 (A,
	// GPA 3.9); Ben (2×70 + 50) / 3 = 63.3 (B, 2.87); Chen 0 (F); Dev 60 (B, 3.0);
	// Xia 90 (A+, 4.0)
	if card, err := svc.GetReportCard(ctx, s.admin(), &a, nil); err != nil || card.Percentage != 86.7 || card.GPA != 3.9 {
		t.Fatalf("Asha's report card: %v %+v", err, card)
	}

	report, err := svc.GetInstitutionalReportCard(ctx, s.admin(), nil)
	if err != nil {
		t.Fatalf("school report: %v", err)
	}
	// (86.7 + 63.3 + 0 + 60 + 90) / 5 = 60; GPA (3.9 + 2.87 + 0 + 3 + 4) / 5 = 2.75; 4 of 5 at 50%+
	if report.TermID == nil || *report.TermID != s.termID || report.TotalStudents != 5 || report.AssessedStudents != 5 ||
		report.OverallAverage != 60 || report.OverallGPA != 2.75 || report.OverallGrade != "B" || report.PassingRate != 80 {
		t.Errorf("school: %+v", report)
	}
	if got := asJSON(t, report.GradeDistribution); got != `{"A":1,"A+":1,"B":2,"B+":0,"C":0,"F":1}` {
		t.Errorf("letter grades: %s", got)
	}
	wantGrades := []GradePerformanceSummary{
		{GradeID: s.gradeID, GradeName: "Grade 1", LevelOrder: 1, StudentCount: 4, AssessedCount: 4, AverageScore: 52.5, GPA: 2.44, PassingRate: 75,
			Sections: []SectionPerformanceSummary{
				{SectionID: s.sectionA, SectionName: "A", ClassName: "Grade 1 - A", StudentCount: 3, AssessedCount: 3, AverageScore: 50},
				{SectionID: s.sectionB, SectionName: "B", ClassName: "Grade 1 - B", StudentCount: 1, AssessedCount: 1, AverageScore: 60},
			}},
		{GradeID: grade2, GradeName: "Grade 2", LevelOrder: 2, StudentCount: 1, AssessedCount: 1, AverageScore: 90, GPA: 4, PassingRate: 100,
			Sections: []SectionPerformanceSummary{
				{SectionID: section2, SectionName: "A", ClassName: "Grade 2 - A", StudentCount: 1, AssessedCount: 1, AverageScore: 90},
			}},
	}
	if got, want := asJSON(t, report.Grades), asJSON(t, wantGrades); got != want {
		t.Errorf("grades:\n%s\nwant\n%s", got, want)
	}
	// English: 80 and 50, both over its 40% pass mark. Mathematics: 90, 70, 0,
	// 60, 90 (mean 62), all but Chen passing; the pop quiz is not counted.
	wantSubjects := []SubjectBenchmarkSummary{
		{CourseID: s.englishID, CourseName: "English", CourseCode: "ENG", Credits: 1, StudentCount: 2, AverageScore: 65, PassingRate: 100, AssessmentCount: 1, HighestScore: 80, LowestScore: 50},
		{CourseID: s.mathID, CourseName: "Mathematics", CourseCode: "MATH", Credits: 2, StudentCount: 5, AverageScore: 62, PassingRate: 80, AssessmentCount: 3, HighestScore: 90, LowestScore: 0},
	}
	if got, want := asJSON(t, report.Subjects), asJSON(t, wantSubjects); got != want {
		t.Errorf("subjects:\n%s\nwant\n%s", got, want)
	}

	analytics, err := svc.GetInstitutionalAnalytics(ctx, s.admin(), nil, nil)
	if err != nil {
		t.Fatalf("school analytics: %v", err)
	}
	if analytics.GradeID != nil || analytics.GradeName != "All grades" || analytics.TotalStudents != 5 || analytics.AssessedStudents != 5 ||
		analytics.OverallAverage != 60 || analytics.ConsistencyRating != "" {
		t.Errorf("analytics: %+v", analytics)
	}
	if got := asJSON(t, analytics.MasteryDistribution); got != `{"Advanced":1,"Developing":2,"Foundational":1,"Mastery":1,"Proficient":0}` {
		t.Errorf("mastery: %s", got)
	}
	if got := asJSON(t, analytics.MasteryPercentages); got != `{"Advanced":20,"Developing":40,"Foundational":20,"Mastery":20,"Proficient":0}` {
		t.Errorf("mastery shares: %s", got)
	}
	if len(analytics.GradeMastery) != 2 || analytics.GradeMastery[0].AverageScore != 52.5 || analytics.GradeMastery[0].AssessedCount != 4 ||
		analytics.GradeMastery[0].MasteryDistribution[BandDeveloping] != 2 || analytics.GradeMastery[1].MasteryDistribution[BandMastery] != 1 {
		t.Errorf("grade mastery: %+v", analytics.GradeMastery)
	}
	// Every result (the excused one aside) weighs the same: (90 + 70 + 0 + 80 + 50 + 60 + 90) / 7
	if want := []ModalityPerformance{{AssessmentType: TypeExam, AssessmentCount: 4, AverageScore: 62.9, HighestScore: 90, LearningStyle: TypeExam.LearningStyle()}}; asJSON(t, analytics.ModalityBreakdown) != asJSON(t, want) {
		t.Errorf("formats: %+v", analytics.ModalityBreakdown)
	}
	// November: Asha 85, Ben 60, Chen 0, Dev 60, Xia 90; the top tenth from 85 towards 90
	if want := []CohortTrendPoint{{Label: "Nov 2026", AverageScore: 59, TopDecileScore: 88, StudentCount: 5}}; asJSON(t, analytics.ProgressionTrend) != asJSON(t, want) {
		t.Errorf("trend: %+v", analytics.ProgressionTrend)
	}
	// One grade alone
	second, err := svc.GetInstitutionalAnalytics(ctx, s.admin(), nil, &grade2)
	if err != nil || second.GradeName != "Grade 2" || second.TotalStudents != 1 || second.AssessedStudents != 1 || second.OverallAverage != 90 ||
		second.MasteryPercentages[BandMastery] != 100 || len(second.GradeMastery) != 1 || len(second.ModalityBreakdown) != 1 ||
		second.ModalityBreakdown[0].AverageScore != 90 || second.ProgressionTrend[0].AverageScore != 90 {
		t.Errorf("grade 2 analytics: %v %+v", err, second)
	}

	// Gradebook oversight only (administrators and staff by default); everyone else is refused
	staff := Actor{InstitutionID: s.institutionID, UserID: s.adminID, Role: "staff", Permissions: role.DefaultPermissionsFor("staff")}
	if _, err := svc.GetInstitutionalReportCard(ctx, staff, nil); err != nil {
		t.Errorf("staff: %v", err)
	}
	for _, actor := range []Actor{
		s.teacher(),
		{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")},
		{InstitutionID: s.institutionID, UserID: s.parentUserID, Role: "parent", Permissions: role.DefaultPermissionsFor("parent")},
	} {
		if _, err := svc.GetInstitutionalReportCard(ctx, actor, nil); !errors.Is(err, ErrAdminOnly) {
			t.Errorf("%s report: got %v", actor.Role, err)
		}
		if _, err := svc.GetInstitutionalAnalytics(ctx, actor, nil, nil); !errors.Is(err, ErrAdminOnly) {
			t.Errorf("%s analytics: got %v", actor.Role, err)
		}
	}

	// Another school sees only its own, and cannot name this school's grade
	other := newSchool(t, pool)
	theirs, err := svc.GetInstitutionalReportCard(ctx, other.admin(), nil)
	if err != nil || theirs.TotalStudents != 4 || theirs.AssessedStudents != 0 || theirs.OverallGrade != "" || len(theirs.Subjects) != 0 ||
		len(theirs.Grades) != 1 || theirs.Grades[0].StudentCount != 4 {
		t.Errorf("other school: %v %+v", err, theirs)
	}
	if _, err := svc.GetInstitutionalAnalytics(ctx, other.admin(), nil, &grade2); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("cross-tenant grade: got %v", err)
	}

	// Over HTTP, the routes are for administrators and staff
	h := NewHandler(svc)
	r := chi.NewRouter()
	r.Use(auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) })))
	r.With(httpx.RequirePermission(rbac.GradebookOversight)).Get("/institutional-overview", h.GetInstitutionalReportCard)
	r.With(httpx.RequirePermission(rbac.GradebookOversight)).Get("/institutional-analytics", h.GetInstitutionalAnalytics)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/institutional-overview", nil, s.institutionID, s.adminID, "admin"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"overall_average":60`) {
		t.Errorf("http school report: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/institutional-analytics", nil, s.institutionID, s.teacherID, "teacher"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("http teacher analytics: got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/institutional-analytics?grade_id=abc", nil, s.institutionID, s.adminID, "admin"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("http bad grade: got %d", rec.Code)
	}
}

func TestPerformanceAnalytics(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]
	t.Cleanup(func() {
		// Attendance names its marker with ON DELETE RESTRICT, so it goes before the school
		if _, err := pool.Exec(context.Background(), "DELETE FROM attendance_records WHERE institution_id = $1", s.institutionID); err != nil {
			t.Errorf("cleanup attendance: %v", err)
		}
	})

	sit := func(course int32, title string, kind AssessmentType, total, weight float64, on time.Time, marks map[int64]*float64) int64 {
		t.Helper()
		req := s.assessment(&s.sectionA, course, title, total, weight)
		req.AssessmentType, req.AssessmentDate = kind, on.Format(dateLayout)
		roster, err := svc.CreateAssessment(ctx, s.admin(), req, on)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		save(t, svc, s.admin(), roster.Assessment.ID, marks)
		release(t, pool, roster.Assessment.ID, on)
		return roster.Assessment.ID
	}
	oct12 := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	// Asha's results; Ben's, higher, must not move any of hers
	sit(s.mathID, "Quiz 1", TypeQuiz, 20, 20, oct12, map[int64]*float64{a: new(12.0), b: new(20.0)})             // 60%
	sit(s.englishID, "Essay 1", TypeAssignment, 50, 50, oct12, map[int64]*float64{a: new(34.0), b: new(50.0)})   // 68%
	sit(s.mathID, "Quiz 2", TypeQuiz, 20, 20, nov16, map[int64]*float64{a: new(16.0), b: new(20.0)})             // 80%
	sit(s.mathID, "Project", TypeProject, 50, 60, nov16, map[int64]*float64{a: new(45.0), b: new(50.0)})         // 90%
	sit(s.englishID, "Essay 2", TypeAssignment, 50, 50, nov16, map[int64]*float64{a: new(36.0), b: nil})         // 72%
	draft := sit(s.mathID, "Draft Quiz", TypeQuiz, 20, 100, nov16, map[int64]*float64{a: new(0.0), b: new(0.0)}) // left out
	if _, err := svc.UpdateAssessmentStatus(ctx, s.admin(), draft, StatusDraft); err != nil {
		t.Fatalf("draft: %v", err)
	}
	unreleased := sit(s.englishID, "Grading Quiz", TypeQuiz, 20, 100, nov16, map[int64]*float64{a: new(0.0), b: new(0.0)}) // left out
	if _, err := svc.UpdateAssessmentStatus(ctx, s.admin(), unreleased, StatusPublished); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	// An excused absence is left out too, though released
	excused := sit(s.mathID, "Missed Test", TypeExam, 50, 100, nov16, nil)
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: excused, Marks: []MarkEntryItem{
		{StudentID: a, IsAbsent: true, IsExcused: true}, {StudentID: b, MarksObtained: new(50.0)},
	}}); err != nil {
		t.Fatalf("excuse: %v", err)
	}
	// So is an earlier term's: the trend follows the term asked for
	var spring int32
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date)
		VALUES ($1, 'Spring', 'SP', '2026-01-01', '2026-05-31') RETURNING id`, s.institutionID).Scan(&spring); err != nil {
		t.Fatalf("spring term: %v", err)
	}
	var springTest int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO assessments (institution_id, academic_term_id, grade_id, course_id, title, assessment_date, status, results_released_at, created_by_user_id)
		VALUES ($1, $2, $3, $4, 'Spring Exam', '2026-03-10', 'completed', '2026-03-12', $5) RETURNING id`,
		s.institutionID, spring, s.gradeID, s.mathID, s.adminID).Scan(&springTest); err != nil {
		t.Fatalf("spring exam: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO assessment_results (institution_id, assessment_id, student_id, marks_obtained, grade)
		VALUES ($1, $2, $3, 100, 'A+')`, s.institutionID, springTest, a); err != nil {
		t.Fatalf("spring result: %v", err)
	}

	// Mathematics is taught first period on Mondays. Asha attends 3 of its 4
	// sessions (late counts), and 1 of 2 homeroom days, which stand in for English.
	var periodID int32
	if err := pool.QueryRow(ctx, `
		INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time)
		VALUES ($1, 'Period 1', 1, '09:00', '09:45') RETURNING id`, s.institutionID).Scan(&periodID); err != nil {
		t.Fatalf("period: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id)
		VALUES ($1, $2, $3, 1, $4, $5, $6)`, s.institutionID, s.termID, s.sectionA, periodID, s.mathID, s.teacherID); err != nil {
		t.Fatalf("slot: %v", err)
	}
	mark := func(student int64, day string, period *int32, status string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			INSERT INTO attendance_records (institution_id, academic_term_id, section_id, student_id, date, period_id, status, marked_by_user_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			s.institutionID, s.termID, s.sectionA, student, day, period, status, s.adminID); err != nil {
			t.Fatalf("attendance %s %s: %v", day, status, err)
		}
	}
	mark(a, "2026-10-12", &periodID, "present")
	mark(a, "2026-10-19", &periodID, "late")
	mark(a, "2026-11-16", &periodID, "absent")
	mark(a, "2026-11-23", &periodID, "present")
	mark(a, "2026-10-13", &periodID, "excused") // a Tuesday, when no course has the period
	mark(a, "2026-10-12", nil, "present")
	mark(a, "2026-10-13", nil, "absent")
	mark(b, "2026-10-12", &periodID, "absent")

	student := Actor{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")}
	perf, err := svc.GetPerformanceAnalytics(ctx, student, nil, nil)
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	// Mathematics (2 credits) 0.2×60 + 0.2×80 + 0.6×90 = 82; English 70: (2×82 + 70) / 3 = 78
	if perf.StudentID != a || perf.OverallAverage != 78 || len(perf.SubjectInsights) != 2 {
		t.Fatalf("analytics: %+v", perf)
	}
	eng, math := perf.SubjectInsights[0], perf.SubjectInsights[1]
	// Mathematics spreads 60, 80, 90 (σ 12.5), the excused test not counted;
	// English, with two results, is too new to rate
	if math.Subject != "Mathematics" || math.Score != 82 || math.MasteryTier != BandAdvanced || math.TargetNextTier != BandMastery ||
		math.PointsToNextTier != 8 || math.ScoreVolatility != 12.5 || math.StabilityLabel != "Fluctuating" || math.AssessmentsCount != 3 ||
		math.AttendanceRate == nil || *math.AttendanceRate != 75 || math.AttendanceBasis != AttendanceSubject {
		t.Errorf("mathematics: %+v", math)
	}
	if eng.Subject != "English" || eng.Score != 70 || eng.MasteryTier != BandProficient || eng.PointsToNextTier != 10 ||
		eng.ScoreVolatility != 0 || eng.StabilityLabel != "Calibrating baseline (2 results)" || eng.AssessmentsCount != 2 ||
		eng.AttendanceRate == nil || *eng.AttendanceRate != 50 || eng.AttendanceBasis != AttendanceDaily {
		t.Errorf("english: %+v", eng)
	}
	// Only Mathematics has enough results to rate
	if perf.ConsistencyScore != 12.5 || perf.ConsistencyRating != "Fluctuating" || perf.TargetMilestone != "8.0 pts to Mastery Band in Mathematics" {
		t.Errorf("consistency %v %q, milestone %q", perf.ConsistencyScore, perf.ConsistencyRating, perf.TargetMilestone)
	}
	// Best format first; assignments and quizzes tie at 70 and go by name
	want := []ModalityPerformance{
		{AssessmentType: TypeProject, AssessmentCount: 1, AverageScore: 90, HighestScore: 90, LearningStyle: "Continuous Builder"},
		{AssessmentType: TypeAssignment, AssessmentCount: 2, AverageScore: 70, HighestScore: 72, LearningStyle: "Steady Practitioner"},
		{AssessmentType: TypeQuiz, AssessmentCount: 2, AverageScore: 70, HighestScore: 80, LearningStyle: "Recall Sprinter"},
	}
	if fmt.Sprint(perf.ModalityBreakdown) != fmt.Sprint(want) || perf.TopModality != TypeProject || perf.TopModalityScore != 90 {
		t.Errorf("formats: %+v, top %s %v", perf.ModalityBreakdown, perf.TopModality, perf.TopModalityScore)
	}
	// October (20×60 + 50×68) / 70 = 65.7; November (20×80 + 60×90 + 50×72) / 130 = 81.5
	wantTrend := []PersonalTrendPoint{
		{Label: "Oct 2026", Term: "Test Year", Score: 65.7, PeakScore: 68},
		{Label: "Nov 2026", Term: "Test Year", Score: 81.5, PeakScore: 90},
	}
	if fmt.Sprint(perf.ProgressionTrend) != fmt.Sprint(wantTrend) || perf.GrowthVelocity != 15.8 || perf.GrowthMonths != 2 {
		t.Errorf("progression: %+v, velocity %v over %d months", perf.ProgressionTrend, perf.GrowthVelocity, perf.GrowthMonths)
	}
	// The spring term has its own trend
	if springPerf, err := svc.GetPerformanceAnalytics(ctx, student, nil, &spring); err != nil || len(springPerf.ProgressionTrend) != 1 ||
		springPerf.ProgressionTrend[0].Label != "Mar 2026" || springPerf.OverallAverage != 100 ||
		springPerf.SubjectInsights[0].TargetNextTier != BandPeak || springPerf.TargetMilestone != "Peak Mastery Achieved (100%) in every subject" {
		t.Errorf("spring analytics: %v %+v", err, springPerf)
	}
	// Faculty naming the student and term get the same, compared as the client sees it
	again, err := svc.GetPerformanceAnalytics(ctx, s.admin(), &a, &s.termID)
	if err != nil {
		t.Fatalf("faculty analytics: %v", err)
	}
	if got, want := asJSON(t, again), asJSON(t, perf); got != want {
		t.Errorf("faculty analytics:\n%s\nwant\n%s", got, want)
	}

	// A student without results or attendance gets empty lists, not nulls
	empty, err := svc.GetPerformanceAnalytics(ctx, s.admin(), &c, nil)
	if err != nil {
		t.Fatalf("empty analytics: %v", err)
	}
	if empty.SubjectInsights == nil || len(empty.SubjectInsights) != 0 || empty.ModalityBreakdown == nil || len(empty.ModalityBreakdown) != 0 ||
		empty.ProgressionTrend == nil || len(empty.ProgressionTrend) != 0 || empty.ConsistencyRating != "" || empty.TopModality != "" || empty.TargetMilestone != "" {
		t.Errorf("empty analytics: %+v", empty)
	}

	// Each person sees only whose analytics they may: a student their own, a
	// parent their child's, a teacher their students'
	if own, err := svc.GetPerformanceAnalytics(ctx, student, &b, nil); err != nil || own.StudentID != a {
		t.Errorf("student asking for another student: %v %+v", err, own)
	}
	parent := Actor{InstitutionID: s.institutionID, UserID: s.parentUserID, Role: "parent", Permissions: role.DefaultPermissionsFor("parent")}
	if _, err := svc.GetPerformanceAnalytics(ctx, parent, &b, nil); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("parent asking for another child: got %v", err)
	}
	if _, err := svc.GetPerformanceAnalytics(ctx, s.teacher(), &s.studentB, nil); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("teacher asking for another section's student: got %v", err)
	}
}

func TestStudentTestFeed(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b := s.studentIDs[0], s.studentIDs[1]
	// Today is 20 November: the 18th is past (pending without a result), 10 December to come
	clock := nowFunc
	nowFunc = func() time.Time { return time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFunc = clock })

	set := func(sectionID *int64, course int32, title string, kind AssessmentType, on time.Time, marks []MarkEntryItem) int64 {
		t.Helper()
		req := s.assessment(sectionID, course, title, 50, 100)
		req.AssessmentType, req.AssessmentDate = kind, on.Format(dateLayout)
		roster, err := svc.CreateAssessment(ctx, s.admin(), req, on)
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		if len(marks) > 0 {
			if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: roster.Assessment.ID, Marks: marks}); err != nil {
				t.Fatalf("marks for %s: %v", title, err)
			}
		}
		return roster.Assessment.ID
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	old := set(&s.sectionA, s.mathID, "Old Quiz", TypeQuiz, day(time.November, 2), []MarkEntryItem{{StudentID: a, MarksObtained: new(15.0)}})
	unit := set(&s.sectionA, s.mathID, "Unit Test", TypeQuiz, nov16, []MarkEntryItem{{StudentID: a, MarksObtained: new(46.0), Remarks: "Excellent"}})
	essay := set(&s.sectionA, s.englishID, "Essay", TypeAssignment, nov16, []MarkEntryItem{{StudentID: a, IsAbsent: true}, {StudentID: b, MarksObtained: new(30.0)}})
	set(nil, s.mathID, "Chapter Test", TypeExam, day(time.November, 18), nil) // the whole grade's
	set(&s.sectionA, s.englishID, "Final", TypeFinal, day(time.December, 10), nil)
	sectionB := set(&s.sectionB, s.mathID, "Section B Quiz", TypeQuiz, nov16, []MarkEntryItem{{StudentID: s.studentB, MarksObtained: new(40.0)}})
	draft := set(&s.sectionA, s.mathID, "Draft Quiz", TypeQuiz, nov16, []MarkEntryItem{{StudentID: a, MarksObtained: new(10.0)}})
	if _, err := svc.UpdateAssessmentStatus(ctx, s.admin(), draft, StatusDraft); err != nil {
		t.Fatalf("draft: %v", err)
	}
	lab := set(&s.sectionA, s.englishID, "Lab Report", TypeAssignment, day(time.November, 12), []MarkEntryItem{{StudentID: a, IsAbsent: true, IsExcused: true}})
	spelling := set(&s.sectionA, s.englishID, "Spelling Quiz", TypeQuiz, day(time.November, 9), []MarkEntryItem{{StudentID: a, MarksObtained: new(40.0)}})
	// Marked, but its results are not yet released
	set(&s.sectionA, s.mathID, "Mock Test", TypeExam, day(time.November, 17), []MarkEntryItem{{StudentID: a, MarksObtained: new(25.0), Remarks: "Check your units"}})

	// Results are new for a day after they are published: the cutoff is 10:00 on
	// the 19th. The old quiz was graded and released on 5 November, long before;
	// the spelling quiz graded then too, but released at noon on the 19th (22
	// hours ago), so it is new: publication, not grading, makes a result new.
	for _, id := range []int64{old, spelling} {
		if _, err := pool.Exec(ctx, "UPDATE assessment_results SET updated_at = '2026-11-05' WHERE assessment_id = $1", id); err != nil {
			t.Fatalf("backdate: %v", err)
		}
	}
	release(t, pool, old, day(time.November, 5))
	release(t, pool, spelling, time.Date(2026, time.November, 19, 12, 0, 0, 0, time.UTC))
	for _, id := range []int64{unit, essay, lab, sectionB} {
		release(t, pool, id, day(time.November, 20))
	}

	titlesOf := func(feed *StudentTestFeedResponse) string {
		var titles []string
		for _, item := range feed.Tests {
			titles = append(titles, item.Title)
		}
		return strings.Join(titles, ", ")
	}
	student := Actor{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")}
	feed, err := svc.GetStudentTestFeed(ctx, student, nil, nil, nil, "")
	if err != nil {
		t.Fatalf("feed: %v", err)
	}
	byTitle := map[string]StudentTestItem{}
	for _, item := range feed.Tests {
		byTitle[item.Title] = item
	}
	// Newest first; no draft, nor section B's quiz
	const everyTest = "Final, Chapter Test, Mock Test, Essay, Unit Test, Lab Report, Spelling Quiz, Old Quiz"
	if got := titlesOf(feed); got != everyTest {
		t.Fatalf("feed: %s", got)
	}
	if feed.Access != AccessFull || feed.StudentID != a || feed.TermID == nil || *feed.TermID != s.termID || feed.TermName != "Test Year" {
		t.Errorf("feed header: %+v", feed)
	}
	// Average of the graded tests' percentages, the unexcused absence scoring
	// zero as on the report card and the excused one left out: (92 + 80 + 30 + 0) / 4.
	// The unreleased mock test counts as pending.
	sum := feed.Summary
	if sum.TotalTests != 8 || sum.GradedTests != 3 || sum.AbsentTests != 1 || sum.ExcusedTests != 1 || sum.PendingTests != 2 ||
		sum.UpcomingTests != 1 || sum.NewThisWeek != 2 || sum.AverageScore == nil || *sum.AverageScore != 50.5 {
		t.Errorf("summary: %+v", sum)
	}

	unitTest := byTitle["Unit Test"]
	if unitTest.EvaluationStatus != StatusGraded || !unitTest.ResultsReleased || !unitTest.IsRecent || unitTest.ResultID == nil ||
		*unitTest.MarksObtained != 46 || *unitTest.Percentage != 92 || !*unitTest.Passed || unitTest.Grade != "A+" || unitTest.Remarks != "Excellent" ||
		unitTest.GradedAt == nil || unitTest.GradedByName == nil || *unitTest.GradedByName != "Test Admin" || unitTest.CourseCode != "MATH" ||
		unitTest.AssessmentDate != "2026-11-16" {
		t.Errorf("released today: %+v", unitTest)
	}
	if q := byTitle["Old Quiz"]; q.EvaluationStatus != StatusGraded || q.IsRecent || *q.Percentage != 30 || *q.Passed || q.Grade != "F" {
		t.Errorf("released weeks ago: %+v", q)
	}
	if q := byTitle["Spelling Quiz"]; q.EvaluationStatus != StatusGraded || !q.IsRecent || *q.Percentage != 80 {
		t.Errorf("released within the day: %+v", q)
	}
	if e := byTitle["Essay"]; e.EvaluationStatus != StatusAbsent || e.IsRecent || !e.IsAbsent || e.IsExcused || e.MarksObtained != nil ||
		e.Percentage != nil || e.Passed == nil || *e.Passed || e.Grade != GradeAbsent {
		t.Errorf("absent: %+v", e)
	}
	if l := byTitle["Lab Report"]; l.EvaluationStatus != StatusExcused || !l.IsAbsent || !l.IsExcused || l.Passed != nil || l.Grade != GradeExcused {
		t.Errorf("excused: %+v", l)
	}
	if c := byTitle["Chapter Test"]; c.EvaluationStatus != StatusPending || c.ResultsReleased || c.ResultID != nil || c.Passed != nil || c.Grade != "" {
		t.Errorf("pending: %+v", c)
	}
	if f := byTitle["Final"]; f.EvaluationStatus != StatusUpcoming || f.ResultID != nil || f.Passed != nil {
		t.Errorf("upcoming: %+v", f)
	}
	// The mock test reads to the student as nothing recorded: no marks, grade,
	// remark or grader, so they cannot tell their paper is marked
	if m := byTitle["Mock Test"]; m.EvaluationStatus != StatusPending || m.ResultsReleased || m.ResultID != nil || m.MarksObtained != nil ||
		m.Percentage != nil || m.Grade != "" || m.Remarks != "" || m.GradedAt != nil || m.GradedByName != nil || m.Passed != nil || m.IsRecent {
		t.Errorf("unreleased, as the student sees it: %+v", m)
	}
	if raw := asJSON(t, byTitle["Mock Test"]); strings.Contains(raw, `"marks_obtained"`) || strings.Contains(raw, "units") {
		t.Errorf("unreleased result leaked: %s", raw)
	}

	// Published just outside the day (midnight on the 19th, 34 hours ago), the
	// old quiz is not new, even with its marks re-saved today: editing marks
	// after publication does not make a result new again
	release(t, pool, old, day(time.November, 19))
	if _, err := svc.SaveMarks(ctx, s.admin(), SaveMarksRequest{AssessmentID: old, Marks: []MarkEntryItem{{StudentID: a, MarksObtained: new(15.0)}}}); err != nil {
		t.Fatalf("re-save old quiz: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE assessment_results SET updated_at = '2026-11-20T09:30:00Z' WHERE assessment_id = $1", old); err != nil {
		t.Fatalf("re-grade today: %v", err)
	}
	if again, err := svc.GetStudentTestFeed(ctx, student, nil, nil, nil, ""); err != nil || again.Summary.NewThisWeek != 2 {
		t.Errorf("re-saved marks: %v %+v", err, again)
	} else {
		for _, item := range again.Tests {
			if item.Title == "Old Quiz" && (item.IsRecent || item.EvaluationStatus != StatusGraded || *item.Percentage != 30) {
				t.Errorf("published 34 hours ago, re-graded today: %+v", item)
			}
		}
	}

	// A status filter narrows the tests but not the summary; a course narrows both
	for filter, want := range map[string]string{
		FeedRecent: "Unit Test, Spelling Quiz", string(StatusGraded): "Unit Test, Spelling Quiz, Old Quiz", string(StatusPending): "Chapter Test, Mock Test",
		string(StatusAbsent): "Essay", string(StatusExcused): "Lab Report", string(StatusUpcoming): "Final",
	} {
		got, err := svc.GetStudentTestFeed(ctx, student, nil, nil, nil, filter)
		if err != nil || titlesOf(got) != want || got.Summary.TotalTests != 8 {
			t.Errorf("%s filter: %v %s", filter, err, titlesOf(got))
		}
	}
	english, err := svc.GetStudentTestFeed(ctx, student, nil, nil, &s.englishID, "")
	// The essay missed (0) and the spelling quiz (80); the excused lab report left out
	if err != nil || len(english.Tests) != 4 || english.Summary.TotalTests != 4 || english.Summary.AverageScore == nil || *english.Summary.AverageScore != 40 {
		t.Errorf("english only: %v %+v", err, english)
	}

	// Each person sees only whose feed they may: a student their own, a parent
	// their child's, a teacher their students'
	if own, err := svc.GetStudentTestFeed(ctx, student, &b, nil, nil, ""); err != nil || own.StudentID != a {
		t.Errorf("student asking for another student: %v %+v", err, own)
	}
	parent := Actor{InstitutionID: s.institutionID, UserID: s.parentUserID, Role: "parent", Permissions: role.DefaultPermissionsFor("parent")}
	child, err := svc.GetStudentTestFeed(ctx, parent, nil, nil, nil, "")
	if err != nil || child.StudentID != a || len(child.Wards) != 1 || titlesOf(child) != everyTest || child.Summary.GradedTests != 3 {
		t.Errorf("parent's child: %v %+v", err, child)
	}
	if _, err := svc.GetStudentTestFeed(ctx, parent, &b, nil, nil, ""); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("parent asking for another child: got %v", err)
	}
	// Faculty see results before they are released, marked as unreleased
	all, err := svc.GetStudentTestFeed(ctx, s.admin(), &a, nil, nil, "")
	// (92 + 80 + 30 + 50 + 0) / 5, the mock test's 50 included
	if err != nil || all.Access != AccessFull || titlesOf(all) != everyTest || all.Summary.GradedTests != 4 || all.Summary.PendingTests != 1 ||
		*all.Summary.AverageScore != 50.4 {
		t.Fatalf("faculty feed: %v %+v", err, all)
	}
	for _, item := range all.Tests {
		// Marked but unpublished: never new, though faculty see it
		if item.Title == "Mock Test" && (item.EvaluationStatus != StatusGraded || item.ResultsReleased || item.IsRecent || *item.MarksObtained != 25 || item.Remarks != "Check your units") {
			t.Errorf("unreleased, as faculty see it: %+v", item)
		}
	}
	// A subject teacher sees only the course they teach the student
	mine, err := svc.GetStudentTestFeed(ctx, s.teacher(), &a, nil, nil, "")
	if err != nil || mine.Access != AccessSubject || titlesOf(mine) != "Chapter Test, Mock Test, Unit Test, Old Quiz" || mine.Summary.TotalTests != 4 {
		t.Errorf("subject teacher's feed: %v %+v", err, mine)
	}
	if maths, err := svc.GetStudentTestFeed(ctx, s.teacher(), &a, nil, &s.mathID, ""); err != nil || len(maths.Tests) != 4 {
		t.Errorf("subject teacher's own course: %v %+v", err, maths)
	}
	if _, err := svc.GetStudentTestFeed(ctx, s.teacher(), &a, nil, &s.englishID, ""); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("subject teacher asking for another course: got %v", err)
	}
	if _, err := svc.GetStudentTestFeed(ctx, s.teacher(), &s.studentB, nil, nil, ""); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("teacher asking for another section's student: got %v", err)
	}
	other := Actor{InstitutionID: s.institutionID, UserID: s.otherTeacher, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}
	if _, err := svc.GetStudentTestFeed(ctx, other, &a, nil, nil, ""); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("teacher of nothing: got %v", err)
	}
	// The class teacher sees every course
	if _, err := pool.Exec(ctx, "UPDATE classes SET teacher_id = $1 WHERE id = $2", s.otherTeacher, s.sectionA); err != nil {
		t.Fatalf("set class teacher: %v", err)
	}
	if homeroom, err := svc.GetStudentTestFeed(ctx, other, &a, nil, nil, ""); err != nil || homeroom.Access != AccessFull || titlesOf(homeroom) != everyTest {
		t.Errorf("class teacher's feed: %v %+v", err, homeroom)
	}
	if _, err := svc.GetStudentTestFeed(ctx, s.admin(), nil, nil, nil, ""); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("faculty without student_id: got %v", err)
	}

	// Without a current term, every term's assessments are shown
	if _, err := pool.Exec(ctx, "UPDATE academic_terms SET is_current = FALSE WHERE id = $1", s.termID); err != nil {
		t.Fatalf("end term: %v", err)
	}
	if every, err := svc.GetStudentTestFeed(ctx, student, nil, nil, nil, ""); err != nil || every.TermID != nil || every.TermName != "All terms" || len(every.Tests) != 8 {
		t.Errorf("every term: %v %+v", err, every)
	}
}

func TestInstitutionIsolation(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	ctx := context.Background()
	north, beacon := newSchool(t, pool), newSchool(t, pool)

	exam := create(t, svc, beacon.admin(), beacon.assessment(&beacon.sectionA, beacon.mathID, "Beacon Exam", 100, 100))
	save(t, svc, beacon.admin(), exam.Assessment.ID, map[int64]*float64{beacon.studentIDs[0]: new(88.0)})

	// North can neither read nor grade Beacon's assessment
	if _, err := svc.GetRoster(ctx, north.admin(), exam.Assessment.ID); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("cross-tenant roster: got %v", err)
	}
	if _, err := svc.SaveMarks(ctx, north.admin(), SaveMarksRequest{AssessmentID: exam.Assessment.ID, Marks: []MarkEntryItem{
		{StudentID: beacon.studentIDs[0], MarksObtained: new(1.0)},
	}}); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("cross-tenant save: got %v", err)
	}
	// Nor list it, nor set assessments on Beacon's term, sections or courses
	if _, err := svc.ListAssessments(ctx, north.admin(), &beacon.termID, nil, nil); !errors.Is(err, ErrTermNotFound) {
		t.Errorf("cross-tenant term list: got %v", err)
	}
	if list, err := svc.ListAssessments(ctx, north.admin(), nil, nil, nil); err != nil || len(list.Assessments) != 0 {
		t.Errorf("north list leaked: %v %+v", err, list)
	}
	if _, err := svc.CreateAssessment(ctx, north.admin(), beacon.assessment(&beacon.sectionA, beacon.mathID, "X", 10, 100), nov16); !errors.Is(err, ErrTermNotFound) {
		t.Errorf("cross-tenant term create: got %v", err)
	}
	crossSection := north.assessment(&beacon.sectionA, north.mathID, "X", 10, 100)
	if _, err := svc.CreateAssessment(ctx, north.admin(), crossSection, nov16); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("cross-tenant section: got %v", err)
	}
	crossCourse := north.assessment(&north.sectionA, beacon.mathID, "X", 10, 100)
	if _, err := svc.CreateAssessment(ctx, north.admin(), crossCourse, nov16); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("cross-tenant course: got %v", err)
	}
	// Nor grade Beacon's students on its own assessment
	own := create(t, svc, north.admin(), north.assessment(&north.sectionA, north.mathID, "North Exam", 100, 100))
	if _, err := svc.SaveMarks(ctx, north.admin(), SaveMarksRequest{AssessmentID: own.Assessment.ID, Marks: []MarkEntryItem{
		{StudentID: beacon.studentIDs[0], MarksObtained: new(1.0)},
	}}); !errors.Is(err, ErrStudentNotOnRoster) {
		t.Errorf("cross-tenant student: got %v", err)
	}
	// Nor change, publish or delete it
	nov := nov16.Format(dateLayout)
	if _, err := svc.UpdateAssessment(ctx, north.admin(), exam.Assessment.ID, AssessmentDetails{Title: "X", AssessmentType: TypeExam, TotalMarks: 100, WeightPercentage: 100, AssessmentDate: nov}, nov16); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("cross-tenant update: got %v", err)
	}
	if _, err := svc.UpdateAssessmentStatus(ctx, north.admin(), exam.Assessment.ID, StatusDraft); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("cross-tenant status: got %v", err)
	}
	if err := svc.DeleteAssessment(ctx, north.admin(), exam.Assessment.ID); !errors.Is(err, ErrAssessmentNotFound) {
		t.Errorf("cross-tenant delete: got %v", err)
	}
	// Nor read Beacon's students' report cards or analytics
	if _, err := svc.GetReportCard(ctx, north.admin(), &beacon.studentIDs[0], nil); !errors.Is(err, ErrStudentNotFound) {
		t.Errorf("cross-tenant report card: got %v", err)
	}
	if _, err := svc.GetPerformanceAnalytics(ctx, north.admin(), &beacon.studentIDs[0], nil); !errors.Is(err, ErrStudentNotFound) {
		t.Errorf("cross-tenant analytics: got %v", err)
	}
	if _, err := svc.GetStudentTestFeed(ctx, north.admin(), &beacon.studentIDs[0], nil, nil, ""); !errors.Is(err, ErrStudentNotFound) {
		t.Errorf("cross-tenant test feed: got %v", err)
	}

	// Over HTTP, the institution comes from the token, never the request
	h := NewHandler(svc)
	r := chi.NewRouter()
	r.Use(auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) })))
	r.Get("/report-card", h.GetReportCard)
	r.Get("/performance", h.GetPerformance)
	r.Get("/test-feed", h.GetStudentTestFeed)
	r.With(httpx.RequireAnyPermission(rbac.AcademicsGrades, rbac.GradebookOversight)).Get("/assessments/{id}/roster", h.GetGradebookRoster)
	r.With(httpx.RequireAnyPermission(rbac.AcademicsGrades, rbac.GradebookOversight)).Post("/assessments/marks", h.SaveMarks)
	r.With(httpx.RequireAnyPermission(rbac.AcademicsGrades, rbac.GradebookOversight)).Patch("/assessments/{id}/status", h.UpdateAssessmentStatus)
	r.With(httpx.RequireAnyPermission(rbac.AcademicsGrades, rbac.GradebookOversight)).Delete("/assessments/{id}", h.DeleteAssessment)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/assessments/%d/roster", exam.Assessment.ID), nil, north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("http cross-tenant roster: got %d %s", rec.Code, rec.Body)
	}
	body := fmt.Sprintf(`{"assessment_id":%d,"marks":[{"student_id":%d,"marks_obtained":77.5,"is_absent":false,"remarks":""}]}`,
		own.Assessment.ID, north.studentIDs[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPost, "/assessments/marks", strings.NewReader(body), north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":1`) {
		t.Errorf("http save: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPost, "/assessments/marks", strings.NewReader(body), north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("http student save: got %d", rec.Code)
	}
	statusPath := fmt.Sprintf("/assessments/%d/status", own.Assessment.ID)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPatch, statusPath, strings.NewReader(`{"status":"archived"}`), north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("http bad status: got %d %s", rec.Code, rec.Body)
	}
	// Results are released only once every student has one
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPatch, statusPath, strings.NewReader(`{"status":"completed"}`), north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "2 students have nothing recorded") {
		t.Errorf("http early release: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/report-card", nil, north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "77.5") {
		t.Errorf("http report card before release: got %d %s", rec.Code, rec.Body)
	}
	save(t, svc, north.admin(), own.Assessment.ID, map[int64]*float64{north.studentIDs[1]: nil, north.studentIDs[2]: nil})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPatch, statusPath, strings.NewReader(`{"status":"completed"}`), north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"completed"`) {
		t.Errorf("http status: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodDelete, fmt.Sprintf("/assessments/%d", own.Assessment.ID), nil, north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusConflict {
		t.Errorf("http delete with results: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/report-card", nil, north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"percentage":77.5`) {
		t.Errorf("http student report card: got %d %s", rec.Code, rec.Body)
	}
	// A subject teacher is refused the whole report card, but not their course's tests
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/report-card?student_id=%d", north.studentIDs[0]), nil, north.institutionID, north.teacherID, "teacher"))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "class teacher") {
		t.Errorf("http subject teacher report card: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/test-feed?student_id=%d", north.studentIDs[0]), nil, north.institutionID, north.teacherID, "teacher"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"access":"subject"`) {
		t.Errorf("http subject teacher test feed: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/performance?student_id=%d", beacon.studentIDs[0]), nil, north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("http cross-tenant analytics: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/test-feed?student_id=%d", beacon.studentIDs[0]), nil, north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("http cross-tenant test feed: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/test-feed?status=archived", nil, north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("http unknown test feed status: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/test-feed?status=graded", nil, north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"percentage":77.5`) || !strings.Contains(rec.Body.String(), `"evaluation_status":"graded"`) {
		t.Errorf("http student test feed: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, "/performance", nil, north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"overall_average":77.5`) || strings.Contains(rec.Body.String(), "class_average") {
		t.Errorf("http student analytics: got %d %s", rec.Code, rec.Body)
	}
}

// An account that both grades and has wards of its own (a teacher who is a
// parent) reads its own children in OwnStudent scope, released results only
// and whether or not it teaches them; in the default scope a named student is
// a faculty look-up, held to who it teaches.
func TestOwnStudentScopeForAGraderWithWards(t *testing.T) {
	pool := openTestDB(t)
	s := newSchool(t, pool)
	svc := NewService(pool)
	ctx := context.Background()

	// The parent's account is given grading as well, and a second child in
	// section B, which no fixture teacher (least of all the parent) teaches
	if _, err := pool.Exec(ctx, `
		INSERT INTO student_guardians (student_id, guardian_id)
		SELECT $1, id FROM guardians WHERE user_id = $2`, s.studentB, s.parentUserID); err != nil {
		t.Fatalf("link second child: %v", err)
	}
	both := Actor{
		InstitutionID: s.institutionID, UserID: s.parentUserID, Role: "teaching_parent",
		Permissions: rbac.Of(rbac.AcademicsGrades, rbac.GradebookSelf),
	}

	card, err := svc.GetReportCardScoped(ctx, both, OwnStudent, &s.studentB, nil)
	if err != nil || card.StudentID != s.studentB || len(card.Wards) != 2 {
		t.Fatalf("own child in OwnStudent scope: %v %+v", err, card)
	}
	if perf, err := svc.GetPerformanceAnalyticsScoped(ctx, both, OwnStudent, &s.studentB, nil); err != nil || perf.StudentID != s.studentB {
		t.Errorf("own child's analytics: %v %+v", err, perf)
	}
	feed, err := svc.GetStudentTestFeedScoped(ctx, both, OwnStudent, &s.studentB, nil, nil, "")
	if err != nil || feed.StudentID != s.studentB || feed.Access != AccessFull {
		t.Fatalf("own child's feed: %v %+v", err, feed)
	}
	for _, item := range feed.Tests {
		if item.MarksObtained != nil && !item.ResultsReleased {
			t.Errorf("own child's feed shows unreleased marks for %q", item.Title)
		}
	}

	// The default scope is a faculty look-up of a student they do not teach
	if _, err := svc.GetStudentTestFeed(ctx, both, &s.studentB, nil, nil, ""); !errors.Is(err, ErrNotYourStudent) {
		t.Errorf("faculty look-up of an untaught child: got %v, want ErrNotYourStudent", err)
	}
	// OwnStudent names only their own children, and takes gradebook.self
	if _, err := svc.GetReportCardScoped(ctx, both, OwnStudent, &s.studentIDs[1], nil); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("another child in OwnStudent scope: got %v", err)
	}
	if _, err := svc.GetReportCardScoped(ctx, s.teacher(), OwnStudent, nil, nil); !errors.Is(err, ErrSelfNotGranted) {
		t.Errorf("teacher in OwnStudent scope: got %v, want ErrSelfNotGranted", err)
	}
}

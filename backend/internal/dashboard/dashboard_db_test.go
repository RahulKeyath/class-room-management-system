package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/attendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/gradebook"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/student"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/timetable"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// These tests drive GET /api/v1/dashboard/summary, behind the real auth
// middleware, against TEST_DATABASE_URL. The dashboard reads through a pool
// that connects as crm_app (with SET ROLE), so row-level security binds as in
// production; fixtures are made, and cleaned up, as the owner.

const testSecret = "dashboard-test-secret-that-is-long-enough"

// The dashboard's date: a Monday inside the fixtures' term
const testDate = "2026-11-16"

var assessedOn = time.Date(2026, time.November, 9, 0, 0, 0, 0, time.UTC)

type harness struct {
	owner     *pgxpool.Pool // fixtures, bypasses row-level security
	app       *pgxpool.Pool // the dashboard's, as crm_app
	gradebook *gradebook.Service
	handler   http.Handler
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	owner, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(owner.Close)

	goose.SetBaseFS(schema.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(owner)
	if err := goose.Up(sqlDB, "schema"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB.Close()

	appCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	appCfg.MaxConns = 4
	appCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE crm_app")
		return err
	}
	tenant.ConfigurePool(appCfg)
	app, err := pgxpool.NewWithConfig(ctx, appCfg)
	if err != nil {
		t.Fatalf("connect as crm_app: %v", err)
	}
	t.Cleanup(app.Close)

	gb := gradebook.NewService(app)
	svc := NewService(app, Services{
		Students:   student.NewService(app),
		Staff:      staff.NewService(app),
		Attendance: attendance.NewService(app),
		Timetable:  timetable.NewService(app),
		Gradebook:  gb,
	})
	// Accounts hold their default role's grants; "dean" is a custom role of
	// the fixtures', and any other custom role ("librarian") grants nothing
	grants := auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set {
		if c.RoleSlug == "dean" {
			return rbac.Of(rbac.GradebookOversight, rbac.StudentsView, rbac.AcademicsView)
		}
		return role.DefaultPermissionsFor(c.RoleSlug)
	})
	handler := auth.AuthMiddleware(testSecret, grants)(http.HandlerFunc(NewHandler(svc).Summary))
	return &harness{owner: owner, app: app, gradebook: gb, handler: handler}
}

// school is a throwaway institution with a current term covering November
// 2026 and one grade of two sections. The teacher teaches Mathematics in
// section A, the other teacher nothing. Students fill section A first, then
// B. The parent is the guardian of the first two students.
type school struct {
	id         int32
	termID     int32
	gradeID    int32
	sectionA   int64
	sectionB   int64
	mathID     int32
	englishID  int32
	accounts   map[string]int64 // role -> user id; "other_teacher" too
	students   []int64
	studentUID []int64 // the students' accounts
}

func (h *harness) newSchool(t *testing.T, students int) school {
	t.Helper()
	ctx := tenant.System(context.Background())
	tag := fmt.Sprintf("dash%d", time.Now().UnixNano())
	s := school{accounts: map[string]int64{}}
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := h.owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := h.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}

	scan("institution", &s.id, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test")
	t.Cleanup(func() {
		ctx := context.Background()
		// Records and assessments name their author, and accounts their role, with
		// ON DELETE RESTRICT, so they go first
		for _, table := range []string{"attendance_records", "assessments", "users"} {
			if _, err := h.owner.Exec(ctx, "DELETE FROM "+table+" WHERE institution_id = $1", s.id); err != nil {
				t.Errorf("cleanup %s: %v", table, err)
			}
		}
		if _, err := h.owner.Exec(ctx, "DELETE FROM institutions WHERE id = $1", s.id); err != nil {
			t.Errorf("cleanup institution: %v", err)
		}
	})

	// The default roles, which accounts hold as real ones do (custom slugs hold none)
	tx, err := h.owner.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := role.NewService(h.owner).SeedInstitutionRoles(ctx, tx, s.id); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("fixture roles: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit roles: %v", err)
	}
	user := func(slug, name string) int64 {
		var id int64
		scan(slug, &id, `
			INSERT INTO users (institution_id, full_name, email, role, role_id)
			VALUES ($1, $2, $3, $4::TEXT, (SELECT r.id FROM roles r WHERE r.institution_id = $1 AND r.slug = $4::TEXT)) RETURNING id`,
			s.id, name, fmt.Sprintf("%s.%d@%s.test", strings.ReplaceAll(strings.ToLower(name), " ", "."), len(s.accounts), tag), slug)
		return id
	}
	for _, slug := range []string{"admin", "staff", "teacher", "parent", "librarian", "dean"} {
		s.accounts[slug] = user(slug, "Test "+slug)
	}
	s.accounts["other_teacher"] = user("teacher", "Other Teacher")

	scan("term", &s.termID, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Test Year', 'TY', '2026-06-01', '2027-05-31', TRUE) RETURNING id`, s.id)
	scan("grade", &s.gradeID, `INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 1', 'G1') RETURNING id`, s.id)
	section := func(name string) int64 {
		var id int64
		scan("section", &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, s.id, s.termID, s.gradeID, "Grade 1 - "+name, name)
		return id
	}
	s.sectionA, s.sectionB = section("A"), section("B")
	scan("math", &s.mathID, `INSERT INTO courses (institution_id, name, code, credits) VALUES ($1, 'Mathematics', 'MATH', 1) RETURNING id`, s.id)
	scan("english", &s.englishID, `INSERT INTO courses (institution_id, name, code, credits) VALUES ($1, 'English', 'ENG', 1) RETURNING id`, s.id)
	exec("assignment", `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.id, s.termID, s.mathID, s.sectionA, s.accounts["teacher"])

	for i := range students {
		sectionID := s.sectionA
		if i >= 3 {
			sectionID = s.sectionB
		}
		uid := user("student", fmt.Sprintf("Student %d", i+1))
		var id int64
		scan("student", &id, `
			INSERT INTO students (institution_id, user_id, admission_number, roll_number, grade_id, section_id)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, s.id, uid, fmt.Sprintf("ADM-%d", i+1), fmt.Sprint(i+1), s.gradeID, sectionID)
		s.students = append(s.students, id)
		s.studentUID = append(s.studentUID, uid)
	}

	var guardianID int64
	scan("guardian", &guardianID, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '1') RETURNING id`, s.id, s.accounts["parent"])
	for _, id := range s.students[:min(2, len(s.students))] {
		exec("guardian link", `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, id, guardianID)
	}
	return s
}

// attend marks a student's homeroom register on consecutive school days.
func (h *harness) attend(t *testing.T, s school, studentIdx int, statuses ...string) {
	t.Helper()
	sectionID := s.sectionA
	if studentIdx >= 3 {
		sectionID = s.sectionB
	}
	for i, status := range statuses {
		day := time.Date(2026, time.November, 2+i, 0, 0, 0, 0, time.UTC)
		if _, err := h.owner.Exec(context.Background(), `
			INSERT INTO attendance_records (institution_id, academic_term_id, section_id, student_id, date, status, marked_by_user_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			s.id, s.termID, sectionID, s.students[studentIdx], day, status, s.accounts["admin"]); err != nil {
			t.Fatalf("fixture attendance: %v", err)
		}
	}
}

// assess sets an assessment of section A out of 100 and records marks (nil:
// absent); it releases the results when publish is set.
func (h *harness) assess(t *testing.T, s school, courseID int32, title string, marks map[int64]*float64, publish bool) int64 {
	t.Helper()
	ctx := tenant.WithInstitution(context.Background(), s.id)
	admin := gradebook.Actor{InstitutionID: s.id, UserID: s.accounts["admin"], Role: "admin", Permissions: role.DefaultPermissionsFor("admin")}
	roster, err := h.gradebook.CreateAssessment(ctx, admin, gradebook.CreateAssessmentRequest{
		AcademicTermID: s.termID, GradeID: s.gradeID, SectionID: &s.sectionA, CourseID: courseID,
		AssessmentDetails: gradebook.AssessmentDetails{
			Title: title, AssessmentType: gradebook.TypeExam, TotalMarks: 100, PassingMarks: 40, WeightPercentage: 100,
			AssessmentDate: assessedOn.Format(dateLayout),
		},
	}, assessedOn)
	if err != nil {
		t.Fatalf("create %s: %v", title, err)
	}
	id := roster.Assessment.ID
	if len(marks) > 0 {
		req := gradebook.SaveMarksRequest{AssessmentID: id}
		for studentID, m := range marks {
			req.Marks = append(req.Marks, gradebook.MarkEntryItem{StudentID: studentID, MarksObtained: m, IsAbsent: m == nil})
		}
		if _, err := h.gradebook.SaveMarks(ctx, admin, req); err != nil {
			t.Fatalf("save marks %s: %v", title, err)
		}
	}
	if publish {
		if _, err := h.gradebook.PublishAssessmentResults(ctx, admin, id); err != nil {
			t.Fatalf("publish %s: %v", title, err)
		}
	}
	return id
}

func (s school) token(t *testing.T, userID int64, role string) string {
	t.Helper()
	token, err := auth.GenerateToken(auth.Claims{UserID: userID, InstitutionID: s.id, RoleSlug: role, Email: "x@test"}, testSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

func (h *harness) get(t *testing.T, token, query string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/summary?"+query, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (h *harness) summary(t *testing.T, token, query string) Summary {
	t.Helper()
	status, body := h.get(t, token, query)
	if status != http.StatusOK {
		t.Fatalf("GET summary?%s = %d %s", query, status, body)
	}
	var s Summary
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return s
}

func ptr(v float64) *float64 { return &v }

// seeded is two schools with attendance and results: school A has four
// students (one chronically absent, one absent from every assessment) and
// school B two (one chronically absent).
func seeded(t *testing.T) (*harness, school, school) {
	h := newHarness(t)
	a, b := h.newSchool(t, 4), h.newSchool(t, 2)

	h.attend(t, a, 0, "present", "present", "present")
	h.attend(t, a, 1, "present", "absent", "absent")
	h.attend(t, b, 0, "absent", "absent", "absent")

	a1, a2, a3 := a.students[0], a.students[1], a.students[2]
	h.assess(t, a, a.mathID, "Unit Test 1", map[int64]*float64{a1: ptr(80), a2: nil, a3: ptr(60)}, true)
	h.assess(t, a, a.mathID, "Unit Test 2", nil, false)
	h.assess(t, a, a.englishID, "Essay", map[int64]*float64{a1: ptr(90), a2: nil, a3: ptr(70)}, true)
	h.assess(t, b, b.mathID, "B Quiz", map[int64]*float64{b.students[0]: ptr(50), b.students[1]: ptr(100)}, true)
	return h, a, b
}

func TestSummaryIsolatesInstitutions(t *testing.T) {
	h, a, b := seeded(t)

	for _, tc := range []struct {
		school   school
		students int64
		atRisk   int64
	}{{a, 4, 1}, {b, 2, 1}} {
		sum := h.summary(t, tc.school.token(t, tc.school.accounts["admin"], "admin"), "date="+testDate)
		if !sum.Supported || sum.School == nil || sum.Teacher != nil || sum.Learner != nil {
			t.Fatalf("admin summary = %+v, want the school's alone", sum)
		}
		sc := sum.School
		if sc.StudentStats == nil || sc.StudentStats.Active != tc.students || sc.StudentStats.Total != tc.students {
			t.Errorf("institution %d student stats = %+v, want %d", tc.school.id, sc.StudentStats, tc.students)
		}
		if sc.StaffStats == nil {
			t.Error("staff stats missing")
		}
		if sc.AttendanceStats == nil {
			t.Error("attendance stats missing")
		}
		if sc.SectionsSummary == nil || len(sc.SectionsSummary.Sections) != 2 {
			t.Fatalf("sections = %+v, want the school's two", sc.SectionsSummary)
		}
		for _, sec := range sc.SectionsSummary.Sections {
			if sec.SectionID != tc.school.sectionA && sec.SectionID != tc.school.sectionB {
				t.Errorf("institution %d sees section %d of another school", tc.school.id, sec.SectionID)
			}
		}
		if sc.AtRisk == nil || sc.AtRisk.Total != tc.atRisk || len(sc.AtRisk.Students) != int(tc.atRisk) {
			t.Fatalf("at risk = %+v, want %d", sc.AtRisk, tc.atRisk)
		}
		if !slices.Contains(tc.school.students, sc.AtRisk.Students[0].StudentID) {
			t.Errorf("institution %d sees at-risk student %d of another school", tc.school.id, sc.AtRisk.Students[0].StudentID)
		}
		if sc.InstitutionalReport == nil || sc.InstitutionalReport.TotalStudents != tc.students {
			t.Errorf("report = %+v, want %d students", sc.InstitutionalReport, tc.students)
		}
		if sc.InstitutionalAnalytics == nil {
			t.Error("analytics missing")
		}
	}

	// Staff see the school too
	if sum := h.summary(t, a.token(t, a.accounts["staff"], "staff"), "date="+testDate); sum.School == nil || sum.School.StudentStats == nil {
		t.Errorf("staff summary = %+v, want the school's", sum)
	}
}

func TestSchoolOverviewMatchesTheFullReports(t *testing.T) {
	h, a, _ := seeded(t)
	sum := h.summary(t, a.token(t, a.accounts["admin"], "admin"), "date="+testDate)

	ctx := tenant.WithInstitution(context.Background(), a.id)
	admin := gradebook.Actor{InstitutionID: a.id, UserID: a.accounts["admin"], Role: "admin", Permissions: role.DefaultPermissionsFor("admin")}
	report, err := h.gradebook.GetInstitutionalReportCard(ctx, admin, nil)
	if err != nil {
		t.Fatalf("report card: %v", err)
	}
	analytics, err := h.gradebook.GetInstitutionalAnalytics(ctx, admin, nil, nil)
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}

	got := sum.School.InstitutionalReport
	if got.OverallAverage != report.OverallAverage || got.OverallGPA != report.OverallGPA ||
		got.PassingRate != report.PassingRate || got.AssessedStudents != report.AssessedStudents ||
		got.OverallGrade != report.OverallGrade || got.TermName != report.TermName {
		t.Errorf("summary report %+v, full report %+v", got, report)
	}
	if len(got.Grades) != 1 || got.Grades[0].AverageScore != report.Grades[0].AverageScore ||
		got.Grades[0].StudentCount != report.Grades[0].StudentCount {
		t.Errorf("summary grades %+v, full grades %+v", got.Grades, report.Grades)
	}
	ga := sum.School.InstitutionalAnalytics
	if fmt.Sprint(ga.MasteryDistribution) != fmt.Sprint(analytics.MasteryDistribution) ||
		fmt.Sprint(ga.MasteryPercentages) != fmt.Sprint(analytics.MasteryPercentages) ||
		fmt.Sprint(ga.ProgressionTrend) != fmt.Sprint(analytics.ProgressionTrend) {
		t.Errorf("summary analytics %+v, full analytics %+v", ga, analytics)
	}
}

func TestTeacherSummarySeesOwnSectionsAndAssessments(t *testing.T) {
	h, a, _ := seeded(t)

	sum := h.summary(t, a.token(t, a.accounts["teacher"], "teacher"), "date="+testDate)
	if !sum.Supported || sum.Teacher == nil || sum.Learner != nil {
		t.Fatalf("teacher summary = %+v", sum)
	}
	// Of the school's cards, only what the teacher's grants open: the student
	// directory's figures (students.view), nothing of staff, school-wide
	// attendance or results
	if sc := sum.School; sc == nil || sc.StudentStats == nil || sc.StaffStats != nil || sc.AttendanceStats != nil ||
		sc.SectionsSummary != nil || sc.AtRisk != nil || sc.InstitutionalReport != nil || sc.InstitutionalAnalytics != nil {
		t.Errorf("teacher's school cards = %+v, want student stats alone", sum.School)
	}
	tc := sum.Teacher
	if tc.ActiveSession == nil || tc.MyDayTimetable == nil {
		t.Errorf("active session %+v, day %+v, want both", tc.ActiveSession, tc.MyDayTimetable)
	}
	if tc.SectionsSummary == nil || len(tc.SectionsSummary.Sections) != 1 || tc.SectionsSummary.Sections[0].SectionID != a.sectionA {
		t.Errorf("sections = %+v, want section A alone", tc.SectionsSummary)
	}
	as := tc.Assessments
	if as == nil {
		t.Fatal("assessments missing")
	}
	// Mathematics only: the English essay is not theirs. A new assessment is published.
	if as.Total != 2 || as.Published != 1 || as.Draft != 0 || as.Completed != 1 || as.Open != 1 || as.Graded != 1 {
		t.Errorf("tallies = %+v, want 2 maths assessments, one published and one completed", as)
	}
	if as.GradedAverage == nil || *as.GradedAverage != 70 {
		t.Errorf("graded average = %v, want 70", as.GradedAverage)
	}
	if len(as.Queue) != 2 || as.Queue[0].Title != "Unit Test 2" || as.Queue[1].Title != "Unit Test 1" {
		t.Errorf("queue = %+v, want the open one before the completed", as.Queue)
	}
	if len(as.RecentGraded) != 1 || as.RecentGraded[0].Title != "Unit Test 1" ||
		as.RecentGraded[0].StudentCount != 3 || as.RecentGraded[0].GradedCount != 3 {
		t.Errorf("recent graded = %+v", as.RecentGraded)
	}

	// The figures match the gradebook's own list of the teacher's assessments
	list, err := h.gradebook.ListAssessments(tenant.WithInstitution(context.Background(), a.id),
		gradebook.Actor{InstitutionID: a.id, UserID: a.accounts["teacher"], Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}, nil, nil, nil)
	if err != nil {
		t.Fatalf("list assessments: %v", err)
	}
	if int64(len(list.Assessments)) != as.Total {
		t.Errorf("gradebook lists %d assessments, summary counts %d", len(list.Assessments), as.Total)
	}
	for _, item := range list.Assessments {
		if item.Title == "Unit Test 1" && (*item.AveragePercentage != *as.RecentGraded[0].AveragePercentage || item.StudentCount != as.RecentGraded[0].StudentCount) {
			t.Errorf("gradebook %+v, summary %+v", item, as.RecentGraded[0])
		}
	}

	// A teacher with no classes sees nothing of anyone else's
	other := h.summary(t, a.token(t, a.accounts["other_teacher"], "teacher"), "date="+testDate)
	if other.Teacher == nil || other.Teacher.SectionsSummary == nil || len(other.Teacher.SectionsSummary.Sections) != 0 ||
		other.Teacher.Assessments == nil || other.Teacher.Assessments.Total != 0 || len(other.Teacher.Assessments.Queue) != 0 {
		t.Errorf("other teacher's summary = %+v", other.Teacher)
	}
}

func TestStudentSummaryIsTheirOwn(t *testing.T) {
	h, a, b := seeded(t)
	token := a.token(t, a.studentUID[0], "student")

	// A foreign student_id, of the school or another, is ignored
	for _, query := range []string{"date=" + testDate, fmt.Sprintf("date=%s&student_id=%d", testDate, a.students[2]), fmt.Sprintf("student_id=%d", b.students[0])} {
		sum := h.summary(t, token, query)
		l := sum.Learner
		if !sum.Supported || l == nil || sum.School != nil || sum.Teacher != nil {
			t.Fatalf("student summary = %+v", sum)
		}
		if l.ActiveStudentID != a.students[0] || len(l.Wards) != 0 {
			t.Errorf("?%s: learner %d with wards %v, want their own %d", query, l.ActiveStudentID, l.Wards, a.students[0])
		}
		if l.AttendanceSummary == nil || l.AttendanceSummary.Present != 3 {
			t.Errorf("attendance = %+v, want 3 days present", l.AttendanceSummary)
		}
		rc := l.ReportCard
		if rc == nil || rc.Percentage != 85 || rc.GradedSubjectCount != 2 || len(rc.Subjects) != 2 || rc.Subjects[0].CourseName != "English" {
			t.Errorf("report card = %+v, want 85%% with English first", rc)
		}
		if l.Performance == nil || l.Performance.OverallAverage != 85 || len(l.Performance.SubjectInsights) != 2 ||
			l.Performance.SubjectInsights[0].CourseID != a.englishID {
			t.Errorf("performance = %+v", l.Performance)
		}
		if l.TestFeed == nil || l.TestFeed.Summary.TotalTests != 3 || l.TestFeed.Summary.GradedTests != 2 || len(l.TestFeed.Tests) != 3 {
			t.Errorf("test feed = %+v, want three tests, two graded", l.TestFeed)
		}
		if l.MyDayTimetable == nil {
			t.Error("timetable missing")
		}
	}

	// Absent from every assessment: a real 0%, from graded subjects
	sum := h.summary(t, a.token(t, a.studentUID[1], "student"), "date="+testDate)
	if rc := sum.Learner.ReportCard; rc == nil || rc.Percentage != 0 || rc.GradedSubjectCount != 2 {
		t.Errorf("absent student's report card = %+v, want 0%% over two graded subjects", rc)
	}
}

func TestParentSummaryFollowsTheirChildren(t *testing.T) {
	h, a, b := seeded(t)
	token := a.token(t, a.accounts["parent"], "parent")

	first := h.summary(t, token, "date="+testDate)
	if first.Learner == nil || first.Learner.ActiveStudentID != a.students[0] || len(first.Learner.Wards) != 2 {
		t.Fatalf("parent summary = %+v, want their first child of two", first.Learner)
	}
	second := h.summary(t, token, fmt.Sprintf("date=%s&student_id=%d", testDate, a.students[1]))
	l := second.Learner
	if l == nil || l.ActiveStudentID != a.students[1] || l.StudentName != "Student 2" {
		t.Fatalf("parent summary for child 2 = %+v", l)
	}
	if l.AttendanceSummary == nil || l.AttendanceSummary.Absent != 2 || l.ReportCard == nil || l.ReportCard.Percentage != 0 || l.MyDayTimetable == nil {
		t.Errorf("child 2's cards = %+v", l)
	}

	// Not their child, in their school or another: refused as the gradebook refuses it
	for _, id := range []int64{a.students[2], b.students[0], b.students[1]} {
		status, body := h.get(t, token, fmt.Sprintf("date=%s&student_id=%d", testDate, id))
		if status != http.StatusBadRequest || !strings.Contains(string(body), "not one of your children") {
			t.Errorf("student_id=%d: %d %s, want 400 not one of your children", id, status, body)
		}
	}
	// Nor can school B's parent reach school A's child
	status, _ := h.get(t, b.token(t, b.accounts["parent"], "parent"), fmt.Sprintf("student_id=%d", a.students[0]))
	if status != http.StatusBadRequest {
		t.Errorf("cross-school child: %d, want 400", status)
	}
}

// A custom role's dashboard is whatever its grants open: here school-wide
// results and the student directory, without staff or attendance figures, and
// no teaching or learner cards (it teaches nothing and is nobody's learner)
func TestCustomRoleSummaryFollowsItsGrants(t *testing.T) {
	h, a, _ := seeded(t)
	sum := h.summary(t, a.token(t, a.accounts["dean"], "dean"), "date="+testDate)
	if !sum.Supported || sum.Role != "dean" || sum.School == nil || sum.Teacher != nil || sum.Learner != nil {
		t.Fatalf("dean summary = %+v", sum)
	}
	sc := sum.School
	if sc.StudentStats == nil || sc.InstitutionalReport == nil || sc.InstitutionalAnalytics == nil {
		t.Errorf("dean cards = %+v, want student stats and the school's results", sc)
	}
	if sc.StaffStats != nil || sc.AttendanceStats != nil || sc.SectionsSummary != nil || sc.AtRisk != nil {
		t.Errorf("dean sees cards its grants do not open: %+v", sc)
	}
}

func TestSummaryRefusesWhatItCannotServe(t *testing.T) {
	h, a, _ := seeded(t)

	// A custom role granting nothing the dashboard shows has none, and nothing is read for it
	sum := h.summary(t, a.token(t, a.accounts["librarian"], "librarian"), "date="+testDate)
	if sum.Supported || sum.Role != "librarian" || sum.School != nil || sum.Teacher != nil || sum.Learner != nil {
		t.Errorf("custom role summary = %+v, want unsupported and empty", sum)
	}

	admin := a.token(t, a.accounts["admin"], "admin")
	for query, want := range map[string]int{
		"date=16-11-2026": http.StatusBadRequest,
		"student_id=0":    http.StatusBadRequest,
		"student_id=abc":  http.StatusBadRequest,
		"":                http.StatusOK, // today, in UTC
	} {
		if status, body := h.get(t, admin, query); status != want {
			t.Errorf("?%s: %d %s, want %d", query, status, body, want)
		}
	}
	if status, _ := h.get(t, "", "date="+testDate); status != http.StatusUnauthorized {
		t.Errorf("without a token: %d, want 401", status)
	}

	// A parent with no children linked has no learner to show
	var lonely int64
	if err := h.owner.QueryRow(context.Background(), `INSERT INTO users (institution_id, full_name, email, role) VALUES ($1, 'No Kids', $2, 'parent') RETURNING id`,
		a.id, fmt.Sprintf("nokids%d@test", time.Now().UnixNano())).Scan(&lonely); err != nil {
		t.Fatalf("fixture parent: %v", err)
	}
	if status, _ := h.get(t, a.token(t, lonely, "parent"), "date="+testDate); status != http.StatusNotFound {
		t.Errorf("parent without children: %d, want 404", status)
	}
}

func TestSummaryWithoutACurrentTerm(t *testing.T) {
	h, a, _ := seeded(t)
	if _, err := h.owner.Exec(context.Background(), "UPDATE academic_terms SET is_current = FALSE WHERE institution_id = $1", a.id); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	// The term-bound cards are null; the rest still load, in the same transaction
	sum := h.summary(t, a.token(t, a.accounts["admin"], "admin"), "date="+testDate)
	sc := sum.School
	if sc.SectionsSummary != nil || sc.AtRisk != nil {
		t.Errorf("term-bound cards = %+v / %+v, want null", sc.SectionsSummary, sc.AtRisk)
	}
	if sc.StudentStats == nil || sc.StudentStats.Active != 4 || sc.AttendanceStats == nil || sc.InstitutionalReport == nil {
		t.Errorf("school summary = %+v, want the cards that need no term", sc)
	}
	if tc := h.summary(t, a.token(t, a.accounts["teacher"], "teacher"), "date="+testDate).Teacher; tc.Assessments != nil || tc.ActiveSession == nil {
		t.Errorf("teacher summary = %+v, want assessments null and the session loaded", tc)
	}
}

func TestCardIsolatesADatabaseFailure(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	tx, err := h.app.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)

	// A statement that fails would abort a plain transaction for every card after it
	failed := card(ctx, tx, "failing", func(tx pgx.Tx) (*int, error) {
		var n int
		err := tx.QueryRow(ctx, "SELECT 1 / 0").Scan(&n)
		return &n, err
	})
	if failed != nil {
		t.Errorf("failing card = %v, want nil", *failed)
	}
	next := card(ctx, tx, "next", func(tx pgx.Tx) (*int, error) {
		var n int
		err := tx.QueryRow(ctx, "SELECT 42").Scan(&n)
		return &n, err
	})
	if next == nil || *next != 42 {
		t.Fatalf("card after a failure = %v, want 42", next)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Errorf("commit after a failed card: %v", err)
	}
}

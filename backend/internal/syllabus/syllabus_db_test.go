package syllabus

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// school is a throwaway institution:
//   - terms: the current one (June 2026 to May 2027), the next (upcoming) and an archived one
//   - Grade 10 with sections A, B and an archived C; Grade 9 with section A
//   - Mathematics and English
//   - teacher A teaches Mathematics in 10-A (a course assignment); teacher B
//     teaches English in 10-A (a timetable slot) and Mathematics in 10-B
//   - students: one in 10-A (with an account), one in 10-B, one not placed
//   - a parent of the 10-A student and of the unplaced one (primary for the
//     latter, who sorts first), and a parent with no children
type school struct {
	id                        int32
	domain                    string
	term, nextTerm, oldTerm   int32
	g10, g9                   int32
	a, b, archived, g9a       int64
	math, eng                 int32
	admin, staff              int64
	teacherA, teacherB        int64
	parent, childless         int64
	studentUser               int64
	studentA, studentB, loose int64
}

// The default roles the tests act as; each acts with its default grants
const (
	roleAdmin   = "admin"
	roleStaff   = "staff"
	roleTeacher = "teacher"
	roleStudent = "student"
	roleParent  = "parent"
)

func (s school) actor(slug string, user int64) Actor {
	return Actor{InstitutionID: s.id, UserID: user, Role: slug, Permissions: role.DefaultPermissionsFor(slug)}
}
func (s school) adminActor() Actor { return s.actor(roleAdmin, s.admin) }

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

// openAppPool connects as crm_app, so row-level security binds as in production.
func openAppPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cfg.MaxConns = 2
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE crm_app")
		return err
	}
	tenant.ConfigurePool(cfg)
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect as crm_app: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newSchool(t *testing.T, pool *pgxpool.Pool) school {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("syl%d", time.Now().UnixNano())
	s := school{domain: tag + ".test"}
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}

	scan("institution", &s.id, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, s.domain)
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM institutions WHERE id = $1", s.id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	user := func(role, name string) int64 {
		var id int64
		scan(role, &id, `INSERT INTO users (institution_id, full_name, email, role) VALUES ($1, $2, $3, $4) RETURNING id`,
			s.id, name, fmt.Sprintf("%s.%s@%s", strings.ToLower(strings.ReplaceAll(name, " ", ".")), role, s.domain), role)
		return id
	}
	s.admin = user("admin", "Test Admin")
	s.staff = user("staff", "Test Registrar")
	s.teacherA = user("teacher", "Asha Maths")
	s.teacherB = user("teacher", "Ben English")
	s.parent = user("parent", "Pat Parent")
	s.childless = user("parent", "Chris Childless")

	term := func(name, code, start, end, status string, current bool) int32 {
		var id int32
		scan("term", &id, `
			INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, s.id, name, code, start, end, current, status)
		return id
	}
	s.term = term("2026-27", "AY26", "2026-06-01", "2027-05-31", "active", true)
	s.nextTerm = term("2027-28", "AY27", "2027-06-01", "2028-05-31", "upcoming", false)
	s.oldTerm = term("2025-26", "AY25", "2025-06-01", "2026-05-31", "archived", false)

	scan("grade 10", &s.g10, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 10', 'G10', 10) RETURNING id`, s.id)
	scan("grade 9", &s.g9, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 9', 'G9', 9) RETURNING id`, s.id)
	section := func(grade int32, gradeName, name, status string) int64 {
		var id int64
		scan("section", &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, s.id, s.term, grade, gradeName+" - "+name, name, status)
		return id
	}
	s.a = section(s.g10, "Grade 10", "A", "active")
	s.b = section(s.g10, "Grade 10", "B", "active")
	s.archived = section(s.g10, "Grade 10", "C", "archived")
	s.g9a = section(s.g9, "Grade 9", "A", "active")

	scan("math", &s.math, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, s.id)
	scan("english", &s.eng, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'English', 'ENG') RETURNING id`, s.id)
	exec("assignment A", `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id, periods_per_week)
		VALUES ($1, $2, $3, $4, $5, 6)`, s.id, s.term, s.math, s.a, s.teacherA)
	exec("assignment B", `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.id, s.term, s.math, s.b, s.teacherB)
	var period int32
	scan("period", &period, `
		INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time)
		VALUES ($1, 'Period 1', 1, '08:00', '08:45') RETURNING id`, s.id)
	for day := 1; day <= 3; day++ {
		exec("slot", `
			INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, s.id, s.term, s.a, day, period, s.eng, s.teacherB)
	}

	student := func(name string, sectionID *int64, n int) (int64, int64) {
		userID := user("student", name)
		var id int64
		scan("student", &id, `
			INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, s.id, userID, fmt.Sprintf("ADM-%d", n), s.g10, sectionID)
		return id, userID
	}
	s.studentA, s.studentUser = student("Maya Iyer", &s.a, 1)
	s.studentB, _ = student("Zoe Rao", &s.b, 2)
	s.loose, _ = student("Aaron Unplaced", nil, 3)

	var guardian int64
	scan("guardian", &guardian, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '1') RETURNING id`, s.id, s.parent)
	exec("link loose", `INSERT INTO student_guardians (student_id, guardian_id, is_primary) VALUES ($1, $2, TRUE)`, s.loose, guardian)
	exec("link A", `INSERT INTO student_guardians (student_id, guardian_id, is_primary) VALUES ($1, $2, FALSE)`, s.studentA, guardian)
	var lonely int64
	scan("lonely guardian", &lonely, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '2') RETURNING id`, s.id, s.childless)
	return s
}

// unit adds a chapter through the service and returns its id.
func unit(t *testing.T, svc *Service, s school, term, grade, course int32, title string) int64 {
	t.Helper()
	resp, err := svc.CreateUnit(context.Background(), s.adminActor(), CreateUnitRequest{
		AcademicTermID: term, GradeID: grade, CourseID: course, UnitDetails: UnitDetails{Title: title},
	})
	if err != nil {
		t.Fatalf("create chapter %s: %v", title, err)
	}
	for _, u := range resp.Units {
		if u.Title == title {
			return u.ID
		}
	}
	t.Fatalf("chapter %s missing from %+v", title, resp.Units)
	return 0
}

// topic adds a topic of the given weight to a chapter and returns its id.
func topic(t *testing.T, svc *Service, s school, unitID int64, title string, periods int32) int64 {
	t.Helper()
	resp, err := svc.CreateTopic(context.Background(), s.adminActor(), unitID, TopicInput{Title: title, EstimatedPeriods: periods})
	if err != nil {
		t.Fatalf("create topic %s: %v", title, err)
	}
	for _, u := range resp.Units {
		for _, tp := range u.Topics {
			if tp.Title == title {
				return tp.ID
			}
		}
	}
	t.Fatalf("topic %s missing", title)
	return 0
}

func mark(t *testing.T, svc *Service, actor Actor, section, topicID int64, done bool) *SectionSyllabusResponse {
	t.Helper()
	resp, err := svc.SetTopicProgress(context.Background(), actor, section, topicID, done, nil)
	if err != nil {
		t.Fatalf("mark topic %d in section %d: %v", topicID, section, err)
	}
	return resp
}

func wantProgress(t *testing.T, what string, got Progress, topics, completed, periods, completedPeriods int, pct float64) {
	t.Helper()
	want := Progress{TotalTopics: topics, CompletedTopics: completed, TotalPeriods: periods, CompletedPeriods: completedPeriods, CompletionPercentage: pct}
	if got != want {
		t.Errorf("%s: progress = %+v, want %+v", what, got, want)
	}
}

func oversightItem(t *testing.T, svc *Service, s school, section int64, course int32) SectionCourseProgress {
	t.Helper()
	resp, err := svc.GetOversight(context.Background(), s.adminActor(), &s.term, nil, nil)
	if err != nil {
		t.Fatalf("oversight: %v", err)
	}
	for _, it := range resp.Items {
		if it.SectionID == section && it.CourseID == course {
			return it
		}
	}
	t.Fatalf("section %d course %d missing from oversight", section, course)
	return SectionCourseProgress{}
}

func TestCompletionMathFollowsWeightsAndEdits(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	teacher := s.actor(roleTeacher, s.teacherA)

	u1 := unit(t, svc, s, s.term, s.g10, s.math, "Real Numbers")
	t1 := topic(t, svc, s, u1, "Euclid", 1)
	topic(t, svc, s, u1, "Primes", 2)
	t3 := topic(t, svc, s, u1, "Irrationals", 3)
	u2 := unit(t, svc, s, s.term, s.g10, s.math, "Polynomials")
	t4 := topic(t, svc, s, u2, "Zeroes", 1)
	topic(t, svc, s, u2, "Division", 1)

	// The three-period topic: half of chapter 1, 3 of 8 periods of the course
	resp := mark(t, svc, teacher, s.a, t3, true)
	wantProgress(t, "chapter 1", resp.Units[0].Progress, 3, 1, 6, 3, 50)
	wantProgress(t, "course", resp.Progress, 5, 1, 8, 3, 37.5)
	if !resp.CanEdit || resp.PeriodsPerWeek != 6 || len(resp.TeacherNames) != 1 || resp.TeacherNames[0] != "Asha Maths" {
		t.Errorf("checklist header: can_edit %v, periods %d, teachers %v", resp.CanEdit, resp.PeriodsPerWeek, resp.TeacherNames)
	}
	resp = mark(t, svc, teacher, s.a, t4, true)
	wantProgress(t, "chapter 2", resp.Units[1].Progress, 2, 1, 2, 1, 50)
	wantProgress(t, "course", resp.Progress, 5, 2, 8, 4, 50)

	// The summary query agrees with the checklist, and section B is untouched
	wantProgress(t, "oversight 10-A", oversightItem(t, svc, s, s.a, s.math).Progress, 5, 2, 8, 4, 50)
	wantProgress(t, "oversight 10-B", oversightItem(t, svc, s, s.b, s.math).Progress, 5, 0, 8, 0, 0)

	// Deleting a covered topic takes its progress with it, everywhere
	if _, err := svc.DeleteTopic(ctx, s.adminActor(), t3); err != nil {
		t.Fatalf("delete topic: %v", err)
	}
	got, err := svc.GetSectionCourseSyllabus(ctx, teacher, s.a, s.math, nil)
	if err != nil {
		t.Fatalf("checklist: %v", err)
	}
	wantProgress(t, "chapter 1 after delete", got.Units[0].Progress, 2, 0, 3, 0, 0)
	wantProgress(t, "course after delete", got.Progress, 4, 1, 5, 1, 20)
	wantProgress(t, "oversight after delete", oversightItem(t, svc, s, s.a, s.math).Progress, 4, 1, 5, 1, 20)

	// Re-weighting a covered topic re-weights every section's percentage
	if _, err := svc.UpdateTopic(ctx, s.adminActor(), t4, TopicInput{Title: "Zeroes", EstimatedPeriods: 4}); err != nil {
		t.Fatalf("re-weight: %v", err)
	}
	wantProgress(t, "after re-weight", oversightItem(t, svc, s, s.a, s.math).Progress, 4, 1, 8, 4, 50)

	// A whole chapter at once keeps the date a topic was first covered
	var firstCovered time.Time
	if err := pool.QueryRow(ctx, "SELECT completed_at FROM syllabus_topic_progress WHERE section_id = $1 AND topic_id = $2", s.a, t4).Scan(&firstCovered); err != nil {
		t.Fatalf("read completed_at: %v", err)
	}
	resp, err = svc.SetUnitProgress(ctx, teacher, s.a, u2, true)
	if err != nil {
		t.Fatalf("mark chapter: %v", err)
	}
	wantProgress(t, "chapter 2 complete", resp.Units[1].Progress, 2, 2, 5, 5, 100)
	wantProgress(t, "course", resp.Progress, 4, 2, 8, 5, 62.5)
	if it := oversightItem(t, svc, s, s.a, s.math); it.CompletedUnits != 1 || it.TotalUnits != 2 {
		t.Errorf("chapters done: %d of %d, want 1 of 2", it.CompletedUnits, it.TotalUnits)
	}
	for _, tp := range resp.Units[1].Topics {
		if tp.ID == t4 && (tp.CompletedAt == nil || !tp.CompletedAt.Equal(firstCovered)) {
			t.Errorf("re-marked topic's completed_at = %v, want %v", tp.CompletedAt, firstCovered)
		}
		if tp.CompletedByName == nil || *tp.CompletedByName != "Asha Maths" {
			t.Errorf("completed_by_name = %v", tp.CompletedByName)
		}
	}

	// Unmarking clears when and by whom; a note survives it
	note := "Revision pending"
	if _, err := svc.SetTopicProgress(ctx, teacher, s.a, t1, false, &note); err != nil {
		t.Fatalf("note: %v", err)
	}
	resp, err = svc.SetUnitProgress(ctx, teacher, s.a, u2, false)
	if err != nil {
		t.Fatalf("unmark chapter: %v", err)
	}
	for _, tp := range resp.Units[1].Topics {
		if tp.IsCompleted || tp.CompletedAt != nil || tp.CompletedByName != nil {
			t.Errorf("unmarked topic %d still reads completed: %+v", tp.ID, tp)
		}
	}
	if resp.Units[0].Topics[0].Remarks != note || resp.Units[0].Topics[0].IsCompleted {
		t.Errorf("note on an uncovered topic: %+v", resp.Units[0].Topics[0])
	}
	wantProgress(t, "all unmarked", resp.Progress, 4, 0, 8, 0, 0)
}

func TestTeachersOnlyRecordWhatTheyTeach(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	teacherA, teacherB := s.actor(roleTeacher, s.teacherA), s.actor(roleTeacher, s.teacherB)

	mathTopic := topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.math, "Algebra"), "Linear Pairs", 2)
	engTopic := topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.eng, "Poetry"), "Imagery", 1)

	mark(t, svc, teacherA, s.a, mathTopic, true)
	for name, call := range map[string]func() error{
		"A marks 10-B Mathematics": func() error { _, err := svc.SetTopicProgress(ctx, teacherA, s.b, mathTopic, true, nil); return err },
		"A marks 10-A English":     func() error { _, err := svc.SetTopicProgress(ctx, teacherA, s.a, engTopic, true, nil); return err },
		"A reads 10-B Mathematics": func() error { _, err := svc.GetSectionCourseSyllabus(ctx, teacherA, s.b, s.math, nil); return err },
		"A marks a 10-B chapter": func() error {
			_, err := svc.SetUnitProgress(ctx, teacherA, s.b, mustUnitOf(t, pool, mathTopic), true)
			return err
		},
	} {
		if err := call(); !errors.Is(err, ErrNotAssigned) {
			t.Errorf("%s: %v, want ErrNotAssigned", name, err)
		}
	}
	// A timetable slot is a teaching assignment too
	mark(t, svc, teacherB, s.a, engTopic, true)
	mark(t, svc, teacherB, s.b, mathTopic, true)

	classes := func(actor Actor) []string {
		resp, err := svc.ListTeachingClasses(ctx, actor, nil)
		if err != nil {
			t.Fatalf("teaching classes: %v", err)
		}
		var out []string
		for _, c := range resp.Classes {
			out = append(out, fmt.Sprintf("%s/%s/%d periods/%d of %d chapters/%v%%",
				c.SectionName, c.CourseCode, c.PeriodsPerWeek, c.CompletedUnits, c.TotalUnits, c.Progress.CompletionPercentage))
		}
		return out
	}
	if got := strings.Join(classes(teacherA), " "); got != "A/MATH/6 periods/1 of 1 chapters/100%" {
		t.Errorf("teacher A's classes: %s", got)
	}
	// Three timetabled English periods; Mathematics in 10-B by assignment (4 a week by default)
	if got := strings.Join(classes(teacherB), " "); got != "A/ENG/3 periods/1 of 1 chapters/100% B/MATH/4 periods/1 of 1 chapters/100%" {
		t.Errorf("teacher B's classes: %s", got)
	}
	// An administrator gets every pair: 10-A and 10-B in both courses (Grade 9
	// has neither a teacher nor a blueprint)
	if got := classes(s.adminActor()); len(got) != 4 {
		t.Errorf("administrator's classes: %v", got)
	}
	if _, err := svc.ListTeachingClasses(ctx, s.actor(roleStaff, s.staff), nil); !errors.Is(err, ErrDeliveryOnly) {
		t.Errorf("staff teaching list: %v", err)
	}

	// Staff may read a checklist but not change it
	view, err := svc.GetSectionCourseSyllabus(ctx, s.actor(roleStaff, s.staff), s.b, s.math, &s.term)
	if err != nil || view.CanEdit {
		t.Fatalf("staff view: %+v, %v", view, err)
	}
	if _, err := svc.SetTopicProgress(ctx, s.actor(roleStaff, s.staff), s.a, mathTopic, true, nil); !errors.Is(err, ErrDeliveryOnly) {
		t.Errorf("staff marks: %v", err)
	}
	if _, err := svc.GetSectionCourseSyllabus(ctx, s.actor(roleStudent, s.studentUser), s.a, s.math, nil); !errors.Is(err, ErrDeliveryOnly) {
		t.Errorf("student reads a checklist: %v", err)
	}
	if _, err := svc.GetSectionCourseSyllabus(ctx, s.adminActor(), s.a, s.math, &s.nextTerm); !errors.Is(err, ErrInvalidReference) {
		t.Errorf("checklist in another term: %v", err)
	}
}

func mustUnitOf(t *testing.T, pool *pgxpool.Pool, topicID int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), "SELECT unit_id FROM syllabus_topics WHERE id = $1", topicID).Scan(&id); err != nil {
		t.Fatalf("unit of topic: %v", err)
	}
	return id
}

func TestGuardrailsAcrossEntities(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s, other := newSchool(t, pool), newSchool(t, pool)
	ctx := context.Background()
	admin := s.adminActor()

	g10Topic := topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.math, "Trigonometry"), "Ratios", 1)
	g9Unit := unit(t, svc, s, s.term, s.g9, s.math, "Grade 9 Numbers")
	g9Topic := topic(t, svc, s, g9Unit, "Integers", 1)
	nextUnit := unit(t, svc, s, s.nextTerm, s.g10, s.math, "Next Year")
	nextTopic := topic(t, svc, s, nextUnit, "Preview", 1)
	foreignUnit := unit(t, svc, other, other.term, other.g10, other.math, "Theirs")
	foreignTopic := topic(t, svc, other, foreignUnit, "Their Topic", 1)

	type guardCase struct {
		name string
		call func() error
		want error
	}
	cases := []guardCase{
		{"a Grade 9 topic in a Grade 10 section", func() error { _, err := svc.SetTopicProgress(ctx, admin, s.a, g9Topic, true, nil); return err }, ErrCurriculumMismatch},
		{"a Grade 9 chapter in a Grade 10 section", func() error { _, err := svc.SetUnitProgress(ctx, admin, s.a, g9Unit, true); return err }, ErrCurriculumMismatch},
		{"next term's topic in this term's section", func() error { _, err := svc.SetTopicProgress(ctx, admin, s.a, nextTopic, true, nil); return err }, ErrCurriculumMismatch},
		{"an archived section", func() error { _, err := svc.SetTopicProgress(ctx, admin, s.archived, g10Topic, true, nil); return err }, ErrSectionArchived},
		{"another school's topic", func() error { _, err := svc.SetTopicProgress(ctx, admin, s.a, foreignTopic, true, nil); return err }, ErrTopicNotFound},
		{"another school's section", func() error { _, err := svc.SetTopicProgress(ctx, admin, other.a, g10Topic, true, nil); return err }, ErrSectionNotFound},
		{"a topic under another school's chapter", func() error {
			_, err := svc.CreateTopic(ctx, admin, foreignUnit, TopicInput{Title: "Hijack", EstimatedPeriods: 1})
			return err
		}, ErrUnitNotFound},
		{"a chapter for another school's course", func() error {
			_, err := svc.CreateUnit(ctx, admin, CreateUnitRequest{AcademicTermID: s.term, GradeID: s.g10, CourseID: other.math, UnitDetails: UnitDetails{Title: "x"}})
			return err
		}, ErrInvalidReference},
		{"a chapter for another school's grade", func() error {
			_, err := svc.CreateUnit(ctx, admin, CreateUnitRequest{AcademicTermID: s.term, GradeID: other.g10, CourseID: s.math, UnitDetails: UnitDetails{Title: "x"}})
			return err
		}, ErrInvalidReference},
		{"a chapter in another school's term", func() error {
			_, err := svc.CreateUnit(ctx, admin, CreateUnitRequest{AcademicTermID: other.term, GradeID: s.g10, CourseID: s.math, UnitDetails: UnitDetails{Title: "x"}})
			return err
		}, ErrInvalidReference},
		{"a chapter in an archived term", func() error {
			_, err := svc.CreateUnit(ctx, admin, CreateUnitRequest{AcademicTermID: s.oldTerm, GradeID: s.g10, CourseID: s.math, UnitDetails: UnitDetails{Title: "x"}})
			return err
		}, ErrTermArchived},
		{"editing another school's chapter", func() error {
			_, err := svc.UpdateUnit(ctx, admin, foreignUnit, UnitDetails{Title: "Mine now"})
			return err
		}, ErrUnitNotFound},
		{"deleting another school's topic", func() error { _, err := svc.DeleteTopic(ctx, admin, foreignTopic); return err }, ErrTopicNotFound},
		{"a target date outside the term", func() error {
			in := TopicInput{Title: "Late", EstimatedPeriods: 1, TargetDate: pgDate(time.Date(2027, time.July, 1, 0, 0, 0, 0, time.UTC))}
			_, err := svc.UpdateTopic(ctx, admin, g10Topic, in)
			return err
		}, ErrInvalidReference},
		{"reading another school's grade", func() error { _, err := svc.GetCurriculum(ctx, admin, &s.term, &other.g10, &s.math); return err }, ErrInvalidReference},
	}
	for _, role := range []string{roleTeacher, roleStaff, roleStudent, roleParent} {
		actor := s.actor(role, s.admin)
		cases = append(cases,
			guardCase{role + " creates a chapter", func() error {
				_, err := svc.CreateUnit(ctx, actor, CreateUnitRequest{AcademicTermID: s.term, GradeID: s.g10, CourseID: s.math, UnitDetails: UnitDetails{Title: "x"}})
				return err
			}, ErrAdminOnly},
			guardCase{role + " copies a term", func() error {
				_, err := svc.CopyCurriculum(ctx, actor, CopyCurriculumRequest{SourceTermID: s.term, TargetTermID: s.nextTerm})
				return err
			}, ErrAdminOnly},
		)
	}
	for _, c := range cases {
		if err := c.call(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	// Nothing leaked into the other school
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM syllabus_topic_progress WHERE institution_id = $1", other.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("other school's progress rows: %d, %v", n, err)
	}
}

func TestLearnersSeeTheirOwnSection(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	teacherA, teacherB := s.actor(roleTeacher, s.teacherA), s.actor(roleTeacher, s.teacherB)

	u1 := unit(t, svc, s, s.term, s.g10, s.math, "Numbers")
	m1 := topic(t, svc, s, u1, "Counting", 1)
	m2 := topic(t, svc, s, u1, "Primes", 1)
	m3 := topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.math, "Algebra"), "Equations", 2)
	e1 := topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.eng, "Poetry"), "Imagery", 1)

	mark(t, svc, teacherA, s.a, m1, true)
	mark(t, svc, teacherA, s.a, m2, true)
	mark(t, svc, teacherB, s.a, e1, true)
	mark(t, svc, teacherB, s.b, m3, true) // section B is ahead in Algebra only

	student := s.actor(roleStudent, s.studentUser)
	// A student always sees their own section, whatever student_id says
	resp, err := svc.GetLearnerSyllabus(ctx, student, &s.studentB)
	if err != nil {
		t.Fatalf("student view: %v", err)
	}
	if resp.Student.ID != s.studentA || resp.Section == nil || resp.Section.ID != s.a || resp.Wards != nil {
		t.Fatalf("student view is for %+v in %+v", resp.Student, resp.Section)
	}
	if len(resp.Subjects) != 2 || resp.Subjects[0].CourseCode != "ENG" || resp.Subjects[1].CourseCode != "MATH" {
		t.Fatalf("subjects: %+v", resp.Subjects)
	}
	wantProgress(t, "English", resp.Subjects[0].Progress, 1, 1, 1, 1, 100)
	wantProgress(t, "Mathematics", resp.Subjects[1].Progress, 3, 2, 4, 2, 50)
	wantProgress(t, "overall", resp.Summary.Progress, 4, 3, 5, 3, 60)
	if resp.Summary.TotalUnits != 3 || resp.Summary.CompletedUnits != 2 || resp.Summary.ActiveSubjects != 2 {
		t.Errorf("summary: %+v", resp.Summary)
	}
	if got := resp.Subjects[1].TeacherNames; len(got) != 1 || got[0] != "Asha Maths" {
		t.Errorf("maths teachers: %v", got)
	}
	if resp.Subjects[0].PeriodsPerWeek != 3 || resp.Subjects[1].PeriodsPerWeek != 6 {
		t.Errorf("periods: %d, %d", resp.Subjects[0].PeriodsPerWeek, resp.Subjects[1].PeriodsPerWeek)
	}
	// The learner view and the oversight agree
	wantProgress(t, "oversight", oversightItem(t, svc, s, s.a, s.math).Progress, 3, 2, 4, 2, 50)

	parent := s.actor(roleParent, s.parent)
	// By default a parent sees their first child placed in a section: the
	// unplaced child sorts first but has nothing to show
	resp, err = svc.GetLearnerSyllabus(ctx, parent, nil)
	if err != nil || resp.Student.ID != s.studentA || len(resp.Wards) != 2 {
		t.Fatalf("parent default: %+v, %v", resp, err)
	}
	wantProgress(t, "parent's view", resp.Summary.Progress, 4, 3, 5, 3, 60)
	resp, err = svc.GetLearnerSyllabus(ctx, parent, &s.loose)
	if err != nil || resp.Section != nil || resp.Term != nil || len(resp.Subjects) != 0 {
		t.Fatalf("unplaced child: %+v, %v", resp, err)
	}
	_, err = svc.GetLearnerSyllabus(ctx, parent, &s.studentB)
	if !errors.Is(err, ErrInvalidReference) || !strings.Contains(err.Error(), "not one of your children") {
		t.Fatalf("someone else's child: %v", err)
	}
	if _, err := svc.GetLearnerSyllabus(ctx, s.actor(roleParent, s.childless), nil); !errors.Is(err, ErrNoLearner) {
		t.Fatalf("parent without children: %v", err)
	}
	if _, err := svc.GetLearnerSyllabus(ctx, s.adminActor(), &s.studentA); !errors.Is(err, ErrLearnerOnly) {
		t.Fatalf("administrator in the learner view: %v", err)
	}

	// Section B's progress is its own: Algebra only, 2 of 5 periods
	var bUser int64
	if err := pool.QueryRow(ctx, "SELECT user_id FROM students WHERE id = $1", s.studentB).Scan(&bUser); err != nil {
		t.Fatalf("student B: %v", err)
	}
	resp, err = svc.GetLearnerSyllabus(ctx, s.actor(roleStudent, bUser), nil)
	if err != nil {
		t.Fatalf("student B view: %v", err)
	}
	wantProgress(t, "section B", resp.Summary.Progress, 4, 1, 5, 2, 40)
}

func TestCopyCurriculumIsTransactionalAndIdempotent(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s, other := newSchool(t, pool), newSchool(t, pool)
	ctx := context.Background()
	admin := s.adminActor()

	math := unit(t, svc, s, s.term, s.g10, s.math, "Real Numbers")
	if _, err := svc.CreateTopic(ctx, admin, math, TopicInput{
		Title: "Primes", EstimatedPeriods: 3, TargetDate: pgDate(time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)),
	}); err != nil {
		t.Fatalf("dated topic: %v", err)
	}
	topic(t, svc, s, math, "Euclid", 1)
	topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.math, "Polynomials"), "Zeroes", 2)
	topic(t, svc, s, unit(t, svc, s, s.term, s.g10, s.eng, "Poetry"), "Imagery", 1)
	topic(t, svc, s, unit(t, svc, s, s.term, s.g9, s.math, "Integers"), "Signs", 1)
	// The target already has a Grade 9 Mathematics chapter, which must survive untouched
	kept := unit(t, svc, s, s.nextTerm, s.g9, s.math, "Hand-made")

	resp, err := svc.CopyCurriculum(ctx, admin, CopyCurriculumRequest{SourceTermID: s.term, TargetTermID: s.nextTerm})
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if resp.CopiedUnits != 3 || resp.CopiedTopics != 4 || len(resp.CopiedCourses) != 2 || len(resp.SkippedCourses) != 1 ||
		resp.SkippedCourses[0].GradeID != s.g9 {
		t.Fatalf("copy report: %+v", resp)
	}
	cur, err := svc.GetCurriculum(ctx, admin, &s.nextTerm, &s.g10, &s.math)
	if err != nil {
		t.Fatalf("copied curriculum: %v", err)
	}
	if len(cur.Units) != 2 || cur.Units[0].Title != "Real Numbers" || cur.Units[0].Topics[0].Title != "Primes" ||
		cur.Units[0].Topics[0].EstimatedPeriods != 3 || cur.TotalPeriods != 6 {
		t.Fatalf("copied blueprint: %+v", cur.Units)
	}
	// Dates move by the year between the terms' starts
	if d := cur.Units[0].Topics[0].TargetDate; d == nil || *d != "2027-07-15" {
		t.Fatalf("shifted target date: %v", d)
	}
	g9, err := svc.GetCurriculum(ctx, admin, &s.nextTerm, &s.g9, &s.math)
	if err != nil || len(g9.Units) != 1 || g9.Units[0].ID != kept {
		t.Fatalf("existing blueprint was touched: %+v, %v", g9.Units, err)
	}

	// Again: everything is there already
	again, err := svc.CopyCurriculum(ctx, admin, CopyCurriculumRequest{SourceTermID: s.term, TargetTermID: s.nextTerm})
	if err != nil || again.CopiedUnits != 0 || again.CopiedTopics != 0 || len(again.SkippedCourses) != 3 {
		t.Fatalf("second copy: %+v, %v", again, err)
	}

	// One grade and course only, into a short term a shifted date falls outside of
	var short int32
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, status)
		VALUES ($1, 'Summer', 'SUM', '2026-06-08', '2026-07-10', 'upcoming') RETURNING id`, s.id).Scan(&short); err != nil {
		t.Fatalf("short term: %v", err)
	}
	only, err := svc.CopyCurriculum(ctx, admin, CopyCurriculumRequest{SourceTermID: s.term, TargetTermID: short, GradeID: &s.g10, CourseID: &s.math})
	if err != nil || only.CopiedUnits != 2 || len(only.CopiedCourses) != 1 {
		t.Fatalf("scoped copy: %+v, %v", only, err)
	}
	summer, err := svc.GetCurriculum(ctx, admin, &short, &s.g10, &s.math)
	if err != nil || summer.Units[0].Topics[0].TargetDate != nil {
		t.Fatalf("a date past the term's end must be dropped: %+v, %v", summer.Units, err)
	}
	if len(summer.Coverage) != 1 {
		t.Fatalf("scoped copy took more than one blueprint: %+v", summer.Coverage)
	}

	for name, req := range map[string]CopyCurriculumRequest{
		"into an archived term":   {SourceTermID: s.term, TargetTermID: s.oldTerm},
		"from another school":     {SourceTermID: other.term, TargetTermID: s.nextTerm},
		"into another school":     {SourceTermID: s.term, TargetTermID: other.nextTerm},
		"another school's grade":  {SourceTermID: s.term, TargetTermID: s.nextTerm, GradeID: &other.g10},
		"another school's course": {SourceTermID: s.term, TargetTermID: s.nextTerm, CourseID: &other.math},
	} {
		if _, err := svc.CopyCurriculum(ctx, admin, req); err == nil {
			t.Errorf("copy %s: accepted", name)
		}
	}
	var otherUnits int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM syllabus_units WHERE institution_id = $1", other.id).Scan(&otherUnits); err != nil || otherUnits != 0 {
		t.Fatalf("other school's chapters: %d, %v", otherUnits, err)
	}
}

func TestReorderNeedsTheWholeList(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s, other := newSchool(t, pool), newSchool(t, pool)
	ctx := context.Background()
	admin := s.adminActor()

	a := unit(t, svc, s, s.term, s.g10, s.math, "A")
	b := unit(t, svc, s, s.term, s.g10, s.math, "B")
	c := unit(t, svc, s, s.term, s.g10, s.math, "C")
	theirs := unit(t, svc, other, other.term, other.g10, other.math, "Theirs")
	req := ReorderUnitsRequest{AcademicTermID: s.term, GradeID: s.g10, CourseID: s.math}

	req.UnitIDs = []int64{c, a, b}
	resp, err := svc.ReorderUnits(ctx, admin, req)
	if err != nil {
		t.Fatalf("reorder: %v", err)
	}
	var order []string
	for _, u := range resp.Units {
		order = append(order, fmt.Sprintf("%s%d", u.Title, u.SortOrder))
	}
	if got := strings.Join(order, " "); got != "C1 A2 B3" {
		t.Fatalf("order: %s", got)
	}
	req.UnitIDs = []int64{a, b}
	if _, err := svc.ReorderUnits(ctx, admin, req); !errors.Is(err, ErrOrderChanged) {
		t.Fatalf("partial list: %v", err)
	}
	req.UnitIDs = []int64{c, a, b, theirs}
	if _, err := svc.ReorderUnits(ctx, admin, req); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("another school's chapter: %v", err)
	}
	req.UnitIDs = []int64{c, a, b}
	req.AcademicTermID = s.oldTerm
	if _, err := svc.ReorderUnits(ctx, admin, req); !errors.Is(err, ErrTermArchived) {
		t.Fatalf("archived term: %v", err)
	}

	t1, t2, t3 := topic(t, svc, s, a, "one", 1), topic(t, svc, s, a, "two", 1), topic(t, svc, s, a, "three", 1)
	resp, err = svc.ReorderTopics(ctx, admin, ReorderTopicsRequest{UnitID: a, TopicIDs: []int64{t3, t1, t2}})
	if err != nil {
		t.Fatalf("reorder topics: %v", err)
	}
	var topics []string
	for _, tp := range resp.Units[1].Topics {
		topics = append(topics, tp.Title)
	}
	if got := strings.Join(topics, " "); got != "three one two" {
		t.Fatalf("topic order: %s", got)
	}
	if _, err := svc.ReorderTopics(ctx, admin, ReorderTopicsRequest{UnitID: b, TopicIDs: []int64{t1}}); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("topics of another chapter: %v", err)
	}
	if _, err := svc.ReorderTopics(ctx, admin, ReorderTopicsRequest{UnitID: theirs, TopicIDs: []int64{t1}}); !errors.Is(err, ErrUnitNotFound) {
		t.Fatalf("another school's chapter: %v", err)
	}
}

// Under crm_app, row-level security keeps every institution's syllabus to
// itself even for queries that forget to filter by institution.
func TestRowLevelSecurityIsolatesSyllabus(t *testing.T) {
	owner := openTestDB(t)
	app := openAppPool(t)
	ownerSvc := NewService(owner)
	a, b := newSchool(t, owner), newSchool(t, owner)
	bTopic := topic(t, ownerSvc, b, unit(t, ownerSvc, b, b.term, b.g10, b.math, "B's chapter"), "B's topic", 1)
	mark(t, ownerSvc, b.adminActor(), b.a, bTopic, true)
	aTopic := topic(t, ownerSvc, a, unit(t, ownerSvc, a, a.term, a.g10, a.math, "A's chapter"), "A's topic", 1)

	ctxA := tenant.WithInstitution(context.Background(), a.id)
	svc := NewService(app)
	for _, table := range []string{"syllabus_units", "syllabus_topics", "syllabus_topic_progress"} {
		var n int
		if err := app.QueryRow(ctxA, "SELECT COUNT(*) FROM "+table+" WHERE institution_id = $1", b.id).Scan(&n); err != nil || n != 0 {
			t.Errorf("A reads %d of B's %s rows (%v)", n, table, err)
		}
	}
	// A's service works end to end under row-level security
	resp, err := svc.SetTopicProgress(ctxA, a.adminActor(), a.a, aTopic, true, nil)
	if err != nil {
		t.Fatalf("A marks its own topic: %v", err)
	}
	wantProgress(t, "A's own progress", resp.Progress, 1, 1, 1, 1, 100)
	// Asked for B's records as A, the service finds nothing
	if _, err := svc.SetTopicProgress(ctxA, a.adminActor(), b.a, bTopic, false, nil); !errors.Is(err, ErrTopicNotFound) {
		t.Errorf("A unmarks B's topic: %v", err)
	}
	// Even an actor naming B, on a connection scoped to A, reaches nothing of B's
	if _, err := svc.SetTopicProgress(ctxA, b.adminActor(), b.a, bTopic, false, nil); !errors.Is(err, ErrTopicNotFound) {
		t.Errorf("B's actor on A's connection: %v", err)
	}
	if got, err := svc.GetCurriculum(ctxA, b.adminActor(), &b.term, &b.g10, &b.math); err == nil {
		t.Errorf("B's curriculum read on A's connection: %+v", got)
	}
	// Even naming B's institution in a write is refused by the policy
	var pgErr *pgconn.PgError
	_, err = app.Exec(ctxA, `
		INSERT INTO syllabus_units (institution_id, academic_term_id, grade_id, course_id, title)
		VALUES ($1, $2, $3, $4, 'Hijack')`, b.id, b.term, b.g10, b.math)
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("insert into B: %v, want a row-level security violation", err)
	}
	tag, err := app.Exec(ctxA, "UPDATE syllabus_topic_progress SET is_completed = FALSE WHERE institution_id = $1", b.id)
	if err != nil || tag.RowsAffected() != 0 {
		t.Errorf("update of B's progress touched %d rows (%v)", tag.RowsAffected(), err)
	}
	tag, err = app.Exec(ctxA, "DELETE FROM syllabus_topics WHERE institution_id = $1", b.id)
	if err != nil || tag.RowsAffected() != 0 {
		t.Errorf("delete of B's topics touched %d rows (%v)", tag.RowsAffected(), err)
	}
	// Without an institution, the tables read as empty
	var n int
	if err := app.QueryRow(context.Background(), "SELECT COUNT(*) FROM syllabus_units WHERE institution_id = ANY($1)", []int32{a.id, b.id}).Scan(&n); err != nil || n != 0 {
		t.Errorf("an unscoped connection sees %d chapters (%v)", n, err)
	}
	// B's progress is intact
	if err := owner.QueryRow(context.Background(), "SELECT COUNT(*) FROM syllabus_topic_progress WHERE institution_id = $1 AND is_completed", b.id).Scan(&n); err != nil || n != 1 {
		t.Errorf("B's progress: %d rows (%v)", n, err)
	}
}

// CompletionPercentage is exactly PostgreSQL's ROUND(c * 100.0 / t, 1).
func TestCompletionPercentageMatchesPostgres(t *testing.T) {
	pool := openTestDB(t)
	rows, err := pool.Query(context.Background(), `
		SELECT c, t, ROUND(c * 100.0 / t, 1)::FLOAT8
		FROM generate_series(1, 400) t, generate_series(0, t) c`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var c, total int
		var want float64
		if err := rows.Scan(&c, &total, &want); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if got := CompletionPercentage(c, total); got != want {
			t.Fatalf("CompletionPercentage(%d, %d) = %v, PostgreSQL says %v", c, total, got, want)
		}
		checked++
	}
	if checked < 80000 {
		t.Fatalf("checked only %d pairs", checked)
	}
}

func TestDemoSeedIsIdempotentAndNeverOverwrites(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	demo, plain := newSchool(t, pool), newSchool(t, pool)
	ctx := tenant.System(context.Background())
	now := time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)

	// Grade 9 already has a hand-made Mathematics blueprint: it is left alone
	manual := unit(t, svc, demo, demo.term, demo.g9, demo.math, "Hand-made")
	created, err := svc.seedDemoSyllabus(ctx, []string{demo.domain}, now)
	if err != nil || created == 0 {
		t.Fatalf("seed: %d, %v", created, err)
	}
	cov, err := svc.GetCurriculum(ctx, demo.adminActor(), &demo.term, &demo.g9, &demo.math)
	if err != nil || len(cov.Units) != 1 || cov.Units[0].ID != manual {
		t.Fatalf("hand-made blueprint: %+v, %v", cov.Units, err)
	}
	// Grade 10 Mathematics and English, and Grade 9 English, are seeded
	if len(cov.Coverage) != 4 {
		t.Fatalf("coverage after seeding: %+v", cov.Coverage)
	}

	over, err := svc.GetOversight(ctx, demo.adminActor(), &demo.term, &demo.g10, nil)
	if err != nil {
		t.Fatalf("oversight: %v", err)
	}
	for _, it := range over.Items {
		p := it.Progress
		if p.TotalTopics < 10 || p.CompletedTopics == 0 || p.CompletedTopics >= p.TotalTopics {
			t.Errorf("%s %s: seeded progress %+v is not partial", it.SectionName, it.CourseCode, p)
		}
		if it.LastCompletedAt == nil || it.LastCompletedAt.After(now) {
			t.Errorf("%s %s: last covered %v", it.SectionName, it.CourseCode, it.LastCompletedAt)
		}
	}
	var archivedRows, futureTargets int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM syllabus_topic_progress WHERE section_id = $1", demo.archived).Scan(&archivedRows); err != nil || archivedRows != 0 {
		t.Fatalf("archived section was seeded: %d, %v", archivedRows, err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM syllabus_topics tp JOIN syllabus_units u ON u.id = tp.unit_id
		WHERE u.institution_id = $1 AND (tp.target_date < '2026-06-01' OR tp.target_date > '2027-05-31')`, demo.id).Scan(&futureTargets); err != nil || futureTargets != 0 {
		t.Fatalf("target dates outside the term: %d, %v", futureTargets, err)
	}

	// A teacher clears their section's progress; restarting must not bring it back
	if _, err := pool.Exec(ctx, "DELETE FROM syllabus_topic_progress WHERE section_id = $1", demo.a); err != nil {
		t.Fatalf("clear: %v", err)
	}
	again, err := svc.seedDemoSyllabus(ctx, []string{demo.domain}, now)
	if err != nil || again != 0 {
		t.Fatalf("second seed created %d records (%v)", again, err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM syllabus_topic_progress WHERE section_id = $1", demo.a).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cleared progress came back: %d rows (%v)", n, err)
	}
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM syllabus_units WHERE institution_id = $1", plain.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a non-demo institution was seeded: %d chapters (%v)", n, err)
	}
}

package homework

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/announcements"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// ist is the zone the fixtures' due times are written in (UTC+05:30).
var ist = time.FixedZone("IST", 330*60)

// school is a throwaway institution:
//   - this year's term, Grade 10 with sections A (class teacher: teacher A)
//     and B (teacher B), Mathematics
//   - students: two in 10-A (A1, A2), one in 10-B (B1)
//   - guardians: one of A1, and one of both A1 and B1
//   - one account per default role, each holding its role
type school struct {
	id                         int32
	roles                      map[string]int32
	term                       int32
	g10                        int32
	sa, sb                     int64
	math                       int32
	admin, staff, coordinator  int64
	teacherA, teacherB         int64
	stuA1, stuA2, stuB1        int64
	stuA1User, stuA2User       int64
	stuB1User                  int64
	parentA, parentMulti, lone int64
}

func (c school) actor(slug string, user int64) Actor {
	return Actor{InstitutionID: c.id, UserID: user, RoleID: c.roles[slug], Role: slug, Permissions: role.DefaultPermissionsFor(slug)}
}
func (c school) manager() Actor           { return c.actor("admin", c.admin) }
func (c school) teacher(user int64) Actor { return c.actor("teacher", user) }
func (c school) student(user int64) Actor { return c.actor("student", user) }
func (c school) parent(user int64) Actor  { return c.actor("parent", user) }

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
	cfg.MaxConns = 6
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

// setup is the owner's pool for fixtures and assertions, and the service
// (connected as crm_app, its files in memory, its alerts raised as the
// router wires them).
func setup(t *testing.T) (*pgxpool.Pool, *Service, *storage.MemoryStore) {
	t.Helper()
	owner := openTestDB(t)
	app := openAppPool(t)
	store := storage.NewMemoryStore()
	svc := NewService(app, store, Limits{})
	n := announcements.NewService(app)
	targets := func(in []TargetRef) []announcements.TargetRef {
		out := make([]announcements.TargetRef, len(in))
		for i, t := range in {
			out[i] = announcements.TargetRef{Type: t.Type, ID: t.ID}
		}
		return out
	}
	svc.SetOnAssignmentPublished(func(ctx context.Context, q *db.Queries, hn AssignmentNotice) error {
		return n.NotifyHomeworkAssignment(ctx, q, announcements.HomeworkAssignmentNotice{
			InstitutionID: hn.InstitutionID, AssignmentID: hn.AssignmentID, AssignmentType: hn.AssignmentType,
			Title: hn.Title, CourseName: hn.CourseName, DueAt: hn.DueAt, UTCOffsetMinutes: hn.UTCOffsetMinutes,
			AudienceType: hn.AudienceType, Targets: targets(hn.Targets), DueChanged: hn.DueChanged, SyncOnly: hn.SyncOnly, By: hn.By,
		})
	})
	svc.SetOnAssignmentWithdrawn(n.WithdrawHomeworkAssignment)
	svc.SetOnFeedback(func(ctx context.Context, q *db.Queries, fn FeedbackNotice) error {
		return n.NotifyHomeworkFeedback(ctx, q, announcements.HomeworkFeedbackNotice{
			InstitutionID: fn.InstitutionID, AssignmentID: fn.AssignmentID, SubmissionID: fn.SubmissionID,
			StudentID: fn.StudentID, AssignmentTitle: fn.AssignmentTitle, CourseName: fn.CourseName,
			Returned: fn.Returned, Marks: fn.Marks, MaxMarks: fn.MaxMarks, By: fn.By,
		})
	})
	svc.SetOnResourcePublished(func(ctx context.Context, q *db.Queries, rn ResourceNotice) error {
		return n.NotifyLearningResource(ctx, q, announcements.LearningResourceNotice{
			InstitutionID: rn.InstitutionID, ResourceID: rn.ResourceID, ResourceType: rn.ResourceType,
			Title: rn.Title, CourseName: rn.CourseName, AudienceType: rn.AudienceType, Targets: targets(rn.Targets), SyncOnly: rn.SyncOnly, By: rn.By,
		})
	})
	svc.SetOnResourceWithdrawn(n.WithdrawLearningResource)
	return owner, svc, store
}

func newSchool(t *testing.T, pool *pgxpool.Pool) school {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("hw%d", time.Now().UnixNano())
	domain := tag + ".test"
	c := school{roles: map[string]int32{}}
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
	scan("institution", &c.id, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, domain)
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := pool.Exec(ctx, "DELETE FROM users WHERE institution_id = $1", c.id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM institutions WHERE id = $1", c.id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, slug := range []string{"admin", "staff", "exam_coordinator", "teacher", "student", "parent"} {
		var id int32
		scan("role "+slug, &id, `INSERT INTO roles (institution_id, name, slug) VALUES ($1, $2, $3) RETURNING id`, c.id, "Role "+slug, slug)
		c.roles[slug] = id
	}
	n := 0
	user := func(slug, name string) int64 {
		n++
		var id int64
		scan(name, &id, `INSERT INTO users (institution_id, role_id, full_name, email, role) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			c.id, c.roles[slug], name, fmt.Sprintf("u%d.%s@%s", n, slug, domain), slug)
		return id
	}
	c.admin = user("admin", "Ada Admin")
	c.staff = user("staff", "Sam Staff")
	c.coordinator = user("exam_coordinator", "Cora Coordinator")
	c.teacherA = user("teacher", "Asha Teacher")
	c.teacherB = user("teacher", "Ben Teacher")

	today := time.Now().In(ist)
	scan("term", &c.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, 'This year', 'AYX', $2, $3, TRUE, 'active') RETURNING id`,
		c.id, today.AddDate(0, -3, 0).Format(time.DateOnly), today.AddDate(0, 6, 0).Format(time.DateOnly))
	scan("grade 10", &c.g10, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 10', 'G10', 10) RETURNING id`, c.id)
	section := func(name string, teacher int64) int64 {
		var id int64
		scan("section "+name, &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status, teacher_id)
			VALUES ($1, $2, $3, $4, $5, 'active', $6) RETURNING id`, c.id, c.term, c.g10, name, name[len(name)-1:], teacher)
		return id
	}
	c.sa = section("Grade 10-A", c.teacherA)
	c.sb = section("Grade 10-B", c.teacherB)
	scan("math", &c.math, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, c.id)

	student := func(name string, sec int64) (int64, int64) {
		userID := user("student", name)
		var id int64
		scan("student "+name, &id, `
			INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, c.id, userID, fmt.Sprintf("ADM-%d", userID), c.g10, sec)
		return id, userID
	}
	c.stuA1, c.stuA1User = student("Maya A1", c.sa)
	c.stuA2, c.stuA2User = student("Arun A2", c.sa)
	c.stuB1, c.stuB1User = student("Zoe B1", c.sb)
	parent := func(name string, wards ...int64) int64 {
		userID := user("parent", name)
		var guardian int64
		scan("guardian "+name, &guardian, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '555-0100') RETURNING id`, c.id, userID)
		for _, w := range wards {
			exec("link "+name, `
				INSERT INTO student_guardians (student_id, guardian_id, is_primary)
				VALUES ($1, $2, NOT EXISTS (SELECT 1 FROM student_guardians WHERE student_id = $1 AND is_primary))`, w, guardian)
		}
		return userID
	}
	c.parentA = parent("Pat A1-parent", c.stuA1)
	c.parentMulti = parent("Mo Multi-parent", c.stuA1, c.stuB1)
	c.lone = parent("Lee No-wards")
	return c
}

// dueIn is a due time hours from now, as RFC 3339 in IST.
func dueIn(hours int) string {
	return time.Now().Add(time.Duration(hours) * time.Hour).In(ist).Truncate(time.Minute).Format(time.RFC3339)
}

func forSections(c school, ids ...int64) AssignmentInput {
	targets := make([]TargetRef, len(ids))
	for i, id := range ids {
		targets[i] = TargetRef{Type: TargetSection, ID: id}
	}
	return AssignmentInput{
		Title: "Fractions worksheet", Instructions: "Do questions 1 to 10.", CourseID: c.math,
		AudienceType: AudienceSections, Targets: targets, DueAt: dueIn(72), Status: StatusPublished,
	}
}

func mustAssign(t *testing.T, svc *Service, actor Actor, in AssignmentInput) AssignmentItem {
	t.Helper()
	it, err := svc.CreateAssignment(context.Background(), actor, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return *it
}

// upload stores a small PDF as the actor's.
func upload(t *testing.T, svc *Service, actor Actor, name string) FileUpload {
	t.Helper()
	f, err := svc.Upload(context.Background(), actor, name, bytes.NewReader([]byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n")))
	if err != nil {
		t.Fatalf("upload %s: %v", name, err)
	}
	return *f
}

func fileRef(id int64) []AttachmentInput { return []AttachmentInput{{FileObjectID: &id}} }

func wantErr(t *testing.T, err, want error, what string) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestHomeworkIsTenantIsolated(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	a, b := newSchool(t, owner), newSchool(t, owner)
	it := mustAssign(t, svc, a.teacher(a.teacherA), forSections(a, a.sa))
	f := upload(t, svc, a.student(a.stuA1User), "work.pdf")

	// Another institution's manager sees nothing of it, by id or by list
	if _, err := svc.GetAssignment(ctx, b.manager(), it.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution read the assignment: %v", err)
	}
	if _, err := svc.OpenFile(ctx, b.manager(), f.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution opened the file: %v", err)
	}
	page, err := svc.ListAssignments(ctx, b.manager(), BoardFilter{})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("another institution's board: %+v, %v", page, err)
	}
	if _, err := svc.SetAssignmentStatus(ctx, b.manager(), it.ID, StatusInput{Status: StatusArchived}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution archived the assignment: %v", err)
	}
	// Row-level security holds even for a query that forgets the institution
	app := openAppPool(t)
	err = tenant.WithTenantTx(ctx, app, b.id, func(tx pgx.Tx) error {
		for _, table := range []string{"homework_assignments", "homework_assignment_targets", "file_objects"} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+table+" WHERE institution_id = $1", a.id).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s: %d of another institution's rows visible", table, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("query as another tenant: %v", err)
	}
}

func TestPublishingWritesNoRowPerLearner(t *testing.T) {
	owner, svc, _ := setup(t)
	c := newSchool(t, owner)
	in := forSections(c)
	in.AudienceType, in.Targets = AudienceGrades, []TargetRef{{Type: TargetGrade, ID: int64(c.g10)}}
	it := mustAssign(t, svc, c.manager(), in)
	if n := count(t, owner, "SELECT COUNT(*) FROM homework_submissions WHERE assignment_id = $1", it.ID); n != 0 {
		t.Errorf("publishing wrote %d submissions", n)
	}
	if n := count(t, owner, "SELECT COUNT(*) FROM homework_assignment_targets WHERE assignment_id = $1", it.ID); n != 1 {
		t.Errorf("publishing to a grade wrote %d targets", n)
	}
	if n := count(t, owner, "SELECT COUNT(*) FROM announcements WHERE dedupe_key = $1", fmt.Sprintf("homework_assignment:%d", it.ID)); n != 1 {
		t.Errorf("publishing raised %d alerts", n)
	}
	// Every learner of the grade has it, and their roster shows all three
	for _, u := range []int64{c.stuA1User, c.stuA2User, c.stuB1User} {
		page, err := svc.ListMyAssignments(context.Background(), c.student(u), MyFilter{})
		if err != nil || len(page.Items) != 1 || page.Items[0].LearnerState != StatePending {
			t.Errorf("learner %d: %+v, %v", u, page, err)
		}
	}
	roster, err := svc.ListSubmissions(context.Background(), c.manager(), it.ID, RosterFilter{})
	if err != nil || roster.Summary.Expected != 3 || roster.Summary.Missing != 3 || len(roster.Items) != 3 {
		t.Errorf("roster: %+v, %v", roster, err)
	}
}

func TestTeacherScope(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacherA := c.teacher(c.teacherA)

	grades := forSections(c)
	grades.AudienceType, grades.Targets = AudienceGrades, []TargetRef{{Type: TargetGrade, ID: int64(c.g10)}}
	_, err := svc.CreateAssignment(ctx, teacherA, grades)
	wantErr(t, err, ErrForbidden, "a teacher set work for a whole grade")
	_, err = svc.CreateAssignment(ctx, teacherA, forSections(c, c.sb))
	wantErr(t, err, ErrForbidden, "a teacher set work for a section they do not teach")
	individual := forSections(c)
	individual.AudienceType, individual.Targets = AudienceIndividuals, []TargetRef{{Type: TargetStudent, ID: c.stuB1}}
	_, err = svc.CreateAssignment(ctx, teacherA, individual)
	wantErr(t, err, ErrForbidden, "a teacher set work for a student they do not teach")
	school := ResourceInput{Title: "Handbook", AudienceType: AudienceSchool, ExternalURL: "https://example.org/handbook", Status: ResourcePublished}
	_, err = svc.CreateResource(ctx, teacherA, school)
	wantErr(t, err, ErrForbidden, "a teacher shared with the whole school")

	it := mustAssign(t, svc, teacherA, forSections(c, c.sa))
	// Another teacher reads it on the board but changes none of it
	teacherB := c.teacher(c.teacherB)
	if _, err := svc.GetAssignment(ctx, teacherB, it.ID, nil); err != nil {
		t.Errorf("another teacher cannot read a published assignment: %v", err)
	}
	in := forSections(c, c.sa)
	in.Title = "Hijacked"
	_, err = svc.UpdateAssignment(ctx, teacherB, it.ID, in)
	wantErr(t, err, ErrForbidden, "another teacher edited it")
	_, err = svc.SetAssignmentStatus(ctx, teacherB, it.ID, StatusInput{Status: StatusClosed})
	wantErr(t, err, ErrForbidden, "another teacher closed it")
	wantErr(t, svc.DeleteAssignment(ctx, teacherB, it.ID), ErrForbidden, "another teacher deleted it")
	_, err = svc.ListSubmissions(ctx, teacherB, it.ID, RosterFilter{})
	wantErr(t, err, ErrForbidden, "another teacher read its roster")

	// A draft is its author's alone (and a manager's)
	draft := forSections(c, c.sa)
	draft.Status = StatusDraft
	d := mustAssign(t, svc, teacherA, draft)
	if _, err := svc.GetAssignment(ctx, teacherB, d.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("another teacher read a draft: %v", err)
	}
	if _, err := svc.GetAssignment(ctx, c.student(c.stuA1User), d.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("a learner read a draft: %v", err)
	}
	if _, err := svc.GetAssignment(ctx, c.manager(), d.ID, nil); err != nil {
		t.Errorf("a manager cannot read a draft: %v", err)
	}
	// The exam coordinator reads the board, and sets nothing
	coordinator := c.actor("exam_coordinator", c.coordinator)
	if page, err := svc.ListAssignments(ctx, coordinator, BoardFilter{}); err != nil || len(page.Items) != 1 {
		t.Errorf("coordinator's board: %+v, %v", page, err)
	}
	_, err = svc.CreateAssignment(ctx, coordinator, forSections(c, c.sa))
	wantErr(t, err, ErrForbidden, "the coordinator set homework")
	// A manager changes anyone's, and staff manage too
	in.Title = "Fractions, revised"
	if _, err := svc.UpdateAssignment(ctx, c.actor("staff", c.staff), it.ID, in); err != nil {
		t.Errorf("staff cannot edit it: %v", err)
	}
}

func TestSubmissionDeadlines(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	learner := c.student(c.stuA1User)
	text := SubmissionInput{TextResponse: "My answers."}

	strict := mustAssign(t, svc, teacher, forSections(c, c.sa))
	late := forSections(c, c.sa)
	allow := true
	cutoff := time.Now().Add(96 * time.Hour).In(ist).Truncate(time.Minute).Format(time.RFC3339)
	late.Title, late.AllowLateSubmissions, late.LateCutoffAt = "Late allowed", &allow, &cutoff
	lenient := mustAssign(t, svc, teacher, late)

	real := svc.now
	t.Cleanup(func() { svc.now = real })
	svc.now = func() time.Time { return real().Add(80 * time.Hour) }
	_, err := svc.SaveSubmission(ctx, learner, strict.ID, text)
	wantErr(t, err, ErrInvalidState, "handed in past the deadline")
	got, err := svc.SaveSubmission(ctx, learner, lenient.ID, text)
	if err != nil {
		t.Fatalf("late submission refused: %v", err)
	}
	if got.Submission == nil || !got.Submission.IsLate || got.Submission.Status != SubmissionSubmitted {
		t.Errorf("late submission: %+v", got.Submission)
	}
	svc.now = func() time.Time { return real().Add(100 * time.Hour) }
	_, err = svc.SaveSubmission(ctx, c.student(c.stuA2User), lenient.ID, text)
	wantErr(t, err, ErrInvalidState, "handed in past the cutoff")

	// A closed assignment takes nothing, and work cannot be handed in to
	// one that takes none
	svc.now = real
	if _, err := svc.SetAssignmentStatus(ctx, teacher, strict.ID, StatusInput{Status: StatusClosed}); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, err = svc.SaveSubmission(ctx, c.student(c.stuA2User), strict.ID, text)
	wantErr(t, err, ErrInvalidState, "handed in to a closed assignment")
	info := forSections(c, c.sa)
	info.Title, info.SubmissionMode = "Read chapter 4", ModeNone
	none := mustAssign(t, svc, teacher, info)
	_, err = svc.SaveSubmission(ctx, learner, none.ID, text)
	wantErr(t, err, ErrInvalidState, "handed in to an assignment without submissions")

	// A draft whose due time has passed is published neither by an edit
	// that keeps that time nor by the status endpoint
	expired := forSections(c, c.sa)
	expired.Title, expired.Status = "Expired draft", StatusDraft
	draft := mustAssign(t, svc, teacher, expired)
	svc.now = func() time.Time { return real().Add(80 * time.Hour) }
	expired.Status = StatusPublished
	_, err = svc.UpdateAssignment(ctx, teacher, draft.ID, expired)
	wantErr(t, err, ErrValidation, "published an expired draft by editing it")
	_, err = svc.SetAssignmentStatus(ctx, teacher, draft.ID, StatusInput{Status: StatusPublished})
	wantErr(t, err, ErrValidation, "published an expired draft by its status")
	if n := count(t, owner, "SELECT COUNT(*) FROM announcements WHERE dedupe_key = $1", fmt.Sprintf("homework_assignment:%d", draft.ID)); n != 0 {
		t.Errorf("a refused publish raised %d alerts", n)
	}
	// Kept a draft it may still be edited; given a due time ahead, published
	expired.Status = StatusDraft
	if _, err := svc.UpdateAssignment(ctx, teacher, draft.ID, expired); err != nil {
		t.Errorf("editing an expired draft as a draft: %v", err)
	}
	expired.Status, expired.DueAt = StatusPublished, dueIn(120)
	if got, err := svc.UpdateAssignment(ctx, teacher, draft.ID, expired); err != nil || got.Status != StatusPublished {
		t.Errorf("publishing it with a new due time: %+v, %v", got, err)
	}
}

func TestGradedWorkIsLockedUntilReturned(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	learner := c.student(c.stuA1User)
	in := forSections(c, c.sa)
	marks := 20.0
	in.MaxMarks = &marks
	it := mustAssign(t, svc, teacher, in)

	draft, err := svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{Action: ActionDraft, TextResponse: "Half done"})
	if err != nil || draft.Submission.Status != SubmissionDraft || draft.Submission.AttemptCount != 0 {
		t.Fatalf("draft: %+v, %v", draft, err)
	}
	// A draft is the learner's alone
	if _, err := svc.GetSubmission(ctx, teacher, it.ID, draft.Submission.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the teacher read a draft: %v", err)
	}
	sub, err := svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{TextResponse: "All done"})
	if err != nil || sub.Submission.Status != SubmissionSubmitted || sub.Submission.AttemptCount != 1 {
		t.Fatalf("submit: %+v, %v", sub, err)
	}
	_, err = svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{Action: ActionDraft, TextResponse: "Undo"})
	wantErr(t, err, ErrInvalidState, "handed-in work went back to a draft")
	id := sub.Submission.ID

	_, err = svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade})
	wantErr(t, err, ErrValidation, "graded a marked assignment without marks")
	over := 21.0
	_, err = svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade, MarksAwarded: &over})
	wantErr(t, err, ErrValidation, "awarded more than the maximum")
	_, err = svc.GradeSubmission(ctx, c.teacher(c.teacherB), it.ID, id, GradeInput{Action: ActionGrade, MarksAwarded: &marks})
	wantErr(t, err, ErrForbidden, "another teacher graded it")
	_, err = svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionReturn})
	wantErr(t, err, ErrValidation, "returned without feedback")

	score := 17.5
	graded, err := svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade, MarksAwarded: &score, TeacherFeedback: "Good work."})
	if err != nil || graded.Status != SubmissionGraded || graded.MarksAwarded == nil || *graded.MarksAwarded != 17.5 {
		t.Fatalf("grade: %+v, %v", graded, err)
	}
	_, err = svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{TextResponse: "Changed after grading"})
	wantErr(t, err, ErrInvalidState, "graded work changed")
	// The learner and their guardian see the marks
	detail, err := svc.GetAssignment(ctx, c.parent(c.parentA), it.ID, nil)
	if err != nil || detail.Submission == nil || detail.Submission.MarksAwarded == nil || detail.CanSubmit {
		t.Errorf("guardian's view: %+v, %v", detail, err)
	}

	returned, err := svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionReturn, TeacherFeedback: "Show your working."})
	if err != nil || returned.Status != SubmissionReturned {
		t.Fatalf("return: %+v, %v", returned, err)
	}
	mine, err := svc.GetAssignment(ctx, learner, it.ID, nil)
	if err != nil || mine.Submission.MarksAwarded != nil || mine.Assignment.LearnerState != StateReturned || !mine.CanSubmit {
		t.Errorf("returned work as the learner sees it: %+v, %v", mine, err)
	}
	again, err := svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{TextResponse: "With working"})
	if err != nil || again.Submission.Status != SubmissionResubmitted || again.Submission.AttemptCount != 2 {
		t.Fatalf("resubmit: %+v, %v", again, err)
	}
	// Work handed in cannot be deleted with its assignment
	wantErr(t, svc.DeleteAssignment(ctx, teacher, it.ID), ErrInvalidState, "deleted an assignment with work handed in")
}

func TestUnmarkedWorkTakesNoMarks(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa)) // no max_marks: not marked
	sub, err := svc.SaveSubmission(ctx, c.student(c.stuA1User), it.ID, SubmissionInput{TextResponse: "Done"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	id := sub.Submission.ID
	marks := 7.0
	_, err = svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade, MarksAwarded: &marks, TeacherFeedback: "Good"})
	wantErr(t, err, ErrValidation, "awarded marks on an assignment that is not marked")
	zero := 0.0
	_, err = svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade, MarksAwarded: &zero})
	wantErr(t, err, ErrValidation, "awarded zero marks on an assignment that is not marked")
	if n := count(t, owner, "SELECT COUNT(*) FROM homework_submissions WHERE id = $1 AND (status = 'graded' OR marks_awarded IS NOT NULL)", id); n != 0 {
		t.Errorf("a refused grade was stored")
	}
	graded, err := svc.GradeSubmission(ctx, teacher, it.ID, id, GradeInput{Action: ActionGrade, TeacherFeedback: "Good"})
	if err != nil || graded.Status != SubmissionGraded || graded.MarksAwarded != nil {
		t.Errorf("graded with feedback alone: %+v, %v", graded, err)
	}
}

func TestFileOnlyWorkTakesNoLinks(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	in := forSections(c, c.sa)
	in.SubmissionMode = ModeFileOnly
	it := mustAssign(t, svc, c.teacher(c.teacherA), in)
	learner := c.student(c.stuA1User)
	link := AttachmentInput{ExternalURL: "https://example.org/my-work", Label: "My work"}

	_, err := svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{Action: ActionDraft, Attachments: []AttachmentInput{link}})
	wantErr(t, err, ErrValidation, "a link saved in a file-only draft")
	f := upload(t, svc, learner, "work.pdf")
	_, err = svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{Attachments: append(fileRef(f.ID), link)})
	wantErr(t, err, ErrValidation, "a link handed in with a file to a file-only assignment")
	if n := count(t, owner, "SELECT COUNT(*) FROM homework_submissions WHERE assignment_id = $1", it.ID); n != 0 {
		t.Errorf("a refused submission was stored")
	}
	got, err := svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{Attachments: fileRef(f.ID)})
	if err != nil || got.Submission == nil || len(got.Submission.Attachments) != 1 {
		t.Fatalf("hand in the file alone: %+v, %v", got, err)
	}
}

func TestAssignmentDetailCarriesUploadLimits(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	svc.limits.MaxUploadBytes = 5 << 20
	teacher := c.teacher(c.teacherA)
	learner := c.student(c.stuA1User)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa))
	check := func(who string, d *AssignmentDetail, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", who, err)
		}
		if d.MaxUploadBytes != 5<<20 || d.MaxAttachments != MaxAttachments || !slices.Equal(d.AllowedExtensions, storage.AllowedExtensions()) {
			t.Errorf("%s's limits: %d bytes, %d attachments, %v", who, d.MaxUploadBytes, d.MaxAttachments, d.AllowedExtensions)
		}
	}
	d, err := svc.GetAssignment(ctx, learner, it.ID, nil)
	check("the learner", d, err)
	d, err = svc.GetAssignment(ctx, c.parent(c.parentA), it.ID, nil)
	check("the guardian", d, err)
	d, err = svc.GetAssignment(ctx, teacher, it.ID, nil)
	check("the teacher", d, err)
	d, err = svc.SaveSubmission(ctx, learner, it.ID, SubmissionInput{TextResponse: "Done"})
	check("work handed in", d, err)
}

func TestOnlyLearnersHandInTheirOwnWork(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	it := mustAssign(t, svc, c.teacher(c.teacherA), forSections(c, c.sa))
	text := SubmissionInput{TextResponse: "Done"}

	// A guardian never hands in a ward's work, even granted homework.submit
	_, err := svc.SaveSubmission(ctx, c.parent(c.parentA), it.ID, text)
	wantErr(t, err, ErrForbidden, "a guardian handed in work")
	granted := c.parent(c.parentA)
	granted.Permissions = rbac.NewSet(append(granted.Permissions.Slice(), string(rbac.HomeworkSubmit))...)
	_, err = svc.SaveSubmission(ctx, granted, it.ID, text)
	wantErr(t, err, ErrForbidden, "a guardian with homework.submit handed in work")
	// Nor does a teacher or a manager
	staffWithSubmit := c.manager()
	staffWithSubmit.Permissions = rbac.NewSet(append(staffWithSubmit.Permissions.Slice(), string(rbac.HomeworkSubmit))...)
	_, err = svc.SaveSubmission(ctx, staffWithSubmit, it.ID, text)
	wantErr(t, err, ErrForbidden, "a manager handed in work")

	// A guardian follows a ward's homework, and not another child's
	detail, err := svc.GetAssignment(ctx, c.parent(c.parentA), it.ID, nil)
	if err != nil || detail.CanSubmit || detail.Learner == nil || detail.Learner.StudentID != c.stuA1 {
		t.Errorf("guardian's view: %+v, %v", detail, err)
	}
	multi := c.parent(c.parentMulti)
	if _, err := svc.GetAssignment(ctx, multi, it.ID, &c.stuB1); !errors.Is(err, ErrNotFound) {
		t.Errorf("a guardian read homework that is not their ward's: %v", err)
	}
	if _, err := svc.GetAssignment(ctx, multi, it.ID, &c.stuA2); !errors.Is(err, ErrValidation) {
		t.Errorf("a guardian named a child that is not theirs: %v", err)
	}
	page, err := svc.ListMyAssignments(ctx, multi, MyFilter{WardID: &c.stuB1})
	if err != nil || len(page.Items) != 0 || len(page.Wards) != 2 {
		t.Errorf("the other ward's homework: %+v, %v", page, err)
	}
	if page, err := svc.ListMyAssignments(ctx, c.parent(c.lone), MyFilter{}); err != nil || page.Learner != nil || len(page.Items) != 0 {
		t.Errorf("a guardian without wards: %+v, %v", page, err)
	}
}

func TestClassmatesCannotReachEachOthersWork(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa))
	a1 := c.student(c.stuA1User)
	f := upload(t, svc, a1, "answers.pdf")
	sub, err := svc.SaveSubmission(ctx, a1, it.ID, SubmissionInput{Attachments: fileRef(f.ID)})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	// Another section's learner sees neither the assignment nor the work
	b1 := c.student(c.stuB1User)
	if _, err := svc.GetAssignment(ctx, b1, it.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("another section read the assignment: %v", err)
	}
	_, err = svc.SaveSubmission(ctx, b1, it.ID, SubmissionInput{TextResponse: "me too"})
	wantErr(t, err, ErrNotFound, "another section handed in work")
	// A classmate sees the assignment but not the other's file
	for name, actor := range map[string]Actor{
		"a classmate":           c.student(c.stuA2User),
		"another section":       b1,
		"another teacher":       c.teacher(c.teacherB),
		"the exam coordinator":  c.actor("exam_coordinator", c.coordinator),
		"a guardian of another": c.parent(c.lone),
	} {
		if _, err := svc.OpenFile(ctx, actor, f.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s opened the work: %v", name, err)
		}
	}
	for name, actor := range map[string]Actor{
		"the learner":      a1,
		"their guardian":   c.parent(c.parentA),
		"the author":       teacher,
		"a manager":        c.manager(),
		"another guardian": c.parent(c.parentMulti),
	} {
		d, err := svc.OpenFile(ctx, actor, f.ID)
		if err != nil {
			t.Errorf("%s cannot open the work: %v", name, err)
			continue
		}
		d.Body.Close()
	}
	if sub.Submission == nil || len(sub.Submission.Attachments) != 1 {
		t.Errorf("submission attachments: %+v", sub.Submission)
	}
}

func TestUploadsCannotBeHijacked(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa))
	a1, a2 := c.student(c.stuA1User), c.student(c.stuA2User)

	mine := upload(t, svc, a2, "mine.pdf")
	// Until attached, an upload is its uploader's alone
	if _, err := svc.OpenFile(ctx, a1, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another learner opened a pending upload: %v", err)
	}
	if _, err := svc.OpenFile(ctx, c.manager(), mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a manager opened a pending upload: %v", err)
	}
	_, err := svc.SaveSubmission(ctx, a1, it.ID, SubmissionInput{Attachments: fileRef(mine.ID)})
	wantErr(t, err, ErrInvalidTarget, "a learner attached another's upload")
	in := forSections(c, c.sa)
	in.Attachments = fileRef(mine.ID)
	_, err = svc.CreateAssignment(ctx, teacher, in)
	wantErr(t, err, ErrInvalidTarget, "a teacher attached a learner's upload")

	// Once attached, it stays with what holds it
	if _, err := svc.SaveSubmission(ctx, a2, it.ID, SubmissionInput{Attachments: fileRef(mine.ID)}); err != nil {
		t.Fatalf("attach own upload: %v", err)
	}
	res := ResourceInput{Title: "Stolen", AudienceType: AudienceSections, Targets: []TargetRef{{Type: TargetSection, ID: c.sa}}, FileObjectID: &mine.ID}
	_, err = svc.CreateResource(ctx, c.manager(), res)
	wantErr(t, err, ErrInvalidTarget, "a manager re-attached a learner's file")
	// Saving again keeps it; dropping it deletes its bytes
	if _, err := svc.SaveSubmission(ctx, a2, it.ID, SubmissionInput{Attachments: fileRef(mine.ID)}); err != nil {
		t.Fatalf("keep the file: %v", err)
	}
	if _, err := svc.SaveSubmission(ctx, a2, it.ID, SubmissionInput{TextResponse: "Typed instead"}); err != nil {
		t.Fatalf("drop the file: %v", err)
	}
	if n := count(t, owner, "SELECT COUNT(*) FROM file_objects WHERE id = $1", mine.ID); n != 0 {
		t.Errorf("a dropped file's row is left: %d", n)
	}

	// Content decides the type, never the name
	_, err = svc.Upload(ctx, a1, "notes.pdf", strings.NewReader("<html><script>alert(1)</script></html>"))
	wantErr(t, err, storage.ErrRejected, "HTML renamed .pdf accepted")
	_, err = svc.Upload(ctx, a1, "drawing.svg", strings.NewReader("<svg xmlns='http://www.w3.org/2000/svg'/>"))
	wantErr(t, err, storage.ErrRejected, "SVG accepted")
	_, err = svc.Upload(ctx, c.parent(c.parentA), "x.pdf", strings.NewReader("%PDF-1.7"))
	wantErr(t, err, ErrForbidden, "a guardian uploaded")
}

func TestUploadLimits(t *testing.T) {
	owner, svc, store := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	learner := c.student(c.stuA1User)
	svc.limits = Limits{MaxUploadBytes: 64, MaxInstitutionBytes: 100}
	big := "%PDF-1.7\n" + strings.Repeat("x", 100)
	_, err := svc.Upload(ctx, learner, "big.pdf", strings.NewReader(big))
	wantErr(t, err, ErrTooLarge, "an oversized upload")
	if store.Len() != 0 {
		t.Errorf("an oversized upload left %d blobs", store.Len())
	}
	small := "%PDF-1.7\n" + strings.Repeat("y", 40)
	upload := func() error {
		_, err := svc.Upload(ctx, learner, "small.pdf", strings.NewReader(small))
		return err
	}
	if err := upload(); err != nil {
		t.Fatalf("first upload: %v", err)
	}
	if err := upload(); err != nil {
		t.Fatalf("second upload: %v", err)
	}
	wantErr(t, upload(), ErrQuotaExceeded, "an upload past the quota")
	if store.Len() != 2 {
		t.Errorf("%d blobs kept, want 2", store.Len())
	}
	// Expired uploads are purged by the next one, freeing their quota
	if _, err := owner.Exec(ctx, "UPDATE file_objects SET expires_at = NOW() - INTERVAL '1 hour' WHERE institution_id = $1", c.id); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if err := upload(); err != nil {
		t.Fatalf("upload after expiry: %v", err)
	}
	if store.Len() != 1 {
		t.Errorf("%d blobs after the purge, want 1", store.Len())
	}
	if n := count(t, owner, "SELECT COUNT(*) FROM file_objects WHERE institution_id = $1", c.id); n != 1 {
		t.Errorf("%d file rows after the purge, want 1", n)
	}
}

func TestHomeworkAlerts(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa))
	key := fmt.Sprintf("homework_assignment:%d", it.ID)
	var link, category, status, audience string
	row := func(key string) {
		t.Helper()
		if err := owner.QueryRow(ctx, `SELECT link_path, category, status, audience_type FROM announcements WHERE institution_id = $1 AND dedupe_key = $2`,
			c.id, key).Scan(&link, &category, &status, &audience); err != nil {
			t.Fatalf("alert %s: %v", key, err)
		}
	}
	row(key)
	if link != fmt.Sprintf("/homework?assignment=%d", it.ID) || category != "academic" || status != "published" || audience != AudienceSections {
		t.Errorf("assignment alert: %s %s %s %s", link, category, status, audience)
	}
	// A draft raises none
	draft := forSections(c, c.sa)
	draft.Status = StatusDraft
	d := mustAssign(t, svc, teacher, draft)
	if n := count(t, owner, "SELECT COUNT(*) FROM announcements WHERE dedupe_key = $1", fmt.Sprintf("homework_assignment:%d", d.ID)); n != 0 {
		t.Errorf("a draft raised %d alerts", n)
	}

	sub, err := svc.SaveSubmission(ctx, c.student(c.stuA1User), it.ID, SubmissionInput{TextResponse: "Done"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := svc.GradeSubmission(ctx, teacher, it.ID, sub.Submission.ID, GradeInput{TeacherFeedback: "Nice"}); err != nil {
		t.Fatalf("grade: %v", err)
	}
	fkey := fmt.Sprintf("homework_feedback:%d", sub.Submission.ID)
	row(fkey)
	if audience != AudienceIndividuals || link != fmt.Sprintf("/homework?assignment=%d", it.ID) {
		t.Errorf("feedback alert: %s %s", audience, link)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM announcement_targets at JOIN announcements a ON a.id = at.announcement_id
		WHERE a.dedupe_key = $1 AND a.institution_id = $2 AND at.target_type = 'student' AND at.target_id = $3`, fkey, c.id, c.stuA1); n != 1 {
		t.Errorf("feedback alert addressed to %d of the learner", n)
	}

	// Archiving withdraws both
	if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: StatusArchived}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	for _, k := range []string{key, fkey} {
		row(k)
		if status != "archived" {
			t.Errorf("%s is %s after archiving", k, status)
		}
	}
	// Republishing raises it again
	if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: StatusPublished}); err != nil {
		t.Fatalf("republish: %v", err)
	}
	row(key)
	if status != "published" {
		t.Errorf("republished assignment's alert is %s", status)
	}

	// Resources: raised when published, withdrawn when deleted
	res, err := svc.CreateResource(ctx, c.manager(), ResourceInput{
		Title: "Formula sheet", ResourceType: ResourceNotes, AudienceType: AudienceSchool,
		ExternalURL: "https://example.org/formulas", Status: ResourcePublished,
	})
	if err != nil {
		t.Fatalf("share: %v", err)
	}
	rkey := fmt.Sprintf("learning_resource:%d", res.ID)
	row(rkey)
	if link != fmt.Sprintf("/homework?resource=%d", res.ID) || audience != AudienceSchool {
		t.Errorf("resource alert: %s %s", link, audience)
	}
	if err := svc.DeleteResource(ctx, c.manager(), res.ID); err != nil {
		t.Fatalf("delete resource: %v", err)
	}
	row(rkey)
	if status != "archived" {
		t.Errorf("deleted resource's alert is %s", status)
	}

	// How an alert follows its assignment or resource after it was raised
	n := announcements.NewService(svc.pool)
	type alert struct {
		id                 int64
		title, body, state string
		publishAt          time.Time
	}
	alertOf := func(t *testing.T, key string) (alert, bool) {
		t.Helper()
		var a alert
		err := owner.QueryRow(ctx, `SELECT id, title, body, status, publish_at FROM announcements WHERE institution_id = $1 AND dedupe_key = $2`,
			c.id, key).Scan(&a.id, &a.title, &a.body, &a.state, &a.publishAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return a, false
		}
		if err != nil {
			t.Fatalf("alert %s: %v", key, err)
		}
		return a, true
	}
	mustAlert := func(t *testing.T, key string) alert {
		t.Helper()
		a, ok := alertOf(t, key)
		if !ok {
			t.Fatalf("no alert %s", key)
		}
		return a
	}
	receipts := func(t *testing.T, id int64) int {
		t.Helper()
		return count(t, owner, "SELECT COUNT(*) FROM notification_receipts WHERE institution_id = $1 AND announcement_id = $2", c.id, id)
	}
	sections := func(t *testing.T, id int64) []int64 {
		t.Helper()
		rows, err := owner.Query(ctx, `SELECT target_id FROM announcement_targets WHERE institution_id = $1 AND announcement_id = $2 AND target_type = 'section' ORDER BY target_id`, c.id, id)
		if err != nil {
			t.Fatalf("targets: %v", err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			t.Fatalf("targets: %v", err)
		}
		return ids
	}
	// inFeed says whether the actor's feed holds the alert, and whether read
	inFeed := func(t *testing.T, actor Actor, id int64) (found, read bool) {
		t.Helper()
		page, err := n.ListNotifications(ctx, actor, announcements.NotificationFilter{})
		if err != nil {
			t.Fatalf("feed: %v", err)
		}
		for _, it := range page.Items {
			if it.ID == id {
				return true, it.IsRead
			}
		}
		return false, false
	}
	read := func(t *testing.T, actor Actor, id int64) {
		t.Helper()
		if err := n.MarkRead(ctx, actor, id); err != nil {
			t.Fatalf("mark read: %v", err)
		}
		if got := receipts(t, id); got != 1 {
			t.Fatalf("%d receipts after reading", got)
		}
	}
	bothSections := []TargetRef{{Type: TargetSection, ID: c.sa}, {Type: TargetSection, ID: c.sb}}
	wantSections := []int64{c.sa, c.sb}
	slices.Sort(wantSections)
	quiet := false
	learnerA, learnerB := c.student(c.stuA1User), c.student(c.stuB1User)

	t.Run("archived, closed and reopened, the alert comes back as news", func(t *testing.T) {
		it := mustAssign(t, svc, teacher, forSections(c, c.sa))
		key := fmt.Sprintf("homework_assignment:%d", it.ID)
		first := mustAlert(t, key)
		read(t, learnerA, first.id)
		for _, st := range []string{StatusArchived, StatusClosed} {
			if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: st}); err != nil {
				t.Fatalf("%s: %v", st, err)
			}
		}
		if a := mustAlert(t, key); a.state != "archived" {
			t.Errorf("closing an archived assignment left its alert %s", a.state)
		}
		if found, _ := inFeed(t, learnerA, first.id); found {
			t.Errorf("a closed assignment's archived alert is in the feed")
		}
		if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: StatusPublished}); err != nil {
			t.Fatalf("reopen: %v", err)
		}
		back := mustAlert(t, key)
		if back.id != first.id || back.state != "published" || back.publishAt.Before(first.publishAt) {
			t.Errorf("reopened assignment's alert = %+v, was %+v", back, first)
		}
		if got := receipts(t, back.id); got != 0 {
			t.Errorf("a revived alert kept %d old receipts", got)
		}
		if found, read := inFeed(t, learnerA, back.id); !found || read {
			t.Errorf("the learner's feed: found %v, read %v; want it there, unread", found, read)
		}
	})

	t.Run("published without an alert, nothing raises one later", func(t *testing.T) {
		in := forSections(c, c.sa)
		in.NotifyRecipients = &quiet
		it := mustAssign(t, svc, teacher, in)
		key := fmt.Sprintf("homework_assignment:%d", it.ID)
		for _, st := range []string{StatusClosed, StatusPublished} {
			if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: st}); err != nil {
				t.Fatalf("%s: %v", st, err)
			}
		}
		if _, ok := alertOf(t, key); ok {
			t.Errorf("reopening an assignment published silently raised an alert")
		}
		in.Title, in.DueAt = "Fractions, quietly revised", dueIn(96)
		if _, err := svc.UpdateAssignment(ctx, teacher, it.ID, in); err != nil {
			t.Fatalf("quiet edit: %v", err)
		}
		if _, ok := alertOf(t, key); ok {
			t.Errorf("a quiet edit of an assignment published silently raised an alert")
		}
	})

	t.Run("a quiet edit keeps an assignment's alert in line, without news", func(t *testing.T) {
		manager := c.manager()
		in := forSections(c, c.sa)
		it := mustAssign(t, svc, manager, in)
		key := fmt.Sprintf("homework_assignment:%d", it.ID)
		before := mustAlert(t, key)
		read(t, learnerA, before.id)

		in.Title, in.DueAt, in.Targets, in.NotifyRecipients = "Fractions, part 2", dueIn(120), bothSections, &quiet
		if _, err := svc.UpdateAssignment(ctx, manager, it.ID, in); err != nil {
			t.Fatalf("quiet edit: %v", err)
		}
		after := mustAlert(t, key)
		due, err := time.Parse(time.RFC3339, in.DueAt)
		if err != nil {
			t.Fatalf("due: %v", err)
		}
		if after.id != before.id || after.state != "published" || after.title != "Due date changed: Fractions, part 2" ||
			!strings.Contains(after.body, due.In(ist).Format("Monday, 2 January 2006, 15:04")) {
			t.Errorf("alert after a quiet edit = %+v", after)
		}
		if !after.publishAt.Equal(before.publishAt) {
			t.Errorf("a quiet edit republished the alert: %v, was %v", after.publishAt, before.publishAt)
		}
		if got := sections(t, after.id); !slices.Equal(got, wantSections) {
			t.Errorf("alert addressed to sections %v, want %v", got, wantSections)
		}
		if got := receipts(t, after.id); got != 1 {
			t.Errorf("a quiet edit left %d receipts, want the 1 kept", got)
		}
		if found, read := inFeed(t, learnerA, after.id); !found || !read {
			t.Errorf("10-A learner's feed: found %v, read %v; want it there, still read", found, read)
		}
		if found, read := inFeed(t, learnerB, after.id); !found || read {
			t.Errorf("10-B learner's feed: found %v, read %v; want it there, unread", found, read)
		}
	})

	t.Run("a quiet edit keeps a resource's alert in line, without news", func(t *testing.T) {
		manager := c.manager()
		in := ResourceInput{
			Title: "Chapter 5 notes", ResourceType: ResourceNotes, AudienceType: AudienceSections,
			Targets: []TargetRef{{Type: TargetSection, ID: c.sa}}, ExternalURL: "https://example.org/ch5", Status: ResourcePublished,
		}
		res, err := svc.CreateResource(ctx, manager, in)
		if err != nil {
			t.Fatalf("share: %v", err)
		}
		key := fmt.Sprintf("learning_resource:%d", res.ID)
		before := mustAlert(t, key)
		read(t, learnerA, before.id)

		in.Title, in.Targets, in.NotifyRecipients = "Chapter 5 notes (revised)", bothSections, &quiet
		if _, err := svc.UpdateResource(ctx, manager, res.ID, in); err != nil {
			t.Fatalf("quiet edit: %v", err)
		}
		after := mustAlert(t, key)
		if after.id != before.id || after.state != "published" || after.title != "New notes: Chapter 5 notes (revised)" ||
			!after.publishAt.Equal(before.publishAt) {
			t.Errorf("resource alert after a quiet edit = %+v, was %+v", after, before)
		}
		if got := sections(t, after.id); !slices.Equal(got, wantSections) {
			t.Errorf("resource alert addressed to sections %v, want %v", got, wantSections)
		}
		if got := receipts(t, after.id); got != 1 {
			t.Errorf("a quiet edit left %d receipts, want the 1 kept", got)
		}
		if found, _ := inFeed(t, learnerB, after.id); !found {
			t.Errorf("10-B learner does not see the resource's alert")
		}

		// One shared silently gets none from a quiet edit either
		silent := in
		silent.Title, silent.Targets = "Chapter 6 notes", []TargetRef{{Type: TargetSection, ID: c.sa}}
		other, err := svc.CreateResource(ctx, manager, silent)
		if err != nil {
			t.Fatalf("share silently: %v", err)
		}
		silent.Title = "Chapter 6 notes (revised)"
		if _, err := svc.UpdateResource(ctx, manager, other.ID, silent); err != nil {
			t.Fatalf("quiet edit: %v", err)
		}
		if _, ok := alertOf(t, fmt.Sprintf("learning_resource:%d", other.ID)); ok {
			t.Errorf("a quiet edit of a resource shared silently raised an alert")
		}
	})
}

func TestHomeworkAudit(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	f := upload(t, svc, teacher, "sheet.pdf")
	in := forSections(c, c.sa)
	in.Attachments = fileRef(f.ID)
	it := mustAssign(t, svc, teacher, in)
	sub, err := svc.SaveSubmission(ctx, c.student(c.stuA1User), it.ID, SubmissionInput{TextResponse: "Done"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := svc.GradeSubmission(ctx, teacher, it.ID, sub.Submission.ID, GradeInput{Action: ActionReturn, TeacherFeedback: "Again"}); err != nil {
		t.Fatalf("return: %v", err)
	}
	if _, err := svc.SetAssignmentStatus(ctx, teacher, it.ID, StatusInput{Status: StatusClosed}); err != nil {
		t.Fatalf("close: %v", err)
	}
	rows, err := owner.Query(ctx, `SELECT action FROM audit_logs WHERE institution_id = $1 AND category = 'homework' ORDER BY id`, c.id)
	if err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	actions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	for _, want := range []string{
		"homework.file.uploaded", "homework.assignment.created", "homework.submission.submitted",
		"homework.submission.returned", "homework.assignment.status_changed",
	} {
		if !slices.Contains(actions, want) {
			t.Errorf("no %s in %v", want, actions)
		}
	}
}

func TestLearningResources(t *testing.T) {
	owner, svc, store := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	f := upload(t, svc, teacher, "notes.pdf")
	res, err := svc.CreateResource(ctx, teacher, ResourceInput{
		Title: "Chapter 4 notes", ResourceType: ResourceNotes, CourseID: &c.math, AudienceType: AudienceSections,
		Targets: []TargetRef{{Type: TargetSection, ID: c.sa}}, FileObjectID: &f.ID, Status: ResourcePublished,
	})
	if err != nil {
		t.Fatalf("share: %v", err)
	}
	if res.File == nil || res.File.ID != f.ID || !res.CanEdit {
		t.Errorf("resource: %+v", res)
	}
	shared := func(actor Actor) int {
		t.Helper()
		page, err := svc.ListMyResources(ctx, actor, ResourceFilter{})
		if err != nil {
			t.Fatalf("my resources: %v", err)
		}
		return len(page.Items)
	}
	if n := shared(c.student(c.stuA1User)); n != 1 {
		t.Errorf("10-A learner sees %d resources", n)
	}
	if n := shared(c.student(c.stuB1User)); n != 0 {
		t.Errorf("10-B learner sees %d resources", n)
	}
	if n := shared(c.parent(c.parentA)); n != 1 {
		t.Errorf("10-A guardian sees %d resources", n)
	}
	// Its file follows who sees it
	if d, err := svc.OpenFile(ctx, c.parent(c.parentA), f.ID); err != nil {
		t.Errorf("guardian cannot open the notes: %v", err)
	} else {
		d.Body.Close()
	}
	if _, err := svc.OpenFile(ctx, c.student(c.stuB1User), f.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("10-B learner opened the notes: %v", err)
	}
	if _, err := svc.GetResource(ctx, c.student(c.stuB1User), res.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("10-B learner read the resource: %v", err)
	}
	// Another teacher reads it in the library and changes none of it
	_, err = svc.SetResourceStatus(ctx, c.teacher(c.teacherB), res.ID, ResourceStatusInput{Status: ResourceArchived})
	wantErr(t, err, ErrForbidden, "another teacher archived it")
	pin := true
	pinned, err := svc.SetResourceStatus(ctx, teacher, res.ID, ResourceStatusInput{Pinned: &pin})
	if err != nil || !pinned.Pinned {
		t.Errorf("pin: %+v, %v", pinned, err)
	}
	// Archived, learners no longer see it
	if _, err := svc.SetResourceStatus(ctx, teacher, res.ID, ResourceStatusInput{Status: ResourceArchived}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if n := shared(c.student(c.stuA1User)); n != 0 {
		t.Errorf("an archived resource is still shared: %d", n)
	}
	// Edited to a link alone, its file goes
	updated, err := svc.UpdateResource(ctx, teacher, res.ID, ResourceInput{
		Title: "Chapter 4 notes (online)", ResourceType: ResourceReferenceLink, AudienceType: AudienceSections,
		Targets: []TargetRef{{Type: TargetSection, ID: c.sa}}, ExternalURL: "https://example.org/ch4",
	})
	if err != nil || updated.File != nil || updated.Status != ResourceArchived {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	if store.Len() != 0 {
		t.Errorf("%d blobs left after the file was dropped", store.Len())
	}
	_, err = svc.UpdateResource(ctx, teacher, res.ID, ResourceInput{
		Title: "No content", AudienceType: AudienceSections, Targets: []TargetRef{{Type: TargetSection, ID: c.sa}},
	})
	wantErr(t, err, ErrValidation, "a resource without a file or a link")
	if err := svc.DeleteResource(ctx, teacher, res.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.GetResource(ctx, teacher, res.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted resource is still there: %v", err)
	}
}

func TestSummaries(t *testing.T) {
	owner, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner)
	teacher := c.teacher(c.teacherA)
	it := mustAssign(t, svc, teacher, forSections(c, c.sa))
	soon := forSections(c, c.sa)
	soon.Title, soon.DueAt = "Due soon", dueIn(2)
	mustAssign(t, svc, teacher, soon)
	if _, err := svc.SaveSubmission(ctx, c.student(c.stuA1User), it.ID, SubmissionInput{TextResponse: "Done"}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	board, err := svc.Summary(ctx, teacher, nil)
	if err != nil || board.RoleScope != SummaryBoard || board.ActiveAssignments != 2 || board.NeedsGrading != 1 || board.DueNext7Days != 2 {
		t.Errorf("board summary: %+v, %v", board, err)
	}
	self, err := svc.Summary(ctx, c.student(c.stuA1User), nil)
	if err != nil || self.RoleScope != SummarySelf || self.PendingCount != 1 || self.SubmittedCount != 1 {
		t.Errorf("learner summary: %+v, %v", self, err)
	}
	ward, err := svc.Summary(ctx, c.parent(c.parentMulti), &c.stuB1)
	if err != nil || ward.PendingCount != 0 || ward.Learner == nil || ward.Learner.StudentID != c.stuB1 {
		t.Errorf("ward summary: %+v, %v", ward, err)
	}
}

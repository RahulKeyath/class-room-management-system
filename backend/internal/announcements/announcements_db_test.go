package announcements

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// campus is a throwaway institution:
//   - Grade 10 with sections A (class teacher: teacher A), B (teacher B) and
//     an archived C (teacher A); Grade 9 with section A, which teacher A
//     teaches Mathematics in (a course assignment)
//   - students: two in 10-A, one in 10-B, one graduated from 10-A, one in 9-A
//   - parents: of the first 10-A student; of the second 10-A student and the
//     10-B one (two wards, two sections); of the graduate alone
//   - one account per default role, each holding its role (role_id)
type campus struct {
	id                           int32
	domain                       string
	roles                        map[string]int32
	g10, g9                      int32
	sa, sb, sc, s9a              int64
	admin, staff                 int64
	teacherA, teacherB           int64
	stuA1, stuA2, stuB1, stuGrad int64
	stu9                         int64
	stuA1User, stuA2User         int64
	stuB1User, stuGradUser       int64
	stu9User                     int64
	parentA, parentMulti         int64
	parentGrad                   int64
}

func (c campus) actor(slug string, user int64) Actor {
	return Actor{InstitutionID: c.id, UserID: user, RoleID: c.roles[slug], Role: slug, Permissions: role.DefaultPermissionsFor(slug)}
}
func (c campus) manager() Actor           { return c.actor("admin", c.admin) }
func (c campus) teacher(user int64) Actor { return c.actor("teacher", user) }
func (c campus) student(user int64) Actor { return c.actor("student", user) }
func (c campus) parent(user int64) Actor  { return c.actor("parent", user) }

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
	cfg.MaxConns = 3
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

// setup is the owner's pool for fixtures and the service, which connects as crm_app.
func setup(t *testing.T) (*pgxpool.Pool, *Service) {
	t.Helper()
	owner := openTestDB(t)
	return owner, NewService(openAppPool(t))
}

func newCampus(t *testing.T, pool *pgxpool.Pool) campus {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("ann%d", time.Now().UnixNano())
	c := campus{domain: tag + ".test", roles: map[string]int32{}}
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
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, c.domain)
	t.Cleanup(func() {
		ctx := context.Background()
		// Accounts hold their role, and registers their marker, with ON DELETE
		// RESTRICT, so registers go first, then accounts
		if _, err := pool.Exec(ctx, "DELETE FROM attendance_records WHERE institution_id = $1", c.id); err != nil {
			t.Errorf("cleanup attendance: %v", err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM users WHERE institution_id = $1", c.id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM institutions WHERE id = $1", c.id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, slug := range []string{"admin", "staff", "teacher", "student", "parent"} {
		var id int32
		scan("role "+slug, &id, `INSERT INTO roles (institution_id, name, slug) VALUES ($1, $2, $3) RETURNING id`, c.id, "Role "+slug, slug)
		c.roles[slug] = id
	}
	n := 0
	user := func(slug, name string) int64 {
		n++
		var id int64
		scan(name, &id, `INSERT INTO users (institution_id, role_id, full_name, email, role) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			c.id, c.roles[slug], name, fmt.Sprintf("u%d.%s@%s", n, slug, c.domain), slug)
		return id
	}
	c.admin = user("admin", "Ada Admin")
	c.staff = user("staff", "Sam Staff")
	c.teacherA = user("teacher", "Asha Teacher")
	c.teacherB = user("teacher", "Ben Teacher")

	var term int32
	scan("term", &term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, '2026-27', 'AY26', '2026-06-01', '2027-05-31', TRUE, 'active') RETURNING id`, c.id)
	scan("grade 10", &c.g10, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 10', 'G10', 10) RETURNING id`, c.id)
	scan("grade 9", &c.g9, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 9', 'G9', 9) RETURNING id`, c.id)
	section := func(grade int32, name, status string, teacher int64) int64 {
		var id int64
		scan("section "+name, &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status, teacher_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, c.id, term, grade, name, name[len(name)-1:], status, teacher)
		return id
	}
	c.sa = section(c.g10, "Grade 10-A", "active", c.teacherA)
	c.sb = section(c.g10, "Grade 10-B", "active", c.teacherB)
	c.sc = section(c.g10, "Grade 10-C", "archived", c.teacherA)
	c.s9a = section(c.g9, "Grade 9-A", "active", c.teacherB)
	var math int32
	scan("math", &math, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, c.id)
	exec("assignment", `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, c.id, term, math, c.s9a, c.teacherA)

	student := func(name string, grade int32, section int64, status string) (int64, int64) {
		userID := user("student", name)
		var id int64
		scan("student "+name, &id, `
			INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id, enrollment_status)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, c.id, userID, fmt.Sprintf("ADM-%d", userID), grade, section, status)
		return id, userID
	}
	c.stuA1, c.stuA1User = student("Maya A1", c.g10, c.sa, "active")
	c.stuA2, c.stuA2User = student("Omar A2", c.g10, c.sa, "active")
	c.stuB1, c.stuB1User = student("Zoe B1", c.g10, c.sb, "active")
	c.stuGrad, c.stuGradUser = student("Gita Graduate", c.g10, c.sa, "graduated")
	c.stu9, c.stu9User = student("Nina Nine", c.g9, c.s9a, "active")

	parent := func(name string, wards ...int64) int64 {
		userID := user("parent", name)
		var guardian int64
		scan("guardian "+name, &guardian, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '555-0100') RETURNING id`, c.id, userID)
		for _, w := range wards {
			exec("link "+name, `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, w, guardian)
		}
		return userID
	}
	c.parentA = parent("Pat A1-parent", c.stuA1)
	c.parentMulti = parent("Mo Multi-parent", c.stuA2, c.stuB1)
	c.parentGrad = parent("Gus Graduate-parent", c.stuGrad)
	return c
}

func create(t *testing.T, svc *Service, actor Actor, in AnnouncementInput) AnnouncementItem {
	t.Helper()
	item, err := svc.Create(context.Background(), actor, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return *item
}

func announce(title, audience, recipients string, targets ...TargetRef) AnnouncementInput {
	return AnnouncementInput{
		Title: title, Body: "Details of " + title + ".", AudienceType: audience, RecipientGroup: recipients, Targets: targets,
	}
}

// feedTitles is every title in the actor's feed, sorted.
func feedTitles(t *testing.T, svc *Service, actor Actor) []string {
	t.Helper()
	var titles []string
	f := NotificationFilter{Limit: MaxPageSize}
	for {
		page, err := svc.ListNotifications(context.Background(), actor, f)
		if err != nil {
			t.Fatalf("feed of %d: %v", actor.UserID, err)
		}
		for _, it := range page.Items {
			titles = append(titles, it.Title)
		}
		if !page.HasMore {
			break
		}
		f.Cursor = page.NextCursor
	}
	sort.Strings(titles)
	if titles == nil {
		titles = []string{}
	}
	return titles
}

func unread(t *testing.T, svc *Service, actor Actor) UnreadCountResponse {
	t.Helper()
	n, err := svc.UnreadCount(context.Background(), actor)
	if err != nil {
		t.Fatalf("unread count: %v", err)
	}
	return *n
}

func TestAudienceAndRecipientPrecision(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	sec := func(id int64) TargetRef { return TargetRef{Type: TargetSection, ID: id} }
	grade := func(id int32) TargetRef { return TargetRef{Type: TargetGrade, ID: int64(id)} }
	stu := func(id int64) TargetRef { return TargetRef{Type: TargetStudent, ID: id} }

	for _, in := range []AnnouncementInput{
		announce("everyone", AudienceSchool, RecipientsAll),
		announce("school students", AudienceSchool, RecipientsStudents),
		announce("school parents", AudienceSchool, RecipientsParents),
		announce("school learners", AudienceSchool, RecipientsStudentsAndParents),
		announce("g10 parents", AudienceGrades, RecipientsParents, grade(c.g10)),
		announce("g10 students", AudienceGrades, RecipientsStudents, grade(c.g10)),
		announce("10-A families", AudienceSections, RecipientsStudentsAndParents, sec(c.sa)),
		announce("10-B parents", AudienceSections, RecipientsParents, sec(c.sb)),
		announce("teachers", AudienceRoles, RecipientsAll, TargetRef{Type: TargetRole, ID: int64(c.roles["teacher"])}),
		announce("A1 parents", AudienceIndividuals, RecipientsParents, stu(c.stuA1)),
		announce("A1 student", AudienceIndividuals, RecipientsStudents, stu(c.stuA1)),
		announce("Ben directly", AudienceIndividuals, RecipientsAll, TargetRef{Type: TargetUser, ID: c.teacherB}),
	} {
		create(t, svc, m, in)
	}
	// Nothing that is not live reaches anyone
	draft := announce("a draft", AudienceSchool, RecipientsAll)
	draft.Status = StatusDraft
	create(t, svc, m, draft)
	later := time.Now().Add(24 * time.Hour)
	scheduled := announce("scheduled", AudienceSchool, RecipientsAll)
	scheduled.PublishAt = &later
	pending := create(t, svc, m, scheduled)
	soon := time.Now().Add(time.Hour)
	expiring := announce("expired", AudienceSchool, RecipientsAll)
	expiring.ExpiresAt = &soon
	expired := create(t, svc, m, expiring)
	if _, err := owner.Exec(ctx, `UPDATE announcements SET publish_at = NOW() - interval '2 hours', expires_at = NOW() - interval '1 hour' WHERE id = $1`, expired.ID); err != nil {
		t.Fatalf("expire: %v", err)
	}
	archived := create(t, svc, m, announce("archived", AudienceSchool, RecipientsAll))
	if _, err := svc.Archive(ctx, m, archived.ID); err != nil {
		t.Fatalf("archive: %v", err)
	}

	// The studio files each under the state it is in now: one past its
	// expiry is expired, never live
	for state, want := range map[string][]string{
		StateDraft:     {"a draft"},
		StateScheduled: {"scheduled"},
		StateExpired:   {"expired"},
		StateArchived:  {"archived"},
		StatePublished: {"10-A families", "10-B parents", "A1 parents", "A1 student", "Ben directly", "everyone",
			"g10 parents", "g10 students", "school learners", "school parents", "school students", "teachers"},
	} {
		page, err := svc.ListBroadcasts(ctx, m, BroadcastFilter{State: state, Limit: MaxPageSize})
		if err != nil {
			t.Fatalf("studio %s: %v", state, err)
		}
		var got []string
		for _, it := range page.Items {
			got = append(got, it.Title)
			if it.State != state {
				t.Errorf("%q is listed under %s in state %s", it.Title, state, it.State)
			}
		}
		sort.Strings(got)
		if !slices.Equal(got, want) {
			t.Errorf("studio %s = %q, want %q", state, got, want)
		}
	}
	if _, err := svc.ListBroadcasts(ctx, m, BroadcastFilter{State: "live"}); !errors.Is(err, ErrValidation) {
		t.Errorf("an unknown state was accepted: %v", err)
	}

	staffLike := []string{"everyone"}
	want := map[string]struct {
		actor  Actor
		titles []string
	}{
		"admin":     {m, staffLike},
		"staff":     {c.actor("staff", c.staff), staffLike},
		"teacher A": {c.teacher(c.teacherA), []string{"everyone", "teachers"}},
		"teacher B": {c.teacher(c.teacherB), []string{"Ben directly", "everyone", "teachers"}},
		"A1":        {c.student(c.stuA1User), []string{"10-A families", "A1 student", "everyone", "g10 students", "school learners", "school students"}},
		"A2":        {c.student(c.stuA2User), []string{"10-A families", "everyone", "g10 students", "school learners", "school students"}},
		"B1":        {c.student(c.stuB1User), []string{"everyone", "g10 students", "school learners", "school students"}},
		"9-A":       {c.student(c.stu9User), []string{"everyone", "school learners", "school students"}},
		// A graduate's account is still active, but no longer a learner's
		"graduate":      {c.student(c.stuGradUser), []string{"everyone"}},
		"A1's parent":   {c.parent(c.parentA), []string{"10-A families", "A1 parents", "everyone", "g10 parents", "school learners", "school parents"}},
		"multi parent":  {c.parent(c.parentMulti), []string{"10-A families", "10-B parents", "everyone", "g10 parents", "school learners", "school parents"}},
		"grad's parent": {c.parent(c.parentGrad), []string{"everyone"}},
	}
	for who, w := range want {
		got := feedTitles(t, svc, w.actor)
		wantTitles := slices.Clone(w.titles)
		sort.Strings(wantTitles)
		if !slices.Equal(got, wantTitles) {
			t.Errorf("%s's feed = %q, want %q", who, got, wantTitles)
		}
		// The bell counts exactly what the feed shows
		if n := unread(t, svc, w.actor); n.Count != int64(len(wantTitles)) || n.Capped {
			t.Errorf("%s's bell = %+v, want %d", who, n, len(wantTitles))
		}
	}

	// A suspended account receives nothing, whatever it is addressed by
	if _, err := owner.Exec(ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, c.parentA); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if got := feedTitles(t, svc, c.parent(c.parentA)); len(got) != 0 {
		t.Errorf("an inactive account's feed = %q", got)
	}

	// Receipts are written only for what an account may see
	items, err := svc.ListNotifications(ctx, c.student(c.stuA1User), NotificationFilter{})
	if err != nil {
		t.Fatalf("feed: %v", err)
	}
	var familiesID int64
	for _, it := range items.Items {
		if it.Title == "10-A families" {
			familiesID = it.ID
		}
	}
	if err := svc.MarkRead(ctx, c.student(c.stuB1User), familiesID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B1 marked 10-A's announcement read: %v", err)
	}
	if err := svc.MarkRead(ctx, c.student(c.stuB1User), pending.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a scheduled announcement was marked read before it went live: %v", err)
	}
	var receipts int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM notification_receipts WHERE institution_id = $1`, c.id).Scan(&receipts); err != nil || receipts != 0 {
		t.Errorf("refused receipts were written: %d, %v", receipts, err)
	}
}

func TestSenderScope(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	other := newCampus(t, owner)
	ctx := context.Background()
	teacherA, teacherB, m := c.teacher(c.teacherA), c.teacher(c.teacherB), c.manager()
	sec := func(id int64) TargetRef { return TargetRef{Type: TargetSection, ID: id} }
	stu := func(id int64) TargetRef { return TargetRef{Type: TargetStudent, ID: id} }

	// A teacher addresses the sections and students they teach: as class
	// teacher (10-A) or by a course assignment (9-A)
	mine := create(t, svc, teacherA, announce("homework", AudienceSections, RecipientsParents, sec(c.sa), sec(c.s9a)))
	create(t, svc, teacherA, announce("well done", AudienceIndividuals, RecipientsStudentsAndParents, stu(c.stuA1), stu(c.stu9)))

	pinned := announce("pinned", AudienceSections, RecipientsStudents, sec(c.sa))
	pinned.Pinned = true
	for name, in := range map[string]AnnouncementInput{
		"the whole school":     announce("x", AudienceSchool, RecipientsAll),
		"a role":               announce("x", AudienceRoles, RecipientsAll, TargetRef{Type: TargetRole, ID: int64(c.roles["parent"])}),
		"a grade":              announce("x", AudienceGrades, RecipientsParents, TargetRef{Type: TargetGrade, ID: int64(c.g10)}),
		"a section not theirs": announce("x", AudienceSections, RecipientsParents, sec(c.sa), sec(c.sb)),
		"a student not theirs": announce("x", AudienceIndividuals, RecipientsParents, stu(c.stuB1)),
		"an account":           announce("x", AudienceIndividuals, RecipientsAll, TargetRef{Type: TargetUser, ID: c.admin}),
		"pinned":               pinned,
		"an archived section":  announce("x", AudienceSections, RecipientsParents, sec(c.sc)),
		"a graduated student":  announce("x", AudienceIndividuals, RecipientsParents, stu(c.stuGrad)),
	} {
		_, err := svc.Create(ctx, teacherA, in)
		switch name {
		case "an archived section", "a graduated student":
			// Inactive: refused for anyone
			if !errors.Is(err, ErrInvalidTarget) {
				t.Errorf("teacher to %s: err = %v, want an invalid target", name, err)
			}
		default:
			if !errors.Is(err, ErrForbiddenScope) {
				t.Errorf("teacher to %s: err = %v, want out of scope", name, err)
			}
		}
	}
	// A reader may not send at all
	if _, err := svc.Create(ctx, c.student(c.stuA1User), announce("x", AudienceSections, RecipientsParents, sec(c.sa))); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a student sent: %v", err)
	}

	// Another teacher's broadcast is not theirs to read, change or archive
	if _, err := svc.GetBroadcast(ctx, teacherB, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("teacher B read A's: %v", err)
	}
	if _, err := svc.Update(ctx, teacherB, mine.ID, announce("hijack", AudienceSections, RecipientsParents, sec(c.sb))); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("teacher B edited A's: %v", err)
	}
	if _, err := svc.Archive(ctx, teacherB, mine.ID); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("teacher B archived A's: %v", err)
	}
	if page, err := svc.ListBroadcasts(ctx, teacherB, BroadcastFilter{}); err != nil || len(page.Items) != 0 {
		t.Errorf("teacher B's studio lists %d (err %v)", len(page.Items), err)
	}
	if page, err := svc.ListBroadcasts(ctx, teacherA, BroadcastFilter{}); err != nil || len(page.Items) != 2 || !page.Items[0].CanEdit {
		t.Errorf("teacher A's studio = %+v (err %v)", page, err)
	}
	// Nor may the author move it out of their scope
	if _, err := svc.Update(ctx, teacherA, mine.ID, announce("homework", AudienceSections, RecipientsParents, sec(c.sb))); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("teacher A retargeted to 10-B: %v", err)
	}
	edited, err := svc.Update(ctx, teacherA, mine.ID, announce("homework (corrected)", AudienceSections, RecipientsStudentsAndParents, sec(c.sa)))
	if err != nil || edited.Title != "homework (corrected)" || len(edited.Targets) != 1 || edited.Targets[0].Label != "Grade 10-A" {
		t.Fatalf("teacher A's own edit = %+v, %v", edited, err)
	}

	// A manager reaches every audience, and anyone's broadcast: pinning a
	// teacher's leaves it pinned through the teacher's next edit
	all := announce("pin it", AudienceSections, RecipientsStudentsAndParents, sec(c.sa))
	all.Pinned = true
	if item, err := svc.Update(ctx, m, mine.ID, all); err != nil || !item.Pinned {
		t.Fatalf("manager pinned teacher A's: %+v, %v", item, err)
	}
	if item, err := svc.Update(ctx, teacherA, mine.ID, announce("still pinned", AudienceSections, RecipientsParents, sec(c.sa))); err != nil || !item.Pinned {
		t.Errorf("teacher A's edit unpinned it: %+v, %v", item, err)
	}
	for _, in := range []AnnouncementInput{
		announce("m school", AudienceSchool, RecipientsAll),
		announce("m roles", AudienceRoles, RecipientsAll, TargetRef{Type: TargetRole, ID: int64(c.roles["staff"])}),
		announce("m grades", AudienceGrades, RecipientsParents, TargetRef{Type: TargetGrade, ID: int64(c.g9)}),
		announce("m sections", AudienceSections, RecipientsParents, sec(c.sb)),
		announce("m people", AudienceIndividuals, RecipientsAll, stu(c.stuB1), TargetRef{Type: TargetUser, ID: c.staff}),
	} {
		create(t, svc, m, in)
	}
	// Not another institution's records, nor inactive ones
	for name, in := range map[string]AnnouncementInput{
		"another school's section": announce("x", AudienceSections, RecipientsParents, sec(other.sa)),
		"another school's student": announce("x", AudienceIndividuals, RecipientsParents, stu(other.stuA1)),
		"another school's role":    announce("x", AudienceRoles, RecipientsAll, TargetRef{Type: TargetRole, ID: int64(other.roles["admin"])}),
		"another school's grade":   announce("x", AudienceGrades, RecipientsParents, TargetRef{Type: TargetGrade, ID: int64(other.g10)}),
		"another school's account": announce("x", AudienceIndividuals, RecipientsAll, TargetRef{Type: TargetUser, ID: other.admin}),
		"an archived section":      announce("x", AudienceSections, RecipientsParents, sec(c.sc)),
	} {
		if _, err := svc.Create(ctx, m, in); !errors.Is(err, ErrInvalidTarget) {
			t.Errorf("manager to %s: err = %v, want an invalid target", name, err)
		}
	}

	// The pickers offer each what they may address
	teaching, err := svc.TargetOptions(ctx, teacherA, "a")
	if err != nil {
		t.Fatalf("teacher's pickers: %v", err)
	}
	var sections []int64
	for _, o := range teaching.Sections {
		sections = append(sections, o.ID)
	}
	slices.Sort(sections)
	if teaching.Scope != "teaching" || !slices.Equal(sections, sortedIDs(c.sa, c.s9a)) || len(teaching.Grades)+len(teaching.Roles) != 0 {
		t.Errorf("teacher A's pickers = %+v", teaching)
	}
	found, err := svc.TargetOptions(ctx, teacherA, "Zoe")
	if err != nil || len(found.Students) != 0 || len(found.Users) != 0 {
		t.Errorf("teacher A found a student they do not teach: %+v, %v", found, err)
	}
	found, err = svc.TargetOptions(ctx, teacherA, "Maya")
	if err != nil || len(found.Students) != 1 || found.Students[0].ID != c.stuA1 {
		t.Errorf("teacher A's search for their student = %+v, %v", found, err)
	}
	// An archived year's sections, even ones left active, are not offered
	var oldTerm int32
	if err := owner.QueryRow(ctx, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, '2019-20', 'AY19', '2019-06-01', '2020-05-31', FALSE, 'archived') RETURNING id`, c.id).Scan(&oldTerm); err != nil {
		t.Fatalf("old term: %v", err)
	}
	if _, err := owner.Exec(ctx, `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status)
		VALUES ($1, $2, $3, 'Grade 10-A (2019)', 'A', 'active')`, c.id, oldTerm, c.g10); err != nil {
		t.Fatalf("old section: %v", err)
	}
	everything, err := svc.TargetOptions(ctx, m, "Zoe")
	if err != nil || everything.Scope != "institution" || len(everything.Grades) != 2 || len(everything.Sections) != 3 ||
		len(everything.Roles) != 5 || len(everything.Students) != 1 || len(everything.Users) != 1 {
		t.Errorf("manager's pickers = %+v, %v", everything, err)
	}
}

func sortedIDs(ids ...int64) []int64 {
	slices.Sort(ids)
	return ids
}

func TestFeedPagingReadStateAndBell(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	reader := c.student(c.stuA1User)

	const total = 30
	ids := make([]int64, 0, total)
	for i := 0; i < total; i++ {
		in := announce(fmt.Sprintf("notice %02d", i), AudienceSchool, RecipientsAll)
		in.Pinned = i == 3 || i == 17
		ids = append(ids, create(t, svc, m, in).ID)
	}
	// Distinct times a minute apart, oldest first, except two that tie (the id decides)
	if _, err := owner.Exec(ctx, `
		UPDATE announcements a SET publish_at = date_trunc('milliseconds', NOW()) - interval '2 days' + o.n * interval '1 minute'
		FROM (SELECT id, CASE WHEN row_number() OVER (ORDER BY id) = 21 THEN 19 ELSE row_number() OVER (ORDER BY id) END AS n
		      FROM announcements WHERE institution_id = $1) o
		WHERE a.id = o.id`, c.id); err != nil {
		t.Fatalf("spread publish times: %v", err)
	}

	// Every item once, pinned first, then newest, across pages of 7
	var feed []NotificationItem
	f := NotificationFilter{Limit: 7}
	for pages := 0; ; pages++ {
		page, err := svc.ListNotifications(ctx, reader, f)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if len(page.Items) > 7 || (page.HasMore && page.NextCursor == "") {
			t.Fatalf("page %d = %d items, more %v", pages, len(page.Items), page.HasMore)
		}
		feed = append(feed, page.Items...)
		if !page.HasMore {
			break
		}
		f.Cursor = page.NextCursor
	}
	if len(feed) != total {
		t.Fatalf("feed has %d items, want %d", len(feed), total)
	}
	seen := map[int64]bool{}
	for i, it := range feed {
		if seen[it.ID] {
			t.Fatalf("item %d appears twice", it.ID)
		}
		seen[it.ID] = true
		if i == 0 {
			continue
		}
		prev := feed[i-1]
		pAt, _ := time.Parse(time.RFC3339Nano, prev.PublishAt)
		at, _ := time.Parse(time.RFC3339Nano, it.PublishAt)
		ordered := (prev.Pinned && !it.Pinned) ||
			(prev.Pinned == it.Pinned && (pAt.After(at) || (pAt.Equal(at) && prev.ID > it.ID)))
		if !ordered {
			t.Fatalf("items %d and %d are out of order: %+v then %+v", i-1, i, prev, it)
		}
	}
	if !feed[0].Pinned || !feed[1].Pinned || feed[2].Pinned {
		t.Errorf("pinned items do not lead the feed")
	}

	// Newest first (the bell's order): every item once, pinned or not
	var recent []NotificationItem
	f = NotificationFilter{Sort: SortRecent, Limit: 7}
	for pages := 0; ; pages++ {
		page, err := svc.ListNotifications(ctx, reader, f)
		if err != nil {
			t.Fatalf("recent page %d: %v", pages, err)
		}
		recent = append(recent, page.Items...)
		if !page.HasMore {
			break
		}
		f.Cursor = page.NextCursor
		if pages == 0 {
			// A cursor is for the order it came from
			if _, err := svc.ListNotifications(ctx, reader, NotificationFilter{Cursor: page.NextCursor}); !errors.Is(err, ErrValidation) {
				t.Errorf("a recent cursor was accepted by the pinned order: %v", err)
			}
		}
	}
	if len(recent) != total {
		t.Fatalf("recent feed has %d items, want %d", len(recent), total)
	}
	seen = map[int64]bool{}
	for i, it := range recent {
		if seen[it.ID] {
			t.Fatalf("item %d appears twice in the recent order", it.ID)
		}
		seen[it.ID] = true
		if i == 0 {
			continue
		}
		prev := recent[i-1]
		pAt, _ := time.Parse(time.RFC3339Nano, prev.PublishAt)
		at, _ := time.Parse(time.RFC3339Nano, it.PublishAt)
		if !(pAt.After(at) || (pAt.Equal(at) && prev.ID > it.ID)) {
			t.Fatalf("recent items %d and %d are out of order: %+v then %+v", i-1, i, prev, it)
		}
	}
	// The newest leads although older ones are pinned
	if recent[0].Pinned || recent[0].ID != feed[2].ID {
		t.Errorf("recent order starts with %+v, want the newest (%d)", recent[0], feed[2].ID)
	}
	if _, err := svc.ListNotifications(ctx, reader, NotificationFilter{Sort: "oldest"}); !errors.Is(err, ErrValidation) {
		t.Errorf("an unknown sort was accepted: %v", err)
	}

	// latestUnread is when the actor's newest unread item was published,
	// as the newest-first unread feed's first item says
	latestUnread := func() *string {
		t.Helper()
		page, err := svc.ListNotifications(ctx, reader, NotificationFilter{Sort: SortRecent, UnreadOnly: true, Limit: 1})
		if err != nil {
			t.Fatalf("unread feed: %v", err)
		}
		if len(page.Items) == 0 {
			return nil
		}
		return &page.Items[0].PublishAt
	}
	sameTime := func(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

	if n := unread(t, svc, reader); n.Count != total || n.LatestUnreadAt == nil || *n.LatestUnreadAt != recent[0].PublishAt {
		t.Fatalf("bell = %+v, want %d up to %s", n, total, recent[0].PublishAt)
	}
	// Opening one reads it, and it stays in the feed
	if err := svc.MarkRead(ctx, reader, feed[2].ID); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if err := svc.MarkRead(ctx, reader, feed[2].ID); err != nil {
		t.Fatalf("marking read twice: %v", err)
	}
	if n := unread(t, svc, reader); n.Count != total-1 || !sameTime(n.LatestUnreadAt, latestUnread()) || *n.LatestUnreadAt == feed[2].PublishAt {
		t.Errorf("bell after a read = %+v, want %d up to %v", n, total-1, latestUnread())
	}
	page, err := svc.ListNotifications(ctx, reader, NotificationFilter{Limit: MaxPageSize})
	if err != nil {
		t.Fatalf("feed: %v", err)
	}
	if len(page.Items) != total {
		t.Errorf("the feed lists %d items after a read, want %d", len(page.Items), total)
	}
	if i := slices.IndexFunc(page.Items, func(it NotificationItem) bool { return it.ID == feed[2].ID }); i < 0 || !page.Items[i].IsRead || page.Items[i].ReadAt == nil {
		t.Errorf("the opened item does not read as read")
	}
	// Someone else's read state is their own
	if n := unread(t, svc, c.student(c.stuA2User)); n.Count != total {
		t.Errorf("another reader's bell = %+v", n)
	}

	// "Mark all as read" up to an item reads it and everything older, and
	// leaves newer items unread
	unpinned := slices.DeleteFunc(slices.Clone(page.Items), func(it NotificationItem) bool { return it.Pinned })
	upTo, err := time.Parse(time.RFC3339Nano, unpinned[9].PublishAt)
	if err != nil {
		t.Fatalf("parse %q: %v", unpinned[9].PublishAt, err)
	}
	marked, err := svc.MarkAllRead(ctx, reader, &upTo)
	if err != nil || marked.ReadAllBefore != unpinned[9].PublishAt {
		t.Fatalf("mark all read = %+v, %v (want %s)", marked, err, unpinned[9].PublishAt)
	}
	wantUnread := 0
	for _, it := range page.Items {
		at, _ := time.Parse(time.RFC3339Nano, it.PublishAt)
		if at.After(upTo) && it.ID != feed[2].ID {
			wantUnread++
		}
	}
	if n := unread(t, svc, reader); n.Count != int64(wantUnread) || !sameTime(n.LatestUnreadAt, latestUnread()) {
		t.Errorf("bell after marking all up to %s = %+v, want %d up to %v", upTo, n, wantUnread, latestUnread())
	}
	onlyUnread, err := svc.ListNotifications(ctx, reader, NotificationFilter{UnreadOnly: true, Limit: MaxPageSize})
	if err != nil || len(onlyUnread.Items) != wantUnread {
		t.Errorf("unread filter lists %d, want %d (%v)", len(onlyUnread.Items), wantUnread, err)
	}
	// The watermark only moves forward
	early := upTo.Add(-time.Hour)
	if back, err := svc.MarkAllRead(ctx, reader, &early); err != nil || back.ReadAllBefore != marked.ReadAllBefore {
		t.Errorf("the watermark moved back: %+v, %v", back, err)
	}
	// Up to the newest unread item, as the bell marks, reads everything
	// counted: what was published at the watermark itself is read
	n := unread(t, svc, reader)
	if n.Count == 0 || n.LatestUnreadAt == nil {
		t.Fatalf("bell before marking up to the newest = %+v", n)
	}
	newest, err := time.Parse(time.RFC3339Nano, *n.LatestUnreadAt)
	if err != nil {
		t.Fatalf("parse %q: %v", *n.LatestUnreadAt, err)
	}
	if _, err := svc.MarkAllRead(ctx, reader, &newest); err != nil {
		t.Fatalf("mark all read up to the newest: %v", err)
	}
	if n := unread(t, svc, reader); n.Count != 0 || n.LatestUnreadAt != nil {
		t.Errorf("bell after marking up to the newest unread = %+v, want none", n)
	}
	if _, err := svc.MarkAllRead(ctx, reader, nil); err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if n := unread(t, svc, reader); n.Count != 0 {
		t.Errorf("bell after marking everything read = %+v", n)
	}

	// Searching and filtering the feed
	found, err := svc.ListNotifications(ctx, reader, NotificationFilter{Search: "notice 1"})
	if err != nil || len(found.Items) != 10 {
		t.Errorf("search found %d, want 10 (%v)", len(found.Items), err)
	}
	if alerts, err := svc.ListNotifications(ctx, reader, NotificationFilter{Kinds: AlertKinds}); err != nil || len(alerts.Items) != 0 {
		t.Errorf("alerts filter = %d items, %v", len(alerts.Items), err)
	}
	if _, err := svc.ListNotifications(ctx, reader, NotificationFilter{Kinds: []string{"gossip"}}); !errors.Is(err, ErrValidation) {
		t.Errorf("an unknown kind was accepted: %v", err)
	}
	if _, err := svc.ListNotifications(ctx, reader, NotificationFilter{Cursor: "garbage"}); !errors.Is(err, ErrValidation) {
		t.Errorf("a malformed cursor was accepted: %v", err)
	}

	// The bell stops counting at its cap
	if _, err := owner.Exec(ctx, `
		INSERT INTO announcements (institution_id, title, body, audience_type, recipient_group)
		SELECT $1, 'bulk ' || n, 'bulk', 'school', 'all' FROM generate_series(1, 120) n`, c.id); err != nil {
		t.Fatalf("bulk: %v", err)
	}
	if n := unread(t, svc, c.student(c.stuA2User)); n.Count != UnreadCap || !n.Capped || n.LatestUnreadAt == nil {
		t.Errorf("capped bell = %+v, want %d capped", n, UnreadCap)
	} else {
		// Capped, it still names the newest of all
		var newest time.Time
		if err := owner.QueryRow(ctx, `SELECT MAX(publish_at) FROM announcements WHERE institution_id = $1`, c.id).Scan(&newest); err != nil {
			t.Fatalf("newest: %v", err)
		}
		if got, _ := time.Parse(time.RFC3339Nano, *n.LatestUnreadAt); !got.Equal(newest) {
			t.Errorf("capped bell's latest = %s, want %s", *n.LatestUnreadAt, newest.UTC().Format(time.RFC3339Nano))
		}
	}
}

func TestTenantIsolation(t *testing.T) {
	owner, svc := setup(t)
	a, b := newCampus(t, owner), newCampus(t, owner)
	ctx := context.Background()
	secret := create(t, svc, a.manager(), announce("A only", AudienceSchool, RecipientsAll))
	create(t, svc, a.manager(), announce("A sections", AudienceSections, RecipientsParents, TargetRef{Type: TargetSection, ID: a.sa}))

	bm := b.manager()
	if page, err := svc.ListBroadcasts(ctx, bm, BroadcastFilter{}); err != nil || len(page.Items) != 0 {
		t.Errorf("B's studio lists A's broadcasts: %+v, %v", page, err)
	}
	if _, err := svc.GetBroadcast(ctx, bm, secret.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B read A's broadcast: %v", err)
	}
	if _, err := svc.Update(ctx, bm, secret.ID, announce("taken over", AudienceSchool, RecipientsAll)); !errors.Is(err, ErrNotFound) {
		t.Errorf("B edited A's broadcast: %v", err)
	}
	if _, err := svc.Archive(ctx, bm, secret.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("B archived A's broadcast: %v", err)
	}
	for _, actor := range []Actor{bm, b.student(b.stuA1User), b.parent(b.parentA)} {
		if err := svc.MarkRead(ctx, actor, secret.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("B's account %d marked A's read: %v", actor.UserID, err)
		}
		if got := feedTitles(t, svc, actor); len(got) != 0 {
			t.Errorf("B's account %d sees %q", actor.UserID, got)
		}
		if n := unread(t, svc, actor); n.Count != 0 {
			t.Errorf("B's account %d's bell = %+v", actor.UserID, n)
		}
	}
	// An account presented with another institution's id finds nothing either
	spoofed := Actor{InstitutionID: b.id, UserID: a.parentA, Permissions: a.parent(a.parentA).Permissions}
	if got := feedTitles(t, svc, spoofed); len(got) != 0 {
		t.Errorf("A's parent read through B's institution: %q", got)
	}

	// Row-level security holds whatever the query asks: scoped to B, A's rows
	// do not exist; scoped to nothing, no rows do
	app := openAppPool(t)
	count := func(ctx context.Context, table string) int {
		t.Helper()
		var n int
		if err := app.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE institution_id = $1`, a.id).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}
	asB, unscoped, asA := tenant.WithInstitution(ctx, b.id), context.Background(), tenant.WithInstitution(ctx, a.id)
	for _, table := range []string{"announcements", "announcement_targets"} {
		if count(asA, table) == 0 {
			t.Errorf("A cannot see its own %s", table)
		}
		if n := count(asB, table); n != 0 {
			t.Errorf("B sees %d of A's %s", n, table)
		}
		if n := count(unscoped, table); n != 0 {
			t.Errorf("an unscoped connection sees %d %s", n, table)
		}
	}
	// Nor can B hang rows off A's announcement, under its own id or A's
	for name, w := range map[string]struct {
		sql  string
		args []any
	}{
		"a selector as B": {`INSERT INTO announcement_targets (announcement_id, institution_id, target_type, target_id) VALUES ($1, $2, 'user', 1)`,
			[]any{secret.ID, b.id}},
		"a receipt as B": {`INSERT INTO notification_receipts (announcement_id, user_id, institution_id, read_at) VALUES ($1, $2, $3, NOW())`,
			[]any{secret.ID, b.admin, b.id}},
		"a selector as A": {`INSERT INTO announcement_targets (announcement_id, institution_id, target_type, target_id) VALUES ($1, $2, 'user', 1)`,
			[]any{secret.ID, a.id}},
		"a watermark as A": {`INSERT INTO notification_watermarks (institution_id, user_id) VALUES ($1, $2)`,
			[]any{a.id, a.parentA}},
	} {
		if _, err := app.Exec(asB, w.sql, w.args...); err == nil {
			t.Errorf("B wrote %s", name)
		} else if pgErr := (*pgconn.PgError)(nil); !errors.As(err, &pgErr) || (pgErr.Code != "42501" && pgErr.Code != "23503") {
			t.Errorf("%s: err = %v, want an RLS or foreign key refusal", name, err)
		}
	}
}

// auditRows is the institution's announcement events, oldest first.
func auditRows(t *testing.T, pool *pgxpool.Pool, inst int32) []struct{ action, severity, changes string } {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT action, severity, changes::TEXT FROM audit_logs
		WHERE institution_id = $1 AND category = 'announcements' ORDER BY created_at, id`, inst)
	if err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	defer rows.Close()
	var out []struct{ action, severity, changes string }
	for rows.Next() {
		var r struct{ action, severity, changes string }
		if err := rows.Scan(&r.action, &r.severity, &r.changes); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, r)
	}
	return out
}

func TestBroadcastsAreAudited(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	item := create(t, svc, m, announce("Exams start Monday", AudienceGrades, RecipientsStudentsAndParents, TargetRef{Type: TargetGrade, ID: int64(c.g10)}))
	edit := announce("Exams start Tuesday", AudienceGrades, RecipientsParents, TargetRef{Type: TargetGrade, ID: int64(c.g10)}, TargetRef{Type: TargetGrade, ID: int64(c.g9)})
	edit.Body = "A new body."
	if _, err := svc.Update(ctx, m, item.ID, edit); err != nil {
		t.Fatalf("update: %v", err)
	}
	school := create(t, svc, m, announce("Holiday", AudienceSchool, RecipientsAll))
	if _, err := svc.Archive(ctx, m, item.ID); err != nil {
		t.Fatalf("archive: %v", err)
	}
	// Archived is final
	if _, err := svc.Update(ctx, m, item.ID, edit); !errors.Is(err, ErrArchived) {
		t.Errorf("an archived broadcast was edited: %v", err)
	}
	if _, err := svc.Archive(ctx, m, item.ID); !errors.Is(err, ErrArchived) {
		t.Errorf("an archived broadcast was archived again: %v", err)
	}

	got := auditRows(t, owner, c.id)
	want := []struct{ action, severity string }{
		{"announcement.created", "info"},
		{"announcement.updated", "info"},
		{"announcement.created", "warning"}, // the whole school
		{"announcement.archived", "warning"},
	}
	if len(got) != len(want) {
		t.Fatalf("audit trail = %+v, want %d events", got, len(want))
	}
	for i, w := range want {
		if got[i].action != w.action || got[i].severity != w.severity {
			t.Errorf("event %d = %s/%s, want %s/%s", i, got[i].action, got[i].severity, w.action, w.severity)
		}
	}
	for _, field := range []string{`"title"`, `"recipient_group"`, `"targets"`, `"grade:`, `"body": {"changed": true}`} {
		if !strings.Contains(got[1].changes, field) {
			t.Errorf("the edit's changes lack %s: %s", field, got[1].changes)
		}
	}
	_ = school

	// A refused broadcast leaves neither a row nor an event
	var before int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM announcements WHERE institution_id = $1`, c.id).Scan(&before); err != nil {
		t.Fatalf("count: %v", err)
	}
	bad := announce("To a stranger", AudienceSections, RecipientsParents, TargetRef{Type: TargetSection, ID: c.sa}, TargetRef{Type: TargetSection, ID: 1 << 40})
	if _, err := svc.Create(ctx, m, bad); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("an unknown section was accepted: %v", err)
	}
	var after int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM announcements WHERE institution_id = $1`, c.id).Scan(&after); err != nil || after != before {
		t.Errorf("a refused broadcast was stored: %d -> %d (%v)", before, after, err)
	}
	if n := len(auditRows(t, owner, c.id)); n != len(want) {
		t.Errorf("a refused broadcast was audited: %d events", n)
	}
}

// inTx runs fn as another module's transaction would.
func inTx(t *testing.T, svc *Service, inst int32, fn func(q *db.Queries) error) error {
	t.Helper()
	return tenant.WithTenantTx(context.Background(), svc.pool, inst, func(tx pgx.Tx) error {
		return fn(svc.q.WithTx(tx))
	})
}

func TestAutomatedAlerts(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	const title = "Results released: Unit test 1"
	release := ResultPublishedEvent{
		InstitutionID: c.id, AssessmentID: 9001, Title: "Unit test 1", CourseName: "Mathematics",
		GradeID: c.g10, SectionID: &c.sa, ReleasedBy: c.teacherA,
	}
	sees := func(actor Actor, title string) bool {
		return slices.Contains(feedTitles(t, svc, actor), title)
	}

	// A release that rolls back leaves nothing
	boom := errors.New("the release failed")
	if err := inTx(t, svc, c.id, func(q *db.Queries) error {
		if err := svc.NotifyResultsPublished(ctx, q, release); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("rolled-back release: %v", err)
	}
	if sees(c.student(c.stuA1User), title) {
		t.Fatal("a rolled-back release raised an alert")
	}

	notify := func(ev ResultPublishedEvent) {
		t.Helper()
		if err := inTx(t, svc, c.id, func(q *db.Queries) error { return svc.NotifyResultsPublished(ctx, q, ev) }); err != nil {
			t.Fatalf("notify: %v", err)
		}
	}
	notify(release)
	notify(release) // raised twice, it is still one alert
	if !sees(c.student(c.stuA1User), title) || !sees(c.parent(c.parentA), title) || sees(c.student(c.stuB1User), title) {
		t.Error("the section's results alert reached the wrong people")
	}
	var alerts int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM announcements WHERE institution_id = $1 AND kind = 'result_release'`, c.id).Scan(&alerts); err != nil || alerts != 1 {
		t.Errorf("%d results alerts, want 1 (%v)", alerts, err)
	}
	// Alerts are not broadcasts
	if page, err := svc.ListBroadcasts(ctx, c.manager(), BroadcastFilter{}); err != nil || len(page.Items) != 0 {
		t.Errorf("the studio lists alerts: %+v, %v", page, err)
	}
	page, err := svc.ListNotifications(ctx, c.parent(c.parentA), NotificationFilter{Kinds: AlertKinds})
	if err != nil || len(page.Items) != 1 || page.Items[0].LinkPath != "/results" || page.Items[0].Kind != KindResultRelease {
		t.Fatalf("parent's alerts = %+v, %v", page, err)
	}
	if err := svc.MarkRead(ctx, c.parent(c.parentA), page.Items[0].ID); err != nil {
		t.Fatalf("mark read: %v", err)
	}

	// Withdrawn, it is gone; released again, it is news again
	if err := inTx(t, svc, c.id, func(q *db.Queries) error { return svc.WithdrawResultsPublished(ctx, q, c.id, 9001) }); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if sees(c.parent(c.parentA), title) {
		t.Error("a withdrawn release is still in the feed")
	}
	notify(release)
	if n := unread(t, svc, c.parent(c.parentA)); n.Count != 1 {
		t.Errorf("a re-released alert reads as read: %+v", n)
	}
	// A grade-wide assessment reaches the grade's every section, and only it
	notify(ResultPublishedEvent{InstitutionID: c.id, AssessmentID: 9002, Title: "Term exam", CourseName: "English", GradeID: c.g10})
	if !sees(c.student(c.stuB1User), "Results released: Term exam") || sees(c.student(c.stu9User), "Results released: Term exam") {
		t.Error("the grade's results alert reached the wrong people")
	}

	// Absences: one alert per student and day, to their guardians, retracted
	// when the mark is corrected and raised again if it is not
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	var term int32
	if err := owner.QueryRow(ctx, `SELECT academic_term_id FROM classes WHERE id = $1`, c.sa).Scan(&term); err != nil {
		t.Fatalf("term: %v", err)
	}
	mark := func(student int64, status string) {
		t.Helper()
		if _, err := owner.Exec(ctx, `
			INSERT INTO attendance_records (institution_id, academic_term_id, section_id, student_id, date, status, marked_by_user_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (institution_id, section_id, student_id, date) WHERE period_id IS NULL DO UPDATE SET status = EXCLUDED.status`,
			c.id, term, c.sa, student, day, status, c.teacherA); err != nil {
			t.Fatalf("mark %d %s: %v", student, status, err)
		}
	}
	sync := func() {
		t.Helper()
		if err := inTx(t, svc, c.id, func(q *db.Queries) error {
			return svc.SyncAttendanceAbsences(ctx, q, AttendanceSavedEvent{
				InstitutionID: c.id, SectionID: c.sa, SectionName: "Grade 10-A", Date: day, MarkedBy: c.teacherA,
				StudentIDs: []int64{c.stuA1, c.stuA2, c.stuA1},
			})
		}); err != nil {
			t.Fatalf("sync absences: %v", err)
		}
	}
	absent := "Maya A1 was marked absent on Mon 30 Nov"
	mark(c.stuA1, "absent")
	mark(c.stuA2, "present")
	sync()
	sync()
	if !sees(c.parent(c.parentA), absent) {
		t.Error("the guardian of an absent student has no alert")
	}
	if sees(c.student(c.stuA1User), absent) || sees(c.parent(c.parentMulti), absent) {
		t.Error("the absence alert reached someone other than the guardian")
	}
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM announcements WHERE institution_id = $1 AND kind = 'attendance_alert'`, c.id).Scan(&alerts); err != nil || alerts != 1 {
		t.Errorf("%d absence alerts, want 1 (%v)", alerts, err)
	}
	mark(c.stuA1, "present")
	sync()
	if sees(c.parent(c.parentA), absent) {
		t.Error("a corrected absence is still alerted")
	}
	mark(c.stuA1, "absent")
	sync()
	if !sees(c.parent(c.parentA), absent) {
		t.Error("an absence marked again raised no alert")
	}
}

// A learner reaches the classes it is enrolled in as well as the section it
// is placed in, and so do its guardians, as a teacher's reach counts them.
func TestEnrolledClassesReachStudentsAndParents(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	// Nina, placed in 9-A, is also enrolled in 10-B, and in the archived 10-C
	exec("enrol in 10-B", `INSERT INTO class_enrolments (class_id, student_id) VALUES ($1, $2)`, c.sb, c.stu9User)
	exec("enrol in 10-C", `INSERT INTO class_enrolments (class_id, student_id) VALUES ($1, $2)`, c.sc, c.stu9User)
	// Her guardian, and a graduate enrolled in 10-B (inactive: reaches no one)
	var nineParent, guardian int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (institution_id, role_id, full_name, email, role) VALUES ($1, $2, 'Nell Nine-parent', $3, 'parent') RETURNING id`,
		c.id, c.roles["parent"], "nine.parent@"+c.domain).Scan(&nineParent); err != nil {
		t.Fatalf("parent: %v", err)
	}
	if err := owner.QueryRow(ctx, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '555-0199') RETURNING id`, c.id, nineParent).Scan(&guardian); err != nil {
		t.Fatalf("guardian: %v", err)
	}
	exec("link", `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, c.stu9, guardian)
	exec("enrol the graduate", `INSERT INTO class_enrolments (class_id, student_id) VALUES ($1, $2)`, c.sb, c.stuGradUser)

	sec := func(id int64) TargetRef { return TargetRef{Type: TargetSection, ID: id} }
	families := create(t, svc, m, announce("10-B families", AudienceSections, RecipientsStudentsAndParents, sec(c.sb)))
	create(t, svc, m, announce("10-B students", AudienceSections, RecipientsStudents, sec(c.sb)))
	create(t, svc, m, announce("10-B parents", AudienceSections, RecipientsParents, sec(c.sb)))
	create(t, svc, m, announce("g10 learners", AudienceGrades, RecipientsStudentsAndParents, TargetRef{Type: TargetGrade, ID: int64(c.g10)}))
	create(t, svc, m, announce("9-A families", AudienceSections, RecipientsStudentsAndParents, sec(c.s9a)))
	// A notice to the archived 10-C, from before it closed
	var closed int64
	if err := owner.QueryRow(ctx, `
		INSERT INTO announcements (institution_id, title, body, audience_type, recipient_group)
		VALUES ($1, '10-C families', 'x', 'sections', 'students_and_parents') RETURNING id`, c.id).Scan(&closed); err != nil {
		t.Fatalf("10-C notice: %v", err)
	}
	exec("10-C target", `INSERT INTO announcement_targets (announcement_id, institution_id, target_type, target_id) VALUES ($1, $2, 'section', $3)`, closed, c.id, c.sc)

	for who, w := range map[string]struct {
		actor  Actor
		titles []string
	}{
		// Enrolled in 10-B (and so Grade 10); never the archived 10-C
		"Nina":          {c.student(c.stu9User), []string{"10-B families", "10-B students", "9-A families", "g10 learners"}},
		"Nina's parent": {c.parent(nineParent), []string{"10-B families", "10-B parents", "9-A families", "g10 learners"}},
		// Placed in 10-B, unchanged
		"Zoe": {c.student(c.stuB1User), []string{"10-B families", "10-B students", "g10 learners"}},
		// Enrolled in 10-B, but graduated
		"graduate":      {c.student(c.stuGradUser), []string{}},
		"grad's parent": {c.parent(c.parentGrad), []string{}},
	} {
		got := feedTitles(t, svc, w.actor)
		if !slices.Equal(got, w.titles) {
			t.Errorf("%s's feed = %q, want %q", who, got, w.titles)
		}
		if n := unread(t, svc, w.actor); n.Count != int64(len(w.titles)) {
			t.Errorf("%s's bell = %+v, want %d", who, n, len(w.titles))
		}
	}
	// What the feed shows, the receipt check admits
	for _, actor := range []Actor{c.student(c.stu9User), c.parent(nineParent)} {
		if err := svc.MarkRead(ctx, actor, families.ID); err != nil {
			t.Errorf("%d may not read an announcement in its feed: %v", actor.UserID, err)
		}
		if err := svc.MarkRead(ctx, actor, closed); !errors.Is(err, ErrNotFound) {
			t.Errorf("%d read the archived class's notice: %v", actor.UserID, err)
		}
	}
	// Dropping the class ends it
	exec("unenrol", `DELETE FROM class_enrolments WHERE class_id = $1 AND student_id = $2`, c.sb, c.stu9User)
	if got := feedTitles(t, svc, c.parent(nineParent)); !slices.Equal(got, []string{"9-A families"}) {
		t.Errorf("Nina's parent's feed after she left 10-B = %q", got)
	}
}

// A feed and the studio narrow to a window of publish times, inclusive at
// both ends, either end optional, through every arm of who receives what.
func TestDateRangeFilters(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	reader := c.student(c.stuA1User)

	// Ten school-wide notices a day apart (day 0 is today), the one of day 4
	// pinned, and a notice to 10-A on day 8
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	at := map[string]time.Time{}
	publish := func(title string, d int, in AnnouncementInput) {
		t.Helper()
		item := create(t, svc, m, in)
		at[title] = base.AddDate(0, 0, -d)
		if _, err := owner.Exec(ctx, `UPDATE announcements SET publish_at = $2 WHERE id = $1`, item.ID, at[title]); err != nil {
			t.Fatalf("backdate %s: %v", title, err)
		}
	}
	for d := range 10 {
		in := announce(fmt.Sprintf("day %d", d), AudienceSchool, RecipientsAll)
		in.Pinned = d == 4
		publish(in.Title, d, in)
	}
	publish("10-A day 8", 8, announce("10-A day 8", AudienceSections, RecipientsStudents, TargetRef{Type: TargetSection, ID: c.sa}))

	window := func(f NotificationFilter) []string {
		t.Helper()
		var titles []string
		f.Limit = 2
		for {
			page, err := svc.ListNotifications(ctx, reader, f)
			if err != nil {
				t.Fatalf("feed %+v: %v", f, err)
			}
			for _, it := range page.Items {
				if slices.Contains(titles, it.Title) {
					t.Errorf("%q listed twice", it.Title)
				}
				titles = append(titles, it.Title)
			}
			if !page.HasMore {
				break
			}
			f.Cursor = page.NextCursor
		}
		sort.Strings(titles)
		return titles
	}
	ptr := func(t time.Time) *time.Time { return &t }
	for _, order := range []string{SortPinned, SortRecent} {
		for name, w := range map[string]struct {
			from, to *time.Time
			want     []string
		}{
			// Inclusive: from day 5's time to day 2's
			"days 2 to 5": {ptr(at["day 5"]), ptr(at["day 2"]), []string{"day 2", "day 3", "day 4", "day 5"}},
			"from day 3":  {ptr(at["day 3"]), nil, []string{"day 0", "day 1", "day 2", "day 3"}},
			"to day 7":    {nil, ptr(at["day 7"]), []string{"10-A day 8", "day 7", "day 8", "day 9"}},
			"one instant": {ptr(at["day 6"]), ptr(at["day 6"]), []string{"day 6"}},
			"a gap":       {ptr(at["day 6"].Add(time.Millisecond)), ptr(at["day 5"].Add(-time.Millisecond)), nil},
		} {
			if got := window(NotificationFilter{Sort: order, From: w.from, To: w.to}); !slices.Equal(got, w.want) {
				t.Errorf("%s, %s: %q, want %q", order, name, got, w.want)
			}
		}
	}
	if _, err := svc.ListNotifications(ctx, reader, NotificationFilter{From: ptr(at["day 2"]), To: ptr(at["day 5"])}); !errors.Is(err, ErrValidation) {
		t.Errorf("a window ending before it starts was accepted: %v", err)
	}

	// The studio filters by publish_at whatever the state: live, scheduled
	// or draft
	later := time.Now().Add(48 * time.Hour)
	scheduled := announce("scheduled", AudienceSchool, RecipientsAll)
	scheduled.PublishAt = &later
	create(t, svc, m, scheduled)
	draft := announce("a draft", AudienceSchool, RecipientsAll)
	draft.Status = StatusDraft
	create(t, svc, m, draft)
	studio := func(f BroadcastFilter) []string {
		t.Helper()
		f.Limit = MaxPageSize
		page, err := svc.ListBroadcasts(ctx, m, f)
		if err != nil {
			t.Fatalf("studio %+v: %v", f, err)
		}
		var titles []string
		for _, it := range page.Items {
			titles = append(titles, it.Title)
		}
		sort.Strings(titles)
		return titles
	}
	if got := studio(BroadcastFilter{From: ptr(time.Now().Add(24 * time.Hour))}); !slices.Equal(got, []string{"scheduled"}) {
		t.Errorf("studio from tomorrow = %q", got)
	}
	if got := studio(BroadcastFilter{From: ptr(time.Now().Add(-10 * time.Minute)), To: ptr(time.Now().Add(time.Hour))}); !slices.Equal(got, []string{"a draft"}) {
		t.Errorf("studio around now = %q", got)
	}
	if got := studio(BroadcastFilter{From: ptr(at["day 9"]), To: ptr(at["day 8"]), State: StatePublished}); !slices.Equal(got, []string{"10-A day 8", "day 8", "day 9"}) {
		t.Errorf("studio's live days 8 and 9 = %q", got)
	}
	if _, err := svc.ListBroadcasts(ctx, m, BroadcastFilter{From: ptr(at["day 2"]), To: ptr(at["day 5"])}); !errors.Is(err, ErrValidation) {
		t.Errorf("the studio accepted a window ending before it starts: %v", err)
	}
}

// Marking an item unread overrides its opening and the account's watermark
// alike, for that item only, until it is opened or marked read in bulk again.
func TestMarkUnread(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	other := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()
	reader := c.student(c.stuA1User)

	// Five notices a minute apart, n1 the oldest
	ids := map[string]int64{}
	for i := 1; i <= 5; i++ {
		title := fmt.Sprintf("n%d", i)
		ids[title] = create(t, svc, m, announce(title, AudienceSchool, RecipientsAll)).ID
		if _, err := owner.Exec(ctx, `UPDATE announcements SET publish_at = date_trunc('milliseconds', NOW()) - interval '1 hour' + $2 * interval '1 minute' WHERE id = $1`,
			ids[title], i); err != nil {
			t.Fatalf("backdate: %v", err)
		}
	}
	feed := func() map[string]NotificationItem {
		t.Helper()
		page, err := svc.ListNotifications(ctx, reader, NotificationFilter{Limit: MaxPageSize})
		if err != nil {
			t.Fatalf("feed: %v", err)
		}
		out := map[string]NotificationItem{}
		for _, it := range page.Items {
			out[it.Title] = it
		}
		return out
	}
	unreadTitles := func() []string {
		t.Helper()
		page, err := svc.ListNotifications(ctx, reader, NotificationFilter{UnreadOnly: true, Limit: MaxPageSize})
		if err != nil {
			t.Fatalf("unread feed: %v", err)
		}
		var titles []string
		for _, it := range page.Items {
			titles = append(titles, it.Title)
		}
		sort.Strings(titles)
		return titles
	}
	bell := func(want int64, latest string) {
		t.Helper()
		n := unread(t, svc, reader)
		var got string
		if n.LatestUnreadAt != nil {
			got = *n.LatestUnreadAt
		}
		if n.Count != want || got != latest {
			t.Errorf("bell = %d up to %q, want %d up to %q", n.Count, got, want, latest)
		}
	}
	at := func(title string) string { return feed()[title].PublishAt }

	// Opened, then marked unread: unread again, with no time read
	if err := svc.MarkRead(ctx, reader, ids["n5"]); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := svc.MarkUnread(ctx, reader, ids["n5"]); err != nil {
		t.Fatalf("unread: %v", err)
	}
	if it := feed()["n5"]; it.IsRead || it.ReadAt != nil {
		t.Errorf("n5 after marking it unread = %+v", it)
	}
	bell(5, at("n5"))

	// Behind the watermark: only the item marked unread is unread again
	if _, err := svc.MarkAllRead(ctx, reader, nil); err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	bell(0, "")
	if err := svc.MarkUnread(ctx, reader, ids["n2"]); err != nil {
		t.Fatalf("unread n2: %v", err)
	}
	f := feed()
	if f["n2"].IsRead || !f["n1"].IsRead || !f["n3"].IsRead {
		t.Errorf("after marking n2 unread: n1 read %v, n2 read %v, n3 read %v", f["n1"].IsRead, f["n2"].IsRead, f["n3"].IsRead)
	}
	bell(1, at("n2"))
	if got := unreadTitles(); !slices.Equal(got, []string{"n2"}) {
		t.Errorf("unread feed = %q, want n2", got)
	}
	if err := svc.MarkUnread(ctx, reader, ids["n4"]); err != nil {
		t.Fatalf("unread n4: %v", err)
	}
	bell(2, at("n4"))
	// Opening one ends its override
	if err := svc.MarkRead(ctx, reader, ids["n4"]); err != nil {
		t.Fatalf("read n4: %v", err)
	}
	if it := feed()["n4"]; !it.IsRead || it.ReadAt == nil {
		t.Errorf("n4 after opening it = %+v", it)
	}
	bell(1, at("n2"))
	// Someone else's state is their own
	if n := unread(t, svc, c.student(c.stuA2User)); n.Count != 5 {
		t.Errorf("another reader's bell = %+v", n)
	}

	// Marking all read up to a cutoff ends the overrides up to it, however
	// far behind the watermark, and no others
	n1, _ := time.Parse(time.RFC3339Nano, at("n1"))
	n2, _ := time.Parse(time.RFC3339Nano, at("n2"))
	if _, err := svc.MarkAllRead(ctx, reader, &n1); err != nil {
		t.Fatalf("mark all read up to n1: %v", err)
	}
	bell(1, at("n2"))
	if _, err := svc.MarkAllRead(ctx, reader, &n2); err != nil {
		t.Fatalf("mark all read up to n2: %v", err)
	}
	bell(0, "")
	if got := unreadTitles(); len(got) != 0 {
		t.Errorf("unread feed after marking all read = %q", got)
	}
	var overrides int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM notification_receipts WHERE institution_id = $1 AND marked_unread`, c.id).Scan(&overrides); err != nil || overrides != 0 {
		t.Errorf("unread overrides left: %d, %v", overrides, err)
	}
	// Opened-by counts openings only: n4 was opened, n2 only marked unread
	for title, want := range map[string]int64{"n4": 1, "n2": 0} {
		item, err := svc.GetBroadcast(ctx, m, ids[title])
		if err != nil || item.ReadCount == nil || *item.ReadCount != want {
			t.Errorf("%s opened by %v (err %v), want %d", title, item.ReadCount, err, want)
		}
	}

	// An override counts only while the item is still the account's
	if err := svc.MarkUnread(ctx, reader, ids["n3"]); err != nil {
		t.Fatalf("unread n3: %v", err)
	}
	bell(1, at("n3"))
	if _, err := svc.Archive(ctx, m, ids["n3"]); err != nil {
		t.Fatalf("archive n3: %v", err)
	}
	bell(0, "")

	// Nothing the account may not see can be marked: another institution's,
	// another audience's, expired or scheduled
	theirs := create(t, svc, other.manager(), announce("theirs", AudienceSchool, RecipientsAll)).ID
	teachers := create(t, svc, m, announce("teachers", AudienceRoles, RecipientsAll, TargetRef{Type: TargetRole, ID: int64(c.roles["teacher"])})).ID
	later := time.Now().Add(24 * time.Hour)
	scheduledIn := announce("scheduled", AudienceSchool, RecipientsAll)
	scheduledIn.PublishAt = &later
	scheduled := create(t, svc, m, scheduledIn).ID
	expired := create(t, svc, m, announce("expired", AudienceSchool, RecipientsAll)).ID
	if _, err := owner.Exec(ctx, `UPDATE announcements SET publish_at = NOW() - interval '2 hours', expires_at = NOW() - interval '1 hour' WHERE id = $1`, expired); err != nil {
		t.Fatalf("expire: %v", err)
	}
	for name, id := range map[string]int64{"another institution's": theirs, "the teachers'": teachers, "a scheduled": scheduled, "an expired": expired, "a missing": 999999999} {
		if err := svc.MarkUnread(ctx, reader, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("marked %s announcement unread: %v", name, err)
		}
	}
	var written int
	if err := owner.QueryRow(ctx, `SELECT COUNT(*) FROM notification_receipts WHERE announcement_id = ANY ($1)`,
		[]int64{theirs, teachers, scheduled, expired}).Scan(&written); err != nil || written != 0 {
		t.Errorf("refused overrides were written: %d, %v", written, err)
	}
}

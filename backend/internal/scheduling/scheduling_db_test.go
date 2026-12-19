package scheduling

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// ist is the zone the fixtures' bookings are written in (UTC+05:30), so the
// timetable's local times differ from UTC's.
var ist = time.FixedZone("IST", 330*60)

// campus is a throwaway institution:
//   - this year's term (current), Grade 10 with sections A (class teacher:
//     teacher A) and B (teacher B), Grade 9 with section A (teacher B)
//   - students: one in each section; a parent of the 10-A student, and one of
//     both Grade 10 students
//   - venues: an exam hall holding one, and Room 101 (code "101")
//   - the timetable: 10-A has Mathematics with teacher A in room 101 on
//     Mondays, 09:00–09:45 (local)
//   - one account per default role, each holding its role
type campus struct {
	id                        int32
	domain                    string
	roles                     map[string]int32
	term                      int32
	g10, g9                   int32
	sa, sb, s9a               int64
	math                      int32
	admin, teacherA, teacherB int64
	stuA1, stuB1, stu9        int64
	stuA1User, stuB1User      int64
	stu9User                  int64
	parentA, parentMulti      int64
	hall, room101             int64
	monday                    time.Time // a Monday (local, midnight) a week or more ahead
}

func (c campus) actor(slug string, user int64) Actor {
	return Actor{InstitutionID: c.id, UserID: user, RoleID: c.roles[slug], Role: slug, Permissions: role.DefaultPermissionsFor(slug)}
}
func (c campus) manager() Actor           { return c.actor("admin", c.admin) }
func (c campus) teacher(user int64) Actor { return c.actor("teacher", user) }
func (c campus) student(user int64) Actor { return c.actor("student", user) }
func (c campus) parent(user int64) Actor  { return c.actor("parent", user) }

// at is a local time on the campus's Monday, plus days, as RFC 3339 (IST).
func (c campus) at(days, hour, minute int) string {
	return c.monday.AddDate(0, 0, days).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute).Format(time.RFC3339)
}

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

// setup is the owner's pool for fixtures and the service, which connects as crm_app.
func setup(t *testing.T) (*pgxpool.Pool, *Service) {
	t.Helper()
	owner := openTestDB(t)
	return owner, NewService(openAppPool(t))
}

func newCampus(t *testing.T, pool *pgxpool.Pool) campus {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("sch%d", time.Now().UnixNano())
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
	c.teacherA = user("teacher", "Asha Teacher")
	c.teacherB = user("teacher", "Ben Teacher")

	today := time.Now().In(ist)
	scan("term", &c.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, 'This year', 'AYX', $2, $3, TRUE, 'active') RETURNING id`,
		c.id, today.AddDate(0, -3, 0).Format(time.DateOnly), today.AddDate(0, 6, 0).Format(time.DateOnly))
	scan("grade 10", &c.g10, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 10', 'G10', 10) RETURNING id`, c.id)
	scan("grade 9", &c.g9, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 9', 'G9', 9) RETURNING id`, c.id)
	section := func(grade int32, name string, teacher int64) int64 {
		var id int64
		scan("section "+name, &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status, teacher_id)
			VALUES ($1, $2, $3, $4, $5, 'active', $6) RETURNING id`, c.id, c.term, grade, name, name[len(name)-1:], teacher)
		return id
	}
	c.sa = section(c.g10, "Grade 10-A", c.teacherA)
	c.sb = section(c.g10, "Grade 10-B", c.teacherB)
	c.s9a = section(c.g9, "Grade 9-A", c.teacherB)
	scan("math", &c.math, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, c.id)

	student := func(name string, grade int32, section int64) (int64, int64) {
		userID := user("student", name)
		var id int64
		scan("student "+name, &id, `
			INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, c.id, userID, fmt.Sprintf("ADM-%d", userID), grade, section)
		return id, userID
	}
	c.stuA1, c.stuA1User = student("Maya A1", c.g10, c.sa)
	c.stuB1, c.stuB1User = student("Zoe B1", c.g10, c.sb)
	c.stu9, c.stu9User = student("Nina Nine", c.g9, c.s9a)
	parent := func(name string, wards ...int64) int64 {
		userID := user("parent", name)
		var guardian int64
		scan("guardian "+name, &guardian, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '555-0100') RETURNING id`, c.id, userID)
		for _, w := range wards {
			// A student has one primary guardian: the first linked
			exec("link "+name, `
				INSERT INTO student_guardians (student_id, guardian_id, is_primary)
				VALUES ($1, $2, NOT EXISTS (SELECT 1 FROM student_guardians WHERE student_id = $1 AND is_primary))`, w, guardian)
		}
		return userID
	}
	c.parentA = parent("Pat A1-parent", c.stuA1)
	c.parentMulti = parent("Mo Multi-parent", c.stuA1, c.stuB1)

	scan("hall", &c.hall, `INSERT INTO venues (institution_id, name, code, venue_type, capacity) VALUES ($1, 'Exam Hall', 'HALL', 'exam_hall', 1) RETURNING id`, c.id)
	scan("room 101", &c.room101, `INSERT INTO venues (institution_id, name, code, capacity) VALUES ($1, 'Room 101', '101', 40) RETURNING id`, c.id)
	var period int32
	scan("period", &period, `
		INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time)
		VALUES ($1, 'Period 1', 1, '09:00', '09:45') RETURNING id`, c.id)
	exec("slot", `
		INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number)
		VALUES ($1, $2, $3, 1, $4, $5, $6, ' 101 ')`, c.id, c.term, c.sa, period, c.math, c.teacherA)

	// A Monday at least a week ahead, inside the term
	d := time.Date(today.Year(), today.Month(), today.Day()+7, 0, 0, 0, 0, ist)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, 1)
	}
	c.monday = d
	return c
}

func sections(ids ...int64) []TargetRef {
	out := make([]TargetRef, len(ids))
	for i, id := range ids {
		out[i] = TargetRef{Type: TargetSection, ID: id}
	}
	return out
}

// exam is a booking of a venue for sections, from and to local times.
func exam(title string, venue int64, from, to string, targets []TargetRef) ScheduleInput {
	audience := AudienceSections
	if len(targets) == 0 {
		audience = AudienceSchool
	}
	return ScheduleInput{
		EventType: TypeExam, Title: title, VenueID: venue, StartsAt: from, EndsAt: to,
		AudienceType: audience, Targets: targets,
	}
}

func mustCreate(t *testing.T, svc *Service, actor Actor, in ScheduleInput) ScheduledEventItem {
	t.Helper()
	item, err := svc.Create(context.Background(), actor, DomainOf(in.EventType), in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return *item
}

func conflictOf(t *testing.T, err error, what string) *ConflictError {
	t.Helper()
	var ce *ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("%s: err = %v, want a ConflictError", what, err)
	}
	return ce
}

func conflictIDs(ce *ConflictError) []int64 {
	var ids []int64
	for _, c := range ce.Conflicts {
		if c.EventID != nil {
			ids = append(ids, *c.EventID)
		}
	}
	slices.Sort(ids)
	return ids
}

func titles(items []ScheduledEventItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Title)
	}
	sort.Strings(out)
	return out
}

func mine(t *testing.T, svc *Service, actor Actor, d Domain, ward *int64) []ScheduledEventItem {
	t.Helper()
	var all []ScheduledEventItem
	f := MyScheduleFilter{WardID: ward, Limit: 2}
	for {
		page, err := svc.ListMy(context.Background(), actor, d, f)
		if err != nil {
			t.Fatalf("schedule of %d: %v", actor.UserID, err)
		}
		all = append(all, page.Items...)
		if !page.HasMore {
			return all
		}
		f.Cursor = page.NextCursor
	}
}

func TestVenueLifecycle(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	manager := c.manager()

	if _, err := svc.CreateVenue(ctx, c.teacher(c.teacherA), VenueInput{Name: "Shed", Capacity: 5}); !errors.Is(err, ErrForbiddenScope) {
		t.Fatalf("a teacher created a venue: %v", err)
	}
	lab, err := svc.CreateVenue(ctx, manager, VenueInput{Name: "Chemistry Lab", Code: " chem  lab ", VenueType: VenueLab, Building: "Science Block", Capacity: 24})
	if err != nil {
		t.Fatalf("create venue: %v", err)
	}
	if lab.Code != "CHEM LAB" || lab.Status != VenueActive || lab.VenueType != VenueLab {
		t.Errorf("created venue = %+v", lab)
	}
	if _, err := svc.CreateVenue(ctx, manager, VenueInput{Name: "Another lab", Code: "Chem Lab", Capacity: 10}); !errors.Is(err, ErrDuplicateVenue) {
		t.Errorf("a duplicate code was accepted: %v", err)
	}
	updated, err := svc.UpdateVenue(ctx, manager, lab.ID, VenueInput{Name: "Chemistry Lab", Code: "CHEM LAB", VenueType: VenueLab, Floor: "2", Capacity: 30})
	if err != nil || updated.Capacity != 30 || updated.Floor != "2" {
		t.Fatalf("update venue = %+v, %v", updated, err)
	}

	// A held booking, and one to come
	past := mustCreate(t, svc, manager, exam("Last week's practical", lab.ID,
		time.Now().Add(-7*24*time.Hour).In(ist).Format(time.RFC3339), time.Now().Add(-7*24*time.Hour+time.Hour).In(ist).Format(time.RFC3339), sections(c.sa)))
	if _, err := svc.SetStatus(ctx, manager, DomainExams, past.ID, StatusInput{Status: StatusCompleted}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	next := mustCreate(t, svc, manager, exam("Practical exam", lab.ID, c.at(0, 10, 0), c.at(0, 11, 0), sections(c.sa)))
	if _, err := svc.SetVenueStatus(ctx, manager, lab.ID, VenueStatusInput{Status: VenueInactive}); !errors.Is(err, ErrVenueInUse) {
		t.Fatalf("a venue with a booking to come was deactivated: %v", err)
	}
	if _, err := svc.Cancel(ctx, manager, DomainExams, next.ID, CancelInput{Reason: "Lab refit"}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	off, err := svc.SetVenueStatus(ctx, manager, lab.ID, VenueStatusInput{Status: VenueInactive})
	if err != nil || off.Status != VenueInactive {
		t.Fatalf("deactivate = %+v, %v", off, err)
	}

	// Not offered for new bookings, but kept in the history
	active, err := svc.ListVenues(ctx, manager, DomainExams, VenueFilter{})
	if err != nil {
		t.Fatalf("list venues: %v", err)
	}
	for _, v := range active {
		if v.ID == lab.ID {
			t.Error("an inactive venue is listed as active")
		}
	}
	for _, status := range []string{VenueInactive, "all"} {
		vs, err := svc.ListVenues(ctx, c.teacher(c.teacherA), DomainExams, VenueFilter{Status: status})
		if err != nil || !slices.ContainsFunc(vs, func(v Venue) bool { return v.ID == lab.ID }) {
			t.Errorf("status=%s does not list the inactive venue: %v", status, err)
		}
	}
	if _, err := svc.Create(ctx, manager, DomainExams, exam("Another practical", lab.ID, c.at(1, 10, 0), c.at(1, 11, 0), sections(c.sa))); !errors.Is(err, ErrVenueInactive) {
		t.Errorf("an inactive venue was booked: %v", err)
	}
	held, err := svc.Get(ctx, manager, DomainExams, past.ID)
	if err != nil || held.Status != StatusCompleted || held.Venue.Status != VenueInactive || held.Venue.Name != "Chemistry Lab" {
		t.Errorf("held booking = %+v, %v", held, err)
	}
	// A held booking never changes again
	if _, err := svc.Update(ctx, manager, DomainExams, past.ID, exam("Renamed", lab.ID, c.at(0, 10, 0), c.at(0, 11, 0), sections(c.sa))); !errors.Is(err, ErrInvalidState) {
		t.Errorf("a completed booking was edited: %v", err)
	}
	if _, err := svc.SetVenueStatus(ctx, manager, lab.ID, VenueStatusInput{Status: VenueActive}); err != nil {
		t.Errorf("reactivate: %v", err)
	}
	if _, err := svc.Availability(ctx, manager, DomainExams, time.Now(), time.Now().Add(32*24*time.Hour)); !errors.Is(err, ErrValidation) {
		t.Errorf("a 32-day window was accepted: %v", err)
	}
}

func TestDoubleBookingIsRefused(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	first := mustCreate(t, svc, m, exam("First", c.room101, c.at(1, 9, 0), c.at(1, 10, 0), nil))
	// Back to back: [09:00, 10:00) and [10:00, 11:00) do not overlap
	second := mustCreate(t, svc, m, exam("Second", c.room101, c.at(1, 10, 0), c.at(1, 11, 0), nil))
	_, err := svc.Create(ctx, m, DomainExams, exam("Overlapping", c.room101, c.at(1, 9, 30), c.at(1, 10, 30), nil))
	ce := conflictOf(t, err, "overlapping booking")
	if got := conflictIDs(ce); !slices.Equal(got, []int64{first.ID, second.ID}) || ce.Conflicts[0].Kind != ConflictVenue || !ce.Conflicts[0].Blocking {
		t.Errorf("conflicts = %+v", ce.Conflicts)
	}

	// Drafts and cancelled bookings hold nothing
	draftIn := exam("Tentative", c.room101, c.at(1, 12, 0), c.at(1, 13, 0), nil)
	draftIn.Status = StatusDraft
	draft := mustCreate(t, svc, m, draftIn)
	mustCreate(t, svc, m, exam("Draft's twin", c.hall, c.at(1, 12, 0), c.at(1, 13, 0), nil))
	taken := mustCreate(t, svc, m, exam("Takes the draft's room", c.room101, c.at(1, 12, 0), c.at(1, 13, 0), nil))
	_, err = svc.SetStatus(ctx, m, DomainExams, draft.ID, StatusInput{Status: StatusScheduled})
	if got := conflictIDs(conflictOf(t, err, "confirming into a taken room")); !slices.Equal(got, []int64{taken.ID}) {
		t.Errorf("confirm conflicts = %v", got)
	}
	if _, err := svc.Cancel(ctx, m, DomainExams, taken.ID, CancelInput{}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if confirmed, err := svc.SetStatus(ctx, m, DomainExams, draft.ID, StatusInput{Status: StatusScheduled}); err != nil || confirmed.Status != StatusScheduled {
		t.Fatalf("confirm into a freed room = %+v, %v", confirmed, err)
	}

	// One supervisor cannot be in two rooms at once
	duty := func(title string, venue int64, from, to string, who int64) ScheduleInput {
		in := exam(title, venue, from, to, nil)
		in.SupervisorUserID = &who
		return in
	}
	mustCreate(t, svc, m, duty("Invigilated", c.hall, c.at(1, 14, 0), c.at(1, 15, 0), c.teacherB))
	_, err = svc.Create(ctx, m, DomainExams, duty("Same invigilator", c.room101, c.at(1, 14, 30), c.at(1, 15, 30), c.teacherB))
	ce = conflictOf(t, err, "supervisor double duty")
	if ce.Conflicts[0].Kind != ConflictSupervisor || ce.Message != supervisorConflictMsg {
		t.Errorf("supervisor conflict = %+v", ce)
	}
	mustCreate(t, svc, m, duty("Another invigilator", c.room101, c.at(1, 14, 30), c.at(1, 15, 30), c.teacherA))

	// Moving a booking onto another is refused; keeping its own time is not
	if _, err := svc.Update(ctx, m, DomainExams, first.ID, exam("First", c.room101, c.at(1, 10, 0), c.at(1, 10, 30), nil)); err == nil {
		t.Error("a booking was moved onto another")
	} else {
		conflictOf(t, err, "move onto another")
	}
	if _, err := svc.Update(ctx, m, DomainExams, first.ID, exam("First, renamed", c.room101, c.at(1, 9, 0), c.at(1, 10, 0), nil)); err != nil {
		t.Errorf("an edit keeping its own slot was refused: %v", err)
	}
	// The database refuses what the service would: a confirmed overlap
	var errDB error
	_, errDB = owner.Exec(ctx, `
		INSERT INTO scheduled_events (institution_id, event_type, title, venue_id, starts_at, ends_at, audience_type, recipient_group)
		VALUES ($1, 'event', 'Sneaked in', $2, $3, $4, 'school', 'all')`, c.id, c.room101, c.at(1, 9, 15), c.at(1, 9, 45))
	if constraint, ok := exclusionOf(errDB); !ok || constraint != venueExclusion {
		t.Errorf("a direct overlapping insert: %v", errDB)
	}
}

func TestConcurrentBookingsOfOneVenue(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	// Two bookers at once, five times over: exactly one wins each time
	for round := 0; round < 5; round++ {
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, errs[i] = svc.Create(ctx, m, DomainExams, exam(fmt.Sprintf("Round %d booker %d", round, i), c.hall,
					c.at(2, 8+2*round, i*15), c.at(2, 9+2*round, i*15), nil))
			}(i)
		}
		close(start)
		wg.Wait()
		won, lost := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case errors.Is(err, ErrConflict):
				lost++
			default:
				t.Fatalf("round %d: unexpected error %v", round, err)
			}
		}
		if won != 1 || lost != 1 {
			t.Fatalf("round %d: %d won, %d lost (errors %v)", round, won, lost, errs)
		}
	}

	// The race the check cannot see: a booking committed between the check
	// and the insert. PostgreSQL's exclusion constraint refuses the insert,
	// and the service answers with the booking that won.
	tx, err := owner.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	var winner int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO scheduled_events (institution_id, event_type, title, venue_id, starts_at, ends_at, audience_type, recipient_group, status)
		VALUES ($1, 'exam', 'Committed first', $2, $3, $4, 'school', 'all', 'scheduled') RETURNING id`,
		c.id, c.hall, c.at(3, 16, 0), c.at(3, 17, 0)).Scan(&winner); err != nil {
		t.Fatalf("winner: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := svc.Create(ctx, m, DomainExams, exam("Checked, then raced", c.hall, c.at(3, 16, 30), c.at(3, 17, 30), nil))
		done <- err
	}()
	// Wait until the insert is blocked on the uncommitted winner
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := owner.QueryRow(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query ILIKE '%INSERT INTO scheduled_events%'`).Scan(&waiting); err != nil {
			t.Fatalf("pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the booking finished before the winner committed: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the booking never waited on the winner")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit winner: %v", err)
	}
	ce := conflictOf(t, <-done, "raced booking")
	if got := conflictIDs(ce); !slices.Equal(got, []int64{winner}) || ce.Message != venueConflictMessage {
		t.Errorf("raced conflict = %+v", ce)
	}
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM scheduled_events WHERE institution_id = $1 AND title = 'Checked, then raced'`, c.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("the losing booking was written (%d, %v)", n, err)
	}
}

func TestTimetableAdvisoryUsesTheBookersLocalTime(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	check := func(in ScheduleInput) *ConflictReport {
		t.Helper()
		r, err := svc.CheckConflicts(ctx, m, DomainExams, ConflictCheckRequest{ScheduleInput: in})
		if err != nil {
			t.Fatalf("check %q: %v", in.Title, err)
		}
		return r
	}
	kinds := func(items []ConflictItem) []string {
		out := []string{}
		for _, it := range items {
			out = append(out, it.Kind)
		}
		return out
	}

	// Monday 09:15 local: 10-A's maths class, in room 101
	local := exam("Quiz", c.room101, c.at(0, 9, 15), c.at(0, 9, 40), sections(c.sa))
	r := check(local)
	if !slices.Contains(kinds(r.Advisories), ConflictTimetable) || len(r.BlockingConflicts) != 0 {
		t.Fatalf("report = %+v", r)
	}
	for _, a := range r.Advisories {
		if a.Kind == ConflictTimetable && (a.SectionName != "Grade 10-A" || a.LocalStart != "09:00" || a.LocalEnd != "09:45" || a.Blocking) {
			t.Errorf("timetable advisory = %+v", a)
		}
	}

	// The same instants written in UTC (Monday 03:45) and in UTC-05:00
	// (Sunday 22:15) are other local times: no class then
	for _, zone := range []*time.Location{time.UTC, time.FixedZone("EST", -5*3600)} {
		start, _ := time.Parse(time.RFC3339, local.StartsAt)
		end, _ := time.Parse(time.RFC3339, local.EndsAt)
		moved := local
		moved.StartsAt, moved.EndsAt = start.In(zone).Format(time.RFC3339), end.In(zone).Format(time.RFC3339)
		if got := kinds(check(moved).Advisories); slices.Contains(got, ConflictTimetable) {
			t.Errorf("in %s: advisories %v", zone, got)
		}
	}

	// Another room and section, but the class's teacher as supervisor
	sup := exam("Invigilation", c.hall, c.at(0, 9, 30), c.at(0, 10, 30), sections(c.s9a))
	sup.SupervisorUserID = &c.teacherA
	found := false
	for _, a := range check(sup).Advisories {
		found = found || (a.Kind == ConflictTimetable && a.SectionName == "Grade 10-A")
	}
	if !found {
		t.Error("the supervisor's class is not flagged")
	}

	// Grade 10 (two students) in a hall for one; and 10-A already has an exam
	mustCreate(t, svc, m, exam("Section A exam", c.room101, c.at(0, 13, 0), c.at(0, 14, 0), sections(c.sa)))
	grade := exam("Grade assembly", c.hall, c.at(0, 13, 30), c.at(0, 14, 30), []TargetRef{{Type: TargetGrade, ID: int64(c.g10)}})
	grade.AudienceType = AudienceGrades
	r = check(grade)
	if r.ExpectedHeadcount != 2 || r.VenueCapacity != 1 {
		t.Errorf("headcount %d, capacity %d", r.ExpectedHeadcount, r.VenueCapacity)
	}
	if got := kinds(r.Advisories); !slices.Contains(got, ConflictCapacity) || !slices.Contains(got, ConflictAudience) {
		t.Errorf("grade advisories = %v", got)
	}
	// Grade 9 shares no learner with it
	nine := exam("Grade 9 quiz", c.hall, c.at(0, 13, 30), c.at(0, 14, 30), sections(c.s9a))
	if got := kinds(check(nine).Advisories); slices.Contains(got, ConflictAudience) {
		t.Errorf("grade 9 advisories = %v", got)
	}
	// The booked room is a blocking conflict
	clash := exam("Clash", c.room101, c.at(0, 13, 30), c.at(0, 14, 30), sections(c.s9a))
	if got := kinds(check(clash).BlockingConflicts); !slices.Equal(got, []string{ConflictVenue}) {
		t.Errorf("blocking = %v", got)
	}
}

func TestBookingsAreIsolatedByInstitution(t *testing.T) {
	owner, svc := setup(t)
	c1, c2 := newCampus(t, owner), newCampus(t, owner)
	ctx := context.Background()

	item := mustCreate(t, svc, c1.manager(), exam("Campus one exam", c1.hall, c1.at(0, 9, 0), c1.at(0, 10, 0), nil))
	var stored int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM scheduled_events WHERE id = $1`, item.ID).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("owner sees %d rows (%v)", stored, err)
	}

	other := c2.manager()
	page, err := svc.List(ctx, other, DomainExams, ScheduleFilter{})
	if err != nil || len(page.Items) != 0 {
		t.Errorf("another institution's board = %+v, %v", page, err)
	}
	if _, err := svc.Get(ctx, other, DomainExams, item.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution read the booking: %v", err)
	}
	if _, err := svc.Update(ctx, other, DomainExams, item.ID, exam("Hijack", c2.hall, c2.at(0, 9, 0), c2.at(0, 10, 0), nil)); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution changed the booking: %v", err)
	}
	if _, err := svc.Cancel(ctx, other, DomainExams, item.ID, CancelInput{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another institution cancelled the booking: %v", err)
	}
	if _, err := svc.Create(ctx, other, DomainExams, exam("Borrowed hall", c1.hall, c2.at(0, 9, 0), c2.at(0, 10, 0), nil)); !errors.Is(err, ErrInvalidTarget) {
		t.Errorf("another institution's venue was booked: %v", err)
	}
	venues, err := svc.ListVenues(ctx, other, DomainExams, VenueFilter{Status: "all"})
	if err != nil {
		t.Fatalf("venues: %v", err)
	}
	for _, v := range venues {
		if v.ID == c1.hall || v.ID == c1.room101 {
			t.Errorf("another institution's venue is listed: %+v", v)
		}
	}
	avail, err := svc.Availability(ctx, other, DomainExams, c1.monday, c1.monday.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("availability: %v", err)
	}
	for _, v := range avail.Venues {
		if len(v.Bookings) != 0 {
			t.Errorf("another institution's booking shows in availability: %+v", v)
		}
	}
	// Under row-level security the tables themselves hold nothing of c1 for c2
	app := openAppPool(t)
	var visible int
	if err := app.QueryRow(tenant.WithInstitution(ctx, c2.id),
		`SELECT (SELECT count(*) FROM scheduled_events WHERE institution_id = $1)
		      + (SELECT count(*) FROM venues WHERE institution_id = $1)
		      + (SELECT count(*) FROM scheduled_event_targets WHERE institution_id = $1)`, c1.id).Scan(&visible); err != nil || visible != 0 {
		t.Errorf("RLS lets c2 see %d of c1's rows (%v)", visible, err)
	}
	// The same venue slot is free in each institution's own hall
	mustCreate(t, svc, other, exam("Campus two exam", c2.hall, c2.at(0, 9, 0), c2.at(0, 10, 0), nil))
}

func TestBookersAreHeldToWhatTheyTeach(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	a, b := c.teacher(c.teacherA), c.teacher(c.teacherB)

	mine := mustCreate(t, svc, a, exam("10-A test", c.room101, c.at(0, 11, 0), c.at(0, 12, 0), sections(c.sa)))
	if mine.SupervisorUserID != nil || !mine.CanEdit {
		t.Errorf("own booking = %+v", mine)
	}
	pupil := exam("Retest", c.room101, c.at(0, 12, 0), c.at(0, 12, 30), []TargetRef{{Type: TargetStudent, ID: c.stuA1}})
	pupil.AudienceType = AudienceIndividuals
	mustCreate(t, svc, a, pupil)
	self := exam("Self-invigilated", c.hall, c.at(0, 15, 0), c.at(0, 16, 0), sections(c.sa))
	self.SupervisorUserID = &c.teacherA
	mustCreate(t, svc, a, self)

	refused := map[string]ScheduleInput{
		"a section not taught": exam("10-B test", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), sections(c.sb)),
		"the whole school":     exam("Assembly", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), nil),
	}
	gradeWide := exam("Grade test", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), []TargetRef{{Type: TargetGrade, ID: int64(c.g10)}})
	gradeWide.AudienceType = AudienceGrades
	refused["a grade"] = gradeWide
	other := exam("Another's pupil", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), []TargetRef{{Type: TargetStudent, ID: c.stuB1}})
	other.AudienceType = AudienceIndividuals
	refused["a student not taught"] = other
	assigned := exam("Assigned duty", c.hall, c.at(1, 9, 0), c.at(1, 10, 0), sections(c.sa))
	assigned.SupervisorUserID = &c.teacherB
	refused["another supervisor"] = assigned
	for what, in := range refused {
		if _, err := svc.Create(ctx, a, DomainExams, in); !errors.Is(err, ErrForbiddenScope) {
			t.Errorf("%s: err = %v, want ErrForbiddenScope", what, err)
		}
	}
	if _, err := svc.CheckConflicts(ctx, a, DomainExams, ConflictCheckRequest{ScheduleInput: refused["a section not taught"]}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a preview for a section not taught: %v", err)
	}

	// Only the author changes their booking
	if _, err := svc.Update(ctx, b, DomainExams, mine.ID, exam("Taken over", c.room101, c.at(0, 11, 0), c.at(0, 12, 0), sections(c.sb))); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("another teacher edited it: %v", err)
	}
	if _, err := svc.Cancel(ctx, b, DomainExams, mine.ID, CancelInput{}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("another teacher cancelled it: %v", err)
	}
	if _, err := svc.SetStatus(ctx, b, DomainExams, mine.ID, StatusInput{Status: StatusCompleted}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("another teacher completed it: %v", err)
	}
	if got, err := svc.Get(ctx, b, DomainExams, mine.ID); err != nil || got.CanEdit {
		t.Errorf("another teacher's view = %+v, %v", got, err)
	}
	// Not yet started: cannot be completed
	if _, err := svc.SetStatus(ctx, a, DomainExams, mine.ID, StatusInput{Status: StatusCompleted}); !errors.Is(err, ErrInvalidState) {
		t.Errorf("completed before it started: %v", err)
	}
	// A manager may change anyone's, and assign any supervisor
	edit := exam("10-A test (moved)", c.room101, c.at(0, 13, 0), c.at(0, 14, 0), sections(c.sa))
	edit.SupervisorUserID = &c.teacherB
	moved, err := svc.Update(ctx, c.manager(), DomainExams, mine.ID, edit)
	if err != nil || moved.SupervisorName != "Ben Teacher" {
		t.Fatalf("manager's edit = %+v, %v", moved, err)
	}
	// The author keeps the supervisor a manager assigned when editing
	edit.Title = "10-A test (final)"
	if _, err := svc.Update(ctx, a, DomainExams, mine.ID, edit); err != nil {
		t.Errorf("the author's edit keeping the assigned supervisor: %v", err)
	}

	// Another's draft is not even visible to a viewer
	draftIn := exam("Unannounced", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), sections(c.sa))
	draftIn.Status = StatusDraft
	draft := mustCreate(t, svc, a, draftIn)
	if _, err := svc.Get(ctx, b, DomainExams, draft.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another teacher read a draft: %v", err)
	}
	if _, err := svc.Cancel(ctx, b, DomainExams, draft.ID, CancelInput{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another teacher cancelled a draft: %v", err)
	}
	board, err := svc.List(ctx, b, DomainExams, ScheduleFilter{Limit: MaxPageSize})
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	if slices.Contains(titles(board.Items), "Unannounced") || !slices.Contains(titles(board.Items), "10-A test (final)") {
		t.Errorf("another teacher's board = %v", titles(board.Items))
	}
	if board, _ := svc.List(ctx, c.manager(), DomainExams, ScheduleFilter{Status: StatusDraft}); !slices.Equal(titles(board.Items), []string{"Unannounced"}) {
		t.Errorf("manager's drafts = %v", titles(board.Items))
	}
	// Booking without viewing: the board is the account's own bookings
	bookOnly := Actor{InstitutionID: c.id, UserID: c.teacherB, Permissions: rbac.Of(rbac.ExamsBook)}
	if board, err := svc.List(ctx, bookOnly, DomainExams, ScheduleFilter{}); err != nil || len(board.Items) != 0 {
		t.Errorf("a booker's own board = %v, %v", board, err)
	}
	// Booking events is not booking exams
	eventsOnly := Actor{InstitutionID: c.id, UserID: c.teacherB, Permissions: rbac.Of(rbac.SchedulingBook, rbac.SchedulingView)}
	if _, err := svc.List(ctx, eventsOnly, DomainExams, ScheduleFilter{}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("scheduling.* read the exam board: %v", err)
	}
}

func TestPersonalSchedules(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	mustCreate(t, svc, m, exam("10-A exam", c.room101, c.at(0, 11, 0), c.at(0, 12, 0), sections(c.sa)))
	mustCreate(t, svc, m, exam("10-B exam", c.room101, c.at(0, 12, 0), c.at(0, 13, 0), sections(c.sb)))
	school := exam("Sports day", c.hall, c.at(1, 9, 0), c.at(1, 12, 0), nil)
	school.EventType, school.RecipientGroup = TypeEvent, RecipientsStudentsAndParents
	mustCreate(t, svc, m, school)
	duty := exam("Grade 9 exam", c.hall, c.at(2, 9, 0), c.at(2, 10, 0), sections(c.s9a))
	duty.SupervisorUserID = &c.teacherA
	mustCreate(t, svc, m, duty)
	called := mustCreate(t, svc, m, exam("10-A called off", c.hall, c.at(3, 9, 0), c.at(3, 10, 0), sections(c.sa)))
	if _, err := svc.Cancel(ctx, m, DomainExams, called.ID, CancelInput{Reason: "Holiday"}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	draftIn := exam("10-A draft", c.hall, c.at(4, 9, 0), c.at(4, 10, 0), sections(c.sa))
	draftIn.Status = StatusDraft
	mustCreate(t, svc, m, draftIn)
	held := mustCreate(t, svc, m, exam("10-A held",
		c.room101, time.Now().Add(-2*time.Hour).In(ist).Format(time.RFC3339), time.Now().Add(-time.Hour).In(ist).Format(time.RFC3339), sections(c.sa)))
	if _, err := svc.SetStatus(ctx, m, DomainExams, held.ID, StatusInput{Status: StatusCompleted}); err != nil {
		t.Fatalf("complete: %v", err)
	}

	want := map[string]struct {
		actor Actor
		ward  *int64
		items []string
	}{
		"10-A student": {c.student(c.stuA1User), nil, []string{"10-A called off", "10-A exam", "10-A held", "Sports day"}},
		"10-B student": {c.student(c.stuB1User), nil, []string{"10-B exam", "Sports day"}},
		"9-A student":  {c.student(c.stu9User), nil, []string{"Grade 9 exam", "Sports day"}},
		"10-A parent":  {c.parent(c.parentA), nil, []string{"10-A called off", "10-A exam", "10-A held", "Sports day"}},
		"both wards":   {c.parent(c.parentMulti), nil, []string{"10-A called off", "10-A exam", "10-A held", "10-B exam", "Sports day"}},
		"ward 10-B":    {c.parent(c.parentMulti), &c.stuB1, []string{"10-B exam", "Sports day"}},
		// Duties, not classes: the invigilator's own schedule
		"invigilator": {c.teacher(c.teacherA), nil, []string{"Grade 9 exam"}},
		// The manager booked them all; drafts are never on a schedule
		"manager": {m, nil, []string{"10-A called off", "10-A exam", "10-A held", "10-B exam", "Grade 9 exam", "Sports day"}},
	}
	for who, w := range want {
		// Each module lists its own: the exams, then the events
		var items []ScheduledEventItem
		for _, d := range []Domain{DomainExams, DomainEvents} {
			for _, it := range mine(t, svc, w.actor, d, w.ward) {
				if !d.Allows(it.EventType) {
					t.Errorf("%s: the %s schedule lists the %s %q", who, d, it.EventType, it.Title)
				}
				items = append(items, it)
			}
		}
		if got := titles(items); !slices.Equal(got, w.items) {
			t.Errorf("%s: %v, want %v", who, got, w.items)
		}
		for _, it := range items {
			switch it.Title {
			case "10-A called off":
				if it.Status != StatusCancelled || it.CancellationReason != "Holiday" || it.CancelledAt == nil {
					t.Errorf("%s: cancelled item = %+v", who, it)
				}
			case "10-A held":
				if it.Status != StatusCompleted {
					t.Errorf("%s: held item = %+v", who, it)
				}
			}
			if w.actor.UserID != c.admin && it.CanEdit {
				t.Errorf("%s may edit %q", who, it.Title)
			}
		}
	}
	// In time order, filtered by a window
	items := mine(t, svc, c.student(c.stuA1User), DomainExams, nil)
	for i := 1; i < len(items); i++ {
		if items[i-1].StartsAt > items[i].StartsAt {
			t.Errorf("out of order: %s before %s", items[i-1].StartsAt, items[i].StartsAt)
		}
	}
	from := c.monday.AddDate(0, 0, 1)
	page, err := svc.ListMy(ctx, c.student(c.stuA1User), DomainExams, MyScheduleFilter{From: &from})
	if err != nil || !slices.Equal(titles(page.Items), []string{"10-A called off"}) {
		t.Errorf("from Tuesday: %v, %v", titles(page.Items), err)
	}
	page, err = svc.ListMy(ctx, c.student(c.stuA1User), DomainEvents, MyScheduleFilter{From: &from})
	if err != nil || !slices.Equal(titles(page.Items), []string{"Sports day"}) {
		t.Errorf("events from Tuesday: %v, %v", titles(page.Items), err)
	}
	// A module's type filter takes its own types only
	if _, err := svc.ListMy(ctx, c.student(c.stuA1User), DomainExams, MyScheduleFilter{EventType: TypeEvent}); !errors.Is(err, ErrValidation) {
		t.Errorf("events asked of the exams schedule: %v", err)
	}
	// A guardian's wards are listed; another child is refused
	page, err = svc.ListMy(ctx, c.parent(c.parentMulti), DomainExams, MyScheduleFilter{})
	if err != nil || len(page.Wards) != 2 {
		t.Errorf("wards = %+v, %v", page.Wards, err)
	}
	if _, err := svc.ListMy(ctx, c.parent(c.parentMulti), DomainExams, MyScheduleFilter{WardID: &c.stu9}); !errors.Is(err, ErrValidation) {
		t.Errorf("another child's schedule: %v", err)
	}
	if _, err := svc.ListMy(ctx, c.student(c.stuA1User), DomainExams, MyScheduleFilter{Status: StatusDraft}); !errors.Is(err, ErrValidation) {
		t.Errorf("drafts asked for: %v", err)
	}
	// One booking, opened: only one on the account's own schedule
	var bExam int64
	for _, it := range mine(t, svc, m, DomainExams, nil) {
		if it.Title == "10-B exam" {
			bExam = it.ID
		}
	}
	if _, err := svc.Get(ctx, c.student(c.stuA1User), DomainExams, bExam); !errors.Is(err, ErrNotFound) {
		t.Errorf("a student opened another section's exam: %v", err)
	}
	if got, err := svc.Get(ctx, c.student(c.stuB1User), DomainExams, bExam); err != nil || got.Title != "10-B exam" {
		t.Errorf("a student's own exam = %+v, %v", got, err)
	}
	if _, err := svc.List(ctx, c.student(c.stuA1User), DomainExams, ScheduleFilter{}); !errors.Is(err, ErrForbiddenScope) {
		t.Errorf("a student read the board: %v", err)
	}
}

func TestScheduleHooksRunInTheBookingsTransaction(t *testing.T) {
	owner, svc := setup(t)
	c := newCampus(t, owner)
	ctx := context.Background()
	m := c.manager()

	var published, cancelled []ScheduleNotice
	var fail error
	svc.SetOnSchedulePublished(func(_ context.Context, _ *db.Queries, n ScheduleNotice) error {
		published = append(published, n)
		return fail
	})
	svc.SetOnScheduleCancelled(func(_ context.Context, _ *db.Queries, n ScheduleNotice) error {
		cancelled = append(cancelled, n)
		return fail
	})

	item := mustCreate(t, svc, m, exam("Physics exam", c.hall, c.at(0, 9, 0), c.at(0, 11, 0), sections(c.sa)))
	if len(published) != 1 || published[0].Rescheduled || published[0].VenueName != "Exam Hall" ||
		published[0].UTCOffsetMinutes != 330 || len(published[0].Targets) != 1 || published[0].EventID != item.ID {
		t.Fatalf("published = %+v", published)
	}
	draftIn := exam("Draft exam", c.room101, c.at(1, 9, 0), c.at(1, 10, 0), sections(c.sa))
	draftIn.Status = StatusDraft
	draft := mustCreate(t, svc, m, draftIn)
	quiet := exam("Quiet exam", c.room101, c.at(2, 9, 0), c.at(2, 10, 0), sections(c.sa))
	no := false
	quiet.NotifyRecipients = &no
	mustCreate(t, svc, m, quiet)
	if len(published) != 1 {
		t.Fatalf("a draft or a quiet booking notified: %+v", published[1:])
	}
	// A new title is not a new plan; a new time is
	renamed := exam("Physics paper 1", c.hall, c.at(0, 9, 0), c.at(0, 11, 0), sections(c.sa))
	if _, err := svc.Update(ctx, m, DomainExams, item.ID, renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	moved := exam("Physics paper 1", c.hall, c.at(0, 13, 0), c.at(0, 15, 0), sections(c.sa))
	if _, err := svc.Update(ctx, m, DomainExams, item.ID, moved); err != nil {
		t.Fatalf("move: %v", err)
	}
	if len(published) != 3 || published[1].Rescheduled || !published[2].Rescheduled {
		t.Errorf("edits notified = %+v", published[1:])
	}
	if _, err := svc.SetStatus(ctx, m, DomainExams, draft.ID, StatusInput{Status: StatusScheduled}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if len(published) != 4 || published[3].EventID != draft.ID || published[3].Rescheduled {
		t.Errorf("confirmation notified = %+v", published[3:])
	}
	if _, err := svc.Cancel(ctx, m, DomainExams, item.ID, CancelInput{Reason: "Clash with the fair"}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if len(cancelled) != 1 || cancelled[0].Reason != "Clash with the fair" || cancelled[0].EventID != item.ID {
		t.Errorf("cancelled = %+v", cancelled)
	}
	draftIn.Title = "Dropped draft"
	dropped := mustCreate(t, svc, m, draftIn)
	if _, err := svc.Cancel(ctx, m, DomainExams, dropped.ID, CancelInput{}); err != nil || len(cancelled) != 1 {
		t.Errorf("a draft's cancellation notified (%v): %+v", err, cancelled)
	}

	// A failing hook rolls the booking back
	fail = errors.New("notifications are down")
	if _, err := svc.Create(ctx, m, DomainExams, exam("Never booked", c.hall, c.at(5, 9, 0), c.at(5, 10, 0), sections(c.sa))); !errors.Is(err, fail) {
		t.Fatalf("create with a failing hook: %v", err)
	}
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM scheduled_events WHERE institution_id = $1 AND title = 'Never booked'`, c.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("a booking whose alert failed was kept (%d, %v)", n, err)
	}
	var audited int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE institution_id = $1 AND category = 'scheduling' AND action = 'scheduling.event.created'`, c.id).Scan(&audited); err != nil || audited != 4 {
		t.Errorf("creation events = %d (%v), want 4", audited, err)
	}
}

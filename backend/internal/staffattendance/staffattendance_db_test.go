package staffattendance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
	schema "github.com/RahulKeyath/class-room-management-system/backend/sql"
)

// The fixtures run on a fixed clock: Wednesday 4 March 2026, 03:00 UTC
// (08:30 at UTC+05:30, the institution's start time). Next week runs from
// Monday 9 to Friday 13 March.
var (
	fixedNow = time.Date(2026, 3, 4, 3, 0, 0, 0, time.UTC)
	ist      = 330
)

// fakeClock is the service's clock in these tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// school is a throwaway institution on a Monday-to-Friday week:
//   - departments Mathematics and Science; Mathematics (in the Mathematics
//     department) and Science courses; sections 10-A, 10-B and 10-C of the
//     current term; periods P1 (09:00-09:45) and P2 (09:45-10:30)
//   - teachers: Asha (maths dept) teaches 10-A maths on Wednesday P1; Ben
//     teaches 10-B maths Wednesday P1; Chen teaches 10-C maths Wednesday P2;
//     Dev (maths dept) teaches 10-C science on Thursday P1; Eve (science
//     dept) teaches 10-B science on Wednesday P2... and 10-C science
//     Wednesday P1
//   - an administrator, a staff member and an exam coordinator, each with a
//     staff profile; a student and a parent, with none
//   - each role granted its default staff attendance permissions, and the
//     standard leave types
type school struct {
	id                        int32
	roles                     map[string]int32
	term                      int32
	sa, sb, sc                int64
	math, science             int32
	deptMath, deptSci         int32
	p1, p2                    int32
	admin, staff, coord       int64
	asha, ben, chen, dev, eve int64
	student, parent           int64
	// staffOf is each staff account's staff profile
	staffOf map[int64]int64
	// slots by name: ashaWedP1, benWedP1, chenWedP2, eveWedP1, eveWedP2, devThuP1
	slots map[string]int64
	// leave types by code
	types map[string]int64
}

func (c school) actor(slug string, user int64) Actor {
	return Actor{InstitutionID: c.id, UserID: user, RoleID: c.roles[slug], Role: slug, Permissions: role.DefaultPermissionsFor(slug)}
}
func (c school) adminActor() Actor        { return c.actor("admin", c.admin) }
func (c school) staffActor() Actor        { return c.actor("staff", c.staff) }
func (c school) teacher(user int64) Actor { return c.actor("teacher", user) }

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
	cfg.MaxConns = 8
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
// (connected as crm_app, on a fixed clock, its alerts raised as the router
// wires them).
func setup(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool, *Service, *fakeClock) {
	t.Helper()
	owner := openTestDB(t)
	app := openAppPool(t)
	svc := NewService(app)
	clock := &fakeClock{t: fixedNow}
	svc.SetClock(clock.Now)
	n := announcements.NewService(app)
	svc.SetOnLeaveSubmitted(func(ctx context.Context, q *db.Queries, ln LeaveNotice) error {
		return n.NotifyStaffLeaveSubmitted(ctx, q, announcements.StaffLeaveNotice{
			InstitutionID: ln.InstitutionID, LeaveID: ln.LeaveID, StaffName: ln.StaffName, LeaveTypeName: ln.LeaveTypeName,
			StartDate: ln.StartDate, EndDate: ln.EndDate, IsHalfDay: ln.IsHalfDay, HalfDaySession: ln.HalfDaySession,
			DaysCount: ln.DaysCount, Reason: ln.Reason, RecipientUserIDs: ln.RecipientUserIDs, By: ln.By,
		})
	})
	svc.SetOnLeaveDecided(func(ctx context.Context, q *db.Queries, dn LeaveDecisionNotice) error {
		return n.NotifyStaffLeaveDecision(ctx, q, announcements.StaffLeaveDecisionNotice{
			InstitutionID: dn.InstitutionID, LeaveID: dn.LeaveID, StaffUserID: dn.StaffUserID, LeaveTypeName: dn.LeaveTypeName,
			StartDate: dn.StartDate, EndDate: dn.EndDate, IsHalfDay: dn.IsHalfDay, HalfDaySession: dn.HalfDaySession,
			DaysCount: dn.DaysCount, Decision: dn.Decision, Note: dn.Note, By: dn.By,
		})
	})
	svc.SetOnSubstituteAssigned(func(ctx context.Context, q *db.Queries, cn CoverageNotice) error {
		return n.NotifyStaffSubstituteAssigned(ctx, q, announcements.StaffSubstituteNotice{
			InstitutionID: cn.InstitutionID, CoverageID: cn.CoverageID, SubstituteUserID: cn.SubstituteUserID, Date: cn.Date,
			PeriodName: cn.PeriodName, StartTime: cn.StartTime, EndTime: cn.EndTime, SectionName: cn.SectionName,
			CourseName: cn.CourseName, RoomNumber: cn.RoomNumber, AbsentName: cn.AbsentName, Reassigned: cn.Reassigned, By: cn.By,
		})
	})
	svc.SetOnAlertWithdrawn(func(ctx context.Context, q *db.Queries, inst int32, refs ...AlertRef) error {
		out := make([]announcements.StaffAlertRef, len(refs))
		for i, r := range refs {
			out[i] = announcements.StaffAlertRef{Kind: r.Kind, ID: r.ID}
		}
		return n.WithdrawStaffAttendanceAlert(ctx, q, inst, out...)
	})
	return owner, app, svc, clock
}

func newSchool(t *testing.T, owner, app *pgxpool.Pool, svc *Service) school {
	t.Helper()
	ctx := context.Background()
	tag := fmt.Sprintf("sa%d", time.Now().UnixNano())
	domain := tag + ".test"
	c := school{roles: map[string]int32{}, staffOf: map[int64]int64{}, slots: map[string]int64{}, types: map[string]int64{}}
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	scan("institution", &c.id, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, domain)
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := owner.Exec(ctx, "DELETE FROM users WHERE institution_id = $1", c.id); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
		if _, err := owner.Exec(ctx, "DELETE FROM institutions WHERE id = $1", c.id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, slug := range []string{"admin", "staff", "exam_coordinator", "teacher", "student", "parent"} {
		var id int32
		scan("role "+slug, &id, `INSERT INTO roles (institution_id, name, slug) VALUES ($1, $2, $3) RETURNING id`, c.id, "Role "+slug, slug)
		c.roles[slug] = id
		for _, p := range role.DefaultPermissionsFor(slug).Slice() {
			if strings.HasPrefix(string(p), "staff_attendance.") {
				exec("grant "+string(p), `INSERT INTO role_permissions (role_id, permission_id) VALUES ($1, $2)`, id, string(p))
			}
		}
	}
	scan("maths dept", &c.deptMath, `INSERT INTO departments (institution_id, name) VALUES ($1, 'Mathematics') RETURNING id`, c.id)
	scan("science dept", &c.deptSci, `INSERT INTO departments (institution_id, name) VALUES ($1, 'Science') RETURNING id`, c.id)
	n := 0
	user := func(slug, name string) int64 {
		n++
		var id int64
		scan(name, &id, `INSERT INTO users (institution_id, role_id, full_name, email, role) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			c.id, c.roles[slug], name, fmt.Sprintf("u%d.%s@%s", n, slug, domain), slug)
		return id
	}
	profile := func(userID int64, dept *int32) {
		var id int64
		scan("profile", &id, `
			INSERT INTO staff_profiles (institution_id, user_id, employee_id, designation, department_id, joining_date)
			VALUES ($1, $2, $3, 'Faculty', $4, '2020-01-01') RETURNING id`, c.id, userID, fmt.Sprintf("EMP-%d", userID), dept)
		c.staffOf[userID] = id
	}
	c.admin = user("admin", "Ada Admin")
	profile(c.admin, nil)
	c.staff = user("staff", "Sam Staff")
	profile(c.staff, nil)
	c.coord = user("exam_coordinator", "Cora Coordinator")
	profile(c.coord, nil)
	c.asha = user("teacher", "Asha Teacher")
	profile(c.asha, &c.deptMath)
	c.ben = user("teacher", "Ben Teacher")
	profile(c.ben, nil)
	c.chen = user("teacher", "Chen Teacher")
	profile(c.chen, nil)
	c.dev = user("teacher", "Dev Teacher")
	profile(c.dev, &c.deptMath)
	c.eve = user("teacher", "Eve Teacher")
	profile(c.eve, &c.deptSci)
	c.student = user("student", "Stu Dent")
	c.parent = user("parent", "Pat Parent")

	scan("term", &c.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, 'This year', 'AYX', '2025-06-01', '2026-05-31', TRUE, 'active') RETURNING id`, c.id)
	var grade int32
	scan("grade", &grade, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 10', 'G10', 10) RETURNING id`, c.id)
	section := func(name string) int64 {
		var id int64
		scan("section "+name, &id, `
			INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status)
			VALUES ($1, $2, $3, $4, $5, 'active') RETURNING id`, c.id, c.term, grade, name, name[len(name)-1:])
		return id
	}
	c.sa, c.sb, c.sc = section("Grade 10-A"), section("Grade 10-B"), section("Grade 10-C")
	scan("maths", &c.math, `INSERT INTO courses (institution_id, name, code, department_id) VALUES ($1, 'Mathematics', 'MATH', $2) RETURNING id`, c.id, c.deptMath)
	scan("science", &c.science, `INSERT INTO courses (institution_id, name, code, department_id) VALUES ($1, 'Science', 'SCI', $2) RETURNING id`, c.id, c.deptSci)
	scan("P1", &c.p1, `INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time) VALUES ($1, 'P1', 1, '09:00', '09:45') RETURNING id`, c.id)
	scan("P2", &c.p2, `INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time) VALUES ($1, 'P2', 2, '09:45', '10:30') RETURNING id`, c.id)
	var brk int32
	scan("break", &brk, `INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time, is_break) VALUES ($1, 'Break', 3, '10:30', '10:45', TRUE) RETURNING id`, c.id)
	slot := func(name string, section int64, dow int, period, course int32, teacher int64) {
		var id int64
		scan("slot "+name, &id, `
			INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`, c.id, c.term, section, dow, period, course, teacher, "R-"+name)
		c.slots[name] = id
	}
	slot("ashaWedP1", c.sa, 3, c.p1, c.math, c.asha)
	slot("benWedP1", c.sb, 3, c.p1, c.math, c.ben)
	slot("chenWedP2", c.sc, 3, c.p2, c.math, c.chen)
	slot("eveWedP1", c.sc, 3, c.p1, c.science, c.eve)
	slot("eveWedP2", c.sb, 3, c.p2, c.science, c.eve)
	slot("devThuP1", c.sc, 4, c.p1, c.science, c.dev)

	// The standard leave types, as a newly registered institution gets them
	if err := tenant.WithTenantTx(ctx, app, c.id, func(tx pgx.Tx) error {
		return svc.SeedInstitutionDefaults(ctx, tx, c.id)
	}); err != nil {
		t.Fatalf("seed leave types: %v", err)
	}
	rows, err := owner.Query(ctx, `SELECT code, id FROM staff_leave_types WHERE institution_id = $1`, c.id)
	if err != nil {
		t.Fatalf("leave types: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var id int64
		if err := rows.Scan(&code, &id); err != nil {
			t.Fatalf("leave type: %v", err)
		}
		c.types[code] = id
	}
	return c
}

// enableSelfCheckin turns self check-in on, the rest of the policy default.
func enableSelfCheckin(t *testing.T, svc *Service, c school) {
	t.Helper()
	if _, err := svc.UpdatePolicy(context.Background(), c.adminActor(), PolicyInput{
		WorkDays: []int{1, 2, 3, 4, 5}, WorkStartTime: "08:30", LateGraceMinutes: 15, HalfDayMinutes: 240, AllowSelfCheckin: true,
	}); err != nil {
		t.Fatalf("enable self check-in: %v", err)
	}
}

func wantErr(t *testing.T, err, target error, what string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: got %v, want %v", what, err, target)
	}
}

// must is v, failing the test when err is not nil: must(f())(t, "what").
func must[T any](v T, err error) func(t *testing.T, what string) T {
	return func(t *testing.T, what string) T {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return v
	}
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

func auditCount(t *testing.T, pool *pgxpool.Pool, inst int32, action string) int {
	t.Helper()
	return count(t, pool, `SELECT COUNT(*) FROM audit_logs WHERE institution_id = $1 AND action = $2 AND category = 'staff_attendance'`, inst, action)
}

// alert is a deduped alert's status and the users it targets ("" when there is none).
func alert(t *testing.T, pool *pgxpool.Pool, inst int32, key string) (string, []int64) {
	t.Helper()
	ctx := context.Background()
	var id int64
	var status string
	err := pool.QueryRow(ctx, `SELECT id, status FROM announcements WHERE institution_id = $1 AND dedupe_key = $2`, inst, key).Scan(&id, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		t.Fatalf("alert %s: %v", key, err)
	}
	rows, err := pool.Query(ctx, `SELECT target_id FROM announcement_targets WHERE announcement_id = $1 AND target_type = 'user' ORDER BY target_id`, id)
	if err != nil {
		t.Fatalf("alert targets: %v", err)
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("alert targets: %v", err)
	}
	return status, users
}

func apply(t *testing.T, svc *Service, a Actor, typeID int64, start, end string) *LeaveItem {
	t.Helper()
	it, err := svc.ApplyLeave(context.Background(), a, LeaveInput{LeaveTypeID: typeID, StartDate: start, EndDate: end, Reason: "Family matters"})
	if err != nil {
		t.Fatalf("apply %s..%s: %v", start, end, err)
	}
	return it
}

// ── Schema ─────────────────────────────────────────────────────────

func TestStaffAttendanceSchema(t *testing.T) {
	owner, app, svc, _ := setup(t)
	c := newSchool(t, owner, app, svc)
	tables := []string{"staff_attendance_policies", "staff_leave_types", "staff_leave_requests", "staff_attendance_records", "staff_substitute_coverages"}
	for _, table := range tables {
		if n := count(t, owner, `SELECT COUNT(*) FROM pg_class WHERE relname = $1 AND relrowsecurity AND relforcerowsecurity`, table); n != 1 {
			t.Errorf("%s: row-level security is not enabled and forced", table)
		}
		if n := count(t, owner, `SELECT COUNT(*) FROM pg_policies WHERE tablename = $1 AND policyname = 'tenant_isolation'`, table); n != 1 {
			t.Errorf("%s has no tenant_isolation policy", table)
		}
		if n := count(t, owner, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = $1 AND column_name = 'institution_id' AND is_nullable = 'NO'`, table); n != 1 {
			t.Errorf("%s has no NOT NULL institution_id", table)
		}
	}
	for _, p := range []rbac.Permission{rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark, rbac.StaffAttendanceManage, rbac.StaffAttendanceExport} {
		if n := count(t, owner, `SELECT COUNT(*) FROM permissions WHERE id = $1 AND category = 'Staff Attendance'`, string(p)); n != 1 {
			t.Errorf("permission %s is not in the catalog", p)
		}
	}
	var codes []string
	for code := range c.types {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	want := slices.Clone(DefaultLeaveTypes)
	slices.Sort(want)
	if !slices.Equal(codes, want) {
		t.Errorf("a new institution's leave types are %v, want %v", codes, want)
	}
	// Seeding again adds nothing
	if err := tenant.WithTenantTx(context.Background(), app, c.id, func(tx pgx.Tx) error {
		return svc.SeedInstitutionDefaults(context.Background(), tx, c.id)
	}); err != nil {
		t.Fatalf("seed again: %v", err)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_leave_types WHERE institution_id = $1`, c.id); n != len(DefaultLeaveTypes) {
		t.Errorf("seeding twice left %d leave types", n)
	}
	var quota float64
	var paid bool
	if err := owner.QueryRow(context.Background(), `SELECT annual_quota, is_paid FROM staff_leave_types WHERE id = $1`, c.types["unpaid"]).Scan(&quota, &paid); err != nil {
		t.Fatal(err)
	}
	if quota != 60 || paid {
		t.Errorf("unpaid leave: quota %v paid %v, want 60 unpaid", quota, paid)
	}
}

// ── Tenancy ────────────────────────────────────────────────────────

func TestStaffAttendanceTenantIsolation(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	one := newSchool(t, owner, app, svc)
	two := newSchool(t, owner, app, svc)
	leave := apply(t, svc, one.teacher(one.asha), one.types["casual"], "2026-03-09", "2026-03-10")
	if _, err := svc.SaveRegister(ctx, one.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: one.staffOf[one.ben], Status: StatusPresent}}}); err != nil {
		t.Fatalf("mark: %v", err)
	}
	other := two.adminActor()
	_, err := svc.GetLeave(ctx, other, leave.ID, nil)
	wantErr(t, err, ErrNotFound, "reading another institution's leave")
	_, err = svc.DecideLeave(ctx, other, leave.ID, true, DecisionInput{})
	wantErr(t, err, ErrNotFound, "approving another institution's leave")
	_, err = svc.CancelLeave(ctx, other, leave.ID, CancelInput{})
	wantErr(t, err, ErrNotFound, "cancelling another institution's leave")
	_, err = svc.UpdateLeaveType(ctx, other, one.types["casual"], LeaveTypeInput{Name: "Mine now", AnnualQuota: 1})
	wantErr(t, err, ErrNotFound, "editing another institution's leave type")
	_, err = svc.SaveRegister(ctx, other, RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: one.staffOf[one.ben], Status: StatusAbsent}}})
	wantErr(t, err, ErrInvalidTarget, "marking another institution's staff")
	_, err = svc.ApplyLeave(ctx, two.teacher(two.asha), LeaveInput{Reason: "Personal", LeaveTypeID: one.types["casual"], StartDate: "2026-03-09", EndDate: "2026-03-09"})
	wantErr(t, err, ErrInvalidTarget, "applying for another institution's leave type")
	_, err = svc.AssignSubstitute(ctx, other, CoverageInput{CoverageDate: "2026-03-11", TimetableSlotID: one.slots["ashaWedP1"], SubstituteStaffID: two.staffOf[two.chen]})
	wantErr(t, err, ErrInvalidTarget, "covering another institution's class")
	page, err := svc.Register(ctx, other, RegisterFilter{Date: "2026-03-04", Limit: 200})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, r := range page.Items {
		if _, mine := two.staffOf[r.UserID]; !mine {
			t.Errorf("institution two's register lists %s of another institution", r.FullName)
		}
	}
	if page.Counts == nil || page.Counts.Total != int32(len(two.staffOf)) || page.Counts.Unmarked != int32(len(two.staffOf)) {
		t.Errorf("institution two's counts = %+v, want %d staff all unmarked", page.Counts, len(two.staffOf))
	}
	queue, err := svc.ListLeave(ctx, other, LeaveFilter{}, nil)
	if err != nil || len(queue.Items) != 0 {
		t.Errorf("institution two's queue = %+v, %v; want empty", queue, err)
	}
	// Under row-level security, the database itself shows one institution's
	// rows only to it, and refuses rows written for another
	tables := []string{"staff_leave_types", "staff_leave_requests", "staff_attendance_records", "staff_attendance_policies"}
	err = tenant.WithTenantTx(ctx, app, two.id, func(tx pgx.Tx) error {
		for _, table := range tables {
			var n int
			if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+table+" WHERE institution_id = $1", one.id).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("institution two sees %d of institution one's %s", n, table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read as institution two: %v", err)
	}
	err = tenant.WithTenantTx(ctx, app, two.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO staff_leave_types (institution_id, code, name) VALUES ($1, 'sneaky', 'Sneaky')`, one.id)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("writing a leave type for another institution: %v, want a row-level security violation", err)
	}
	// Institution one still sees its own
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1`, one.id); n != 1 {
		t.Errorf("institution one has %d register rows, want 1", n)
	}
}

// ── The register ───────────────────────────────────────────────────

func TestStaffAttendanceRegisterIsSparse(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1`, c.id); n != 0 {
		t.Fatalf("a new institution has %d register rows", n)
	}
	page := must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04"}))(t, "register")
	if len(page.Items) != len(c.staffOf) || page.Counts.Unmarked != int32(len(c.staffOf)) || !page.IsWorkDay {
		t.Fatalf("unmarked register: %d items, counts %+v, work day %v", len(page.Items), page.Counts, page.IsWorkDay)
	}
	for _, r := range page.Items {
		if r.RecordID != nil || r.AttendanceDay != "" {
			t.Errorf("%s is marked %q before anyone marked them", r.FullName, r.AttendanceDay)
		}
	}
	// Reading wrote nothing
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1`, c.id); n != 0 {
		t.Fatalf("reading the register wrote %d rows", n)
	}
	checkIn := "2026-03-04T03:10:00Z"
	res := must(svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{
		{StaffID: c.staffOf[c.asha], Status: StatusPresent, CheckInAt: checkIn, CheckOutAt: "2026-03-04T11:10:00Z"},
		{StaffID: c.staffOf[c.ben], Status: StatusAbsent, Remarks: "Unwell"},
	}}))(t, "save")
	if res.Saved != 2 || res.Counts[StatusPresent] != 1 || res.Counts[StatusAbsent] != 1 {
		t.Errorf("save result %+v", res)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1`, c.id); n != 2 {
		t.Errorf("marking two staff wrote %d rows", n)
	}
	var minutes int
	if err := owner.QueryRow(ctx, `SELECT work_minutes FROM staff_attendance_records WHERE staff_id = $1`, c.staffOf[c.asha]).Scan(&minutes); err != nil || minutes != 480 {
		t.Errorf("work minutes %d (%v), want 480", minutes, err)
	}
	page = must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04", Status: StatusUnmarked}))(t, "unmarked filter")
	if len(page.Items) != len(c.staffOf)-2 {
		t.Errorf("unmarked filter: %d, want %d", len(page.Items), len(c.staffOf)-2)
	}
	page = must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04", Search: "asha"}))(t, "search")
	if len(page.Items) != 1 || page.Items[0].AttendanceDay != StatusPresent || page.Items[0].WorkMinutes == nil || *page.Items[0].WorkMinutes != 480 {
		t.Errorf("search for asha: %+v", page.Items)
	}
	page = must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04", DepartmentID: &c.deptMath}))(t, "department")
	if len(page.Items) != 2 || page.Counts.Total != 2 {
		t.Errorf("maths department: %d items, counts %+v; want Asha and Dev", len(page.Items), page.Counts)
	}
	// Paging by name runs through everyone once
	var seen []string
	cursor := ""
	for i := 0; i < 10; i++ {
		p := must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04", Cursor: cursor, Limit: 3}))(t, "page")
		for _, r := range p.Items {
			seen = append(seen, r.FullName)
		}
		if cursor != "" && p.Counts != nil {
			t.Error("a later page carries counts")
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if len(seen) != len(c.staffOf) || !slices.IsSorted(seen) {
		t.Errorf("paged register: %v", seen)
	}
	if n := auditCount(t, owner, c.id, "staff_attendance.register_saved"); n != 1 {
		t.Errorf("register_saved events: %d", n)
	}

	// Rules: no marking ahead, far back only for managers, nothing for the
	// view-only, no newly marked leavers, nobody twice
	_, err := svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-06", Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusPresent}}})
	wantErr(t, err, ErrValidation, "marking two days ahead")
	_, err = svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2025-03-01", Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusPresent}}})
	wantErr(t, err, ErrForbidden, "marking more than a year back without manage")
	must(svc.SaveRegister(ctx, c.adminActor(), RegisterBatch{Date: "2025-03-03", Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusPresent}}}))(t, "a manager marks a year back")
	viewer := c.staffActor()
	viewer.Permissions = rbac.Of(rbac.StaffAttendanceView)
	_, err = svc.SaveRegister(ctx, viewer, RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusPresent}}})
	wantErr(t, err, ErrForbidden, "marking with view alone")
	_, err = svc.SaveRegister(ctx, c.teacher(c.asha), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: c.staffOf[c.asha], Status: StatusPresent}}})
	wantErr(t, err, ErrForbidden, "a teacher marking the register")
	_, err = svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{
		{StaffID: c.staffOf[c.chen], Status: StatusPresent}, {StaffID: c.staffOf[c.chen], Status: StatusAbsent},
	}})
	wantErr(t, err, ErrValidation, "marking someone twice")
	_, err = svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{
		{StaffID: c.staffOf[c.chen], Status: StatusAbsent, CheckInAt: checkIn},
	}})
	wantErr(t, err, ErrValidation, "an absent day with a check-in")
	if _, err := owner.Exec(ctx, `UPDATE staff_profiles SET status = 'resigned' WHERE id = $1`, c.staffOf[c.eve]); err != nil {
		t.Fatal(err)
	}
	_, err = svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: c.staffOf[c.eve], Status: StatusPresent}}})
	wantErr(t, err, ErrInvalidState, "marking a resigned member of staff")
	// A leaver drops off the register of days they have no row on
	page = must(svc.Register(ctx, c.staffActor(), RegisterFilter{Date: "2026-03-04", Search: "Eve"}))(t, "leaver")
	if len(page.Items) != 0 {
		t.Errorf("a resigned member of staff is still on the register: %+v", page.Items)
	}
	// Remarking replaces the day
	must(svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusOnDuty, Remarks: "Exam duty"}}}))(t, "remark")
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND attendance_date = '2026-03-04' AND status = 'on_duty'`, c.staffOf[c.ben]); n != 1 {
		t.Errorf("remarking did not replace the day")
	}
}

// ── Self check-in ──────────────────────────────────────────────────

func TestStaffAttendanceCheckInAndOut(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	off := ist
	in := CheckInput{UTCOffsetMinutes: &off}
	_, err := svc.CheckIn(ctx, c.teacher(c.asha), in)
	wantErr(t, err, ErrForbidden, "checking in while self check-in is off")
	view := must(svc.Self(ctx, c.teacher(c.asha), "", &off))(t, "self")
	if view.CanCheckIn || view.CheckInBlocked == "" {
		t.Errorf("self view offers check-in while it is off: %+v", view)
	}
	enableSelfCheckin(t, svc, c)

	// 08:30 at UTC+05:30: on time
	res := must(svc.CheckIn(ctx, c.teacher(c.asha), in))(t, "check in")
	if res.Late || res.Record.Status != StatusPresent || res.Record.Date != "2026-03-04" || res.Record.Source != SourceSelfCheckin {
		t.Errorf("on-time check-in: %+v", res)
	}
	_, err = svc.CheckIn(ctx, c.teacher(c.asha), in)
	wantErr(t, err, ErrConflict, "checking in twice")
	// 09:00: past 08:30 and 15 minutes' grace
	clock.Set(fixedNow.Add(30 * time.Minute))
	res = must(svc.CheckIn(ctx, c.teacher(c.ben), in))(t, "late check-in")
	if !res.Late || res.Record.Status != StatusLate {
		t.Errorf("late check-in: %+v", res)
	}
	// Two hours in: under the four-hour half day
	clock.Set(fixedNow.Add(2 * time.Hour))
	res = must(svc.CheckOut(ctx, c.teacher(c.asha), in))(t, "short check-out")
	if !res.MarkedHalfDay || res.Record.Status != StatusHalfDay || res.Record.WorkMinutes == nil || *res.Record.WorkMinutes != 120 {
		t.Errorf("short check-out: %+v", res)
	}
	_, err = svc.CheckOut(ctx, c.teacher(c.asha), in)
	wantErr(t, err, ErrConflict, "checking out twice")
	// Eight hours: a full day stays what it was
	clock.Set(fixedNow.Add(30*time.Minute + 8*time.Hour))
	res = must(svc.CheckOut(ctx, c.teacher(c.ben), in))(t, "full check-out")
	if res.MarkedHalfDay || res.Record.Status != StatusLate || *res.Record.WorkMinutes != 480 {
		t.Errorf("full check-out: %+v", res)
	}
	_, err = svc.CheckOut(ctx, c.teacher(c.chen), in)
	wantErr(t, err, ErrInvalidState, "checking out without checking in")
	// A day marked absent takes a check-in; a day on leave does not
	must(svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-04", Entries: []RegisterEntry{{StaffID: c.staffOf[c.chen], Status: StatusAbsent}}}))(t, "mark absent")
	res = must(svc.CheckIn(ctx, c.teacher(c.chen), in))(t, "check in after marked absent")
	if res.Record.Status != StatusLate {
		t.Errorf("absent then checked in late: %+v", res.Record)
	}
	leave := apply(t, svc, c.teacher(c.dev), c.types["sick"], "2026-03-04", "2026-03-04")
	must(svc.DecideLeave(ctx, c.adminActor(), leave.ID, true, DecisionInput{}))(t, "approve")
	_, err = svc.CheckIn(ctx, c.teacher(c.dev), in)
	wantErr(t, err, ErrConflict, "checking in on a day of leave")
	// No staff profile, a leaver, a bad offset
	_, err = svc.CheckIn(ctx, c.actor("student", c.student), in)
	wantErr(t, err, ErrForbidden, "a student checking in")
	noProfile := c.adminActor()
	noProfile.UserID = c.parent
	_, err = svc.CheckIn(ctx, noProfile, in)
	wantErr(t, err, ErrNoStaffProfile, "an account without a staff profile checking in")
	if _, err := owner.Exec(ctx, `UPDATE staff_profiles SET status = 'retired' WHERE id = $1`, c.staffOf[c.eve]); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CheckIn(ctx, c.teacher(c.eve), in)
	wantErr(t, err, ErrInvalidState, "a retired member of staff checking in")
	bad := 900
	_, err = svc.CheckIn(ctx, c.teacher(c.coord), CheckInput{UTCOffsetMinutes: &bad})
	wantErr(t, err, ErrValidation, "an offset past UTC+14:00")
	if n := auditCount(t, owner, c.id, "staff_attendance.checked_in"); n != 3 {
		t.Errorf("checked_in events: %d, want 3", n)
	}
	if n := auditCount(t, owner, c.id, "staff_attendance.checked_out"); n != 2 {
		t.Errorf("checked_out events: %d, want 2", n)
	}
	view = must(svc.Self(ctx, c.teacher(c.asha), "2026-03", &off))(t, "month")
	if !view.HasStaffProfile || view.TodayRecord == nil || view.MonthSummary.HalfDay != 1 || view.MonthSummary.WorkingDays != 3 || view.MonthSummary.Unmarked != 2 {
		t.Errorf("month view: %+v", view.MonthSummary)
	}
	none := must(svc.Self(ctx, noProfile, "", &off))(t, "self without a profile")
	if none.HasStaffProfile || none.CanCheckIn {
		t.Errorf("an account without a profile: %+v", none)
	}
}

// ── Leave ──────────────────────────────────────────────────────────

func TestStaffAttendanceLeaveLifecycle(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	asha := c.teacher(c.asha)

	// Days are counted from the policy, by the server
	leave := apply(t, svc, asha, c.types["casual"], "2026-03-09", "2026-03-11")
	if leave.DaysCount != 3 || leave.Status != LeavePending || !leave.CanCancel || leave.CanDecide {
		t.Fatalf("three weekdays: %+v", leave)
	}
	weekend := apply(t, svc, asha, c.types["earned"], "2026-03-13", "2026-03-16")
	if weekend.DaysCount != 2 {
		t.Errorf("Friday to Monday counts %v working days, want 2", weekend.DaysCount)
	}
	half := must(svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-12", EndDate: "2026-03-12", IsHalfDay: true, HalfDaySession: SessionMorning}))(t, "half day")
	if half.DaysCount != 0.5 {
		t.Errorf("half day counts %v", half.DaysCount)
	}
	_, err := svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-14", EndDate: "2026-03-15"})
	wantErr(t, err, ErrValidation, "a weekend of leave")
	_, err = svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["unpaid"], StartDate: "2026-03-14", EndDate: "2026-03-14", IsHalfDay: true, HalfDaySession: SessionMorning})
	wantErr(t, err, ErrValidation, "half a Saturday")
	_, err = svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["unpaid"], StartDate: "2026-04-01", EndDate: "2026-10-01"})
	wantErr(t, err, ErrValidation, "a leave longer than 180 days")
	_, err = svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["unpaid"], StartDate: "2026-12-30", EndDate: "2027-01-02"})
	wantErr(t, err, ErrValidation, "a leave across two years")
	_, err = svc.ApplyLeave(ctx, asha, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["unpaid"], StartDate: "2025-11-01", EndDate: "2025-11-03"})
	wantErr(t, err, ErrValidation, "a leave more than 90 days back")
	_, err = svc.ApplyLeave(ctx, c.actor("parent", c.parent), LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-09", EndDate: "2026-03-09"})
	wantErr(t, err, ErrForbidden, "a parent applying for leave")
	noProfile := c.adminActor()
	noProfile.UserID = c.student
	_, err = svc.ApplyLeave(ctx, noProfile, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-09", EndDate: "2026-03-09"})
	wantErr(t, err, ErrNoStaffProfile, "an account that is not staff applying")

	// The managers are told; the applicant is not
	status, targets := alert(t, owner, c.id, fmt.Sprintf("staff_leave_submitted:%d", leave.ID))
	if status != "published" || !slices.Equal(targets, []int64{c.admin}) {
		t.Errorf("leave request alert: %q to %v, want published to the admin", status, targets)
	}
	var link string
	if err := owner.QueryRow(ctx, `SELECT link_path FROM announcements WHERE dedupe_key = $1`, fmt.Sprintf("staff_leave_submitted:%d", leave.ID)).Scan(&link); err != nil || link != fmt.Sprintf("/staff-attendance?leave=%d", leave.ID) {
		t.Errorf("leave alert link %q (%v)", link, err)
	}

	// Staff may read the queue but not decide
	queue := must(svc.ListLeave(ctx, c.staffActor(), LeaveFilter{Status: LeavePending}, nil))(t, "queue")
	if len(queue.Items) != 3 || queue.Items[0].CanDecide {
		t.Errorf("staff queue: %d items, first decidable %v", len(queue.Items), queue.Items[0].CanDecide)
	}
	_, err = svc.DecideLeave(ctx, c.staffActor(), leave.ID, true, DecisionInput{})
	wantErr(t, err, ErrForbidden, "staff approving leave")
	_, err = svc.GetLeave(ctx, c.teacher(c.ben), leave.ID, nil)
	wantErr(t, err, ErrNotFound, "a colleague reading someone's leave")
	if got := must(svc.GetLeave(ctx, asha, leave.ID, nil))(t, "own leave"); !got.IsOwn {
		t.Error("own leave is not marked own")
	}

	// Approval marks each working day on the register in the same transaction
	approved := must(svc.DecideLeave(ctx, c.adminActor(), leave.ID, true, DecisionInput{Note: "Enjoy"}))(t, "approve")
	if approved.Status != LeaveApproved || approved.ReviewNote != "Enjoy" || approved.ReviewerName != "Ada Admin" {
		t.Errorf("approved: %+v", approved)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND status = 'on_leave' AND source = 'leave_approval' AND leave_request_id = $2`, c.staffOf[c.asha], leave.ID); n != 3 {
		t.Errorf("approving three days wrote %d on_leave rows", n)
	}
	_, err = svc.DecideLeave(ctx, c.adminActor(), leave.ID, false, DecisionInput{})
	wantErr(t, err, ErrInvalidState, "rejecting approved leave")
	if status, _ := alert(t, owner, c.id, fmt.Sprintf("staff_leave_submitted:%d", leave.ID)); status != "archived" {
		t.Errorf("the request alert is %q after the decision, want archived", status)
	}
	status, targets = alert(t, owner, c.id, fmt.Sprintf("staff_leave_decision:%d", leave.ID))
	if status != "published" || !slices.Equal(targets, []int64{c.asha}) {
		t.Errorf("decision alert: %q to %v", status, targets)
	}
	var priority string
	if err := owner.QueryRow(ctx, `SELECT priority FROM announcements WHERE dedupe_key = $1`, fmt.Sprintf("staff_leave_decision:%d", leave.ID)).Scan(&priority); err != nil || priority != "normal" {
		t.Errorf("approval alert priority %q (%v), want normal", priority, err)
	}
	// A half day approved marks a half day
	must(svc.DecideLeave(ctx, c.adminActor(), half.ID, true, DecisionInput{}))(t, "approve half day")
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND attendance_date = '2026-03-12' AND status = 'half_day'`, c.staffOf[c.asha]); n != 1 {
		t.Error("an approved half day is not marked a half day")
	}
	// A rejection is important news
	must(svc.DecideLeave(ctx, c.adminActor(), weekend.ID, false, DecisionInput{Note: "Busy week"}))(t, "reject")
	if err := owner.QueryRow(ctx, `SELECT priority FROM announcements WHERE dedupe_key = $1`, fmt.Sprintf("staff_leave_decision:%d", weekend.ID)).Scan(&priority); err != nil || priority != "important" {
		t.Errorf("rejection alert priority %q (%v), want important", priority, err)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE leave_request_id = $1`, weekend.ID); n != 0 {
		t.Errorf("a rejected leave wrote %d register rows", n)
	}

	// Balances: casual 12 a year, 3.5 used
	bal := must(svc.Balances(ctx, asha, 2026, nil))(t, "balances")
	var casual *LeaveBalance
	for i := range bal.Items {
		if bal.Items[i].Code == "casual" {
			casual = &bal.Items[i]
		}
	}
	if casual == nil || casual.UsedDays != 3.5 || casual.PendingDays != 0 || casual.AvailableDays == nil || *casual.AvailableDays != 8.5 {
		t.Errorf("casual balance: %+v", casual)
	}

	// The applicant cancels approved leave before it starts: its days come off the register
	cancelled := must(svc.CancelLeave(ctx, asha, leave.ID, CancelInput{}))(t, "cancel")
	if cancelled.Status != LeaveCancelled {
		t.Errorf("cancelled: %+v", cancelled)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE leave_request_id = $1`, leave.ID); n != 0 {
		t.Errorf("cancelling left %d register rows", n)
	}
	_, err = svc.CancelLeave(ctx, asha, leave.ID, CancelInput{})
	wantErr(t, err, ErrInvalidState, "cancelling twice")
	for _, action := range []string{"leave_requested", "leave_approved", "leave_rejected", "leave_cancelled"} {
		if n := auditCount(t, owner, c.id, "staff_attendance."+action); n == 0 {
			t.Errorf("no %s event", action)
		}
	}
	mine := must(svc.MyLeave(ctx, asha, "", "", 2, nil))(t, "my leave")
	if !mine.HasStaffProfile || len(mine.Items) != 2 || mine.NextCursor == nil || mine.Items[0].StartDate != "2026-03-13" {
		t.Errorf("my leave page: %+v", mine)
	}
	rest := must(svc.MyLeave(ctx, asha, "", *mine.NextCursor, 2, nil))(t, "my leave page 2")
	if len(rest.Items) != 1 || rest.Items[0].StartDate != "2026-03-09" || rest.NextCursor != nil {
		t.Errorf("my leave page 2: %+v", rest)
	}
}

func TestStaffAttendanceLeaveOverlapAndQuota(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	ben := c.teacher(c.ben)
	first := apply(t, svc, ben, c.types["casual"], "2026-03-09", "2026-03-10")
	_, err := svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["sick"], StartDate: "2026-03-10", EndDate: "2026-03-11"})
	wantErr(t, err, ErrConflict, "overlapping pending leave")
	// Morning and afternoon of one day do not clash; a third half does
	must(svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-12", EndDate: "2026-03-12", IsHalfDay: true, HalfDaySession: SessionMorning}))(t, "morning")
	must(svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["sick"], StartDate: "2026-03-12", EndDate: "2026-03-12", IsHalfDay: true, HalfDaySession: SessionAfternoon}))(t, "afternoon")
	_, err = svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-12", EndDate: "2026-03-12", IsHalfDay: true, HalfDaySession: SessionMorning})
	wantErr(t, err, ErrConflict, "a second morning")
	_, err = svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-12", EndDate: "2026-03-12"})
	wantErr(t, err, ErrConflict, "a whole day over two halves")
	// A rejected or cancelled leave frees its days
	must(svc.CancelLeave(ctx, ben, first.ID, CancelInput{}))(t, "cancel")
	apply(t, svc, ben, c.types["sick"], "2026-03-10", "2026-03-11")

	// A two-day allowance: pending counts at application, approved at approval
	short := must(svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "short", Name: "Short leave", AnnualQuota: 2, IsPaid: true}))(t, "create type")
	chen := c.teacher(c.chen)
	a := apply(t, svc, chen, short.ID, "2026-03-16", "2026-03-16")
	b := apply(t, svc, chen, short.ID, "2026-03-17", "2026-03-17")
	_, err = svc.ApplyLeave(ctx, chen, LeaveInput{LeaveTypeID: short.ID, StartDate: "2026-03-18", EndDate: "2026-03-18"})
	wantErr(t, err, ErrConflict, "past the allowance with pending leave")
	// Another year has its own allowance
	_, err = svc.ApplyLeave(ctx, chen, LeaveInput{LeaveTypeID: short.ID, StartDate: "2027-01-04", EndDate: "2027-01-04"})
	if err != nil {
		t.Errorf("next year's allowance: %v", err)
	}
	must(svc.DecideLeave(ctx, c.adminActor(), a.ID, true, DecisionInput{}))(t, "approve a")
	// The allowance cut to one: approving b would take it past
	must(svc.UpdateLeaveType(ctx, c.adminActor(), short.ID, LeaveTypeInput{Name: "Short leave", AnnualQuota: 1, IsPaid: true}))(t, "cut")
	_, err = svc.DecideLeave(ctx, c.adminActor(), b.ID, true, DecisionInput{})
	wantErr(t, err, ErrConflict, "approving past the allowance")
	if got := must(svc.GetLeave(ctx, c.adminActor(), b.ID, nil))(t, "b"); got.Status != LeavePending {
		t.Errorf("a refused approval changed the leave to %s", got.Status)
	}
	// Unlimited (0) has no cap
	open := must(svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "open", Name: "Open", AnnualQuota: 0}))(t, "unlimited")
	big := apply(t, svc, chen, open.ID, "2026-04-01", "2026-06-30")
	if big.DaysCount != 65 {
		t.Errorf("April to June counts %v working days, want 65", big.DaysCount)
	}
	must(svc.ApplyLeave(ctx, c.teacher(c.dev), LeaveInput{LeaveTypeID: short.ID, StartDate: "2026-03-20", EndDate: "2026-03-20"}))(t, "no reason where none is required")
	// Archived types are not offered
	must(svc.UpdateLeaveType(ctx, c.adminActor(), open.ID, LeaveTypeInput{Name: "Open", Status: TypeArchived}))(t, "archive")
	_, err = svc.ApplyLeave(ctx, c.teacher(c.dev), LeaveInput{LeaveTypeID: open.ID, StartDate: "2026-03-16", EndDate: "2026-03-16"})
	wantErr(t, err, ErrInvalidTarget, "applying for an archived type")
	// A type that requires a reason refuses leave without one
	must(svc.UpdateLeaveType(ctx, c.adminActor(), c.types["duty"], LeaveTypeInput{Name: "Duty leave", AnnualQuota: 30, IsPaid: true, RequiresReason: true}))(t, "require reason")
	_, err = svc.ApplyLeave(ctx, c.teacher(c.dev), LeaveInput{LeaveTypeID: c.types["duty"], StartDate: "2026-03-16", EndDate: "2026-03-16"})
	wantErr(t, err, ErrValidation, "leave without a required reason")
}

func TestStaffAttendanceLeaveConcurrency(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	ben := c.teacher(c.ben)
	const tries = 6
	errs := make([]error, tries)
	var wg sync.WaitGroup
	for i := range tries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.ApplyLeave(ctx, ben, LeaveInput{Reason: "Personal", LeaveTypeID: c.types["casual"], StartDate: "2026-03-18", EndDate: "2026-03-19"})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrConflict):
			t.Errorf("a concurrent application failed with %v, want a conflict", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d of %d concurrent overlapping applications succeeded, want 1", ok, tries)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_leave_requests WHERE staff_id = $1`, c.staffOf[c.ben]); n != 1 {
		t.Errorf("%d leave requests saved, want 1", n)
	}
	// Concurrent applications for different days against a two-day allowance
	short := must(svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "short", Name: "Short", AnnualQuota: 2}))(t, "type")
	days := []string{"2026-03-23", "2026-03-24", "2026-03-25", "2026-03-26", "2026-03-27"}
	errs = make([]error, len(days))
	for i, d := range days {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.ApplyLeave(ctx, ben, LeaveInput{LeaveTypeID: short.ID, StartDate: d, EndDate: d})
		}()
	}
	wg.Wait()
	ok = 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrConflict) {
			t.Errorf("unexpected error %v", err)
		}
	}
	if ok != 2 {
		t.Errorf("%d one-day applications fit a two-day allowance, want 2", ok)
	}
}

func TestStaffAttendanceSeparationOfDuties(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	admin := c.adminActor()
	// The sole manager decides their own leave
	own := apply(t, svc, admin, c.types["casual"], "2026-03-09", "2026-03-09")
	if !own.CanDecide {
		t.Error("the sole manager is not offered their own decision")
	}
	if status, targets := alert(t, owner, c.id, fmt.Sprintf("staff_leave_submitted:%d", own.ID)); status != "archived" && status != "" || len(targets) != 0 {
		t.Errorf("the sole manager was told of their own request: %q %v", status, targets)
	}
	sum := must(svc.Summary(ctx, admin, nil))(t, "summary")
	if !sum.SoleManager || !sum.CanManage || sum.Self == nil || sum.Self.PendingLeave != 1 {
		t.Errorf("summary: %+v", sum)
	}
	must(svc.DecideLeave(ctx, admin, own.ID, true, DecisionInput{}))(t, "approve own as sole manager")
	// With a second manager, one's own leave is theirs to decide
	var second int64
	if err := owner.QueryRow(ctx, `INSERT INTO users (institution_id, role_id, full_name, email, role) VALUES ($1, $2, 'Second Admin', $3, 'admin') RETURNING id`,
		c.id, c.roles["admin"], fmt.Sprintf("second.%d@sod.test", c.id)).Scan(&second); err != nil {
		t.Fatal(err)
	}
	mine := apply(t, svc, admin, c.types["casual"], "2026-03-10", "2026-03-10")
	if mine.CanDecide {
		t.Error("a manager is offered their own decision while another manager could")
	}
	_, targets := alert(t, owner, c.id, fmt.Sprintf("staff_leave_submitted:%d", mine.ID))
	if !slices.Equal(targets, []int64{second}) {
		t.Errorf("request alert targets %v, want the other manager", targets)
	}
	_, err := svc.DecideLeave(ctx, admin, mine.ID, true, DecisionInput{})
	wantErr(t, err, ErrInvalidState, "approving one's own leave with another manager")
	_, err = svc.DecideLeave(ctx, admin, mine.ID, false, DecisionInput{})
	wantErr(t, err, ErrInvalidState, "rejecting one's own leave with another manager")
	must(svc.DecideLeave(ctx, c.actor("admin", second), mine.ID, true, DecisionInput{}))(t, "the other manager approves")
	// A suspended manager no longer counts
	if _, err := owner.Exec(ctx, `UPDATE users SET status = 'inactive' WHERE id = $1`, second); err != nil {
		t.Fatal(err)
	}
	third := apply(t, svc, admin, c.types["casual"], "2026-03-11", "2026-03-11")
	must(svc.DecideLeave(ctx, admin, third.ID, false, DecisionInput{}))(t, "sole active manager again")
}

func TestStaffAttendanceCancellationRules(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	dev := c.teacher(c.dev)
	pending := apply(t, svc, dev, c.types["casual"], "2026-03-02", "2026-03-03")
	must(svc.CancelLeave(ctx, dev, pending.ID, CancelInput{}))(t, "cancel own pending, past dates and all")
	started := apply(t, svc, dev, c.types["sick"], "2026-03-04", "2026-03-06")
	must(svc.DecideLeave(ctx, c.adminActor(), started.ID, true, DecisionInput{}))(t, "approve")
	_, err := svc.CancelLeave(ctx, dev, started.ID, CancelInput{})
	wantErr(t, err, ErrForbidden, "the applicant cancelling approved leave that has started")
	_, err = svc.CancelLeave(ctx, c.teacher(c.ben), started.ID, CancelInput{})
	wantErr(t, err, ErrNotFound, "a colleague cancelling someone's leave")
	_, err = svc.CancelLeave(ctx, c.staffActor(), started.ID, CancelInput{})
	wantErr(t, err, ErrNotFound, "staff without manage cancelling someone's leave")
	// A day of it checked into stays on the register as worked
	enableSelfCheckin(t, svc, c)
	if _, err := owner.Exec(ctx, `UPDATE staff_attendance_records SET check_in_at = $2, status = 'present' WHERE staff_id = $1 AND attendance_date = '2026-03-05'`,
		c.staffOf[c.dev], fixedNow.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	clock.Set(fixedNow.Add(time.Hour))
	must(svc.CancelLeave(ctx, c.adminActor(), started.ID, CancelInput{}))(t, "a manager cancels started leave")
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1`, c.staffOf[c.dev]); n != 1 {
		t.Errorf("%d register rows left, want the one day checked into", n)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND attendance_date = '2026-03-05' AND leave_request_id IS NULL`, c.staffOf[c.dev]); n != 1 {
		t.Error("the checked-in day still points at the cancelled leave")
	}
	status, targets := alert(t, owner, c.id, fmt.Sprintf("staff_leave_decision:%d", started.ID))
	if status != "published" || !slices.Equal(targets, []int64{c.dev}) {
		t.Errorf("a manager's cancellation: alert %q to %v, want the applicant told", status, targets)
	}
}

// ── Substitute cover ───────────────────────────────────────────────

func TestStaffAttendanceCoverage(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	// The morning of Wednesday 11 March: absences are marked on the day
	const day = "2026-03-11"
	clock.Set(time.Date(2026, 3, 11, 2, 0, 0, 0, time.UTC))
	staff := c.staffActor()
	leave := apply(t, svc, c.teacher(c.asha), c.types["casual"], day, day)
	must(svc.DecideLeave(ctx, c.adminActor(), leave.ID, true, DecisionInput{}))(t, "approve")
	// Eve is marked absent: neither cancelling Asha's leave nor anything
	// else releases cover for her classes
	must(svc.SaveRegister(ctx, c.adminActor(), RegisterBatch{Date: day, Entries: []RegisterEntry{{StaffID: c.staffOf[c.eve], Status: StatusAbsent}}}))(t, "mark eve absent")

	cov := must(svc.CoverageDay(ctx, staff, day, nil))(t, "coverage day")
	if len(cov.Items) != 3 || cov.Uncovered != 3 || cov.Covered != 0 || !cov.CanAssign {
		t.Fatalf("coverage day: %+v", cov)
	}
	for _, it := range cov.Items {
		if it.SlotID == c.slots["ashaWedP1"] && (it.AbsentStaffID != c.staffOf[c.asha] || it.LeaveRequestID == nil || *it.LeaveRequestID != leave.ID || it.DayStatus != StatusOnLeave) {
			t.Errorf("Asha's period: %+v", it)
		}
	}
	_, err := svc.CoverageDay(ctx, c.teacher(c.ben), day, nil)
	wantErr(t, err, ErrForbidden, "a teacher reading the cover board")

	cands := must(svc.Candidates(ctx, staff, day, c.slots["ashaWedP1"]))(t, "candidates")
	var names []string
	for _, cd := range cands.Items {
		names = append(names, cd.FullName+":"+cd.Match)
	}
	// Ben teaches then, Eve is away, Asha is the absent teacher; staff who
	// do not teach are not offered
	if want := []string{"Chen Teacher:subject", "Dev Teacher:department"}; !slices.Equal(names, want) {
		t.Errorf("candidates %v, want %v", names, want)
	}
	_, err = svc.Candidates(ctx, c.teacher(c.chen), day, c.slots["ashaWedP1"])
	wantErr(t, err, ErrForbidden, "a teacher listing candidates")
	_, err = svc.Candidates(ctx, staff, "2026-03-12", c.slots["ashaWedP1"])
	wantErr(t, err, ErrValidation, "a Wednesday period on a Thursday")

	// Two classes in the same period given to one substitute at once: the
	// database lets one through
	slotsP1 := []int64{c.slots["ashaWedP1"], c.slots["eveWedP1"]}
	errs := make([]error, 2)
	items := make([]*CoverageItem, 2)
	var wg sync.WaitGroup
	for i, slot := range slotsP1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items[i], errs[i] = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: slot, SubstituteStaffID: c.staffOf[c.dev]})
		}()
	}
	wg.Wait()
	won, lost := -1, -1
	for i, err := range errs {
		switch {
		case err == nil:
			won = i
		case errors.Is(err, ErrConflict):
			lost = i
		default:
			t.Fatalf("concurrent cover: %v", err)
		}
	}
	if won < 0 || lost < 0 {
		t.Fatalf("concurrent cover of two classes by one substitute: %v", errs)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_substitute_coverages WHERE institution_id = $1 AND substitute_staff_id = $2 AND status <> 'cancelled'`, c.id, c.staffOf[c.dev]); n != 1 {
		t.Fatalf("Dev holds %d covers of one period", n)
	}
	wonCover := items[won]
	status, targets := alert(t, owner, c.id, fmt.Sprintf("staff_sub_assigned:%d", wonCover.ID))
	if status != "published" || !slices.Equal(targets, []int64{c.dev}) {
		t.Errorf("substitute alert: %q to %v", status, targets)
	}
	var body, link string
	if err := owner.QueryRow(ctx, `SELECT body, link_path FROM announcements WHERE dedupe_key = $1`, fmt.Sprintf("staff_sub_assigned:%d", wonCover.ID)).Scan(&body, &link); err != nil {
		t.Fatal(err)
	}
	if link != "/staff-attendance?tab=coverages" || !strings.Contains(body, "P1 (09:00–09:45)") || !strings.Contains(body, "room R-") {
		t.Errorf("substitute alert body %q link %q", body, link)
	}

	// Reassigning the won period to Chen frees Dev for the other
	re := must(svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: slotsP1[won], SubstituteStaffID: c.staffOf[c.chen], Note: "Swap"}))(t, "reassign")
	if re.ID != wonCover.ID || re.SubstituteStaffID != c.staffOf[c.chen] || re.Note != "Swap" {
		t.Errorf("reassigned: %+v", re)
	}
	if _, targets := alert(t, owner, c.id, fmt.Sprintf("staff_sub_assigned:%d", wonCover.ID)); !slices.Equal(targets, []int64{c.chen}) {
		t.Errorf("after reassignment the alert targets %v, want Chen", targets)
	}
	other := must(svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: slotsP1[lost], SubstituteStaffID: c.staffOf[c.dev]}))(t, "dev takes the other")
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: slotsP1[lost], SubstituteStaffID: c.staffOf[c.chen]})
	wantErr(t, err, ErrConflict, "Chen covering two classes in P1")
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["ashaWedP1"], SubstituteStaffID: c.staffOf[c.ben]})
	wantErr(t, err, ErrConflict, "Ben covering while teaching")
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["eveWedP2"], SubstituteStaffID: c.staffOf[c.asha]})
	wantErr(t, err, ErrConflict, "Asha covering on her day of leave")
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["ashaWedP1"], SubstituteStaffID: c.staffOf[c.asha]})
	wantErr(t, err, ErrValidation, "a teacher covering their own class")
	// Chen is not away: only a manager gives her class cover
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["chenWedP2"], SubstituteStaffID: c.staffOf[c.dev]})
	wantErr(t, err, ErrInvalidState, "cover for a teacher who is not away, without manage")
	must(svc.AssignSubstitute(ctx, c.adminActor(), CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["chenWedP2"], SubstituteStaffID: c.staffOf[c.dev]}))(t, "a manager overrides")
	if _, err := owner.Exec(ctx, `UPDATE staff_profiles SET status = 'resigned' WHERE id = $1`, c.staffOf[c.ben]); err != nil {
		t.Fatal(err)
	}
	_, err = svc.AssignSubstitute(ctx, c.adminActor(), CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["eveWedP2"], SubstituteStaffID: c.staffOf[c.ben]})
	wantErr(t, err, ErrInvalidState, "a resigned substitute")
	_, err = svc.AssignSubstitute(ctx, c.teacher(c.chen), CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["eveWedP2"], SubstituteStaffID: c.staffOf[c.chen]})
	wantErr(t, err, ErrForbidden, "a teacher assigning cover")

	// Duties as the substitute sees them
	duties := must(svc.MyCoverages(ctx, c.teacher(c.dev), "", 0))(t, "dev's duties")
	if !duties.HasStaffProfile || len(duties.Items) != 2 {
		t.Errorf("Dev's duties: %+v", duties)
	}

	// Cancelling Asha's leave releases its cover still to come
	ashaCover := wonCover.ID
	if slotsP1[won] != c.slots["ashaWedP1"] {
		ashaCover = other.ID
	}
	must(svc.CancelLeave(ctx, c.adminActor(), leave.ID, CancelInput{}))(t, "cancel asha's leave")
	var st string
	if err := owner.QueryRow(ctx, `SELECT status FROM staff_substitute_coverages WHERE id = $1`, ashaCover).Scan(&st); err != nil || st != CoverageCancelled {
		t.Errorf("Asha's cover is %q (%v) after her leave was cancelled", st, err)
	}
	if status, _ := alert(t, owner, c.id, fmt.Sprintf("staff_sub_assigned:%d", ashaCover)); status != "archived" {
		t.Errorf("the released cover's alert is %q, want archived", status)
	}
	eveCover := other.ID + wonCover.ID - ashaCover
	if err := owner.QueryRow(ctx, `SELECT status FROM staff_substitute_coverages WHERE id = $1`, eveCover).Scan(&st); err != nil || st != CoverageAssigned {
		t.Errorf("Eve's cover is %q (%v), want still assigned", st, err)
	}

	// Completing, then nothing more
	done := must(svc.SetCoverageStatus(ctx, staff, eveCover, CoverageStatusInput{Status: CoverageCompleted}))(t, "complete")
	if done.Status != CoverageCompleted {
		t.Errorf("completed: %+v", done)
	}
	_, err = svc.SetCoverageStatus(ctx, staff, eveCover, CoverageStatusInput{Status: CoverageCancelled})
	wantErr(t, err, ErrInvalidState, "cancelling a completed cover")
	// Cora (free, and not away) is refused for the period's cover being completed
	_, err = svc.AssignSubstitute(ctx, c.adminActor(), CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["eveWedP1"], SubstituteStaffID: c.staffOf[c.coord]})
	wantErr(t, err, ErrConflict, "reassigning a completed cover")
	if !strings.Contains(err.Error(), "completed") {
		t.Errorf("reassigning a completed cover: %v, want it refused as completed", err)
	}
	_, err = svc.SetCoverageStatus(ctx, c.teacher(c.dev), eveCover, CoverageStatusInput{Status: CoverageCancelled})
	wantErr(t, err, ErrForbidden, "a teacher changing cover")
	_, err = svc.SetCoverageStatus(ctx, staff, eveCover, CoverageStatusInput{Status: "assigned"})
	wantErr(t, err, ErrValidation, "setting a cover back to assigned")
	for _, action := range []string{"coverage_assigned", "coverage_updated"} {
		if n := auditCount(t, owner, c.id, "staff_attendance."+action); n == 0 {
			t.Errorf("no %s event", action)
		}
	}

	// Deleting an account cascades through its attendance, leave and cover
	if _, err := owner.Exec(ctx, `DELETE FROM users WHERE id = $1`, c.dev); err != nil {
		t.Fatalf("deleting a substitute's account: %v", err)
	}
	if _, err := owner.Exec(ctx, `DELETE FROM users WHERE id = $1`, c.asha); err != nil {
		t.Fatalf("deleting an absent teacher's account: %v", err)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_leave_requests WHERE institution_id = $1 AND staff_id = $2`, c.id, c.staffOf[c.asha]); n != 0 {
		t.Errorf("%d of a deleted account's leave requests remain", n)
	}
}

// ── Reports, policy and leave types ────────────────────────────────

func TestStaffAttendanceExport(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	must(svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-02", Entries: []RegisterEntry{
		{StaffID: c.staffOf[c.asha], Status: StatusPresent, CheckInAt: "2026-03-02T03:00:00Z", CheckOutAt: "2026-03-02T09:00:00Z", Remarks: "=HYPERLINK(\"x\")"},
		{StaffID: c.staffOf[c.ben], Status: StatusAbsent},
	}}))(t, "mark monday")
	must(svc.SaveRegister(ctx, c.staffActor(), RegisterBatch{Date: "2026-03-03", Entries: []RegisterEntry{
		{StaffID: c.staffOf[c.asha], Status: StatusLate},
	}}))(t, "mark tuesday")
	sum := must(svc.Export(ctx, c.staffActor(), ExportFilter{From: "2026-03-01", To: "2026-03-31"}))(t, "summary")
	if sum.Kind != ExportSummary || len(sum.Rows) != len(c.staffOf) || !slices.Equal(sum.Header, SummaryHeader) || sum.Truncated {
		t.Fatalf("summary: %d rows, header %v", len(sum.Rows), sum.Header)
	}
	var asha []string
	for _, r := range sum.Rows {
		if r[1] == "Asha Teacher" {
			asha = r
		}
	}
	// Working days to "today" (4 March): Mon 2, Tue 3, Wed 4; marked 2
	want := map[string]string{"Working days": "3", "Marked days": "2", "Present": "1", "Late": "1", "Unmarked working days": "1", "Hours worked": "6.00"}
	for col, v := range want {
		if i := slices.Index(SummaryHeader, col); asha == nil || asha[i] != v {
			t.Errorf("Asha's %s = %v, want %s", col, asha, v)
		}
	}
	daily := must(svc.Export(ctx, c.staffActor(), ExportFilter{Kind: ExportDaily, From: "2026-03-01", To: "2026-03-31", DepartmentID: &c.deptMath}))(t, "daily")
	if len(daily.Rows) != 2 || daily.Rows[0][0] != "2026-03-02" || daily.Rows[0][6] != "2026-03-02 03:00:00" || daily.Rows[0][11] != "=HYPERLINK(\"x\")" {
		t.Errorf("daily rows: %v", daily.Rows)
	}
	staffID := c.staffOf[c.ben]
	one := must(svc.Export(ctx, c.staffActor(), ExportFilter{Kind: ExportDaily, From: "2026-03-01", To: "2026-03-31", StaffID: &staffID}))(t, "one person")
	if len(one.Rows) != 1 || one.Rows[0][5] != StatusAbsent {
		t.Errorf("Ben's days: %v", one.Rows)
	}
	_, err := svc.Export(ctx, c.teacher(c.asha), ExportFilter{})
	wantErr(t, err, ErrForbidden, "a teacher exporting")
	_, err = svc.Export(ctx, c.staffActor(), ExportFilter{From: "2026-01-01", To: "2026-04-04"})
	wantErr(t, err, ErrValidation, "a 94-day report")
	_, err = svc.Export(ctx, c.staffActor(), ExportFilter{Kind: "everything"})
	wantErr(t, err, ErrValidation, "an unknown kind")
	if n := auditCount(t, owner, c.id, "staff_attendance.exported"); n != 3 {
		t.Errorf("exported events: %d, want 3", n)
	}
}

func TestStaffAttendancePolicyAndLeaveTypes(t *testing.T) {
	owner, app, svc, _ := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	p := must(svc.GetPolicy(ctx, c.teacher(c.asha)))(t, "default policy")
	if !p.IsDefault || !slices.Equal(p.WorkDays, []int{1, 2, 3, 4, 5}) || p.WorkStartTime != "08:30" || p.AllowSelfCheckin {
		t.Errorf("default policy: %+v", p)
	}
	_, err := svc.GetPolicy(ctx, c.actor("student", c.student))
	wantErr(t, err, ErrForbidden, "a student reading the policy")
	_, err = svc.UpdatePolicy(ctx, c.staffActor(), PolicyInput{WorkDays: []int{1}, WorkStartTime: "09:00", HalfDayMinutes: 240})
	wantErr(t, err, ErrForbidden, "staff changing the policy")
	for name, in := range map[string]PolicyInput{
		"no days":        {WorkStartTime: "09:00", HalfDayMinutes: 240},
		"day 8":          {WorkDays: []int{1, 8}, WorkStartTime: "09:00", HalfDayMinutes: 240},
		"a day twice":    {WorkDays: []int{1, 1}, WorkStartTime: "09:00", HalfDayMinutes: 240},
		"bad time":       {WorkDays: []int{1}, WorkStartTime: "25:00", HalfDayMinutes: 240},
		"long grace":     {WorkDays: []int{1}, WorkStartTime: "09:00", LateGraceMinutes: 241, HalfDayMinutes: 240},
		"short half day": {WorkDays: []int{1}, WorkStartTime: "09:00", HalfDayMinutes: 10},
	} {
		_, err := svc.UpdatePolicy(ctx, c.adminActor(), in)
		wantErr(t, err, ErrValidation, name)
	}
	// A six-day week counts Saturdays
	up := must(svc.UpdatePolicy(ctx, c.adminActor(), PolicyInput{WorkDays: []int{6, 1, 2, 3, 4, 5}, WorkStartTime: "09:00", LateGraceMinutes: 10, HalfDayMinutes: 200, AllowSelfCheckin: true}))(t, "update")
	if up.IsDefault || !slices.Equal(up.WorkDays, []int{1, 2, 3, 4, 5, 6}) || up.WorkStartTime != "09:00" {
		t.Errorf("updated policy: %+v", up)
	}
	sat := apply(t, svc, c.teacher(c.asha), c.types["casual"], "2026-03-13", "2026-03-16")
	if sat.DaysCount != 3 {
		t.Errorf("Friday to Monday on a six-day week: %v days, want 3", sat.DaysCount)
	}
	if n := auditCount(t, owner, c.id, "staff_attendance.policy_updated"); n != 1 {
		t.Errorf("policy_updated events: %d", n)
	}
	_, err = svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "casual", Name: "Again", AnnualQuota: 1})
	wantErr(t, err, ErrConflict, "a duplicate code")
	_, err = svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "Bad Code", Name: "x"})
	wantErr(t, err, ErrValidation, "a malformed code")
	_, err = svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "quarter", Name: "Quarter", AnnualQuota: 1.25})
	wantErr(t, err, ErrValidation, "a quota in quarter days")
	_, err = svc.CreateLeaveType(ctx, c.staffActor(), LeaveTypeInput{Code: "mine", Name: "Mine"})
	wantErr(t, err, ErrForbidden, "staff creating a leave type")
	study := must(svc.CreateLeaveType(ctx, c.adminActor(), LeaveTypeInput{Code: "study", Name: "Study leave", AnnualQuota: 5.5}))(t, "create")
	must(svc.UpdateLeaveType(ctx, c.adminActor(), study.ID, LeaveTypeInput{Code: "ignored", Name: "Study", AnnualQuota: 5.5, Status: TypeArchived}))(t, "archive")
	all := must(svc.ListLeaveTypes(ctx, c.adminActor(), true))(t, "all types")
	active := must(svc.ListLeaveTypes(ctx, c.teacher(c.asha), true))(t, "teacher's types")
	if len(all.Items) != len(DefaultLeaveTypes)+1 || len(active.Items) != len(DefaultLeaveTypes) {
		t.Errorf("types: manager sees %d, teacher %d", len(all.Items), len(active.Items))
	}
	var code string
	if err := owner.QueryRow(ctx, `SELECT code FROM staff_leave_types WHERE id = $1`, study.ID).Scan(&code); err != nil || code != "study" {
		t.Errorf("a leave type's code changed to %q (%v)", code, err)
	}
	if n := auditCount(t, owner, c.id, "staff_attendance.leave_type_saved"); n != 2 {
		t.Errorf("leave_type_saved events: %d, want 2", n)
	}
}

// ── Regressions ────────────────────────────────────────────────────

// dayRow is a member of staff's register row for a day: its status, source
// and leave ("" and 0 when there is no row).
func dayRow(t *testing.T, owner *pgxpool.Pool, staffID int64, date string) (status, source string, leaveID int64) {
	t.Helper()
	err := owner.QueryRow(context.Background(), `
		SELECT status, source, COALESCE(leave_request_id, 0) FROM staff_attendance_records
		WHERE staff_id = $1 AND attendance_date = $2`, staffID, date).Scan(&status, &source, &leaveID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", 0
	}
	if err != nil {
		t.Fatalf("day row: %v", err)
	}
	return status, source, leaveID
}

func candidateNames(t *testing.T, svc *Service, a Actor, date string, slot int64) []string {
	t.Helper()
	var names []string
	for _, cd := range must(svc.Candidates(context.Background(), a, date, slot))(t, "candidates").Items {
		names = append(names, cd.FullName+":"+cd.Match)
	}
	return names
}

// boardPeriod is a slot's period on a day's cover board (ok false when it
// is not on it).
func boardPeriod(t *testing.T, svc *Service, a Actor, date string, slot int64) (CoveragePeriod, bool) {
	t.Helper()
	for _, it := range must(svc.CoverageDay(context.Background(), a, date, nil))(t, "cover board").Items {
		if it.SlotID == slot {
			return it, true
		}
	}
	return CoveragePeriod{}, false
}

// A day of approved leave the register marks present again is no longer the
// leave's: cover, the clash check and candidates go by the register. Leave
// written over a checked-in day carries no times; a half day keeps them.
func TestStaffAttendanceRegisterOverridesLeave(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	const day = "2026-03-11"
	off := ist
	in := CheckInput{UTCOffsetMinutes: &off}
	admin, staff := c.adminActor(), c.staffActor()
	enableSelfCheckin(t, svc, c)
	// 07:30 and 08:30 at UTC+05:30 on Wednesday 11 March
	clock.Set(time.Date(2026, 3, 11, 2, 0, 0, 0, time.UTC))
	must(svc.CheckIn(ctx, c.teacher(c.asha), in))(t, "asha checks in")
	clock.Set(time.Date(2026, 3, 11, 3, 0, 0, 0, time.UTC))
	must(svc.CheckOut(ctx, c.teacher(c.asha), in))(t, "asha checks out")
	must(svc.CheckIn(ctx, c.teacher(c.ben), in))(t, "ben checks in")

	sick := apply(t, svc, c.teacher(c.asha), c.types["sick"], day, day)
	must(svc.DecideLeave(ctx, admin, sick.ID, true, DecisionInput{UTCOffsetMinutes: &off}))(t, "approve asha's day")
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records
		WHERE staff_id = $1 AND attendance_date = $2 AND status = 'on_leave' AND source = 'leave_approval' AND leave_request_id = $3
		  AND check_in_at IS NULL AND check_out_at IS NULL AND work_minutes IS NULL`, c.staffOf[c.asha], day, sick.ID); n != 1 {
		t.Fatal("a day on leave written over a checked-in day kept its times")
	}
	morning := must(svc.ApplyLeave(ctx, c.teacher(c.ben), LeaveInput{
		LeaveTypeID: c.types["casual"], StartDate: day, EndDate: day, IsHalfDay: true, HalfDaySession: SessionMorning, Reason: "Clinic",
	}))(t, "ben applies for the morning")
	must(svc.DecideLeave(ctx, admin, morning.ID, true, DecisionInput{}))(t, "approve ben's morning")
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records
		WHERE staff_id = $1 AND attendance_date = $2 AND status = 'half_day' AND check_in_at IS NOT NULL`, c.staffOf[c.ben], day); n != 1 {
		t.Error("a half day of leave written over a checked-in day lost its check-in")
	}

	// Before the override: Asha is away and her class needs cover
	if p, ok := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); !ok || p.DayStatus != StatusOnLeave {
		t.Fatalf("Asha's period before the override: %+v (on the board: %v)", p, ok)
	}
	sum := must(svc.Summary(ctx, staff, &off))(t, "summary before")
	if sum.UncoveredPeriods == nil || *sum.UncoveredPeriods != 2 {
		t.Fatalf("uncovered before the override: %v, want 2 (Asha's and Ben's P1)", sum.UncoveredPeriods)
	}
	if got, want := candidateNames(t, svc, staff, day, c.slots["chenWedP2"]), []string{"Ben Teacher:subject", "Dev Teacher:department"}; !slices.Equal(got, want) {
		t.Errorf("candidates before the override: %v, want %v", got, want)
	}
	_, err := svc.AssignSubstitute(ctx, admin, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["chenWedP2"], SubstituteStaffID: c.staffOf[c.asha]})
	wantErr(t, err, ErrConflict, "a substitute on leave")

	// A leave manager marks her present: the link to the leave is cut
	must(svc.SaveRegister(ctx, admin, RegisterBatch{Date: day, Entries: []RegisterEntry{{StaffID: c.staffOf[c.asha], Status: StatusPresent}}}))(t, "override")
	if status, source, leaveID := dayRow(t, owner, c.staffOf[c.asha], day); status != StatusPresent || source != SourceRegister || leaveID != 0 {
		t.Fatalf("the overridden day: %s %s leave %d, want present by the register, no leave", status, source, leaveID)
	}
	if p, ok := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); ok {
		t.Errorf("Asha, marked present, still on the cover board: %+v", p)
	}
	sum = must(svc.Summary(ctx, staff, &off))(t, "summary after")
	if sum.UncoveredPeriods == nil || *sum.UncoveredPeriods != 1 {
		t.Errorf("uncovered after the override: %v, want 1 (Ben's)", sum.UncoveredPeriods)
	}
	if got, want := candidateNames(t, svc, staff, day, c.slots["chenWedP2"]), []string{"Asha Teacher:subject", "Ben Teacher:subject", "Dev Teacher:department"}; !slices.Equal(got, want) {
		t.Errorf("candidates after the override: %v, want %v", got, want)
	}
	// Not away now: cover for her class needs a leave manager
	_, err = svc.AssignSubstitute(ctx, staff, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["ashaWedP1"], SubstituteStaffID: c.staffOf[c.dev]})
	wantErr(t, err, ErrInvalidState, "cover for a teacher marked present")
	// ...and she may cover a class herself
	must(svc.AssignSubstitute(ctx, admin, CoverageInput{CoverageDate: day, TimetableSlotID: c.slots["chenWedP2"], SubstituteStaffID: c.staffOf[c.asha]}))(t, "asha covers")
	// Cancelling the leave leaves the register's day as it was marked
	must(svc.CancelLeave(ctx, admin, sick.ID, CancelInput{}))(t, "cancel the overridden leave")
	if status, source, _ := dayRow(t, owner, c.staffOf[c.asha], day); status != StatusPresent || source != SourceRegister {
		t.Errorf("after cancelling the overridden leave: %s %s", status, source)
	}
}

// A morning and an afternoon off on one day are the whole day: on the
// register, the cover board and to the clash check. Cancelling either half
// puts the other back as a half day; a day the register overrides stays.
func TestStaffAttendanceBothHalvesOfADay(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	const day = "2026-03-11"
	clock.Set(time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC))
	admin, staff := c.adminActor(), c.staffActor()
	half := func(user int64, session string) *LeaveItem {
		t.Helper()
		it := must(svc.ApplyLeave(ctx, c.teacher(user), LeaveInput{
			LeaveTypeID: c.types["casual"], StartDate: day, EndDate: day, IsHalfDay: true, HalfDaySession: session, Reason: "Errands",
		}))(t, "apply for the "+session)
		must(svc.DecideLeave(ctx, admin, it.ID, true, DecisionInput{}))(t, "approve the "+session)
		return it
	}

	// Asha: the morning, then the afternoon
	am := half(c.asha, SessionMorning)
	if status, _, leaveID := dayRow(t, owner, c.staffOf[c.asha], day); status != StatusHalfDay || leaveID != am.ID {
		t.Fatalf("the morning off: %s, leave %d", status, leaveID)
	}
	if p, _ := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); p.DayStatus != StatusHalfDay || p.LeaveSession != SessionMorning {
		t.Errorf("the morning off, on the board: %+v", p)
	}
	pm := half(c.asha, SessionAfternoon)
	if status, _, leaveID := dayRow(t, owner, c.staffOf[c.asha], day); status != StatusOnLeave || leaveID != pm.ID {
		t.Fatalf("both halves off: %s, leave %d, want on leave", status, leaveID)
	}
	if p, _ := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); p.DayStatus != StatusOnLeave || p.LeaveSession != "" {
		t.Errorf("both halves off, on the board: day %q session %q, want on_leave and none", p.DayStatus, p.LeaveSession)
	}
	if got, want := candidateNames(t, svc, staff, day, c.slots["chenWedP2"]), []string{"Ben Teacher:subject", "Dev Teacher:department"}; !slices.Equal(got, want) {
		t.Errorf("candidates with Asha off all day: %v, want %v", got, want)
	}
	// Unmarked (no register row at all), the leave alone says the same
	bam, bpm := half(c.ben, SessionMorning), half(c.ben, SessionAfternoon)
	if _, err := owner.Exec(ctx, `DELETE FROM staff_attendance_records WHERE staff_id = $1`, c.staffOf[c.ben]); err != nil {
		t.Fatal(err)
	}
	if p, ok := boardPeriod(t, svc, staff, day, c.slots["benWedP1"]); !ok || p.DayStatus != StatusOnLeave || p.LeaveSession != "" ||
		p.LeaveRequestID == nil || *p.LeaveRequestID != min(bam.ID, bpm.ID) {
		t.Errorf("both halves off, unmarked: %+v", p)
	}

	// Cancelling the half approved first: the afternoon stands
	must(svc.CancelLeave(ctx, admin, am.ID, CancelInput{}))(t, "cancel asha's morning")
	if status, source, leaveID := dayRow(t, owner, c.staffOf[c.asha], day); status != StatusHalfDay || source != SourceLeaveApproval || leaveID != pm.ID {
		t.Errorf("after cancelling the morning: %s %s leave %d, want the afternoon's half day", status, source, leaveID)
	}
	if p, _ := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); p.DayStatus != StatusHalfDay || p.LeaveSession != SessionAfternoon {
		t.Errorf("the afternoon left, on the board: %+v", p)
	}
	must(svc.CancelLeave(ctx, admin, pm.ID, CancelInput{}))(t, "cancel asha's afternoon")
	if status, _, _ := dayRow(t, owner, c.staffOf[c.asha], day); status != "" {
		t.Errorf("no leave left, the register still says %s", status)
	}
	if _, ok := boardPeriod(t, svc, staff, day, c.slots["ashaWedP1"]); ok {
		t.Error("no leave left, Asha's class still needs cover")
	}

	// Eve: cancelling the half the day's row points at puts the other back
	eam, epm := half(c.eve, SessionMorning), half(c.eve, SessionAfternoon)
	must(svc.CancelLeave(ctx, admin, epm.ID, CancelInput{}))(t, "cancel eve's afternoon")
	if status, _, leaveID := dayRow(t, owner, c.staffOf[c.eve], day); status != StatusHalfDay || leaveID != eam.ID {
		t.Errorf("after cancelling the afternoon: %s leave %d, want the morning's half day", status, leaveID)
	}

	// Ben, marked present by a leave manager: cancelling a half leaves it
	must(svc.SaveRegister(ctx, admin, RegisterBatch{Date: day, Entries: []RegisterEntry{{StaffID: c.staffOf[c.ben], Status: StatusPresent}}}))(t, "mark ben present")
	must(svc.CancelLeave(ctx, admin, bam.ID, CancelInput{}))(t, "cancel ben's morning")
	if status, source, _ := dayRow(t, owner, c.staffOf[c.ben], day); status != StatusPresent || source != SourceRegister {
		t.Errorf("a day the register overrides, after cancelling a half: %s %s", status, source)
	}
	var restored int
	if err := owner.QueryRow(ctx, `SELECT (metadata->>'register_days_restored')::INT FROM audit_logs
		WHERE institution_id = $1 AND action = 'staff_attendance.leave_cancelled' AND resource_id = $2`, c.id, strconv.FormatInt(am.ID, 10)).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Errorf("the cancellation's audit says %d days restored, want 1", restored)
	}
}

// A shift past midnight stays open the next morning: Self and Summary say
// so, checking out closes it, and no second check-in opens before it does.
func TestStaffAttendanceOvernightShift(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	enableSelfCheckin(t, svc, c)
	off := ist
	in := CheckInput{UTCOffsetMinutes: &off}
	asha := c.teacher(c.asha)
	// 20:30 on Wednesday 4 March at UTC+05:30
	clock.Set(time.Date(2026, 3, 4, 15, 0, 0, 0, time.UTC))
	must(svc.CheckIn(ctx, asha, in))(t, "evening check-in")
	view := must(svc.Self(ctx, asha, "", &off))(t, "self that evening")
	if view.OpenCheckIn == nil || view.OpenCheckIn.Date != "2026-03-04" || !view.CanCheckOut || view.CanCheckIn {
		t.Fatalf("that evening: open %+v, check in %v, out %v", view.OpenCheckIn, view.CanCheckIn, view.CanCheckOut)
	}

	// 06:30 the next morning: yesterday's shift is still open
	clock.Set(time.Date(2026, 3, 5, 1, 0, 0, 0, time.UTC))
	view = must(svc.Self(ctx, asha, "", &off))(t, "self next morning")
	if view.Today != "2026-03-05" || view.TodayRecord != nil {
		t.Fatalf("next morning: today %s, record %+v", view.Today, view.TodayRecord)
	}
	if view.OpenCheckIn == nil || view.OpenCheckIn.Date != "2026-03-04" || view.OpenCheckIn.CheckInAt == nil || !view.CanCheckOut {
		t.Errorf("next morning, the open shift: %+v, can check out %v", view.OpenCheckIn, view.CanCheckOut)
	}
	if view.CanCheckIn || view.CheckInBlocked != "Check out from yesterday before checking in today." {
		t.Errorf("next morning, check-in: %v %q", view.CanCheckIn, view.CheckInBlocked)
	}
	sum := must(svc.Summary(ctx, asha, &off))(t, "summary next morning")
	if sum.Self == nil || !sum.Self.CheckedIn || sum.Self.CheckedOut || sum.Self.OpenCheckInDate == nil ||
		*sum.Self.OpenCheckInDate != "2026-03-04" || sum.Self.TodayStatus != "" {
		t.Errorf("summary next morning: %+v", sum.Self)
	}
	_, err := svc.CheckIn(ctx, asha, in)
	wantErr(t, err, ErrConflict, "checking in with yesterday's shift open")
	if err == nil || !strings.Contains(err.Error(), "check out from 2026-03-04") {
		t.Errorf("the refusal: %v", err)
	}
	if n := count(t, owner, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1`, c.staffOf[c.asha]); n != 1 {
		t.Errorf("%d rows after the refused check-in, want yesterday's only", n)
	}

	res := must(svc.CheckOut(ctx, asha, in))(t, "check out of yesterday")
	if res.Record.Date != "2026-03-04" || res.Record.WorkMinutes == nil || *res.Record.WorkMinutes != 600 {
		t.Errorf("checking out closed %+v, want yesterday after ten hours", res.Record)
	}
	view = must(svc.Self(ctx, asha, "", &off))(t, "self after checking out")
	if view.OpenCheckIn != nil || view.CanCheckOut || !view.CanCheckIn || view.CheckInBlocked != "" {
		t.Errorf("after checking out: open %+v, in %v, out %v, %q", view.OpenCheckIn, view.CanCheckIn, view.CanCheckOut, view.CheckInBlocked)
	}
	sum = must(svc.Summary(ctx, asha, &off))(t, "summary after checking out")
	if sum.Self.CheckedIn || sum.Self.OpenCheckInDate != nil {
		t.Errorf("summary after checking out: %+v", sum.Self)
	}

	// Today's own check-in is the open one now
	res = must(svc.CheckIn(ctx, asha, in))(t, "check in today")
	if res.Record.Date != "2026-03-05" {
		t.Errorf("checked in on %s", res.Record.Date)
	}
	view = must(svc.Self(ctx, asha, "", &off))(t, "self checked in today")
	if view.OpenCheckIn == nil || view.OpenCheckIn.Date != "2026-03-05" || !view.CanCheckOut || view.CanCheckIn {
		t.Errorf("checked in today: open %+v, in %v, out %v", view.OpenCheckIn, view.CanCheckIn, view.CanCheckOut)
	}
	sum = must(svc.Summary(ctx, asha, &off))(t, "summary checked in today")
	if !sum.Self.CheckedIn || sum.Self.OpenCheckInDate != nil {
		t.Errorf("summary checked in today: %+v", sum.Self)
	}
}

// Unmarked working days count up to today: leave approved ahead, marked
// on the register but after today, takes nothing off them. "Today" is the
// device's, for the report and the register and cover board's default day.
func TestStaffAttendanceExportCountsUpToToday(t *testing.T) {
	owner, app, svc, clock := setup(t)
	ctx := context.Background()
	c := newSchool(t, owner, app, svc)
	staff := c.staffActor()
	must(svc.SaveRegister(ctx, staff, RegisterBatch{Date: "2026-03-02", Entries: []RegisterEntry{{StaffID: c.staffOf[c.asha], Status: StatusPresent}}}))(t, "mark monday")
	ahead := apply(t, svc, c.teacher(c.asha), c.types["casual"], "2026-03-09", "2026-03-11")
	must(svc.DecideLeave(ctx, c.adminActor(), ahead.ID, true, DecisionInput{}))(t, "approve next week")
	// 20:00 UTC on Wednesday 4 March: already Thursday 5th at UTC+05:30
	clock.Set(time.Date(2026, 3, 4, 20, 0, 0, 0, time.UTC))
	off := ist
	row := func(f ExportFilter) map[string]string {
		t.Helper()
		out := must(svc.Export(ctx, staff, f))(t, "summary")
		for _, r := range out.Rows {
			if r[1] == "Asha Teacher" {
				cells := map[string]string{"from": out.From, "to": out.To}
				for i, col := range SummaryHeader {
					cells[col] = r[i]
				}
				return cells
			}
		}
		t.Fatal("no row for Asha")
		return nil
	}
	month := ExportFilter{From: "2026-03-01", To: "2026-03-31"}
	// UTC: today is the 4th. Working days 2, 3, 4; marked Monday; next
	// week's three days of leave are marked but after today
	utc := row(month)
	for col, want := range map[string]string{"Working days": "3", "Marked days": "4", "On leave": "3", "Unmarked working days": "2"} {
		if utc[col] != want {
			t.Errorf("UTC %s = %s, want %s", col, utc[col], want)
		}
	}
	month.UTCOffsetMinutes = &off
	local := row(month)
	for col, want := range map[string]string{"Working days": "4", "Marked days": "4", "Unmarked working days": "3"} {
		if local[col] != want {
			t.Errorf("UTC+05:30 %s = %s, want %s", col, local[col], want)
		}
	}
	if def := row(ExportFilter{UTCOffsetMinutes: &off}); def["from"] != "2026-03-01" || def["to"] != "2026-03-05" {
		t.Errorf("the default window at UTC+05:30: %s to %s", def["from"], def["to"])
	}
	if def := row(ExportFilter{}); def["to"] != "2026-03-04" {
		t.Errorf("the default window in UTC ends %s", def["to"])
	}

	// The register and the cover board default to the device's today
	if page := must(svc.Register(ctx, staff, RegisterFilter{UTCOffsetMinutes: &off}))(t, "register"); page.Date != "2026-03-05" {
		t.Errorf("the register's default day at UTC+05:30: %s", page.Date)
	}
	if page := must(svc.Register(ctx, staff, RegisterFilter{}))(t, "register in UTC"); page.Date != "2026-03-04" {
		t.Errorf("the register's default day in UTC: %s", page.Date)
	}
	if day := must(svc.CoverageDay(ctx, staff, "", &off))(t, "cover board"); day.Date != "2026-03-05" {
		t.Errorf("the cover board's default day at UTC+05:30: %s", day.Date)
	}
	bad := 900
	_, err := svc.Register(ctx, staff, RegisterFilter{UTCOffsetMinutes: &bad})
	wantErr(t, err, ErrValidation, "a register with a bad offset")
	_, err = svc.CoverageDay(ctx, staff, "", &bad)
	wantErr(t, err, ErrValidation, "a cover board with a bad offset")
	_, err = svc.Export(ctx, staff, ExportFilter{UTCOffsetMinutes: &bad})
	wantErr(t, err, ErrValidation, "a report with a bad offset")
	pending := apply(t, svc, c.teacher(c.ben), c.types["casual"], "2026-03-16", "2026-03-16")
	_, err = svc.DecideLeave(ctx, c.adminActor(), pending.ID, true, DecisionInput{UTCOffsetMinutes: &bad})
	wantErr(t, err, ErrValidation, "a decision with a bad offset")
	if status, _, _ := dayRow(t, owner, c.staffOf[c.ben], "2026-03-16"); status != "" {
		t.Error("a refused decision wrote the register")
	}
}

package attendance

import (
	"context"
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

// school is a throwaway institution with a term covering November 2026, one
// section with a class teacher, a second teacher, an admin and three students.
type school struct {
	institutionID int32
	termID        int32
	sectionID     int64
	adminID       int64
	classTeacher  int64
	otherTeacher  int64
	studentIDs    []int64
	studentUserID int64 // the first student's account
}

func (s school) admin() Actor {
	return Actor{InstitutionID: s.institutionID, UserID: s.adminID, Role: "admin", Permissions: role.DefaultPermissionsFor("admin")}
}

// monday is a school day inside every fixture term.
var monday = time.Date(2026, time.November, 16, 0, 0, 0, 0, time.UTC)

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
	if err := pool.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test").Scan(&s.institutionID); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() {
		// Records name their marker with ON DELETE RESTRICT, so they go first
		if _, err := pool.Exec(context.Background(), "DELETE FROM attendance_records WHERE institution_id = $1", s.institutionID); err != nil {
			t.Errorf("cleanup attendance: %v", err)
		}
		if _, err := pool.Exec(context.Background(), "DELETE FROM institutions WHERE id = $1", s.institutionID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})

	user := func(role, name string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO users (institution_id, full_name, email, role) VALUES ($1, $2, $3, $4) RETURNING id`,
			s.institutionID, name, fmt.Sprintf("%s.%s@%s.test", strings.ToLower(strings.ReplaceAll(name, " ", ".")), role, tag), role).Scan(&id); err != nil {
			t.Fatalf("fixture %s: %v", role, err)
		}
		return id
	}
	s.adminID = user("admin", "Test Admin")
	s.classTeacher = user("teacher", "Class Teacher")
	s.otherTeacher = user("teacher", "Other Teacher")

	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Test Year', 'TY', '2026-06-01', '2027-05-31', TRUE) RETURNING id`, s.institutionID).Scan(&s.termID); err != nil {
		t.Fatalf("fixture term: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		WITH g AS (INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 1', 'G1') RETURNING id)
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, teacher_id)
		SELECT $1, $2, g.id, 'Grade 1 - A', 'A', $3 FROM g RETURNING id`,
		s.institutionID, s.termID, s.classTeacher).Scan(&s.sectionID); err != nil {
		t.Fatalf("fixture section: %v", err)
	}
	for i, name := range []string{"Asha Iyer", "Ben Ortiz", "Chen Wu"} {
		userID := user("student", name)
		if i == 0 {
			s.studentUserID = userID
		}
		var id int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO students (institution_id, user_id, admission_number, roll_number, section_id)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			s.institutionID, userID, fmt.Sprintf("ADM-%d", i+1), fmt.Sprint(i+1), s.sectionID).Scan(&id); err != nil {
			t.Fatalf("fixture student: %v", err)
		}
		s.studentIDs = append(s.studentIDs, id)
	}
	return s
}

func (s school) createPeriod(t *testing.T, pool *pgxpool.Pool, number int32, start, end string, isBreak bool) int32 {
	t.Helper()
	var id int32
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time, is_break, sort_order)
		VALUES ($1, $2, $3, $4, $5, $6, $3) RETURNING id`,
		s.institutionID, fmt.Sprintf("Period %d", number), number, start, end, isBreak).Scan(&id); err != nil {
		t.Fatalf("fixture period: %v", err)
	}
	return id
}

func batch(sectionID int64, periodID *int32, statuses map[int64]AttendanceStatus) BatchAttendanceRequest {
	req := BatchAttendanceRequest{SectionID: sectionID, Date: monday.Format(dateLayout), PeriodID: periodID}
	for id, status := range statuses {
		req.Records = append(req.Records, BatchMarkItem{StudentID: id, Status: status})
	}
	return req
}

func countRecords(t *testing.T, pool *pgxpool.Pool, sectionID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT COUNT(*) FROM attendance_records WHERE section_id = $1", sectionID).Scan(&n); err != nil {
		t.Fatalf("count records: %v", err)
	}
	return n
}

func TestBatchUpsert(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	a, b, c := s.studentIDs[0], s.studentIDs[1], s.studentIDs[2]

	roster, err := svc.GetRoster(ctx, s.admin(), s.sectionID, monday, nil)
	if err != nil {
		t.Fatalf("roster: %v", err)
	}
	if roster.IsMarked || roster.Summary.Unmarked != 3 || len(roster.Students) != 3 || roster.Students[0].Status != "" {
		t.Fatalf("fresh roster: %+v", roster)
	}

	all := map[int64]AttendanceStatus{a: StatusPresent, b: StatusPresent, c: StatusPresent}
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, nil, all), monday); err != nil {
		t.Fatalf("first save: %v", err)
	}

	// Re-submitting updates in place: still one record per student
	req := batch(s.sectionID, nil, map[int64]AttendanceStatus{b: StatusAbsent})
	req.Records[0].Remarks = "Fever"
	resp, err := svc.SaveBatch(ctx, Actor{InstitutionID: s.institutionID, UserID: s.classTeacher, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}, req, monday)
	if err != nil {
		t.Fatalf("resave: %v", err)
	}
	if n := countRecords(t, pool, s.sectionID); n != 3 {
		t.Errorf("got %d records after resave, want 3", n)
	}
	sum := resp.Roster.Summary
	if resp.Saved != 1 || sum.Total != 3 || sum.Present != 2 || sum.Absent != 1 || sum.Unmarked != 0 || !resp.Roster.IsMarked {
		t.Errorf("summary after resave: %+v", sum)
	}
	for _, st := range resp.Roster.Students {
		if st.StudentID != b {
			continue
		}
		if st.Status != StatusAbsent || st.Remarks != "Fever" || st.MarkedByName == nil || *st.MarkedByName != "Class Teacher" {
			t.Errorf("updated student: %+v", st)
		}
	}

	// Period attendance sits alongside the day's, without touching it
	period := s.createPeriod(t, pool, 1, "09:00", "09:45", false)
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, &period, map[int64]AttendanceStatus{a: StatusLate}), monday); err != nil {
		t.Fatalf("period save: %v", err)
	}
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, &period, map[int64]AttendanceStatus{a: StatusPresent}), monday); err != nil {
		t.Fatalf("period resave: %v", err)
	}
	if n := countRecords(t, pool, s.sectionID); n != 4 {
		t.Errorf("got %d records after period saves, want 4", n)
	}
	daily, err := svc.GetRoster(ctx, s.admin(), s.sectionID, monday, nil)
	if err != nil {
		t.Fatalf("daily roster: %v", err)
	}
	periodRoster, err := svc.GetRoster(ctx, s.admin(), s.sectionID, monday, &period)
	if err != nil {
		t.Fatalf("period roster: %v", err)
	}
	if daily.Summary.Absent != 1 || daily.Summary.Present != 2 || periodRoster.Summary.Present != 1 || periodRoster.Summary.Unmarked != 2 {
		t.Errorf("daily %+v, period %+v", daily.Summary, periodRoster.Summary)
	}

	stats, err := svc.GetStats(ctx, s.admin(), monday, nil)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Total != 3 || stats.Present != 2 || stats.Absent != 1 {
		t.Errorf("stats: %+v", stats.Counts)
	}

	// A failing record rolls the whole batch back
	bad := batch(s.sectionID, nil, map[int64]AttendanceStatus{a: StatusExcused})
	bad.Records = append(bad.Records, BatchMarkItem{StudentID: 999999999, Status: StatusPresent})
	if _, err := svc.SaveBatch(ctx, s.admin(), bad, monday); !errors.Is(err, ErrStudentNotInSection) {
		t.Fatalf("unknown student: got %v", err)
	}
	if again, _ := svc.GetRoster(ctx, s.admin(), s.sectionID, monday, nil); again.Students[0].Status != StatusPresent {
		t.Errorf("partial batch was saved: %+v", again.Students[0])
	}

	// A student sees what was recorded
	history, err := svc.MyHistory(ctx, Actor{InstitutionID: s.institutionID, UserID: s.studentUserID, Role: "student", Permissions: role.DefaultPermissionsFor("student")}, nil, nil)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if history.Student.ID != a || len(history.Records) != 2 || len(history.Days) != 1 || history.Days[0].Status != StatusPresent ||
		history.Term == nil || history.Term.ID != s.termID {
		t.Errorf("history: %+v", history)
	}
}

func TestBatchRules(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()
	one := map[int64]AttendanceStatus{s.studentIDs[0]: StatusPresent}

	other := Actor{InstitutionID: s.institutionID, UserID: s.otherTeacher, Role: "teacher", Permissions: role.DefaultPermissionsFor("teacher")}
	if _, err := svc.SaveBatch(ctx, other, batch(s.sectionID, nil, one), monday); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("unassigned teacher: got %v", err)
	}
	if _, err := svc.GetRoster(ctx, other, s.sectionID, monday, nil); !errors.Is(err, ErrNotAssigned) {
		t.Errorf("unassigned teacher roster: got %v", err)
	}
	// Teaching the section on the timetable is enough
	period := s.createPeriod(t, pool, 1, "09:00", "09:45", false)
	if _, err := pool.Exec(ctx, `
		WITH co AS (INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Art', 'ART') RETURNING id)
		INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id)
		SELECT $1, $2, $3, 1, $4, co.id, $5 FROM co`,
		s.institutionID, s.termID, s.sectionID, period, s.otherTeacher); err != nil {
		t.Fatalf("book slot: %v", err)
	}
	if _, err := svc.SaveBatch(ctx, other, batch(s.sectionID, &period, one), monday); err != nil {
		t.Errorf("timetabled teacher: %v", err)
	}

	recess := s.createPeriod(t, pool, 2, "09:45", "10:00", true)
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, &recess, one), monday); !errors.Is(err, ErrBreakPeriod) {
		t.Errorf("break period: got %v", err)
	}
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, nil, one), time.Date(2026, time.May, 4, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ErrDateOutsideTerm) {
		t.Errorf("date before term: got %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE classes SET status = 'archived' WHERE id = $1", s.sectionID); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := svc.SaveBatch(ctx, s.admin(), batch(s.sectionID, nil, one), monday); !errors.Is(err, ErrSectionClosed) {
		t.Errorf("archived section: got %v", err)
	}
}

func TestInstitutionIsolation(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	ctx := context.Background()
	north, beacon := newSchool(t, pool), newSchool(t, pool)

	beaconAll := map[int64]AttendanceStatus{}
	for _, id := range beacon.studentIDs {
		beaconAll[id] = StatusAbsent
	}
	if _, err := svc.SaveBatch(ctx, beacon.admin(), batch(beacon.sectionID, nil, beaconAll), monday); err != nil {
		t.Fatalf("beacon save: %v", err)
	}

	// North can neither read nor mark Beacon's section
	if _, err := svc.GetRoster(ctx, north.admin(), beacon.sectionID, monday, nil); !errors.Is(err, ErrSectionNotFound) {
		t.Errorf("cross-tenant roster: got %v", err)
	}
	if _, err := svc.SaveBatch(ctx, north.admin(), batch(beacon.sectionID, nil, beaconAll), monday); !errors.Is(err, ErrSectionNotFound) {
		t.Errorf("cross-tenant save: got %v", err)
	}
	// Nor slip Beacon's students into its own section
	if _, err := svc.SaveBatch(ctx, north.admin(), batch(north.sectionID, nil, beaconAll), monday); !errors.Is(err, ErrStudentNotInSection) {
		t.Errorf("cross-tenant students: got %v", err)
	}
	// Nor use Beacon's periods
	beaconPeriod := beacon.createPeriod(t, pool, 1, "09:00", "09:45", false)
	northOne := map[int64]AttendanceStatus{north.studentIDs[0]: StatusPresent}
	if _, err := svc.SaveBatch(ctx, north.admin(), batch(north.sectionID, &beaconPeriod, northOne), monday); !errors.Is(err, ErrPeriodNotFound) {
		t.Errorf("cross-tenant period: got %v", err)
	}
	// Nor read Beacon's students' history
	if _, err := svc.MyHistory(ctx, north.admin(), &beacon.studentIDs[0], nil); !errors.Is(err, ErrStudentNotFound) {
		t.Errorf("cross-tenant history: got %v", err)
	}

	// North's totals and sections never include Beacon's records
	stats, err := svc.GetStats(ctx, north.admin(), monday, nil)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Total != 3 || stats.Absent != 0 || stats.Unmarked != 3 {
		t.Errorf("north stats leaked: %+v", stats.Counts)
	}
	sections, err := svc.ListSectionsSummary(ctx, north.admin(), monday, nil, nil)
	if err != nil {
		t.Fatalf("sections: %v", err)
	}
	if len(sections.Sections) != 1 || sections.Sections[0].SectionID != north.sectionID || sections.Sections[0].IsMarked {
		t.Errorf("north sections: %+v", sections.Sections)
	}
	if _, err := svc.ListSectionsSummary(ctx, north.admin(), monday, nil, &beacon.termID); !errors.Is(err, ErrTermNotFound) {
		t.Errorf("cross-tenant term: got %v", err)
	}

	// Over HTTP, the institution comes from the token, never the request
	h := NewHandler(svc)
	r := chi.NewRouter()
	r.Use(auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) })))
	r.With(httpx.RequireAnyPermission(rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit)).Get("/roster", h.GetRoster)
	r.With(httpx.RequireAnyPermission(rbac.AttendanceMark, rbac.AttendanceEdit)).Post("/batch", h.SaveBatch)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodGet, fmt.Sprintf("/roster?section_id=%d&date=2026-11-16", beacon.sectionID), nil, north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("http cross-tenant roster: got %d %s", rec.Code, rec.Body)
	}
	body := fmt.Sprintf(`{"section_id":%d,"date":"2026-11-16","period_id":null,"records":[{"student_id":%d,"status":"present","remarks":""}]}`,
		north.sectionID, north.studentIDs[0])
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPost, "/batch", strings.NewReader(body), north.institutionID, north.adminID, "admin"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":1`) {
		t.Errorf("http save: got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, signedRequest(t, http.MethodPost, "/batch", strings.NewReader(body), north.institutionID, north.studentUserID, "student"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("http student save: got %d", rec.Code)
	}
}

func TestActiveSession(t *testing.T) {
	pool := openTestDB(t)
	svc := NewService(pool)
	s := newSchool(t, pool)
	ctx := context.Background()

	period := s.createPeriod(t, pool, 1, "09:00", "09:45", false)
	if _, err := pool.Exec(ctx, `
		WITH co AS (INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Physics', 'PHY') RETURNING id)
		INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number)
		SELECT $1, $2, $3, 1, $4, co.id, $5, '204' FROM co`,
		s.institutionID, s.termID, s.sectionID, period, s.classTeacher); err != nil {
		t.Fatalf("book slot: %v", err)
	}
	at := func(hour, minute int) time.Time {
		return monday.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}

	got, err := svc.GetActiveSession(ctx, s.institutionID, s.classTeacher, at(9, 10))
	if err != nil {
		t.Fatalf("during period: %v", err)
	}
	if !got.HasActiveSession || got.Type != SessionPeriod || got.PeriodID == nil || *got.PeriodID != period ||
		got.CourseName != "Physics" || got.RoomNumber != "204" || got.StartTime != "09:00" {
		t.Errorf("during period: %+v", got)
	}

	// At the period's end, and on a day without the class, the homeroom is offered instead
	for _, now := range []time.Time{at(9, 45), at(9, 10).AddDate(0, 0, 1)} {
		got, err := svc.GetActiveSession(ctx, s.institutionID, s.classTeacher, now)
		if err != nil {
			t.Fatalf("%s: %v", now, err)
		}
		if !got.HasActiveSession || got.Type != SessionHomeroom || got.SectionID != s.sectionID || got.PeriodID != nil {
			t.Errorf("%s: %+v", now, got)
		}
	}

	got, err = svc.GetActiveSession(ctx, s.institutionID, s.otherTeacher, at(9, 10))
	if err != nil {
		t.Fatalf("free teacher: %v", err)
	}
	if got.HasActiveSession {
		t.Errorf("free teacher: %+v", got)
	}
}

package timetable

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

// fixture is a throwaway institution with one section, course and teacher in a
// term covering November 2026. It is deleted, with everything in it, afterwards.
type fixture struct {
	pool          *pgxpool.Pool
	service       *Service
	institutionID int32
	sectionID     int64
	courseID      int32
	teacherID     int64
	termID        int32
}

// newFixture needs TEST_DATABASE_URL pointing at a disposable database, which
// is migrated first; without it the test is skipped.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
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

	f := &fixture{pool: pool, service: NewService(pool)}
	tag := fmt.Sprintf("t%d", time.Now().UnixNano())
	if err := pool.QueryRow(ctx, `
		INSERT INTO institutions (name, short_name, code, type, city, campus, domain, established)
		VALUES ($1, $1, $1, 'school', 'Test', 'Main', $2, 2000) RETURNING id`, tag, tag+".test").Scan(&f.institutionID); err != nil {
		t.Fatalf("fixture institution: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM institutions WHERE id = $1", f.institutionID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	if err := pool.QueryRow(ctx, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Test Year', 'TY', '2026-06-01', '2027-05-31', TRUE) RETURNING id`, f.institutionID).Scan(&f.termID); err != nil {
		t.Fatalf("fixture term: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (institution_id, full_name, email, role)
		VALUES ($1, 'Test Teacher', $2, 'teacher') RETURNING id`, f.institutionID, tag+"@teacher.test").Scan(&f.teacherID); err != nil {
		t.Fatalf("fixture teacher: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, f.institutionID).Scan(&f.courseID); err != nil {
		t.Fatalf("fixture course: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		WITH g AS (INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 10', 'G10') RETURNING id)
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
		SELECT $1, $2, g.id, 'Grade 10 - Section A', 'A' FROM g RETURNING id`,
		f.institutionID, f.termID).Scan(&f.sectionID); err != nil {
		t.Fatalf("fixture section: %v", err)
	}
	return f
}

func (f *fixture) createPeriod(t *testing.T, name string, number int32, start, end string) *PeriodItem {
	t.Helper()
	req := CreatePeriodRequest{Name: name, PeriodNumber: number, StartTime: start, EndTime: end}
	s, e, msg := normalizePeriod(&req)
	if msg != "" {
		t.Fatalf("create %s: %s", name, msg)
	}
	p, err := f.service.CreatePeriod(context.Background(), f.institutionID, req, s, e)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return p
}

func (f *fixture) updatePeriod(p *PeriodItem, start, end string, isBreak bool) (*PeriodItem, error) {
	req := CreatePeriodRequest{Name: p.Name, PeriodNumber: p.PeriodNumber, StartTime: start, EndTime: end, IsBreak: isBreak}
	s, e, msg := normalizePeriod(&req)
	if msg != "" {
		return nil, errors.New(msg)
	}
	return f.service.UpdatePeriod(context.Background(), f.institutionID, p.ID, req, s, e)
}

func (f *fixture) bookFriday(t *testing.T, periodID int32) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number)
		VALUES ($1, $2, $3, 5, $4, $5, $6, '402')`,
		f.institutionID, f.termID, f.sectionID, periodID, f.courseID, f.teacherID); err != nil {
		t.Fatalf("book slot: %v", err)
	}
}

func TestPeriodAdjustments(t *testing.T) {
	f := newFixture(t)

	// Touching ends do not overlap
	p1 := f.createPeriod(t, "Period 1", 1, "09:15", "10:00")
	p2 := f.createPeriod(t, "Period 2", 2, "10:00", "10:45")

	t.Run("retime", func(t *testing.T) {
		got, err := f.updatePeriod(p1, "08:30", "09:15", false)
		if err != nil {
			t.Fatalf("retime: %v", err)
		}
		if got.StartTime != "08:30" || got.EndTime != "09:15" || got.SortOrder != 1 {
			t.Errorf("retimed period: %+v", got)
		}
		// Up against the next period on the other side is allowed too
		if _, err := f.updatePeriod(p1, "09:15", "10:00", false); err != nil {
			t.Fatalf("retime back: %v", err)
		}
	})

	t.Run("overlap", func(t *testing.T) {
		for _, times := range [][2]string{{"09:50", "10:45"}, {"09:00", "11:00"}, {"09:30", "09:45"}} {
			if _, err := f.updatePeriod(p2, times[0], times[1], false); !errors.Is(err, ErrPeriodOverlap) {
				t.Errorf("%s-%s: got %v, want ErrPeriodOverlap", times[0], times[1], err)
			}
		}
	})

	t.Run("order follows the clock", func(t *testing.T) {
		moved, err := f.updatePeriod(p1, "11:00", "11:45", false)
		if err != nil {
			t.Fatalf("move: %v", err)
		}
		periods, err := f.service.ListPeriods(context.Background(), f.institutionID)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if moved.SortOrder != 2 || len(periods) != 2 || periods[0].ID != p2.ID || periods[1].ID != p1.ID {
			t.Errorf("periods out of order: moved %+v, list %+v", moved, periods)
		}
		if _, err := f.updatePeriod(p1, "09:15", "10:00", false); err != nil {
			t.Fatalf("move back: %v", err)
		}
	})

	t.Run("interval toggle", func(t *testing.T) {
		got, err := f.updatePeriod(p1, "09:15", "10:00", true)
		if err != nil || !got.IsBreak {
			t.Fatalf("make break: %+v, %v", got, err)
		}
		if got, err = f.updatePeriod(p1, "09:15", "10:00", false); err != nil || got.IsBreak {
			t.Fatalf("make period: %+v, %v", got, err)
		}

		f.bookFriday(t, p2.ID)
		var inUse *PeriodInUseError
		if _, err := f.updatePeriod(p2, "10:00", "10:45", true); !errors.As(err, &inUse) || inUse.ScheduledClasses != 1 {
			t.Errorf("booked period made a break: %v", err)
		}
	})

	t.Run("http", func(t *testing.T) {
		h := NewHandler(f.service)
		r := chi.NewRouter()
		r.Use(auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) })))
		r.With(httpx.RequirePermission(rbac.AcademicsTimetableManage)).Put("/periods/{id}", h.UpdatePeriod)

		// Changing the bell schedule needs academics.timetable_manage:
		// administrators and staff by default
		for slug, want := range map[string]int{"admin": http.StatusConflict, "staff": http.StatusConflict, "teacher": http.StatusForbidden, "student": http.StatusForbidden} {
			body := strings.NewReader(`{"name":"Period 2","period_number":2,"start_time":"09:50","end_time":"10:45","is_break":false}`)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, signedRequest(t, http.MethodPut, fmt.Sprintf("/periods/%d", p2.ID), body, f.institutionID, slug))
			if rec.Code != want {
				t.Errorf("%s: got status %d, want %d: %s", slug, rec.Code, want, rec.Body)
			}
		}

		// Another institution's admin cannot see the period at all
		body := strings.NewReader(`{"name":"Period 2","period_number":2,"start_time":"14:00","end_time":"14:45","is_break":false}`)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, signedRequest(t, http.MethodPut, fmt.Sprintf("/periods/%d", p2.ID), body, f.institutionID+100000, "admin"))
		if rec.Code != http.StatusNotFound {
			t.Errorf("other institution: got status %d, want 404", rec.Code)
		}
	})

	t.Run("day", func(t *testing.T) {
		ctx := context.Background()
		friday, _ := time.Parse(dateLayout, "2026-11-20")
		now := time.Date(2026, time.November, 20, 10, 20, 0, 0, time.Local)

		day, err := f.service.DayTimetable(ctx, f.institutionID, friday, &f.sectionID, nil, now)
		if err != nil {
			t.Fatalf("section day: %v", err)
		}
		if day.DayOfWeek != 5 || day.DayName != "Friday" || !day.IsToday || day.Term == nil || len(day.Slots) != 1 {
			t.Errorf("section day: %+v", day)
		}
		if day.ActivePeriodID == nil || *day.ActivePeriodID != p2.ID {
			t.Errorf("active period: got %v, want %d", day.ActivePeriodID, p2.ID)
		}

		day, err = f.service.DayTimetable(ctx, f.institutionID, friday, nil, &f.teacherID, now.AddDate(0, 0, 1))
		if err != nil || day.IsToday || day.ActivePeriodID != nil || len(day.Slots) != 1 {
			t.Errorf("teacher day: %+v, %v", day, err)
		}

		thursday := friday.AddDate(0, 0, -1)
		if day, err = f.service.DayTimetable(ctx, f.institutionID, thursday, &f.sectionID, nil, now); err != nil || len(day.Slots) != 0 {
			t.Errorf("thursday: %+v, %v", day, err)
		}
		outside, _ := time.Parse(dateLayout, "2030-01-04")
		if day, err = f.service.DayTimetable(ctx, f.institutionID, outside, &f.sectionID, nil, now); err != nil || day.Term != nil || len(day.Slots) != 0 {
			t.Errorf("outside any term: %+v, %v", day, err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		ctx := context.Background()
		schedule, err := f.service.ListBellSchedule(ctx, f.institutionID)
		if err != nil {
			t.Fatalf("bell schedule: %v", err)
		}
		for _, p := range schedule {
			want := int64(0)
			if p.ID == p2.ID {
				want = 1
			}
			if p.ScheduledClasses == nil || *p.ScheduledClasses != want {
				t.Errorf("period %d: scheduled classes %v, want %d", p.ID, p.ScheduledClasses, want)
			}
		}

		var inUse *PeriodInUseError
		if err := f.service.DeletePeriod(ctx, f.institutionID, p2.ID, false); !errors.As(err, &inUse) {
			t.Fatalf("booked period deleted without force: %v", err)
		}
		if err := f.service.DeletePeriod(ctx, f.institutionID, p2.ID, true); err != nil {
			t.Fatalf("force delete: %v", err)
		}
		var left int
		f.pool.QueryRow(ctx, "SELECT COUNT(*) FROM timetable_slots WHERE institution_id = $1", f.institutionID).Scan(&left)
		if left != 0 {
			t.Errorf("%d slots left after force delete", left)
		}
		if err := f.service.DeletePeriod(ctx, f.institutionID, p2.ID, false); !errors.Is(err, ErrPeriodNotFound) {
			t.Errorf("delete missing: got %v, want ErrPeriodNotFound", err)
		}
		if err := f.service.DeletePeriod(ctx, f.institutionID, p1.ID, false); err != nil {
			t.Errorf("delete free period: %v", err)
		}
	})
}

// Concurrent edits must not both pass the overlap check: an edit waits for one
// in progress, then checks against its outcome
func TestPeriodConcurrentOverlap(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.createPeriod(t, "Period 1", 1, "08:00", "08:45")
	b := f.createPeriod(t, "Period 2", 2, "09:00", "09:45")

	// Neither edit overlaps the other period as it stands, but together they do
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)
	q := f.service.q.WithTx(tx)
	if err := q.LockInstitutionPeriods(ctx, f.institutionID); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE timetable_periods SET start_time = '08:50' WHERE id = $1", b.ID); err != nil {
		t.Fatalf("edit b: %v", err)
	}

	done := make(chan error, 1)
	go func() { _, err := f.updatePeriod(a, "08:00", "08:55", false); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("edit did not wait for the one in progress: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := <-done; !errors.Is(err, ErrPeriodOverlap) {
		t.Errorf("got %v, want ErrPeriodOverlap", err)
	}
}

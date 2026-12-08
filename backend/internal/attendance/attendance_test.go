package attendance

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

const testSecret = "test-secret"

func signedRequest(t *testing.T, method, target string, body io.Reader, institutionID int32, userID int64, role string) *http.Request {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		UserID:           userID,
		InstitutionID:    institutionID,
		RoleSlug:         role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	req := httptest.NewRequest(method, target, body)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

// Class registers need attendance.view, .mark or .edit: administrators,
// staff and teachers by default, never learners
func TestRegistersNeedAttendancePermissions(t *testing.T) {
	for slug, want := range map[string]int{
		"admin":   http.StatusNoContent,
		"staff":   http.StatusNoContent,
		"teacher": http.StatusNoContent,
		"student": http.StatusForbidden,
		"parent":  http.StatusForbidden,
	} {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequireAnyPermission(rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit)(next)).
			ServeHTTP(rec, signedRequest(t, http.MethodGet, "/", nil, 3, 7, slug))
		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestNormalizeBatch(t *testing.T) {
	now := time.Date(2026, time.November, 23, 9, 30, 0, 0, time.UTC)
	valid := func() BatchAttendanceRequest {
		return BatchAttendanceRequest{SectionID: 6, Date: "2026-11-23", Records: []BatchMarkItem{
			{StudentID: 1, Status: StatusPresent},
			{StudentID: 2, Status: StatusExcused, Remarks: "  Doctor's note  "},
		}}
	}

	req := valid()
	date, msg := normalizeBatch(&req, now)
	if msg != "" {
		t.Fatalf("valid batch rejected: %s", msg)
	}
	if date.Format(dateLayout) != "2026-11-23" || req.Records[1].Remarks != "Doctor's note" {
		t.Errorf("batch not normalized: %s %+v", date, req.Records)
	}

	for name, mutate := range map[string]func(*BatchAttendanceRequest){
		"missing section": func(r *BatchAttendanceRequest) { r.SectionID = 0 },
		"bad period":      func(r *BatchAttendanceRequest) { r.PeriodID = new(int32(0)) },
		"no records":      func(r *BatchAttendanceRequest) { r.Records = nil },
		"bad date":        func(r *BatchAttendanceRequest) { r.Date = "23/11/2026" },
		"impossible date": func(r *BatchAttendanceRequest) { r.Date = "2026-02-30" },
		"future date":     func(r *BatchAttendanceRequest) { r.Date = "2026-11-24" },
		"bad status":      func(r *BatchAttendanceRequest) { r.Records[0].Status = "on_leave" },
		"empty status":    func(r *BatchAttendanceRequest) { r.Records[0].Status = "" },
		"missing student": func(r *BatchAttendanceRequest) { r.Records[0].StudentID = 0 },
		"duplicate":       func(r *BatchAttendanceRequest) { r.Records[1].StudentID = 1 },
		"long remarks":    func(r *BatchAttendanceRequest) { r.Records[0].Remarks = strings.Repeat("é", maxRemarksLen+1) },
		"too many": func(r *BatchAttendanceRequest) {
			r.Records = make([]BatchMarkItem, maxBatchSize+1)
			for i := range r.Records {
				r.Records[i] = BatchMarkItem{StudentID: int64(i + 1), Status: StatusPresent}
			}
		},
	} {
		req := valid()
		mutate(&req)
		if _, msg := normalizeBatch(&req, now); msg == "" {
			t.Errorf("%s: invalid batch accepted", name)
		}
	}

	// Remarks are measured in characters, not bytes
	req = valid()
	req.Records[0].Remarks = strings.Repeat("é", maxRemarksLen)
	if _, msg := normalizeBatch(&req, now); msg != "" {
		t.Errorf("remarks at the limit rejected: %s", msg)
	}
}

func TestSummarizeDays(t *testing.T) {
	p := func(id int32) *int32 { return &id }
	// Newest first, as the history query returns them
	records := []HistoryRecord{
		{Date: "2026-11-20", Status: StatusPresent},
		{Date: "2026-11-20", Status: StatusAbsent, PeriodID: p(4)}, // the homeroom record decides the day
		{Date: "2026-11-19", Status: StatusExcused},
		{Date: "2026-11-18", Status: StatusPresent, PeriodID: p(1)},
		{Date: "2026-11-18", Status: StatusAbsent, PeriodID: p(2)}, // part of the day attended
		{Date: "2026-11-17", Status: StatusAbsent, PeriodID: p(1)},
		{Date: "2026-11-17", Status: StatusExcused, PeriodID: p(2)}, // nothing attended
		{Date: "2026-11-16", Status: StatusPresent, PeriodID: p(1)},
		{Date: "2026-11-16", Status: StatusPresent, PeriodID: p(2)},
	}
	days, summary := summarizeDays(records)

	want := []HistoryDay{
		{Date: "2026-11-16", Status: StatusPresent, Periods: 2},
		{Date: "2026-11-17", Status: StatusAbsent, Periods: 2},
		{Date: "2026-11-18", Status: StatusLate, Periods: 2},
		{Date: "2026-11-19", Status: StatusExcused},
		{Date: "2026-11-20", Status: StatusPresent, Periods: 1},
	}
	if fmt.Sprint(days) != fmt.Sprint(want) {
		t.Fatalf("days:\n got %v\nwant %v", days, want)
	}
	// 3 of 5 days attended; the excused day neither breaks nor extends the streak
	if summary.Days != 5 || summary.Present != 2 || summary.Late != 1 || summary.Absent != 1 || summary.Excused != 1 ||
		summary.AttendanceRate == nil || *summary.AttendanceRate != 60 || summary.Streak != 2 {
		t.Errorf("summary: %+v (rate %v)", summary, summary.AttendanceRate)
	}

	if days, summary := summarizeDays(nil); len(days) != 0 || summary.AttendanceRate != nil || summary.Streak != 0 {
		t.Errorf("empty history: %v %+v", days, summary)
	}
}

func TestNewCounts(t *testing.T) {
	c := newCounts(10, 6, 1, 1, 0)
	if c.Unmarked != 2 || c.AttendanceRate == nil || *c.AttendanceRate != 87.5 {
		t.Errorf("counts: %+v", c)
	}
	if c := newCounts(4, 0, 0, 0, 0); c.Unmarked != 4 || c.AttendanceRate != nil {
		t.Errorf("unmarked counts: %+v", c)
	}
}

func TestRecentSchoolDays(t *testing.T) {
	monday := time.Date(2026, time.November, 23, 8, 0, 0, 0, time.UTC)
	var got []string
	for _, d := range recentSchoolDays(monday, 5) {
		got = append(got, d.Format(dateLayout))
	}
	want := "[2026-11-16 2026-11-17 2026-11-18 2026-11-19 2026-11-20]"
	if fmt.Sprint(got) != want {
		t.Errorf("got %v, want %s", got, want)
	}
}

func TestWriteServiceError(t *testing.T) {
	for err, want := range map[error]int{
		ErrSectionNotFound: http.StatusNotFound,
		ErrPeriodNotFound:  http.StatusNotFound,
		ErrNoHistory:       http.StatusNotFound,
		ErrNotAssigned:     http.StatusForbidden,
		ErrBreakPeriod:     http.StatusBadRequest,
		ErrDateOutsideTerm: http.StatusBadRequest,
		fmt.Errorf("%w: student 9", ErrStudentNotInSection): http.StatusBadRequest,
		ErrSectionClosed:      http.StatusConflict,
		errors.New("db down"): http.StatusInternalServerError,
	} {
		rec := httptest.NewRecorder()
		writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err, "fallback")
		if rec.Code != want {
			t.Errorf("%v: got status %d, want %d", err, rec.Code, want)
		}
	}
}

func TestRosterParams(t *testing.T) {
	h := NewHandler(nil) // every request here is refused before the service is reached
	for query, want := range map[string]string{
		"":                             "section_id is required",
		"?section_id=0":                "invalid section_id parameter",
		"?section_id=1&date=2026-13-1": "date must be YYYY-MM-DD",
		"?section_id=1&period_id=x":    "invalid period_id parameter",
	} {
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret)(http.HandlerFunc(h.GetRoster)).
			ServeHTTP(rec, signedRequest(t, http.MethodGet, "/roster"+query, nil, 3, 7, "teacher"))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%q: got %d %s, want 400 %q", query, rec.Code, rec.Body.String(), want)
		}
	}
}

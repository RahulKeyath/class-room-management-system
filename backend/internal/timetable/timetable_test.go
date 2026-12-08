package timetable

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

const testSecret = "test-secret"

// Slot changes need academics.timetable_manage: administrators and staff by default
func TestSlotChangesNeedTimetableManage(t *testing.T) {
	for slug, want := range map[string]int{
		"admin":   http.StatusNoContent,
		"staff":   http.StatusNoContent,
		"teacher": http.StatusForbidden,
		"student": http.StatusForbidden,
		"parent":  http.StatusForbidden,
	} {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
			UserID:           7,
			InstitutionID:    3,
			RoleSlug:         slug,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
		}).SignedString([]byte(testSecret))
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}

		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequirePermission(rbac.AcademicsTimetableManage)(next)).ServeHTTP(rec, req)

		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestClock(t *testing.T) {
	for _, v := range []string{"00:00", "08:45", "13:30", "23:59"} {
		parsed, err := parseClock(v)
		if err != nil {
			t.Fatalf("parse %s: %v", v, err)
		}
		if got := formatClock(parsed); got != v {
			t.Errorf("round trip %s: got %s", v, got)
		}
	}
	for _, v := range []string{"", "8:45pm", "24:00", "12:60", "noon"} {
		if _, err := parseClock(v); err == nil {
			t.Errorf("invalid time %q accepted", v)
		}
	}
}

func TestNormalizePeriod(t *testing.T) {
	req := CreatePeriodRequest{Name: "  Period 7 ", PeriodNumber: 9, StartTime: "13:30", EndTime: "14:15"}
	start, end, msg := normalizePeriod(&req)
	if msg != "" {
		t.Fatalf("valid period rejected: %s", msg)
	}
	if req.Name != "Period 7" || *req.SortOrder != 9 || formatClock(start) != "13:30" || formatClock(end) != "14:15" {
		t.Errorf("period not normalized: %+v", req)
	}

	for name, req := range map[string]CreatePeriodRequest{
		"missing name":    {PeriodNumber: 1, StartTime: "08:00", EndTime: "08:45"},
		"zero number":     {Name: "P", StartTime: "08:00", EndTime: "08:45"},
		"bad start":       {Name: "P", PeriodNumber: 1, StartTime: "8am", EndTime: "08:45"},
		"end before":      {Name: "P", PeriodNumber: 1, StartTime: "09:00", EndTime: "08:45"},
		"zero length":     {Name: "P", PeriodNumber: 1, StartTime: "09:00", EndTime: "09:00"},
		"negative sort":   {Name: "P", PeriodNumber: 1, StartTime: "08:00", EndTime: "08:45", SortOrder: new(int32(-1))},
		"number too high": {Name: "P", PeriodNumber: maxPeriodNumber + 1, StartTime: "08:00", EndTime: "08:45"},
	} {
		if _, _, msg := normalizePeriod(&req); msg == "" {
			t.Errorf("%s: invalid period accepted", name)
		}
	}
}

func TestNormalizeSlot(t *testing.T) {
	valid := CreateSlotRequest{SectionID: 6, DayOfWeek: 1, PeriodID: 2, CourseID: 3, TeacherID: 4, RoomNumber: " 402 "}
	req := valid
	if msg := normalizeSlot(&req); msg != "" {
		t.Fatalf("valid slot rejected: %s", msg)
	}
	if req.RoomNumber != "402" {
		t.Errorf("room not trimmed: %q", req.RoomNumber)
	}

	for name, mutate := range map[string]func(*CreateSlotRequest){
		"missing section": func(r *CreateSlotRequest) { r.SectionID = 0 },
		"day zero":        func(r *CreateSlotRequest) { r.DayOfWeek = 0 },
		"day eight":       func(r *CreateSlotRequest) { r.DayOfWeek = 8 },
		"missing period":  func(r *CreateSlotRequest) { r.PeriodID = 0 },
		"missing course":  func(r *CreateSlotRequest) { r.CourseID = 0 },
		"missing teacher": func(r *CreateSlotRequest) { r.TeacherID = 0 },
		"bad term":        func(r *CreateSlotRequest) { r.AcademicTermID = new(int32(0)) },
		"long room":       func(r *CreateSlotRequest) { r.RoomNumber = string(make([]byte, 51)) + "x" },
	} {
		req := valid
		mutate(&req)
		if msg := normalizeSlot(&req); msg == "" {
			t.Errorf("%s: invalid slot accepted", name)
		}
	}
}

func TestNormalizeConflictCheck(t *testing.T) {
	// The teacher and room may be left out while the form is filled in
	req := CheckConflictRequest{SectionID: 6, DayOfWeek: 5, PeriodID: 2}
	if msg := normalizeConflictCheck(&req); msg != "" {
		t.Fatalf("partial check rejected: %s", msg)
	}
	req.ExcludeSlotID = new(int64(0))
	if msg := normalizeConflictCheck(&req); msg == "" {
		t.Error("invalid exclude_slot_id accepted")
	}
}

func TestWriteServiceErrorConflict(t *testing.T) {
	err := &ConflictError{Conflicts: []ConflictItem{
		{Kind: ConflictTeacher, SlotID: 11, Message: "J. Carter is already teaching Mathematics to Grade 10 - Section A in this period"},
		{Kind: ConflictRoom, SlotID: 11, Message: "Room 402 is already booked"},
	}}
	if !errors.Is(err, ErrTeacherBusy) || errors.Is(err, ErrSectionBusy) {
		t.Fatalf("conflict unwraps to the wrong error")
	}

	rec := httptest.NewRecorder()
	writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err, "fallback")
	if rec.Code != http.StatusConflict {
		t.Fatalf("got status %d, want 409", rec.Code)
	}
	var body struct {
		Error     string         `json:"error"`
		Conflicts []ConflictItem `json:"conflicts"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Error != err.Conflicts[0].Message || len(body.Conflicts) != 2 {
		t.Errorf("unexpected body: %+v", body)
	}

	for _, sentinel := range []error{ErrSectionBusy, ErrTeacherBusy, ErrRoomBusy} {
		rec := httptest.NewRecorder()
		writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), sentinel, "fallback")
		if rec.Code != http.StatusConflict {
			t.Errorf("%v: got status %d, want 409", sentinel, rec.Code)
		}
	}
}

func TestActivePeriodID(t *testing.T) {
	periods := []PeriodItem{
		{ID: 1, StartTime: "09:15", EndTime: "10:00"},
		{ID: 2, StartTime: "10:00", EndTime: "10:45"},
		{ID: 3, StartTime: "10:45", EndTime: "11:00", IsBreak: true},
	}
	for clock, want := range map[string]int32{
		"08:00": 0, // before school
		"09:15": 1,
		"09:59": 1,
		"10:00": 2, // a boundary belongs to the period starting there
		"10:50": 3, // breaks are under way too
		"11:00": 0, // after the last period ends
	} {
		got := activePeriodID(periods, clock)
		switch {
		case want == 0 && got != nil:
			t.Errorf("%s: got period %d, want none", clock, *got)
		case want != 0 && (got == nil || *got != want):
			t.Errorf("%s: got %v, want period %d", clock, got, want)
		}
	}
}

func TestIsoWeekday(t *testing.T) {
	for date, want := range map[string]int16{
		"2026-11-16": 1, // Monday
		"2026-11-20": 5, // Friday
		"2026-11-21": 6, // Saturday
		"2026-11-22": 7, // Sunday
	} {
		d, err := time.Parse(dateLayout, date)
		if err != nil {
			t.Fatalf("parse %s: %v", date, err)
		}
		if got := isoWeekday(d); got != want {
			t.Errorf("%s: got %d, want %d", date, got, want)
		}
	}
}

func TestWriteServiceErrorPeriod(t *testing.T) {
	err := &PeriodInUseError{Action: "delete period", ScheduledClasses: 12}
	if !errors.Is(err, ErrPeriodInUse) {
		t.Fatal("PeriodInUseError does not unwrap to ErrPeriodInUse")
	}
	rec := httptest.NewRecorder()
	writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err, "fallback")
	var body struct {
		Error            string `json:"error"`
		ScheduledClasses int64  `json:"scheduled_classes"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if rec.Code != http.StatusConflict || body.Error != "cannot delete period: 12 classes are currently scheduled" || body.ScheduledClasses != 12 {
		t.Errorf("got %d %+v", rec.Code, body)
	}

	for sentinel, want := range map[error]int{
		ErrPeriodOverlap:  http.StatusConflict,
		ErrPeriodNotFound: http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), sentinel, "fallback")
		if rec.Code != want {
			t.Errorf("%v: got status %d, want %d", sentinel, rec.Code, want)
		}
	}
}

func TestDayTimetableParams(t *testing.T) {
	h := NewHandler(nil) // every request here is refused before the service is reached
	for query, want := range map[string]string{
		"":                              "exactly one of section_id and teacher_id is required",
		"?section_id=1&teacher_id=2":    "exactly one of section_id and teacher_id is required",
		"?section_id=1&date=20-11-2026": "date must be YYYY-MM-DD",
		"?section_id=1&date=2026-02-30": "date must be YYYY-MM-DD",
		"?section_id=x":                 "invalid section_id parameter",
	} {
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret)(http.HandlerFunc(h.DayTimetable)).
			ServeHTTP(rec, signedRequest(t, http.MethodGet, "/day"+query, nil, 3, "admin"))
		var body struct {
			Error string `json:"error"`
		}
		json.NewDecoder(rec.Body).Decode(&body)
		if rec.Code != http.StatusBadRequest || body.Error != want {
			t.Errorf("%q: got %d %q, want 400 %q", query, rec.Code, body.Error, want)
		}
	}
}

// signedRequest is a request carrying a token for the given institution and role.
func signedRequest(t *testing.T, method, target string, body io.Reader, institutionID int32, role string) *http.Request {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		UserID:           7,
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

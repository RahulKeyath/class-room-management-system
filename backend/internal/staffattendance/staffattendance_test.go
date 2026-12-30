package staffattendance

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// The queries that read one leave request (GetStaffLeaveRequest,
// ListStaffLeaveRequestsPage, ListMyStaffLeaveRequestsPage) select the same
// columns, so their rows convert to one another: a column added to one
// must be added to all.
func TestSharedStaffAttendanceSQLBlocksAreIdentical(t *testing.T) {
	raw, err := os.ReadFile("../../sql/queries/staff_attendance.sql")
	if err != nil {
		t.Fatalf("read queries: %v", err)
	}
	src := string(raw)
	copies := map[string]int{"staff_leave_columns": 3}
	for _, m := range regexp.MustCompile(`-- shared:(\w+):begin`).FindAllStringSubmatch(src, -1) {
		if _, ok := copies[m[1]]; !ok {
			t.Errorf("shared block %q is not checked", m[1])
		}
	}
	normalize := func(s string) string {
		lines := strings.Split(strings.TrimSpace(s), "\n")
		for i, l := range lines {
			lines[i] = strings.TrimSpace(l)
		}
		return strings.Join(lines, "\n")
	}
	for name, want := range copies {
		re := regexp.MustCompile(`(?s)-- shared:` + name + `:begin\n(.*?)-- shared:` + name + `:end`)
		blocks := re.FindAllStringSubmatch(src, -1)
		if len(blocks) != want {
			t.Errorf("shared block %s has %d copies, want %d", name, len(blocks), want)
			continue
		}
		for i := 1; i < len(blocks); i++ {
			if normalize(blocks[i][1]) != normalize(blocks[0][1]) {
				t.Errorf("copy %d of shared block %s differs from the first", i+1, name)
			}
		}
	}
	// The rows convert (a compile-time check, kept honest here)
	_ = db.GetStaffLeaveRequestRow(db.ListStaffLeaveRequestsPageRow{})
	_ = db.GetStaffLeaveRequestRow(db.ListMyStaffLeaveRequestsPageRow{})
}

func date(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestLeaveDays(t *testing.T) {
	week := defaultPolicy() // Monday to Friday
	sixDays := policy{workDays: []int{1, 2, 3, 4, 5, 6}}
	cases := []struct {
		name       string
		p          policy
		start, end string
		half       bool
		session    string
		want       float64
		days       int
		err        bool
	}{
		{"one weekday", week, "2026-03-09", "2026-03-09", false, "", 1, 1, false},
		{"Monday to Wednesday", week, "2026-03-09", "2026-03-11", false, "", 3, 3, false},
		{"Friday to Monday", week, "2026-03-13", "2026-03-16", false, "", 2, 2, false},
		{"Friday to Monday, six-day week", sixDays, "2026-03-13", "2026-03-16", false, "", 3, 3, false},
		{"a weekend", week, "2026-03-14", "2026-03-15", false, "", 0, 0, true},
		{"half a weekday", week, "2026-03-09", "2026-03-09", true, SessionAfternoon, 0.5, 1, false},
		{"half a Sunday", week, "2026-03-15", "2026-03-15", true, SessionMorning, 0, 0, true},
		{"half day without a session", week, "2026-03-09", "2026-03-09", true, "", 0, 0, true},
		{"half day over two dates", week, "2026-03-09", "2026-03-10", true, SessionMorning, 0, 0, true},
		{"a session for a whole day", week, "2026-03-09", "2026-03-09", false, SessionMorning, 0, 0, true},
		{"backwards", week, "2026-03-10", "2026-03-09", false, "", 0, 0, true},
		{"180 calendar days", week, "2026-01-01", "2026-06-29", false, "", 128, 128, false},
		{"181 calendar days", week, "2026-01-01", "2026-06-30", false, "", 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, days, err := leaveDays(tc.p, date(tc.start), date(tc.end), tc.half, tc.session)
			if tc.err {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("got %v, %v; want a validation error", got, err)
				}
				return
			}
			if err != nil || got != tc.want || len(days) != tc.days {
				t.Fatalf("got %v (%d days), %v; want %v (%d days)", got, len(days), err, tc.want, tc.days)
			}
			for _, d := range days {
				if !tc.p.isWorkDay(d) {
					t.Errorf("%s is not a working day", formatDate(d))
				}
			}
		})
	}
}

func TestLateness(t *testing.T) {
	p := defaultPolicy() // 08:30 with 15 minutes' grace
	at := func(utc string) time.Time {
		t, _ := time.Parse(time.RFC3339, utc)
		return t
	}
	cases := []struct {
		utc    string
		offset int
		late   bool
	}{
		{"2026-03-04T03:00:00Z", 330, false}, // 08:30 IST
		{"2026-03-04T03:15:00Z", 330, false}, // 08:45: the last minute of grace
		{"2026-03-04T03:15:01Z", 330, true},  // 08:45:01
		{"2026-03-04T03:16:00Z", 330, true},
		{"2026-03-04T08:45:00Z", 0, false},
		{"2026-03-04T13:46:00Z", -300, true}, // 08:46 at UTC-05:00
		{"2026-03-03T22:00:00Z", 600, false}, // 08:00 the next day at UTC+10:00
	}
	for _, tc := range cases {
		if got := p.isLate(at(tc.utc), tc.offset); got != tc.late {
			t.Errorf("%s at %+d: late %v, want %v", tc.utc, tc.offset, got, tc.late)
		}
	}
}

func TestValidatePolicy(t *testing.T) {
	ok := PolicyInput{WorkDays: []int{5, 1, 3}, WorkStartTime: "07:45", LateGraceMinutes: 0, HalfDayMinutes: 30, AllowSelfCheckin: true}
	p, err := validatePolicy(ok)
	if err != nil || fmt.Sprint(p.workDays) != "[1 3 5]" || p.start != 7*60+45 || !p.allowSelf {
		t.Fatalf("valid policy: %+v, %v", p, err)
	}
	if _, err := validatePolicy(PolicyInput{WorkDays: []int{1}, WorkStartTime: "09:00:00", HalfDayMinutes: 720}); err != nil {
		t.Errorf("HH:MM:00 and a 12-hour half day: %v", err)
	}
	for name, in := range map[string]PolicyInput{
		"no days":         {WorkStartTime: "09:00", HalfDayMinutes: 240},
		"eight days":      {WorkDays: []int{1, 2, 3, 4, 5, 6, 7, 1}, WorkStartTime: "09:00", HalfDayMinutes: 240},
		"day 0":           {WorkDays: []int{0}, WorkStartTime: "09:00", HalfDayMinutes: 240},
		"a day twice":     {WorkDays: []int{2, 2}, WorkStartTime: "09:00", HalfDayMinutes: 240},
		"9am":             {WorkDays: []int{1}, WorkStartTime: "9am", HalfDayMinutes: 240},
		"24:00":           {WorkDays: []int{1}, WorkStartTime: "24:00", HalfDayMinutes: 240},
		"seconds":         {WorkDays: []int{1}, WorkStartTime: "09:00:30", HalfDayMinutes: 240},
		"negative grace":  {WorkDays: []int{1}, WorkStartTime: "09:00", LateGraceMinutes: -1, HalfDayMinutes: 240},
		"half day 29":     {WorkDays: []int{1}, WorkStartTime: "09:00", HalfDayMinutes: 29},
		"half day 721":    {WorkDays: []int{1}, WorkStartTime: "09:00", HalfDayMinutes: 721},
		"grace past 240":  {WorkDays: []int{1}, WorkStartTime: "09:00", LateGraceMinutes: 241, HalfDayMinutes: 240},
		"start untrimmed": {WorkDays: []int{1}, WorkStartTime: "", HalfDayMinutes: 240},
	} {
		if _, err := validatePolicy(in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	if got := DefaultPolicy(); !got.IsDefault || got.WorkStartTime != "08:30" || got.HalfDayMinutes != 240 || got.AllowSelfCheckin {
		t.Errorf("default policy: %+v", got)
	}
}

func TestCheckLeaveWindow(t *testing.T) {
	today := date("2026-03-04")
	ok := [][2]string{{"2025-12-04", "2025-12-05"}, {"2026-03-04", "2026-03-04"}, {"2026-12-31", "2026-12-31"}}
	for _, w := range ok {
		if err := checkLeaveWindow(today, date(w[0]), date(w[1])); err != nil {
			t.Errorf("%v: %v", w, err)
		}
	}
	bad := [][2]string{{"2025-12-03", "2025-12-05"}, {"2027-03-05", "2027-03-06"}, {"2026-12-31", "2027-01-01"}}
	for _, w := range bad {
		if err := checkLeaveWindow(today, date(w[0]), date(w[1])); !errors.Is(err, ErrValidation) {
			t.Errorf("%v: %v, want a validation error", w, err)
		}
	}
}

func TestLeaveOverlaps(t *testing.T) {
	existing := func(start, end string, half bool, session string) db.ListOverlappingStaffLeaveRow {
		return db.ListOverlappingStaffLeaveRow{
			StartDate: pgtype.Date{Time: date(start), Valid: true}, EndDate: pgtype.Date{Time: date(end), Valid: true},
			IsHalfDay: half, HalfDaySession: session,
		}
	}
	cases := []struct {
		name       string
		ex         db.ListOverlappingStaffLeaveRow
		start, end string
		half       bool
		session    string
		want       bool
	}{
		{"same days", existing("2026-03-09", "2026-03-10", false, ""), "2026-03-10", "2026-03-11", false, "", true},
		{"after", existing("2026-03-09", "2026-03-10", false, ""), "2026-03-11", "2026-03-11", false, "", false},
		{"morning and afternoon", existing("2026-03-12", "2026-03-12", true, SessionMorning), "2026-03-12", "2026-03-12", true, SessionAfternoon, false},
		{"two mornings", existing("2026-03-12", "2026-03-12", true, SessionMorning), "2026-03-12", "2026-03-12", true, SessionMorning, true},
		{"a half day in a whole leave", existing("2026-03-09", "2026-03-13", false, ""), "2026-03-12", "2026-03-12", true, SessionMorning, true},
		{"a whole day over a half", existing("2026-03-12", "2026-03-12", true, SessionAfternoon), "2026-03-12", "2026-03-12", false, "", true},
	}
	for _, tc := range cases {
		if got := leaveOverlaps(tc.ex, date(tc.start), date(tc.end), tc.half, tc.session); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeEntries(t *testing.T) {
	d := date("2026-03-04")
	got, err := normalizeEntries(d, []RegisterEntry{
		{StaffID: 1, Status: StatusPresent, CheckInAt: "2026-03-04T08:30:00+05:30", CheckOutAt: "2026-03-04T16:45:00+05:30", Remarks: "  fine  "},
		{StaffID: 2, Status: StatusAbsent},
	})
	if err != nil || len(got) != 2 || got[0].workMinutes != 495 || got[0].remarks != "fine" || got[1].workMinutes != -1 || got[1].checkIn.Valid {
		t.Fatalf("entries: %+v, %v", got, err)
	}
	if !got[0].checkIn.Time.Equal(time.Date(2026, 3, 4, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("check-in kept as %v, want 03:00 UTC", got[0].checkIn.Time)
	}
	many := make([]RegisterEntry, MaxBatchEntries+1)
	for i := range many {
		many[i] = RegisterEntry{StaffID: int64(i + 1), Status: StatusPresent}
	}
	for name, entries := range map[string][]RegisterEntry{
		"none":                 nil,
		"too many":             many,
		"no staff":             {{Status: StatusPresent}},
		"twice":                {{StaffID: 1, Status: StatusPresent}, {StaffID: 1, Status: StatusAbsent}},
		"unknown status":       {{StaffID: 1, Status: "unmarked"}},
		"absent with times":    {{StaffID: 1, Status: StatusAbsent, CheckInAt: "2026-03-04T03:00:00Z"}},
		"on leave with times":  {{StaffID: 1, Status: StatusOnLeave, CheckInAt: "2026-03-04T03:00:00Z"}},
		"out without in":       {{StaffID: 1, Status: StatusPresent, CheckOutAt: "2026-03-04T03:00:00Z"}},
		"out before in":        {{StaffID: 1, Status: StatusPresent, CheckInAt: "2026-03-04T05:00:00Z", CheckOutAt: "2026-03-04T03:00:00Z"}},
		"another day":          {{StaffID: 1, Status: StatusPresent, CheckInAt: "2026-03-06T03:00:00Z"}},
		"no offset":            {{StaffID: 1, Status: StatusPresent, CheckInAt: "2026-03-04T03:00:00"}},
		"two-line remark":      {{StaffID: 1, Status: StatusPresent, Remarks: "a\nb"}},
		"remark too long":      {{StaffID: 1, Status: StatusPresent, Remarks: strings.Repeat("x", MaxRemarksLen+1)}},
		"remark with a NUL":    {{StaffID: 1, Status: StatusPresent, Remarks: "a\x00b"}},
		"remark invalid UTF-8": {{StaffID: 1, Status: StatusPresent, Remarks: "\xff"}},
	} {
		if _, err := normalizeEntries(d, entries); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
}

func TestCursorsAndOffsets(t *testing.T) {
	c := pageCursor{Key: "Asha Teacher", ID: 42}
	got, err := decodeCursor(encodeCursor(c))
	if err != nil || *got != c {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	if got, err := decodeCursor(""); got != nil || err != nil {
		t.Errorf("empty cursor: %+v, %v", got, err)
	}
	for _, bad := range []string{"%%%", "e30", encodeCursor(pageCursor{Key: "x"}), encodeCursor(pageCursor{ID: 3})} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrValidation) {
			t.Errorf("cursor %q: %v", bad, err)
		}
	}
	for _, v := range []int{-840, 0, 330, 840} {
		if got, err := offsetMinutes(&v); err != nil || got != v {
			t.Errorf("offset %d: %d, %v", v, got, err)
		}
	}
	for _, v := range []int{-841, 841, 100000} {
		if _, err := offsetMinutes(&v); !errors.Is(err, ErrValidation) {
			t.Errorf("offset %d: %v", v, err)
		}
	}
	if got, err := offsetMinutes(nil); got != 0 || err != nil {
		t.Errorf("no offset: %d, %v", got, err)
	}
	s := &Service{now: func() time.Time { return time.Date(2026, 3, 4, 20, 0, 0, 0, time.UTC) }}
	if got := formatDate(s.localToday(330)); got != "2026-03-05" {
		t.Errorf("20:00 UTC at UTC+05:30 is %s, want the next day", got)
	}
	if got := formatDate(s.localToday(-300)); got != "2026-03-04" {
		t.Errorf("20:00 UTC at UTC-05:00 is %s", got)
	}
}

func TestDecorate(t *testing.T) {
	today := date("2026-03-04")
	manager := Actor{UserID: 1, Permissions: rbac.Of(rbac.StaffAttendanceSelf, rbac.StaffAttendanceManage)}
	member := Actor{UserID: 2, Permissions: rbac.Of(rbac.StaffAttendanceSelf)}
	viewer := Actor{UserID: 3, Permissions: rbac.Of(rbac.StaffAttendanceView)}
	item := func(owner int64, status, start string) LeaveItem {
		return LeaveItem{StaffUserID: owner, Status: status, StartDate: start}
	}
	cases := []struct {
		name           string
		it             LeaveItem
		a              Actor
		sole           bool
		decide, cancel bool
	}{
		{"manager, someone's pending", item(2, LeavePending, "2026-03-09"), manager, false, true, true},
		{"manager, own pending, another manager", item(1, LeavePending, "2026-03-09"), manager, false, false, true},
		{"manager, own pending, sole", item(1, LeavePending, "2026-03-09"), manager, true, true, true},
		{"member, own pending", item(2, LeavePending, "2026-03-01"), member, false, false, true},
		{"member, own approved, ahead", item(2, LeaveApproved, "2026-03-05"), member, false, false, true},
		{"member, own approved, today", item(2, LeaveApproved, "2026-03-04"), member, false, false, false},
		{"manager, someone's approved, started", item(2, LeaveApproved, "2026-03-01"), manager, false, false, true},
		{"viewer, someone's pending", item(2, LeavePending, "2026-03-09"), viewer, false, false, false},
		{"member, own rejected", item(2, LeaveRejected, "2026-03-09"), member, false, false, false},
		{"manager, cancelled", item(2, LeaveCancelled, "2026-03-09"), manager, false, false, false},
	}
	for _, tc := range cases {
		it := tc.it
		decorate(&it, tc.a, tc.sole, today)
		if it.CanDecide != tc.decide || it.CanCancel != tc.cancel {
			t.Errorf("%s: decide %v cancel %v, want %v %v", tc.name, it.CanDecide, it.CanCancel, tc.decide, tc.cancel)
		}
	}
}

func TestPermissionHelpers(t *testing.T) {
	none := Actor{Permissions: rbac.Of(rbac.HomeworkSelf, rbac.AttendanceView)}
	if hasModule(none) || canSelf(none) || canBrowse(none) || canMark(none) || canManage(none) || canExport(none) {
		t.Error("an account without staff attendance permissions reaches the module")
	}
	exportOnly := Actor{Permissions: rbac.Of(rbac.StaffAttendanceExport)}
	if !hasModule(exportOnly) || canBrowse(exportOnly) || !canExport(exportOnly) {
		t.Error("export alone")
	}
	manageOnly := Actor{Permissions: rbac.Of(rbac.StaffAttendanceManage)}
	if !canBrowse(manageOnly) || !canMark(manageOnly) || canSelf(manageOnly) {
		t.Error("manage implies browsing and marking, not one's own attendance")
	}
	// A role named admin without the permissions reaches nothing: roles are never checked
	admin := Actor{Role: "admin", Permissions: rbac.Of()}
	if hasModule(admin) || canManage(admin) {
		t.Error("a role's name grants staff attendance")
	}
	s := &Service{now: time.Now}
	ctx := context.Background()
	if _, err := s.Summary(ctx, admin, nil); !errors.Is(err, ErrForbidden) {
		t.Errorf("summary without permissions: %v", err)
	}
	if _, err := s.Register(ctx, Actor{Permissions: rbac.Of(rbac.StaffAttendanceSelf)}, RegisterFilter{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("register with self alone: %v", err)
	}
	if _, err := s.DecideLeave(ctx, Actor{Permissions: rbac.Of(rbac.StaffAttendanceMark)}, 1, true, DecisionInput{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("deciding with mark: %v", err)
	}
	if _, err := s.Export(ctx, Actor{Permissions: rbac.Of(rbac.StaffAttendanceManage)}, ExportFilter{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("exporting with manage alone: %v", err)
	}
	if _, err := s.CheckIn(ctx, Actor{Permissions: rbac.Of(rbac.StaffAttendanceManage)}, CheckInput{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("checking in with manage alone: %v", err)
	}
}

func TestQuotaAndWords(t *testing.T) {
	for _, v := range []float64{0, 0.5, 12, 365} {
		if err := checkQuota(v); err != nil {
			t.Errorf("quota %v: %v", v, err)
		}
	}
	for _, v := range []float64{-1, 365.5, 1.25} {
		if err := checkQuota(v); !errors.Is(err, ErrValidation) {
			t.Errorf("quota %v: %v", v, err)
		}
	}
	if quotaWords(0) != "unlimited" || quotaWords(7.5) != "7.5" || quotaWords(12) != "12" {
		t.Error("quota words")
	}
	if hoursMinutes(45) != "45m" || hoursMinutes(120) != "2h" || hoursMinutes(275) != "4h 35m" {
		t.Error("hours and minutes")
	}
	for raw, want := range map[string]string{"08:30": "08:30", "23:59": "23:59", "00:00:00": "00:00"} {
		m, err := parseClock("t", raw)
		if err != nil || fmt.Sprintf("%02d:%02d", m/60, m%60) != want {
			t.Errorf("clock %q: %d, %v", raw, m, err)
		}
	}
	if got := clockTime(pgtype.Time{Microseconds: int64(9*time.Hour+45*time.Minute) / 1000, Valid: true}); got != "09:45" {
		t.Errorf("clock time %q", got)
	}
}

// ── HTTP ───────────────────────────────────────────────────────────

func TestDecodeIsStrict(t *testing.T) {
	cases := []struct {
		body     string
		optional bool
		ok       bool
	}{
		{`{"utc_offset_minutes": 330}`, false, true},
		{``, true, true},
		{``, false, false},
		{`{"utc_offset_minutes": 330, "institution_id": 7}`, false, false},
		{`{"utc_offset_minutes": 330}{}`, false, false},
		{`{"utc_offset_minutes": "330"}`, false, false},
		{`[1]`, false, false},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		var in CheckInput
		if got := decode(rec, req, &in, tc.optional); got != tc.ok {
			t.Errorf("%q: decoded %v, want %v (%d %s)", tc.body, got, tc.ok, rec.Code, rec.Body.String())
		}
		if !tc.ok && rec.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", tc.body, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"leave_type_id": 1, "institution_id": 2}`))
	var leave LeaveInput
	decode(rec, req, &leave, false)
	if !strings.Contains(rec.Body.String(), "institution_id") {
		t.Errorf("an unknown institution_id is refused without saying so: %s", rec.Body.String())
	}
	// A body over the limit is 413
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason": "`+strings.Repeat("x", maxBodyBytes)+`"}`))
	if decode(rec, req, &leave, false) || rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("an oversized body: %d", rec.Code)
	}
}

func TestRejectInstitutionParam(t *testing.T) {
	reached := false
	h := RejectInstitutionParam(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	for _, url := range []string{"/register?institution_id=2", "/register?date=2026-03-04&institutionId=2", "/register?institution_id="} {
		reached = false
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if reached || rec.Code != http.StatusBadRequest {
			t.Errorf("%s: reached %v, status %d", url, reached, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/register?date=2026-03-04", nil))
	if !reached {
		t.Error("a request without an institution was refused")
	}
}

func TestWriteServiceError(t *testing.T) {
	cases := map[error]int{
		ErrNotFound:                                  http.StatusNotFound,
		ErrNoStaffProfile:                            http.StatusNotFound,
		forbidden("no"):                              http.StatusForbidden,
		invalid("bad"):                               http.StatusBadRequest,
		badRef("gone"):                               http.StatusBadRequest,
		badState("resigned"):                         http.StatusConflict,
		conflict("overlap"):                          http.StatusConflict,
		fmt.Errorf("wrapped: %w", ErrConflict):       http.StatusConflict,
		errors.New("connection refused"):             http.StatusInternalServerError,
		&pgconn.PgError{Code: "23505", Message: "x"}: http.StatusInternalServerError,
	}
	for err, want := range cases {
		rec := httptest.NewRecorder()
		writeServiceError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err, "failed")
		if rec.Code != want {
			t.Errorf("%v: %d, want %d", err, rec.Code, want)
		}
		if want == http.StatusInternalServerError && strings.Contains(rec.Body.String(), err.Error()) {
			t.Errorf("a 500 leaks %q", err)
		}
	}
}

func TestUniqueViolation(t *testing.T) {
	err := fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", ConstraintName: "uq_staff_sub_period"})
	if !uniqueViolation(err, "uq_staff_sub_period") || !uniqueViolation(err, "") || uniqueViolation(err, "uq_other") {
		t.Error("unique violation matching")
	}
	if uniqueViolation(&pgconn.PgError{Code: "23503"}, "") || uniqueViolation(errors.New("x"), "") {
		t.Error("not a unique violation")
	}
}

func TestNeutralizeExport(t *testing.T) {
	got := neutralize([]string{"=1+1", "+cmd", "-2", "@SUM(A1)", "\tx", " =x", "plain", "", "Asha"})
	want := []string{"'=1+1", "'+cmd", "'-2", "'@SUM(A1)", "'\tx", "' =x", "plain", "", "Asha"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("cell %d: %q, want %q", i, got[i], want[i])
		}
	}
}

// The handler takes the institution from the token alone: whatever a
// request says, a service call is made for the signed-in account's.
func TestHandlerNeverReadsInstitutionFromTheRequest(t *testing.T) {
	src, err := os.ReadFile("handler.go")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(src), "")
	for _, forbidden := range []string{`Get("institution_id")`, `QueryID32(w, r, "institution_id")`, `QueryID(w, r, "institution_id")`, "InstitutionID:"} {
		if strings.Contains(code, forbidden) {
			t.Errorf("handler.go reads %s", forbidden)
		}
	}
	_ = httpx.ActorFrom // the one source of the institution
}

// A marked day says whether a teacher is away; only an unmarked day goes by
// approved leave.
func TestAwayGoesByTheRegister(t *testing.T) {
	for _, tc := range []struct {
		status  string
		leaveID int64
		want    bool
	}{
		{StatusAbsent, 0, true},
		{StatusOnLeave, 7, true},
		{StatusHalfDay, 7, true},
		{StatusPresent, 7, false},
		{StatusLate, 7, false},
		{StatusOnDuty, 7, false},
		{StatusHoliday, 0, false},
		{"", 7, true},
		{"", 0, false},
	} {
		if got := away(tc.status, tc.leaveID); got != tc.want {
			t.Errorf("away(%q, %d) = %v, want %v", tc.status, tc.leaveID, got, tc.want)
		}
	}
}

func TestOtherHalf(t *testing.T) {
	d := func(s string) pgtype.Date {
		v, _ := time.Parse(time.DateOnly, s)
		return pgDate(v)
	}
	day, _ := time.Parse(time.DateOnly, "2026-03-11")
	live := []db.ListOverlappingStaffLeaveRow{
		{ID: 1, StartDate: d("2026-03-11"), EndDate: d("2026-03-11"), IsHalfDay: true, HalfDaySession: SessionMorning, Status: LeavePending},
		{ID: 2, StartDate: d("2026-03-10"), EndDate: d("2026-03-10"), IsHalfDay: true, HalfDaySession: SessionAfternoon, Status: LeaveApproved},
		{ID: 3, StartDate: d("2026-03-11"), EndDate: d("2026-03-13"), Status: LeaveApproved},
		{ID: 4, StartDate: d("2026-03-11"), EndDate: d("2026-03-11"), IsHalfDay: true, HalfDaySession: SessionAfternoon, Status: LeaveApproved},
	}
	if got := otherHalf(live, day, SessionMorning); got == nil || got.ID != 4 {
		t.Errorf("the afternoon beside a morning: %+v, want leave 4", got)
	}
	// Pending leave, another day and whole days are not the other half;
	// nor is the same session
	if got := otherHalf(live, day, SessionAfternoon); got != nil {
		t.Errorf("beside an afternoon: %+v, want none", got)
	}
	if got := otherHalf(live[:3], day, SessionMorning); got != nil {
		t.Errorf("no approved afternoon that day: %+v, want none", got)
	}
	if got := otherHalf(nil, day, SessionMorning); got != nil {
		t.Errorf("no leave: %+v", got)
	}
}

// A report's default window is this month up to the device's today.
func TestExportWindowEndsOnTheGivenToday(t *testing.T) {
	date := func(s string) time.Time {
		v, _ := time.Parse(time.DateOnly, s)
		return v
	}
	for _, tc := range []struct {
		from, to, today  string
		wantFrom, wantTo string
		wantErr          bool
	}{
		{"", "", "2026-03-05", "2026-03-01", "2026-03-05", false},
		{"", "", "2026-04-01", "2026-04-01", "2026-04-01", false},
		{"2026-03-10", "", "2026-03-05", "2026-03-10", "2026-03-10", false},
		{"2026-02-01", "2026-02-28", "2026-03-05", "2026-02-01", "2026-02-28", false},
		{"2026-03-10", "2026-03-09", "2026-03-05", "", "", true},
		{"2026-01-01", "2026-04-04", "2026-03-05", "", "", true},
	} {
		start, end, err := exportWindow(tc.from, tc.to, date(tc.today))
		if tc.wantErr {
			if !errors.Is(err, ErrValidation) {
				t.Errorf("exportWindow(%q, %q): %v, want a validation error", tc.from, tc.to, err)
			}
			continue
		}
		if err != nil || formatDate(start) != tc.wantFrom || formatDate(end) != tc.wantTo {
			t.Errorf("exportWindow(%q, %q, %s) = %s..%s, %v; want %s..%s", tc.from, tc.to, tc.today, formatDate(start), formatDate(end), err, tc.wantFrom, tc.wantTo)
		}
	}
}

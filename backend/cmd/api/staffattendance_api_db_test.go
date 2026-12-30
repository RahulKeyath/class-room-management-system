package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staffattendance"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// Staff attendance over HTTP: who may reach what, by permission; leave
// decided and cancelled with the register following; cover that cannot be
// double-booked; reports that download safely.

const saBase = "/api/v1/staff-attendance"

// saSchool is a school with the standard leave types, as registration gives them.
func (e *env) saSchool(t *testing.T) school {
	t.Helper()
	s := e.newSchool(t)
	ctx := tenant.System(context.Background())
	if _, err := db.New(e.owner).SeedDefaultStaffLeaveTypes(ctx, pgtype.Int4{Int32: s.id, Valid: true}); err != nil {
		t.Fatalf("seed leave types: %v", err)
	}
	return s
}

func (e *env) leaveType(t *testing.T, s school, code string) int64 {
	t.Helper()
	var id int64
	if err := e.owner.QueryRow(context.Background(), `SELECT id FROM staff_leave_types WHERE institution_id = $1 AND code = $2`, s.id, code).Scan(&id); err != nil {
		t.Fatalf("leave type %s: %v", code, err)
	}
	return id
}

// member is a member of staff onboarded with a role, and a token for them.
type member struct {
	staffID, userID int64
	token           string
}

func (e *env) member(t *testing.T, s school, roleSlug string) member {
	t.Helper()
	p := e.onboard(t, s, s.token(t, "admin"), roleSlug, http.StatusCreated)
	return member{staffID: p.ID, userID: p.UserID, token: e.tokenFor(t, p.UserID)}
}

// nextWeekdays is the Monday to Wednesday of a week ahead (all in one year).
func nextWeekdays() (mon, wed time.Time) {
	d := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 2)
	for d.Weekday() != time.Monday || d.Year() != d.AddDate(0, 0, 2).Year() {
		d = d.AddDate(0, 0, 1)
	}
	return d, d.AddDate(0, 0, 2)
}

func ymd(t time.Time) string { return t.Format(time.DateOnly) }

// saRoutes is every staff attendance route, with a body where it takes one.
var saRoutes = []struct {
	method, path string
	body         any
}{
	{http.MethodGet, "/summary", nil},
	{http.MethodGet, "/policy", nil},
	{http.MethodGet, "/leave-types", nil},
	{http.MethodGet, "/self", nil},
	{http.MethodPost, "/self/check-in", map[string]any{}},
	{http.MethodPost, "/self/check-out", map[string]any{}},
	{http.MethodGet, "/leaves/my", nil},
	{http.MethodGet, "/leaves/balances", nil},
	{http.MethodPost, "/leaves", map[string]any{"leave_type_id": 1, "start_date": "2026-03-09", "end_date": "2026-03-09"}},
	{http.MethodGet, "/leaves/1", nil},
	{http.MethodPost, "/leaves/1/cancel", map[string]any{}},
	{http.MethodGet, "/coverages/my", nil},
	{http.MethodGet, "/register", nil},
	{http.MethodGet, "/leaves", nil},
	{http.MethodGet, "/coverages", nil},
	{http.MethodGet, "/coverages/candidates?date=2026-03-09&slot_id=1", nil},
	{http.MethodPost, "/register/batch", map[string]any{"date": "2026-03-09", "entries": []any{}}},
	{http.MethodPost, "/coverages", map[string]any{"coverage_date": "2026-03-09", "timetable_slot_id": 1, "substitute_staff_id": 1}},
	{http.MethodPatch, "/coverages/1/status", map[string]any{"status": "completed"}},
	{http.MethodGet, "/export", nil},
	{http.MethodPut, "/policy", map[string]any{"work_days": []int{1}, "work_start_time": "09:00", "half_day_minutes": 240}},
	{http.MethodPost, "/leave-types", map[string]any{"code": "x1", "name": "X"}},
	{http.MethodPut, "/leave-types/1", map[string]any{"name": "X"}},
	{http.MethodPost, "/leaves/1/approve", map[string]any{}},
	{http.MethodPost, "/leaves/1/reject", map[string]any{}},
}

func TestStaffAttendanceLearnersAreRefusedEverywhere(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	if len(saRoutes) != 25 {
		t.Fatalf("saRoutes lists %d routes, want all 25", len(saRoutes))
	}
	for _, slug := range []string{"student", "parent"} {
		token := s.token(t, slug)
		for _, r := range saRoutes {
			expect(t, e.do(t, r.method, saBase+r.path, token, r.body), http.StatusForbidden, slug+" "+r.method+" "+r.path)
		}
	}
	for _, r := range saRoutes {
		expect(t, e.do(t, r.method, saBase+r.path, "", r.body), http.StatusUnauthorized, "anonymous "+r.method+" "+r.path)
	}
}

func TestStaffAttendanceTeacherIsSelfOnly(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	teacher := e.member(t, s, "teacher")
	var sum staffattendance.Summary
	res := e.do(t, http.MethodGet, saBase+"/summary", teacher.token, nil)
	expect(t, res, http.StatusOK, "teacher summary")
	res.decode(t, &sum)
	if !sum.CanSelf || sum.CanBrowse || sum.CanMark || sum.CanManage || sum.CanExport || !sum.HasStaffProfile || sum.Register != nil || sum.PendingLeave != nil {
		t.Errorf("teacher summary: %+v", sum)
	}
	for _, path := range []string{"/self", "/leaves/my", "/leaves/balances", "/coverages/my", "/policy", "/leave-types"} {
		expect(t, e.do(t, http.MethodGet, saBase+path, teacher.token, nil), http.StatusOK, "teacher GET "+path)
	}
	mon, wed := nextWeekdays()
	res = e.do(t, http.MethodPost, saBase+"/leaves", teacher.token, map[string]any{
		"leave_type_id": e.leaveType(t, s, "casual"), "start_date": ymd(mon), "end_date": ymd(wed), "reason": "Wedding",
	})
	expect(t, res, http.StatusCreated, "teacher applies")
	var leave staffattendance.LeaveItem
	res.decode(t, &leave)
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s/leaves/%d", saBase, leave.ID), teacher.token, nil), http.StatusOK, "teacher reads own leave")
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/register"}, {http.MethodGet, "/leaves"}, {http.MethodGet, "/coverages"},
		{http.MethodGet, "/coverages/candidates?date=2026-03-09&slot_id=1"}, {http.MethodGet, "/export"},
		{http.MethodPost, "/register/batch"}, {http.MethodPost, "/coverages"}, {http.MethodPut, "/policy"},
		{http.MethodPost, "/leave-types"}, {http.MethodPost, fmt.Sprintf("/leaves/%d/approve", leave.ID)},
		{http.MethodPost, fmt.Sprintf("/leaves/%d/reject", leave.ID)},
	} {
		expect(t, e.do(t, r.method, saBase+r.path, teacher.token, map[string]any{}), http.StatusForbidden, "teacher "+r.method+" "+r.path)
	}
	// The default teacher account has no staff profile: nothing of its own
	plain := s.token(t, "teacher")
	var self staffattendance.SelfView
	res = e.do(t, http.MethodGet, saBase+"/self", plain, nil)
	expect(t, res, http.StatusOK, "self without a profile")
	res.decode(t, &self)
	if self.HasStaffProfile || self.CanCheckIn {
		t.Errorf("self without a profile: %+v", self)
	}
	expect(t, e.do(t, http.MethodPost, saBase+"/leaves", plain, map[string]any{
		"leave_type_id": e.leaveType(t, s, "casual"), "start_date": ymd(mon), "end_date": ymd(mon), "reason": "x",
	}), http.StatusNotFound, "applying without a staff profile")
	// Another teacher's leave is not there for them
	other := e.member(t, s, "teacher")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s/leaves/%d", saBase, leave.ID), other.token, nil), http.StatusNotFound, "a colleague's leave")
	expect(t, e.do(t, http.MethodPost, fmt.Sprintf("%s/leaves/%d/cancel", saBase, leave.ID), other.token, map[string]any{}), http.StatusNotFound, "cancelling a colleague's leave")
}

func TestStaffAttendanceViewOnlyCannotMutate(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	viewerRole := e.createRole(t, s, "Attendance Viewer", rbac.StaffAttendanceView)
	viewer := e.member(t, s, viewerRole.Slug)
	for _, path := range []string{"/register", "/leaves", "/coverages", "/summary", "/policy"} {
		expect(t, e.do(t, http.MethodGet, saBase+path, viewer.token, nil), http.StatusOK, "viewer GET "+path)
	}
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/register/batch", map[string]any{"date": ymd(time.Now().UTC()), "entries": []any{map[string]any{"staff_id": viewer.staffID, "status": "present"}}}},
		{http.MethodPost, "/coverages", map[string]any{}},
		{http.MethodPatch, "/coverages/1/status", map[string]any{"status": "cancelled"}},
		{http.MethodGet, "/coverages/candidates?date=2026-03-09&slot_id=1", nil},
		{http.MethodPost, "/leaves/1/approve", map[string]any{}},
		{http.MethodPut, "/policy", map[string]any{}},
		{http.MethodGet, "/export", nil},
		{http.MethodGet, "/self", nil},
		{http.MethodPost, "/self/check-in", map[string]any{}},
		{http.MethodPost, "/leaves", map[string]any{}},
	} {
		expect(t, e.do(t, r.method, saBase+r.path, viewer.token, r.body), http.StatusForbidden, "viewer "+r.method+" "+r.path)
	}
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1`, s.id); n != 0 {
		t.Errorf("a refused register save wrote %d rows", n)
	}
	// Each refusal is on the audit trail
	e.flush(t)
	denied := 0
	for _, r := range e.trail(t, s, audit.ActionAccessDenied) {
		if r.ActorUserID != nil && *r.ActorUserID == viewer.userID && r.Outcome == audit.OutcomeDenied {
			denied++
		}
	}
	if denied != 10 {
		t.Errorf("%d of the viewer's 10 refusals are on the audit trail", denied)
	}
}

func countRows(t *testing.T, e *env, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestStaffAttendanceCheckInFollowsThePolicy(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	teacher := e.member(t, s, "teacher")
	offset := map[string]any{"utc_offset_minutes": 0}
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-in", teacher.token, offset), http.StatusForbidden, "check-in while it is off")
	policy := map[string]any{"work_days": []int{1, 2, 3, 4, 5, 6, 7}, "work_start_time": "00:00", "late_grace_minutes": 0, "half_day_minutes": 240, "allow_self_checkin": true}
	expect(t, e.do(t, http.MethodPut, saBase+"/policy", s.token(t, "staff"), policy), http.StatusForbidden, "staff changing the policy")
	withInst := map[string]any{"work_days": []int{1}, "work_start_time": "09:00", "half_day_minutes": 240, "institution_id": s.id + 1}
	expect(t, e.do(t, http.MethodPut, saBase+"/policy", s.token(t, "admin"), withInst), http.StatusBadRequest, "a policy naming an institution")
	expect(t, e.do(t, http.MethodPut, saBase+"/policy", s.token(t, "admin"), policy), http.StatusOK, "admin enables self check-in")
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-in?institution_id=1", teacher.token, offset), http.StatusBadRequest, "check-in naming an institution")
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-in", teacher.token, map[string]any{"utc_offset_minutes": 2000}), http.StatusBadRequest, "check-in at a bad offset")
	res := e.do(t, http.MethodPost, saBase+"/self/check-in", teacher.token, offset)
	expect(t, res, http.StatusOK, "check-in")
	var in staffattendance.CheckResult
	res.decode(t, &in)
	if in.Record.Source != staffattendance.SourceSelfCheckin || in.Record.CheckInAt == nil {
		t.Errorf("check-in record: %+v", in.Record)
	}
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-in", teacher.token, offset), http.StatusConflict, "checking in twice")
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-out", teacher.token, offset), http.StatusOK, "check-out")
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-out", teacher.token, offset), http.StatusConflict, "checking out twice")
	if got := e.trail(t, s, "staff_attendance.checked_in"); len(got) != 1 || got[0].ActorUserID == nil || *got[0].ActorUserID != teacher.userID {
		t.Errorf("check-in events: %+v", got)
	}
	if got := e.trail(t, s, "staff_attendance.policy_updated"); len(got) != 1 {
		t.Errorf("policy events: %d", len(got))
	}
}

func TestStaffAttendanceLeaveApprovalOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	teacher := e.member(t, s, "teacher")
	admin := s.token(t, "admin")
	mon, wed := nextWeekdays()
	casual := e.leaveType(t, s, "casual")
	// The working days are the server's to count
	expect(t, e.do(t, http.MethodPost, saBase+"/leaves", teacher.token, map[string]any{
		"leave_type_id": casual, "start_date": ymd(mon), "end_date": ymd(wed), "reason": "Trip", "days_count": 1,
	}), http.StatusBadRequest, "a client-counted leave")
	res := e.do(t, http.MethodPost, saBase+"/leaves", teacher.token, map[string]any{
		"leave_type_id": casual, "start_date": ymd(mon), "end_date": ymd(wed), "reason": "Trip",
	})
	expect(t, res, http.StatusCreated, "apply")
	var leave staffattendance.LeaveItem
	res.decode(t, &leave)
	if leave.DaysCount != 3 || leave.Status != staffattendance.LeavePending {
		t.Fatalf("applied: %+v", leave)
	}
	expect(t, e.do(t, http.MethodPost, saBase+"/leaves", teacher.token, map[string]any{
		"leave_type_id": casual, "start_date": ymd(wed), "end_date": ymd(wed), "reason": "Again",
	}), http.StatusConflict, "overlapping leave")
	var queue staffattendance.LeavePage
	res = e.do(t, http.MethodGet, saBase+"/leaves?status=pending", s.token(t, "staff"), nil)
	expect(t, res, http.StatusOK, "staff reads the queue")
	res.decode(t, &queue)
	if len(queue.Items) != 1 || queue.Items[0].CanDecide {
		t.Errorf("staff queue: %+v", queue.Items)
	}
	approve := fmt.Sprintf("%s/leaves/%d/approve", saBase, leave.ID)
	expect(t, e.do(t, http.MethodPost, approve, s.token(t, "staff"), map[string]any{}), http.StatusForbidden, "staff approving")
	// Another institution's manager finds nothing
	other := e.saSchool(t)
	expect(t, e.do(t, http.MethodPost, approve, other.token(t, "admin"), map[string]any{}), http.StatusNotFound, "another institution approving")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s/leaves/%d", saBase, leave.ID), other.token(t, "admin"), nil), http.StatusNotFound, "another institution reading")

	res = e.do(t, http.MethodPost, approve, admin, map[string]any{"note": "Approved"})
	expect(t, res, http.StatusOK, "approve")
	res.decode(t, &leave)
	if leave.Status != staffattendance.LeaveApproved {
		t.Fatalf("approved: %+v", leave)
	}
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1 AND staff_id = $2 AND status = 'on_leave' AND source = 'leave_approval'`, s.id, teacher.staffID); n != 3 {
		t.Errorf("approving three days wrote %d on_leave rows", n)
	}
	expect(t, e.do(t, http.MethodPost, approve, admin, map[string]any{}), http.StatusConflict, "approving twice")
	var reg staffattendance.RegisterPage
	res = e.do(t, http.MethodGet, saBase+"/register?date="+ymd(mon), s.token(t, "staff"), nil)
	expect(t, res, http.StatusOK, "register")
	res.decode(t, &reg)
	found := false
	for _, r := range reg.Items {
		if r.StaffID == teacher.staffID {
			found = r.AttendanceDay == staffattendance.StatusOnLeave && r.Locked && r.Source == staffattendance.SourceLeaveApproval
		}
	}
	if !found || reg.Counts == nil || reg.Counts.OnLeave != 1 {
		t.Errorf("the register does not show the leave: counts %+v", reg.Counts)
	}
	// A day of approved leave is overridden on the register by a leave
	// manager, not by staff who only mark it
	sick := e.member(t, s, "teacher")
	today := ymd(time.Now().UTC())
	// Every day a working day, so today is one whatever it is
	expect(t, e.do(t, http.MethodPut, saBase+"/policy", admin, map[string]any{
		"work_days": []int{1, 2, 3, 4, 5, 6, 7}, "work_start_time": "08:30", "late_grace_minutes": 15, "half_day_minutes": 240,
	}), http.StatusOK, "a seven-day week")
	res = e.do(t, http.MethodPost, saBase+"/leaves", sick.token, map[string]any{
		"leave_type_id": e.leaveType(t, s, "sick"), "start_date": today, "end_date": today, "reason": "Fever",
	})
	expect(t, res, http.StatusCreated, "sick leave today")
	var sickLeave staffattendance.LeaveItem
	res.decode(t, &sickLeave)
	expect(t, e.do(t, http.MethodPost, fmt.Sprintf("%s/leaves/%d/approve", saBase, sickLeave.ID), admin, map[string]any{}), http.StatusOK, "approve sick leave")
	override := map[string]any{"date": today, "entries": []any{map[string]any{"staff_id": sick.staffID, "status": "present"}}}
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND source = 'leave_approval'`, sick.staffID); n != 1 {
		t.Fatalf("approved sick leave today wrote %d rows", n)
	}
	expect(t, e.do(t, http.MethodPost, saBase+"/register/batch", s.token(t, "staff"), override), http.StatusForbidden, "staff overriding leave")
	expect(t, e.do(t, http.MethodPost, saBase+"/register/batch", admin, override), http.StatusOK, "a manager overriding leave")
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE staff_id = $1 AND status = 'present' AND source = 'register'`, sick.staffID); n != 1 {
		t.Errorf("the manager's override did not replace the leave day")
	}
	var alerts int
	if err := e.owner.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM announcements a JOIN announcement_targets t ON t.announcement_id = a.id
		WHERE a.institution_id = $1 AND a.dedupe_key = $2 AND a.status = 'published' AND t.target_type = 'user' AND t.target_id = $3`,
		s.id, fmt.Sprintf("staff_leave_decision:%d", leave.ID), teacher.userID).Scan(&alerts); err != nil || alerts != 1 {
		t.Errorf("decision alert to the applicant: %d (%v)", alerts, err)
	}
	// The applicant cancels before it starts: the register reverts
	res = e.do(t, http.MethodPost, fmt.Sprintf("%s/leaves/%d/cancel", saBase, leave.ID), teacher.token, map[string]any{"utc_offset_minutes": 0})
	expect(t, res, http.StatusOK, "cancel")
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1 AND staff_id = $2`, s.id, teacher.staffID); n != 0 {
		t.Errorf("cancelling left %d register rows", n)
	}
	for action, want := range map[string]int{
		"staff_attendance.leave_requested": 2, "staff_attendance.leave_approved": 2, "staff_attendance.leave_cancelled": 1,
		"staff_attendance.register_saved": 1,
	} {
		if got := e.trail(t, s, action); len(got) != want {
			t.Errorf("%s events: %d, want %d", action, len(got), want)
		}
	}
	for _, ev := range e.trail(t, s, "staff_attendance.leave_approved") {
		if ev.ActorUserID == nil || *ev.ActorUserID != s.accounts["admin"] || ev.ActorRoleSlug != "admin" {
			t.Errorf("approval recorded as by %v (%s)", ev.ActorUserID, ev.ActorRoleSlug)
		}
	}
}

func TestStaffAttendanceCoverageCannotBeDoubleBooked(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	ctx := context.Background()
	staffToken := s.token(t, "staff")
	absentA, absentB, sub := e.member(t, s, "teacher"), e.member(t, s, "teacher"), e.member(t, s, "teacher")
	today := time.Now().UTC()
	dow := int(today.Weekday())
	if dow == 0 {
		dow = 7
	}
	var term, grade int32
	var period int32
	var course int32
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := e.owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	scan("term", &term, `INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current) VALUES ($1, 'Year', 'Y', $2, $3, TRUE) RETURNING id`,
		s.id, today.AddDate(0, -2, 0), today.AddDate(0, 6, 0))
	scan("grade", &grade, `INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 7', 'G7') RETURNING id`, s.id)
	scan("course", &course, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'History', 'HIS') RETURNING id`, s.id)
	scan("period", &period, `INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time) VALUES ($1, 'P1', 1, '09:00', '09:45') RETURNING id`, s.id)
	slot := func(name string, teacher int64) int64 {
		var section, id int64
		scan("section", &section, `INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			s.id, term, grade, "Grade 7 - "+name, name)
		scan("slot", &id, `INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id, room_number)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`, s.id, term, section, dow, period, course, teacher, "Room "+name)
		return id
	}
	slotA, slotB := slot("A", absentA.userID), slot("B", absentB.userID)
	// The substitute teaches, at another time
	var p2 int32
	scan("period 2", &p2, `INSERT INTO timetable_periods (institution_id, name, period_number, start_time, end_time) VALUES ($1, 'P2', 2, '10:00', '10:45') RETURNING id`, s.id)
	var sec int64
	scan("section C", &sec, `INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name) VALUES ($1, $2, $3, 'Grade 7 - C', 'C') RETURNING id`, s.id, term, grade)
	if _, err := e.owner.Exec(ctx, `INSERT INTO timetable_slots (institution_id, academic_term_id, section_id, day_of_week, period_id, course_id, teacher_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		s.id, term, sec, dow, p2, course, sub.userID); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do(t, http.MethodPost, saBase+"/register/batch", staffToken, map[string]any{"date": ymd(today), "entries": []any{
		map[string]any{"staff_id": absentA.staffID, "status": "absent"}, map[string]any{"staff_id": absentB.staffID, "status": "absent"},
	}}), http.StatusOK, "mark the absences")
	var day staffattendance.CoverageDay
	res := e.do(t, http.MethodGet, saBase+"/coverages?date="+ymd(today), staffToken, nil)
	expect(t, res, http.StatusOK, "coverage day")
	res.decode(t, &day)
	if len(day.Items) != 2 || day.Uncovered != 2 {
		t.Fatalf("coverage day: %+v", day)
	}
	var cands staffattendance.CandidateList
	res = e.do(t, http.MethodGet, fmt.Sprintf("%s/coverages/candidates?date=%s&slot_id=%d", saBase, ymd(today), slotA), staffToken, nil)
	expect(t, res, http.StatusOK, "candidates")
	res.decode(t, &cands)
	if len(cands.Items) != 1 || cands.Items[0].StaffID != sub.staffID || cands.Items[0].Match != "subject" {
		t.Errorf("candidates: %+v", cands.Items)
	}
	res = e.do(t, http.MethodPost, saBase+"/coverages", staffToken, map[string]any{"coverage_date": ymd(today), "timetable_slot_id": slotA, "substitute_staff_id": sub.staffID})
	expect(t, res, http.StatusOK, "assign")
	var cover staffattendance.CoverageItem
	res.decode(t, &cover)
	expect(t, e.do(t, http.MethodPost, saBase+"/coverages", staffToken, map[string]any{"coverage_date": ymd(today), "timetable_slot_id": slotB, "substitute_staff_id": sub.staffID}),
		http.StatusConflict, "the same substitute in the same period")
	expect(t, e.do(t, http.MethodPost, saBase+"/coverages", staffToken, map[string]any{"coverage_date": ymd(today), "timetable_slot_id": slotB, "substitute_staff_id": absentA.staffID}),
		http.StatusConflict, "an absent substitute")
	var duties staffattendance.CoveragePage
	res = e.do(t, http.MethodGet, saBase+"/coverages/my", sub.token, nil)
	expect(t, res, http.StatusOK, "the substitute's duties")
	res.decode(t, &duties)
	if len(duties.Items) != 1 || duties.Items[0].ID != cover.ID {
		t.Errorf("duties: %+v", duties.Items)
	}
	status := fmt.Sprintf("%s/coverages/%d/status", saBase, cover.ID)
	expect(t, e.do(t, http.MethodPatch, status, sub.token, map[string]any{"status": "completed"}), http.StatusForbidden, "the substitute marking their own cover")
	expect(t, e.do(t, http.MethodPatch, status, staffToken, map[string]any{"status": "cancelled"}), http.StatusOK, "cancel cover")
	expect(t, e.do(t, http.MethodPatch, status, staffToken, map[string]any{"status": "completed"}), http.StatusConflict, "completing a cancelled cover")
	// Cancelled, the substitute is free for the other class
	expect(t, e.do(t, http.MethodPost, saBase+"/coverages", staffToken, map[string]any{"coverage_date": ymd(today), "timetable_slot_id": slotB, "substitute_staff_id": sub.staffID}),
		http.StatusOK, "the substitute takes the other class")
	if got := e.trail(t, s, "staff_attendance.coverage_assigned"); len(got) != 2 {
		t.Errorf("coverage_assigned events: %d", len(got))
	}
}

func TestStaffAttendanceExportCSV(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	teacher := e.member(t, s, "teacher")
	staffToken := s.token(t, "staff")
	today := ymd(time.Now().UTC())
	expect(t, e.do(t, http.MethodPost, saBase+"/register/batch", staffToken, map[string]any{"date": today, "entries": []any{
		map[string]any{"staff_id": teacher.staffID, "status": "present", "remarks": "=cmd|' /C calc'!A0"},
	}}), http.StatusOK, "mark")
	res := e.do(t, http.MethodGet, saBase+"/export?kind=daily&from="+today+"&to="+today, staffToken, nil)
	expect(t, res, http.StatusOK, "export")
	for header, want := range map[string]string{
		"Content-Type":           "text/csv; charset=utf-8",
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-store",
		"X-Export-Count":         "1",
		"X-Export-Truncated":     "false",
	} {
		if got := res.header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if cd := res.header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment; filename=\"staff-attendance-daily-") {
		t.Errorf("Content-Disposition %q", cd)
	}
	body := string(res.body)
	if !strings.Contains(body, "'=cmd|") || strings.Contains(body, ",=cmd") {
		t.Errorf("the formula is not neutralized: %s", body)
	}
	if !strings.HasPrefix(body, strings.Join(staffattendance.DailyHeader, ",")) {
		t.Errorf("header row: %s", body)
	}
	res = e.do(t, http.MethodGet, saBase+"/export", s.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "summary export")
	if !strings.HasPrefix(string(res.body), strings.Join(staffattendance.SummaryHeader, ",")) {
		t.Errorf("summary header: %s", res.body)
	}
	expect(t, e.do(t, http.MethodGet, saBase+"/export?from=2026-01-01&to=2026-06-30", staffToken, nil), http.StatusBadRequest, "a half-year report")
	expect(t, e.do(t, http.MethodGet, saBase+"/export?institution_id=1", staffToken, nil), http.StatusBadRequest, "a report naming an institution")
	expect(t, e.do(t, http.MethodGet, saBase+"/export", teacher.token, nil), http.StatusForbidden, "a teacher exporting")
	got := e.trail(t, s, "staff_attendance.exported")
	if len(got) != 2 || got[0].Metadata["kind"] != "daily" || got[0].Metadata["rows"] != float64(1) {
		t.Errorf("export events: %+v", got)
	}
}

// The device's offset decides "today" for the register, the cover board,
// reports and leave decisions, as it does for self service; a bad one is
// refused before anything is read or written.
func TestStaffAttendanceDeviceOffsetOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.saSchool(t)
	teacher := e.member(t, s, "teacher")
	staffToken, admin := s.token(t, "staff"), s.token(t, "admin")
	// UTC+14:00 is always a day ahead of UTC-12:00
	east := func() string { return ymd(time.Now().UTC().Add(14 * time.Hour)) }
	west := func() string { return ymd(time.Now().UTC().Add(-12 * time.Hour)) }
	for _, tc := range []struct {
		offset string
		want   func() string
	}{{"840", east}, {"-720", west}} {
		before := tc.want()
		var reg staffattendance.RegisterPage
		res := e.do(t, http.MethodGet, saBase+"/register?utc_offset_minutes="+tc.offset, staffToken, nil)
		expect(t, res, http.StatusOK, "register at "+tc.offset)
		res.decode(t, &reg)
		var cov staffattendance.CoverageDay
		res = e.do(t, http.MethodGet, saBase+"/coverages?utc_offset_minutes="+tc.offset, staffToken, nil)
		expect(t, res, http.StatusOK, "cover board at "+tc.offset)
		res.decode(t, &cov)
		res = e.do(t, http.MethodGet, saBase+"/export?kind=daily&utc_offset_minutes="+tc.offset, staffToken, nil)
		expect(t, res, http.StatusOK, "report at "+tc.offset)
		after := tc.want()
		for what, got := range map[string]string{"register": reg.Date, "cover board": cov.Date} {
			if got != before && got != after {
				t.Errorf("the %s's default day at %s minutes: %s, want %s", what, tc.offset, got, before)
			}
		}
		if cd := res.header.Get("Content-Disposition"); !strings.HasSuffix(cd, "-to-"+before+`.csv"`) && !strings.HasSuffix(cd, "-to-"+after+`.csv"`) {
			t.Errorf("the default report at %s minutes: %s, want it to end %s", tc.offset, cd, before)
		}
	}
	if got := e.trail(t, s, "staff_attendance.exported"); len(got) != 2 || got[0].Metadata["utc_offset_minutes"] != float64(840) || got[1].Metadata["utc_offset_minutes"] != float64(-720) {
		t.Errorf("export events: %+v", got)
	}
	for _, path := range []string{"/register", "/coverages", "/export"} {
		expect(t, e.do(t, http.MethodGet, saBase+path+"?utc_offset_minutes=east", staffToken, nil), http.StatusBadRequest, path+" with a word for an offset")
		expect(t, e.do(t, http.MethodGet, saBase+path+"?utc_offset_minutes=900", staffToken, nil), http.StatusBadRequest, path+" past UTC+14:00")
	}

	mon, _ := nextWeekdays()
	casual := e.leaveType(t, s, "casual")
	res := e.do(t, http.MethodPost, saBase+"/leaves", teacher.token, map[string]any{
		"leave_type_id": casual, "start_date": ymd(mon), "end_date": ymd(mon), "reason": "Wedding",
	})
	expect(t, res, http.StatusCreated, "apply")
	var leave staffattendance.LeaveItem
	res.decode(t, &leave)
	approve := fmt.Sprintf("%s/leaves/%d/approve", saBase, leave.ID)
	expect(t, e.do(t, http.MethodPost, approve, admin, map[string]any{"utc_offset_minutes": 900}), http.StatusBadRequest, "a decision past UTC+14:00")
	if n := countRows(t, e, `SELECT COUNT(*) FROM staff_attendance_records WHERE institution_id = $1 AND staff_id = $2`, s.id, teacher.staffID); n != 0 {
		t.Fatalf("a refused decision wrote %d register rows", n)
	}
	res = e.do(t, http.MethodPost, approve, admin, map[string]any{"note": "Enjoy", "utc_offset_minutes": 330})
	expect(t, res, http.StatusOK, "approve at UTC+05:30")
	res.decode(t, &leave)
	if leave.Status != staffattendance.LeaveApproved || !leave.CanCancel {
		t.Errorf("approved: %+v", leave)
	}
	reject := fmt.Sprintf("%s/leaves/%d/reject", saBase, leave.ID)
	expect(t, e.do(t, http.MethodPost, reject, admin, map[string]any{"utc_offset_minutes": 330}), http.StatusConflict, "rejecting approved leave")

	// The open shift is in the self view, and only while there is one
	self := func() map[string]any {
		t.Helper()
		var raw map[string]any
		res := e.do(t, http.MethodGet, saBase+"/self?utc_offset_minutes=0", teacher.token, nil)
		expect(t, res, http.StatusOK, "self")
		res.decode(t, &raw)
		return raw
	}
	if _, ok := self()["open_check_in"]; ok {
		t.Error("open_check_in before checking in")
	}
	policy := map[string]any{"work_days": []int{1, 2, 3, 4, 5, 6, 7}, "work_start_time": "00:00", "late_grace_minutes": 0, "half_day_minutes": 240, "allow_self_checkin": true}
	expect(t, e.do(t, http.MethodPut, saBase+"/policy", admin, policy), http.StatusOK, "enable self check-in")
	expect(t, e.do(t, http.MethodPost, saBase+"/self/check-in", teacher.token, map[string]any{"utc_offset_minutes": 0}), http.StatusOK, "check in")
	raw := self()
	open, ok := raw["open_check_in"].(map[string]any)
	if !ok || open["date"] != raw["today"] || open["check_in_at"] == nil || raw["can_check_out"] != true || raw["can_check_in"] != false {
		t.Errorf("self while checked in: open %v, out %v, in %v", raw["open_check_in"], raw["can_check_out"], raw["can_check_in"])
	}
	var sum map[string]any
	res = e.do(t, http.MethodGet, saBase+"/summary?utc_offset_minutes=0", teacher.token, nil)
	expect(t, res, http.StatusOK, "summary")
	res.decode(t, &sum)
	mine, _ := sum["self"].(map[string]any)
	if _, ok := mine["open_check_in_date"]; ok || mine["checked_in"] != true {
		t.Errorf("summary while checked in today: %v", mine)
	}
}

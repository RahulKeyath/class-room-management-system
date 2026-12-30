package staffattendance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// policy is an institution's policy as the service applies it.
type policy struct {
	workDays []int
	// start is minutes after midnight the working day starts
	start     int
	grace     int
	halfDay   int
	allowSelf bool
	isDefault bool
	updatedAt pgtype.Timestamptz
}

// DefaultPolicy is the policy of an institution that has never set one: a
// Monday-to-Friday week from 08:30 with 15 minutes' grace, four hours to a
// half day, and no self check-in (the migration's column defaults).
func DefaultPolicy() Policy {
	return defaultPolicy().view()
}

func defaultPolicy() policy {
	return policy{workDays: []int{1, 2, 3, 4, 5}, start: 8*60 + 30, grace: 15, halfDay: 240, isDefault: true}
}

func (p policy) view() Policy {
	out := Policy{
		WorkDays: slices.Clone(p.workDays), WorkStartTime: fmt.Sprintf("%02d:%02d", p.start/60, p.start%60),
		LateGraceMinutes: p.grace, HalfDayMinutes: p.halfDay, AllowSelfCheckin: p.allowSelf, IsDefault: p.isDefault,
	}
	out.UpdatedAt = formatOptTime(p.updatedAt)
	return out
}

// isWorkDay reports whether a date is one of the policy's working days.
func (p policy) isWorkDay(t time.Time) bool { return slices.Contains(p.workDays, isoWeekday(t)) }

// workingDays are the policy's working days from start to end, inclusive.
func (p policy) workingDays(start, end time.Time) []time.Time {
	var out []time.Time
	for d := day(start); !d.After(day(end)); d = d.AddDate(0, 0, 1) {
		if p.isWorkDay(d) {
			out = append(out, d)
		}
	}
	return out
}

// lateAfter is the local time of day (minutes) past which a check-in is late.
func (p policy) lateAfter() int { return p.start + p.grace }

// isLate reports whether a check-in at, on the local clock of offset, is late.
func (p policy) isLate(at time.Time, offset int) bool {
	local := at.In(zone(offset))
	minutes := local.Hour()*60 + local.Minute()
	if local.Second() > 0 || local.Nanosecond() > 0 {
		// 08:45:30 is past 08:45
		return minutes >= p.lateAfter()
	}
	return minutes > p.lateAfter()
}

// loadPolicy is the institution's policy, or the default until it sets one.
func loadPolicy(ctx context.Context, q *db.Queries, inst int32) (policy, error) {
	row, err := q.GetStaffAttendancePolicy(ctx, inst)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultPolicy(), nil
	}
	if err != nil {
		return policy{}, fmt.Errorf("failed to load the attendance policy: %w", err)
	}
	return policyFromRow(row), nil
}

func policyFromRow(row db.StaffAttendancePolicy) policy {
	days := make([]int, len(row.WorkDays))
	for i, d := range row.WorkDays {
		days[i] = int(d)
	}
	slices.Sort(days)
	start := 0
	if row.WorkStartTime.Valid {
		start = int(row.WorkStartTime.Microseconds / int64(time.Minute/time.Microsecond))
	}
	return policy{
		workDays: days, start: start, grace: int(row.LateGraceMinutes), halfDay: int(row.HalfDayMinutes),
		allowSelf: row.AllowSelfCheckin, updatedAt: row.UpdatedAt,
	}
}

var clockPattern = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)(:00)?$`)

// parseClock reads "HH:MM" (or "HH:MM:00") as minutes after midnight.
func parseClock(field, raw string) (int, error) {
	m := clockPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, invalid("%s must be a time of day as HH:MM", field)
	}
	h, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	return h*60 + mm, nil
}

// validatePolicy checks a policy as written: at least one working day, each
// an ISO weekday once; a start time; grace and half-day thresholds within
// the columns' bounds.
func validatePolicy(in PolicyInput) (policy, error) {
	if len(in.WorkDays) == 0 {
		return policy{}, invalid("choose at least one working day")
	}
	if len(in.WorkDays) > 7 {
		return policy{}, invalid("a week has at most 7 working days")
	}
	days := slices.Clone(in.WorkDays)
	slices.Sort(days)
	for i, d := range days {
		if d < 1 || d > 7 {
			return policy{}, invalid("working days are ISO weekdays, 1 (Monday) to 7 (Sunday)")
		}
		if i > 0 && days[i-1] == d {
			return policy{}, invalid("working day %d is given twice", d)
		}
	}
	start, err := parseClock("work_start_time", in.WorkStartTime)
	if err != nil {
		return policy{}, err
	}
	if in.LateGraceMinutes < 0 || in.LateGraceMinutes > 240 {
		return policy{}, invalid("late_grace_minutes must be between 0 and 240")
	}
	if in.HalfDayMinutes < 30 || in.HalfDayMinutes > 720 {
		return policy{}, invalid("half_day_minutes must be between 30 and 720")
	}
	return policy{workDays: days, start: start, grace: in.LateGraceMinutes, halfDay: in.HalfDayMinutes, allowSelf: in.AllowSelfCheckin}, nil
}

// GetPolicy is the institution's policy (the default until it sets one).
func (s *Service) GetPolicy(ctx context.Context, actor Actor) (*Policy, error) {
	if !hasModule(actor) {
		return nil, forbidden("staff attendance needs a staff attendance permission")
	}
	p, err := loadPolicy(scoped(ctx, actor), s.q, actor.InstitutionID)
	if err != nil {
		return nil, err
	}
	out := p.view()
	return &out, nil
}

// UpdatePolicy replaces the institution's policy (staff_attendance.manage).
// Days already marked keep what they were marked with.
func (s *Service) UpdatePolicy(ctx context.Context, actor Actor, in PolicyInput) (*Policy, error) {
	if !canManage(actor) {
		return nil, forbidden("the attendance policy needs the %s permission", rbac.StaffAttendanceManage)
	}
	next, err := validatePolicy(in)
	if err != nil {
		return nil, err
	}
	var out Policy
	err = s.write(ctx, actor, func(q *db.Queries) error {
		before, err := loadPolicy(ctx, q, actor.InstitutionID)
		if err != nil {
			return err
		}
		days := make([]int16, len(next.workDays))
		for i, d := range next.workDays {
			days[i] = int16(d)
		}
		row, err := q.UpsertStaffAttendancePolicy(ctx, db.UpsertStaffAttendancePolicyParams{
			InstitutionID:    actor.InstitutionID,
			WorkDays:         days,
			WorkStartTime:    pgtype.Time{Microseconds: int64(next.start) * int64(time.Minute/time.Microsecond), Valid: true},
			LateGraceMinutes: int32(next.grace),
			HalfDayMinutes:   int32(next.halfDay),
			AllowSelfCheckin: next.allowSelf,
			UpdatedByUserID:  pgtype.Int8{Int64: actor.UserID, Valid: actor.UserID > 0},
		})
		if err != nil {
			return fmt.Errorf("failed to save the attendance policy: %w", err)
		}
		saved := policyFromRow(row)
		out = saved.view()
		old := before.view()
		changes := audit.Changes{}.
			Set("work_days", old.WorkDays, out.WorkDays).
			Set("work_start_time", old.WorkStartTime, out.WorkStartTime).
			Set("late_grace_minutes", old.LateGraceMinutes, out.LateGraceMinutes).
			Set("half_day_minutes", old.HalfDayMinutes, out.HalfDayMinutes).
			Set("allow_self_checkin", old.AllowSelfCheckin, out.AllowSelfCheckin)
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.policy_updated",
			ResourceType:  "staff_attendance_policy",
			ResourceID:    audit.ID(actor.InstitutionID),
			ResourceLabel: "Staff attendance policy",
			Summary: fmt.Sprintf("Updated the staff attendance policy: work days %v from %s, %d minutes' grace, half day under %d minutes, self check-in %s",
				out.WorkDays, out.WorkStartTime, out.LateGraceMinutes, out.HalfDayMinutes, onOff(out.AllowSelfCheckin)),
			Changes: changes,
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// ── Leave types ────────────────────────────────────────────────────

// DefaultLeaveTypes are the codes every institution starts with (migration
// 00030 and SeedInstitutionDefaults give the same).
var DefaultLeaveTypes = []string{"casual", "sick", "earned", "duty", "unpaid"}

// SeedInstitutionDefaults gives a newly registered institution the standard
// leave types within tx (when it has none).
func (s *Service) SeedInstitutionDefaults(ctx context.Context, tx pgx.Tx, institutionID int32) error {
	if _, err := s.q.WithTx(tx).SeedDefaultStaffLeaveTypes(ctx, pgtype.Int4{Int32: institutionID, Valid: true}); err != nil {
		return fmt.Errorf("failed to seed staff leave types: %w", err)
	}
	return nil
}

// SeedDefaults gives every institution without leave types the standard
// ones (startup, across institutions: ctx must bypass row-level security).
func (s *Service) SeedDefaults(ctx context.Context) (int64, error) {
	n, err := s.q.SeedDefaultStaffLeaveTypes(ctx, pgtype.Int4{})
	if err != nil {
		return 0, fmt.Errorf("failed to seed staff leave types: %w", err)
	}
	return n, nil
}

var leaveCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// checkQuota refuses a quota outside 0..365 or finer than half a day.
func checkQuota(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 365 {
		return invalid("annual_quota must be between 0 and 365 days")
	}
	if math.Abs(math.Round(v*2)/2-v) > 1e-9 {
		return invalid("annual_quota must be in half days")
	}
	return nil
}

func leaveType(id int64, code, name string, quota float64, paid, reason bool, status string, created, updated pgtype.Timestamptz) LeaveType {
	return LeaveType{
		ID: id, Code: code, Name: name, AnnualQuota: quota, IsPaid: paid, RequiresReason: reason, Status: status,
		CreatedAt: formatTime(created), UpdatedAt: formatTime(updated),
	}
}

// ListLeaveTypes is the institution's leave types: the active ones, and with
// staff_attendance.manage and includeArchived the archived ones too.
func (s *Service) ListLeaveTypes(ctx context.Context, actor Actor, includeArchived bool) (*LeaveTypeList, error) {
	if !hasModule(actor) {
		return nil, forbidden("staff attendance needs a staff attendance permission")
	}
	rows, err := s.q.ListStaffLeaveTypes(scoped(ctx, actor), db.ListStaffLeaveTypesParams{
		InstitutionID: actor.InstitutionID, IncludeArchived: includeArchived && canManage(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list leave types: %w", err)
	}
	out := &LeaveTypeList{Items: make([]LeaveType, len(rows))}
	for i, r := range rows {
		out.Items[i] = leaveType(r.ID, r.Code, r.Name, r.AnnualQuota, r.IsPaid, r.RequiresReason, r.Status, r.CreatedAt, r.UpdatedAt)
	}
	return out, nil
}

// CreateLeaveType adds a leave type (staff_attendance.manage). A code is the
// institution's once: another with it is a conflict.
func (s *Service) CreateLeaveType(ctx context.Context, actor Actor, in LeaveTypeInput) (*LeaveType, error) {
	if !canManage(actor) {
		return nil, forbidden("leave types need the %s permission", rbac.StaffAttendanceManage)
	}
	code := strings.ToLower(strings.TrimSpace(in.Code))
	if !leaveCodePattern.MatchString(code) {
		return nil, invalid("code must be 2 to 32 lowercase letters, digits or underscores, starting with a letter")
	}
	name, err := cleanLine("name", in.Name, MaxLeaveTypeNameLen, true)
	if err != nil {
		return nil, err
	}
	if err := checkQuota(in.AnnualQuota); err != nil {
		return nil, err
	}
	var out LeaveType
	err = s.write(ctx, actor, func(q *db.Queries) error {
		r, err := q.CreateStaffLeaveType(ctx, db.CreateStaffLeaveTypeParams{
			InstitutionID: actor.InstitutionID, Code: code, Name: name, AnnualQuota: in.AnnualQuota,
			IsPaid: in.IsPaid, RequiresReason: in.RequiresReason,
		})
		if uniqueViolation(err, "uq_staff_leave_types_code") {
			return conflict("a leave type with code %q exists already", code)
		}
		if err != nil {
			return fmt.Errorf("failed to create the leave type: %w", err)
		}
		out = leaveType(r.ID, r.Code, r.Name, r.AnnualQuota, r.IsPaid, r.RequiresReason, r.Status, r.CreatedAt, r.UpdatedAt)
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.leave_type_saved",
			ResourceType:  "staff_leave_type",
			ResourceID:    audit.ID(r.ID),
			ResourceLabel: r.Name,
			Summary:       fmt.Sprintf("Created leave type %q (%s), %s days a year", r.Name, r.Code, quotaWords(r.AnnualQuota)),
			Metadata:      map[string]any{"created": true, "code": r.Code, "annual_quota": r.AnnualQuota, "is_paid": r.IsPaid, "requires_reason": r.RequiresReason},
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateLeaveType changes a leave type (staff_attendance.manage): its name,
// quota, pay, whether it needs a reason, and archiving or restoring it. Its
// code never changes; leave already applied for keeps it.
func (s *Service) UpdateLeaveType(ctx context.Context, actor Actor, id int64, in LeaveTypeInput) (*LeaveType, error) {
	if !canManage(actor) {
		return nil, forbidden("leave types need the %s permission", rbac.StaffAttendanceManage)
	}
	name, err := cleanLine("name", in.Name, MaxLeaveTypeNameLen, true)
	if err != nil {
		return nil, err
	}
	if err := checkQuota(in.AnnualQuota); err != nil {
		return nil, err
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = TypeActive
	}
	if status != TypeActive && status != TypeArchived {
		return nil, invalid("status must be active or archived")
	}
	var out LeaveType
	err = s.write(ctx, actor, func(q *db.Queries) error {
		old, err := q.GetStaffLeaveType(ctx, db.GetStaffLeaveTypeParams{ID: id, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the leave type: %w", err)
		}
		r, err := q.UpdateStaffLeaveType(ctx, db.UpdateStaffLeaveTypeParams{
			Name: name, AnnualQuota: in.AnnualQuota, IsPaid: in.IsPaid, RequiresReason: in.RequiresReason,
			Status: status, ID: id, InstitutionID: actor.InstitutionID,
		})
		if err != nil {
			return fmt.Errorf("failed to update the leave type: %w", err)
		}
		out = leaveType(r.ID, r.Code, r.Name, r.AnnualQuota, r.IsPaid, r.RequiresReason, r.Status, r.CreatedAt, r.UpdatedAt)
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.leave_type_saved",
			ResourceType:  "staff_leave_type",
			ResourceID:    audit.ID(r.ID),
			ResourceLabel: r.Name,
			Summary:       fmt.Sprintf("Updated leave type %q (%s): %s days a year, %s", r.Name, r.Code, quotaWords(r.AnnualQuota), r.Status),
			Changes: audit.Changes{}.
				Set("name", old.Name, r.Name).
				Set("annual_quota", old.AnnualQuota, r.AnnualQuota).
				Set("is_paid", old.IsPaid, r.IsPaid).
				Set("requires_reason", old.RequiresReason, r.RequiresReason).
				Set("status", old.Status, r.Status),
			Metadata: map[string]any{"created": false, "code": r.Code},
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// quotaWords is 12 as "12", 7.5 as "7.5" and 0 as "unlimited".
func quotaWords(v float64) string {
	if v == 0 {
		return "unlimited"
	}
	return trimFloat(v)
}

func trimFloat(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", v), "0"), ".")
}

package staffattendance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// ── Working days ───────────────────────────────────────────────────

// leaveDays counts the working days a leave takes under a policy, never
// trusting a client's count: a half day is 0.5 of one working day (with
// its session); a whole leave is every working day from start to end, at
// most MaxLeaveSpanDays calendar days, and at least one working day. It
// returns the days the register marks.
func leaveDays(p policy, start, end time.Time, halfDay bool, session string) (float64, []time.Time, error) {
	start, end = day(start), day(end)
	if end.Before(start) {
		return 0, nil, invalid("end_date must not be before start_date")
	}
	if halfDay {
		if !end.Equal(start) {
			return 0, nil, invalid("a half day starts and ends on the same date")
		}
		if session != SessionMorning && session != SessionAfternoon {
			return 0, nil, invalid("half_day_session must be morning or afternoon")
		}
		if !p.isWorkDay(start) {
			return 0, nil, invalid("%s is not a working day", formatDate(start))
		}
		return 0.5, []time.Time{start}, nil
	}
	if session != "" {
		return 0, nil, invalid("half_day_session is only given for a half day")
	}
	if span := int(end.Sub(start).Hours()/24) + 1; span > MaxLeaveSpanDays {
		return 0, nil, invalid("a leave spans at most %d calendar days", MaxLeaveSpanDays)
	}
	days := p.workingDays(start, end)
	if len(days) == 0 {
		return 0, nil, invalid("there are no working days from %s to %s", formatDate(start), formatDate(end))
	}
	return float64(len(days)), days, nil
}

// checkLeaveWindow refuses leave starting more than MaxLeavePastDays before
// today or ending more than MaxLeaveAheadDays after it, and leave spanning
// two calendar years (each year's allowance is counted on its own).
func checkLeaveWindow(today, start, end time.Time) error {
	if start.Before(today.AddDate(0, 0, -MaxLeavePastDays)) {
		return invalid("leave can be applied for at most %d days back", MaxLeavePastDays)
	}
	if end.After(today.AddDate(0, 0, MaxLeaveAheadDays)) {
		return invalid("leave can be applied for at most %d days ahead", MaxLeaveAheadDays)
	}
	if start.Year() != end.Year() {
		return invalid("a leave must not span two calendar years: apply for each year's days separately")
	}
	return nil
}

// leaveOverlaps reports whether a live leave clashes with a new one: any
// day in common, unless both are half days of the same date in different
// sessions.
func leaveOverlaps(existing db.ListOverlappingStaffLeaveRow, start, end time.Time, halfDay bool, session string) bool {
	es, ee := fromPgDate(existing.StartDate), fromPgDate(existing.EndDate)
	if es.After(end) || ee.Before(start) {
		return false
	}
	if halfDay && existing.IsHalfDay && es.Equal(start) && existing.HalfDaySession != session {
		return false
	}
	return true
}

// otherHalf is the approved half-day leave on day for the session other
// than session, if any: with it, the whole day is off.
func otherHalf(live []db.ListOverlappingStaffLeaveRow, day time.Time, session string) *db.ListOverlappingStaffLeaveRow {
	for i, l := range live {
		if l.Status == LeaveApproved && l.IsHalfDay && fromPgDate(l.StartDate).Equal(day) &&
			l.HalfDaySession != "" && l.HalfDaySession != session {
			return &live[i]
		}
	}
	return nil
}

func yearBounds(year int) (pgtype.Date, pgtype.Date) {
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	return pgDate(start), pgDate(start.AddDate(1, 0, 0))
}

// ── Items ──────────────────────────────────────────────────────────

func leaveItem(r db.GetStaffLeaveRequestRow) LeaveItem {
	return LeaveItem{
		ID: r.ID, StaffID: r.StaffID, StaffUserID: r.StaffUserID, StaffName: r.StaffName, EmployeeID: r.EmployeeID,
		Designation: r.Designation, DepartmentName: r.DepartmentName, LeaveTypeID: r.LeaveTypeID,
		LeaveTypeCode: r.LeaveTypeCode, LeaveTypeName: r.LeaveTypeName, IsPaid: r.IsPaid,
		StartDate: pgDateString(r.StartDate), EndDate: pgDateString(r.EndDate), IsHalfDay: r.IsHalfDay,
		HalfDaySession: r.HalfDaySession, DaysCount: r.DaysCount, Reason: r.Reason, Status: r.Status,
		ReviewedByUserID: positive(r.ReviewedByUserID), ReviewerName: r.ReviewerName,
		ReviewedAt: formatOptTime(r.ReviewedAt), ReviewNote: r.ReviewNote,
		CreatedAt: formatTime(r.CreatedAt), UpdatedAt: formatTime(r.UpdatedAt),
	}
}

// decorate sets what the actor may do with a leave now: decide it (a
// manager, its own only as the sole manager), cancel it (its applicant while
// pending, or before an approved one starts; a manager any time).
func decorate(it *LeaveItem, a Actor, soleManager bool, today time.Time) {
	it.IsOwn = it.StaffUserID == a.UserID
	it.CanDecide = it.Status == LeavePending && canManage(a) && (!it.IsOwn || soleManager)
	start, _ := time.Parse(time.DateOnly, it.StartDate)
	switch it.Status {
	case LeavePending:
		it.CanCancel = canManage(a) || (it.IsOwn && canSelf(a))
	case LeaveApproved:
		it.CanCancel = canManage(a) || (it.IsOwn && canSelf(a) && start.After(today))
	}
}

// soleManager reports whether the actor is the institution's only active
// leave manager (false for an actor who is not one).
func (s *Service) soleManager(ctx context.Context, q *db.Queries, a Actor) (bool, error) {
	if !canManage(a) {
		return false, nil
	}
	n, err := q.CountActiveStaffAttendanceManagers(ctx, a.InstitutionID)
	if err != nil {
		return false, fmt.Errorf("failed to count leave managers: %w", err)
	}
	return n <= 1, nil
}

func (s *Service) loadLeave(ctx context.Context, q *db.Queries, a Actor, id int64, today time.Time) (*LeaveItem, error) {
	r, err := q.GetStaffLeaveRequest(ctx, db.GetStaffLeaveRequestParams{ID: id, InstitutionID: a.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the leave request: %w", err)
	}
	sole, err := s.soleManager(ctx, q, a)
	if err != nil {
		return nil, err
	}
	it := leaveItem(r)
	decorate(&it, a, sole, today)
	return &it, nil
}

// ── Applying ───────────────────────────────────────────────────────

// ApplyLeave applies for leave as the member of staff the account is
// (staff_attendance.self). Its working days are counted from the policy;
// it may not overlap the applicant's pending or approved leave, nor take
// more than the leave type's annual allowance left (approved and pending
// leave of the year counted). The institution's leave managers are told.
func (s *Service) ApplyLeave(ctx context.Context, actor Actor, in LeaveInput) (*LeaveItem, error) {
	if !canSelf(actor) {
		return nil, forbidden("applying for leave needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(in.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	today := s.localToday(off)
	if in.LeaveTypeID <= 0 {
		return nil, invalid("leave_type_id is required")
	}
	start, err := parseDate("start_date", in.StartDate)
	if err != nil {
		return nil, err
	}
	end, err := parseDate("end_date", in.EndDate)
	if err != nil {
		return nil, err
	}
	if end.Before(start) {
		return nil, invalid("end_date must not be before start_date")
	}
	if err := checkLeaveWindow(today, start, end); err != nil {
		return nil, err
	}
	session := strings.TrimSpace(in.HalfDaySession)
	reason, err := cleanText("reason", in.Reason, MaxReasonLen, false)
	if err != nil {
		return nil, err
	}
	inst := actor.InstitutionID
	var id int64
	err = s.write(ctx, actor, func(q *db.Queries) error {
		me, err := requireOwnStaff(ctx, q, actor)
		if err != nil {
			return err
		}
		lt, err := q.GetStaffLeaveType(ctx, db.GetStaffLeaveTypeParams{ID: in.LeaveTypeID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return badRef("leave type %d not found", in.LeaveTypeID)
		}
		if err != nil {
			return fmt.Errorf("failed to load the leave type: %w", err)
		}
		if lt.Status != TypeActive {
			return badRef("%s is no longer offered", lt.Name)
		}
		if lt.RequiresReason && reason == "" {
			return invalid("%s needs a reason", lt.Name)
		}
		pol, err := loadPolicy(ctx, q, inst)
		if err != nil {
			return err
		}
		days, _, err := leaveDays(pol, start, end, in.IsHalfDay, session)
		if err != nil {
			return err
		}
		if err := q.LockStaffLeave(ctx, db.LockStaffLeaveParams{InstitutionID: inst, StaffID: me.ID}); err != nil {
			return fmt.Errorf("failed to lock your leave: %w", err)
		}
		live, err := q.ListOverlappingStaffLeave(ctx, db.ListOverlappingStaffLeaveParams{
			InstitutionID: inst, StaffID: me.ID, StartDate: pgDate(start), EndDate: pgDate(end),
		})
		if err != nil {
			return fmt.Errorf("failed to check your leave: %w", err)
		}
		for _, l := range live {
			if leaveOverlaps(l, start, end, in.IsHalfDay, session) {
				return conflict("it overlaps your %s leave from %s to %s", l.Status, pgDateString(l.StartDate), pgDateString(l.EndDate))
			}
		}
		if lt.AnnualQuota > 0 {
			ys, ye := yearBounds(start.Year())
			used, err := q.SumStaffLeaveDays(ctx, db.SumStaffLeaveDaysParams{
				InstitutionID: inst, StaffID: me.ID, LeaveTypeID: lt.ID, YearStart: ys, YearEnd: ye,
			})
			if err != nil {
				return fmt.Errorf("failed to check your allowance: %w", err)
			}
			if left := lt.AnnualQuota - used.ApprovedDays - used.PendingDays; days > left+1e-9 {
				return conflict("%s allows %s days in %d; %s are left after your approved and pending leave, and this takes %s",
					lt.Name, trimFloat(lt.AnnualQuota), start.Year(), trimFloat(max(left, 0)), trimFloat(days))
			}
		}
		if id, err = q.CreateStaffLeaveRequest(ctx, db.CreateStaffLeaveRequestParams{
			InstitutionID: inst, StaffID: me.ID, LeaveTypeID: lt.ID, StartDate: pgDate(start), EndDate: pgDate(end),
			IsHalfDay: in.IsHalfDay, HalfDaySession: session, DaysCount: days, Reason: reason,
		}); err != nil {
			return fmt.Errorf("failed to apply for leave: %w", err)
		}
		if err := logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.leave_requested",
			ResourceType:  "staff_leave_request",
			ResourceID:    audit.ID(id),
			ResourceLabel: fmt.Sprintf("%s: %s", me.FullName, lt.Name),
			Summary:       fmt.Sprintf("%s applied for %s from %s to %s (%s days)", me.FullName, lt.Name, formatDate(start), formatDate(end), trimFloat(days)),
			Metadata: map[string]any{
				"staff_id": me.ID, "leave_type": lt.Code, "start_date": formatDate(start), "end_date": formatDate(end),
				"is_half_day": in.IsHalfDay, "half_day_session": session, "days_count": days,
			},
		}); err != nil {
			return err
		}
		if s.onLeaveSubmitted == nil {
			return nil
		}
		managers, err := q.ListStaffAttendanceManagerUserIDs(ctx, db.ListStaffAttendanceManagerUserIDsParams{
			InstitutionID: inst, PageLimit: managerRecipientLimit,
		})
		if err != nil {
			return fmt.Errorf("failed to find leave managers: %w", err)
		}
		recipients := make([]int64, 0, len(managers))
		for _, m := range managers {
			if m != me.UserID {
				recipients = append(recipients, m)
			}
		}
		return s.onLeaveSubmitted(ctx, q, LeaveNotice{
			InstitutionID: inst, LeaveID: id, StaffUserID: me.UserID, StaffName: me.FullName, LeaveTypeName: lt.Name,
			StartDate: start, EndDate: end, IsHalfDay: in.IsHalfDay, HalfDaySession: session, DaysCount: days,
			Reason: reason, RecipientUserIDs: recipients, By: actor.UserID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.loadLeave(scoped(ctx, actor), s.q, actor, id, today)
}

// ── Reading ────────────────────────────────────────────────────────

// MyLeave is a page of the account's own leave, latest start first
// (staff_attendance.self). An account that is not staff has none.
func (s *Service) MyLeave(ctx context.Context, actor Actor, status, cursor string, limit int, offset *int) (*LeavePage, error) {
	if !canSelf(actor) {
		return nil, forbidden("your own leave needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	status = strings.TrimSpace(status)
	if status != "" && !oneOf(status, LeaveStatuses) {
		return nil, invalid("status must be one of %s", strings.Join(LeaveStatuses, ", "))
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, err
	}
	var afterStart time.Time
	if after != nil {
		if afterStart, err = time.Parse(time.DateOnly, after.Key); err != nil {
			return nil, invalid("invalid cursor")
		}
	}
	limit = clampLimit(limit)
	ctx = scoped(ctx, actor)
	out := &LeavePage{Items: []LeaveItem{}}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil || me == nil {
		return out, err
	}
	out.HasStaffProfile = true
	params := db.ListMyStaffLeaveRequestsPageParams{InstitutionID: actor.InstitutionID, StaffID: me.ID, PageLimit: int32(limit + 1)}
	if status != "" {
		params.Status = pgtype.Text{String: status, Valid: true}
	}
	if after != nil {
		params.AfterStart, params.AfterID = pgDate(afterStart), after.ID
	}
	rows, err := s.q.ListMyStaffLeaveRequestsPage(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list your leave: %w", err)
	}
	if out.SoleManager, err = s.soleManager(ctx, s.q, actor); err != nil {
		return nil, err
	}
	if len(rows) > limit {
		last := rows[limit-1]
		next := encodeCursor(pageCursor{Key: pgDateString(last.StartDate), ID: last.ID})
		out.NextCursor = &next
		rows = rows[:limit]
	}
	today := s.localToday(off)
	for _, r := range rows {
		it := leaveItem(db.GetStaffLeaveRequestRow(r))
		decorate(&it, actor, out.SoleManager, today)
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// Balances is the account's allowance of each leave type in a year (this
// year at the device's offset by default): its quota, what approved and
// pending leave of the year use, and what is left.
func (s *Service) Balances(ctx context.Context, actor Actor, year int, offset *int) (*BalancesResponse, error) {
	if !canSelf(actor) {
		return nil, forbidden("your leave balances need the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	if year == 0 {
		year = s.localToday(off).Year()
	}
	if year < 1970 || year > 9999 {
		return nil, invalid("year is out of range")
	}
	ctx = scoped(ctx, actor)
	out := &BalancesResponse{Year: year, Items: []LeaveBalance{}}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil || me == nil {
		return out, err
	}
	out.HasStaffProfile = true
	ys, ye := yearBounds(year)
	rows, err := s.q.ListStaffLeaveBalances(ctx, db.ListStaffLeaveBalancesParams{
		StaffID: me.ID, YearStart: ys, YearEnd: ye, InstitutionID: actor.InstitutionID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to read your leave balances: %w", err)
	}
	for _, r := range rows {
		b := LeaveBalance{
			LeaveTypeID: r.ID, Code: r.Code, Name: r.Name, AnnualQuota: r.AnnualQuota, Unlimited: r.AnnualQuota == 0,
			IsPaid: r.IsPaid, RequiresReason: r.RequiresReason, Status: r.Status, UsedDays: r.UsedDays, PendingDays: r.PendingDays,
		}
		if !b.Unlimited {
			left := max(r.AnnualQuota-r.UsedDays-r.PendingDays, 0)
			b.AvailableDays = &left
		}
		out.Items = append(out.Items, b)
	}
	return out, nil
}

// ListLeave is a page of the institution's leave requests, newest first
// (view, mark or manage), each saying whether the actor may decide or
// cancel it.
func (s *Service) ListLeave(ctx context.Context, actor Actor, f LeaveFilter, offset *int) (*LeavePage, error) {
	if !canBrowse(actor) {
		return nil, forbidden("leave requests need the %s permission", rbac.StaffAttendanceView)
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	params := db.ListStaffLeaveRequestsPageParams{InstitutionID: actor.InstitutionID}
	if status := strings.TrimSpace(f.Status); status != "" {
		if !oneOf(status, LeaveStatuses) {
			return nil, invalid("status must be one of %s", strings.Join(LeaveStatuses, ", "))
		}
		params.Status = pgtype.Text{String: status, Valid: true}
	}
	if f.StaffID != nil {
		params.StaffID = pgtype.Int8{Int64: *f.StaffID, Valid: true}
	}
	if f.DepartmentID != nil {
		params.DepartmentID = pgtype.Int4{Int32: *f.DepartmentID, Valid: true}
	}
	if strings.TrimSpace(f.From) != "" {
		from, err := parseDate("from", f.From)
		if err != nil {
			return nil, err
		}
		params.FromDate = pgDate(from)
	}
	if strings.TrimSpace(f.To) != "" {
		to, err := parseDate("to", f.To)
		if err != nil {
			return nil, err
		}
		params.ToDate = pgDate(to)
	}
	if params.FromDate.Valid && params.ToDate.Valid && params.ToDate.Time.Before(params.FromDate.Time) {
		return nil, invalid("to must not be before from")
	}
	if params.Search, err = likePattern(f.Search); err != nil {
		return nil, err
	}
	after, err := decodeCursor(f.Cursor)
	if err != nil {
		return nil, err
	}
	if after != nil {
		at, err := time.Parse(time.RFC3339Nano, after.Key)
		if err != nil {
			return nil, invalid("invalid cursor")
		}
		params.AfterCreated, params.AfterID = pgTime(at), after.ID
	}
	limit := clampLimit(f.Limit)
	params.PageLimit = int32(limit + 1)
	ctx = scoped(ctx, actor)
	rows, err := s.q.ListStaffLeaveRequestsPage(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list leave requests: %w", err)
	}
	out := &LeavePage{Items: []LeaveItem{}}
	if out.SoleManager, err = s.soleManager(ctx, s.q, actor); err != nil {
		return nil, err
	}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil {
		return nil, err
	}
	out.HasStaffProfile = me != nil
	if len(rows) > limit {
		last := rows[limit-1]
		next := encodeCursor(pageCursor{Key: formatTime(last.CreatedAt), ID: last.ID})
		out.NextCursor = &next
		rows = rows[:limit]
	}
	today := s.localToday(off)
	for _, r := range rows {
		it := leaveItem(db.GetStaffLeaveRequestRow(r))
		decorate(&it, actor, out.SoleManager, today)
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// GetLeave is one leave request: the account's own (staff_attendance.self),
// or anyone's with view, mark or manage. Anything else is not found.
func (s *Service) GetLeave(ctx context.Context, actor Actor, id int64, offset *int) (*LeaveItem, error) {
	if !hasModule(actor) {
		return nil, forbidden("staff attendance needs a staff attendance permission")
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	it, err := s.loadLeave(ctx, s.q, actor, id, s.localToday(off))
	if err != nil {
		return nil, err
	}
	if !canBrowse(actor) && !(it.IsOwn && canSelf(actor)) {
		return nil, ErrNotFound
	}
	return it, nil
}

// ── Deciding ───────────────────────────────────────────────────────

// DecideLeave approves or rejects a pending leave (staff_attendance.manage).
// A manager decides its own leave only while it is the institution's sole
// active leave manager. Approving re-checks the annual allowance and marks
// each working day of it on the register (on leave, or a half day) in the
// same transaction; the applicant is told either way.
func (s *Service) DecideLeave(ctx context.Context, actor Actor, id int64, approve bool, in DecisionInput) (*LeaveItem, error) {
	if !canManage(actor) {
		return nil, forbidden("deciding leave needs the %s permission", rbac.StaffAttendanceManage)
	}
	note, err := cleanText("note", in.Note, MaxRemarksLen, false)
	if err != nil {
		return nil, err
	}
	off, err := offsetMinutes(in.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	decision, action := LeaveRejected, "staff_attendance.leave_rejected"
	if approve {
		decision, action = LeaveApproved, "staff_attendance.leave_approved"
	}
	inst := actor.InstitutionID
	err = s.write(ctx, actor, func(q *db.Queries) error {
		req, err := q.GetStaffLeaveRequestForUpdate(ctx, db.GetStaffLeaveRequestForUpdateParams{ID: id, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the leave request: %w", err)
		}
		if req.Status != LeavePending {
			return badState("the leave request is %s already", req.Status)
		}
		member, err := q.GetStaffAttendanceMember(ctx, db.GetStaffAttendanceMemberParams{InstitutionID: inst, ID: req.StaffID})
		if err != nil {
			return fmt.Errorf("failed to load the applicant: %w", err)
		}
		if member.UserID == actor.UserID {
			managers, err := q.CountActiveStaffAttendanceManagers(ctx, inst)
			if err != nil {
				return fmt.Errorf("failed to count leave managers: %w", err)
			}
			if managers > 1 {
				return badState("your own leave is decided by another leave manager")
			}
		}
		if err := q.LockStaffLeave(ctx, db.LockStaffLeaveParams{InstitutionID: inst, StaffID: req.StaffID}); err != nil {
			return fmt.Errorf("failed to lock the applicant's leave: %w", err)
		}
		lt, err := q.GetStaffLeaveType(ctx, db.GetStaffLeaveTypeParams{ID: req.LeaveTypeID, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to load the leave type: %w", err)
		}
		start, end := fromPgDate(req.StartDate), fromPgDate(req.EndDate)
		var marked int64
		var live []db.ListOverlappingStaffLeaveRow
		if approve {
			if !employed(member.Status) {
				return badState("%s is %s", member.FullName, member.Status)
			}
			if lt.AnnualQuota > 0 {
				ys, ye := yearBounds(start.Year())
				used, err := q.SumStaffLeaveDays(ctx, db.SumStaffLeaveDaysParams{
					InstitutionID: inst, StaffID: req.StaffID, LeaveTypeID: lt.ID, YearStart: ys, YearEnd: ye, ExcludeID: req.ID,
				})
				if err != nil {
					return fmt.Errorf("failed to check the allowance: %w", err)
				}
				if used.ApprovedDays+req.DaysCount > lt.AnnualQuota+1e-9 {
					return conflict("approving it would take %s past %s's %s days in %d (%s approved already)",
						member.FullName, lt.Name, trimFloat(lt.AnnualQuota), start.Year(), trimFloat(used.ApprovedDays))
				}
			}
			live, err = q.ListOverlappingStaffLeave(ctx, db.ListOverlappingStaffLeaveParams{
				InstitutionID: inst, StaffID: req.StaffID, StartDate: req.StartDate, EndDate: req.EndDate, ExcludeID: req.ID,
			})
			if err != nil {
				return fmt.Errorf("failed to check overlapping leave: %w", err)
			}
			for _, l := range live {
				if l.Status == LeaveApproved && leaveOverlaps(l, start, end, req.IsHalfDay, req.HalfDaySession) {
					return conflict("it overlaps approved leave from %s to %s", pgDateString(l.StartDate), pgDateString(l.EndDate))
				}
			}
		}
		if _, err := q.DecideStaffLeaveRequest(ctx, db.DecideStaffLeaveRequestParams{
			Status: decision, ReviewedByUserID: actor.UserID, ReviewNote: note, ID: req.ID, InstitutionID: inst,
		}); errors.Is(err, pgx.ErrNoRows) {
			return badState("the leave request was decided meanwhile")
		} else if err != nil {
			return fmt.Errorf("failed to decide the leave request: %w", err)
		}
		if approve {
			pol, err := loadPolicy(ctx, q, inst)
			if err != nil {
				return err
			}
			days := pol.workingDays(start, end)
			status := StatusOnLeave
			if req.IsHalfDay {
				days, status = []time.Time{start}, StatusHalfDay
				// The other half of the day off as well: the whole day is
				if otherHalf(live, start, req.HalfDaySession) != nil {
					status = StatusOnLeave
				}
			}
			dates := make([]pgtype.Date, len(days))
			for i, d := range days {
				dates[i] = pgDate(d)
			}
			if marked, err = q.ApplyStaffLeaveToRegister(ctx, db.ApplyStaffLeaveToRegisterParams{
				InstitutionID: inst, StaffID: req.StaffID, Status: status, LeaveRequestID: req.ID,
				Remarks: audit.Truncate("Leave: "+lt.Name, MaxRemarksLen), MarkedByUserID: actor.UserID, Days: dates,
			}); err != nil {
				return fmt.Errorf("failed to mark the leave on the register: %w", err)
			}
		}
		if err := logTx(ctx, q, actor, audit.Event{
			Action:        action,
			ResourceType:  "staff_leave_request",
			ResourceID:    audit.ID(req.ID),
			ResourceLabel: fmt.Sprintf("%s: %s", member.FullName, lt.Name),
			Summary: fmt.Sprintf("%s %s's %s from %s to %s (%s days)", titleWord(decision), member.FullName, lt.Name,
				formatDate(start), formatDate(end), trimFloat(req.DaysCount)),
			Changes: audit.Changes{}.Set("status", LeavePending, decision),
			Metadata: map[string]any{
				"staff_id": req.StaffID, "note": note, "days_count": req.DaysCount, "register_days_marked": marked,
				"self_decision": member.UserID == actor.UserID,
			},
		}); err != nil {
			return err
		}
		if err := s.withdraw(ctx, q, inst, AlertRef{Kind: AlertLeaveSubmitted, ID: req.ID}); err != nil {
			return err
		}
		if s.onLeaveDecided == nil {
			return nil
		}
		return s.onLeaveDecided(ctx, q, LeaveDecisionNotice{
			InstitutionID: inst, LeaveID: req.ID, StaffUserID: member.UserID, LeaveTypeName: lt.Name,
			StartDate: start, EndDate: end, IsHalfDay: req.IsHalfDay, HalfDaySession: req.HalfDaySession,
			DaysCount: req.DaysCount, Decision: decision, Note: note, By: actor.UserID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.loadLeave(scoped(ctx, actor), s.q, actor, id, s.localToday(off))
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// CancelLeave cancels a pending or approved leave: its applicant
// (staff_attendance.self) while it is pending, or before an approved one
// starts; a leave manager any time. An approved leave's days come off the
// register, and the cover still to come for it is released, in the same
// transaction. Another account's leave is not found without
// staff_attendance.manage.
func (s *Service) CancelLeave(ctx context.Context, actor Actor, id int64, in CancelInput) (*LeaveItem, error) {
	if !canSelf(actor) && !canManage(actor) {
		return nil, forbidden("cancelling leave needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(in.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	today := s.localToday(off)
	inst := actor.InstitutionID
	err = s.write(ctx, actor, func(q *db.Queries) error {
		req, err := q.GetStaffLeaveRequestForUpdate(ctx, db.GetStaffLeaveRequestForUpdateParams{ID: id, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the leave request: %w", err)
		}
		member, err := q.GetStaffAttendanceMember(ctx, db.GetStaffAttendanceMemberParams{InstitutionID: inst, ID: req.StaffID})
		if err != nil {
			return fmt.Errorf("failed to load the applicant: %w", err)
		}
		own := member.UserID == actor.UserID
		if !own && !canManage(actor) {
			return ErrNotFound
		}
		start, end := fromPgDate(req.StartDate), fromPgDate(req.EndDate)
		switch req.Status {
		case LeavePending:
			if !canManage(actor) && !canSelf(actor) {
				return forbidden("cancelling leave needs the %s permission", rbac.StaffAttendanceSelf)
			}
		case LeaveApproved:
			if !canManage(actor) && !start.After(today) {
				return forbidden("approved leave that has started is cancelled by a leave manager")
			}
		default:
			return badState("the leave request is %s already", req.Status)
		}
		if err := q.LockStaffLeave(ctx, db.LockStaffLeaveParams{InstitutionID: inst, StaffID: req.StaffID}); err != nil {
			return fmt.Errorf("failed to lock the leave: %w", err)
		}
		if _, err := q.CancelStaffLeaveRequest(ctx, db.CancelStaffLeaveRequestParams{ID: req.ID, InstitutionID: inst}); err != nil {
			return fmt.Errorf("failed to cancel the leave request: %w", err)
		}
		var kept, removed, restored int64
		var released []int64
		if req.Status == LeaveApproved {
			if kept, err = q.DetachStaffLeaveCheckedInDays(ctx, db.DetachStaffLeaveCheckedInDaysParams{InstitutionID: inst, LeaveRequestID: req.ID}); err != nil {
				return fmt.Errorf("failed to keep checked-in days: %w", err)
			}
			if removed, err = q.RemoveStaffLeaveFromRegister(ctx, db.RemoveStaffLeaveFromRegisterParams{InstitutionID: inst, LeaveRequestID: req.ID}); err != nil {
				return fmt.Errorf("failed to take the leave off the register: %w", err)
			}
			if released, err = q.CancelStaffLeaveCoverages(ctx, db.CancelStaffLeaveCoveragesParams{
				Note: "Leave cancelled", InstitutionID: inst, LeaveRequestID: req.ID, FromDate: pgDate(today),
			}); err != nil {
				return fmt.Errorf("failed to release the leave's cover: %w", err)
			}
			// One half of a day off both halves of: the other half stands
			if req.IsHalfDay {
				live, err := q.ListOverlappingStaffLeave(ctx, db.ListOverlappingStaffLeaveParams{
					InstitutionID: inst, StaffID: req.StaffID, StartDate: req.StartDate, EndDate: req.EndDate, ExcludeID: req.ID,
				})
				if err != nil {
					return fmt.Errorf("failed to check the day's other leave: %w", err)
				}
				if other := otherHalf(live, start, req.HalfDaySession); other != nil {
					if restored, err = q.RestoreStaffHalfDayLeave(ctx, db.RestoreStaffHalfDayLeaveParams{
						MarkedByUserID: actor.UserID, InstitutionID: inst, LeaveRequestID: other.ID,
					}); err != nil {
						return fmt.Errorf("failed to restore the day's other half: %w", err)
					}
				}
			}
		}
		lt, err := q.GetStaffLeaveType(ctx, db.GetStaffLeaveTypeParams{ID: req.LeaveTypeID, InstitutionID: inst})
		if err != nil {
			return fmt.Errorf("failed to load the leave type: %w", err)
		}
		if err := logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.leave_cancelled",
			ResourceType:  "staff_leave_request",
			ResourceID:    audit.ID(req.ID),
			ResourceLabel: fmt.Sprintf("%s: %s", member.FullName, lt.Name),
			Summary:       fmt.Sprintf("Cancelled %s's %s %s from %s to %s", member.FullName, req.Status, lt.Name, formatDate(start), formatDate(end)),
			Changes:       audit.Changes{}.Set("status", req.Status, LeaveCancelled),
			Metadata: map[string]any{
				"staff_id": req.StaffID, "by_applicant": own, "register_days_removed": removed,
				"register_days_kept": kept, "register_days_restored": restored, "coverages_released": released,
			},
		}); err != nil {
			return err
		}
		alerts := []AlertRef{{Kind: AlertLeaveSubmitted, ID: req.ID}}
		for _, c := range released {
			alerts = append(alerts, AlertRef{Kind: AlertSubstituteAssigned, ID: c})
		}
		if err := s.withdraw(ctx, q, inst, alerts...); err != nil {
			return err
		}
		if own || s.onLeaveDecided == nil {
			return nil
		}
		return s.onLeaveDecided(ctx, q, LeaveDecisionNotice{
			InstitutionID: inst, LeaveID: req.ID, StaffUserID: member.UserID, LeaveTypeName: lt.Name,
			StartDate: start, EndDate: end, IsHalfDay: req.IsHalfDay, HalfDaySession: req.HalfDaySession,
			DaysCount: req.DaysCount, Decision: LeaveCancelled, By: actor.UserID,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.loadLeave(scoped(ctx, actor), s.q, actor, id, today)
}

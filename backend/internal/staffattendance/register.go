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

// ── The daily register ─────────────────────────────────────────────

// checkRegisterDate refuses a day too far ahead (more than one day past
// today in UTC, which no time zone has reached yet) or, without
// staff_attendance.manage, more than MaxRegisterPastDays back.
func (s *Service) checkRegisterDate(actor Actor, date time.Time) error {
	today := day(s.now().UTC())
	if date.After(today.AddDate(0, 0, 1)) {
		return invalid("attendance cannot be marked more than a day ahead")
	}
	if date.Before(today.AddDate(0, 0, -MaxRegisterPastDays)) && !canManage(actor) {
		return forbidden("marking attendance more than %d days back needs the %s permission", MaxRegisterPastDays, rbac.StaffAttendanceManage)
	}
	return nil
}

// Register is a page of one day's register (view, mark or manage): the
// institution's current staff, and anyone with a row that day, each with
// that day's row if any, by name. The first page carries the day's counts
// and the departments to filter by.
func (s *Service) Register(ctx context.Context, actor Actor, f RegisterFilter) (*RegisterPage, error) {
	if !canBrowse(actor) {
		return nil, forbidden("the staff register needs the %s permission", rbac.StaffAttendanceView)
	}
	off, err := offsetMinutes(f.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	date := s.localToday(off)
	if strings.TrimSpace(f.Date) != "" {
		if date, err = parseDate("date", f.Date); err != nil {
			return nil, err
		}
	}
	status := strings.TrimSpace(f.Status)
	if status != "" && status != StatusUnmarked && !oneOf(status, Statuses) {
		return nil, invalid("status must be unmarked or one of %s", strings.Join(Statuses, ", "))
	}
	if f.DepartmentID != nil && *f.DepartmentID <= 0 {
		return nil, invalid("department_id must be positive")
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	after, err := decodeCursor(f.Cursor)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	params := db.ListStaffRegisterPageParams{
		AttendanceDate: pgDate(date), InstitutionID: inst, Search: search, PageLimit: int32(limit + 1),
	}
	if f.DepartmentID != nil {
		params.DepartmentID = pgtype.Int4{Int32: *f.DepartmentID, Valid: true}
	}
	if status != "" {
		params.Status = pgtype.Text{String: status, Valid: true}
	}
	if after != nil {
		params.AfterName = pgtype.Text{String: after.Key, Valid: true}
		params.AfterID = after.ID
	}
	rows, err := s.q.ListStaffRegisterPage(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list the register: %w", err)
	}
	pol, err := loadPolicy(ctx, s.q, inst)
	if err != nil {
		return nil, err
	}
	out := &RegisterPage{
		Date: formatDate(date), IsWorkDay: pol.isWorkDay(date), Items: []RegisterRow{},
		CanMark: canMark(actor), CanOverride: canManage(actor),
	}
	if len(rows) > limit {
		last := rows[limit-1]
		next := encodeCursor(pageCursor{Key: last.FullName, ID: last.StaffID})
		out.NextCursor = &next
		rows = rows[:limit]
	}
	for _, r := range rows {
		row := RegisterRow{
			StaffRef:       staffRef(r.StaffID, r.UserID, r.FullName, r.EmployeeID, r.Designation, r.DepartmentID, r.DepartmentName, r.StaffStatus),
			RecordID:       positive(r.RecordID),
			AttendanceDay:  r.AttendanceStatus,
			CheckInAt:      formatOptTime(r.CheckInAt),
			CheckOutAt:     formatOptTime(r.CheckOutAt),
			Source:         r.Source,
			LeaveRequestID: positive(r.LeaveRequestID),
			Remarks:        r.Remarks,
			MarkedByName:   r.MarkedByName,
			UpdatedAt:      formatOptTime(r.RecordUpdatedAt),
			Locked:         r.Source == SourceLeaveApproval && !canManage(actor),
		}
		if r.WorkMinutes >= 0 {
			wm := r.WorkMinutes
			row.WorkMinutes = &wm
		}
		out.Items = append(out.Items, row)
	}
	if after == nil {
		cp := db.GetStaffRegisterCountsParams{AttendanceDate: pgDate(date), InstitutionID: inst, DepartmentID: params.DepartmentID}
		counts, err := s.q.GetStaffRegisterCounts(ctx, cp)
		if err != nil {
			return nil, fmt.Errorf("failed to count the register: %w", err)
		}
		c := registerCounts(counts)
		out.Counts = &c
		depts, err := s.q.ListStaffAttendanceDepartments(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list departments: %w", err)
		}
		out.Departments = make([]Department, len(depts))
		for i, d := range depts {
			out.Departments[i] = Department{ID: d.ID, Name: d.Name}
		}
	}
	return out, nil
}

// registerEntry is an entry as it will be stored.
type registerEntry struct {
	staffID     int64
	status      string
	checkIn     pgtype.Timestamptz
	checkOut    pgtype.Timestamptz
	workMinutes int32
	remarks     string
}

// parseInstant reads an optional RFC 3339 instant.
func parseInstant(field, raw string) (pgtype.Timestamptz, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pgtype.Timestamptz{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return pgtype.Timestamptz{}, invalid("%s must be an RFC 3339 time with its UTC offset", field)
	}
	return pgTime(stamp(t)), nil
}

// normalizeEntries checks a register save's entries: each member of staff
// once, a known status, times only for a day attended (a check-out after a
// check-in, both within a day of the date), a remark of one line.
func normalizeEntries(date time.Time, in []RegisterEntry) ([]registerEntry, error) {
	if len(in) == 0 {
		return nil, invalid("entries are required")
	}
	if len(in) > MaxBatchEntries {
		return nil, invalid("at most %d entries a save", MaxBatchEntries)
	}
	seen := make(map[int64]bool, len(in))
	out := make([]registerEntry, 0, len(in))
	// A time of the day, in any zone, falls between these
	earliest, latest := date.Add(-14*time.Hour), date.Add(24*time.Hour+14*time.Hour)
	for i, e := range in {
		n := i + 1
		if e.StaffID <= 0 {
			return nil, invalid("entry %d has an invalid staff_id", n)
		}
		if seen[e.StaffID] {
			return nil, invalid("staff %d is marked twice", e.StaffID)
		}
		seen[e.StaffID] = true
		status := strings.TrimSpace(e.Status)
		if !oneOf(status, Statuses) {
			return nil, invalid("entry %d: status must be one of %s", n, strings.Join(Statuses, ", "))
		}
		in, err := parseInstant(fmt.Sprintf("entry %d's check_in_at", n), e.CheckInAt)
		if err != nil {
			return nil, err
		}
		outAt, err := parseInstant(fmt.Sprintf("entry %d's check_out_at", n), e.CheckOutAt)
		if err != nil {
			return nil, err
		}
		if (in.Valid || outAt.Valid) && (status == StatusAbsent || status == StatusOnLeave || status == StatusHoliday) {
			return nil, invalid("entry %d: a day %s has no check-in or check-out times", n, strings.ReplaceAll(status, "_", " "))
		}
		if outAt.Valid && !in.Valid {
			return nil, invalid("entry %d: a check-out needs a check-in", n)
		}
		for _, t := range []pgtype.Timestamptz{in, outAt} {
			if t.Valid && (t.Time.Before(earliest) || t.Time.After(latest)) {
				return nil, invalid("entry %d: times must fall on %s", n, formatDate(date))
			}
		}
		minutes := int32(-1)
		if outAt.Valid {
			if outAt.Time.Before(in.Time) {
				return nil, invalid("entry %d: check-out must not be before check-in", n)
			}
			minutes = int32(outAt.Time.Sub(in.Time).Minutes())
		}
		remarks, err := cleanLine(fmt.Sprintf("entry %d's remarks", n), e.Remarks, MaxRemarksLen, false)
		if err != nil {
			return nil, err
		}
		out = append(out, registerEntry{
			staffID: e.StaffID, status: status, checkIn: in, checkOut: outAt, workMinutes: minutes, remarks: remarks,
		})
	}
	return out, nil
}

// SaveRegister marks one day for up to MaxBatchEntries staff (mark or
// manage), replacing each one's row for the day, in one transaction with
// one audit event. Staff who resigned or retired, or joined later, are not
// added to a day; a day an approved leave wrote is overridden only with
// staff_attendance.manage.
func (s *Service) SaveRegister(ctx context.Context, actor Actor, in RegisterBatch) (*RegisterSaveResult, error) {
	if !canMark(actor) {
		return nil, forbidden("marking the staff register needs the %s permission", rbac.StaffAttendanceMark)
	}
	date, err := parseDate("date", in.Date)
	if err != nil {
		return nil, err
	}
	if err := s.checkRegisterDate(actor, date); err != nil {
		return nil, err
	}
	entries, err := normalizeEntries(date, in.Entries)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(entries))
	for i, e := range entries {
		ids[i] = e.staffID
	}
	inst := actor.InstitutionID
	result := &RegisterSaveResult{Date: formatDate(date), Counts: map[string]int{}}
	err = s.write(ctx, actor, func(q *db.Queries) error {
		members, err := q.ListStaffAttendanceMembersByIDs(ctx, db.ListStaffAttendanceMembersByIDsParams{InstitutionID: inst, Ids: ids})
		if err != nil {
			return fmt.Errorf("failed to load staff: %w", err)
		}
		byID := make(map[int64]db.ListStaffAttendanceMembersByIDsRow, len(members))
		for _, m := range members {
			byID[m.ID] = m
		}
		existing, err := q.GetStaffDayRecordsForUpdate(ctx, db.GetStaffDayRecordsForUpdateParams{
			InstitutionID: inst, AttendanceDate: pgDate(date), StaffIds: ids,
		})
		if err != nil {
			return fmt.Errorf("failed to load the day's register: %w", err)
		}
		had := make(map[int64]db.GetStaffDayRecordsForUpdateRow, len(existing))
		for _, r := range existing {
			had[r.StaffID] = r
		}
		params := db.UpsertStaffRegisterBatchParams{InstitutionID: inst, AttendanceDate: pgDate(date), MarkedByUserID: actor.UserID}
		for _, e := range entries {
			m, ok := byID[e.staffID]
			if !ok {
				return badRef("staff %d not found", e.staffID)
			}
			prior, marked := had[e.staffID]
			if !marked {
				if !employed(m.Status) {
					return badState("%s is %s and is no longer marked", m.FullName, m.Status)
				}
				if m.JoiningDate.Valid && fromPgDate(m.JoiningDate).After(date) {
					return badState("%s joined on %s", m.FullName, pgDateString(m.JoiningDate))
				}
			}
			if marked && prior.Source == SourceLeaveApproval && !canManage(actor) {
				return forbidden("%s is on approved leave that day; only a leave manager can override it", m.FullName)
			}
			params.StaffIds = append(params.StaffIds, e.staffID)
			params.Statuses = append(params.Statuses, e.status)
			params.CheckIns = append(params.CheckIns, e.checkIn)
			params.CheckOuts = append(params.CheckOuts, e.checkOut)
			params.WorkMinutes = append(params.WorkMinutes, e.workMinutes)
			params.Remarks = append(params.Remarks, e.remarks)
			result.Counts[e.status]++
		}
		saved, err := q.UpsertStaffRegisterBatch(ctx, params)
		if err != nil {
			return fmt.Errorf("failed to save the register: %w", err)
		}
		result.Saved = len(saved)
		breakdown := make(map[string]any, len(result.Counts))
		for k, v := range result.Counts {
			breakdown[k] = v
		}
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.register_saved",
			ResourceType:  "staff_attendance_register",
			ResourceID:    formatDate(date),
			ResourceLabel: "Staff register " + formatDate(date),
			Summary:       fmt.Sprintf("Marked the staff register of %s for %d staff", formatDate(date), len(saved)),
			Metadata:      map[string]any{"date": formatDate(date), "count": len(saved), "statuses": breakdown, "staff_ids": ids},
		})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ── The account's own ──────────────────────────────────────────────

func dayRecord(r db.ListStaffAttendanceHistoryRow) DayRecord {
	out := DayRecord{
		ID: r.ID, Date: pgDateString(r.AttendanceDate), Status: r.Status, CheckInAt: formatOptTime(r.CheckInAt),
		CheckOutAt: formatOptTime(r.CheckOutAt), WorkMinutes: optInt4(r.WorkMinutes), Source: r.Source,
		LeaveRequestID: optInt8(r.LeaveRequestID), Remarks: r.Remarks, MarkedByName: r.MarkedByName,
		UpdatedAt: formatTime(r.UpdatedAt),
	}
	return out
}

// loadDay is one member of staff's day as their log shows it (nil for none).
func loadDay(ctx context.Context, q *db.Queries, inst int32, staffID int64, date time.Time) (*DayRecord, error) {
	rows, err := q.ListStaffAttendanceHistory(ctx, db.ListStaffAttendanceHistoryParams{
		InstitutionID: inst, StaffID: staffID, FromDate: pgDate(date), ToDate: pgDate(date),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load the day: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	rec := dayRecord(rows[0])
	return &rec, nil
}

// parseMonth reads YYYY-MM as its first day.
func parseMonth(raw string) (time.Time, error) {
	t, err := time.Parse("2006-01", strings.TrimSpace(raw))
	if err != nil || t.Year() < 1970 || t.Year() > 9999 {
		return time.Time{}, invalid("month must be YYYY-MM")
	}
	return t, nil
}

// checkInState says whether a day's row (nil for none) takes a check-in,
// and why not.
func checkInState(rec *DayRecord) (ok bool, blocked string) {
	switch {
	case rec == nil:
		return true, ""
	case rec.CheckInAt != nil:
		return false, "You have already checked in today."
	case rec.Status == StatusOnLeave:
		return false, "You are on leave today."
	case rec.Status == StatusHoliday:
		return false, "Today is marked as a holiday."
	}
	return true, ""
}

// Self is the account's own attendance (staff_attendance.self): today's
// day, whether it may check in or out, and a month of its log (month as
// YYYY-MM, this month by default). An account that is not a member of
// staff gets has_staff_profile false and nothing else.
func (s *Service) Self(ctx context.Context, actor Actor, month string, offset *int) (*SelfView, error) {
	if !canSelf(actor) {
		return nil, forbidden("your own staff attendance needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	today := s.localToday(off)
	start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if strings.TrimSpace(month) != "" {
		if start, err = parseMonth(month); err != nil {
			return nil, err
		}
	}
	end := start.AddDate(0, 1, -1)
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	pol, err := loadPolicy(ctx, s.q, inst)
	if err != nil {
		return nil, err
	}
	out := &SelfView{Policy: pol.view(), Today: formatDate(today), Month: start.Format("2006-01"), Days: []DayRecord{}}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil {
		return nil, err
	}
	if me == nil {
		out.CheckInBlocked = "Your account has no staff profile here."
		return out, nil
	}
	out.HasStaffProfile = true
	out.Staff = ownStaffRef(me)
	rows, err := s.q.ListStaffAttendanceHistory(ctx, db.ListStaffAttendanceHistoryParams{
		InstitutionID: inst, StaffID: me.ID, FromDate: pgDate(start), ToDate: pgDate(end),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load your attendance: %w", err)
	}
	marked := make(map[string]bool, len(rows))
	for _, r := range rows {
		rec := dayRecord(r)
		out.Days = append(out.Days, rec)
		marked[rec.Date] = true
		switch rec.Status {
		case StatusPresent:
			out.MonthSummary.Present++
		case StatusLate:
			out.MonthSummary.Late++
		case StatusAbsent:
			out.MonthSummary.Absent++
		case StatusHalfDay:
			out.MonthSummary.HalfDay++
		case StatusOnLeave:
			out.MonthSummary.OnLeave++
		case StatusHoliday:
			out.MonthSummary.Holiday++
		case StatusOnDuty:
			out.MonthSummary.OnDuty++
		}
		if rec.WorkMinutes != nil {
			out.MonthSummary.WorkMinutes += int(*rec.WorkMinutes)
		}
		if rec.Date == out.Today {
			copied := rec
			out.TodayRecord = &copied
		}
	}
	// Working days count up to today, from the day they joined
	from, to := start, end
	if me.JoiningDate.Valid && fromPgDate(me.JoiningDate).After(from) {
		from = fromPgDate(me.JoiningDate)
	}
	if to.After(today) {
		to = today
	}
	if !from.After(to) {
		for _, d := range pol.workingDays(from, to) {
			out.MonthSummary.WorkingDays++
			if !marked[formatDate(d)] {
				out.MonthSummary.Unmarked++
			}
		}
	}
	// A month other than today's: today's row is read on its own
	if out.TodayRecord == nil && (today.Before(start) || today.After(end)) {
		if out.TodayRecord, err = loadDay(ctx, s.q, inst, me.ID, today); err != nil {
			return nil, err
		}
	}
	// The check-in checking out would close: today's, or yesterday's still
	// open (a shift past midnight), as CheckOut looks for it
	switch {
	case out.TodayRecord != nil && out.TodayRecord.CheckInAt != nil && out.TodayRecord.CheckOutAt == nil:
		out.OpenCheckIn = out.TodayRecord
	case out.TodayRecord == nil || out.TodayRecord.CheckInAt == nil:
		yest, err := loadDay(ctx, s.q, inst, me.ID, today.AddDate(0, 0, -1))
		if err != nil {
			return nil, err
		}
		if yest != nil && yest.CheckInAt != nil && yest.CheckOutAt == nil {
			out.OpenCheckIn = yest
		}
	}
	overnight := out.OpenCheckIn != nil && out.OpenCheckIn.Date != out.Today
	ok, blocked := checkInState(out.TodayRecord)
	switch {
	case !pol.allowSelf:
		out.CheckInBlocked = "Self check-in is turned off for this institution."
	case !employed(me.Status):
		out.CheckInBlocked = fmt.Sprintf("Your staff profile is %s.", me.Status)
	case overnight:
		out.CheckInBlocked = "Check out from yesterday before checking in today."
	case !ok:
		out.CheckInBlocked = blocked
	default:
		out.CanCheckIn = true
	}
	out.CanCheckOut = pol.allowSelf && employed(me.Status) && out.OpenCheckIn != nil
	return out, nil
}

// requireSelfCheckin refuses a check-in or check-out while the institution's
// policy does not allow them.
func requireSelfCheckin(pol policy) error {
	if !pol.allowSelf {
		return forbidden("self check-in is turned off for this institution")
	}
	return nil
}

// CheckIn records the account's arrival today, as the member of staff it
// is, when the policy allows self check-in: present, or late past the start
// time and its grace on a working day. A day already marked absent takes the
// check-in; one on leave or a holiday, or checked into already, does not.
func (s *Service) CheckIn(ctx context.Context, actor Actor, in CheckInput) (*CheckResult, error) {
	if !canSelf(actor) {
		return nil, forbidden("checking in needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(in.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	inst := actor.InstitutionID
	var result CheckResult
	err = s.write(ctx, actor, func(q *db.Queries) error {
		pol, err := loadPolicy(ctx, q, inst)
		if err != nil {
			return err
		}
		if err := requireSelfCheckin(pol); err != nil {
			return err
		}
		me, err := requireOwnStaff(ctx, q, actor)
		if err != nil {
			return err
		}
		now := stamp(s.now())
		today := day(now.In(zone(off)))
		late := pol.isWorkDay(today) && pol.isLate(now, off)
		status := StatusPresent
		if late {
			status = StatusLate
		}
		// A shift of yesterday still open is closed first: two open
		// check-ins would overlap, and checking out could close only one
		prev := today.AddDate(0, 0, -1)
		switch open, err := q.GetStaffAttendanceDayForUpdate(ctx, db.GetStaffAttendanceDayForUpdateParams{
			InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(prev),
		}); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("failed to load yesterday's attendance: %w", err)
		case open.CheckInAt.Valid && !open.CheckOutAt.Valid:
			return conflict("check out from %s before checking in today", formatDate(prev))
		}
		rec, err := q.GetStaffAttendanceDayForUpdate(ctx, db.GetStaffAttendanceDayForUpdateParams{
			InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(today),
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if _, err := q.InsertStaffCheckIn(ctx, db.InsertStaffCheckInParams{
				InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(today), Status: status,
				CheckInAt: pgTime(now), MarkedByUserID: actor.UserID,
			}); errors.Is(err, pgx.ErrNoRows) {
				// another check-in of the same day won the race
				return conflict("you have already checked in today")
			} else if err != nil {
				return fmt.Errorf("failed to check in: %w", err)
			}
		case err != nil:
			return fmt.Errorf("failed to load today's attendance: %w", err)
		default:
			switch {
			case rec.CheckInAt.Valid:
				return conflict("you have already checked in today")
			case rec.Status == StatusOnLeave:
				return conflict("you are on leave today")
			case rec.Status == StatusHoliday:
				return conflict("today is marked as a holiday")
			case rec.Status == StatusHalfDay || rec.Status == StatusOnDuty:
				// a half day's leave, or duty, stays what it is
				status = rec.Status
			}
			if err := q.SetStaffCheckIn(ctx, db.SetStaffCheckInParams{
				Status: status, CheckInAt: pgTime(now), MarkedByUserID: actor.UserID, ID: rec.ID, InstitutionID: inst,
			}); err != nil {
				return fmt.Errorf("failed to check in: %w", err)
			}
		}
		result.Late = status == StatusLate
		result.Message = "Checked in."
		if result.Late {
			result.Message = fmt.Sprintf("Checked in late (after %s and %d minutes' grace).", pol.view().WorkStartTime, pol.grace)
		}
		rec2, err := loadDay(ctx, q, inst, me.ID, today)
		if err != nil {
			return err
		}
		if rec2 != nil {
			result.Record = *rec2
		}
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.checked_in",
			ResourceType:  "staff_attendance_record",
			ResourceID:    audit.ID(result.Record.ID),
			ResourceLabel: me.FullName + " " + formatDate(today),
			Summary:       fmt.Sprintf("%s checked in on %s (%s)", me.FullName, formatDate(today), strings.ReplaceAll(status, "_", " ")),
			Metadata:      map[string]any{"date": formatDate(today), "status": status, "utc_offset_minutes": off, "staff_id": me.ID},
		})
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// CheckOut records the account's departure, as the member of staff it is,
// when the policy allows self check-in: from today's check-in, or a
// check-in of yesterday still open (a shift past midnight). Its minutes
// worked are counted; fewer than the policy's half day make a day present or
// late a half day (the result says so).
func (s *Service) CheckOut(ctx context.Context, actor Actor, in CheckInput) (*CheckResult, error) {
	if !canSelf(actor) {
		return nil, forbidden("checking out needs the %s permission", rbac.StaffAttendanceSelf)
	}
	off, err := offsetMinutes(in.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	inst := actor.InstitutionID
	var result CheckResult
	err = s.write(ctx, actor, func(q *db.Queries) error {
		pol, err := loadPolicy(ctx, q, inst)
		if err != nil {
			return err
		}
		if err := requireSelfCheckin(pol); err != nil {
			return err
		}
		me, err := requireOwnStaff(ctx, q, actor)
		if err != nil {
			return err
		}
		now := stamp(s.now())
		today := day(now.In(zone(off)))
		var rec *db.GetStaffAttendanceDayForUpdateRow
		var checkedOut bool
		for _, d := range []time.Time{today, today.AddDate(0, 0, -1)} {
			r, err := q.GetStaffAttendanceDayForUpdate(ctx, db.GetStaffAttendanceDayForUpdateParams{
				InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(d),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to load your attendance: %w", err)
			}
			if r.CheckInAt.Valid && !r.CheckOutAt.Valid {
				rec = &r
				break
			}
			if d.Equal(today) && r.CheckOutAt.Valid {
				checkedOut = true
			}
		}
		if rec == nil {
			if checkedOut {
				return conflict("you have already checked out today")
			}
			return badState("you have not checked in today")
		}
		out := now
		if out.Before(rec.CheckInAt.Time) {
			out = stamp(rec.CheckInAt.Time)
		}
		minutes := int32(out.Sub(rec.CheckInAt.Time).Minutes())
		status := rec.Status
		if int(minutes) < pol.halfDay && (status == StatusPresent || status == StatusLate) {
			status = StatusHalfDay
			result.MarkedHalfDay = true
		}
		if err := q.SetStaffCheckOut(ctx, db.SetStaffCheckOutParams{
			Status: status, CheckOutAt: pgTime(out), WorkMinutes: minutes, ID: rec.ID, InstitutionID: inst,
		}); err != nil {
			return fmt.Errorf("failed to check out: %w", err)
		}
		date := fromPgDate(rec.AttendanceDate)
		result.Message = fmt.Sprintf("Checked out after %s.", hoursMinutes(int(minutes)))
		if result.MarkedHalfDay {
			result.Message = fmt.Sprintf("Checked out after %s, under the %s a full day needs: the day is marked a half day.",
				hoursMinutes(int(minutes)), hoursMinutes(pol.halfDay))
		}
		rec2, err := loadDay(ctx, q, inst, me.ID, date)
		if err != nil {
			return err
		}
		if rec2 != nil {
			result.Record = *rec2
		}
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.checked_out",
			ResourceType:  "staff_attendance_record",
			ResourceID:    audit.ID(rec.ID),
			ResourceLabel: me.FullName + " " + formatDate(date),
			Summary:       fmt.Sprintf("%s checked out on %s after %s", me.FullName, formatDate(date), hoursMinutes(int(minutes))),
			Changes:       audit.Changes{}.Set("status", rec.Status, status),
			Metadata: map[string]any{
				"date": formatDate(date), "work_minutes": minutes, "marked_half_day": result.MarkedHalfDay,
				"utc_offset_minutes": off, "staff_id": me.ID,
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// hoursMinutes is 275 as "4h 35m".
func hoursMinutes(m int) string {
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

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

// coverageDayLimit is ListStaffCoverageDay's LIMIT: a day listing this many
// periods may have more.
const coverageDayLimit = 2000

// matchWords names a candidate's match rank.
func matchWords(rank int32) string {
	switch rank {
	case 2:
		return "subject"
	case 1:
		return "department"
	}
	return "none"
}

// away reports whether a day's status or approved leave keeps a teacher
// from (some of) their classes.
//
// The day's register row, where there is one, decides: approved leave the
// register overrides (marked present again, say) does not count.
func away(status string, leaveID int64) bool {
	if status != "" {
		return status == StatusAbsent || status == StatusOnLeave || status == StatusHalfDay
	}
	return leaveID > 0
}

// checkCoverageDate refuses cover planned more than MaxCoverageAheadDays
// ahead, or (without staff_attendance.manage) recorded more than
// MaxRegisterPastDays back.
func (s *Service) checkCoverageDate(actor Actor, date time.Time) error {
	today := day(s.now().UTC())
	if date.After(today.AddDate(0, 0, MaxCoverageAheadDays)) {
		return invalid("cover can be planned at most %d days ahead", MaxCoverageAheadDays)
	}
	if date.Before(today.AddDate(0, 0, -MaxRegisterPastDays)) && !canManage(actor) {
		return forbidden("cover more than %d days back needs the %s permission", MaxRegisterPastDays, rbac.StaffAttendanceManage)
	}
	return nil
}

// CoverageDay is one day's class periods of the current term whose teacher
// is away (absent, on leave, or on a half day's leave), or that have cover,
// each with its cover (view, mark or manage). An omitted date is the
// device's today (offset, minutes east of UTC).
func (s *Service) CoverageDay(ctx context.Context, actor Actor, date string, offset *int) (*CoverageDay, error) {
	if !canBrowse(actor) {
		return nil, forbidden("substitute cover needs the %s permission", rbac.StaffAttendanceView)
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	on := s.localToday(off)
	if strings.TrimSpace(date) != "" {
		if on, err = parseDate("date", date); err != nil {
			return nil, err
		}
	}
	rows, err := s.q.ListStaffCoverageDay(scoped(ctx, actor), db.ListStaffCoverageDayParams{
		CoverageDate: pgDate(on), InstitutionID: actor.InstitutionID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list the day's cover: %w", err)
	}
	out := &CoverageDay{
		Date: formatDate(on), Items: make([]CoveragePeriod, 0, len(rows)), Truncated: len(rows) >= coverageDayLimit,
		CanAssign: canMark(actor),
	}
	for _, r := range rows {
		p := CoveragePeriod{
			SlotID: r.SlotID, PeriodID: r.PeriodID, PeriodName: r.PeriodName, PeriodNumber: r.PeriodNumber,
			StartTime: clockTime(r.StartTime), EndTime: clockTime(r.EndTime), SectionID: r.SectionID,
			SectionName: r.SectionName, CourseID: r.CourseID, CourseName: r.CourseName, CourseCode: r.CourseCode,
			RoomNumber: r.RoomNumber, TeacherUserID: r.TeacherUserID, TeacherName: r.TeacherName,
			AbsentStaffID: r.AbsentStaffID, DayStatus: r.DayStatus, LeaveRequestID: positive(r.LeaveRequestID),
			LeaveSession: r.LeaveSession,
		}
		if r.CoverageID > 0 {
			p.Coverage = &CoverageRef{
				ID: r.CoverageID, SubstituteStaffID: r.SubstituteStaffID, SubstituteName: r.SubstituteName,
				Status: r.CoverageStatus, Note: r.CoverageNote, UpdatedAt: formatTime(r.CoverageUpdatedAt),
			}
		}
		if p.Coverage == nil || p.Coverage.Status == CoverageCancelled {
			out.Uncovered++
		} else {
			out.Covered++
		}
		out.Items = append(out.Items, p)
	}
	return out, nil
}

// coverageSlot loads a class period cover may be given for on a date: of
// the current term, not a break, and on that date's weekday.
func coverageSlot(ctx context.Context, q *db.Queries, inst int32, slotID int64, on time.Time) (*db.GetStaffCoverageSlotRow, error) {
	if slotID <= 0 {
		return nil, invalid("timetable_slot_id is required")
	}
	slot, err := q.GetStaffCoverageSlot(ctx, db.GetStaffCoverageSlotParams{ID: slotID, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, badRef("class period %d not found", slotID)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load the class period: %w", err)
	}
	switch {
	case !slot.IsCurrent:
		return nil, badRef("the class period is not of the current term")
	case slot.IsBreak:
		return nil, badRef("%s is a break", slot.PeriodName)
	case int(slot.DayOfWeek) != isoWeekday(on):
		return nil, invalid("the class period is not on %s's weekday", formatDate(on))
	}
	return &slot, nil
}

// monthBounds are the first day of t's month and of the next.
func monthBounds(t time.Time) (pgtype.Date, pgtype.Date) {
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return pgDate(start), pgDate(start.AddDate(0, 1, 0))
}

// Candidates are the colleagues free to take a class period on a date
// (mark or manage): active teaching staff of the current term who neither
// teach then, are away that day, nor cover another class then; those who
// teach the subject first, then the course's department, then the fewest
// cover duties this month.
func (s *Service) Candidates(ctx context.Context, actor Actor, date string, slotID int64) (*CandidateList, error) {
	if !canMark(actor) {
		return nil, forbidden("assigning cover needs the %s permission", rbac.StaffAttendanceMark)
	}
	on, err := parseDate("date", date)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	slot, err := coverageSlot(ctx, s.q, inst, slotID, on)
	if err != nil {
		return nil, err
	}
	ms, me := monthBounds(on)
	rows, err := s.q.ListStaffSubstituteCandidates(ctx, db.ListStaffSubstituteCandidatesParams{
		CourseID: slot.CourseID, InstitutionID: inst, ExcludeStaffID: slot.TeacherStaffID, PageLimit: candidateLimit,
		DayOfWeek: slot.DayOfWeek, PeriodID: slot.PeriodID, OnDate: pgDate(on), MonthStart: ms, MonthEnd: me,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list substitutes: %w", err)
	}
	out := &CandidateList{Items: make([]Candidate, len(rows))}
	for i, r := range rows {
		out.Items[i] = Candidate{
			StaffID: r.StaffID, UserID: r.UserID, FullName: r.FullName, EmployeeID: r.EmployeeID,
			Designation: r.Designation, DepartmentName: r.DepartmentName, Match: matchWords(r.MatchRank),
			MonthDuties: r.MonthDuties, PeriodsThatDay: r.PeriodsThatDay,
		}
	}
	return out, nil
}

func coverageItem(r db.GetStaffCoverageRow) CoverageItem {
	return CoverageItem{
		ID: r.ID, CoverageDate: pgDateString(r.CoverageDate), Status: r.Status, Note: r.Note,
		TimetableSlotID: r.TimetableSlotID, PeriodID: r.PeriodID, PeriodName: r.PeriodName, PeriodNumber: r.PeriodNumber,
		StartTime: clockTime(r.StartTime), EndTime: clockTime(r.EndTime), SectionID: r.SectionID,
		SectionName: r.SectionName, CourseID: r.CourseID, CourseName: r.CourseName, RoomNumber: r.RoomNumber,
		AbsentStaffID: r.AbsentStaffID, AbsentName: r.AbsentName, SubstituteStaffID: r.SubstituteStaffID,
		SubstituteName: r.SubstituteName, LeaveRequestID: positive(r.LeaveRequestID), AssignedByName: r.AssignedByName,
		CreatedAt: formatTime(r.CreatedAt), UpdatedAt: formatTime(r.UpdatedAt),
	}
}

func (s *Service) loadCoverage(ctx context.Context, q *db.Queries, inst int32, id int64) (*CoverageItem, *db.GetStaffCoverageRow, error) {
	r, err := q.GetStaffCoverage(ctx, db.GetStaffCoverageParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load the cover: %w", err)
	}
	it := coverageItem(r)
	return &it, &r, nil
}

// AssignSubstitute gives a class period of a day to a colleague (mark or
// manage), or gives its cover anew. Its teacher must be away that day
// (absent, on leave or on a half day's leave) unless the actor has
// staff_attendance.manage; the substitute must be working (not resigned,
// retired or on leave), not teach then, not be away that day, nor cover
// another class then, all checked again in the transaction, and the
// database's one-class-a-period constraint settles a race. The substitute is
// told.
func (s *Service) AssignSubstitute(ctx context.Context, actor Actor, in CoverageInput) (*CoverageItem, error) {
	if !canMark(actor) {
		return nil, forbidden("assigning cover needs the %s permission", rbac.StaffAttendanceMark)
	}
	on, err := parseDate("coverage_date", in.CoverageDate)
	if err != nil {
		return nil, err
	}
	if err := s.checkCoverageDate(actor, on); err != nil {
		return nil, err
	}
	if in.SubstituteStaffID <= 0 {
		return nil, invalid("substitute_staff_id is required")
	}
	note, err := cleanLine("note", in.Note, MaxRemarksLen, false)
	if err != nil {
		return nil, err
	}
	inst := actor.InstitutionID
	var id int64
	err = s.write(ctx, actor, func(q *db.Queries) error {
		slot, err := coverageSlot(ctx, q, inst, in.TimetableSlotID, on)
		if err != nil {
			return err
		}
		if slot.TeacherStaffID == 0 {
			return badRef("%s has no staff profile to cover for", slot.TeacherName)
		}
		absence, err := q.GetStaffDayAbsence(ctx, db.GetStaffDayAbsenceParams{InstitutionID: inst, StaffID: slot.TeacherStaffID, OnDate: pgDate(on)})
		if err != nil {
			return fmt.Errorf("failed to check the teacher's day: %w", err)
		}
		if !away(absence.DayStatus, absence.LeaveRequestID) && !canManage(actor) {
			return badState("%s is not marked away on %s", slot.TeacherName, formatDate(on))
		}
		if in.SubstituteStaffID == slot.TeacherStaffID {
			return invalid("a teacher does not cover their own class")
		}
		sub, err := q.GetStaffAttendanceMember(ctx, db.GetStaffAttendanceMemberParams{InstitutionID: inst, ID: in.SubstituteStaffID})
		if errors.Is(err, pgx.ErrNoRows) {
			return badRef("staff %d not found", in.SubstituteStaffID)
		}
		if err != nil {
			return fmt.Errorf("failed to load the substitute: %w", err)
		}
		if !employed(sub.Status) {
			return badState("%s is %s", sub.FullName, sub.Status)
		}
		if sub.Status != "active" {
			return conflict("%s is on leave", sub.FullName)
		}
		clash, err := q.CheckStaffSubstituteClash(ctx, db.CheckStaffSubstituteClashParams{
			InstitutionID: inst, AcademicTermID: slot.AcademicTermID, DayOfWeek: slot.DayOfWeek, PeriodID: slot.PeriodID,
			UserID: sub.UserID, StaffID: sub.ID, OnDate: pgDate(on), SlotID: slot.ID,
		})
		if err != nil {
			return fmt.Errorf("failed to check the substitute's day: %w", err)
		}
		switch {
		case clash.Scheduled:
			return conflict("%s teaches a class of their own in %s", sub.FullName, slot.PeriodName)
		case clash.Away:
			return conflict("%s is away on %s", sub.FullName, formatDate(on))
		case clash.Covering:
			return conflict("%s already covers another class in %s", sub.FullName, slot.PeriodName)
		}
		leaveRef := pgtype.Int8{Int64: absence.LeaveRequestID, Valid: absence.LeaveRequestID > 0}
		existing, err := q.GetStaffCoverageBySlotForUpdate(ctx, db.GetStaffCoverageBySlotForUpdateParams{
			InstitutionID: inst, CoverageDate: pgDate(on), TimetableSlotID: slot.ID,
		})
		action, reassigned := "staff_attendance.coverage_assigned", false
		var changes audit.Changes
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			id, err = q.InsertStaffCoverage(ctx, db.InsertStaffCoverageParams{
				InstitutionID: inst, CoverageDate: pgDate(on), TimetableSlotID: slot.ID, PeriodID: slot.PeriodID,
				AbsentStaffID: slot.TeacherStaffID, SubstituteStaffID: sub.ID, LeaveRequestID: leaveRef, Note: note,
				AssignedByUserID: actor.UserID,
			})
		case err != nil:
			return fmt.Errorf("failed to load the period's cover: %w", err)
		case existing.Status == CoverageCompleted:
			return conflict("the period's cover is completed already")
		default:
			id, action, reassigned = existing.ID, "staff_attendance.coverage_updated", true
			changes = audit.Changes{}.Set("substitute_staff_id", existing.SubstituteStaffID, sub.ID).
				Set("status", existing.Status, CoverageAssigned).Set("note", existing.Note, note)
			err = q.ReassignStaffCoverage(ctx, db.ReassignStaffCoverageParams{
				PeriodID: slot.PeriodID, AbsentStaffID: slot.TeacherStaffID, SubstituteStaffID: sub.ID,
				LeaveRequestID: leaveRef, Note: note, AssignedByUserID: actor.UserID, ID: existing.ID, InstitutionID: inst,
			})
		}
		switch {
		case uniqueViolation(err, "uq_staff_sub_period"):
			return conflict("%s already covers another class in %s", sub.FullName, slot.PeriodName)
		case uniqueViolation(err, "uq_staff_substitute_coverages_slot"):
			return conflict("the period was given cover meanwhile")
		case err != nil:
			return fmt.Errorf("failed to assign cover: %w", err)
		}
		if err := logTx(ctx, q, actor, audit.Event{
			Action:        action,
			ResourceType:  "staff_substitute_coverage",
			ResourceID:    audit.ID(id),
			ResourceLabel: fmt.Sprintf("%s %s %s", slot.SectionName, slot.PeriodName, formatDate(on)),
			Summary: fmt.Sprintf("Assigned %s to cover %s's %s (%s, %s) on %s", sub.FullName, slot.TeacherName,
				slot.CourseName, slot.SectionName, slot.PeriodName, formatDate(on)),
			Changes: changes,
			Metadata: map[string]any{
				"date": formatDate(on), "timetable_slot_id": slot.ID, "period_id": slot.PeriodID,
				"absent_staff_id": slot.TeacherStaffID, "substitute_staff_id": sub.ID,
				"leave_request_id": absence.LeaveRequestID, "teacher_away": away(absence.DayStatus, absence.LeaveRequestID),
			},
		}); err != nil {
			return err
		}
		if s.onSubstituteAssigned == nil {
			return nil
		}
		return s.onSubstituteAssigned(ctx, q, CoverageNotice{
			InstitutionID: inst, CoverageID: id, SubstituteUserID: sub.UserID, Date: on, PeriodName: slot.PeriodName,
			StartTime: clockTime(slot.StartTime), EndTime: clockTime(slot.EndTime), SectionName: slot.SectionName,
			CourseName: slot.CourseName, RoomNumber: slot.RoomNumber, AbsentName: slot.TeacherName,
			Reassigned: reassigned, By: actor.UserID,
		})
	})
	if err != nil {
		return nil, err
	}
	it, _, err := s.loadCoverage(scoped(ctx, actor), s.q, inst, id)
	return it, err
}

// SetCoverageStatus completes or cancels an assigned cover (mark or
// manage). A cancelled cover's alert to its substitute is taken back; a
// cancelled period can be given cover again.
func (s *Service) SetCoverageStatus(ctx context.Context, actor Actor, id int64, in CoverageStatusInput) (*CoverageItem, error) {
	if !canMark(actor) {
		return nil, forbidden("changing cover needs the %s permission", rbac.StaffAttendanceMark)
	}
	status := strings.TrimSpace(in.Status)
	if status != CoverageCompleted && status != CoverageCancelled {
		return nil, invalid("status must be completed or cancelled")
	}
	var note *string
	if in.Note != nil {
		n, err := cleanLine("note", *in.Note, MaxRemarksLen, false)
		if err != nil {
			return nil, err
		}
		note = &n
	}
	inst := actor.InstitutionID
	err := s.write(ctx, actor, func(q *db.Queries) error {
		cv, err := q.GetStaffCoverageForUpdate(ctx, db.GetStaffCoverageForUpdateParams{ID: id, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load the cover: %w", err)
		}
		if cv.Status != CoverageAssigned {
			return badState("the cover is %s already", cv.Status)
		}
		next := cv.Note
		if note != nil {
			next = *note
		}
		if err := q.SetStaffCoverageStatus(ctx, db.SetStaffCoverageStatusParams{Status: status, Note: next, ID: id, InstitutionID: inst}); err != nil {
			return fmt.Errorf("failed to update the cover: %w", err)
		}
		it, _, err := s.loadCoverage(ctx, q, inst, id)
		if err != nil {
			return err
		}
		if err := logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.coverage_updated",
			ResourceType:  "staff_substitute_coverage",
			ResourceID:    audit.ID(id),
			ResourceLabel: fmt.Sprintf("%s %s %s", it.SectionName, it.PeriodName, it.CoverageDate),
			Summary: fmt.Sprintf("Marked %s's cover of %s (%s, %s) on %s %s", it.SubstituteName, it.CourseName,
				it.SectionName, it.PeriodName, it.CoverageDate, status),
			Changes:  audit.Changes{}.Set("status", cv.Status, status).Set("note", cv.Note, next),
			Metadata: map[string]any{"date": it.CoverageDate, "substitute_staff_id": cv.SubstituteStaffID, "absent_staff_id": cv.AbsentStaffID},
		}); err != nil {
			return err
		}
		if status == CoverageCancelled {
			return s.withdraw(ctx, q, inst, AlertRef{Kind: AlertSubstituteAssigned, ID: id})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	it, _, err := s.loadCoverage(scoped(ctx, actor), s.q, inst, id)
	return it, err
}

// MyCoverages is a page of the account's own substitute duties, not
// cancelled, latest first (staff_attendance.self).
func (s *Service) MyCoverages(ctx context.Context, actor Actor, cursor string, limit int) (*CoveragePage, error) {
	if !canSelf(actor) {
		return nil, forbidden("your substitute duties need the %s permission", rbac.StaffAttendanceSelf)
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, err
	}
	limit = clampLimit(limit)
	ctx = scoped(ctx, actor)
	out := &CoveragePage{Items: []CoverageItem{}}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil || me == nil {
		return out, err
	}
	out.HasStaffProfile = true
	params := db.ListMyStaffCoveragesPageParams{InstitutionID: actor.InstitutionID, StaffID: me.ID, PageLimit: int32(limit + 1)}
	if after != nil {
		d, err := time.Parse(time.DateOnly, after.Key)
		if err != nil {
			return nil, invalid("invalid cursor")
		}
		params.AfterDate, params.AfterID = pgDate(d), after.ID
	}
	rows, err := s.q.ListMyStaffCoveragesPage(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list your duties: %w", err)
	}
	if len(rows) > limit {
		last := rows[limit-1]
		next := encodeCursor(pageCursor{Key: pgDateString(last.CoverageDate), ID: last.ID})
		out.NextCursor = &next
		rows = rows[:limit]
	}
	for _, r := range rows {
		out.Items = append(out.Items, CoverageItem{
			ID: r.ID, CoverageDate: pgDateString(r.CoverageDate), Status: r.Status, Note: r.Note,
			TimetableSlotID: r.TimetableSlotID, PeriodID: r.PeriodID, PeriodName: r.PeriodName, PeriodNumber: r.PeriodNumber,
			StartTime: clockTime(r.StartTime), EndTime: clockTime(r.EndTime), SectionID: r.SectionID,
			SectionName: r.SectionName, CourseID: r.CourseID, CourseName: r.CourseName, RoomNumber: r.RoomNumber,
			AbsentStaffID: r.AbsentStaffID, AbsentName: r.AbsentName,
		})
	}
	return out, nil
}

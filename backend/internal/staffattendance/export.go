package staffattendance

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// SummaryHeader and DailyHeader are the exports' columns.
var (
	SummaryHeader = []string{
		"Employee ID", "Name", "Designation", "Department", "Staff status", "From", "To", "Working days",
		"Marked days", "Present", "Late", "Absent", "Half day", "On leave", "Holiday", "On duty",
		"Unmarked working days", "Hours worked",
	}
	DailyHeader = []string{
		"Date", "Employee ID", "Name", "Designation", "Department", "Status", "Check in (UTC)",
		"Check out (UTC)", "Work minutes", "Source", "Leave type", "Remarks", "Marked by",
	}
)

// exportWindow reads a report's window: from and to (YYYY-MM-DD), this
// month up to today by default, at most MaxExportDays days.
func exportWindow(from, to string, today time.Time) (time.Time, time.Time, error) {
	start := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := today
	var err error
	if strings.TrimSpace(from) != "" {
		if start, err = parseDate("from", from); err != nil {
			return start, end, err
		}
	}
	if strings.TrimSpace(to) != "" {
		if end, err = parseDate("to", to); err != nil {
			return start, end, err
		}
	} else if start.After(end) {
		end = start
	}
	if end.Before(start) {
		return start, end, invalid("to must not be before from")
	}
	if days := int(end.Sub(start).Hours()/24) + 1; days > MaxExportDays {
		return start, end, invalid("a report covers at most %d days", MaxExportDays)
	}
	return start, end, nil
}

// Export is a report of the institution's staff attendance
// (staff_attendance.export), read and recorded on the audit trail in one
// transaction: summary (each member of staff's counts over the window) or
// daily (each marked day), filtered by department or member of staff, at
// most MaxExportRows rows.
func (s *Service) Export(ctx context.Context, actor Actor, f ExportFilter) (*Export, error) {
	if !canExport(actor) {
		return nil, forbidden("reports need the %s permission", rbac.StaffAttendanceExport)
	}
	kind := strings.TrimSpace(f.Kind)
	if kind == "" {
		kind = ExportSummary
	}
	if kind != ExportSummary && kind != ExportDaily {
		return nil, invalid("kind must be summary or daily")
	}
	off, err := offsetMinutes(f.UTCOffsetMinutes)
	if err != nil {
		return nil, err
	}
	today := s.localToday(off)
	start, end, err := exportWindow(f.From, f.To, today)
	if err != nil {
		return nil, err
	}
	var dept pgtype.Int4
	if f.DepartmentID != nil {
		if *f.DepartmentID <= 0 {
			return nil, invalid("department_id must be positive")
		}
		dept = pgtype.Int4{Int32: *f.DepartmentID, Valid: true}
	}
	var staff pgtype.Int8
	if f.StaffID != nil {
		if *f.StaffID <= 0 {
			return nil, invalid("staff_id must be positive")
		}
		staff = pgtype.Int8{Int64: *f.StaffID, Valid: true}
	}
	inst := actor.InstitutionID
	out := &Export{Kind: kind, From: formatDate(start), To: formatDate(end)}
	err = s.write(ctx, actor, func(q *db.Queries) error {
		pol, err := loadPolicy(ctx, q, inst)
		if err != nil {
			return err
		}
		switch kind {
		case ExportSummary:
			if err := exportSummary(ctx, q, inst, pol, start, end, today, dept, staff, out); err != nil {
				return err
			}
		default:
			if err := exportDaily(ctx, q, inst, start, end, dept, staff, out); err != nil {
				return err
			}
		}
		meta := map[string]any{
			"kind": kind, "from": out.From, "to": out.To, "rows": len(out.Rows), "truncated": out.Truncated,
			"utc_offset_minutes": off,
		}
		if dept.Valid {
			meta["department_id"] = dept.Int32
		}
		if staff.Valid {
			meta["staff_id"] = staff.Int64
		}
		return logTx(ctx, q, actor, audit.Event{
			Action:        "staff_attendance.exported",
			ResourceType:  "staff_attendance_report",
			ResourceID:    kind,
			ResourceLabel: fmt.Sprintf("Staff attendance %s %s to %s", kind, out.From, out.To),
			Summary:       fmt.Sprintf("Exported the staff attendance %s report from %s to %s (%d rows)", kind, out.From, out.To, len(out.Rows)),
			Metadata:      meta,
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// exportSummary counts each member of staff's days over [start, end]. The
// working days they could have been marked on run from the later of start
// and joining up to the earlier of end and today, and the marked working
// days that unmarked is worked out from are counted over the same days, so
// leave approved ahead (marked, but after today) takes nothing off it.
func exportSummary(ctx context.Context, q *db.Queries, inst int32, pol policy, start, end, today time.Time,
	dept pgtype.Int4, staff pgtype.Int8, out *Export) error {
	workDays := make([]int32, len(pol.workDays))
	for i, d := range pol.workDays {
		workDays[i] = int32(d)
	}
	rows, err := q.ExportStaffAttendanceSummary(ctx, db.ExportStaffAttendanceSummaryParams{
		WorkDays: workDays, FromDate: pgDate(start), ToDate: pgDate(end), TodayDate: pgDate(today), InstitutionID: inst,
		DepartmentID: dept, StaffID: staff, PageLimit: MaxExportRows + 1,
	})
	if err != nil {
		return fmt.Errorf("failed to read the report: %w", err)
	}
	if len(rows) > MaxExportRows {
		rows, out.Truncated = rows[:MaxExportRows], true
	}
	out.Header = SummaryHeader
	out.Rows = make([][]string, 0, len(rows))
	for _, r := range rows {
		// Working days up to today, from the day they joined
		from, to := start, end
		if r.JoiningDate.Valid && fromPgDate(r.JoiningDate).After(from) {
			from = fromPgDate(r.JoiningDate)
		}
		if to.After(today) {
			to = today
		}
		working := 0
		if !from.After(to) {
			working = len(pol.workingDays(from, to))
		}
		unmarked := max(working-int(r.MarkedWorkDays), 0)
		out.Rows = append(out.Rows, []string{
			r.EmployeeID, r.FullName, r.Designation, r.DepartmentName, r.StaffStatus, out.From, out.To,
			strconv.Itoa(working), itoa(r.MarkedDays), itoa(r.Present), itoa(r.Late), itoa(r.Absent), itoa(r.HalfDay),
			itoa(r.OnLeave), itoa(r.Holiday), itoa(r.OnDuty), strconv.Itoa(unmarked),
			strconv.FormatFloat(float64(r.WorkMinutes)/60, 'f', 2, 64),
		})
	}
	return nil
}

func exportDaily(ctx context.Context, q *db.Queries, inst int32, start, end time.Time, dept pgtype.Int4, staff pgtype.Int8, out *Export) error {
	rows, err := q.ExportStaffAttendanceDaily(ctx, db.ExportStaffAttendanceDailyParams{
		InstitutionID: inst, FromDate: pgDate(start), ToDate: pgDate(end), DepartmentID: dept, StaffID: staff,
		PageLimit: MaxExportRows + 1,
	})
	if err != nil {
		return fmt.Errorf("failed to read the report: %w", err)
	}
	if len(rows) > MaxExportRows {
		rows, out.Truncated = rows[:MaxExportRows], true
	}
	out.Header = DailyHeader
	out.Rows = make([][]string, 0, len(rows))
	for _, r := range rows {
		minutes := ""
		if r.WorkMinutes >= 0 {
			minutes = itoa(r.WorkMinutes)
		}
		out.Rows = append(out.Rows, []string{
			pgDateString(r.AttendanceDate), r.EmployeeID, r.FullName, r.Designation, r.DepartmentName, r.Status,
			formatCSVTime(r.CheckInAt), formatCSVTime(r.CheckOutAt), minutes, r.Source, r.LeaveTypeName, r.Remarks,
			r.MarkedByName,
		})
	}
	return nil
}

func itoa(v int32) string { return strconv.FormatInt(int64(v), 10) }

// formatCSVTime is an instant as a spreadsheet reads it: "2026-03-02 08:41:07".
func formatCSVTime(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(time.DateTime)
}

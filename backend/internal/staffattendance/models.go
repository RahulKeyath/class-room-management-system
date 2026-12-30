// Package staffattendance is staff attendance, leave and substitute cover
// (migration 00030, served at /api/v1/staff-attendance): the daily staff
// register, members of staff checking themselves in and out, leave applied
// for and decided, and colleagues assigned to the classes of absent teachers.
//
// The register is sparse. A staff_attendance_records row is written only
// when a day is marked on the register, a member of staff checks in, or an
// approved leave covers it; nothing is filled in ahead of time, so an
// institution's register for a day is its staff joined to that day's rows,
// read when asked for.
//
// Who may do what is decided by permission, never by role:
//
//   - staff_attendance.self is the account's own attendance and leave, as the
//     member of staff its account is (an account without a staff profile
//     has none), and the substitute duties given to it;
//   - staff_attendance.view reads the institution's registers, leave and cover;
//   - staff_attendance.mark marks the register and assigns substitutes;
//   - staff_attendance.manage decides leave, sets the policy and leave
//     types, and overrides any register or cover entry;
//   - staff_attendance.export downloads reports.
//
// Learner and guardian roles hold none of them.
package staffattendance

import (
	"errors"
	"fmt"
)

// Attendance statuses: what one member of staff's day was.
const (
	StatusPresent = "present"
	StatusAbsent  = "absent"
	StatusLate    = "late"
	StatusHalfDay = "half_day"
	StatusOnLeave = "on_leave"
	StatusHoliday = "holiday"
	StatusOnDuty  = "on_duty"
	// StatusUnmarked filters a register for the staff without a row (a filter only)
	StatusUnmarked = "unmarked"
)

// Statuses lists every status a day may be marked with.
var Statuses = []string{StatusPresent, StatusAbsent, StatusLate, StatusHalfDay, StatusOnLeave, StatusHoliday, StatusOnDuty}

// Where a day's row came from.
const (
	SourceRegister      = "register"
	SourceSelfCheckin   = "self_checkin"
	SourceLeaveApproval = "leave_approval"
)

// Leave request statuses.
const (
	LeavePending   = "pending"
	LeaveApproved  = "approved"
	LeaveRejected  = "rejected"
	LeaveCancelled = "cancelled"
)

// LeaveStatuses lists every leave request status.
var LeaveStatuses = []string{LeavePending, LeaveApproved, LeaveRejected, LeaveCancelled}

// Half-day sessions.
const (
	SessionMorning   = "morning"
	SessionAfternoon = "afternoon"
)

// Leave type statuses.
const (
	TypeActive   = "active"
	TypeArchived = "archived"
)

// Substitute cover statuses.
const (
	CoverageAssigned  = "assigned"
	CoverageCompleted = "completed"
	CoverageCancelled = "cancelled"
)

// CoverageStatuses lists every cover status.
var CoverageStatuses = []string{CoverageAssigned, CoverageCompleted, CoverageCancelled}

// Staff profile statuses that end employment: such staff are not marked on
// new registers, never check in, apply for leave or cover a class.
const (
	staffResigned = "resigned"
	staffRetired  = "retired"
)

// Export kinds.
const (
	ExportSummary = "summary"
	ExportDaily   = "daily"
)

const (
	// MaxBatchEntries bounds one register save.
	MaxBatchEntries = 200
	// DefaultPageSize and MaxPageSize bound a page of any list.
	DefaultPageSize = 50
	MaxPageSize     = 200
	// MaxExportRows bounds one CSV export.
	MaxExportRows = 5000
	// MaxExportDays bounds the window of one export.
	MaxExportDays = 93
	// MaxLeaveSpanDays bounds one leave request, in calendar days.
	MaxLeaveSpanDays = 180
	// MaxLeavePastDays is how far back leave may be applied for (a sick
	// day recorded after the fact).
	MaxLeavePastDays = 90
	// MaxLeaveAheadDays is how far ahead leave may be applied for.
	MaxLeaveAheadDays = 366
	// MaxRegisterPastDays is how far back the register is marked without
	// staff_attendance.manage.
	MaxRegisterPastDays = 365
	// MaxCoverageAheadDays is how far ahead cover may be planned.
	MaxCoverageAheadDays = 90
	// MaxRemarksLen bounds a register remark, a review note or a cover note.
	MaxRemarksLen = 300
	// MaxReasonLen bounds a leave reason.
	MaxReasonLen = 2000
	// MaxLeaveTypeNameLen and leave type codes are the columns' widths.
	MaxLeaveTypeNameLen = 80
	// maxSearchLen bounds a search term.
	maxSearchLen = 100
	// maxOffsetMinutes bounds a UTC offset (UTC-14:00 to UTC+14:00).
	maxOffsetMinutes = 14 * 60
	// candidateLimit bounds the substitutes suggested for one period.
	candidateLimit = 50
	// managerRecipientLimit bounds the accounts told of a new leave request.
	managerRecipientLimit = 200
)

var (
	// ErrNotFound is returned for anything that does not exist, is another
	// institution's, or is not the account's to see.
	ErrNotFound = errors.New("not found")
	// ErrForbidden is returned when the account's permissions do not reach
	// what it asked for, or the policy does not allow it.
	ErrForbidden = errors.New("outside your staff attendance scope")
	// ErrValidation is returned for a malformed request.
	ErrValidation = errors.New("invalid request")
	// ErrInvalidTarget is returned for a member of staff, leave type, class
	// period or cover that names nothing usable.
	ErrInvalidTarget = errors.New("invalid reference")
	// ErrInvalidState is returned for a change the record's state does not
	// allow (deciding a decided leave, a resigned member of staff, deciding
	// one's own leave while another manager could).
	ErrInvalidState = errors.New("not allowed in the current state")
	// ErrConflict is returned when the change clashes with another: an
	// overlapping leave, a quota used up, a second check-in, a substitute
	// already in another class that period.
	ErrConflict = errors.New("conflict")
	// ErrNoStaffProfile is returned when the account is not a member of
	// staff, for what only a member of staff does (checking in, applying for
	// leave).
	ErrNoStaffProfile = errors.New("your account has no staff profile in this institution")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

func forbidden(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrForbidden, fmt.Sprintf(format, args...))
}

func badRef(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidTarget, fmt.Sprintf(format, args...))
}

func badState(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidState, fmt.Sprintf(format, args...))
}

func conflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, args...))
}

// ── Policy and leave types ─────────────────────────────────────────

// Policy is an institution's working week and check-in rules.
type Policy struct {
	// WorkDays are ISO weekdays, 1 = Monday .. 7 = Sunday, ascending
	WorkDays []int `json:"work_days"`
	// WorkStartTime is when the working day starts, "HH:MM"
	WorkStartTime    string `json:"work_start_time"`
	LateGraceMinutes int    `json:"late_grace_minutes"`
	// HalfDayMinutes: a day checked out of with fewer minutes worked is a half day
	HalfDayMinutes   int  `json:"half_day_minutes"`
	AllowSelfCheckin bool `json:"allow_self_checkin"`
	// IsDefault: the institution has never changed it
	IsDefault bool    `json:"is_default"`
	UpdatedAt *string `json:"updated_at"`
}

// PolicyInput is a policy as a manager writes it, whole.
type PolicyInput struct {
	WorkDays         []int  `json:"work_days"`
	WorkStartTime    string `json:"work_start_time"`
	LateGraceMinutes int    `json:"late_grace_minutes"`
	HalfDayMinutes   int    `json:"half_day_minutes"`
	AllowSelfCheckin bool   `json:"allow_self_checkin"`
}

// LeaveType is a kind of leave and its yearly allowance.
type LeaveType struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
	// AnnualQuota is working days a year; 0 is no cap
	AnnualQuota    float64 `json:"annual_quota"`
	IsPaid         bool    `json:"is_paid"`
	RequiresReason bool    `json:"requires_reason"`
	Status         string  `json:"status"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// LeaveTypeList is the institution's leave types.
type LeaveTypeList struct {
	Items []LeaveType `json:"items"`
}

// LeaveTypeInput is a leave type as a manager writes it. Code is fixed once
// created (and ignored on update); Status only applies to an update.
type LeaveTypeInput struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	AnnualQuota    float64 `json:"annual_quota"`
	IsPaid         bool    `json:"is_paid"`
	RequiresReason bool    `json:"requires_reason"`
	Status         string  `json:"status"`
}

// ── People ─────────────────────────────────────────────────────────

// StaffRef is a member of staff as lists show them.
type StaffRef struct {
	StaffID        int64  `json:"staff_id"`
	UserID         int64  `json:"user_id"`
	FullName       string `json:"full_name"`
	EmployeeID     string `json:"employee_id"`
	Designation    string `json:"designation"`
	DepartmentID   *int32 `json:"department_id"`
	DepartmentName string `json:"department_name"`
	// StaffStatus is the profile's: active, on_leave, resigned or retired
	StaffStatus string `json:"staff_status"`
}

// Department is a department to filter by.
type Department struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// ── The register ───────────────────────────────────────────────────

// RegisterCounts is how a day's register stands.
type RegisterCounts struct {
	Total    int32 `json:"total"`
	Unmarked int32 `json:"unmarked"`
	Present  int32 `json:"present"`
	Late     int32 `json:"late"`
	Absent   int32 `json:"absent"`
	HalfDay  int32 `json:"half_day"`
	OnLeave  int32 `json:"on_leave"`
	Holiday  int32 `json:"holiday"`
	OnDuty   int32 `json:"on_duty"`
}

// RegisterRow is one member of staff on a day's register; Status "" is unmarked.
type RegisterRow struct {
	StaffRef
	RecordID       *int64  `json:"record_id"`
	AttendanceDay  string  `json:"attendance_status"`
	CheckInAt      *string `json:"check_in_at"`
	CheckOutAt     *string `json:"check_out_at"`
	WorkMinutes    *int32  `json:"work_minutes"`
	Source         string  `json:"source"`
	LeaveRequestID *int64  `json:"leave_request_id"`
	Remarks        string  `json:"remarks"`
	MarkedByName   string  `json:"marked_by_name"`
	UpdatedAt      *string `json:"updated_at"`
	// Locked: the day is an approved leave's, which only a manager overrides
	Locked bool `json:"locked"`
}

// RegisterFilter narrows a day's register.
type RegisterFilter struct {
	// Date is the day (YYYY-MM-DD); omitted, the device's today
	Date             string
	DepartmentID     *int32
	Status           string
	Search           string
	Cursor           string
	Limit            int
	UTCOffsetMinutes *int
}

// RegisterPage is a page of a day's register. Counts and Departments come
// with the first page only.
type RegisterPage struct {
	Date        string          `json:"date"`
	IsWorkDay   bool            `json:"is_work_day"`
	Items       []RegisterRow   `json:"items"`
	NextCursor  *string         `json:"next_cursor"`
	Counts      *RegisterCounts `json:"counts,omitempty"`
	Departments []Department    `json:"departments,omitempty"`
	CanMark     bool            `json:"can_mark"`
	CanOverride bool            `json:"can_override"`
}

// RegisterEntry is one member of staff's day as the register marks it.
// Times are RFC 3339 instants, "" for none.
type RegisterEntry struct {
	StaffID    int64  `json:"staff_id"`
	Status     string `json:"status"`
	CheckInAt  string `json:"check_in_at"`
	CheckOutAt string `json:"check_out_at"`
	Remarks    string `json:"remarks"`
}

// RegisterBatch is a register save: one day, up to MaxBatchEntries staff.
type RegisterBatch struct {
	Date    string          `json:"date"`
	Entries []RegisterEntry `json:"entries"`
}

// RegisterSaveResult is what a register save wrote.
type RegisterSaveResult struct {
	Date   string         `json:"date"`
	Saved  int            `json:"saved"`
	Counts map[string]int `json:"counts"`
}

// ── One member of staff's own ──────────────────────────────────────

// DayRecord is one day of a member of staff's log.
type DayRecord struct {
	ID             int64   `json:"id"`
	Date           string  `json:"date"`
	Status         string  `json:"status"`
	CheckInAt      *string `json:"check_in_at"`
	CheckOutAt     *string `json:"check_out_at"`
	WorkMinutes    *int32  `json:"work_minutes"`
	Source         string  `json:"source"`
	LeaveRequestID *int64  `json:"leave_request_id"`
	Remarks        string  `json:"remarks"`
	MarkedByName   string  `json:"marked_by_name"`
	UpdatedAt      string  `json:"updated_at"`
}

// MonthSummary counts a month's days by status.
type MonthSummary struct {
	// WorkingDays are the policy's working days of the month, up to today
	WorkingDays int `json:"working_days"`
	Present     int `json:"present"`
	Late        int `json:"late"`
	Absent      int `json:"absent"`
	HalfDay     int `json:"half_day"`
	OnLeave     int `json:"on_leave"`
	Holiday     int `json:"holiday"`
	OnDuty      int `json:"on_duty"`
	// Unmarked are working days up to today with no row
	Unmarked    int `json:"unmarked"`
	WorkMinutes int `json:"work_minutes"`
}

// SelfView is the account's own attendance: today, and a month of its log.
type SelfView struct {
	HasStaffProfile bool       `json:"has_staff_profile"`
	Staff           *StaffRef  `json:"staff"`
	Policy          Policy     `json:"policy"`
	Today           string     `json:"today"`
	TodayRecord     *DayRecord `json:"today_record"`
	CanCheckIn      bool       `json:"can_check_in"`
	CanCheckOut     bool       `json:"can_check_out"`
	// OpenCheckIn is the day checking out would close: today's check-in, or
	// yesterday's still open (a shift past midnight)
	OpenCheckIn *DayRecord `json:"open_check_in,omitempty"`
	// CheckInBlocked says why checking in is not offered ("" when it is)
	CheckInBlocked string       `json:"check_in_blocked"`
	Month          string       `json:"month"`
	Days           []DayRecord  `json:"days"`
	MonthSummary   MonthSummary `json:"month_summary"`
}

// CheckInput is a check-in or check-out: the device's UTC offset decides the day.
type CheckInput struct {
	UTCOffsetMinutes *int `json:"utc_offset_minutes"`
}

// CheckResult is the day after a check-in or check-out.
type CheckResult struct {
	Record DayRecord `json:"record"`
	// Late: checked in after the start time and its grace
	Late bool `json:"late"`
	// MarkedHalfDay: checked out with fewer minutes worked than the policy's
	// half day, so the day became a half day
	MarkedHalfDay bool   `json:"marked_half_day"`
	Message       string `json:"message"`
}

// ── Leave ──────────────────────────────────────────────────────────

// LeaveInput is a leave application. Its working days are counted by the
// API from the institution's policy, never taken from the client.
type LeaveInput struct {
	LeaveTypeID      int64  `json:"leave_type_id"`
	StartDate        string `json:"start_date"`
	EndDate          string `json:"end_date"`
	IsHalfDay        bool   `json:"is_half_day"`
	HalfDaySession   string `json:"half_day_session"`
	Reason           string `json:"reason"`
	UTCOffsetMinutes *int   `json:"utc_offset_minutes"`
}

// LeaveItem is a leave request as every list and detail returns it.
type LeaveItem struct {
	ID               int64   `json:"id"`
	StaffID          int64   `json:"staff_id"`
	StaffUserID      int64   `json:"staff_user_id"`
	StaffName        string  `json:"staff_name"`
	EmployeeID       string  `json:"employee_id"`
	Designation      string  `json:"designation"`
	DepartmentName   string  `json:"department_name"`
	LeaveTypeID      int64   `json:"leave_type_id"`
	LeaveTypeCode    string  `json:"leave_type_code"`
	LeaveTypeName    string  `json:"leave_type_name"`
	IsPaid           bool    `json:"is_paid"`
	StartDate        string  `json:"start_date"`
	EndDate          string  `json:"end_date"`
	IsHalfDay        bool    `json:"is_half_day"`
	HalfDaySession   string  `json:"half_day_session"`
	DaysCount        float64 `json:"days_count"`
	Reason           string  `json:"reason"`
	Status           string  `json:"status"`
	ReviewedByUserID *int64  `json:"reviewed_by_user_id"`
	ReviewerName     string  `json:"reviewer_name"`
	ReviewedAt       *string `json:"reviewed_at"`
	ReviewNote       string  `json:"review_note"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
	// IsOwn: the account's own leave
	IsOwn bool `json:"is_own"`
	// CanDecide: the account may approve or reject it now
	CanDecide bool `json:"can_decide"`
	// CanCancel: the account may cancel it now
	CanCancel bool `json:"can_cancel"`
}

// LeaveFilter narrows the approval queue.
type LeaveFilter struct {
	Status       string
	StaffID      *int64
	DepartmentID *int32
	From         string
	To           string
	Search       string
	Cursor       string
	Limit        int
}

// LeavePage is a page of leave requests.
type LeavePage struct {
	Items      []LeaveItem `json:"items"`
	NextCursor *string     `json:"next_cursor"`
	// SoleManager: the account is the institution's only active leave
	// manager, so it decides its own leave too
	SoleManager bool `json:"sole_manager"`
	// HasStaffProfile is false on /leaves/my for an account that is not staff
	HasStaffProfile bool `json:"has_staff_profile"`
}

// DecisionInput is an approval's or a rejection's note.
type DecisionInput struct {
	Note string `json:"note"`
	// UTCOffsetMinutes is the device's offset: it decides "today"
	UTCOffsetMinutes *int `json:"utc_offset_minutes"`
}

// CancelInput is a cancellation: the device's offset decides "today" (an
// applicant cancels approved leave only before it starts).
type CancelInput struct {
	UTCOffsetMinutes *int `json:"utc_offset_minutes"`
}

// LeaveBalance is one leave type's allowance and use in a year.
type LeaveBalance struct {
	LeaveTypeID    int64   `json:"leave_type_id"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	AnnualQuota    float64 `json:"annual_quota"`
	Unlimited      bool    `json:"unlimited"`
	IsPaid         bool    `json:"is_paid"`
	RequiresReason bool    `json:"requires_reason"`
	Status         string  `json:"status"`
	UsedDays       float64 `json:"used_days"`
	PendingDays    float64 `json:"pending_days"`
	// AvailableDays is the quota less what is used and pending; nil uncapped
	AvailableDays *float64 `json:"available_days"`
}

// BalancesResponse is the account's leave allowances for a year.
type BalancesResponse struct {
	HasStaffProfile bool           `json:"has_staff_profile"`
	Year            int            `json:"year"`
	Items           []LeaveBalance `json:"items"`
}

// ── Substitute coverage ────────────────────────────────────────────

// CoverageRef is the cover a class period has.
type CoverageRef struct {
	ID                int64  `json:"id"`
	SubstituteStaffID int64  `json:"substitute_staff_id"`
	SubstituteName    string `json:"substitute_name"`
	Status            string `json:"status"`
	Note              string `json:"note"`
	UpdatedAt         string `json:"updated_at"`
}

// CoveragePeriod is one class period of a day that needs (or has) cover.
type CoveragePeriod struct {
	SlotID         int64        `json:"slot_id"`
	PeriodID       int32        `json:"period_id"`
	PeriodName     string       `json:"period_name"`
	PeriodNumber   int32        `json:"period_number"`
	StartTime      string       `json:"start_time"`
	EndTime        string       `json:"end_time"`
	SectionID      int64        `json:"section_id"`
	SectionName    string       `json:"section_name"`
	CourseID       int32        `json:"course_id"`
	CourseName     string       `json:"course_name"`
	CourseCode     string       `json:"course_code"`
	RoomNumber     string       `json:"room_number"`
	TeacherUserID  int64        `json:"teacher_user_id"`
	TeacherName    string       `json:"teacher_name"`
	AbsentStaffID  int64        `json:"absent_staff_id"`
	DayStatus      string       `json:"day_status"`
	LeaveRequestID *int64       `json:"leave_request_id"`
	LeaveSession   string       `json:"leave_session"`
	Coverage       *CoverageRef `json:"coverage"`
}

// CoverageDay is a day's class periods needing cover.
type CoverageDay struct {
	Date      string           `json:"date"`
	Items     []CoveragePeriod `json:"items"`
	Uncovered int              `json:"uncovered"`
	Covered   int              `json:"covered"`
	Truncated bool             `json:"truncated"`
	CanAssign bool             `json:"can_assign"`
}

// Candidate is a colleague free to take a class period.
type Candidate struct {
	StaffID        int64  `json:"staff_id"`
	UserID         int64  `json:"user_id"`
	FullName       string `json:"full_name"`
	EmployeeID     string `json:"employee_id"`
	Designation    string `json:"designation"`
	DepartmentName string `json:"department_name"`
	// Match is why they suit it: subject (teaches the course), department
	// (the course's department) or none
	Match string `json:"match"`
	// MonthDuties are the cover duties they hold this month
	MonthDuties int32 `json:"month_duties"`
	// PeriodsThatDay are the periods they teach that weekday
	PeriodsThatDay int32 `json:"periods_that_day"`
}

// CandidateQuery is the class period candidates are wanted for.
type CandidateQuery struct {
	Date           string
	PeriodID       int32
	ExcludeStaffID int64
	CourseID       int32
}

// CandidateList is the colleagues free to take a class period.
type CandidateList struct {
	Items []Candidate `json:"items"`
}

// CoverageInput assigns a substitute to one class period of one day.
type CoverageInput struct {
	CoverageDate      string `json:"coverage_date"`
	TimetableSlotID   int64  `json:"timetable_slot_id"`
	SubstituteStaffID int64  `json:"substitute_staff_id"`
	Note              string `json:"note"`
}

// CoverageStatusInput completes or cancels a cover.
type CoverageStatusInput struct {
	Status string  `json:"status"`
	Note   *string `json:"note"`
}

// CoverageItem is one cover, as its substitute and the roster see it.
type CoverageItem struct {
	ID                int64  `json:"id"`
	CoverageDate      string `json:"coverage_date"`
	Status            string `json:"status"`
	Note              string `json:"note"`
	TimetableSlotID   int64  `json:"timetable_slot_id"`
	PeriodID          int32  `json:"period_id"`
	PeriodName        string `json:"period_name"`
	PeriodNumber      int32  `json:"period_number"`
	StartTime         string `json:"start_time"`
	EndTime           string `json:"end_time"`
	SectionID         int64  `json:"section_id"`
	SectionName       string `json:"section_name"`
	CourseID          int32  `json:"course_id"`
	CourseName        string `json:"course_name"`
	RoomNumber        string `json:"room_number"`
	AbsentStaffID     int64  `json:"absent_staff_id"`
	AbsentName        string `json:"absent_name"`
	SubstituteStaffID int64  `json:"substitute_staff_id,omitempty"`
	SubstituteName    string `json:"substitute_name,omitempty"`
	LeaveRequestID    *int64 `json:"leave_request_id,omitempty"`
	AssignedByName    string `json:"assigned_by_name,omitempty"`
	CreatedAt         string `json:"created_at,omitempty"`
	UpdatedAt         string `json:"updated_at,omitempty"`
}

// CoveragePage is a page of the account's own substitute duties.
type CoveragePage struct {
	HasStaffProfile bool           `json:"has_staff_profile"`
	Items           []CoverageItem `json:"items"`
	NextCursor      *string        `json:"next_cursor"`
}

// ── Summary ────────────────────────────────────────────────────────

// SelfSummary is the account's own figures.
type SelfSummary struct {
	TodayStatus string `json:"today_status"`
	CheckedIn   bool   `json:"checked_in"`
	CheckedOut  bool   `json:"checked_out"`
	// OpenCheckInDate is set while a check-in of yesterday is still open
	// (a shift past midnight): checked_in is then true, checked_out false
	OpenCheckInDate *string `json:"open_check_in_date,omitempty"`
	PendingLeave    int32   `json:"pending_leave"`
	UpcomingDuties  int32   `json:"upcoming_duties"`
}

// Summary heads the page: what the account may do, its own figures, and
// (with view, mark or manage) today's register, queue and cover.
type Summary struct {
	Today            string          `json:"today"`
	HasStaffProfile  bool            `json:"has_staff_profile"`
	Staff            *StaffRef       `json:"staff"`
	CanSelf          bool            `json:"can_self"`
	CanBrowse        bool            `json:"can_browse"`
	CanMark          bool            `json:"can_mark"`
	CanManage        bool            `json:"can_manage"`
	CanExport        bool            `json:"can_export"`
	SoleManager      bool            `json:"sole_manager"`
	AllowSelfCheckin bool            `json:"allow_self_checkin"`
	Self             *SelfSummary    `json:"self"`
	Register         *RegisterCounts `json:"register"`
	PendingLeave     *int32          `json:"pending_leave"`
	UncoveredPeriods *int            `json:"uncovered_periods"`
}

// ── Export ─────────────────────────────────────────────────────────

// ExportFilter is a report's window and scope.
type ExportFilter struct {
	Kind         string
	From         string
	To           string
	DepartmentID *int32
	StaffID      *int64
	// UTCOffsetMinutes is the device's offset: it decides "today", where
	// the default window ends and working days stop being counted
	UTCOffsetMinutes *int
}

// Export is a report: its header and rows, as text, not yet neutralized.
type Export struct {
	Kind      string
	From      string
	To        string
	Header    []string
	Rows      [][]string
	Truncated bool
}

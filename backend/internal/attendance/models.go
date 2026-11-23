package attendance

// AttendanceStatus represents the possible states for an attendance record.
type AttendanceStatus string

const (
	StatusPresent AttendanceStatus = "present"
	StatusAbsent  AttendanceStatus = "absent"
	StatusLate    AttendanceStatus = "late"
	StatusExcused AttendanceStatus = "excused"
)

// Valid reports whether s is one of the recordable statuses.
func (s AttendanceStatus) Valid() bool {
	switch s {
	case StatusPresent, StatusAbsent, StatusLate, StatusExcused:
		return true
	}
	return false
}

// Session types offered to a teacher for one-click attendance.
const (
	SessionPeriod   = "period"
	SessionHomeroom = "homeroom"
)

// BatchMarkItem is one student's attendance in a batch.
type BatchMarkItem struct {
	StudentID int64            `json:"student_id"`
	Status    AttendanceStatus `json:"status"`
	Remarks   string           `json:"remarks"`
}

// BatchAttendanceRequest records a section's attendance for a date, either
// for the day (homeroom, period_id null) or for one period of the timetable.
// Students left out are not changed.
type BatchAttendanceRequest struct {
	SectionID int64           `json:"section_id"`
	Date      string          `json:"date"`      // "YYYY-MM-DD"
	PeriodID  *int32          `json:"period_id"` // null = homeroom
	Records   []BatchMarkItem `json:"records"`
}

// Counts tallies attendance; unmarked is the students without a record.
type Counts struct {
	Total    int64 `json:"total"`
	Present  int64 `json:"present"`
	Absent   int64 `json:"absent"`
	Late     int64 `json:"late"`
	Excused  int64 `json:"excused"`
	Unmarked int64 `json:"unmarked"`
	// Attended (present or late) out of marked, as a percentage; null until something is marked
	AttendanceRate *float64 `json:"attendance_rate"`
}

// SectionSummary identifies the section attendance is taken for.
type SectionSummary struct {
	ID          int64  `json:"id"`
	ClassName   string `json:"class_name"`
	SectionName string `json:"section_name"`
	GradeName   string `json:"grade_name"`
	RoomNumber  string `json:"room_number"`
	TermID      int32  `json:"term_id"`
	TermName    string `json:"term_name"`
}

// RosterStudent is one student of a roster with their attendance, if marked.
type RosterStudent struct {
	StudentID       int64            `json:"student_id"`
	AdmissionNumber string           `json:"admission_number"`
	RollNumber      string           `json:"roll_number"`
	FullName        string           `json:"full_name"`
	Email           string           `json:"email"`
	AttendanceID    *int64           `json:"attendance_id"`
	Status          AttendanceStatus `json:"status"` // "" when unmarked
	Remarks         string           `json:"remarks"`
	MarkedByName    *string          `json:"marked_by_name"`
	MarkedAt        *string          `json:"marked_at"` // RFC 3339
}

// RosterResponse is a section's active students with their attendance for a
// date and period (or the day, when period_id is null).
type RosterResponse struct {
	Section    SectionSummary  `json:"section"`
	Date       string          `json:"date"`
	PeriodID   *int32          `json:"period_id"`
	PeriodName string          `json:"period_name,omitempty"`
	IsMarked   bool            `json:"is_marked"`
	Summary    Counts          `json:"summary"`
	Students   []RosterStudent `json:"students"`
}

// BatchAttendanceResponse reports how many records were saved, with the
// section's roster as it now stands.
type BatchAttendanceResponse struct {
	Saved  int            `json:"saved"`
	Roster RosterResponse `json:"roster"`
}

// ActiveSessionResponse is the class a teacher can take attendance for right
// now: the period under way on their timetable, or else their homeroom.
type ActiveSessionResponse struct {
	HasActiveSession bool   `json:"has_active_session"`
	Type             string `json:"type,omitempty"` // "period" or "homeroom"
	Date             string `json:"date"`
	SectionID        int64  `json:"section_id,omitempty"`
	ClassName        string `json:"class_name,omitempty"`
	SectionName      string `json:"section_name,omitempty"`
	GradeName        string `json:"grade_name,omitempty"`
	PeriodID         *int32 `json:"period_id,omitempty"`
	PeriodName       string `json:"period_name,omitempty"`
	StartTime        string `json:"start_time,omitempty"` // "HH:MM"
	EndTime          string `json:"end_time,omitempty"`   // "HH:MM"
	CourseName       string `json:"course_name,omitempty"`
	RoomNumber       string `json:"room_number,omitempty"`
}

// StatsResponse is the institution's attendance for a date and period (or the day).
type StatsResponse struct {
	Date     string `json:"date"`
	PeriodID *int32 `json:"period_id"`
	Counts
}

// TermSummary identifies an academic term.
type TermSummary struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	IsCurrent bool   `json:"is_current"`
}

// SectionStats is one section's attendance for a date.
type SectionStats struct {
	SectionID        int64  `json:"section_id"`
	ClassName        string `json:"class_name"`
	SectionName      string `json:"section_name"`
	GradeName        string `json:"grade_name"`
	RoomNumber       string `json:"room_number"`
	ClassTeacherName string `json:"class_teacher_name"`
	IsMarked         bool   `json:"is_marked"`
	Counts
}

// SectionsSummaryResponse lists a term's sections with their attendance for a date.
type SectionsSummaryResponse struct {
	Date     string         `json:"date"`
	PeriodID *int32         `json:"period_id"`
	Term     TermSummary    `json:"term"`
	Sections []SectionStats `json:"sections"`
}

// AtRiskStudent is a student attending under 90% of their marked days.
type AtRiskStudent struct {
	StudentID            int64   `json:"student_id"`
	AdmissionNumber      string  `json:"admission_number"`
	RollNumber           string  `json:"roll_number"`
	FullName             string  `json:"full_name"`
	ClassName            string  `json:"class_name"`
	SectionName          string  `json:"section_name"`
	TotalDays            int64   `json:"total_days"`
	AbsentDays           int64   `json:"absent_days"`
	LateDays             int64   `json:"late_days"`
	ExcusedDays          int64   `json:"excused_days"`
	AttendancePercentage float64 `json:"attendance_percentage"`
}

// AtRiskResponse lists a term's chronically absent students, lowest attendance first.
type AtRiskResponse struct {
	Term     TermSummary     `json:"term"`
	Students []AtRiskStudent `json:"students"`
}

// HistoryRecord is one attendance record of a student.
type HistoryRecord struct {
	ID         int64            `json:"id"`
	Date       string           `json:"date"`
	Status     AttendanceStatus `json:"status"`
	Remarks    string           `json:"remarks"`
	PeriodID   *int32           `json:"period_id"`
	PeriodName *string          `json:"period_name"`
	CourseName *string          `json:"course_name"`
}

// HistoryDay is a student's attendance for one date: the homeroom record when
// there is one, otherwise what their period records add up to.
type HistoryDay struct {
	Date    string           `json:"date"`
	Status  AttendanceStatus `json:"status"`
	Periods int              `json:"periods"` // period records that day
}

// HistorySummary tallies a student's days; streak is the run of most recent
// days attended (present or late).
type HistorySummary struct {
	Days           int      `json:"days"`
	Present        int      `json:"present"`
	Absent         int      `json:"absent"`
	Late           int      `json:"late"`
	Excused        int      `json:"excused"`
	AttendanceRate *float64 `json:"attendance_rate"`
	Streak         int      `json:"streak"`
}

// StudentSummary identifies the student a history is for.
type StudentSummary struct {
	ID              int64  `json:"id"`
	FullName        string `json:"full_name"`
	AdmissionNumber string `json:"admission_number"`
	ClassName       string `json:"class_name"`
}

// WardItem is a parent's child, offered as a choice on the parent's view.
type WardItem struct {
	StudentID int64   `json:"student_id"`
	FullName  string  `json:"full_name"`
	ClassName *string `json:"class_name"`
}

// HistoryResponse is a student's attendance in a term (or all terms, when the
// institution has no current term).
type HistoryResponse struct {
	Student StudentSummary  `json:"student"`
	Wards   []WardItem      `json:"wards,omitempty"` // parents only
	Term    *TermSummary    `json:"term"`
	Summary HistorySummary  `json:"summary"`
	Days    []HistoryDay    `json:"days"`    // oldest first
	Records []HistoryRecord `json:"records"` // newest first
}

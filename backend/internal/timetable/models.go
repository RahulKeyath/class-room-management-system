package timetable

// CreatePeriodRequest is the payload for adding a period to the institution's
// bell schedule. Times are "HH:MM" in the institution's local time.
type CreatePeriodRequest struct {
	Name         string `json:"name"`
	PeriodNumber int32  `json:"period_number"`
	StartTime    string `json:"start_time"`
	EndTime      string `json:"end_time"`
	IsBreak      bool   `json:"is_break"`
	SortOrder    *int32 `json:"sort_order"` // defaults to period_number
}

// PeriodItem is one period of the institution's bell schedule.
type PeriodItem struct {
	ID           int32  `json:"id"`
	Name         string `json:"name"`
	PeriodNumber int32  `json:"period_number"`
	StartTime    string `json:"start_time"` // "HH:MM"
	EndTime      string `json:"end_time"`   // "HH:MM"
	IsBreak      bool   `json:"is_break"`
	SortOrder    int32  `json:"sort_order"`
	// Classes booked into the period across all terms; only set when the bell
	// schedule itself is listed
	ScheduledClasses *int64 `json:"scheduled_classes,omitempty"`
}

// CreateSlotRequest is the payload for scheduling or rescheduling a class. The
// term is the section's; academic_term_id is only checked against it.
type CreateSlotRequest struct {
	AcademicTermID *int32 `json:"academic_term_id"`
	SectionID      int64  `json:"section_id"`
	DayOfWeek      int16  `json:"day_of_week"` // 1 = Monday … 7 = Sunday
	PeriodID       int32  `json:"period_id"`
	CourseID       int32  `json:"course_id"`
	TeacherID      int64  `json:"teacher_id"` // the teacher's user id
	RoomNumber     string `json:"room_number"`
}

// CheckConflictRequest asks whether a slot could be booked. Fields left out
// (zero) are not checked; exclude_slot_id skips the slot being edited.
type CheckConflictRequest struct {
	SectionID     int64  `json:"section_id"`
	DayOfWeek     int16  `json:"day_of_week"`
	PeriodID      int32  `json:"period_id"`
	TeacherID     int64  `json:"teacher_id"`
	RoomNumber    string `json:"room_number"`
	ExcludeSlotID *int64 `json:"exclude_slot_id"`
}

// Conflict kinds, in the order they are reported.
const (
	ConflictSection = "section"
	ConflictTeacher = "teacher"
	ConflictRoom    = "room"
)

// ConflictItem describes an existing slot that a booking would collide with.
type ConflictItem struct {
	Kind        string `json:"kind"` // "section", "teacher" or "room"
	SlotID      int64  `json:"slot_id"`
	CourseName  string `json:"course_name"`
	ClassName   string `json:"class_name"`
	TeacherName string `json:"teacher_name"`
	RoomNumber  string `json:"room_number"`
	Message     string `json:"message"`
}

// CheckConflictResponse reports which parts of a booking are already taken.
type CheckConflictResponse struct {
	TeacherBusy bool           `json:"teacher_busy"`
	SectionBusy bool           `json:"section_busy"`
	RoomBusy    bool           `json:"room_busy"`
	Conflicts   []ConflictItem `json:"conflicts"`
}

// SlotItem is one scheduled class in a weekly timetable.
type SlotItem struct {
	ID             int64  `json:"id"`
	AcademicTermID int32  `json:"academic_term_id"`
	SectionID      int64  `json:"section_id"`
	DayOfWeek      int16  `json:"day_of_week"`
	PeriodID       int32  `json:"period_id"`
	PeriodName     string `json:"period_name"`
	PeriodNumber   int32  `json:"period_number"`
	StartTime      string `json:"start_time"`
	EndTime        string `json:"end_time"`
	CourseID       int32  `json:"course_id"`
	CourseName     string `json:"course_name"`
	CourseCode     string `json:"course_code"`
	TeacherID      int64  `json:"teacher_id"`
	TeacherName    string `json:"teacher_name"`
	TeacherEmail   string `json:"teacher_email"`
	ClassName      string `json:"class_name"`
	SectionName    string `json:"section_name"`
	GradeName      string `json:"grade_name"`
	GradeCode      string `json:"grade_code"`
	RoomNumber     string `json:"room_number"`
}

// TermSummary identifies the term a timetable belongs to.
type TermSummary struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	IsCurrent bool   `json:"is_current"`
}

// SectionSummary identifies the section a timetable is for.
type SectionSummary struct {
	ID          int64  `json:"id"`
	ClassName   string `json:"class_name"`
	SectionName string `json:"section_name"`
	GradeName   string `json:"grade_name"`
	GradeCode   string `json:"grade_code"`
	RoomNumber  string `json:"room_number"`
}

// TeacherSummary identifies the teacher a timetable is for.
type TeacherSummary struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Title    string `json:"title"`
}

// WardItem is a parent's child, offered as a choice on the parent's timetable.
type WardItem struct {
	StudentID int64   `json:"student_id"`
	FullName  string  `json:"full_name"`
	SectionID *int64  `json:"section_id"`
	ClassName *string `json:"class_name"`
}

// Timetable perspectives.
const (
	PerspectiveSection = "section"
	PerspectiveTeacher = "teacher"
)

// TimetableGridResponse is a weekly timetable with the bell schedule it is laid
// out on. Exactly one of section and teacher is set, matching the perspective.
type TimetableGridResponse struct {
	Perspective string          `json:"perspective"` // "section" or "teacher"
	Term        TermSummary     `json:"term"`
	Section     *SectionSummary `json:"section,omitempty"`
	Teacher     *TeacherSummary `json:"teacher,omitempty"`
	Wards       []WardItem      `json:"wards,omitempty"` // parents only
	Periods     []PeriodItem    `json:"periods"`
	Slots       []SlotItem      `json:"slots"`
}

// DayTimetableResponse is one date of a timetable, laid out on the bell
// schedule. The term is the one whose dates cover the day; when no term does,
// it is null and there are no classes.
type DayTimetableResponse struct {
	Date           string          `json:"date"`        // "YYYY-MM-DD"
	DayOfWeek      int16           `json:"day_of_week"` // 1 = Monday … 7 = Sunday
	DayName        string          `json:"day_name"`
	IsToday        bool            `json:"is_today"`
	ActivePeriodID *int32          `json:"active_period_id,omitempty"` // the period under way, today only
	Perspective    string          `json:"perspective"`
	Term           *TermSummary    `json:"term"`
	Section        *SectionSummary `json:"section,omitempty"`
	Teacher        *TeacherSummary `json:"teacher,omitempty"`
	Wards          []WardItem      `json:"wards,omitempty"` // parents only
	Periods        []PeriodItem    `json:"periods"`
	Slots          []SlotItem      `json:"slots"`
}

// Package scheduling books tests, exams and events into the institution's
// classrooms, exam halls, labs and campus areas (migrations 00027, 00028).
//
// Two modules share it (see Domain): examinations (tests and exams, under
// exams.*, served at /api/v1/exams) and campus events (events and the
// venues, under scheduling.*, at /api/v1/schedules). Each sees its own
// bookings only, while one room is never held by an exam and an event at
// once.
//
// A booking is stored once, with the selectors it is addressed by (grades,
// sections, roles, students or accounts, as announcements); who it is for is
// resolved when each account reads its own schedule. Two confirmed bookings
// of one venue, or of one supervisor, can never overlap: PostgreSQL's
// exclusion constraints decide between concurrent writers, and the service
// answers a collision with the bookings it ran into (ConflictError).
//
// Who may do what is decided by permission, never by role, in each domain
// alike (exams.* for tests and exams, scheduling.* for events):
//
//   - manage books for any audience, assigns any supervisor and changes or
//     deletes anyone's bookings (scheduling.manage also manages venues);
//   - book alone books for the sections and students its account teaches,
//     supervised by itself or no one, and changes or deletes only its own;
//   - view reads the board and venue availability;
//   - self reads the account's own schedule (its classes', its wards', its
//     duties).
package scheduling

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Event types.
const (
	TypeTest  = "test"
	TypeExam  = "exam"
	TypeEvent = "event"
)

// EventTypes lists every event type.
var EventTypes = []string{TypeTest, TypeExam, TypeEvent}

// Statuses. Only scheduled and completed bookings hold their venue and
// supervisor.
const (
	StatusDraft     = "draft"
	StatusScheduled = "scheduled"
	StatusCancelled = "cancelled"
	StatusCompleted = "completed"
)

// Statuses lists every status.
var Statuses = []string{StatusDraft, StatusScheduled, StatusCancelled, StatusCompleted}

// Audiences: what a booking's selectors name (as announcements').
const (
	AudienceSchool      = "school"
	AudienceRoles       = "roles"
	AudienceGrades      = "grades"
	AudienceSections    = "sections"
	AudienceIndividuals = "individuals"
)

// Audiences lists every audience.
var Audiences = []string{AudienceSchool, AudienceRoles, AudienceGrades, AudienceSections, AudienceIndividuals}

// Recipient groups: who, of those the selectors name, a booking is for.
const (
	RecipientsStudentsAndParents = "students_and_parents"
	RecipientsStudents           = "students"
	RecipientsParents            = "parents"
	RecipientsAll                = "all"
)

// Target types: what one selector names.
const (
	TargetGrade   = "grade"
	TargetSection = "section"
	TargetRole    = "role"
	TargetStudent = "student"
	TargetUser    = "user"
)

// Venue types.
const (
	VenueClassroom  = "classroom"
	VenueExamHall   = "exam_hall"
	VenueLab        = "lab"
	VenueAuditorium = "auditorium"
	VenueGround     = "ground"
	VenueLibrary    = "library"
	VenueOther      = "other"
)

// VenueTypes lists every venue type.
var VenueTypes = []string{VenueClassroom, VenueExamHall, VenueLab, VenueAuditorium, VenueGround, VenueLibrary, VenueOther}

// Venue statuses.
const (
	VenueActive   = "active"
	VenueInactive = "inactive"
)

// Conflict kinds. Venue and supervisor conflicts block a confirmed booking;
// the others are advisories.
const (
	ConflictVenue      = "venue"
	ConflictSupervisor = "supervisor"
	ConflictAudience   = "audience"
	ConflictTimetable  = "timetable"
	ConflictCapacity   = "capacity"
)

const (
	// MaxTitleLen is scheduled_events.title's length, in characters.
	MaxTitleLen = 160
	// MaxDescriptionLen bounds a description, in characters.
	MaxDescriptionLen = 4000
	// MaxReasonLen is scheduled_events.cancellation_reason's length.
	MaxReasonLen = 255
	// MaxDuration bounds one booking (chk_scheduled_events_window).
	MaxDuration = 14 * 24 * time.Hour
	// MaxWindow bounds an availability or schedule window.
	MaxWindow = 31 * 24 * time.Hour
	// MaxTargets bounds a booking's selectors.
	MaxTargets = 50
	// MaxPageSize bounds a page of a schedule.
	MaxPageSize = 100
	// DefaultPageSize is a page's size when none is asked for.
	DefaultPageSize = 25
	// maxBookingsInWindow bounds the bookings availability returns.
	maxBookingsInWindow = 5000
	// maxSearchLen bounds a search term.
	maxSearchLen = 100
	// pickerLimit bounds the people a target search returns.
	pickerLimit = 25
	// maxOffsetMinutes bounds a UTC offset (UTC-14:00 to UTC+14:00).
	maxOffsetMinutes = 14 * 60
)

// Venue field lengths (the venues table's).
const (
	maxVenueNameLen     = 100
	maxVenueCodeLen     = 50
	maxVenueBuildingLen = 80
	maxVenueFloorLen    = 40
	maxVenueNotesLen    = 500
	maxVenueCapacity    = 50000
)

var (
	// ErrNotFound is returned for a booking or venue that does not exist, is
	// another institution's, or is not one the account may see.
	ErrNotFound = errors.New("not found")
	// ErrForbiddenScope is returned when an account books for, supervises or
	// changes what its permissions do not reach.
	ErrForbiddenScope = errors.New("outside your scheduling scope")
	// ErrInvalidTarget is returned for a selector, course, assessment or
	// supervisor naming nothing the institution has, or nothing active.
	ErrInvalidTarget = errors.New("invalid reference")
	// ErrValidation is returned for a malformed booking, venue or filter.
	ErrValidation = errors.New("invalid request")
	// ErrVenueInactive is returned when an inactive venue is newly booked.
	ErrVenueInactive = errors.New("venue is inactive")
	// ErrVenueInUse is returned when a venue with upcoming bookings is deactivated.
	ErrVenueInUse = errors.New("venue is in use")
	// ErrDuplicateVenue is returned for a venue code the institution already has.
	ErrDuplicateVenue = errors.New("a venue with this code already exists")
	// ErrInvalidState is returned for a change a booking's status does not
	// allow (editing a cancelled one, completing a draft).
	ErrInvalidState = errors.New("invalid booking state")
	// ErrConflict is what every ConflictError is: a confirmed booking would
	// double-book its venue or supervisor.
	ErrConflict = errors.New("scheduling conflict")
)

// ConflictError is a booking refused because it would double-book its venue
// or supervisor, with the bookings it ran into.
type ConflictError struct {
	Message   string
	Conflicts []ConflictItem
}

func (e *ConflictError) Error() string { return e.Message }

// Unwrap makes errors.Is(err, ErrConflict) hold.
func (e *ConflictError) Unwrap() error { return ErrConflict }

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

func forbidden(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrForbiddenScope, fmt.Sprintf(format, args...))
}

func badRef(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidTarget, fmt.Sprintf(format, args...))
}

// oneOf is "a, b or c".
func oneOf(values []string) string {
	if len(values) <= 1 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

// ── Venues ──────────────────────────────────────────────────────────

// Venue is a classroom, exam hall, lab or campus area.
type Venue struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	VenueType string `json:"venue_type"`
	Building  string `json:"building"`
	Floor     string `json:"floor"`
	Capacity  int32  `json:"capacity"`
	Notes     string `json:"notes"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// VenueInput is a venue as its manager writes it. Updates replace every
// field; an empty code is derived from the name.
type VenueInput struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	VenueType string `json:"venue_type"`
	Building  string `json:"building"`
	Floor     string `json:"floor"`
	Capacity  int32  `json:"capacity"`
	Notes     string `json:"notes"`
}

// VenueStatusInput is PATCH /schedules/venues/{id}/status.
type VenueStatusInput struct {
	Status string `json:"status"`
}

// VenueFilter narrows the venue list. Status "" is active ones; "all" every one.
type VenueFilter struct {
	Status    string
	VenueType string
	Search    string
}

// VenueBooking is one confirmed booking of a venue, as availability shows it.
// One of a domain the account does not browse is redacted: its title reads
// ReservedExamination or ReservedCampusEvent.
type VenueBooking struct {
	ID        int64  `json:"id"`
	EventType string `json:"event_type"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	StartsAt  string `json:"starts_at"`
	EndsAt    string `json:"ends_at"`
	Redacted  bool   `json:"redacted,omitempty"`
}

// VenueAvailabilityItem is an active venue and its confirmed bookings in a window.
type VenueAvailabilityItem struct {
	Venue    Venue          `json:"venue"`
	Bookings []VenueBooking `json:"bookings"`
}

// VenueAvailability is every active venue's bookings in [From, To).
type VenueAvailability struct {
	From   string                  `json:"from"`
	To     string                  `json:"to"`
	Venues []VenueAvailabilityItem `json:"venues"`
	// Truncated says the window held more bookings than were returned
	Truncated bool `json:"truncated"`
}

// ── Bookings ────────────────────────────────────────────────────────

// TargetRef is one selector of a booking: a grade, section, role, student or
// account, by id. Label names it in responses.
type TargetRef struct {
	Type  string `json:"type"`
	ID    int64  `json:"id"`
	Label string `json:"label,omitempty"`
}

// ScheduleInput is a booking as its author writes it. Updates replace every
// field. StartsAt and EndsAt are RFC 3339 with the author's own UTC offset,
// whose local day and times the timetable is checked against.
type ScheduleInput struct {
	EventType   string `json:"event_type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	VenueID     int64  `json:"venue_id"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
	// Status is draft or scheduled (the default)
	Status         string      `json:"status"`
	AudienceType   string      `json:"audience_type"`
	RecipientGroup string      `json:"recipient_group"`
	Targets        []TargetRef `json:"targets"`
	AcademicTermID *int32      `json:"academic_term_id"`
	CourseID       *int32      `json:"course_id"`
	AssessmentID   *int64      `json:"assessment_id"`
	// SupervisorUserID assigns an invigilator or person in charge; without
	// the domain's manage permission, only the author themselves
	SupervisorUserID *int64 `json:"supervisor_user_id"`
	// NotifyRecipients raises (or updates) the booking's alert when it is
	// confirmed; absent is true. A draft never notifies.
	NotifyRecipients *bool `json:"notify_recipients"`
}

// StatusInput is PATCH /{module}/{id}/status: scheduled (confirm a draft),
// completed or cancelled.
type StatusInput struct {
	Status           string `json:"status"`
	Reason           string `json:"reason"`
	NotifyRecipients *bool  `json:"notify_recipients"`
}

// CancelInput is POST /{module}/{id}/cancel.
type CancelInput struct {
	Reason           string `json:"reason"`
	NotifyRecipients *bool  `json:"notify_recipients"`
}

// VenueSummary is a booking's venue.
type VenueSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Code      string `json:"code"`
	VenueType string `json:"venue_type"`
	Building  string `json:"building"`
	Floor     string `json:"floor"`
	Capacity  int32  `json:"capacity"`
	Status    string `json:"status"`
}

// ScheduledEventItem is a booking as every list and detail shows it.
type ScheduledEventItem struct {
	ID          int64  `json:"id"`
	EventType   string `json:"event_type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	// StartsAt and EndsAt are RFC 3339 UTC, to the millisecond
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	// UTCOffsetMinutes is the author's offset when it was written
	UTCOffsetMinutes int32        `json:"utc_offset_minutes"`
	Venue            VenueSummary `json:"venue"`
	AudienceType     string       `json:"audience_type"`
	RecipientGroup   string       `json:"recipient_group"`
	Targets          []TargetRef  `json:"targets"`
	AcademicTermID   *int32       `json:"academic_term_id"`
	CourseID         *int32       `json:"course_id"`
	CourseName       string       `json:"course_name"`
	AssessmentID     *int64       `json:"assessment_id"`
	AssessmentTitle  string       `json:"assessment_title"`
	SupervisorUserID *int64       `json:"supervisor_user_id"`
	SupervisorName   string       `json:"supervisor_name"`
	CreatedByUserID  *int64       `json:"created_by_user_id"`
	CreatedByName    string       `json:"created_by_name"`
	CancelledAt      *string      `json:"cancelled_at"`
	// CancellationReason is the reason given, "" for none
	CancellationReason string `json:"cancellation_reason"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	// CanEdit is whether the account may edit, complete or cancel it
	CanEdit bool `json:"can_edit"`
	// CanDelete is whether the account may delete it for good (never once
	// completed)
	CanDelete bool `json:"can_delete"`
}

// ScheduledEventPage is a page of bookings in time order.
type ScheduledEventPage struct {
	Items      []ScheduledEventItem `json:"items"`
	NextCursor string               `json:"next_cursor,omitempty"`
	HasMore    bool                 `json:"has_more"`
}

// WardItem is one of a guardian's wards, for the schedule's ward picker.
type WardItem struct {
	StudentID int64  `json:"student_id"`
	FullName  string `json:"full_name"`
	ClassName string `json:"class_name"`
}

// MySchedulePage is a page of an account's own schedule. A guardian's wards
// are listed, with the one shown (WardID, nil for all of them).
type MySchedulePage struct {
	Items      []ScheduledEventItem `json:"items"`
	NextCursor string               `json:"next_cursor,omitempty"`
	HasMore    bool                 `json:"has_more"`
	Wards      []WardItem           `json:"wards"`
	WardID     *int64               `json:"ward_id"`
}

// ScheduleFilter narrows the schedule board.
type ScheduleFilter struct {
	EventType string
	Status    string
	VenueID   *int64
	CourseID  *int32
	Search    string
	// From and To keep bookings overlapping [From, To]; either may be nil
	From   *time.Time
	To     *time.Time
	Cursor string
	Limit  int
}

// MyScheduleFilter narrows an account's own schedule.
type MyScheduleFilter struct {
	EventType string
	Status    string
	// WardID shows one of a guardian's wards alone
	WardID *int64
	From   *time.Time
	To     *time.Time
	Cursor string
	Limit  int
}

// ── Conflicts ───────────────────────────────────────────────────────

// ConflictCheckRequest is POST /{module}/check-conflicts: a booking as it
// would be written (ExcludeEventID: the booking being edited).
type ConflictCheckRequest struct {
	ScheduleInput
	ExcludeEventID *int64 `json:"exclude_event_id"`
}

// ConflictItem is one thing a booking runs into.
type ConflictItem struct {
	// Kind is venue, supervisor, audience, timetable or capacity
	Kind     string `json:"conflict_kind"`
	Blocking bool   `json:"blocking"`
	Message  string `json:"message"`
	// The booking run into (venue, supervisor and audience conflicts)
	EventID   *int64 `json:"event_id,omitempty"`
	EventType string `json:"event_type,omitempty"`
	Title     string `json:"title,omitempty"`
	StartsAt  string `json:"starts_at,omitempty"`
	EndsAt    string `json:"ends_at,omitempty"`
	VenueName string `json:"venue_name,omitempty"`
	// Redacted: the booking run into is of a domain the account does not
	// browse, so its title only says it is reserved
	Redacted bool `json:"redacted,omitempty"`
	// The timetable class run into (timetable conflicts): its local times
	SectionName string `json:"section_name,omitempty"`
	CourseName  string `json:"course_name,omitempty"`
	PeriodName  string `json:"period_name,omitempty"`
	LocalStart  string `json:"local_start,omitempty"`
	LocalEnd    string `json:"local_end,omitempty"`
}

// ConflictReport is what a booking would run into: conflicts that refuse a
// confirmed booking, and advisories that only warn.
type ConflictReport struct {
	BlockingConflicts []ConflictItem `json:"blocking_conflicts"`
	Advisories        []ConflictItem `json:"advisories"`
	ExpectedHeadcount int64          `json:"expected_headcount"`
	VenueCapacity     int32          `json:"venue_capacity"`
}

// ── The exam summary ────────────────────────────────────────────────

// Exam summary scopes.
const (
	// SummaryBoard is the examination board's figures (the institution's, or
	// a booker's own bookings)
	SummaryBoard = "board"
	// SummarySelf is the account's own exams (its classes', its wards')
	SummarySelf = "self"
)

// ExamSummary is GET /exams/summary: the figures heading the exams page.
// "Today" is the viewer's day, at the UTC offset it asks with.
type ExamSummary struct {
	// RoleScope is board or self
	RoleScope     string `json:"role_scope"`
	UpcomingCount int64  `json:"upcoming_count"`
	TodayCount    int64  `json:"today_count"`
	ThisWeekCount int64  `json:"this_week_count"`
	// DraftCount is the board's drafts (the account's own unless managing);
	// always 0 in self scope
	DraftCount     int64 `json:"draft_count"`
	CompletedCount int64 `json:"completed_count"`
	// HallsBookedToday is the venues the board's sessions hold today; 0 in
	// self scope
	HallsBookedToday int64 `json:"halls_booked_today"`
	// NextExam is the account's own next confirmed test or exam (under way,
	// or the next to start), for an account with a schedule of its own
	NextExam *ScheduledEventItem `json:"next_exam,omitempty"`
}

// ── The composer's pickers ──────────────────────────────────────────

// TargetOption is something a booking may be addressed to, linked to or
// supervised by. An assessment also names its course, grade and section (if
// it is one section's), so picking it can fill them in.
type TargetOption struct {
	Type      string `json:"type"`
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	Detail    string `json:"detail"`
	CourseID  *int32 `json:"course_id,omitempty"`
	GradeID   *int32 `json:"grade_id,omitempty"`
	SectionID *int64 `json:"section_id,omitempty"`
}

// TargetCatalogResponse is what the composer offers. Scope "institution"
// (the domain's manage permission) is everything; "teaching" is the sections and students
// the account teaches, supervised by itself. Students, users and supervisors
// are the matches of a search, empty without one; assessments are a
// course's, with course_id, and for exams without one those of every active
// course.
type TargetCatalogResponse struct {
	Scope       string         `json:"scope"`
	Grades      []TargetOption `json:"grades"`
	Sections    []TargetOption `json:"sections"`
	Roles       []TargetOption `json:"roles"`
	Students    []TargetOption `json:"students"`
	Users       []TargetOption `json:"users"`
	Courses     []TargetOption `json:"courses"`
	Assessments []TargetOption `json:"assessments"`
	Supervisors []TargetOption `json:"supervisors"`
}

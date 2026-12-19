// Package homework is homework and assignments, the work learners hand in
// and its grading, and the library of learning resources shared with them
// (migration 00029, served at /api/v1/homework).
//
// An assignment or resource is stored once, with the few selectors it is
// addressed by (grades, sections or students); who it is for is resolved
// when a learner reads. A learner's submission row is written when the
// learner first saves or hands in work, never when the assignment is
// published, so publishing to a whole grade costs as much as to one learner.
//
// Files are uploaded first (pending, visible to their uploader alone) and
// attached by the assignment, submission or resource that references them;
// their bytes are kept by a storage.Store, never in the database. Who may
// download a file is decided by what it is attached to.
//
// Who may do what is decided by permission, never by role:
//
//   - homework.manage sets homework and shares resources with any audience,
//     and changes, grades or deletes anyone's;
//   - homework.teach does so for the sections and students its account
//     teaches, and changes and grades only its own;
//   - homework.view reads the institution's board and library;
//   - homework.submit hands in the account's own work, as an enrolled learner;
//   - homework.self reads the account's (or its wards') homework, feedback
//     and resources. A guardian never submits a ward's work.
package homework

import (
	"errors"
	"fmt"
	"time"
)

// Assignment types.
const (
	TypeHomework   = "homework"
	TypeAssignment = "assignment"
	TypeProject    = "project"
	TypeWorksheet  = "worksheet"
)

// AssignmentTypes lists every assignment type.
var AssignmentTypes = []string{TypeHomework, TypeAssignment, TypeProject, TypeWorksheet}

// Audiences: what an item's selectors name. Assignments are never
// school-wide.
const (
	AudienceSchool      = "school"
	AudienceGrades      = "grades"
	AudienceSections    = "sections"
	AudienceIndividuals = "individuals"
)

// Target types: what one selector names.
const (
	TargetGrade   = "grade"
	TargetSection = "section"
	TargetStudent = "student"
)

// Submission modes: what an assignment takes.
const (
	ModeFileOrText = "file_or_text"
	ModeFileOnly   = "file_only"
	ModeTextOnly   = "text_only"
	ModeNone       = "no_submission"
)

// SubmissionModes lists every submission mode.
var SubmissionModes = []string{ModeFileOrText, ModeFileOnly, ModeTextOnly, ModeNone}

// Assignment statuses. Only published and closed ones reach learners; only
// published ones take work.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusClosed    = "closed"
	StatusArchived  = "archived"
)

// AssignmentStatuses lists every assignment status.
var AssignmentStatuses = []string{StatusDraft, StatusPublished, StatusClosed, StatusArchived}

// Submission statuses.
const (
	SubmissionDraft       = "draft"
	SubmissionSubmitted   = "submitted"
	SubmissionResubmitted = "resubmitted"
	SubmissionReturned    = "returned"
	SubmissionGraded      = "graded"
)

// Where a learner stands with an assignment (homework_learner_state).
const (
	StatePending   = "pending"
	StateOverdue   = "overdue"
	StateSubmitted = "submitted"
	StateReturned  = "returned"
	StateGraded    = "graded"
	// StateInfo is an assignment that takes no submissions
	StateInfo = "info"
)

// Where one learner of a roster stands (homework_roster). RosterLate is a
// filter only: work handed in late, whatever became of it since.
const (
	RosterMissing   = "missing"
	RosterSubmitted = "submitted"
	RosterLate      = "late"
	RosterReturned  = "returned"
	RosterGraded    = "graded"
)

// RosterStates lists every roster filter.
var RosterStates = []string{RosterMissing, RosterSubmitted, RosterLate, RosterReturned, RosterGraded}

// Resource types.
const (
	ResourceNotes         = "notes"
	ResourceSlides        = "slides"
	ResourceWorksheet     = "worksheet"
	ResourceReading       = "reading"
	ResourceVideoLink     = "video_link"
	ResourceReferenceLink = "reference_link"
	ResourcePastPaper     = "past_paper"
	ResourceOther         = "other"
)

// ResourceTypes lists every resource type.
var ResourceTypes = []string{
	ResourceNotes, ResourceSlides, ResourceWorksheet, ResourceReading,
	ResourceVideoLink, ResourceReferenceLink, ResourcePastPaper, ResourceOther,
}

// Resource statuses.
const (
	ResourceDraft     = "draft"
	ResourcePublished = "published"
	ResourceArchived  = "archived"
)

// Attachment kinds.
const (
	AttachmentFile = "file"
	AttachmentLink = "link"
)

// What a file is attached to (file_objects.owner_kind).
const (
	OwnerAssignment = "assignment"
	OwnerSubmission = "submission"
	OwnerResource   = "resource"
)

// Summary scopes: the board's figures, or a learner's.
const (
	SummaryBoard = "board"
	SummarySelf  = "self"
)

const (
	// MaxTitleLen is a title's length, in characters.
	MaxTitleLen = 160
	// MaxInstructionsLen bounds an assignment's instructions.
	MaxInstructionsLen = 20000
	// MaxDescriptionLen bounds a resource's description.
	MaxDescriptionLen = 5000
	// MaxTextResponseLen bounds a learner's written response.
	MaxTextResponseLen = 50000
	// MaxFeedbackLen bounds a teacher's feedback.
	MaxFeedbackLen = 5000
	// MaxLabelLen is an attachment label's length.
	MaxLabelLen = 160
	// MaxURLLen is an external link's length.
	MaxURLLen = 500
	// MaxAttachments bounds an assignment's or a submission's attachments.
	MaxAttachments = 5
	// MaxTargets bounds an item's selectors.
	MaxTargets = 50
	// MaxMarks bounds an assignment's marks (homework_assignments.max_marks).
	MaxMarks = 1000
	// MaxPageSize bounds a page.
	MaxPageSize = 100
	// DefaultPageSize is a page's size when none is asked for.
	DefaultPageSize = 25
	// PendingUploadTTL is how long an upload waits to be attached.
	PendingUploadTTL = 24 * time.Hour
	// maxSearchLen bounds a search term.
	maxSearchLen = 100
	// pickerLimit bounds the students a target search returns.
	pickerLimit = 25
	// maxOffsetMinutes bounds a UTC offset (UTC-14:00 to UTC+14:00).
	maxOffsetMinutes = 14 * 60
	// purgeBatch bounds the expired uploads one upload purges.
	purgeBatch = 50
)

var (
	// ErrNotFound is returned for anything that does not exist, is another
	// institution's, or is not the account's to see.
	ErrNotFound = errors.New("not found")
	// ErrForbidden is returned when an account sets homework for, grades or
	// changes what its permissions do not reach.
	ErrForbidden = errors.New("outside your homework scope")
	// ErrValidation is returned for a malformed request.
	ErrValidation = errors.New("invalid request")
	// ErrInvalidTarget is returned for a selector, course, term or file that
	// names nothing the account may use.
	ErrInvalidTarget = errors.New("invalid reference")
	// ErrInvalidState is returned for a change the item's state does not
	// allow (handing in to a closed assignment, past its deadline, changing
	// graded work).
	ErrInvalidState = errors.New("not allowed in the current state")
	// ErrTooLarge is returned for an upload over the size limit.
	ErrTooLarge = errors.New("file is too large")
	// ErrQuotaExceeded is returned when an upload would take the
	// institution's files past its storage quota.
	ErrQuotaExceeded = errors.New("the institution's storage quota is used up")
	// ErrStorage is returned when the file store fails.
	ErrStorage = errors.New("file storage is unavailable")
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

// ── Requests ───────────────────────────────────────────────────────

// TargetRef is one selector: a grade, section or student (Label filled in
// on reads).
type TargetRef struct {
	Type  string `json:"type"`
	ID    int64  `json:"id"`
	Label string `json:"label,omitempty"`
}

// AttachmentInput is one file (an upload's id) or one http(s) link.
type AttachmentInput struct {
	FileObjectID *int64 `json:"file_object_id,omitempty"`
	ExternalURL  string `json:"external_url,omitempty"`
	Label        string `json:"label,omitempty"`
}

// AssignmentInput is an assignment as written by its author.
type AssignmentInput struct {
	Title          string      `json:"title"`
	Instructions   string      `json:"instructions"`
	AssignmentType string      `json:"assignment_type"`
	CourseID       int32       `json:"course_id"`
	AcademicTermID *int32      `json:"academic_term_id"`
	AudienceType   string      `json:"audience_type"`
	Targets        []TargetRef `json:"targets"`
	// DueAt is RFC 3339 with the author's own UTC offset, which alerts word it in
	DueAt                string            `json:"due_at"`
	AllowLateSubmissions *bool             `json:"allow_late_submissions"`
	LateCutoffAt         *string           `json:"late_cutoff_at"`
	SubmissionMode       string            `json:"submission_mode"`
	MaxMarks             *float64          `json:"max_marks"`
	Status               string            `json:"status"`
	Attachments          []AttachmentInput `json:"attachments"`
	// NotifyRecipients (default true) raises the assignment's alert on publishing
	NotifyRecipients *bool `json:"notify_recipients"`
}

// StatusInput changes an assignment's status.
type StatusInput struct {
	Status string `json:"status"`
}

// Submission actions.
const (
	ActionSubmit = "submit"
	ActionDraft  = "draft"
)

// SubmissionInput is a learner's work: saved as a draft, or handed in
// (the default).
type SubmissionInput struct {
	Action       string            `json:"action"`
	TextResponse string            `json:"text_response"`
	Attachments  []AttachmentInput `json:"attachments"`
}

// Grading actions.
const (
	ActionGrade  = "grade"
	ActionReturn = "return"
)

// GradeInput grades a submission, or returns it for another attempt.
type GradeInput struct {
	Action          string   `json:"action"`
	MarksAwarded    *float64 `json:"marks_awarded"`
	TeacherFeedback string   `json:"teacher_feedback"`
}

// ResourceInput is a learning resource as written by its author: a file, a
// link, or both.
type ResourceInput struct {
	Title            string      `json:"title"`
	Description      string      `json:"description"`
	ResourceType     string      `json:"resource_type"`
	CourseID         *int32      `json:"course_id"`
	AcademicTermID   *int32      `json:"academic_term_id"`
	AudienceType     string      `json:"audience_type"`
	Targets          []TargetRef `json:"targets"`
	FileObjectID     *int64      `json:"file_object_id"`
	ExternalURL      string      `json:"external_url"`
	Pinned           bool        `json:"pinned"`
	Status           string      `json:"status"`
	NotifyRecipients *bool       `json:"notify_recipients"`
}

// ResourceStatusInput changes a resource's status, its pin, or both.
type ResourceStatusInput struct {
	Status string `json:"status"`
	Pinned *bool  `json:"pinned"`
}

// BoardFilter narrows the homework board.
type BoardFilter struct {
	Status       string
	CourseID     *int32
	SectionID    *int64
	Mine         bool
	NeedsGrading bool
	DueFrom      *time.Time
	DueTo        *time.Time
	Search       string
	Cursor       string
	Limit        int
}

// MyFilter narrows a learner's homework.
type MyFilter struct {
	WardID   *int64
	State    string
	Order    string
	CourseID *int32
	Search   string
	Cursor   string
	Limit    int
}

// RosterFilter narrows an assignment's roster.
type RosterFilter struct {
	State  string
	Search string
	Cursor string
	Limit  int
}

// ResourceFilter narrows the resource library.
type ResourceFilter struct {
	WardID       *int64
	Status       string
	CourseID     *int32
	ResourceType string
	PinnedOnly   bool
	Mine         bool
	Search       string
	Cursor       string
	Limit        int
}

// ── Responses ──────────────────────────────────────────────────────

// AttachmentItem is an attachment as read: a file (its id to download it
// by, never a URL) or a link.
type AttachmentItem struct {
	ID             int64  `json:"id"`
	AttachmentType string `json:"attachment_type"`
	Label          string `json:"label"`
	ExternalURL    string `json:"external_url"`
	FileObjectID   *int64 `json:"file_object_id"`
	FileName       string `json:"file_name"`
	MimeType       string `json:"mime_type"`
	ByteSize       int64  `json:"byte_size"`
}

// SubmissionCounts is how the work handed in to an assignment stands.
type SubmissionCounts struct {
	HandedIn int64 `json:"handed_in"`
	ToGrade  int64 `json:"to_grade"`
	Late     int64 `json:"late"`
	Returned int64 `json:"returned"`
	Graded   int64 `json:"graded"`
}

// MySubmissionSummary is where a learner's own work on an assignment stands.
type MySubmissionSummary struct {
	ID           int64    `json:"id"`
	Status       string   `json:"status"`
	SubmittedAt  *string  `json:"submitted_at"`
	IsLate       bool     `json:"is_late"`
	MarksAwarded *float64 `json:"marks_awarded"`
	HasFeedback  bool     `json:"has_feedback"`
	AttemptCount int32    `json:"attempt_count"`
}

// AssignmentItem is an assignment as the actor sees it.
type AssignmentItem struct {
	ID                   int64            `json:"id"`
	Title                string           `json:"title"`
	Instructions         string           `json:"instructions"`
	AssignmentType       string           `json:"assignment_type"`
	AudienceType         string           `json:"audience_type"`
	CourseID             int32            `json:"course_id"`
	CourseName           string           `json:"course_name"`
	CourseCode           string           `json:"course_code"`
	AcademicTermID       *int32           `json:"academic_term_id"`
	DueAt                string           `json:"due_at"`
	UTCOffsetMinutes     int32            `json:"utc_offset_minutes"`
	AllowLateSubmissions bool             `json:"allow_late_submissions"`
	LateCutoffAt         *string          `json:"late_cutoff_at"`
	SubmissionMode       string           `json:"submission_mode"`
	MaxMarks             *float64         `json:"max_marks"`
	Status               string           `json:"status"`
	PublishedAt          *string          `json:"published_at"`
	CreatedByUserID      *int64           `json:"created_by_user_id"`
	CreatedByName        string           `json:"created_by_name"`
	CreatedAt            string           `json:"created_at"`
	UpdatedAt            string           `json:"updated_at"`
	Targets              []TargetRef      `json:"targets"`
	Attachments          []AttachmentItem `json:"attachments"`
	// Counts is the work handed in (the board, and an author's detail)
	Counts *SubmissionCounts `json:"counts,omitempty"`
	// A learner's feed: where the learner stands, and its work
	LearnerState string               `json:"learner_state,omitempty"`
	MySubmission *MySubmissionSummary `json:"my_submission,omitempty"`
	// What the actor may do with it
	CanEdit   bool `json:"can_edit"`
	CanGrade  bool `json:"can_grade"`
	CanDelete bool `json:"can_delete"`
}

// AssignmentPage is a page of the board.
type AssignmentPage struct {
	Items      []AssignmentItem `json:"items"`
	NextCursor string           `json:"next_cursor"`
	HasMore    bool             `json:"has_more"`
}

// LearnerRef is the learner a feed is read for.
type LearnerRef struct {
	StudentID int64  `json:"student_id"`
	FullName  string `json:"full_name"`
	ClassName string `json:"class_name"`
	// IsSelf: the account's own record, not a ward's
	IsSelf bool `json:"is_self"`
}

// WardItem is one of a guardian's wards, for the picker.
type WardItem struct {
	StudentID int64  `json:"student_id"`
	FullName  string `json:"full_name"`
	ClassName string `json:"class_name"`
}

// MyAssignmentPage is a page of a learner's homework.
type MyAssignmentPage struct {
	Items      []AssignmentItem `json:"items"`
	NextCursor string           `json:"next_cursor"`
	HasMore    bool             `json:"has_more"`
	Learner    *LearnerRef      `json:"learner"`
	Wards      []WardItem       `json:"wards"`
	WardID     *int64           `json:"ward_id"`
}

// SubmissionItem is one learner's work in full.
type SubmissionItem struct {
	ID              int64            `json:"id"`
	AssignmentID    int64            `json:"assignment_id"`
	StudentID       int64            `json:"student_id"`
	StudentName     string           `json:"student_name"`
	AdmissionNumber string           `json:"admission_number"`
	Status          string           `json:"status"`
	TextResponse    string           `json:"text_response"`
	SubmittedAt     *string          `json:"submitted_at"`
	IsLate          bool             `json:"is_late"`
	MarksAwarded    *float64         `json:"marks_awarded"`
	TeacherFeedback string           `json:"teacher_feedback"`
	GradedByUserID  *int64           `json:"graded_by_user_id"`
	GradedByName    string           `json:"graded_by_name"`
	GradedAt        *string          `json:"graded_at"`
	AttemptCount    int32            `json:"attempt_count"`
	CreatedAt       string           `json:"created_at"`
	UpdatedAt       string           `json:"updated_at"`
	Attachments     []AttachmentItem `json:"attachments"`
}

// AssignmentDetail is one assignment: for a learner (or a guardian), with
// the learner's work and whether more may be handed in now.
type AssignmentDetail struct {
	Assignment AssignmentItem  `json:"assignment"`
	Learner    *LearnerRef     `json:"learner"`
	Wards      []WardItem      `json:"wards"`
	Submission *SubmissionItem `json:"submission"`
	// CanSubmit: the actor is the learner, and work may be handed in now
	CanSubmit bool `json:"can_submit"`
	// SubmitBlockedReason says why not, for a learner who cannot
	SubmitBlockedReason string `json:"submit_blocked_reason"`
	// LateNow: work handed in now would be late
	LateNow bool `json:"late_now"`
	// What an upload to it may be (as Options gives them), so a learner's
	// page checks files against the limits configured, not its defaults
	AllowedExtensions []string `json:"allowed_extensions"`
	MaxUploadBytes    int64    `json:"max_upload_bytes"`
	MaxAttachments    int      `json:"max_attachments"`
}

// RosterEntry is one learner of an assignment's roster.
type RosterEntry struct {
	StudentID        int64    `json:"student_id"`
	FullName         string   `json:"full_name"`
	AdmissionNumber  string   `json:"admission_number"`
	ClassName        string   `json:"class_name"`
	SubmissionID     *int64   `json:"submission_id"`
	SubmissionStatus string   `json:"submission_status"`
	State            string   `json:"state"`
	IsLate           bool     `json:"is_late"`
	SubmittedAt      *string  `json:"submitted_at"`
	MarksAwarded     *float64 `json:"marks_awarded"`
	GradedAt         *string  `json:"graded_at"`
	AttemptCount     int32    `json:"attempt_count"`
}

// RosterSummary is a roster's figures.
type RosterSummary struct {
	Expected  int64 `json:"expected"`
	Submitted int64 `json:"submitted"`
	Late      int64 `json:"late"`
	Missing   int64 `json:"missing"`
	Returned  int64 `json:"returned"`
	Graded    int64 `json:"graded"`
}

// RosterPage is a page of an assignment's roster, with its figures.
type RosterPage struct {
	Items      []RosterEntry `json:"items"`
	NextCursor string        `json:"next_cursor"`
	HasMore    bool          `json:"has_more"`
	Summary    RosterSummary `json:"summary"`
}

// FileRef is a resource's file.
type FileRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	ByteSize int64  `json:"byte_size"`
}

// ResourceItem is a learning resource as the actor sees it.
type ResourceItem struct {
	ID              int64       `json:"id"`
	Title           string      `json:"title"`
	Description     string      `json:"description"`
	ResourceType    string      `json:"resource_type"`
	AudienceType    string      `json:"audience_type"`
	CourseID        *int32      `json:"course_id"`
	CourseName      string      `json:"course_name"`
	AcademicTermID  *int32      `json:"academic_term_id"`
	File            *FileRef    `json:"file"`
	ExternalURL     string      `json:"external_url"`
	Pinned          bool        `json:"pinned"`
	Status          string      `json:"status"`
	CreatedByUserID *int64      `json:"created_by_user_id"`
	CreatedByName   string      `json:"created_by_name"`
	CreatedAt       string      `json:"created_at"`
	UpdatedAt       string      `json:"updated_at"`
	Targets         []TargetRef `json:"targets"`
	CanEdit         bool        `json:"can_edit"`
}

// ResourcePage is a page of the library.
type ResourcePage struct {
	Items      []ResourceItem `json:"items"`
	NextCursor string         `json:"next_cursor"`
	HasMore    bool           `json:"has_more"`
	// A learner's library: whose it is
	Learner *LearnerRef `json:"learner,omitempty"`
	Wards   []WardItem  `json:"wards,omitempty"`
	WardID  *int64      `json:"ward_id,omitempty"`
}

// Summary is the figures heading the homework page: the board's, or a
// learner's (RoleScope).
type Summary struct {
	RoleScope string `json:"role_scope"`
	// A learner's
	PendingCount   int64 `json:"pending_count"`
	OverdueCount   int64 `json:"overdue_count"`
	SubmittedCount int64 `json:"submitted_count"`
	GradedCount    int64 `json:"graded_count"`
	ResourcesCount int64 `json:"resources_count"`
	// The board's
	ActiveAssignments  int64 `json:"active_assignments"`
	DueNext7Days       int64 `json:"due_next_7_days"`
	NeedsGrading       int64 `json:"needs_grading"`
	PublishedResources int64 `json:"published_resources"`
	DraftAssignments   int64 `json:"draft_assignments"`
	// Whose a learner's figures are
	Learner *LearnerRef `json:"learner"`
	Wards   []WardItem  `json:"wards"`
	WardID  *int64      `json:"ward_id"`
}

// FileUpload is an upload, pending until something attaches it.
type FileUpload struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mime_type"`
	ByteSize  int64  `json:"byte_size"`
	SHA256    string `json:"sha256"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expires_at"`
	CreatedAt string `json:"created_at"`
}

// TargetOption is one choice of a picker.
type TargetOption struct {
	Type   string `json:"type"`
	ID     int64  `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// Options is what the actor may set homework for and share resources with.
type Options struct {
	// Scope is institution (homework.manage) or teaching
	Scope             string         `json:"scope"`
	CanTargetGrades   bool           `json:"can_target_grades"`
	CanShareSchool    bool           `json:"can_share_school"`
	Courses           []TargetOption `json:"courses"`
	Grades            []TargetOption `json:"grades"`
	Sections          []TargetOption `json:"sections"`
	Students          []TargetOption `json:"students"`
	AllowedExtensions []string       `json:"allowed_extensions"`
	MaxUploadBytes    int64          `json:"max_upload_bytes"`
	MaxAttachments    int            `json:"max_attachments"`
}

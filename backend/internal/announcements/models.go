// Package announcements is the institution's notice board and every
// account's notifications (migration 00024): broadcasts staff write to the
// school, a grade, sections, roles or named people, and the alerts other
// modules raise (results released, a ward marked absent).
//
// A broadcast is stored once, with the selectors it is addressed by; who
// receives it is resolved when each account reads, from its own enrolment,
// wards and role. What an account has read is kept sparsely: a receipt per
// item it opens, and a watermark for "mark all as read". Nothing addressed to
// an account can be hidden from its feed.
//
// Who may write what is decided by permission, never by role:
//
//   - announcements.manage writes to any audience, pins, schedules, and edits
//     or archives anyone's broadcast;
//   - announcements.send alone writes only to the sections and students its
//     account teaches, never pinned, and changes only its own broadcasts;
//   - announcements.read receives them.
package announcements

import (
	"errors"
	"time"
)

// Kinds: who raised an announcement.
const (
	KindAnnouncement    = "announcement"
	KindResultRelease   = "result_release"
	KindAttendanceAlert = "attendance_alert"
	KindSystem          = "system"
)

// Kinds lists every kind.
var Kinds = []string{KindAnnouncement, KindResultRelease, KindAttendanceAlert, KindSystem}

// AlertKinds are the kinds other modules raise: the inbox's "Alerts".
var AlertKinds = []string{KindResultRelease, KindAttendanceAlert, KindSystem}

// Categories.
const (
	CategoryGeneral    = "general"
	CategoryAcademic   = "academic"
	CategoryExam       = "exam"
	CategoryAttendance = "attendance"
	CategoryEvent      = "event"
	CategoryUrgent     = "urgent"
)

// Categories lists every category.
var Categories = []string{CategoryGeneral, CategoryAcademic, CategoryExam, CategoryAttendance, CategoryEvent, CategoryUrgent}

// Priorities.
const (
	PriorityNormal    = "normal"
	PriorityImportant = "important"
	PriorityUrgent    = "urgent"
)

// Priorities lists every priority, least pressing first.
var Priorities = []string{PriorityNormal, PriorityImportant, PriorityUrgent}

// Audiences: what an announcement's selectors name.
const (
	AudienceSchool      = "school"
	AudienceRoles       = "roles"
	AudienceGrades      = "grades"
	AudienceSections    = "sections"
	AudienceIndividuals = "individuals"
)

// Audiences lists every audience.
var Audiences = []string{AudienceSchool, AudienceRoles, AudienceGrades, AudienceSections, AudienceIndividuals}

// Recipient groups: who, of those the selectors name, receives it. A grade
// or section names learners, so reaches them, their guardians or both; a
// role names accounts, so reaches all of them.
const (
	RecipientsStudentsAndParents = "students_and_parents"
	RecipientsStudents           = "students"
	RecipientsParents            = "parents"
	RecipientsAll                = "all"
)

// RecipientGroups lists every recipient group.
var RecipientGroups = []string{RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents, RecipientsAll}

// Target types: what one selector names.
const (
	TargetGrade   = "grade"
	TargetSection = "section"
	TargetRole    = "role"
	TargetStudent = "student"
	TargetUser    = "user"
)

// Stored statuses.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"
)

// Effective states a broadcast is shown in: its status, with a published one
// still to go live scheduled, and one past its expiry expired.
const (
	StateDraft     = "draft"
	StateScheduled = "scheduled"
	StatePublished = "published"
	StateExpired   = "expired"
	StateArchived  = "archived"
)

// States lists the states the broadcast studio filters by.
var States = []string{StateDraft, StateScheduled, StatePublished, StateExpired, StateArchived}

// Feed orders.
const (
	// SortPinned is pinned items first, then newest: the inbox.
	SortPinned = "pinned"
	// SortRecent is newest first, pinned or not: the bell, which a school's
	// standing pinned notices must never fill.
	SortRecent = "recent"
)

// Sorts lists every feed order.
var Sorts = []string{SortPinned, SortRecent}

const (
	// MaxTitleLen is announcements.title's length, in characters.
	MaxTitleLen = 160
	// MaxBodyLen bounds a body, in characters.
	MaxBodyLen = 8000
	// MaxTargets bounds an announcement's selectors.
	MaxTargets = 50
	// MaxPageSize bounds a page of the feed or the studio.
	MaxPageSize = 50
	// DefaultPageSize is a page's size when none is asked for.
	DefaultPageSize = 20
	// UnreadCap is as far as the bell counts; it shows "99+" beyond.
	UnreadCap = 100
	// maxSearchLen bounds a search term.
	maxSearchLen = 100
	// maxScheduleAhead bounds how far ahead a broadcast may be scheduled.
	maxScheduleAhead = 366 * 24 * time.Hour
	// pickerLimit bounds the people a target search returns.
	pickerLimit = 25
)

var (
	// ErrNotFound is returned for an announcement that does not exist, is
	// another institution's, or is not one the account may see.
	ErrNotFound = errors.New("announcement not found")
	// ErrForbiddenScope is returned when an account addresses, pins or
	// changes what its permissions do not reach.
	ErrForbiddenScope = errors.New("outside your announcement scope")
	// ErrInvalidTarget is returned for a selector naming nothing the
	// institution has, or something no longer active.
	ErrInvalidTarget = errors.New("invalid target")
	// ErrValidation is returned for a malformed announcement or filter.
	ErrValidation = errors.New("invalid announcement")
	// ErrArchived is returned when an archived announcement is changed.
	ErrArchived = errors.New("announcement is archived")
)

// TargetRef is one selector of an announcement: a grade, section, role,
// student or account, by id. Label names it in responses.
type TargetRef struct {
	Type  string `json:"type"`
	ID    int64  `json:"id"`
	Label string `json:"label,omitempty"`
}

// AnnouncementInput is a broadcast as its author writes it. Updates replace
// every field.
type AnnouncementInput struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Category string `json:"category"`
	Priority string `json:"priority"`
	// AudienceType says what Targets name; a school-wide one has none
	AudienceType   string      `json:"audience_type"`
	RecipientGroup string      `json:"recipient_group"`
	Targets        []TargetRef `json:"targets"`
	Pinned         bool        `json:"pinned"`
	// Status is draft or published (the default)
	Status string `json:"status"`
	// PublishAt schedules it; absent or past, it goes live at once
	PublishAt *time.Time `json:"publish_at"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// CreateAnnouncementRequest is POST /announcements.
type CreateAnnouncementRequest = AnnouncementInput

// UpdateAnnouncementRequest is PUT /announcements/{id}.
type UpdateAnnouncementRequest = AnnouncementInput

// AnnouncementItem is a broadcast as the studio shows it.
type AnnouncementItem struct {
	ID             int64       `json:"id"`
	Kind           string      `json:"kind"`
	Category       string      `json:"category"`
	Priority       string      `json:"priority"`
	Title          string      `json:"title"`
	Body           string      `json:"body"`
	AudienceType   string      `json:"audience_type"`
	RecipientGroup string      `json:"recipient_group"`
	Targets        []TargetRef `json:"targets"`
	Pinned         bool        `json:"pinned"`
	Status         string      `json:"status"`
	// State is the status as it stands now: draft, scheduled, published,
	// expired or archived
	State        string  `json:"state"`
	PublishAt    string  `json:"publish_at"`
	ExpiresAt    *string `json:"expires_at"`
	ArchivedAt   *string `json:"archived_at"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	AuthorUserID *int64  `json:"author_user_id"`
	AuthorName   string  `json:"author_name"`
	// CanEdit is whether the account may edit or archive it
	CanEdit bool `json:"can_edit"`
	// ReadCount is how many recipients opened it, on a single
	// announcement's detail only
	ReadCount *int64 `json:"read_count,omitempty"`
}

// AnnouncementPage is a page of the studio, newest first.
type AnnouncementPage struct {
	Items      []AnnouncementItem `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
	HasMore    bool               `json:"has_more"`
}

// NotificationItem is one item of an account's feed.
type NotificationItem struct {
	ID             int64   `json:"id"`
	Kind           string  `json:"kind"`
	Category       string  `json:"category"`
	Priority       string  `json:"priority"`
	Title          string  `json:"title"`
	Body           string  `json:"body"`
	AudienceType   string  `json:"audience_type"`
	RecipientGroup string  `json:"recipient_group"`
	Pinned         bool    `json:"pinned"`
	PublishAt      string  `json:"publish_at"`
	ExpiresAt      *string `json:"expires_at"`
	// LinkPath is a page of the portal the item is about ("/results"), or
	// the one exam it is about ("/exams?event=42")
	LinkPath   string  `json:"link_path"`
	AuthorName string  `json:"author_name"`
	IsRead     bool    `json:"is_read"`
	ReadAt     *string `json:"read_at"`
}

// NotificationPage is a page of an account's feed: pinned first, then newest.
type NotificationPage struct {
	Items      []NotificationItem `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
	HasMore    bool               `json:"has_more"`
}

// UnreadCountResponse is the bell's figure. Capped means there are at least
// UnreadCap, and the bell shows "99+". LatestUnreadAt is the newest unread
// item's publish_at (absent with none): "mark all as read" up to it reads
// every item counted, however few of them a client has loaded, and nothing
// published after.
type UnreadCountResponse struct {
	Count          int64   `json:"count"`
	Capped         bool    `json:"capped"`
	LatestUnreadAt *string `json:"latest_unread_at,omitempty"`
}

// MarkReadAllRequest marks read every item published up to UpTo (as sent in
// an item's publish_at), or up to now when absent. A later UpTo than now is
// taken as now.
type MarkReadAllRequest struct {
	UpTo *time.Time `json:"up_to"`
}

// MarkReadAllResponse is the account's watermark after marking.
type MarkReadAllResponse struct {
	ReadAllBefore string `json:"read_all_before"`
}

// TargetOption is something a broadcast may be addressed to.
type TargetOption struct {
	Type   string `json:"type"`
	ID     int64  `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// TargetCatalogResponse is what the composer offers. Scope "institution"
// (announcements.manage) is everything; "teaching" is the sections and
// students the account teaches. Students and Users are the matches of a
// search, empty without one.
type TargetCatalogResponse struct {
	Scope    string         `json:"scope"`
	Grades   []TargetOption `json:"grades"`
	Sections []TargetOption `json:"sections"`
	Roles    []TargetOption `json:"roles"`
	Students []TargetOption `json:"students"`
	Users    []TargetOption `json:"users"`
}

// NotificationFilter narrows an account's feed.
type NotificationFilter struct {
	// Sort is SortPinned (the default when empty) or SortRecent
	Sort       string
	UnreadOnly bool
	// Kinds keeps these kinds only; empty is every kind
	Kinds    []string
	Category string
	Search   string
	// From and To keep items published within [From, To]; either may be nil
	From   *time.Time
	To     *time.Time
	Cursor string
	Limit  int
}

// BroadcastFilter narrows the studio's list.
type BroadcastFilter struct {
	// State is draft, scheduled, published (live now), expired or archived;
	// empty is all
	State        string
	Category     string
	AudienceType string
	Search       string
	// From and To keep broadcasts whose publish_at is within [From, To],
	// whatever their state; either may be nil
	From   *time.Time
	To     *time.Time
	Cursor string
	Limit  int
}

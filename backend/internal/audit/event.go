// Package audit keeps each institution's audit trail: an append-only record of
// who did what, from sign-ins and refused requests to every committed change
// of the institution's records (table audit_logs, migration 00022).
//
// Events reach it by one of two paths:
//
//   - LogTx writes a change's event inside the transaction that makes the
//     change, so the two commit, or roll back, together. Every state-changing
//     service method uses it; a batch (a register, a mark sheet) is one event.
//   - AsyncWriter takes security telemetry that has no transaction of its own
//     (sign-ins, throttled sign-ins, requests refused by a route's policy)
//     without ever blocking the request, and writes it in batches.
//
// Who acted, and from where, is read from the request's context: the account
// from the auth middleware, and the request id, address and user agent from
// RequestContext. Passwords, tokens and other secrets never reach the trail
// (SanitizeMap), and no event's details exceed MaxPayloadBytes.
package audit

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Categories: the part of the institution an event belongs to.
const (
	CategoryAuth       = "auth"
	CategoryAccess     = "access"
	CategoryStaff      = "staff"
	CategoryStudents   = "students"
	CategoryAcademics  = "academics"
	CategoryTimetable  = "timetable"
	CategoryAttendance = "attendance"
	CategoryGradebook  = "gradebook"
	CategorySyllabus   = "syllabus"
	// CategoryAnnouncements is broadcasts written, changed and archived
	CategoryAnnouncements = "announcements"
	// CategoryScheduling is venues, and tests, exams and events booked into them
	CategoryScheduling = "scheduling"
	// CategoryHomework is homework, submissions and grading, learning
	// resources, and the files they hold
	CategoryHomework = "homework"
	// CategoryStaffAttendance is the staff register, check-ins, leave and its
	// decisions, substitute cover, and the policy behind them
	CategoryStaffAttendance = "staff_attendance"
	CategorySystem          = "system"
)

// Categories lists every category, in display order.
var Categories = []string{
	CategoryAuth, CategoryAccess, CategoryStaff, CategoryStudents, CategoryAcademics,
	CategoryTimetable, CategoryAttendance, CategoryGradebook, CategorySyllabus, CategoryAnnouncements,
	CategoryScheduling, CategoryHomework, CategoryStaffAttendance, CategorySystem,
}

// Outcomes.
const (
	OutcomeSuccess = "success"
	OutcomeFailure = "failure"
	OutcomeDenied  = "denied"
)

// Outcomes lists every outcome.
var Outcomes = []string{OutcomeSuccess, OutcomeFailure, OutcomeDenied}

// Severities.
const (
	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
)

// Severities lists every severity, least severe first.
var Severities = []string{SeverityInfo, SeverityWarning, SeverityCritical}

// Event is one entry of an institution's audit trail.
type Event struct {
	InstitutionID int32
	Category      string
	// Action names what happened, as "<resource>.<verb>" (role.updated)
	Action string
	// Outcome defaults to success, Severity to info
	Outcome  string
	Severity string

	// The account that acted. Left nil, it is the request's signed-in account.
	ActorUserID   *int64
	ActorRoleID   *int32
	ActorRoleSlug string
	// ActorIdentifier names an actor without an account here (a failed
	// sign-in's email, say)
	ActorIdentifier string

	// What was acted on
	ResourceType  string
	ResourceID    string
	ResourceLabel string

	// Summary is one line a person reads; it defaults to the action
	Summary string
	// Changes is what moved, field by field (see Changes); Metadata is the
	// rest worth keeping. Both are redacted and bounded before they are kept.
	Changes  map[string]any
	Metadata map[string]any

	// Left empty, these are the request's (RequestContext)
	RequestID string
	IPAddress string
	UserAgent string

	// CreatedAt is when an asynchronously written event happened; LogTx
	// stamps its event with the transaction's time instead
	CreatedAt time.Time
}

// The widths of audit_logs' bounded columns, in characters.
const (
	maxCategory        = 32
	maxAction          = 80
	maxRoleSlug        = 50
	maxActorIdentifier = 255
	maxResourceType    = 50
	maxResourceID      = 64
	maxResourceLabel   = 200
	maxRequestID       = 64
	maxIPAddress       = 45
	maxUserAgent       = 255
	maxSummary         = 1000
)

func oneOf(v string, allowed []string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// normalize fits ev to the table: known outcome and severity, a summary, and
// every bounded column cut to its width (on a character boundary), so an
// event can never fail its insert, and with it the change it records.
func normalize(ev Event) Event {
	if !oneOf(ev.Outcome, Outcomes) {
		ev.Outcome = OutcomeSuccess
	}
	if !oneOf(ev.Severity, Severities) {
		ev.Severity = SeverityInfo
	}
	if ev.Category == "" {
		ev.Category = CategorySystem
	}
	ev.Category = Truncate(ev.Category, maxCategory)
	ev.Action = Truncate(ev.Action, maxAction)
	ev.ActorRoleSlug = Truncate(ev.ActorRoleSlug, maxRoleSlug)
	ev.ActorIdentifier = Truncate(ev.ActorIdentifier, maxActorIdentifier)
	ev.ResourceType = Truncate(ev.ResourceType, maxResourceType)
	ev.ResourceID = Truncate(ev.ResourceID, maxResourceID)
	ev.ResourceLabel = Truncate(ev.ResourceLabel, maxResourceLabel)
	ev.RequestID = Truncate(ev.RequestID, maxRequestID)
	ev.IPAddress = Truncate(ev.IPAddress, maxIPAddress)
	ev.UserAgent = Truncate(ev.UserAgent, maxUserAgent)
	if strings.TrimSpace(ev.Summary) == "" {
		ev.Summary = ev.Action
	}
	ev.Summary = Truncate(ev.Summary, maxSummary)
	return ev
}

// Truncate cuts s to at most n characters, never splitting one, and drops
// bytes that are not UTF-8 (PostgreSQL refuses them).
func Truncate(s string, n int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	// NUL is valid UTF-8 but not valid in a PostgreSQL text value
	s = strings.ReplaceAll(s, "\x00", "")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for count := 0; count < n; count++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i]
}

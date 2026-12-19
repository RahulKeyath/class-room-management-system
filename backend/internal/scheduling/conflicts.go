package scheduling

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// The exclusion constraints of migration 00027 and the SQLSTATE they raise.
const (
	exclusionViolation    = "23P01"
	venueExclusion        = "ex_scheduled_events_venue_time"
	supervisorExclusion   = "ex_scheduled_events_supervisor_time"
	uniqueViolation       = "23505"
	venueCodeUniqueness   = "uq_venues_institution_code"
	venueConflictMessage  = "the venue is already booked at that time"
	supervisorConflictMsg = "the supervisor already has a duty at that time"
)

// deadlockDetected is the SQLSTATE of a transaction PostgreSQL aborted to
// break a deadlock.
const deadlockDetected = "40P01"

// bookingAttempts bounds how often a booking's transaction is retried after
// losing a deadlock.
const bookingAttempts = 3

// isDeadlock reports whether err is a deadlock PostgreSQL broke by aborting
// this transaction. Two conflicting bookings inserted at the same instant
// can each wait on the other in the exclusion check; one is aborted so the
// other proceeds. Retried, the loser finds the winner (a conflict).
func isDeadlock(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == deadlockDetected
}

// exclusionOf is the exclusion constraint err violated, if it is one's violation.
func exclusionOf(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == exclusionViolation {
		return pgErr.ConstraintName, true
	}
	return "", false
}

// raced is a write a concurrent booking won: its exclusion constraint refused
// it at insert or update, after the in-transaction check had found nothing.
// The transaction is aborted then, so its conflicts are read after it ends.
type raced struct{ constraint string }

func (r *raced) Error() string { return "booking lost a race for its venue or supervisor" }

// reach is who a booking is for, by selector type.
type reach struct {
	school   bool // the whole school's learners
	allUsers bool // every account (a school-wide booking for everyone)
	grades   []int64
	sections []int64
	students []int64
	roles    []int64
	users    []int64
}

// learners reports whether a booking reaches any students (whose overlapping
// bookings and timetable classes are worth a warning).
func (r reach) learners() bool {
	return r.school || len(r.grades) > 0 || len(r.sections) > 0 || len(r.students) > 0
}

func reachOf(b booking) reach {
	r := reach{grades: []int64{}, sections: []int64{}, students: []int64{}, roles: []int64{}, users: []int64{}}
	if b.audience == AudienceSchool {
		r.allUsers = b.recipients == RecipientsAll
		// A booking for parents alone brings no students to the room
		r.school = !r.allUsers && b.recipients != RecipientsParents
		return r
	}
	studentsCome := b.recipients != RecipientsParents
	for _, t := range b.targets {
		switch t.Type {
		case TargetGrade:
			if studentsCome {
				r.grades = append(r.grades, t.ID)
			}
		case TargetSection:
			if studentsCome {
				r.sections = append(r.sections, t.ID)
			}
		case TargetStudent:
			if studentsCome {
				r.students = append(r.students, t.ID)
			}
		case TargetRole:
			r.roles = append(r.roles, t.ID)
		case TargetUser:
			r.users = append(r.users, t.ID)
		}
	}
	return r
}

// ranInto is a booking another one runs into, as the actor may see it: one
// of a domain the actor does not browse is redacted to its domain alone
// (reservedTitle), its title kept out of the conflict and its message.
type ranInto struct {
	id               int64
	eventType, title string
	starts, ends     pgtype.Timestamptz
	venue            string
	redacted         bool
}

func ranIntoOf(reveal revealer, id int64, eventType, title string, starts, ends pgtype.Timestamptz, venue string) ranInto {
	r := ranInto{id: id, eventType: eventType, title: title, starts: starts, ends: ends, venue: venue}
	if !reveal(eventType) {
		r.title, r.redacted = reservedTitle(eventType), true
	}
	return r
}

// what names the booking run into in a message: its title in quotes, or
// what kind of booking it is when redacted ("a campus event").
func (r ranInto) what() string {
	if r.redacted {
		return article(DomainOf(r.eventType).noun())
	}
	return fmt.Sprintf("%q", r.title)
}

func conflictWith(kind, message string, r ranInto) ConflictItem {
	id := r.id
	return ConflictItem{
		Kind: kind, Blocking: kind == ConflictVenue || kind == ConflictSupervisor, Message: message,
		EventID: &id, EventType: r.eventType, Title: r.title,
		StartsAt: formatTime(r.starts), EndsAt: formatTime(r.ends), VenueName: r.venue, Redacted: r.redacted,
	}
}

// blockingConflicts is the confirmed bookings, of either domain, a booking
// would double-book its venue or supervisor with (excluding the booking
// itself, excludeID), redacted where reveal says so.
func blockingConflicts(ctx context.Context, q *db.Queries, inst int32, b booking, excludeID int64, reveal revealer) ([]ConflictItem, error) {
	out := []ConflictItem{}
	venueRows, err := q.FindOverlappingVenueEvents(ctx, db.FindOverlappingVenueEventsParams{
		InstitutionID: inst, VenueID: b.venueID, ExcludeID: excludeID,
		FromAt: pgTime(b.startsAt), ToAt: pgTime(b.endsAt),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to check venue bookings: %w", err)
	}
	for _, row := range venueRows {
		r := ranIntoOf(reveal, row.ID, row.EventType, row.Title, row.StartsAt, row.EndsAt, row.VenueName)
		out = append(out, conflictWith(ConflictVenue,
			fmt.Sprintf("%s is already booked for %s", r.venue, r.what()), r))
	}
	if b.supervisorID != nil {
		rows, err := q.FindOverlappingSupervisorEvents(ctx, db.FindOverlappingSupervisorEventsParams{
			InstitutionID: inst, SupervisorUserID: *b.supervisorID, ExcludeID: excludeID,
			FromAt: pgTime(b.startsAt), ToAt: pgTime(b.endsAt),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to check supervisor duties: %w", err)
		}
		for _, row := range rows {
			who := row.SupervisorName
			if who == "" {
				who = "The supervisor"
			}
			r := ranIntoOf(reveal, row.ID, row.EventType, row.Title, row.StartsAt, row.EndsAt, row.VenueName)
			out = append(out, conflictWith(ConflictSupervisor,
				fmt.Sprintf("%s is already supervising %s in %s", who, r.what(), r.venue), r))
		}
	}
	return out, nil
}

// conflictError is the error refusing a confirmed booking for conflicts.
func conflictError(conflicts []ConflictItem) *ConflictError {
	msg := venueConflictMessage
	if len(conflicts) > 0 && conflicts[0].Kind == ConflictSupervisor {
		msg = supervisorConflictMsg
	}
	for _, c := range conflicts {
		if c.Kind == ConflictVenue {
			msg = venueConflictMessage
			break
		}
	}
	if conflicts == nil {
		conflicts = []ConflictItem{}
	}
	return &ConflictError{Message: msg, Conflicts: conflicts}
}

// afterRace answers a write a concurrent booking won (err is a *raced):
// the bookings it lost to, read now that the winner has committed.
func (s *Service) afterRace(ctx context.Context, actor Actor, b booking, excludeID int64, err error) error {
	var r *raced
	if !errors.As(err, &r) {
		return err
	}
	conflicts, lookupErr := blockingConflicts(scoped(ctx, actor), s.q, actor.InstitutionID, b, excludeID, revealFor(actor))
	if lookupErr != nil {
		conflicts = nil
	}
	ce := conflictError(conflicts)
	if r.constraint == supervisorExclusion {
		ce.Message = supervisorConflictMsg
	}
	return ce
}

// asRaced turns an exclusion violation into a *raced, leaving other errors be.
func asRaced(err error, what string) error {
	if constraint, ok := exclusionOf(err); ok {
		return &raced{constraint: constraint}
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// isoWeekday is a date's day of the week as timetable_slots keeps it (Monday 1 … Sunday 7).
func isoWeekday(t time.Time) int16 {
	if t.Weekday() == time.Sunday {
		return 7
	}
	return int16(t.Weekday())
}

func clockOf(t time.Time) pgtype.Time {
	us := int64(t.Hour()*3600+t.Minute()*60+t.Second())*1_000_000 + int64(t.Nanosecond()/1000)
	return pgtype.Time{Microseconds: us, Valid: true}
}

func formatClock(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	minutes := t.Microseconds / 60_000_000
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// lastClock is the last microsecond of a day.
var lastClock = pgtype.Time{Microseconds: 24*3600*1_000_000 - 1, Valid: true}

// advisories is what a booking runs into without being refused: overlapping
// bookings (of either domain, redacted where reveal says so) for the same
// learners, the timetable's classes in its local day and times, and more
// people than its venue holds (headcount).
func advisories(ctx context.Context, q *db.Queries, inst int32, b booking, venue db.Venue, excludeID int64, reveal revealer) ([]ConflictItem, int64, error) {
	out := []ConflictItem{}
	r := reachOf(b)

	if r.learners() {
		rows, err := q.FindOverlappingAudienceEvents(ctx, db.FindOverlappingAudienceEventsParams{
			InstitutionID: inst, ExcludeID: excludeID, WholeSchool: r.school,
			GradeIds: r.grades, SectionIds: r.sections, StudentIds: r.students,
			FromAt: pgTime(b.startsAt), ToAt: pgTime(b.endsAt),
		})
		if err != nil {
			return nil, 0, fmt.Errorf("failed to check overlapping bookings: %w", err)
		}
		for _, e := range rows {
			r := ranIntoOf(reveal, e.ID, e.EventType, e.Title, e.StartsAt, e.EndsAt, e.VenueName)
			what := r.what()
			if !r.redacted {
				what = article(e.EventType) + " " + what
			}
			out = append(out, conflictWith(ConflictAudience,
				fmt.Sprintf("The same learners already have %s at that time", what), r))
		}
	}

	timetable, err := timetableAdvisories(ctx, q, inst, b, venue, r)
	if err != nil {
		return nil, 0, err
	}
	out = append(out, timetable...)

	headcount, err := q.CountAudienceHeadcount(ctx, db.CountAudienceHeadcountParams{
		InstitutionID: inst, AllUsers: r.allUsers, WholeSchool: r.school,
		StudentIds: r.students, SectionIds: r.sections, GradeIds: r.grades,
		UserIds: r.users, RoleIds: r.roles,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count the audience: %w", err)
	}
	if headcount > int64(venue.Capacity) {
		out = append(out, ConflictItem{
			Kind:      ConflictCapacity,
			Message:   fmt.Sprintf("About %d people are expected, but %s holds %d", headcount, venue.Name, venue.Capacity),
			VenueName: venue.Name,
		})
	}
	return out, headcount, nil
}

// timetableAdvisories is the timetable's classes held, on the booking's local
// weekday and between its local start and end (the rest of the day, for a
// booking running past midnight), in its venue, for its learners, or taught
// by its supervisor, in the term of its local start date.
func timetableAdvisories(ctx context.Context, q *db.Queries, inst int32, b booking, venue db.Venue, r reach) ([]ConflictItem, error) {
	if b.termID == nil {
		return nil, nil
	}
	sections := []int64{}
	if len(r.grades)+len(r.sections)+len(r.students) > 0 {
		ids, err := q.ResolveAudienceSections(ctx, db.ResolveAudienceSectionsParams{
			InstitutionID: inst, SectionIds: r.sections, GradeIds: r.grades, StudentIds: r.students,
			AcademicTermID: pgOptInt4(b.termID),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to resolve the audience's sections: %w", err)
		}
		sections = ids
	}
	end := lastClock
	if b.localEnd.Format(time.DateOnly) == b.localStart.Format(time.DateOnly) {
		end = clockOf(b.localEnd)
	}
	rows, err := q.FindTimetableSlotOverlaps(ctx, db.FindTimetableSlotOverlapsParams{
		InstitutionID:  inst,
		AcademicTermID: *b.termID,
		DayOfWeek:      isoWeekday(b.localStart),
		StartTime:      clockOf(b.localStart),
		EndTime:        end,
		RoomCodes:      []string{venue.Code, strings.ToUpper(strings.TrimSpace(venue.Name))},
		AllSections:    r.school || r.allUsers,
		SectionIds:     sections,
		TeacherID:      pgOptInt8(b.supervisorID),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to check the timetable: %w", err)
	}
	out := make([]ConflictItem, 0, len(rows))
	for _, s := range rows {
		var why []string
		if s.RoomMatch {
			why = append(why, "in this room")
		}
		if s.SectionMatch {
			why = append(why, "for these learners")
		}
		if s.TeacherMatch {
			why = append(why, "taught by the supervisor")
		}
		where := ""
		if s.RoomNumber != "" {
			where = " in " + s.RoomNumber
		}
		out = append(out, ConflictItem{
			Kind: ConflictTimetable,
			Message: fmt.Sprintf("%s has %s (%s, %s–%s%s) %s",
				s.SectionName, s.CourseName, s.PeriodName, formatClock(s.StartTime), formatClock(s.EndTime), where, strings.Join(why, ", ")),
			SectionName: s.SectionName, CourseName: s.CourseName, PeriodName: s.PeriodName,
			LocalStart: formatClock(s.StartTime), LocalEnd: formatClock(s.EndTime), VenueName: s.RoomNumber,
		})
	}
	return out, nil
}

// article is a noun with its indefinite article: "an exam", "a campus event".
func article(noun string) string {
	if noun != "" && strings.ContainsRune("aeiou", rune(noun[0])) {
		return "an " + noun
	}
	return "a " + noun
}

// CheckConflicts previews what a booking of the domain, as it would be
// written, runs into: conflicts that would refuse it once confirmed (with
// bookings of either domain, those of one the actor does not browse
// redacted), advisories, its expected headcount and its venue's capacity.
// Nothing is written. Editing, the booking itself (ExcludeEventID) is left
// out, and must be one of the domain the actor may change.
func (s *Service) CheckConflicts(ctx context.Context, actor Actor, d Domain, req ConflictCheckRequest) (*ConflictReport, error) {
	b, err := prepare(actor, d, req.ScheduleInput)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	var excludeID int64
	var old *db.ScheduledEvent
	if req.ExcludeEventID != nil {
		row, err := s.q.GetScheduledEventByID(ctx, db.GetScheduledEventByIDParams{ID: *req.ExcludeEventID, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("failed to load booking: %w", err)
		}
		if !d.Allows(row.EventType) {
			return nil, ErrNotFound
		}
		if !mayChange(actor, d, row.CreatedByUserID) {
			if row.Status == StatusDraft {
				// Another account's draft is not even visible (as lockOwned)
				return nil, ErrNotFound
			}
			return nil, forbidden("you can only change bookings you made")
		}
		excludeID = row.ID
		old = &db.ScheduledEvent{SupervisorUserID: row.SupervisorUserID, CourseID: row.CourseID, AssessmentID: row.AssessmentID}
	}
	var kept pgtype.Int8
	if old != nil {
		kept = old.SupervisorUserID
	}
	if err := checkBookerScope(actor, b, kept); err != nil {
		return nil, err
	}
	venue, err := s.q.GetVenueByID(ctx, db.GetVenueByIDParams{ID: b.venueID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, badRef("venue %d not found", b.venueID)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load venue: %w", err)
	}
	if err := validateLinks(ctx, s.q, actor, d, &b, old); err != nil {
		return nil, err
	}
	// Who it is for is held to the actor's scope, so a preview reveals no
	// headcount or bookings beyond it
	if err := validateTargets(ctx, s.q, actor, d, b.targets, nil); err != nil {
		return nil, err
	}
	reveal := revealFor(actor)
	blocking, err := blockingConflicts(ctx, s.q, actor.InstitutionID, b, excludeID, reveal)
	if err != nil {
		return nil, err
	}
	if venue.Status != VenueActive {
		blocking = append([]ConflictItem{{
			Kind: ConflictVenue, Blocking: true, VenueName: venue.Name,
			Message: fmt.Sprintf("%s is inactive and cannot be newly booked", venue.Name),
		}}, blocking...)
	}
	warn, headcount, err := advisories(ctx, s.q, actor.InstitutionID, b, venue, excludeID, reveal)
	if err != nil {
		return nil, err
	}
	return &ConflictReport{
		BlockingConflicts: blocking, Advisories: warn,
		ExpectedHeadcount: headcount, VenueCapacity: venue.Capacity,
	}, nil
}

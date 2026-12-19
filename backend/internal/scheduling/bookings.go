package scheduling

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// bookingTx runs a booking's write in a transaction scoped to the actor's
// institution, retrying it when PostgreSQL aborted it to break a deadlock
// with a concurrent booking (see isDeadlock). fn may run more than once;
// nothing of a rolled-back attempt survives it.
func (s *Service) bookingTx(ctx context.Context, actor Actor, fn func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, fn)
		if err == nil || !isDeadlock(err) || attempt == bookingAttempts {
			return err
		}
	}
}

// lockVenue loads a booking's venue (shared-locked until the write commits),
// refusing an inactive one when it is newly booked.
func lockVenue(ctx context.Context, q *db.Queries, inst int32, id int64, newlyBooked bool) (db.Venue, error) {
	v, err := q.GetVenueForBooking(ctx, db.GetVenueForBookingParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return v, badRef("venue %d not found", id)
	}
	if err != nil {
		return v, fmt.Errorf("failed to load venue: %w", err)
	}
	if newlyBooked && v.Status != VenueActive {
		return v, fmt.Errorf("%w: %s cannot be newly booked", ErrVenueInactive, v.Name)
	}
	return v, nil
}

// lockOwned loads a booking of the domain the actor is about to change or
// delete, locked until the change commits: not found unless it is the
// institution's and of the domain's types, and refused unless the actor may
// change it.
func lockOwned(ctx context.Context, q *db.Queries, actor Actor, d Domain, id int64) (db.ScheduledEvent, error) {
	old, err := q.GetScheduledEventForUpdate(ctx, db.GetScheduledEventForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return old, ErrNotFound
	}
	if err != nil {
		return old, fmt.Errorf("failed to load booking: %w", err)
	}
	if !d.Allows(old.EventType) {
		// The other module's bookings are not reachable from this one
		return old, ErrNotFound
	}
	if !mayChange(actor, d, old.CreatedByUserID) {
		if old.Status == StatusDraft {
			// Another account's draft is not even visible
			return old, ErrNotFound
		}
		return old, forbidden("you can only change bookings you made")
	}
	return old, nil
}

// lockEvent is lockOwned, refused once the booking is cancelled or completed.
func lockEvent(ctx context.Context, q *db.Queries, actor Actor, d Domain, id int64) (db.ScheduledEvent, error) {
	old, err := lockOwned(ctx, q, actor, d, id)
	if err != nil {
		return old, err
	}
	if !isOpen(old.Status) {
		return old, fmt.Errorf("%w: a %s booking can no longer change", ErrInvalidState, old.Status)
	}
	return old, nil
}

// prepare checks a booking as written to the domain: the actor books its
// types, and the booking is of one of them.
func prepare(actor Actor, d Domain, in ScheduleInput) (booking, error) {
	if err := checkDomain(d); err != nil {
		return booking{}, err
	}
	if !canBook(actor, d) {
		return booking{}, forbidden("scheduling a %s needs the %s permission", d.noun(), d.grants().book)
	}
	b, err := normalizeSchedule(in)
	if err != nil {
		return b, err
	}
	return b, checkType(d, b.eventType)
}

// mayWrite refuses an actor who books nothing in the domain.
func mayWrite(actor Actor, d Domain) error {
	if err := checkDomain(d); err != nil {
		return err
	}
	if !canBook(actor, d) {
		return forbidden("scheduling a %s needs the %s permission", d.noun(), d.grants().book)
	}
	return nil
}

// noticeOf is a booking's notice for its recipients, from the booking as it
// now reads.
func noticeOf(actor Actor, item *ScheduledEventItem, b booking, rescheduled bool, reason string) ScheduleNotice {
	n := ScheduleNotice{
		InstitutionID:    actor.InstitutionID,
		EventID:          item.ID,
		EventType:        item.EventType,
		Title:            item.Title,
		Description:      item.Description,
		VenueName:        item.Venue.Name,
		VenueBuilding:    item.Venue.Building,
		VenueFloor:       item.Venue.Floor,
		UTCOffsetMinutes: b.offsetMinutes,
		CourseName:       item.CourseName,
		SupervisorName:   item.SupervisorName,
		AudienceType:     item.AudienceType,
		RecipientGroup:   item.RecipientGroup,
		Rescheduled:      rescheduled,
		Reason:           reason,
		By:               actor.UserID,
	}
	n.StartsAt, _ = time.Parse(time.RFC3339Nano, item.StartsAt)
	n.EndsAt, _ = time.Parse(time.RFC3339Nano, item.EndsAt)
	n.Targets = make([]TargetRef, len(item.Targets))
	for i, t := range item.Targets {
		n.Targets[i] = TargetRef{Type: t.Type, ID: t.ID}
	}
	return n
}

// published tells the publish hook, when there is one, of a confirmed
// booking its recipients are to be told of.
func (s *Service) published(ctx context.Context, q *db.Queries, n ScheduleNotice) error {
	if s.onPublished == nil {
		return nil
	}
	return s.onPublished(ctx, q, n)
}

// Create books a test, exam or event of the domain: confirmed (scheduled,
// the default), which holds its venue and supervisor, or a draft, which
// holds nothing. A confirmed booking that would double-book either, with a
// booking of either domain, is refused with a *ConflictError, whether the
// clash is found before writing or by PostgreSQL's exclusion constraints
// against a concurrent booking.
func (s *Service) Create(ctx context.Context, actor Actor, d Domain, in ScheduleInput) (*ScheduledEventItem, error) {
	b, err := prepare(actor, d, in)
	if err != nil {
		return nil, err
	}
	if err := checkBookerScope(actor, b, nullInt8); err != nil {
		return nil, err
	}
	var item *ScheduledEventItem
	err = s.bookingTx(ctx, actor, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		venue, err := lockVenue(ctx, q, actor.InstitutionID, b.venueID, true)
		if err != nil {
			return err
		}
		if err := validateTargets(ctx, q, actor, d, b.targets, nil); err != nil {
			return err
		}
		if err := validateLinks(ctx, q, actor, d, &b, nil); err != nil {
			return err
		}
		if b.status == StatusScheduled {
			conflicts, err := blockingConflicts(ctx, q, actor.InstitutionID, b, 0, revealFor(actor))
			if err != nil {
				return err
			}
			if len(conflicts) > 0 {
				return conflictError(conflicts)
			}
		}
		id, err := q.CreateScheduledEvent(ctx, db.CreateScheduledEventParams{
			InstitutionID:    actor.InstitutionID,
			AcademicTermID:   pgOptInt4(b.termID),
			EventType:        b.eventType,
			Title:            b.title,
			Description:      b.description,
			VenueID:          b.venueID,
			StartsAt:         pgTime(b.startsAt),
			EndsAt:           pgTime(b.endsAt),
			UtcOffsetMinutes: b.offsetMinutes,
			Status:           b.status,
			AudienceType:     b.audience,
			RecipientGroup:   b.recipients,
			CourseID:         pgOptInt4(b.courseID),
			AssessmentID:     pgOptInt8(b.assessmentID),
			SupervisorUserID: pgOptInt8(b.supervisorID),
			CreatedByUserID:  actor.UserID,
		})
		if err != nil {
			return asRaced(err, "create booking")
		}
		if err := insertTargets(ctx, q, actor.InstitutionID, id, b.targets); err != nil {
			return err
		}
		if item, err = loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		if b.status == StatusScheduled && b.notify {
			if err := s.published(ctx, q, noticeOf(actor, item, b, false, "")); err != nil {
				return err
			}
		}
		verb := "Scheduled"
		if b.status == StatusDraft {
			verb = "Drafted"
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.created",
			Severity:      severityOf(b),
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: b.title,
			Summary:       fmt.Sprintf("%s %s %q in %s, %s", verb, b.eventType, b.title, venue.Name, whenOf(b)),
			Metadata:      metadataOf(b),
		})
	})
	if err != nil {
		return nil, s.afterRace(ctx, actor, b, 0, err)
	}
	return item, nil
}

// Update replaces a draft's or a confirmed booking's details, audience and
// time. A confirmed booking stays confirmed (cancel it instead), and a draft
// may be confirmed by it. Its type may change within the domain (a test to
// an exam), never to the other's. Without the domain's manage permission,
// only the actor's own bookings, within its scope.
func (s *Service) Update(ctx context.Context, actor Actor, d Domain, id int64, in ScheduleInput) (*ScheduledEventItem, error) {
	b, err := prepare(actor, d, in)
	if err != nil {
		return nil, err
	}
	var item *ScheduledEventItem
	err = s.bookingTx(ctx, actor, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockEvent(ctx, q, actor, d, id)
		if err != nil {
			return err
		}
		if old.Status == StatusScheduled && b.status == StatusDraft {
			return fmt.Errorf("%w: a confirmed booking cannot go back to draft; cancel it instead", ErrInvalidState)
		}
		if err := checkBookerScope(actor, b, old.SupervisorUserID); err != nil {
			return err
		}
		newlyBooked := b.status == StatusScheduled && (old.Status == StatusDraft || old.VenueID != b.venueID)
		venue, err := lockVenue(ctx, q, actor.InstitutionID, b.venueID, newlyBooked)
		if err != nil {
			return err
		}
		before, err := q.ListScheduledEventTargets(ctx, db.ListScheduledEventTargetsParams{EventID: id, InstitutionID: actor.InstitutionID})
		if err != nil {
			return fmt.Errorf("failed to list booking targets: %w", err)
		}
		existing := make(map[string]bool, len(before))
		beforeKeys := make([]string, len(before))
		for i, t := range before {
			beforeKeys[i] = targetKey(TargetRef{Type: t.TargetType, ID: t.TargetID})
			existing[beforeKeys[i]] = true
		}
		if err := validateTargets(ctx, q, actor, d, b.targets, existing); err != nil {
			return err
		}
		if err := validateLinks(ctx, q, actor, d, &b, &old); err != nil {
			return err
		}
		if b.status == StatusScheduled {
			conflicts, err := blockingConflicts(ctx, q, actor.InstitutionID, b, id, revealFor(actor))
			if err != nil {
				return err
			}
			if len(conflicts) > 0 {
				return conflictError(conflicts)
			}
		}
		if _, err := q.UpdateScheduledEvent(ctx, db.UpdateScheduledEventParams{
			ID:               id,
			InstitutionID:    actor.InstitutionID,
			AcademicTermID:   pgOptInt4(b.termID),
			EventType:        b.eventType,
			Title:            b.title,
			Description:      b.description,
			VenueID:          b.venueID,
			StartsAt:         pgTime(b.startsAt),
			EndsAt:           pgTime(b.endsAt),
			UtcOffsetMinutes: b.offsetMinutes,
			Status:           b.status,
			AudienceType:     b.audience,
			RecipientGroup:   b.recipients,
			CourseID:         pgOptInt4(b.courseID),
			AssessmentID:     pgOptInt8(b.assessmentID),
			SupervisorUserID: pgOptInt8(b.supervisorID),
		}); err != nil {
			return asRaced(err, "update booking")
		}
		if err := replaceTargets(ctx, q, actor.InstitutionID, id, b.targets); err != nil {
			return err
		}
		if item, err = loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		rescheduled := !old.StartsAt.Time.Equal(b.startsAt) || !old.EndsAt.Time.Equal(b.endsAt) || old.VenueID != b.venueID
		if b.status == StatusScheduled && b.notify {
			// Confirming a draft is news, not a change of plan
			if err := s.published(ctx, q, noticeOf(actor, item, b, rescheduled && old.Status == StatusScheduled, "")); err != nil {
				return err
			}
		}
		afterKeys := make([]string, len(b.targets))
		for i, t := range b.targets {
			afterKeys[i] = targetKey(t)
		}
		changes := audit.Changes{}.
			Set("event_type", old.EventType, b.eventType).
			Set("title", old.Title, b.title).
			Set("venue_id", old.VenueID, b.venueID).
			Set("starts_at", formatTime(old.StartsAt), b.startsAt.Format(time.RFC3339Nano)).
			Set("ends_at", formatTime(old.EndsAt), b.endsAt.Format(time.RFC3339Nano)).
			Set("status", old.Status, b.status).
			Set("audience_type", old.AudienceType, b.audience).
			Set("recipient_group", old.RecipientGroup, b.recipients).
			Set("course_id", optInt4(old.CourseID), b.courseID).
			Set("assessment_id", optInt8(old.AssessmentID), b.assessmentID).
			Set("supervisor_user_id", optInt8(old.SupervisorUserID), b.supervisorID).
			List("targets", beforeKeys, afterKeys)
		if old.Description != b.description {
			changes["description"] = map[string]any{"changed": true}
		}
		summary := fmt.Sprintf("Edited %s %q (%s in %s, %s)", b.eventType, b.title, b.status, venue.Name, whenOf(b))
		if rescheduled && old.Status == StatusScheduled {
			summary = fmt.Sprintf("Rescheduled %s %q to %s in %s", b.eventType, b.title, whenOf(b), venue.Name)
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.updated",
			Severity:      severityOf(b),
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: b.title,
			Summary:       summary,
			Changes:       changes,
			Metadata:      metadataOf(b),
		})
	})
	if err != nil {
		return nil, s.afterRace(ctx, actor, b, id, err)
	}
	return item, nil
}

// SetStatus moves a booking on: a draft to scheduled (confirming it, which
// may be refused for conflicts) or cancelled, a confirmed booking to
// completed (once it has started) or cancelled. Nothing else changes a
// booking's status; a cancelled or completed one never changes again.
func (s *Service) SetStatus(ctx context.Context, actor Actor, d Domain, id int64, in StatusInput) (*ScheduledEventItem, error) {
	switch strings.TrimSpace(in.Status) {
	case StatusCancelled:
		return s.Cancel(ctx, actor, d, id, CancelInput{Reason: in.Reason, NotifyRecipients: in.NotifyRecipients})
	case StatusScheduled:
		return s.confirm(ctx, actor, d, id, in.NotifyRecipients == nil || *in.NotifyRecipients)
	case StatusCompleted:
		return s.complete(ctx, actor, d, id)
	default:
		return nil, invalid("status must be scheduled, completed or cancelled")
	}
}

// bookingOf is a stored booking as the write paths hold one.
func bookingOf(e db.ScheduledEvent) booking {
	zone := zoneOf(e.UtcOffsetMinutes)
	return booking{
		eventType: e.EventType, title: e.Title, description: e.Description, venueID: e.VenueID,
		startsAt: e.StartsAt.Time.UTC(), endsAt: e.EndsAt.Time.UTC(),
		localStart: e.StartsAt.Time.In(zone), localEnd: e.EndsAt.Time.In(zone),
		offsetMinutes: e.UtcOffsetMinutes, status: e.Status,
		audience: e.AudienceType, recipients: e.RecipientGroup,
		termID: optInt4(e.AcademicTermID), courseID: optInt4(e.CourseID),
		assessmentID: optInt8(e.AssessmentID), supervisorID: optInt8(e.SupervisorUserID),
	}
}

// confirm turns a draft into a confirmed booking.
func (s *Service) confirm(ctx context.Context, actor Actor, d Domain, id int64, notify bool) (*ScheduledEventItem, error) {
	if err := mayWrite(actor, d); err != nil {
		return nil, err
	}
	var item *ScheduledEventItem
	var b booking
	err := s.bookingTx(ctx, actor, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockEvent(ctx, q, actor, d, id)
		if err != nil {
			return err
		}
		if old.Status != StatusDraft {
			return fmt.Errorf("%w: only a draft can be confirmed", ErrInvalidState)
		}
		b = bookingOf(old)
		b.status = StatusScheduled
		venue, err := lockVenue(ctx, q, actor.InstitutionID, old.VenueID, true)
		if err != nil {
			return err
		}
		conflicts, err := blockingConflicts(ctx, q, actor.InstitutionID, b, id, revealFor(actor))
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return conflictError(conflicts)
		}
		if _, err := q.SetScheduledEventStatus(ctx, db.SetScheduledEventStatusParams{ID: id, InstitutionID: actor.InstitutionID, Status: StatusScheduled}); err != nil {
			return asRaced(err, "confirm booking")
		}
		if item, err = loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		if notify {
			if err := s.published(ctx, q, noticeOf(actor, item, b, false, "")); err != nil {
				return err
			}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.updated",
			Severity:      audit.SeverityInfo,
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Confirmed %s %q in %s, %s", old.EventType, old.Title, venue.Name, whenOf(b)),
			Changes:       audit.Changes{}.Set("status", StatusDraft, StatusScheduled),
			Metadata:      map[string]any{"notify_recipients": notify},
		})
	})
	if err != nil {
		return nil, s.afterRace(ctx, actor, b, id, err)
	}
	return item, nil
}

// complete marks a confirmed booking that has started as held.
func (s *Service) complete(ctx context.Context, actor Actor, d Domain, id int64) (*ScheduledEventItem, error) {
	if err := mayWrite(actor, d); err != nil {
		return nil, err
	}
	var item *ScheduledEventItem
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockEvent(ctx, q, actor, d, id)
		if err != nil {
			return err
		}
		if old.Status != StatusScheduled {
			return fmt.Errorf("%w: only a confirmed booking can be completed", ErrInvalidState)
		}
		if old.StartsAt.Time.After(s.now()) {
			return fmt.Errorf("%w: a booking can only be completed once it has started", ErrInvalidState)
		}
		if _, err := q.SetScheduledEventStatus(ctx, db.SetScheduledEventStatusParams{ID: id, InstitutionID: actor.InstitutionID, Status: StatusCompleted}); err != nil {
			return fmt.Errorf("failed to complete booking: %w", err)
		}
		if item, err = loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.completed",
			Severity:      audit.SeverityInfo,
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Marked %s %q completed", old.EventType, old.Title),
			Changes:       audit.Changes{}.Set("status", StatusScheduled, StatusCompleted),
		})
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// Cancel calls off a draft or a confirmed booking, freeing its venue and
// supervisor. A confirmed booking's recipients are told (unless
// NotifyRecipients is false), with the reason given.
func (s *Service) Cancel(ctx context.Context, actor Actor, d Domain, id int64, in CancelInput) (*ScheduledEventItem, error) {
	if err := mayWrite(actor, d); err != nil {
		return nil, err
	}
	reason, err := cleanText("reason", in.Reason, MaxReasonLen, false)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(reason, "\r\n") {
		return nil, invalid("reason must be a single line")
	}
	notify := in.NotifyRecipients == nil || *in.NotifyRecipients
	var item *ScheduledEventItem
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockEvent(ctx, q, actor, d, id)
		if err != nil {
			return err
		}
		if _, err := q.CancelScheduledEvent(ctx, db.CancelScheduledEventParams{ID: id, InstitutionID: actor.InstitutionID, Reason: reason}); err != nil {
			return fmt.Errorf("failed to cancel booking: %w", err)
		}
		if item, err = loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		wasConfirmed := old.Status == StatusScheduled
		if wasConfirmed && notify && s.onCancelled != nil {
			if err := s.onCancelled(ctx, q, noticeOf(actor, item, bookingOf(old), true, reason)); err != nil {
				return err
			}
		}
		severity := audit.SeverityInfo
		if wasConfirmed {
			severity = audit.SeverityWarning
		}
		summary := fmt.Sprintf("Cancelled %s %q (was %s)", old.EventType, old.Title, old.Status)
		if reason != "" {
			summary += ": " + reason
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.cancelled",
			Severity:      severity,
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       summary,
			Changes:       audit.Changes{}.Set("status", old.Status, StatusCancelled),
			Metadata:      map[string]any{"reason": reason, "notify_recipients": notify && wasConfirmed},
		})
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// Delete removes a booking of the domain for good: a draft, a confirmed
// booking (freeing its venue and supervisor) or a cancelled one, never a
// completed one, which is the record of what was held. Whatever alert was
// raised for it is retracted in the same transaction (the delete hook), so
// no notification points at a booking that is gone; to tell its recipients
// it is off, cancel it instead. Without the domain's manage permission, only
// the actor's own bookings.
func (s *Service) Delete(ctx context.Context, actor Actor, d Domain, id int64) error {
	if err := mayWrite(actor, d); err != nil {
		return err
	}
	return tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockOwned(ctx, q, actor, d, id)
		if err != nil {
			return err
		}
		if old.Status == StatusCompleted {
			return fmt.Errorf("%w: a completed booking is kept as the record of what was held, and cannot be deleted", ErrInvalidState)
		}
		labels, err := labelsFor(ctx, q, actor.InstitutionID, []int64{id})
		if err != nil {
			return err
		}
		targets := make([]string, len(labels[id]))
		for i, t := range labels[id] {
			targets[i] = targetKey(t)
		}
		if s.onDeleted != nil {
			if err := s.onDeleted(ctx, q, actor.InstitutionID, id); err != nil {
				return err
			}
		}
		n, err := q.DeleteScheduledEvent(ctx, db.DeleteScheduledEventParams{ID: id, InstitutionID: actor.InstitutionID})
		if err != nil {
			return fmt.Errorf("failed to delete booking: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		b := bookingOf(old)
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.event.deleted",
			Severity:      audit.SeverityWarning,
			ResourceType:  "scheduled_event",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Deleted %s %q (was %s, %s)", old.EventType, old.Title, old.Status, whenOf(b)),
			Metadata: map[string]any{
				"title":         old.Title,
				"event_type":    old.EventType,
				"prior_status":  old.Status,
				"venue_id":      old.VenueID,
				"starts_at":     formatTime(old.StartsAt),
				"ends_at":       formatTime(old.EndsAt),
				"audience_type": old.AudienceType,
				"targets":       targets,
				"targets_count": len(targets),
			},
		})
	})
}

// severityOf is how a booking's change reads in the audit trail: one for
// the whole school, or an exam, is a warning.
func severityOf(b booking) string {
	if b.audience == AudienceSchool || b.eventType == TypeExam {
		return audit.SeverityWarning
	}
	return audit.SeverityInfo
}

// whenOf is a booking's time in its author's zone: "Mon 7 Dec 2026, 09:00–11:00 UTC+05:30".
func whenOf(b booking) string {
	if b.localStart.Format(time.DateOnly) == b.localEnd.Format(time.DateOnly) {
		return fmt.Sprintf("%s, %s–%s %s", b.localStart.Format("Mon 2 Jan 2006"),
			b.localStart.Format("15:04"), b.localEnd.Format("15:04"), offsetLabel(b.offsetMinutes))
	}
	return fmt.Sprintf("%s – %s %s", b.localStart.Format("Mon 2 Jan 2006 15:04"),
		b.localEnd.Format("Mon 2 Jan 2006 15:04"), offsetLabel(b.offsetMinutes))
}

func metadataOf(b booking) map[string]any {
	targets := make([]string, len(b.targets))
	for i, t := range b.targets {
		targets[i] = targetKey(t)
	}
	m := map[string]any{
		"event_type":         b.eventType,
		"status":             b.status,
		"venue_id":           b.venueID,
		"starts_at":          b.startsAt.Format(time.RFC3339Nano),
		"ends_at":            b.endsAt.Format(time.RFC3339Nano),
		"utc_offset_minutes": b.offsetMinutes,
		"audience_type":      b.audience,
		"recipient_group":    b.recipients,
		"targets":            targets,
		"notify_recipients":  b.notify && b.status == StatusScheduled,
		"description_length": utf8.RuneCountInString(b.description),
	}
	if b.supervisorID != nil {
		m["supervisor_user_id"] = *b.supervisorID
	}
	if b.courseID != nil {
		m["course_id"] = *b.courseID
	}
	if b.assessmentID != nil {
		m["assessment_id"] = *b.assessmentID
	}
	return m
}

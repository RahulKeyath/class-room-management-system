package scheduling

import (
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// Domain is one of the two modules that share the bookings table and its
// venues (migration 00028):
//
//   - DomainExams: tests and exams, under exams.* (/api/v1/exams);
//   - DomainEvents: campus events, under scheduling.* (/api/v1/schedules),
//     which also manages the venues.
//
// Every read and write is made in one domain. A domain sees its own types
// only: an id of the other's is not found, and a booking of the other's
// type is refused. The venues and their exclusion constraints stay shared,
// so an exam and an event can never hold one room at once.
type Domain string

const (
	DomainExams  Domain = "exams"
	DomainEvents Domain = "events"
)

// domainGrants are the permissions of one domain, from its own schedule up.
type domainGrants struct {
	self, view, book, manage rbac.Permission
}

var grantsOf = map[Domain]domainGrants{
	DomainExams:  {self: rbac.ExamsSelf, view: rbac.ExamsView, book: rbac.ExamsBook, manage: rbac.ExamsManage},
	DomainEvents: {self: rbac.SchedulingSelf, view: rbac.SchedulingView, book: rbac.SchedulingBook, manage: rbac.SchedulingManage},
}

var typesOf = map[Domain][]string{
	DomainExams:  {TypeTest, TypeExam},
	DomainEvents: {TypeEvent},
}

// DomainOf is the domain a booking of an event type belongs to: tests and
// exams are examinations; anything else is a campus event.
func DomainOf(eventType string) Domain {
	if eventType == TypeTest || eventType == TypeExam {
		return DomainExams
	}
	return DomainEvents
}

// Types is the event types of the domain (none for an unknown domain).
func (d Domain) Types() []string { return slices.Clone(typesOf[d]) }

// Allows reports whether a booking of the event type belongs to the domain.
func (d Domain) Allows(eventType string) bool { return slices.Contains(typesOf[d], eventType) }

func (d Domain) valid() bool { _, ok := grantsOf[d]; return ok }

// grants is the domain's permissions; an unknown domain's are empty, which
// grant nothing (fail closed).
func (d Domain) grants() domainGrants { return grantsOf[d] }

// noun is how a domain's bookings are named in messages.
func (d Domain) noun() string {
	if d == DomainExams {
		return "examination"
	}
	return "campus event"
}

// checkDomain refuses an unknown domain (a programming error).
func checkDomain(d Domain) error {
	if !d.valid() {
		return invalid("unknown scheduling domain %q", d)
	}
	return nil
}

// checkType refuses a booking of a type outside the domain: an event written
// to the exams module, or an exam to the events module.
func checkType(d Domain, eventType string) error {
	if !d.Allows(eventType) {
		return invalid("event_type %q is not allowed here; this endpoint takes %s", eventType, oneOf(d.Types()))
	}
	return nil
}

// canManage reports whether the actor books the domain's types for anyone
// and changes anyone's bookings of them.
func canManage(actor Actor, d Domain) bool { return actor.Has(d.grants().manage) }

// canBook reports whether the actor books the domain's types at all.
func canBook(actor Actor, d Domain) bool {
	g := d.grants()
	return actor.HasAny(g.book, g.manage)
}

// canBrowse reports whether the actor reads the domain's board, venues and
// availability (a booker's board is its own bookings).
func canBrowse(actor Actor, d Domain) bool {
	g := d.grants()
	return actor.HasAny(g.view, g.book, g.manage)
}

// seesWholeBoard reports whether the actor reads every booking of the
// domain's board, not only its own.
func seesWholeBoard(actor Actor, d Domain) bool {
	g := d.grants()
	return actor.HasAny(g.view, g.manage)
}

// hasSchedule reports whether the actor has a schedule of its own in the domain.
func hasSchedule(actor Actor, d Domain) bool {
	g := d.grants()
	return actor.HasAny(g.self, g.view, g.book, g.manage)
}

// mayChange reports whether the actor may edit, complete, cancel or delete a
// booking of the domain written by author: any with the domain's manage
// permission, else its own with the book permission.
func mayChange(actor Actor, d Domain, author pgtype.Int8) bool {
	if canManage(actor, d) {
		return true
	}
	return actor.Has(d.grants().book) && author.Valid && author.Int64 == actor.UserID
}

// Redacted titles: a booking of a domain the actor does not browse holds its
// venue (or supervisor) all the same, but is shown only as reserved.
const (
	ReservedExamination = "Reserved (Examination)"
	ReservedCampusEvent = "Reserved (Campus Event)"
)

// revealer reports whether a booking of an event type may be shown to the
// actor in full: when it browses the booking's domain.
type revealer func(eventType string) bool

func revealFor(actor Actor) revealer {
	return func(eventType string) bool { return canBrowse(actor, DomainOf(eventType)) }
}

// reservedTitle is what a redacted booking of an event type is called.
func reservedTitle(eventType string) string {
	if DomainOf(eventType) == DomainExams {
		return ReservedExamination
	}
	return ReservedCampusEvent
}

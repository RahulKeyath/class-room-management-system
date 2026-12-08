package scheduling

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// demoOffsetMinutes is the demo institutions' UTC offset (UTC+05:30).
const demoOffsetMinutes = 330

type demoVenue struct {
	name, code, venueType, building, floor string
	capacity                               int32
}

var demoVenues = []demoVenue{
	{"Main Exam Hall", "EXAM-HALL", VenueExamHall, "Academic Block", "Ground", 200},
	{"Auditorium", "AUDITORIUM", VenueAuditorium, "Arts Block", "Ground", 500},
	{"Sports Ground", "GROUND", VenueGround, "Campus", "", 2000},
	{"Library Reading Room", "LIBRARY", VenueLibrary, "Academic Block", "First", 60},
}

// SeedDemoSchedules gives the demo institutions (by domain) a few campus
// venues and, while they have no booking at all, an upcoming exam for their
// lowest grade and a school-wide sports day, returning how many bookings it
// created. Seeding spans institutions, so it runs outside row-level security.
func (s *Service) SeedDemoSchedules(ctx context.Context, domains []string) (int64, error) {
	return s.seedDemoSchedules(tenant.System(ctx), domains, s.now())
}

func (s *Service) seedDemoSchedules(ctx context.Context, domains []string, now time.Time) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	targets, err := q.ListDemoSchedulingTargets(ctx, domains)
	if err != nil {
		return 0, fmt.Errorf("failed to list demo scheduling targets: %w", err)
	}
	var created int64
	zone := zoneOf(demoOffsetMinutes)
	local := now.In(zone)
	day := func(days, hour int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+days, hour, 0, 0, 0, zone).UTC()
	}
	for _, t := range targets {
		ids := make(map[string]int64, len(demoVenues))
		for _, v := range demoVenues {
			id, err := q.UpsertDemoVenue(ctx, db.UpsertDemoVenueParams{
				InstitutionID: t.InstitutionID, Name: v.name, Code: v.code, VenueType: v.venueType,
				Building: v.building, Floor: v.floor, Capacity: v.capacity,
			})
			if err != nil {
				return 0, fmt.Errorf("failed to seed venue %s: %w", v.code, err)
			}
			ids[v.code] = id
		}
		if t.AdminID == 0 {
			continue
		}
		term := pgtype.Int4{Int32: t.AcademicTermID, Valid: true}
		book := func(eventType, title, desc, venue, audience, recipients string, starts, ends time.Time, targets []TargetRef) error {
			id, err := q.CreateScheduledEvent(ctx, db.CreateScheduledEventParams{
				InstitutionID: t.InstitutionID, AcademicTermID: term, EventType: eventType,
				Title: title, Description: desc, VenueID: ids[venue],
				StartsAt: pgTime(starts), EndsAt: pgTime(ends), UtcOffsetMinutes: demoOffsetMinutes,
				Status: StatusScheduled, AudienceType: audience, RecipientGroup: recipients,
				CreatedByUserID: t.AdminID,
			})
			if err != nil {
				return fmt.Errorf("failed to seed %q: %w", title, err)
			}
			created++
			return insertTargets(ctx, q, t.InstitutionID, id, targets)
		}
		if t.GradeID > 0 {
			if err := book(TypeExam, "Mid-term Examination", "Bring your admit card and two pens. Doors open 15 minutes early.",
				"EXAM-HALL", AudienceGrades, RecipientsStudentsAndParents, day(7, 9), day(7, 11),
				[]TargetRef{{Type: TargetGrade, ID: t.GradeID}}); err != nil {
				return 0, err
			}
		}
		if err := book(TypeEvent, "Annual Sports Day", "Track and field events for every house. Parents are welcome.",
			"GROUND", AudienceSchool, RecipientsAll, day(10, 8), day(10, 13), nil); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit demo schedules: %w", err)
	}
	return created, nil
}

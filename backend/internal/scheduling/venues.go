package scheduling

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

func toVenue(v db.Venue) Venue {
	return Venue{
		ID: v.ID, Name: v.Name, Code: v.Code, VenueType: v.VenueType, Building: v.Building,
		Floor: v.Floor, Capacity: v.Capacity, Notes: v.Notes, Status: v.Status,
		CreatedAt: formatTime(v.CreatedAt), UpdatedAt: formatTime(v.UpdatedAt),
	}
}

// codeRune reports whether r may appear in a venue code.
func codeRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -_./#", r)
}

// NormalizeVenueCode is a venue's code as it is kept and matched against a
// timetable's room numbers: trimmed, upper-cased, its inner spaces single.
// An empty code is derived from the name, keeping only what a code may hold.
func NormalizeVenueCode(code, name string) (string, error) {
	raw := strings.TrimSpace(code)
	derived := raw == ""
	if derived {
		raw = strings.Map(func(r rune) rune {
			if codeRune(r) {
				return r
			}
			return -1
		}, name)
	}
	out := strings.ToUpper(strings.Join(strings.Fields(raw), " "))
	switch {
	case out == "":
		return "", invalid("code is required")
	case len([]rune(out)) > maxVenueCodeLen:
		if derived {
			return strings.TrimSpace(string([]rune(out)[:maxVenueCodeLen])), nil
		}
		return "", invalid("code must be at most %d characters", maxVenueCodeLen)
	}
	for _, r := range out {
		if !codeRune(r) {
			return "", invalid("code may hold letters, digits, spaces and - _ . / # only")
		}
	}
	return out, nil
}

// normalizeVenue checks a venue as written and completes it.
func normalizeVenue(in VenueInput) (db.CreateVenueParams, error) {
	var p db.CreateVenueParams
	var err error
	if p.Name, err = cleanText("name", in.Name, maxVenueNameLen, true); err != nil {
		return p, err
	}
	if strings.ContainsAny(p.Name, "\r\n") {
		return p, invalid("name must be a single line")
	}
	if p.Code, err = NormalizeVenueCode(in.Code, p.Name); err != nil {
		return p, err
	}
	if p.VenueType = orDefault(in.VenueType, VenueClassroom); !slices.Contains(VenueTypes, p.VenueType) {
		return p, invalid("venue_type must be %s", oneOf(VenueTypes))
	}
	if p.Building, err = cleanText("building", in.Building, maxVenueBuildingLen, false); err != nil {
		return p, err
	}
	if p.Floor, err = cleanText("floor", in.Floor, maxVenueFloorLen, false); err != nil {
		return p, err
	}
	if p.Notes, err = cleanText("notes", in.Notes, maxVenueNotesLen, false); err != nil {
		return p, err
	}
	if in.Capacity <= 0 || in.Capacity > maxVenueCapacity {
		return p, invalid("capacity must be between 1 and %d", maxVenueCapacity)
	}
	p.Capacity = in.Capacity
	return p, nil
}

// asDuplicate turns a clash of venue codes into ErrDuplicateVenue.
func asDuplicate(err error, code, what string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == venueCodeUniqueness {
		return fmt.Errorf("%w: %s", ErrDuplicateVenue, code)
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// ListVenues is the institution's venues by name, for an actor browsing
// either domain (they share them): active ones unless the filter asks for
// inactive ones or all.
func (s *Service) ListVenues(ctx context.Context, actor Actor, d Domain, f VenueFilter) ([]Venue, error) {
	if err := checkDomain(d); err != nil {
		return nil, err
	}
	if !canBrowse(actor, d) {
		return nil, forbidden("venues need the %s permission", d.grants().view)
	}
	status := f.Status
	switch status {
	case "":
		status = VenueActive
	case "all":
		status = ""
	case VenueActive, VenueInactive:
	default:
		return nil, invalid("status must be active, inactive or all")
	}
	if f.VenueType != "" && !slices.Contains(VenueTypes, f.VenueType) {
		return nil, invalid("venue_type must be %s", oneOf(VenueTypes))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListVenues(scoped(ctx, actor), db.ListVenuesParams{
		InstitutionID: actor.InstitutionID, Status: status, VenueType: f.VenueType, Search: search,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list venues: %w", err)
	}
	out := make([]Venue, len(rows))
	for i, v := range rows {
		out[i] = toVenue(v)
	}
	return out, nil
}

// CreateVenue adds a classroom, hall, lab or area, active. Venues are
// managed with scheduling.manage, for both domains.
func (s *Service) CreateVenue(ctx context.Context, actor Actor, in VenueInput) (*Venue, error) {
	if !canManage(actor, DomainEvents) {
		return nil, forbidden("managing venues needs the %s permission", rbac.SchedulingManage)
	}
	p, err := normalizeVenue(in)
	if err != nil {
		return nil, err
	}
	p.InstitutionID = actor.InstitutionID
	var out Venue
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		v, err := q.CreateVenue(ctx, p)
		if err != nil {
			return asDuplicate(err, p.Code, "create venue")
		}
		out = toVenue(v)
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.venue.created",
			ResourceType:  "venue",
			ResourceID:    audit.ID(v.ID),
			ResourceLabel: v.Name,
			Summary:       fmt.Sprintf("Added %s %q (%s), capacity %d", strings.ReplaceAll(v.VenueType, "_", " "), v.Name, v.Code, v.Capacity),
			Metadata: map[string]any{
				"code": v.Code, "venue_type": v.VenueType, "building": v.Building, "floor": v.Floor, "capacity": v.Capacity,
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateVenue replaces a venue's details. Its bookings keep it.
func (s *Service) UpdateVenue(ctx context.Context, actor Actor, id int64, in VenueInput) (*Venue, error) {
	if !canManage(actor, DomainEvents) {
		return nil, forbidden("managing venues needs the %s permission", rbac.SchedulingManage)
	}
	p, err := normalizeVenue(in)
	if err != nil {
		return nil, err
	}
	var out Venue
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := q.GetVenueForUpdate(ctx, db.GetVenueForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load venue: %w", err)
		}
		v, err := q.UpdateVenue(ctx, db.UpdateVenueParams{
			ID: id, InstitutionID: actor.InstitutionID, Name: p.Name, Code: p.Code, VenueType: p.VenueType,
			Building: p.Building, Floor: p.Floor, Capacity: p.Capacity, Notes: p.Notes,
		})
		if err != nil {
			return asDuplicate(err, p.Code, "update venue")
		}
		out = toVenue(v)
		changes := audit.Changes{}.
			Set("name", old.Name, v.Name).
			Set("code", old.Code, v.Code).
			Set("venue_type", old.VenueType, v.VenueType).
			Set("building", old.Building, v.Building).
			Set("floor", old.Floor, v.Floor).
			Set("capacity", old.Capacity, v.Capacity)
		if old.Notes != v.Notes {
			changes["notes"] = map[string]any{"changed": true}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.venue.updated",
			ResourceType:  "venue",
			ResourceID:    audit.ID(id),
			ResourceLabel: v.Name,
			Summary:       fmt.Sprintf("Updated venue %q (%s)", v.Name, v.Code),
			Changes:       changes,
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetVenueStatus activates or deactivates a venue. An inactive venue keeps
// its bookings' history but takes no new booking; one with confirmed
// bookings still to come cannot be deactivated (ErrVenueInUse) until they
// are moved or cancelled.
func (s *Service) SetVenueStatus(ctx context.Context, actor Actor, id int64, in VenueStatusInput) (*Venue, error) {
	if !canManage(actor, DomainEvents) {
		return nil, forbidden("managing venues needs the %s permission", rbac.SchedulingManage)
	}
	status := strings.TrimSpace(in.Status)
	if status != VenueActive && status != VenueInactive {
		return nil, invalid("status must be active or inactive")
	}
	var out Venue
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// Waits for bookings of the venue in flight (they share-lock it)
		old, err := q.GetVenueForUpdate(ctx, db.GetVenueForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to load venue: %w", err)
		}
		if old.Status == status {
			out = toVenue(old)
			return nil
		}
		if status == VenueInactive {
			n, err := q.CountUpcomingVenueBookings(ctx, db.CountUpcomingVenueBookingsParams{InstitutionID: actor.InstitutionID, VenueID: id})
			if err != nil {
				return fmt.Errorf("failed to count upcoming bookings: %w", err)
			}
			if n > 0 {
				return fmt.Errorf("%w: %s has %d upcoming booking(s); move or cancel them first", ErrVenueInUse, old.Name, n)
			}
		}
		v, err := q.SetVenueStatus(ctx, db.SetVenueStatusParams{ID: id, InstitutionID: actor.InstitutionID, Status: status})
		if err != nil {
			return fmt.Errorf("failed to change venue status: %w", err)
		}
		out = toVenue(v)
		verb := "Reactivated"
		if status == VenueInactive {
			verb = "Deactivated"
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryScheduling,
			Action:        "scheduling.venue.status_changed",
			Severity:      audit.SeverityWarning,
			ResourceType:  "venue",
			ResourceID:    audit.ID(id),
			ResourceLabel: v.Name,
			Summary:       fmt.Sprintf("%s venue %q (%s)", verb, v.Name, v.Code),
			Changes:       audit.Changes{}.Set("status", old.Status, v.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Availability is every active venue, by name, with its confirmed bookings
// overlapping [from, to): a window of at most 31 days. A room is shared, so
// the bookings of both domains are listed; those of a domain the actor does
// not browse are redacted to "Reserved (…)", holding their slot all the same.
func (s *Service) Availability(ctx context.Context, actor Actor, d Domain, from, to time.Time) (*VenueAvailability, error) {
	if err := checkDomain(d); err != nil {
		return nil, err
	}
	if !canBrowse(actor, d) {
		return nil, forbidden("venue availability needs the %s permission", d.grants().view)
	}
	from, to = stamp(from), stamp(to)
	if !to.After(from) {
		return nil, invalid("to must be after from")
	}
	if to.Sub(from) > MaxWindow {
		return nil, invalid("the window may span at most 31 days")
	}
	ctx = scoped(ctx, actor)
	venues, err := s.q.ListVenues(ctx, db.ListVenuesParams{InstitutionID: actor.InstitutionID, Status: VenueActive})
	if err != nil {
		return nil, fmt.Errorf("failed to list venues: %w", err)
	}
	bookings, err := s.q.ListVenueBookingsInWindow(ctx, db.ListVenueBookingsInWindowParams{
		InstitutionID: actor.InstitutionID, VenueIds: []int64{},
		FromAt: pgTime(from), ToAt: pgTime(to), RowLimit: maxBookingsInWindow + 1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list bookings: %w", err)
	}
	resp := &VenueAvailability{
		From: from.Format(time.RFC3339Nano), To: to.Format(time.RFC3339Nano),
		Venues: make([]VenueAvailabilityItem, 0, len(venues)),
	}
	if len(bookings) > maxBookingsInWindow {
		bookings, resp.Truncated = bookings[:maxBookingsInWindow], true
	}
	byVenue := make(map[int64][]VenueBooking, len(venues))
	reveal := revealFor(actor)
	for _, b := range bookings {
		vb := VenueBooking{
			ID: b.ID, EventType: b.EventType, Title: b.Title, Status: b.Status,
			StartsAt: formatTime(b.StartsAt), EndsAt: formatTime(b.EndsAt),
		}
		if !reveal(b.EventType) {
			vb.Title, vb.Redacted = reservedTitle(b.EventType), true
		}
		byVenue[b.VenueID] = append(byVenue[b.VenueID], vb)
	}
	for _, v := range venues {
		booked := byVenue[v.ID]
		if booked == nil {
			booked = []VenueBooking{}
		}
		resp.Venues = append(resp.Venues, VenueAvailabilityItem{Venue: toVenue(v), Bookings: booked})
	}
	return resp, nil
}

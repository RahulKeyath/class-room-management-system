package scheduling

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// ScheduleNotice is a booking its recipients are to be told of: confirmed
// (or changed while confirmed), or cancelled.
type ScheduleNotice struct {
	InstitutionID int32
	EventID       int64
	EventType     string
	Title         string
	Description   string
	VenueName     string
	VenueBuilding string
	VenueFloor    string
	StartsAt      time.Time
	EndsAt        time.Time
	// UTCOffsetMinutes is the author's offset, which the alert words times in
	UTCOffsetMinutes int32
	CourseName       string
	SupervisorName   string
	AudienceType     string
	RecipientGroup   string
	Targets          []TargetRef
	// Rescheduled: its time or venue changed since its recipients were told
	Rescheduled bool
	// Reason is a cancellation's reason, "" for none
	Reason string
	// By is the account that made the change
	By int64
}

// ScheduleHook is told of a booking with q bound to the transaction making
// the change, before it commits: an error rolls the change back, so whatever
// the hook writes commits with it or not at all.
type ScheduleHook func(ctx context.Context, q *db.Queries, n ScheduleNotice) error

// DeleteHook is told of a booking about to be deleted for good, as
// ScheduleHook is, inside the transaction deleting it.
type DeleteHook func(ctx context.Context, q *db.Queries, institutionID int32, eventID int64) error

// Service books tests, exams and events into venues. Each method is scoped to
// the actor's institution, taken from its token.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	now  func() time.Time
	// Told of bookings confirmed, cancelled and deleted, inside the
	// transaction that does it (SetOnSchedulePublished,
	// SetOnScheduleCancelled, SetOnScheduleDeleted)
	onPublished, onCancelled ScheduleHook
	onDeleted                DeleteHook
}

// NewService creates the scheduling service backed by the given pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool), now: time.Now}
}

// SetOnSchedulePublished sets the hook told of every booking confirmed, or
// changed while confirmed, with its recipients to be notified. It is set
// once, before the service is used.
func (s *Service) SetOnSchedulePublished(fn ScheduleHook) { s.onPublished = fn }

// SetOnScheduleCancelled sets the hook told of every confirmed booking
// cancelled with its recipients to be notified. It is set once, before the
// service is used.
func (s *Service) SetOnScheduleCancelled(fn ScheduleHook) { s.onCancelled = fn }

// SetOnScheduleDeleted sets the hook told of every booking deleted for good,
// whatever its status, so whatever was raised for it can be retracted. It is
// set once, before the service is used.
func (s *Service) SetOnScheduleDeleted(fn DeleteHook) { s.onDeleted = fn }

// scoped is ctx bound to the actor's institution, so every connection it
// takes reads (under row-level security) that institution's rows alone.
func scoped(ctx context.Context, actor Actor) context.Context {
	return tenant.WithInstitution(ctx, actor.InstitutionID)
}

// stamp is an instant as bookings keep it: UTC, to the millisecond, so it
// survives a round trip through a browser's Date unchanged.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func pgOptTime(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgTime(*t)
}

func pgOptInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func pgOptInt4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func optInt8(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func optInt4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func sameInt8(a *int64, b pgtype.Int8) bool {
	return (a == nil && !b.Valid) || (a != nil && b.Valid && *a == b.Int64)
}

func sameInt4(a *int32, b pgtype.Int4) bool {
	return (a == nil && !b.Valid) || (a != nil && b.Valid && *a == b.Int32)
}

func formatTime(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

func formatOptTime(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := formatTime(t)
	return &s
}

// likePattern is a search term as an ILIKE pattern matching it anywhere.
func likePattern(term string) (string, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return "", nil
	}
	if utf8.RuneCountInString(term) > maxSearchLen {
		return "", invalid("search must be at most %d characters", maxSearchLen)
	}
	return "%" + httpx.LikeEscaper.Replace(term) + "%", nil
}

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultPageSize
	case n > MaxPageSize:
		return MaxPageSize
	default:
		return n
	}
}

// ── Cursors ────────────────────────────────────────────────────────

// pageCursor is where a page of bookings ends: its last item's (starts_at, id).
type pageCursor struct {
	At string `json:"t"`
	ID int64  `json:"i"`
}

func encodeCursor(c pageCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (time.Time, int64, error) {
	var c pageCursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return time.Time{}, 0, invalid("invalid cursor")
	}
	at, err := time.Parse(time.RFC3339Nano, c.At)
	if err != nil || c.ID <= 0 {
		return time.Time{}, 0, invalid("invalid cursor")
	}
	return at, c.ID, nil
}

// ── Validation ─────────────────────────────────────────────────────

// booking is a booking as it will be stored: checked, trimmed and complete.
type booking struct {
	eventType, title, description string
	venueID                       int64
	// startsAt and endsAt are stored (UTC, to the millisecond); localStart
	// and localEnd the same instants at the author's offset
	startsAt, endsAt     time.Time
	localStart, localEnd time.Time
	offsetMinutes        int32
	status               string
	audience, recipients string
	targets              []TargetRef
	termID               *int32
	courseID             *int32
	assessmentID         *int64
	supervisorID         *int64
	notify               bool
}

// targetTypesFor is what an audience's selectors may name.
var targetTypesFor = map[string][]string{
	AudienceSchool:      nil,
	AudienceRoles:       {TargetRole},
	AudienceGrades:      {TargetGrade},
	AudienceSections:    {TargetSection},
	AudienceIndividuals: {TargetStudent, TargetUser},
}

// recipientsFor is the recipient groups an audience may reach, its default
// first (as chk_scheduled_events_audience_recipients).
var recipientsFor = map[string][]string{
	AudienceSchool:      {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents, RecipientsAll},
	AudienceRoles:       {RecipientsAll},
	AudienceGrades:      {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents},
	AudienceSections:    {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents},
	AudienceIndividuals: {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents, RecipientsAll},
}

// cleanText trims s and refuses what PostgreSQL cannot store. An empty value
// is refused when required.
func cleanText(field, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "" && required:
		return "", invalid("%s is required", field)
	case !utf8.ValidString(s) || strings.ContainsRune(s, 0):
		return "", invalid("%s contains invalid characters", field)
	case utf8.RuneCountInString(s) > max:
		return "", invalid("%s must be at most %d characters", field, max)
	}
	return s, nil
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v == "" {
		return def
	}
	return v
}

// parseInstant reads an RFC 3339 time, keeping the offset it was written in.
// The offset must be whole minutes within UTC±14:00.
func parseInstant(field, raw string) (time.Time, int32, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, 0, invalid("%s must be an RFC 3339 time with its UTC offset", field)
	}
	_, offset := t.Zone()
	if offset%60 != 0 || offset/60 > maxOffsetMinutes || offset/60 < -maxOffsetMinutes {
		return time.Time{}, 0, invalid("%s has an invalid UTC offset", field)
	}
	return t, int32(offset / 60), nil
}

// zoneOf is the fixed zone of a UTC offset in minutes.
func zoneOf(offsetMinutes int32) *time.Location {
	return time.FixedZone(offsetLabel(offsetMinutes), int(offsetMinutes)*60)
}

// offsetLabel is "UTC+05:30", "UTC-04:00", or "UTC".
func offsetLabel(offsetMinutes int32) string {
	if offsetMinutes == 0 {
		return "UTC"
	}
	sign, m := '+', offsetMinutes
	if m < 0 {
		sign, m = '-', -m
	}
	return fmt.Sprintf("UTC%c%02d:%02d", sign, m/60, m%60)
}

// normalizeSchedule checks a booking as written and completes it.
func normalizeSchedule(in ScheduleInput) (booking, error) {
	var b booking
	var err error
	if b.eventType = strings.TrimSpace(in.EventType); !slices.Contains(EventTypes, b.eventType) {
		return b, invalid("event_type must be %s", oneOf(EventTypes))
	}
	if b.title, err = cleanText("title", in.Title, MaxTitleLen, true); err != nil {
		return b, err
	}
	if strings.ContainsAny(b.title, "\r\n") {
		return b, invalid("title must be a single line")
	}
	if b.description, err = cleanText("description", in.Description, MaxDescriptionLen, false); err != nil {
		return b, err
	}
	if in.VenueID <= 0 {
		return b, invalid("venue_id is required")
	}
	b.venueID = in.VenueID

	start, offset, err := parseInstant("starts_at", in.StartsAt)
	if err != nil {
		return b, err
	}
	end, _, err := parseInstant("ends_at", in.EndsAt)
	if err != nil {
		return b, err
	}
	b.startsAt, b.endsAt, b.offsetMinutes = stamp(start), stamp(end), offset
	if !b.endsAt.After(b.startsAt) {
		return b, invalid("ends_at must be after starts_at")
	}
	if b.endsAt.Sub(b.startsAt) > MaxDuration {
		return b, invalid("a booking lasts at most 14 days")
	}
	zone := zoneOf(offset)
	b.localStart, b.localEnd = b.startsAt.In(zone), b.endsAt.In(zone)

	if b.status = orDefault(in.Status, StatusScheduled); b.status != StatusDraft && b.status != StatusScheduled {
		return b, invalid("status must be draft or scheduled")
	}
	b.audience = strings.TrimSpace(in.AudienceType)
	allowed, ok := recipientsFor[b.audience]
	if !ok {
		return b, invalid("audience_type must be %s", oneOf(Audiences))
	}
	if b.recipients = orDefault(in.RecipientGroup, allowed[0]); !slices.Contains(allowed, b.recipients) {
		return b, invalid("a %s booking is for %s", b.audience, oneOf(allowed))
	}
	if b.targets, err = normalizeTargets(b.audience, in.Targets); err != nil {
		return b, err
	}
	for field, id := range map[string]*int64{"assessment_id": in.AssessmentID, "supervisor_user_id": in.SupervisorUserID} {
		if id != nil && *id <= 0 {
			return b, invalid("%s must be positive", field)
		}
	}
	for field, id := range map[string]*int32{"course_id": in.CourseID, "academic_term_id": in.AcademicTermID} {
		if id != nil && *id <= 0 {
			return b, invalid("%s must be positive", field)
		}
	}
	b.termID, b.courseID, b.assessmentID, b.supervisorID = in.AcademicTermID, in.CourseID, in.AssessmentID, in.SupervisorUserID
	b.notify = in.NotifyRecipients == nil || *in.NotifyRecipients
	return b, nil
}

func targetKey(t TargetRef) string { return fmt.Sprintf("%s:%d", t.Type, t.ID) }

// normalizeTargets checks an audience's selectors, dropping repeats, in a
// stable order.
func normalizeTargets(audience string, refs []TargetRef) ([]TargetRef, error) {
	types := targetTypesFor[audience]
	if len(types) == 0 {
		if len(refs) > 0 {
			return nil, invalid("a %s booking takes no targets", audience)
		}
		return []TargetRef{}, nil
	}
	seen := make(map[string]bool, len(refs))
	out := make([]TargetRef, 0, len(refs))
	for _, t := range refs {
		t = TargetRef{Type: strings.TrimSpace(t.Type), ID: t.ID}
		if !slices.Contains(types, t.Type) {
			return nil, invalid("a %s booking is addressed to %s", audience, oneOf(types))
		}
		if t.ID <= 0 {
			return nil, invalid("target ids must be positive")
		}
		if !seen[targetKey(t)] {
			seen[targetKey(t)] = true
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, invalid("choose who the booking is for")
	}
	if len(out) > MaxTargets {
		return nil, invalid("a booking takes at most %d targets", MaxTargets)
	}
	slices.SortFunc(out, func(a, b TargetRef) int {
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

// checkBookerScope holds an account without the manage permission of the
// booking's domain to what its book permission reaches: the sections and
// students it teaches, supervised by itself or by no one (or, editing, by
// whoever was assigned already).
func checkBookerScope(actor Actor, b booking, keptSupervisor pgtype.Int8) error {
	d := DomainOf(b.eventType)
	g := d.grants()
	if canManage(actor, d) {
		return nil
	}
	if !actor.Has(g.book) {
		return forbidden("scheduling a %s needs the %s permission", d.noun(), g.book)
	}
	switch b.audience {
	case AudienceSections:
	case AudienceIndividuals:
		for _, t := range b.targets {
			if t.Type != TargetStudent {
				return forbidden("you can schedule for students you teach, not other accounts")
			}
		}
	default:
		return forbidden("you can schedule for the sections and students you teach; %s bookings need the %s permission",
			b.audience, g.manage)
	}
	if b.supervisorID != nil && *b.supervisorID != actor.UserID && !sameInt8(b.supervisorID, keptSupervisor) {
		return forbidden("assigning another supervisor needs the %s permission", g.manage)
	}
	return nil
}

// ── Reading bookings ───────────────────────────────────────────────

// eventRow is a booking as every list and detail reads it (the
// schedule_event_columns block); the lists' rows convert to it.
type eventRow = db.GetScheduledEventByIDRow

// isOpen reports whether a booking's status lets it still change.
func isOpen(status string) bool { return status == StatusDraft || status == StatusScheduled }

// labelsFor is the selectors of each of the bookings, named, in one query.
func labelsFor(ctx context.Context, q *db.Queries, inst int32, ids []int64) (map[int64][]TargetRef, error) {
	out := make(map[int64][]TargetRef, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ListScheduleTargetLabels(ctx, db.ListScheduleTargetLabelsParams{InstitutionID: inst, EventIds: ids})
	if err != nil {
		return nil, fmt.Errorf("failed to list booking targets: %w", err)
	}
	for _, r := range rows {
		out[r.EventID] = append(out[r.EventID], TargetRef{Type: r.TargetType, ID: r.TargetID, Label: r.Label})
	}
	return out, nil
}

// buildItem is a booking as the actor sees it. What it may do with it is
// decided by the domain of the booking's own type.
func buildItem(r eventRow, targets []TargetRef, actor Actor) ScheduledEventItem {
	if targets == nil {
		targets = []TargetRef{}
	}
	changes := mayChange(actor, DomainOf(r.EventType), r.CreatedByUserID)
	return ScheduledEventItem{
		ID:               r.ID,
		EventType:        r.EventType,
		Title:            r.Title,
		Description:      r.Description,
		Status:           r.Status,
		StartsAt:         formatTime(r.StartsAt),
		EndsAt:           formatTime(r.EndsAt),
		UTCOffsetMinutes: r.UtcOffsetMinutes,
		Venue: VenueSummary{
			ID: r.VenueID, Name: r.VenueName, Code: r.VenueCode, VenueType: r.VenueType,
			Building: r.VenueBuilding, Floor: r.VenueFloor, Capacity: r.VenueCapacity, Status: r.VenueStatus,
		},
		AudienceType:       r.AudienceType,
		RecipientGroup:     r.RecipientGroup,
		Targets:            targets,
		AcademicTermID:     optInt4(r.AcademicTermID),
		CourseID:           optInt4(r.CourseID),
		CourseName:         r.CourseName,
		AssessmentID:       optInt8(r.AssessmentID),
		AssessmentTitle:    r.AssessmentTitle,
		SupervisorUserID:   optInt8(r.SupervisorUserID),
		SupervisorName:     r.SupervisorName,
		CreatedByUserID:    optInt8(r.CreatedByUserID),
		CreatedByName:      r.CreatedByName,
		CancelledAt:        formatOptTime(r.CancelledAt),
		CancellationReason: r.CancellationReason,
		CreatedAt:          formatTime(r.CreatedAt),
		UpdatedAt:          formatTime(r.UpdatedAt),
		CanEdit:            isOpen(r.Status) && changes,
		CanDelete:          r.Status != StatusCompleted && changes,
	}
}

// buildPage is a page of rows as items, their selectors read in one query.
func buildPage(ctx context.Context, q *db.Queries, actor Actor, rows []eventRow, limit int) (*ScheduledEventPage, error) {
	page := &ScheduledEventPage{Items: []ScheduledEventItem{}}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	labels, err := labelsFor(ctx, q, actor.InstitutionID, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		page.Items = append(page.Items, buildItem(r, labels[r.ID], actor))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(pageCursor{At: formatTime(last.StartsAt), ID: last.ID})
	}
	return page, nil
}

// loadRow reads one booking of the actor's institution.
func loadRow(ctx context.Context, q *db.Queries, inst int32, id int64) (eventRow, error) {
	row, err := q.GetScheduledEventByID(ctx, db.GetScheduledEventByIDParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("failed to load booking: %w", err)
	}
	return row, nil
}

// loadItem reads one booking back, as the actor sees it.
func loadItem(ctx context.Context, q *db.Queries, actor Actor, id int64) (*ScheduledEventItem, error) {
	row, err := loadRow(ctx, q, actor.InstitutionID, id)
	if err != nil {
		return nil, err
	}
	labels, err := labelsFor(ctx, q, actor.InstitutionID, []int64{id})
	if err != nil {
		return nil, err
	}
	item := buildItem(row, labels[id], actor)
	return &item, nil
}

// onMySchedule reports whether a booking is on the actor's own schedule.
func onMySchedule(ctx context.Context, q *db.Queries, actor Actor, id int64) (bool, error) {
	_, err := q.CheckScheduledEventVisible(ctx, db.CheckScheduledEventVisibleParams{
		InstitutionID: actor.InstitutionID, UserID: actor.UserID, EventID: id,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to check booking visibility: %w", err)
	}
	return true, nil
}

// Get is one booking of the domain: any of the institution's with its view
// or manage permission (drafts their author's or a manager's), else one the
// actor booked or has on its own schedule. A booking of the other domain is
// not found.
func (s *Service) Get(ctx context.Context, actor Actor, d Domain, id int64) (*ScheduledEventItem, error) {
	if err := checkDomain(d); err != nil {
		return nil, err
	}
	if !hasSchedule(actor, d) {
		return nil, forbidden("reading %ss needs the %s permission", d.noun(), d.grants().self)
	}
	ctx = scoped(ctx, actor)
	item, err := loadItem(ctx, s.q, actor, id)
	if err != nil {
		return nil, err
	}
	if !d.Allows(item.EventType) {
		return nil, ErrNotFound
	}
	own := item.CreatedByUserID != nil && *item.CreatedByUserID == actor.UserID
	switch {
	case item.Status == StatusDraft:
		if !own && !canManage(actor, d) {
			return nil, ErrNotFound
		}
	case seesWholeBoard(actor, d), own:
	default:
		visible, err := onMySchedule(ctx, s.q, actor, id)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, ErrNotFound
		}
	}
	return item, nil
}

// checkStatusFilter refuses a type filter outside the domain, or an unknown
// status filter.
func checkStatusFilter(d Domain, eventType, status string) error {
	if eventType != "" && !d.Allows(eventType) {
		return invalid("event_type must be %s", oneOf(d.Types()))
	}
	if status != "" && !slices.Contains(Statuses, status) {
		return invalid("status must be %s", oneOf(Statuses))
	}
	return nil
}

// window is a list's [from, to] as query arguments, refused when inverted.
func window(from, to *time.Time) (pgtype.Timestamptz, pgtype.Timestamptz, error) {
	if from != nil && to != nil && from.After(*to) {
		return pgtype.Timestamptz{}, pgtype.Timestamptz{}, invalid("from must not be after to")
	}
	return pgOptTime(from), pgOptTime(to), nil
}

// List is a page of the domain's board, in time order: every booking of its
// types with its view or manage permission (drafts the author's own, unless
// managing), else the actor's own bookings.
func (s *Service) List(ctx context.Context, actor Actor, d Domain, f ScheduleFilter) (*ScheduledEventPage, error) {
	if err := checkDomain(d); err != nil {
		return nil, err
	}
	if !canBrowse(actor, d) {
		return nil, forbidden("the %s board needs the %s permission", d.noun(), d.grants().view)
	}
	if err := checkStatusFilter(d, f.EventType, f.Status); err != nil {
		return nil, err
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	from, to, err := window(f.From, f.To)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	params := db.ListScheduledEventsCursorParams{
		InstitutionID: actor.InstitutionID,
		FromAt:        from,
		ToAt:          to,
		EventTypes:    d.Types(),
		EventType:     f.EventType,
		Status:        f.Status,
		VenueID:       pgOptInt8(f.VenueID),
		CourseID:      pgOptInt4(f.CourseID),
		AllDrafts:     canManage(actor, d),
		ActorUserID:   actor.UserID,
		Search:        search,
		PageLimit:     int32(limit + 1),
	}
	if !seesWholeBoard(actor, d) {
		params.CreatedByUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	if f.Cursor != "" {
		at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		params.HasCursor, params.AfterStartsAt, params.AfterID = true, pgTime(at), id
	}
	ctx = scoped(ctx, actor)
	rows, err := s.q.ListScheduledEventsCursor(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list bookings: %w", err)
	}
	converted := make([]eventRow, len(rows))
	for i, r := range rows {
		converted[i] = eventRow(r)
	}
	return buildPage(ctx, s.q, actor, converted, limit)
}

// wardsOf is a guardian's wards for the schedule's picker, refusing a ward
// that is not one of them.
func (s *Service) wardsOf(ctx context.Context, actor Actor, wardID *int64) ([]WardItem, error) {
	wardRows, err := s.q.ListGuardianWards(ctx, db.ListGuardianWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return nil, fmt.Errorf("failed to list wards: %w", err)
	}
	wards := make([]WardItem, 0, len(wardRows))
	known := false
	for _, w := range wardRows {
		wards = append(wards, WardItem{StudentID: w.StudentID, FullName: w.FullName, ClassName: w.ClassName.String})
		known = known || (wardID != nil && w.StudentID == *wardID)
	}
	if wardID != nil && !known {
		return nil, invalid("ward_id is not one of your wards")
	}
	return wards, nil
}

// ListMy is a page of the actor's own schedule in the domain, in time order:
// the bookings for it, its classes or its wards (one ward alone with WardID,
// which must be one of its own), the duties it is assigned and the bookings
// it made. Never a draft.
func (s *Service) ListMy(ctx context.Context, actor Actor, d Domain, f MyScheduleFilter) (*MySchedulePage, error) {
	if err := checkDomain(d); err != nil {
		return nil, err
	}
	if !hasSchedule(actor, d) {
		return nil, forbidden("a schedule of %ss needs the %s permission", d.noun(), d.grants().self)
	}
	if err := checkStatusFilter(d, f.EventType, f.Status); err != nil {
		return nil, err
	}
	if f.Status == StatusDraft {
		return nil, invalid("drafts are never on a schedule")
	}
	from, to, err := window(f.From, f.To)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	wards, err := s.wardsOf(ctx, actor, f.WardID)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	params := db.ListMyScheduledEventsCursorParams{
		InstitutionID: actor.InstitutionID,
		UserID:        actor.UserID,
		WardID:        pgOptInt8(f.WardID),
		FromAt:        from,
		ToAt:          to,
		EventTypes:    d.Types(),
		EventType:     f.EventType,
		Status:        f.Status,
		PageLimit:     int32(limit + 1),
	}
	if f.Cursor != "" {
		at, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		params.HasCursor, params.AfterStartsAt, params.AfterID = true, pgTime(at), id
	}
	rows, err := s.q.ListMyScheduledEventsCursor(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list your schedule: %w", err)
	}
	converted := make([]eventRow, len(rows))
	for i, r := range rows {
		converted[i] = eventRow(r)
	}
	page, err := buildPage(ctx, s.q, actor, converted, limit)
	if err != nil {
		return nil, err
	}
	return &MySchedulePage{
		Items: page.Items, NextCursor: page.NextCursor, HasMore: page.HasMore,
		Wards: wards, WardID: f.WardID,
	}, nil
}

// nullInt8 is a missing id: nothing kept from before.
var nullInt8 pgtype.Int8

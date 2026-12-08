package announcements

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

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// Service is the notice board and notifications of every institution. Each
// method is scoped to the actor's institution, taken from its token.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	now  func() time.Time
}

// NewService creates the announcements service backed by the given pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool), now: time.Now}
}

// scoped is ctx bound to the actor's institution, so every connection it
// takes reads (under row-level security) that institution's rows alone,
// whatever the caller's context carried.
func scoped(ctx context.Context, actor Actor) context.Context {
	return tenant.WithInstitution(ctx, actor.InstitutionID)
}

// canManage reports whether the actor writes to any audience and changes
// anyone's broadcasts.
func canManage(actor Actor) bool { return actor.Has(rbac.AnnouncementsManage) }

// canSend reports whether the actor writes broadcasts at all.
func canSend(actor Actor) bool {
	return actor.HasAny(rbac.AnnouncementsSend, rbac.AnnouncementsManage)
}

// stamp is an instant as announcements keep it: UTC, to the millisecond, so
// it survives a round trip through a browser's Date unchanged.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func pgOptTime(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgTime(*t)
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

// stateOf is a broadcast's status as it stands at now.
func stateOf(status string, publishAt, expiresAt pgtype.Timestamptz, now time.Time) string {
	switch {
	case status == StatusDraft:
		return StateDraft
	case status == StatusArchived:
		return StateArchived
	case publishAt.Valid && publishAt.Time.After(now):
		return StateScheduled
	case expiresAt.Valid && !expiresAt.Time.After(now):
		return StateExpired
	default:
		return StatePublished
	}
}

// likePattern is a search term as an ILIKE pattern matching it anywhere.
func likePattern(term string) (string, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return "", nil
	}
	if utf8.RuneCountInString(term) > maxSearchLen {
		return "", fmt.Errorf("%w: search must be at most %d characters", ErrValidation, maxSearchLen)
	}
	return "%" + httpx.LikeEscaper.Replace(term) + "%", nil
}

// dateRange is a list's window of publish times as query arguments: an
// absent end is NULL (unbounded). A window that ends before it starts is
// refused.
func dateRange(from, to *time.Time) (fromAt, toAt pgtype.Timestamptz, err error) {
	if from != nil && to != nil && from.After(*to) {
		return fromAt, toAt, invalid("from must not be after to")
	}
	return pgOptTime(from), pgOptTime(to), nil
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

// feedCursor is where a page of a feed ends: its last item's sort key.
// Recent marks a SortRecent page's, which a pinned-first feed refuses (and
// the other way round).
type feedCursor struct {
	Pinned bool   `json:"p"`
	At     string `json:"t"`
	ID     int64  `json:"i"`
	Recent bool   `json:"r,omitempty"`
}

// listCursor is where a page of the studio ends.
type listCursor struct {
	At string `json:"t"`
	ID int64  `json:"i"`
}

func encodeCursor(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string, dest any) error {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, dest) != nil {
		return fmt.Errorf("%w: invalid cursor", ErrValidation)
	}
	return nil
}

func cursorTime(at string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: invalid cursor", ErrValidation)
	}
	return t, nil
}

// ── Validation ─────────────────────────────────────────────────────

// draft is a broadcast as it will be stored: checked, trimmed and complete.
type draft struct {
	title, body          string
	category, priority   string
	audience, recipients string
	status               string
	pinned               bool
	publishAt            time.Time
	expiresAt            *time.Time
	targets              []TargetRef
}

// targetTypesFor is what an audience's selectors may name.
var targetTypesFor = map[string][]string{
	AudienceSchool:      nil,
	AudienceRoles:       {TargetRole},
	AudienceGrades:      {TargetGrade},
	AudienceSections:    {TargetSection},
	AudienceIndividuals: {TargetStudent, TargetUser},
}

// recipientsFor is the recipient groups an audience may reach, its default first.
var recipientsFor = map[string][]string{
	AudienceSchool:      {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents, RecipientsAll},
	AudienceRoles:       {RecipientsAll},
	AudienceGrades:      {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents},
	AudienceSections:    {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents},
	AudienceIndividuals: {RecipientsStudentsAndParents, RecipientsStudents, RecipientsParents, RecipientsAll},
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

// cleanText trims s and refuses what PostgreSQL cannot store.
func cleanText(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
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

// normalize checks a broadcast as written and completes it. A broadcast goes
// live no earlier than now (a backdated one would arrive already read), and
// fixedPublishAt, when set, is kept as its publish time instead: one already
// live is never moved.
func normalize(in AnnouncementInput, now time.Time, fixedPublishAt *time.Time) (draft, error) {
	var d draft
	var err error
	if d.title, err = cleanText("title", in.Title, MaxTitleLen); err != nil {
		return d, err
	}
	if strings.ContainsAny(d.title, "\r\n") {
		return d, invalid("title must be a single line")
	}
	if d.body, err = cleanText("body", in.Body, MaxBodyLen); err != nil {
		return d, err
	}
	if d.category = orDefault(in.Category, CategoryGeneral); !slices.Contains(Categories, d.category) {
		return d, invalid("category must be one of %s", strings.Join(Categories, ", "))
	}
	if d.priority = orDefault(in.Priority, PriorityNormal); !slices.Contains(Priorities, d.priority) {
		return d, invalid("priority must be one of %s", strings.Join(Priorities, ", "))
	}
	d.audience = strings.TrimSpace(in.AudienceType)
	allowed, ok := recipientsFor[d.audience]
	if !ok {
		return d, invalid("audience_type must be one of %s", strings.Join(Audiences, ", "))
	}
	if d.recipients = orDefault(in.RecipientGroup, allowed[0]); !slices.Contains(allowed, d.recipients) {
		return d, invalid("a %s announcement reaches %s", d.audience, strings.Join(allowed, " or "))
	}
	if d.targets, err = normalizeTargets(d.audience, in.Targets); err != nil {
		return d, err
	}
	if d.status = orDefault(in.Status, StatusPublished); d.status != StatusDraft && d.status != StatusPublished {
		return d, invalid("status must be draft or published")
	}
	d.pinned = in.Pinned

	now = stamp(now)
	switch {
	case fixedPublishAt != nil:
		d.publishAt = stamp(*fixedPublishAt)
	case in.PublishAt == nil || in.PublishAt.Before(now):
		d.publishAt = now
	case in.PublishAt.After(now.Add(maxScheduleAhead)):
		return d, invalid("publish_at must be within a year")
	default:
		d.publishAt = stamp(*in.PublishAt)
	}
	if in.ExpiresAt != nil {
		exp := stamp(*in.ExpiresAt)
		if !exp.After(d.publishAt) || !exp.After(now) {
			return d, invalid("expires_at must be after publish_at and in the future")
		}
		d.expiresAt = &exp
	}
	return d, nil
}

func targetKey(t TargetRef) string { return fmt.Sprintf("%s:%d", t.Type, t.ID) }

// normalizeTargets checks an audience's selectors, dropping repeats, in a
// stable order.
func normalizeTargets(audience string, refs []TargetRef) ([]TargetRef, error) {
	types := targetTypesFor[audience]
	if len(types) == 0 {
		if len(refs) > 0 {
			return nil, invalid("a school-wide announcement takes no targets")
		}
		return []TargetRef{}, nil
	}
	seen := make(map[string]bool, len(refs))
	out := make([]TargetRef, 0, len(refs))
	for _, t := range refs {
		t = TargetRef{Type: strings.TrimSpace(t.Type), ID: t.ID}
		if !slices.Contains(types, t.Type) {
			return nil, invalid("a %s announcement is addressed to %s", audience, strings.Join(types, " or "))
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
		return nil, invalid("choose at least one recipient")
	}
	if len(out) > MaxTargets {
		return nil, invalid("an announcement takes at most %d targets", MaxTargets)
	}
	slices.SortFunc(out, func(a, b TargetRef) int {
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

func forbidden(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrForbiddenScope, fmt.Sprintf(format, args...))
}

// checkSenderScope holds an account without announcements.manage to what
// announcements.send reaches: the sections and students it teaches, never
// pinned.
func checkSenderScope(actor Actor, d draft) error {
	if canManage(actor) {
		return nil
	}
	if !actor.Has(rbac.AnnouncementsSend) {
		return forbidden("sending announcements needs the %s permission", rbac.AnnouncementsSend)
	}
	if d.pinned {
		return forbidden("pinning announcements needs the %s permission", rbac.AnnouncementsManage)
	}
	switch d.audience {
	case AudienceSections:
	case AudienceIndividuals:
		for _, t := range d.targets {
			if t.Type != TargetStudent {
				return forbidden("you can address students you teach, not other accounts")
			}
		}
	default:
		return forbidden("you can address the sections and students you teach; %s announcements need the %s permission",
			d.audience, rbac.AnnouncementsManage)
	}
	return nil
}

// validateTargets checks every selector names a record of the actor's
// institution, active unless it was already a selector (existing), and, for
// an account without announcements.manage, one it teaches.
func validateTargets(ctx context.Context, q *db.Queries, actor Actor, targets []TargetRef, existing map[string]bool) error {
	byType := map[string][]int64{}
	for _, t := range targets {
		byType[t.Type] = append(byType[t.Type], t.ID)
	}
	inst := actor.InstitutionID
	for typ, ids := range byType {
		found, err := lookupTargets(ctx, q, inst, typ, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			active, ok := found[id]
			if !ok {
				return fmt.Errorf("%w: %s %d not found", ErrInvalidTarget, typ, id)
			}
			if !active && !existing[targetKey(TargetRef{Type: typ, ID: id})] {
				return fmt.Errorf("%w: %s %d is not active", ErrInvalidTarget, typ, id)
			}
		}
	}
	if canManage(actor) {
		return nil
	}
	if ids := byType[TargetSection]; len(ids) > 0 {
		taught, err := q.FilterTeacherSectionIDs(ctx, db.FilterTeacherSectionIDsParams{
			InstitutionID: inst, SectionIds: ids, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught sections: %w", err)
		}
		if len(taught) != len(ids) {
			return forbidden("you can only address active sections you teach")
		}
	}
	if ids := byType[TargetStudent]; len(ids) > 0 {
		taught, err := q.FilterTeacherStudentIDs(ctx, db.FilterTeacherStudentIDsParams{
			InstitutionID: inst, StudentIds: ids, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught students: %w", err)
		}
		if len(taught) != len(ids) {
			return forbidden("you can only address active students in the sections you teach")
		}
	}
	return nil
}

// lookupTargets is which of the ids of one type the institution has, and
// whether each is active.
func lookupTargets(ctx context.Context, q *db.Queries, inst int32, typ string, ids []int64) (map[int64]bool, error) {
	found := make(map[int64]bool, len(ids))
	var err error
	switch typ {
	case TargetGrade:
		var rows []db.ValidateInstitutionGradesRow
		rows, err = q.ValidateInstitutionGrades(ctx, db.ValidateInstitutionGradesParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetSection:
		var rows []db.ValidateInstitutionSectionsRow
		rows, err = q.ValidateInstitutionSections(ctx, db.ValidateInstitutionSectionsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetRole:
		var rows []db.ValidateInstitutionRolesRow
		rows, err = q.ValidateInstitutionRoles(ctx, db.ValidateInstitutionRolesParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetStudent:
		var rows []db.ValidateInstitutionStudentsRow
		rows, err = q.ValidateInstitutionStudents(ctx, db.ValidateInstitutionStudentsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetUser:
		var rows []db.ValidateInstitutionUsersRow
		rows, err = q.ValidateInstitutionUsers(ctx, db.ValidateInstitutionUsersParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	default:
		return nil, fmt.Errorf("%w: unknown target type %q", ErrInvalidTarget, typ)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to check %s targets: %w", typ, err)
	}
	return found, nil
}

// replaceTargets makes an announcement's selectors exactly targets.
func replaceTargets(ctx context.Context, q *db.Queries, inst int32, id int64, targets []TargetRef) error {
	if err := q.DeleteAnnouncementTargets(ctx, db.DeleteAnnouncementTargetsParams{AnnouncementID: id, InstitutionID: inst}); err != nil {
		return fmt.Errorf("failed to clear announcement targets: %w", err)
	}
	return insertTargets(ctx, q, inst, id, targets)
}

func insertTargets(ctx context.Context, q *db.Queries, inst int32, id int64, targets []TargetRef) error {
	if len(targets) == 0 {
		return nil
	}
	ids := make([]int64, len(targets))
	types := make([]string, len(targets))
	targetIDs := make([]int64, len(targets))
	for i, t := range targets {
		ids[i], types[i], targetIDs[i] = id, t.Type, t.ID
	}
	if err := q.InsertAnnouncementTargetsBatch(ctx, db.InsertAnnouncementTargetsBatchParams{
		InstitutionID: inst, AnnouncementIds: ids, TargetTypes: types, TargetIds: targetIDs,
	}); err != nil {
		return fmt.Errorf("failed to save announcement targets: %w", err)
	}
	return nil
}

// ── Reading broadcasts ─────────────────────────────────────────────

// labelsFor is the selectors of each of the announcements, named, in one query.
func labelsFor(ctx context.Context, q *db.Queries, inst int32, ids []int64) (map[int64][]TargetRef, error) {
	out := make(map[int64][]TargetRef, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ListAnnouncementTargetLabels(ctx, db.ListAnnouncementTargetLabelsParams{InstitutionID: inst, AnnouncementIds: ids})
	if err != nil {
		return nil, fmt.Errorf("failed to list announcement targets: %w", err)
	}
	for _, r := range rows {
		out[r.AnnouncementID] = append(out[r.AnnouncementID], TargetRef{Type: r.TargetType, ID: r.TargetID, Label: r.Label})
	}
	return out, nil
}

// buildItem is a broadcast as the actor sees it in the studio.
func buildItem(r db.ListAnnouncementsCursorRow, targets []TargetRef, actor Actor, now time.Time) AnnouncementItem {
	if targets == nil {
		targets = []TargetRef{}
	}
	item := AnnouncementItem{
		ID:             r.ID,
		Kind:           r.Kind,
		Category:       r.Category,
		Priority:       r.Priority,
		Title:          r.Title,
		Body:           r.Body,
		AudienceType:   r.AudienceType,
		RecipientGroup: r.RecipientGroup,
		Targets:        targets,
		Pinned:         r.Pinned,
		Status:         r.Status,
		State:          stateOf(r.Status, r.PublishAt, r.ExpiresAt, now),
		PublishAt:      formatTime(r.PublishAt),
		ExpiresAt:      formatOptTime(r.ExpiresAt),
		ArchivedAt:     formatOptTime(r.ArchivedAt),
		CreatedAt:      formatTime(r.CreatedAt),
		UpdatedAt:      formatTime(r.UpdatedAt),
		AuthorName:     r.AuthorName,
		CanEdit:        r.Status != StatusArchived && mayChange(actor, r.AuthorUserID),
	}
	if r.AuthorUserID.Valid {
		item.AuthorUserID = &r.AuthorUserID.Int64
	}
	return item
}

// mayChange reports whether the actor may edit or archive a broadcast by author.
func mayChange(actor Actor, author pgtype.Int8) bool {
	if canManage(actor) {
		return true
	}
	return actor.Has(rbac.AnnouncementsSend) && author.Valid && author.Int64 == actor.UserID
}

// loadItem reads one broadcast back, as the studio shows it.
func (s *Service) loadItem(ctx context.Context, q *db.Queries, actor Actor, id int64) (*AnnouncementItem, error) {
	row, err := q.GetAnnouncementByID(ctx, db.GetAnnouncementByIDParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to load announcement: %w", err)
	}
	// Alerts are not broadcasts, and a sender sees only their own
	if row.Kind != KindAnnouncement || (!canManage(actor) && (!row.AuthorUserID.Valid || row.AuthorUserID.Int64 != actor.UserID)) {
		return nil, ErrNotFound
	}
	labels, err := labelsFor(ctx, q, actor.InstitutionID, []int64{id})
	if err != nil {
		return nil, err
	}
	item := buildItem(db.ListAnnouncementsCursorRow(row), labels[id], actor, s.now())
	return &item, nil
}

// GetBroadcast is one broadcast with how many recipients opened it. A sender
// without announcements.manage sees only their own.
func (s *Service) GetBroadcast(ctx context.Context, actor Actor, id int64) (*AnnouncementItem, error) {
	if !canSend(actor) {
		return nil, forbidden("reading broadcasts needs the %s or %s permission", rbac.AnnouncementsSend, rbac.AnnouncementsManage)
	}
	ctx = scoped(ctx, actor)
	item, err := s.loadItem(ctx, s.q, actor, id)
	if err != nil {
		return nil, err
	}
	readCount, err := s.q.GetAnnouncementReceiptStats(ctx, db.GetAnnouncementReceiptStatsParams{AnnouncementID: id, InstitutionID: actor.InstitutionID})
	if err != nil {
		return nil, fmt.Errorf("failed to count receipts: %w", err)
	}
	item.ReadCount = &readCount
	return item, nil
}

// ListBroadcasts is a page of the institution's broadcasts, newest first: all
// of them with announcements.manage, else the actor's own.
func (s *Service) ListBroadcasts(ctx context.Context, actor Actor, f BroadcastFilter) (*AnnouncementPage, error) {
	if !canSend(actor) {
		return nil, forbidden("reading broadcasts needs the %s or %s permission", rbac.AnnouncementsSend, rbac.AnnouncementsManage)
	}
	if f.State != "" && !slices.Contains(States, f.State) {
		return nil, invalid("state must be one of %s", strings.Join(States, ", "))
	}
	if f.Category != "" && !slices.Contains(Categories, f.Category) {
		return nil, invalid("category must be one of %s", strings.Join(Categories, ", "))
	}
	if f.AudienceType != "" && !slices.Contains(Audiences, f.AudienceType) {
		return nil, invalid("audience_type must be one of %s", strings.Join(Audiences, ", "))
	}
	search, err := likePattern(f.Search)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(f.From, f.To)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(f.Limit)
	params := db.ListAnnouncementsCursorParams{
		InstitutionID:   actor.InstitutionID,
		EffectiveStatus: f.State,
		Category:        f.Category,
		AudienceType:    f.AudienceType,
		Search:          search,
		FromAt:          from,
		ToAt:            to,
		PageLimit:       int32(limit + 1),
	}
	if !canManage(actor) {
		params.AuthorUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	if f.Cursor != "" {
		var c listCursor
		if err := decodeCursor(f.Cursor, &c); err != nil {
			return nil, err
		}
		at, err := cursorTime(c.At)
		if err != nil {
			return nil, err
		}
		params.HasCursor, params.BeforeCreatedAt, params.BeforeID = true, pgTime(at), c.ID
	}
	ctx = scoped(ctx, actor)
	rows, err := s.q.ListAnnouncementsCursor(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list announcements: %w", err)
	}
	page := &AnnouncementPage{Items: []AnnouncementItem{}}
	if len(rows) > limit {
		rows, page.HasMore = rows[:limit], true
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	labels, err := labelsFor(ctx, s.q, actor.InstitutionID, ids)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for _, r := range rows {
		page.Items = append(page.Items, buildItem(r, labels[r.ID], actor, now))
	}
	if page.HasMore {
		last := rows[len(rows)-1]
		page.NextCursor = encodeCursor(listCursor{At: formatTime(last.CreatedAt), ID: last.ID})
	}
	return page, nil
}

// ── Writing broadcasts ─────────────────────────────────────────────

// Create publishes, schedules or drafts a broadcast.
func (s *Service) Create(ctx context.Context, actor Actor, in AnnouncementInput) (*AnnouncementItem, error) {
	if !canSend(actor) {
		return nil, forbidden("sending announcements needs the %s permission", rbac.AnnouncementsSend)
	}
	d, err := normalize(in, s.now(), nil)
	if err != nil {
		return nil, err
	}
	if err := checkSenderScope(actor, d); err != nil {
		return nil, err
	}
	var item *AnnouncementItem
	err = tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := validateTargets(ctx, q, actor, d.targets, nil); err != nil {
			return err
		}
		row, err := q.CreateAnnouncement(ctx, db.CreateAnnouncementParams{
			InstitutionID:  actor.InstitutionID,
			AuthorUserID:   actor.UserID,
			Category:       d.category,
			Priority:       d.priority,
			Title:          d.title,
			Body:           d.body,
			AudienceType:   d.audience,
			RecipientGroup: d.recipients,
			Pinned:         d.pinned,
			Status:         d.status,
			PublishAt:      pgTime(d.publishAt),
			ExpiresAt:      pgOptTime(d.expiresAt),
		})
		if err != nil {
			return fmt.Errorf("failed to create announcement: %w", err)
		}
		if err := insertTargets(ctx, q, actor.InstitutionID, row.ID, d.targets); err != nil {
			return err
		}
		if item, err = s.loadItem(ctx, q, actor, row.ID); err != nil {
			return err
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryAnnouncements,
			Action:        "announcement.created",
			Severity:      severityOf(d),
			ResourceType:  "announcement",
			ResourceID:    audit.ID(row.ID),
			ResourceLabel: d.title,
			Summary:       fmt.Sprintf("%s %q to %s", verbOf(d, s.now()), d.title, audienceSummary(*item)),
			Metadata:      metadataOf(d),
		})
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// Update replaces a broadcast's content, audience and schedule. One already
// live keeps its publish time. A sender without announcements.manage changes
// only their own, and only within their scope.
func (s *Service) Update(ctx context.Context, actor Actor, id int64, in AnnouncementInput) (*AnnouncementItem, error) {
	if !canSend(actor) {
		return nil, forbidden("changing announcements needs the %s permission", rbac.AnnouncementsSend)
	}
	var item *AnnouncementItem
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockBroadcast(ctx, q, actor, id)
		if err != nil {
			return err
		}
		now := s.now()
		var fixed *time.Time
		if old.Status == StatusPublished && !old.PublishAt.Time.After(now) {
			fixed = &old.PublishAt.Time
		}
		d, err := normalize(in, now, fixed)
		if err != nil {
			return err
		}
		if !canManage(actor) {
			// Pinning is a manager's; a sender's edit leaves it as it was
			if d.pinned && !old.Pinned {
				return forbidden("pinning announcements needs the %s permission", rbac.AnnouncementsManage)
			}
			d.pinned = old.Pinned
			if err := checkSenderScope(actor, draft{audience: d.audience, targets: d.targets}); err != nil {
				return err
			}
		}
		before, err := q.ListAnnouncementTargets(ctx, db.ListAnnouncementTargetsParams{AnnouncementID: id, InstitutionID: actor.InstitutionID})
		if err != nil {
			return fmt.Errorf("failed to list announcement targets: %w", err)
		}
		existing := make(map[string]bool, len(before))
		beforeKeys := make([]string, len(before))
		for i, t := range before {
			beforeKeys[i] = targetKey(TargetRef{Type: t.TargetType, ID: t.TargetID})
			existing[beforeKeys[i]] = true
		}
		if err := validateTargets(ctx, q, actor, d.targets, existing); err != nil {
			return err
		}
		row, err := q.UpdateAnnouncement(ctx, db.UpdateAnnouncementParams{
			ID:             id,
			InstitutionID:  actor.InstitutionID,
			Category:       d.category,
			Priority:       d.priority,
			Title:          d.title,
			Body:           d.body,
			AudienceType:   d.audience,
			RecipientGroup: d.recipients,
			Pinned:         d.pinned,
			Status:         d.status,
			PublishAt:      pgTime(d.publishAt),
			ExpiresAt:      pgOptTime(d.expiresAt),
		})
		if err != nil {
			return fmt.Errorf("failed to update announcement: %w", err)
		}
		if err := replaceTargets(ctx, q, actor.InstitutionID, id, d.targets); err != nil {
			return err
		}
		if item, err = s.loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		afterKeys := make([]string, len(d.targets))
		for i, t := range d.targets {
			afterKeys[i] = targetKey(t)
		}
		changes := audit.Changes{}.
			Set("title", old.Title, row.Title).
			Set("category", old.Category, row.Category).
			Set("priority", old.Priority, row.Priority).
			Set("audience_type", old.AudienceType, row.AudienceType).
			Set("recipient_group", old.RecipientGroup, row.RecipientGroup).
			Set("pinned", old.Pinned, row.Pinned).
			Set("status", old.Status, row.Status).
			Set("publish_at", formatTime(old.PublishAt), formatTime(row.PublishAt)).
			Set("expires_at", formatOptTime(old.ExpiresAt), formatOptTime(row.ExpiresAt)).
			List("targets", beforeKeys, afterKeys)
		if old.Body != row.Body {
			changes["body"] = map[string]any{"changed": true}
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryAnnouncements,
			Action:        "announcement.updated",
			Severity:      severityOf(d),
			ResourceType:  "announcement",
			ResourceID:    audit.ID(id),
			ResourceLabel: row.Title,
			Summary:       fmt.Sprintf("Edited %q (%s, to %s)", row.Title, item.State, audienceSummary(*item)),
			Changes:       changes,
			Metadata:      metadataOf(d),
		})
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// Archive takes a broadcast down: it leaves every feed, and can no longer be
// changed. A sender without announcements.manage archives only their own.
func (s *Service) Archive(ctx context.Context, actor Actor, id int64) (*AnnouncementItem, error) {
	if !canSend(actor) {
		return nil, forbidden("archiving announcements needs the %s permission", rbac.AnnouncementsSend)
	}
	var item *AnnouncementItem
	err := tenant.WithTenantTx(ctx, s.pool, actor.InstitutionID, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := lockBroadcast(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if _, err := q.ArchiveAnnouncement(ctx, db.ArchiveAnnouncementParams{ID: id, InstitutionID: actor.InstitutionID}); err != nil {
			return fmt.Errorf("failed to archive announcement: %w", err)
		}
		if item, err = s.loadItem(ctx, q, actor, id); err != nil {
			return err
		}
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryAnnouncements,
			Action:        "announcement.archived",
			Severity:      audit.SeverityWarning,
			ResourceType:  "announcement",
			ResourceID:    audit.ID(id),
			ResourceLabel: old.Title,
			Summary:       fmt.Sprintf("Archived %q (was %s, to %s)", old.Title, stateOf(old.Status, old.PublishAt, old.ExpiresAt, s.now()), audienceSummary(*item)),
			Changes:       audit.Changes{}.Set("status", old.Status, StatusArchived),
			Metadata:      map[string]any{"audience_type": old.AudienceType, "recipient_group": old.RecipientGroup, "pinned": old.Pinned},
		})
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// lockBroadcast loads a broadcast the actor is about to change, locked until
// the change commits: not found unless it is the institution's (and, for a
// sender, refused unless it is theirs), and refused once archived.
func lockBroadcast(ctx context.Context, q *db.Queries, actor Actor, id int64) (db.Announcement, error) {
	old, err := q.GetAnnouncementForUpdate(ctx, db.GetAnnouncementForUpdateParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return old, ErrNotFound
	}
	if err != nil {
		return old, fmt.Errorf("failed to load announcement: %w", err)
	}
	if !mayChange(actor, old.AuthorUserID) {
		return old, forbidden("you can only change announcements you wrote")
	}
	if old.Status == StatusArchived {
		return old, ErrArchived
	}
	return old, nil
}

// severityOf is how an announcement's change reads in the audit trail: one
// reaching the whole school, urgent or pinned is a warning.
func severityOf(d draft) string {
	if d.audience == AudienceSchool || d.priority == PriorityUrgent || d.category == CategoryUrgent || d.pinned {
		return audit.SeverityWarning
	}
	return audit.SeverityInfo
}

func verbOf(d draft, now time.Time) string {
	switch {
	case d.status == StatusDraft:
		return "Drafted"
	case d.publishAt.After(stamp(now)):
		return "Scheduled"
	default:
		return "Published"
	}
}

// audienceSummary names who an announcement is for: "the whole school
// (students and parents)", "2 sections (parents)".
func audienceSummary(item AnnouncementItem) string {
	group := strings.ReplaceAll(item.RecipientGroup, "_", " ")
	switch item.AudienceType {
	case AudienceSchool:
		return fmt.Sprintf("the whole school (%s)", group)
	case AudienceRoles:
		return fmt.Sprintf("%d role(s)", len(item.Targets))
	default:
		return fmt.Sprintf("%d %s (%s)", len(item.Targets), item.AudienceType, group)
	}
}

func metadataOf(d draft) map[string]any {
	targets := make([]string, len(d.targets))
	for i, t := range d.targets {
		targets[i] = targetKey(t)
	}
	m := map[string]any{
		"audience_type":   d.audience,
		"recipient_group": d.recipients,
		"targets":         targets,
		"category":        d.category,
		"priority":        d.priority,
		"pinned":          d.pinned,
		"status":          d.status,
		"publish_at":      d.publishAt.Format(time.RFC3339Nano),
		"body_length":     utf8.RuneCountInString(d.body),
	}
	if d.expiresAt != nil {
		m["expires_at"] = d.expiresAt.Format(time.RFC3339Nano)
	}
	return m
}

// ── The composer's pickers ─────────────────────────────────────────

// TargetOptions is what the actor may address: with announcements.manage
// the institution's grades, sections and roles, and its students and accounts
// matching search; with announcements.send alone the sections it teaches and
// their students matching search. People are only listed for a search of at
// least two characters.
func (s *Service) TargetOptions(ctx context.Context, actor Actor, search string) (*TargetCatalogResponse, error) {
	if !canSend(actor) {
		return nil, forbidden("sending announcements needs the %s permission", rbac.AnnouncementsSend)
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	resp := &TargetCatalogResponse{
		Scope: "institution", Grades: []TargetOption{}, Sections: []TargetOption{}, Roles: []TargetOption{},
		Students: []TargetOption{}, Users: []TargetOption{},
	}
	var teacher pgtype.Int8
	if !canManage(actor) {
		resp.Scope = "teaching"
		teacher = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	sections, err := s.q.ListTargetSections(ctx, db.ListTargetSectionsParams{InstitutionID: inst, TeacherUserID: teacher})
	if err != nil {
		return nil, fmt.Errorf("failed to list sections: %w", err)
	}
	for _, r := range sections {
		resp.Sections = append(resp.Sections, TargetOption{Type: TargetSection, ID: r.ID, Label: r.Name, Detail: r.GradeName + " · " + r.TermName})
	}
	if canManage(actor) {
		grades, err := s.q.ListTargetGrades(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list grades: %w", err)
		}
		for _, r := range grades {
			resp.Grades = append(resp.Grades, TargetOption{Type: TargetGrade, ID: r.ID, Label: r.Name, Detail: r.Code})
		}
		roles, err := s.q.ListTargetRoles(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list roles: %w", err)
		}
		for _, r := range roles {
			resp.Roles = append(resp.Roles, TargetOption{Type: TargetRole, ID: r.ID, Label: r.Name, Detail: r.Slug})
		}
	}

	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) < 2 {
		return resp, nil
	}
	pattern, err := likePattern(search)
	if err != nil {
		return nil, err
	}
	students, err := s.q.SearchTargetStudents(ctx, db.SearchTargetStudentsParams{
		InstitutionID: inst, Search: pattern, TeacherUserID: teacher, PageLimit: pickerLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to search students: %w", err)
	}
	for _, r := range students {
		detail := r.AdmissionNumber
		if r.ClassName != "" {
			detail += " · " + r.ClassName
		}
		resp.Students = append(resp.Students, TargetOption{Type: TargetStudent, ID: r.ID, Label: r.FullName, Detail: detail})
	}
	if canManage(actor) {
		users, err := s.q.SearchTargetUsers(ctx, db.SearchTargetUsersParams{InstitutionID: inst, Search: pattern, PageLimit: pickerLimit})
		if err != nil {
			return nil, fmt.Errorf("failed to search accounts: %w", err)
		}
		for _, r := range users {
			detail := r.Email
			if r.RoleName != "" {
				detail = r.RoleName + " · " + r.Email
			}
			resp.Users = append(resp.Users, TargetOption{Type: TargetUser, ID: r.ID, Label: r.FullName, Detail: detail})
		}
	}
	return resp, nil
}

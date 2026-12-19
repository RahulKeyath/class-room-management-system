package homework

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/storage"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/tenant"
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// AssignmentNotice is a published assignment its learners and their
// guardians are to be told of.
type AssignmentNotice struct {
	InstitutionID    int32
	AssignmentID     int64
	AssignmentType   string
	Title            string
	CourseName       string
	DueAt            time.Time
	UTCOffsetMinutes int32
	AudienceType     string
	Targets          []TargetRef
	// DueChanged: its due time moved since its learners were told
	DueChanged bool
	// SyncOnly: bring the alert already raised (if any) in line with the
	// assignment, telling no one anew and raising none where there was none
	SyncOnly bool
	By       int64
}

// FeedbackNotice is a learner's work graded or returned.
type FeedbackNotice struct {
	InstitutionID   int32
	AssignmentID    int64
	SubmissionID    int64
	StudentID       int64
	AssignmentTitle string
	CourseName      string
	Returned        bool
	Marks           *float64
	MaxMarks        *float64
	By              int64
}

// ResourceNotice is a published resource its audience is to be told of.
type ResourceNotice struct {
	InstitutionID int32
	ResourceID    int64
	ResourceType  string
	Title         string
	CourseName    string
	AudienceType  string
	Targets       []TargetRef
	// SyncOnly: as AssignmentNotice's
	SyncOnly bool
	By       int64
}

// Hooks are told of what learners are to hear about, with q bound to the
// transaction making the change, before it commits: an error rolls the
// change back, so whatever a hook writes commits with it or not at all.
type (
	AssignmentHook func(ctx context.Context, q *db.Queries, n AssignmentNotice) error
	// AssignmentWithdrawHook is told of an assignment archived or deleted,
	// with its submissions (whose feedback alerts go with it)
	AssignmentWithdrawHook func(ctx context.Context, q *db.Queries, institutionID int32, assignmentID int64, submissionIDs ...int64) error
	FeedbackHook           func(ctx context.Context, q *db.Queries, n FeedbackNotice) error
	ResourceHook           func(ctx context.Context, q *db.Queries, n ResourceNotice) error
	ResourceWithdrawHook   func(ctx context.Context, q *db.Queries, institutionID int32, resourceID int64) error
)

// Limits are the upload limits the service enforces.
type Limits struct {
	// MaxUploadBytes bounds one file (at most storage's schema ceiling)
	MaxUploadBytes int64
	// MaxInstitutionBytes bounds an institution's live files; 0 is no limit
	MaxInstitutionBytes int64
}

// defaultMaxUpload is the upload limit when none is configured.
const defaultMaxUpload int64 = 20 << 20

// Service sets homework, takes learners' work, grades it, and shares
// learning resources. Each method is scoped to the actor's institution,
// taken from its token.
type Service struct {
	pool   *pgxpool.Pool
	q      *db.Queries
	store  storage.Store
	limits Limits
	now    func() time.Time
	log    *slog.Logger

	onAssignmentPublished AssignmentHook
	onAssignmentWithdrawn AssignmentWithdrawHook
	onFeedback            FeedbackHook
	onResourcePublished   ResourceHook
	onResourceWithdrawn   ResourceWithdrawHook
}

// NewService creates the homework service, keeping file bytes in store.
func NewService(pool *pgxpool.Pool, store storage.Store, limits Limits) *Service {
	if limits.MaxUploadBytes <= 0 || limits.MaxUploadBytes > defaultMaxUpload {
		limits.MaxUploadBytes = defaultMaxUpload
	}
	if limits.MaxInstitutionBytes < 0 {
		limits.MaxInstitutionBytes = 0
	}
	return &Service{pool: pool, q: db.New(pool), store: store, limits: limits, now: time.Now, log: slog.Default()}
}

// SetOnAssignmentPublished sets the hook told of every assignment published,
// or changed while published. It is set once, before the service is used.
func (s *Service) SetOnAssignmentPublished(fn AssignmentHook) { s.onAssignmentPublished = fn }

// SetOnAssignmentWithdrawn sets the hook told of every assignment archived or deleted.
func (s *Service) SetOnAssignmentWithdrawn(fn AssignmentWithdrawHook) { s.onAssignmentWithdrawn = fn }

// SetOnFeedback sets the hook told of every submission graded or returned.
func (s *Service) SetOnFeedback(fn FeedbackHook) { s.onFeedback = fn }

// SetOnResourcePublished sets the hook told of every resource published.
func (s *Service) SetOnResourcePublished(fn ResourceHook) { s.onResourcePublished = fn }

// SetOnResourceWithdrawn sets the hook told of every resource archived or deleted.
func (s *Service) SetOnResourceWithdrawn(fn ResourceWithdrawHook) { s.onResourceWithdrawn = fn }

// MaxUploadBytes is the largest file the service accepts.
func (s *Service) MaxUploadBytes() int64 { return s.limits.MaxUploadBytes }

// ── Permissions ────────────────────────────────────────────────────

// canManage reports whether the actor sets homework for anyone and changes,
// grades or deletes anyone's.
func canManage(a Actor) bool { return a.Has(rbac.HomeworkManage) }

// canTeach reports whether the actor sets homework and shares resources at all.
func canTeach(a Actor) bool { return a.HasAny(rbac.HomeworkTeach, rbac.HomeworkManage) }

// canBrowse reports whether the actor reads the board and the library (a
// teacher's without homework.view being its own).
func canBrowse(a Actor) bool {
	return a.HasAny(rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage)
}

// seesWholeBoard reports whether the actor reads everyone's assignments and
// resources, not only its own.
func seesWholeBoard(a Actor) bool { return a.HasAny(rbac.HomeworkView, rbac.HomeworkManage) }

// hasHomework reports whether the actor reaches the module at all.
func hasHomework(a Actor) bool {
	return a.HasAny(rbac.HomeworkSelf, rbac.HomeworkSubmit, rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage)
}

// readsAsLearner reports whether the actor has homework of its own (or its wards').
func readsAsLearner(a Actor) bool { return a.HasAny(rbac.HomeworkSelf, rbac.HomeworkSubmit) }

// mayChange reports whether the actor may edit, publish, close, archive,
// delete or grade what author wrote: anything with homework.manage, else its
// own with homework.teach.
func mayChange(a Actor, author pgtype.Int8) bool {
	if canManage(a) {
		return true
	}
	return a.Has(rbac.HomeworkTeach) && author.Valid && author.Int64 == a.UserID
}

func isAuthor(a Actor, author pgtype.Int8) bool { return author.Valid && author.Int64 == a.UserID }

// ── Conversions ────────────────────────────────────────────────────

// scoped is ctx bound to the actor's institution, so every connection it
// takes reads (under row-level security) that institution's rows alone.
func scoped(ctx context.Context, a Actor) context.Context {
	return tenant.WithInstitution(ctx, a.InstitutionID)
}

// stamp is an instant as kept: UTC, to the millisecond, so it survives a
// round trip through a browser's Date unchanged.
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

func pgOptFloat(v *float64) pgtype.Float8 {
	if v == nil {
		return pgtype.Float8{}
	}
	return pgtype.Float8{Float64: *v, Valid: true}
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

// optNumeric is a NUMERIC column as a number, nil for NULL.
func optNumeric(n pgtype.Numeric) *float64 {
	if !n.Valid {
		return nil
	}
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return nil
	}
	v := math.Round(f.Float64*100) / 100
	return &v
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

func oneOf(values []string) string { return strings.Join(values, ", ") }

// ── Validation ─────────────────────────────────────────────────────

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

// cleanLine is cleanText for a single line (a title, a label).
func cleanLine(field, s string, max int, required bool) (string, error) {
	s, err := cleanText(field, s, max, required)
	if err == nil && strings.ContainsAny(s, "\r\n\t") {
		return "", invalid("%s must be a single line", field)
	}
	return s, err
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
	if !utf8.ValidString(term) || strings.ContainsRune(term, 0) {
		return "", invalid("search contains invalid characters")
	}
	return "%" + httpx.LikeEscaper.Replace(term) + "%", nil
}

// parseInstant reads an RFC 3339 time, keeping the offset it was written in.
func parseInstant(field, raw string) (time.Time, int32, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, 0, invalid("%s must be an RFC 3339 time with its UTC offset", field)
	}
	_, offset := t.Zone()
	if offset%60 != 0 || offset/60 > maxOffsetMinutes || offset/60 < -maxOffsetMinutes {
		return time.Time{}, 0, invalid("%s has an invalid UTC offset", field)
	}
	return stamp(t), int32(offset / 60), nil
}

// checkMarks refuses marks outside [0, max] or with more than two decimals.
func checkMarks(field string, v float64, max float64, positive bool) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || (positive && v == 0) || v > max {
		if positive {
			return invalid("%s must be more than 0 and at most %s", field, trimFloat(max))
		}
		return invalid("%s must be between 0 and %s", field, trimFloat(max))
	}
	if math.Abs(math.Round(v*100)/100-v) > 1e-9 {
		return invalid("%s may have at most two decimal places", field)
	}
	return nil
}

func trimFloat(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

// cleanURL accepts an absolute http(s) URL with a host and no credentials:
// never javascript:, data:, a relative path or a smuggled user name.
func cleanURL(field, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", invalid("%s is required", field)
	}
	if len(raw) > MaxURLLen {
		return "", invalid("%s must be at most %d characters", field, MaxURLLen)
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f || !utf8.ValidRune(r) {
			return "", invalid("%s must not contain spaces or control characters", field)
		}
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return "", invalid("%s must be an http or https URL", field)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", invalid("%s must be an http or https URL", field)
	}
	if u.User != nil {
		return "", invalid("%s must not contain a user name or password", field)
	}
	return raw, nil
}

// targetTypesFor is what an audience's selectors may name.
var targetTypesFor = map[string]string{
	AudienceGrades:      TargetGrade,
	AudienceSections:    TargetSection,
	AudienceIndividuals: TargetStudent,
}

func targetKey(t TargetRef) string { return fmt.Sprintf("%s:%d", t.Type, t.ID) }

// normalizeTargets checks an audience's selectors, dropping repeats, in a
// stable order. A school-wide audience has none.
func normalizeTargets(audience string, refs []TargetRef) ([]TargetRef, error) {
	if audience == AudienceSchool {
		if len(refs) > 0 {
			return nil, invalid("a school-wide audience takes no targets")
		}
		return []TargetRef{}, nil
	}
	want, ok := targetTypesFor[audience]
	if !ok {
		return nil, invalid("unknown audience %q", audience)
	}
	seen := make(map[string]bool, len(refs))
	out := make([]TargetRef, 0, len(refs))
	for _, t := range refs {
		t = TargetRef{Type: strings.TrimSpace(t.Type), ID: t.ID}
		if t.Type != want {
			return nil, invalid("a %s audience is addressed to %ss", audience, want)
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
		return nil, invalid("choose who it is for")
	}
	if len(out) > MaxTargets {
		return nil, invalid("at most %d targets", MaxTargets)
	}
	slices.SortFunc(out, func(a, b TargetRef) int {
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	return out, nil
}

// validateTargets checks every selector names a record of the actor's
// institution, active unless it was already a selector (existing), and,
// without homework.manage, one the actor teaches (only those it adds: a
// selector kept from before stays).
func validateTargets(ctx context.Context, q *db.Queries, actor Actor, audience string, targets []TargetRef, existing map[string]bool) error {
	if audience == AudienceSchool {
		if !canManage(actor) {
			return forbidden("sharing with the whole school needs the %s permission", rbac.HomeworkManage)
		}
		return nil
	}
	if audience == AudienceGrades && !canManage(actor) {
		return forbidden("setting work for whole grades needs the %s permission", rbac.HomeworkManage)
	}
	inst := actor.InstitutionID
	ids := make([]int64, 0, len(targets))
	var added []int64
	for _, t := range targets {
		ids = append(ids, t.ID)
		if !existing[targetKey(t)] {
			added = append(added, t.ID)
		}
	}
	found := map[int64]bool{}
	var err error
	switch audience {
	case AudienceGrades:
		var rows []db.ValidateInstitutionGradesRow
		rows, err = q.ValidateInstitutionGrades(ctx, db.ValidateInstitutionGradesParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case AudienceSections:
		var rows []db.ValidateInstitutionSectionsRow
		rows, err = q.ValidateInstitutionSections(ctx, db.ValidateInstitutionSectionsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case AudienceIndividuals:
		var rows []db.ValidateInstitutionStudentsRow
		rows, err = q.ValidateInstitutionStudents(ctx, db.ValidateInstitutionStudentsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	}
	if err != nil {
		return fmt.Errorf("failed to check targets: %w", err)
	}
	for _, t := range targets {
		active, ok := found[t.ID]
		if !ok {
			return badRef("%s %d not found", t.Type, t.ID)
		}
		if !active && !existing[targetKey(t)] {
			return badRef("%s %d is not active", t.Type, t.ID)
		}
	}
	if canManage(actor) || len(added) == 0 {
		return nil
	}
	switch audience {
	case AudienceSections:
		taught, err := q.FilterTeacherSectionIDs(ctx, db.FilterTeacherSectionIDsParams{
			InstitutionID: inst, SectionIds: added, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught sections: %w", err)
		}
		if len(taught) != len(added) {
			return forbidden("you can only set work for active sections you teach")
		}
	case AudienceIndividuals:
		taught, err := q.FilterTeacherStudentIDs(ctx, db.FilterTeacherStudentIDsParams{
			InstitutionID: inst, StudentIds: added, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught students: %w", err)
		}
		if len(taught) != len(added) {
			return forbidden("you can only set work for active students in the sections you teach")
		}
	}
	return nil
}

func targetTypesAndIDs(targets []TargetRef) ([]string, []int64) {
	types := make([]string, len(targets))
	ids := make([]int64, len(targets))
	for i, t := range targets {
		types[i], ids[i] = t.Type, t.ID
	}
	return types, ids
}

// validateCourse checks a course is the institution's, and active unless it
// is the one kept from before.
func validateCourse(ctx context.Context, q *db.Queries, inst int32, id int32, kept *int32) (string, error) {
	c, err := q.GetSchedulingCourse(ctx, db.GetSchedulingCourseParams{ID: id, InstitutionID: inst})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", badRef("course %d not found", id)
	}
	if err != nil {
		return "", fmt.Errorf("failed to load course: %w", err)
	}
	if c.Status != "active" && (kept == nil || *kept != id) {
		return "", badRef("course %s is not active", c.Name)
	}
	return c.Name, nil
}

// resolveTerm checks a named term, or finds the one covering day (nil when none does).
func resolveTerm(ctx context.Context, q *db.Queries, inst int32, termID *int32, day time.Time) (*int32, error) {
	if termID != nil {
		if *termID <= 0 {
			return nil, invalid("academic_term_id must be positive")
		}
		if _, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: *termID, InstitutionID: inst}); errors.Is(err, pgx.ErrNoRows) {
			return nil, badRef("academic term %d not found", *termID)
		} else if err != nil {
			return nil, fmt.Errorf("failed to load term: %w", err)
		}
		return termID, nil
	}
	date, _ := time.Parse(time.DateOnly, day.Format(time.DateOnly))
	term, err := q.GetAcademicTermForDate(ctx, db.GetAcademicTermForDateParams{
		InstitutionID: inst, OnDate: pgtype.Date{Time: date, Valid: true},
	})
	switch {
	case err == nil:
		return &term.ID, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, fmt.Errorf("failed to find the term: %w", err)
	}
}

// ── Cursors ────────────────────────────────────────────────────────

// pageCursor is where a page ends: its last item's sort key.
type pageCursor struct {
	At     string `json:"t,omitempty"`
	Name   string `json:"n,omitempty"`
	Pinned bool   `json:"p,omitempty"`
	ID     int64  `json:"i"`
}

func encodeCursor(c pageCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (pageCursor, error) {
	var c pageCursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &c) != nil || c.ID <= 0 {
		return c, invalid("invalid cursor")
	}
	return c, nil
}

func (c pageCursor) time() (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, c.At)
	if err != nil {
		return time.Time{}, invalid("invalid cursor")
	}
	return t, nil
}

// ── Learners ───────────────────────────────────────────────────────

// learnerScope is whose homework a feed is read for: the account's own
// student record, or one of its wards (the one asked for, else the first),
// and the wards to pick from.
type learnerScope struct {
	learner *LearnerRef
	wards   []WardItem
	wardID  *int64
}

// resolveLearner is the learner a feed is read for: the ward asked for
// (refused unless it is one of the account's), else the account's own
// active student record, else its first ward; nil when it has none.
func (s *Service) resolveLearner(ctx context.Context, q *db.Queries, actor Actor, wardID *int64) (learnerScope, error) {
	var out learnerScope
	if wardID != nil && *wardID <= 0 {
		return out, invalid("ward_id must be positive")
	}
	rows, err := q.ListHomeworkWards(ctx, db.ListHomeworkWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return out, fmt.Errorf("failed to list wards: %w", err)
	}
	out.wards = make([]WardItem, len(rows))
	for i, r := range rows {
		out.wards[i] = WardItem{StudentID: r.StudentID, FullName: r.FullName, ClassName: r.ClassName}
		if wardID != nil && r.StudentID == *wardID {
			out.learner = &LearnerRef{StudentID: r.StudentID, FullName: r.FullName, ClassName: r.ClassName}
			out.wardID = wardID
		}
	}
	if wardID != nil {
		if out.learner == nil {
			return out, invalid("ward_id is not one of your wards")
		}
		return out, nil
	}
	own, err := q.GetActiveStudentByUser(ctx, db.GetActiveStudentByUserParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	switch {
	case err == nil:
		out.learner = &LearnerRef{StudentID: own.ID, FullName: own.FullName, ClassName: own.ClassName, IsSelf: true}
	case !errors.Is(err, pgx.ErrNoRows):
		return out, fmt.Errorf("failed to load your student record: %w", err)
	case len(out.wards) > 0:
		w := out.wards[0]
		out.learner = &LearnerRef{StudentID: w.StudentID, FullName: w.FullName, ClassName: w.ClassName}
		out.wardID = &w.StudentID
	}
	return out, nil
}

// learnerIDs is every learner whose work the account reads: its own active
// student record and its active wards.
func learnerIDs(ctx context.Context, q *db.Queries, actor Actor) ([]int64, error) {
	var ids []int64
	own, err := q.GetActiveStudentByUser(ctx, db.GetActiveStudentByUserParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	switch {
	case err == nil:
		ids = append(ids, own.ID)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("failed to load your student record: %w", err)
	}
	wards, err := q.ListHomeworkWards(ctx, db.ListHomeworkWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return nil, fmt.Errorf("failed to list wards: %w", err)
	}
	for _, w := range wards {
		ids = append(ids, w.StudentID)
	}
	return ids, nil
}

// assignmentVisibleTo reports whether an assignment is any of the learners'.
func assignmentVisibleTo(ctx context.Context, q *db.Queries, inst int32, assignmentID int64, learners []int64) (bool, error) {
	for _, id := range learners {
		_, err := q.CheckAssignmentVisibleForLearner(ctx, db.CheckAssignmentVisibleForLearnerParams{
			StudentID: id, InstitutionID: inst, AssignmentID: assignmentID,
		})
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("failed to check assignment visibility: %w", err)
		}
	}
	return false, nil
}

// resourceVisibleTo reports whether a resource is shared with any of the learners.
func resourceVisibleTo(ctx context.Context, q *db.Queries, inst int32, resourceID int64, learners []int64) (bool, error) {
	for _, id := range learners {
		_, err := q.CheckResourceVisibleForLearner(ctx, db.CheckResourceVisibleForLearnerParams{
			StudentID: id, InstitutionID: inst, ResourceID: resourceID,
		})
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("failed to check resource visibility: %w", err)
		}
	}
	return false, nil
}

// teachesAudience reports whether the actor teaches any of an item's
// sections or students.
func teachesAudience(ctx context.Context, q *db.Queries, actor Actor, targets []TargetRef) (bool, error) {
	var sections, students []int64
	for _, t := range targets {
		switch t.Type {
		case TargetSection:
			sections = append(sections, t.ID)
		case TargetStudent:
			students = append(students, t.ID)
		}
	}
	if len(sections) > 0 {
		ids, err := q.FilterTeacherSectionIDs(ctx, db.FilterTeacherSectionIDsParams{
			InstitutionID: actor.InstitutionID, SectionIds: sections, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return false, fmt.Errorf("failed to check taught sections: %w", err)
		}
		if len(ids) > 0 {
			return true, nil
		}
	}
	if len(students) > 0 {
		ids, err := q.FilterTeacherStudentIDs(ctx, db.FilterTeacherStudentIDsParams{
			InstitutionID: actor.InstitutionID, StudentIds: students, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return false, fmt.Errorf("failed to check taught students: %w", err)
		}
		return len(ids) > 0, nil
	}
	return false, nil
}

// ── Attachments and the files they hold ────────────────────────────

// attachment is an attachment as it will be stored.
type attachment struct {
	fileID int64
	kind   string
	label  string
	url    string
}

// normalizeAttachments checks attachments as written: each one file or one
// http(s) link, at most MaxAttachments, no file twice.
func normalizeAttachments(in []AttachmentInput) ([]attachment, error) {
	if len(in) > MaxAttachments {
		return nil, invalid("at most %d attachments", MaxAttachments)
	}
	out := make([]attachment, 0, len(in))
	seen := map[int64]bool{}
	for i, a := range in {
		label, err := cleanLine(fmt.Sprintf("attachment %d's label", i+1), a.Label, MaxLabelLen, false)
		if err != nil {
			return nil, err
		}
		hasURL := strings.TrimSpace(a.ExternalURL) != ""
		switch {
		case a.FileObjectID != nil && hasURL:
			return nil, invalid("attachment %d is either a file or a link, not both", i+1)
		case a.FileObjectID != nil:
			if *a.FileObjectID <= 0 {
				return nil, invalid("attachment %d has an invalid file id", i+1)
			}
			if seen[*a.FileObjectID] {
				return nil, invalid("file %d is attached twice", *a.FileObjectID)
			}
			seen[*a.FileObjectID] = true
			out = append(out, attachment{fileID: *a.FileObjectID, kind: AttachmentFile, label: label})
		case hasURL:
			link, err := cleanURL(fmt.Sprintf("attachment %d's link", i+1), a.ExternalURL)
			if err != nil {
				return nil, err
			}
			out = append(out, attachment{kind: AttachmentLink, label: label, url: link})
		default:
			return nil, invalid("attachment %d needs a file or a link", i+1)
		}
	}
	return out, nil
}

func fileIDsOf(atts []attachment) []int64 {
	var ids []int64
	for _, a := range atts {
		if a.kind == AttachmentFile {
			ids = append(ids, a.fileID)
		}
	}
	return ids
}

// attachmentColumns is attachments as the batch inserts take them.
func attachmentColumns(atts []attachment) (fileIDs []int64, kinds, labels, urls []string, orders []int32) {
	for i, a := range atts {
		fileIDs = append(fileIDs, a.fileID)
		kinds = append(kinds, a.kind)
		labels = append(labels, a.label)
		urls = append(urls, a.url)
		orders = append(orders, int32(i+1))
	}
	return
}

// claimFiles locks the files an owner is about to hold and checks each is
// either already attached to that very owner (kept), or a pending upload of
// the actor's own; anything else (another account's upload, another item's
// file, a purged one) is refused alike, so ids reveal nothing. It returns the
// pending ones, to attach once the owner exists.
func claimFiles(ctx context.Context, q *db.Queries, actor Actor, ownerKind string, ownerID int64, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := q.GetFileObjectsForUpdate(ctx, db.GetFileObjectsForUpdateParams{InstitutionID: actor.InstitutionID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("failed to load files: %w", err)
	}
	byID := make(map[int64]db.GetFileObjectsForUpdateRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	var pending []int64
	for _, id := range ids {
		r, ok := byID[id]
		switch {
		case !ok:
		case r.Status == "attached" && ownerID > 0 && r.OwnerKind == ownerKind && r.OwnerID.Valid && r.OwnerID.Int64 == ownerID:
			continue
		case r.Status == "pending" && r.UploadedByUserID.Valid && r.UploadedByUserID.Int64 == actor.UserID:
			pending = append(pending, id)
			continue
		}
		return nil, badRef("file %d is not an upload of yours that can be attached", id)
	}
	return pending, nil
}

// attachFiles marks claimed uploads as the owner's.
func attachFiles(ctx context.Context, q *db.Queries, inst int32, ownerKind string, ownerID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	n, err := q.AttachFileObjects(ctx, db.AttachFileObjectsParams{InstitutionID: inst, Ids: ids, OwnerKind: ownerKind, OwnerID: ownerID})
	if err != nil {
		return fmt.Errorf("failed to attach files: %w", err)
	}
	if n != int64(len(ids)) {
		return badRef("an upload was attached elsewhere meanwhile; try again")
	}
	return nil
}

// released is files marked deleted in a transaction, whose bytes and rows
// are removed once it commits (purge).
type released struct {
	inst int32
	ids  []int64
	keys []string
}

// releaseFiles marks files no longer held as deleted (inside the caller's
// transaction), adding them to rel.
func releaseFiles(ctx context.Context, q *db.Queries, inst int32, ids []int64, rel *released) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.MarkFileObjectsDeleted(ctx, db.MarkFileObjectsDeletedParams{InstitutionID: inst, Ids: ids})
	if err != nil {
		return fmt.Errorf("failed to release files: %w", err)
	}
	rel.inst = inst
	for _, r := range rows {
		rel.ids = append(rel.ids, r.ID)
		rel.keys = append(rel.keys, r.StorageKey)
	}
	return nil
}

// dropped is the ids of before that are not in after.
func dropped(before, after []int64) []int64 {
	var out []int64
	for _, id := range before {
		if !slices.Contains(after, id) {
			out = append(out, id)
		}
	}
	return out
}

// purge removes released files' bytes, then their rows, after the change
// that released them committed. It is best effort: a row whose bytes could
// not be removed stays (deleted) for a later attempt, and is never served.
func (s *Service) purge(ctx context.Context, rel released) {
	if len(rel.ids) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	var gone []int64
	for i, key := range rel.keys {
		if err := s.store.Delete(ctx, key); err != nil {
			s.log.WarnContext(ctx, "failed to delete a released file", "file_id", rel.ids[i], "error", err)
			continue
		}
		gone = append(gone, rel.ids[i])
	}
	if len(gone) == 0 {
		return
	}
	if err := s.q.DeleteFileObjectRows(tenant.WithInstitution(ctx, rel.inst), db.DeleteFileObjectRowsParams{
		InstitutionID: rel.inst, Ids: gone,
	}); err != nil {
		s.log.WarnContext(ctx, "failed to delete released file rows", "count", len(gone), "error", err)
	}
}

// attachmentItem converts an attachment row.
func attachmentItem(id int64, kind, label, link string, fileID pgtype.Int8, name, mimeType string, size int64) AttachmentItem {
	return AttachmentItem{
		ID: id, AttachmentType: kind, Label: label, ExternalURL: link,
		FileObjectID: optInt8(fileID), FileName: name, MimeType: mimeType, ByteSize: size,
	}
}

// ── Summary and options ────────────────────────────────────────────

// Summary is the figures heading the homework page, each set one aggregate
// query: with homework.view, teach or manage the board's (an account's own
// without view or manage); otherwise its learner's (its own, or a ward's).
func (s *Service) Summary(ctx context.Context, actor Actor, wardID *int64) (*Summary, error) {
	if !hasHomework(actor) {
		return nil, forbidden("homework needs a homework permission")
	}
	ctx = scoped(ctx, actor)
	now := stamp(s.now())
	if canBrowse(actor) {
		params := db.GetHomeworkBoardSummaryParams{
			InstitutionID: actor.InstitutionID,
			NowAt:         pgTime(now),
			WeekEnd:       pgTime(now.Add(7 * 24 * time.Hour)),
			AllDrafts:     canManage(actor),
			ActorUserID:   actor.UserID,
		}
		if !seesWholeBoard(actor) {
			params.CreatedByUserID = pgtype.Int8{Int64: actor.UserID, Valid: true}
		}
		row, err := s.q.GetHomeworkBoardSummary(ctx, params)
		if err != nil {
			return nil, fmt.Errorf("failed to summarise the homework board: %w", err)
		}
		return &Summary{
			RoleScope: SummaryBoard, ActiveAssignments: row.ActiveAssignments, DueNext7Days: row.DueNext7Days,
			NeedsGrading: row.NeedsGrading, PublishedResources: row.PublishedResources, DraftAssignments: row.DraftAssignments,
			Wards: []WardItem{},
		}, nil
	}
	scope, err := s.resolveLearner(ctx, s.q, actor, wardID)
	if err != nil {
		return nil, err
	}
	out := &Summary{RoleScope: SummarySelf, Learner: scope.learner, Wards: scope.wards, WardID: scope.wardID}
	if scope.learner == nil {
		return out, nil
	}
	row, err := s.q.GetMyHomeworkSummary(ctx, db.GetMyHomeworkSummaryParams{
		StudentID: scope.learner.StudentID, InstitutionID: actor.InstitutionID, NowAt: pgTime(now),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to summarise your homework: %w", err)
	}
	out.PendingCount, out.OverdueCount, out.SubmittedCount = row.PendingCount, row.OverdueCount, row.SubmittedCount
	out.GradedCount, out.ResourcesCount = row.GradedCount, row.ResourcesCount
	return out, nil
}

// Options is what the actor may set homework for and share resources with:
// with homework.manage the institution's grades and sections, and its
// students matching search; with homework.teach alone the sections it
// teaches and their students. Courses are the active ones. Students are only
// listed for a search of at least two characters.
func (s *Service) Options(ctx context.Context, actor Actor, search string) (*Options, error) {
	if !canTeach(actor) {
		return nil, forbidden("setting homework needs the %s permission", rbac.HomeworkTeach)
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	manage := canManage(actor)
	out := &Options{
		Scope: "institution", CanTargetGrades: manage, CanShareSchool: manage,
		Courses: []TargetOption{}, Grades: []TargetOption{}, Sections: []TargetOption{}, Students: []TargetOption{},
		AllowedExtensions: storage.AllowedExtensions(), MaxUploadBytes: s.limits.MaxUploadBytes, MaxAttachments: MaxAttachments,
	}
	var teacher pgtype.Int8
	if !manage {
		out.Scope = "teaching"
		teacher = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	courses, err := s.q.ListSchedulingCourses(ctx, inst)
	if err != nil {
		return nil, fmt.Errorf("failed to list courses: %w", err)
	}
	for _, c := range courses {
		out.Courses = append(out.Courses, TargetOption{Type: "course", ID: int64(c.ID), Label: c.Name, Detail: c.Code})
	}
	sections, err := s.q.ListTargetSections(ctx, db.ListTargetSectionsParams{InstitutionID: inst, TeacherUserID: teacher})
	if err != nil {
		return nil, fmt.Errorf("failed to list sections: %w", err)
	}
	for _, r := range sections {
		out.Sections = append(out.Sections, TargetOption{Type: TargetSection, ID: r.ID, Label: r.Name, Detail: r.GradeName + " · " + r.TermName})
	}
	if manage {
		grades, err := s.q.ListTargetGrades(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list grades: %w", err)
		}
		for _, r := range grades {
			out.Grades = append(out.Grades, TargetOption{Type: TargetGrade, ID: r.ID, Label: r.Name, Detail: r.Code})
		}
	}
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) < 2 {
		return out, nil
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
		out.Students = append(out.Students, TargetOption{Type: TargetStudent, ID: r.ID, Label: r.FullName, Detail: detail})
	}
	return out, nil
}

package staffattendance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

// LeaveNotice is a leave application its deciders are to be told of.
type LeaveNotice struct {
	InstitutionID  int32
	LeaveID        int64
	StaffUserID    int64
	StaffName      string
	LeaveTypeName  string
	StartDate      time.Time
	EndDate        time.Time
	IsHalfDay      bool
	HalfDaySession string
	DaysCount      float64
	Reason         string
	// RecipientUserIDs are the active accounts that may decide it, the
	// applicant left out
	RecipientUserIDs []int64
	By               int64
}

// LeaveDecisionNotice is a leave approved, rejected, or cancelled by
// someone other than its applicant, whom it is to be told to.
type LeaveDecisionNotice struct {
	InstitutionID  int32
	LeaveID        int64
	StaffUserID    int64
	LeaveTypeName  string
	StartDate      time.Time
	EndDate        time.Time
	IsHalfDay      bool
	HalfDaySession string
	DaysCount      float64
	// Decision is approved, rejected or cancelled
	Decision string
	Note     string
	By       int64
}

// CoverageNotice is a class period a substitute is to be told they cover.
type CoverageNotice struct {
	InstitutionID    int32
	CoverageID       int64
	SubstituteUserID int64
	Date             time.Time
	PeriodName       string
	StartTime        string
	EndTime          string
	SectionName      string
	CourseName       string
	RoomNumber       string
	AbsentName       string
	// Reassigned: the cover existed and is given anew (another substitute,
	// or reinstated)
	Reassigned bool
	By         int64
}

// Alerts a change may take back.
const (
	// AlertLeaveSubmitted is a leave's request alert to its deciders
	AlertLeaveSubmitted = "leave_submitted"
	// AlertSubstituteAssigned is a cover's alert to its substitute
	AlertSubstituteAssigned = "substitute_assigned"
)

// AlertRef names one alert raised for a leave or a cover.
type AlertRef struct {
	Kind string
	ID   int64
}

// Hooks are told of what people are to hear about, with q bound to the
// transaction making the change, before it commits: an error rolls the
// change back, so whatever a hook writes commits with it or not at all.
type (
	LeaveHook    func(ctx context.Context, q *db.Queries, n LeaveNotice) error
	DecisionHook func(ctx context.Context, q *db.Queries, n LeaveDecisionNotice) error
	CoverageHook func(ctx context.Context, q *db.Queries, n CoverageNotice) error
	WithdrawHook func(ctx context.Context, q *db.Queries, institutionID int32, alerts ...AlertRef) error
)

// Service keeps the staff register, self check-in, leave and substitute
// cover. Each method is scoped to the actor's institution, taken from its
// token, never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	now  func() time.Time

	onLeaveSubmitted     LeaveHook
	onLeaveDecided       DecisionHook
	onSubstituteAssigned CoverageHook
	onAlertWithdrawn     WithdrawHook
}

// NewService creates the staff attendance service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool), now: time.Now}
}

// SetOnLeaveSubmitted sets the hook told of every leave applied for. It is
// set once, before the service is used.
func (s *Service) SetOnLeaveSubmitted(fn LeaveHook) { s.onLeaveSubmitted = fn }

// SetOnLeaveDecided sets the hook told of every leave approved, rejected, or
// cancelled by someone other than its applicant.
func (s *Service) SetOnLeaveDecided(fn DecisionHook) { s.onLeaveDecided = fn }

// SetOnSubstituteAssigned sets the hook told of every cover assigned.
func (s *Service) SetOnSubstituteAssigned(fn CoverageHook) { s.onSubstituteAssigned = fn }

// SetOnAlertWithdrawn sets the hook told of alerts that no longer hold: a
// leave request decided or cancelled, a cover cancelled.
func (s *Service) SetOnAlertWithdrawn(fn WithdrawHook) { s.onAlertWithdrawn = fn }

// SetClock replaces the service's clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) withdraw(ctx context.Context, q *db.Queries, inst int32, alerts ...AlertRef) error {
	if s.onAlertWithdrawn == nil || len(alerts) == 0 {
		return nil
	}
	return s.onAlertWithdrawn(ctx, q, inst, alerts...)
}

// ── Permissions ────────────────────────────────────────────────────

// canSelf: the account's own attendance, leave and duties.
func canSelf(a Actor) bool { return a.Has(rbac.StaffAttendanceSelf) }

// canBrowse: the institution's registers, leave and cover.
func canBrowse(a Actor) bool {
	return a.HasAny(rbac.StaffAttendanceView, rbac.StaffAttendanceMark, rbac.StaffAttendanceManage)
}

// canMark: marking the register and assigning cover.
func canMark(a Actor) bool { return a.HasAny(rbac.StaffAttendanceMark, rbac.StaffAttendanceManage) }

// canManage: deciding leave, the policy and leave types, and overriding entries.
func canManage(a Actor) bool { return a.Has(rbac.StaffAttendanceManage) }

// canExport: downloading reports.
func canExport(a Actor) bool { return a.Has(rbac.StaffAttendanceExport) }

// hasModule: anything of the module at all.
func hasModule(a Actor) bool {
	return a.HasAny(rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark,
		rbac.StaffAttendanceManage, rbac.StaffAttendanceExport)
}

// ── Transactions and the trail ─────────────────────────────────────

// scoped is ctx bound to the actor's institution, so every connection it
// takes reads (under row-level security) that institution's rows alone.
func scoped(ctx context.Context, a Actor) context.Context {
	return tenant.WithInstitution(ctx, a.InstitutionID)
}

// write runs fn in a transaction of the actor's institution.
func (s *Service) write(ctx context.Context, a Actor, fn func(q *db.Queries) error) error {
	return tenant.WithTenantTx(ctx, s.pool, a.InstitutionID, func(tx pgx.Tx) error {
		return fn(s.q.WithTx(tx))
	})
}

// logTx records ev as the actor's, inside the change's transaction.
func logTx(ctx context.Context, q *db.Queries, a Actor, ev audit.Event) error {
	ev.InstitutionID = a.InstitutionID
	ev.Category = audit.CategoryStaffAttendance
	if ev.ActorUserID == nil && a.UserID > 0 {
		ev.ActorUserID = audit.Ptr(a.UserID)
		if a.RoleID > 0 {
			ev.ActorRoleID = audit.Ptr(a.RoleID)
		}
		ev.ActorRoleSlug = a.Role
	}
	return audit.LogTx(ctx, q, ev)
}

// ── Dates and times ────────────────────────────────────────────────

// day is a calendar date at midnight UTC.
func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// parseDate reads a YYYY-MM-DD calendar date.
func parseDate(field, raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, invalid("%s is required", field)
	}
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, invalid("%s must be a YYYY-MM-DD date", field)
	}
	if t.Year() < 1970 || t.Year() > 9999 {
		return time.Time{}, invalid("%s is out of range", field)
	}
	return t, nil
}

func formatDate(t time.Time) string { return t.Format(time.DateOnly) }

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: day(t), Valid: true} }

func fromPgDate(d pgtype.Date) time.Time { return day(d.Time) }

func pgDateString(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return formatDate(fromPgDate(d))
}

// stamp is an instant as kept: UTC, to the millisecond.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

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

// clockTime is a TIME column as "HH:MM".
func clockTime(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	m := t.Microseconds / int64(time.Minute/time.Microsecond)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// offsetMinutes checks an optional UTC offset in minutes (0 when absent).
func offsetMinutes(v *int) (int, error) {
	if v == nil {
		return 0, nil
	}
	if *v < -maxOffsetMinutes || *v > maxOffsetMinutes {
		return 0, invalid("utc_offset_minutes must be between %d and %d", -maxOffsetMinutes, maxOffsetMinutes)
	}
	return *v, nil
}

// zone is the fixed zone of a UTC offset in minutes.
func zone(offset int) *time.Location { return time.FixedZone("", offset*60) }

// localToday is the calendar date it is now at a UTC offset.
func (s *Service) localToday(offset int) time.Time {
	return day(s.now().In(zone(offset)))
}

// isoWeekday is 1 = Monday .. 7 = Sunday.
func isoWeekday(t time.Time) int {
	if wd := int(t.Weekday()); wd != 0 {
		return wd
	}
	return 7
}

// ── Text ───────────────────────────────────────────────────────────

// cleanText trims s and refuses what PostgreSQL cannot store.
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

// cleanLine is cleanText for a single line.
func cleanLine(field, s string, max int, required bool) (string, error) {
	s, err := cleanText(field, s, max, required)
	if err == nil && strings.ContainsAny(s, "\r\n\t") {
		return "", invalid("%s must be a single line", field)
	}
	return s, err
}

// likePattern is a search term as an ILIKE pattern matching it anywhere.
func likePattern(term string) (pgtype.Text, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return pgtype.Text{}, nil
	}
	if utf8.RuneCountInString(term) > maxSearchLen {
		return pgtype.Text{}, invalid("search must be at most %d characters", maxSearchLen)
	}
	if !utf8.ValidString(term) || strings.ContainsRune(term, 0) {
		return pgtype.Text{}, invalid("search contains invalid characters")
	}
	return pgtype.Text{String: "%" + httpx.LikeEscaper.Replace(term) + "%", Valid: true}, nil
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

func oneOf(v string, allowed []string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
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

// positive is v as a pointer, nil when it is not positive (a COALESCEd id).
func positive(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}

// ── Cursors ────────────────────────────────────────────────────────

// pageCursor is where a page ends: its last item's sort key.
type pageCursor struct {
	Key string `json:"k"`
	ID  int64  `json:"i"`
}

func encodeCursor(c pageCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (*pageCursor, error) {
	if s == "" {
		return nil, nil
	}
	var c pageCursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &c) != nil || c.ID <= 0 || c.Key == "" {
		return nil, invalid("invalid cursor")
	}
	return &c, nil
}

// ── Database errors ────────────────────────────────────────────────

// uniqueViolation reports whether err is a unique violation of constraint
// (any unique violation when constraint is "").
func uniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}

// ── The member of staff an account is ──────────────────────────────

func staffRef(id, userID int64, name, employeeID, designation string, dept pgtype.Int4, deptName, status string) StaffRef {
	return StaffRef{
		StaffID: id, UserID: userID, FullName: name, EmployeeID: employeeID, Designation: designation,
		DepartmentID: optInt4(dept), DepartmentName: deptName, StaffStatus: status,
	}
}

// ownStaff is the member of staff the actor's account is, nil when it is none.
func ownStaff(ctx context.Context, q *db.Queries, a Actor) (*db.GetStaffAttendanceMemberByUserRow, error) {
	row, err := q.GetStaffAttendanceMemberByUser(ctx, db.GetStaffAttendanceMemberByUserParams{
		InstitutionID: a.InstitutionID, UserID: a.UserID,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("failed to load your staff profile: %w", err)
	}
	return &row, nil
}

func ownStaffRef(m *db.GetStaffAttendanceMemberByUserRow) *StaffRef {
	if m == nil {
		return nil
	}
	ref := staffRef(m.ID, m.UserID, m.FullName, m.EmployeeID, m.Designation, m.DepartmentID, m.DepartmentName, m.Status)
	return &ref
}

// employed reports whether a staff profile status still works here.
func employed(status string) bool { return status != staffResigned && status != staffRetired }

// requireOwnStaff is the actor's own staff profile for what only a working
// member of staff does: ErrNoStaffProfile without one, ErrInvalidState once
// it resigned or retired.
func requireOwnStaff(ctx context.Context, q *db.Queries, a Actor) (*db.GetStaffAttendanceMemberByUserRow, error) {
	m, err := ownStaff(ctx, q, a)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNoStaffProfile
	}
	if !employed(m.Status) {
		return nil, badState("your staff profile is %s", m.Status)
	}
	return m, nil
}

// ── Summary ────────────────────────────────────────────────────────

// Summary heads the page for the account: what it may do, its own day,
// leave and duties (with staff_attendance.self), and today's register,
// pending leave and uncovered periods (with view, mark or manage). Today is
// the calendar day at offset.
func (s *Service) Summary(ctx context.Context, actor Actor, offset *int) (*Summary, error) {
	if !hasModule(actor) {
		return nil, forbidden("staff attendance needs a staff attendance permission")
	}
	off, err := offsetMinutes(offset)
	if err != nil {
		return nil, err
	}
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	today := s.localToday(off)
	out := &Summary{
		Today: formatDate(today), CanSelf: canSelf(actor), CanBrowse: canBrowse(actor), CanMark: canMark(actor),
		CanManage: canManage(actor), CanExport: canExport(actor),
	}
	pol, err := loadPolicy(ctx, s.q, inst)
	if err != nil {
		return nil, err
	}
	out.AllowSelfCheckin = pol.allowSelf
	if out.CanManage {
		managers, err := s.q.CountActiveStaffAttendanceManagers(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to count leave managers: %w", err)
		}
		out.SoleManager = managers <= 1
	}
	me, err := ownStaff(ctx, s.q, actor)
	if err != nil {
		return nil, err
	}
	out.HasStaffProfile = me != nil
	out.Staff = ownStaffRef(me)
	if out.CanSelf && me != nil {
		self := &SelfSummary{}
		rec, err := s.q.GetStaffAttendanceDay(ctx, db.GetStaffAttendanceDayParams{
			InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(today),
		})
		switch {
		case err == nil:
			self.TodayStatus, self.CheckedIn, self.CheckedOut = rec.Status, rec.CheckInAt.Valid, rec.CheckOutAt.Valid
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, fmt.Errorf("failed to load today's attendance: %w", err)
		}
		// Not checked in today: a shift of yesterday may still be open
		if !self.CheckedIn {
			prev := today.AddDate(0, 0, -1)
			yest, err := s.q.GetStaffAttendanceDay(ctx, db.GetStaffAttendanceDayParams{
				InstitutionID: inst, StaffID: me.ID, AttendanceDate: pgDate(prev),
			})
			switch {
			case err == nil:
				if yest.CheckInAt.Valid && !yest.CheckOutAt.Valid {
					date := formatDate(prev)
					self.CheckedIn, self.CheckedOut, self.OpenCheckInDate = true, false, &date
				}
			case !errors.Is(err, pgx.ErrNoRows):
				return nil, fmt.Errorf("failed to load yesterday's attendance: %w", err)
			}
		}
		if self.PendingLeave, err = s.q.CountPendingStaffLeave(ctx, db.CountPendingStaffLeaveParams{
			InstitutionID: inst, StaffID: pgtype.Int8{Int64: me.ID, Valid: true},
		}); err != nil {
			return nil, fmt.Errorf("failed to count your pending leave: %w", err)
		}
		if self.UpcomingDuties, err = s.q.CountUpcomingStaffCoverages(ctx, db.CountUpcomingStaffCoveragesParams{
			InstitutionID: inst, StaffID: me.ID, FromDate: pgDate(today),
		}); err != nil {
			return nil, fmt.Errorf("failed to count your duties: %w", err)
		}
		out.Self = self
	}
	if out.CanBrowse {
		counts, err := s.q.GetStaffRegisterCounts(ctx, db.GetStaffRegisterCountsParams{AttendanceDate: pgDate(today), InstitutionID: inst})
		if err != nil {
			return nil, fmt.Errorf("failed to count today's register: %w", err)
		}
		c := registerCounts(counts)
		out.Register = &c
		pending, err := s.q.CountPendingStaffLeave(ctx, db.CountPendingStaffLeaveParams{InstitutionID: inst})
		if err != nil {
			return nil, fmt.Errorf("failed to count pending leave: %w", err)
		}
		out.PendingLeave = &pending
		rows, err := s.q.ListStaffCoverageDay(ctx, db.ListStaffCoverageDayParams{CoverageDate: pgDate(today), InstitutionID: inst})
		if err != nil {
			return nil, fmt.Errorf("failed to list today's cover: %w", err)
		}
		uncovered := 0
		for _, r := range rows {
			if r.CoverageID == 0 || r.CoverageStatus == CoverageCancelled {
				uncovered++
			}
		}
		out.UncoveredPeriods = &uncovered
	}
	return out, nil
}

func registerCounts(r db.GetStaffRegisterCountsRow) RegisterCounts {
	return RegisterCounts{
		Total: r.Total, Unmarked: r.Unmarked, Present: r.Present, Late: r.Late, Absent: r.Absent,
		HalfDay: r.HalfDay, OnLeave: r.OnLeave, Holiday: r.Holiday, OnDuty: r.OnDuty,
	}
}

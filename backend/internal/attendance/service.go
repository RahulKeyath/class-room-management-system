package attendance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

const (
	clockLayout = "15:04"
	dateLayout  = "2006-01-02"
)

var (
	// ErrSectionNotFound is returned when a section is missing or belongs to another institution.
	ErrSectionNotFound = errors.New("section not found")
	// ErrNotAssigned is returned when an account without attendance oversight
	// reaches a section (or a student of one) it is not assigned to.
	ErrNotAssigned = errors.New("you do not teach this section")
	// ErrOversightOnly is returned when an account without attendance oversight
	// asks for a school-wide attendance report.
	ErrOversightOnly = errors.New("school-wide attendance reports need attendance oversight")
	// ErrSectionClosed is returned when attendance is recorded for an archived section.
	ErrSectionClosed = errors.New("section is archived")
	// ErrDateOutsideTerm is returned when a date falls outside the section's term.
	ErrDateOutsideTerm = errors.New("date is outside the section's academic term")
	// ErrPeriodNotFound is returned when a period is missing or belongs to another institution.
	ErrPeriodNotFound = errors.New("period not found")
	// ErrBreakPeriod is returned when attendance is taken for a break.
	ErrBreakPeriod = errors.New("attendance cannot be taken for a break")
	// ErrStudentNotInSection is returned when a batch names a student who is not active in the section.
	ErrStudentNotInSection = errors.New("student is not active in this section")
	// ErrStudentNotFound is returned when a student is missing or belongs to another institution.
	ErrStudentNotFound = errors.New("student not found")
	// ErrTermNotFound is returned when the requested term, or a current term, does not exist.
	ErrTermNotFound = errors.New("academic term not found")
	// ErrNoHistory is returned when the signed-in account has no attendance of its own.
	ErrNoHistory = errors.New("no attendance history is available")
	// ErrInvalidReference is returned when a referenced record is not one the caller may use.
	ErrInvalidReference = errors.New("invalid reference")
)

// demoDomains are the institutions whose sections get a week of demo attendance.
var demoDomains = []string{"northgate.edu", "beacon.edu"}

// demoSchoolDays is how many past weekdays of demo attendance are seeded.
const demoSchoolDays = 5

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// schoolWide reports whether the actor oversees every section's attendance.
// Anyone else who may see or take attendance is held to the sections they are
// assigned to: as class teacher, on the timetable or by a subject assignment.
func schoolWide(actor Actor) bool {
	return actor.Has(rbac.AttendanceEdit)
}

// teacherScope is the user a section query is narrowed to: the actor, unless
// they oversee every section.
func teacherScope(actor Actor) pgtype.Int8 {
	if schoolWide(actor) {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: actor.UserID, Valid: true}
}

// Service encapsulates the business logic for the attendance domain. Every
// method is scoped to the institution it is given, which handlers take from
// the authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// Set on a copy bound to a transaction (InTx), whose reads run in turn
	serial bool
	// Told of every register saved, inside its transaction (SetOnAttendanceSaved)
	onSaved RegisterHook
}

// SavedRegister is a register just saved: a section's attendance for a day,
// or one period of it.
type SavedRegister struct {
	InstitutionID int32
	SectionID     int64
	SectionName   string
	Date          time.Time
	// PeriodID is the period recorded; nil for the day's (homeroom) register
	PeriodID *int32
	MarkedBy int64
	// StudentIDs and Statuses are the records saved, side by side
	StudentIDs []int64
	Statuses   []string
}

// RegisterHook is told of a saved register with q bound to its transaction,
// before it commits: an error rolls the register back, so whatever the hook
// writes commits with it or not at all.
type RegisterHook func(ctx context.Context, q *db.Queries, reg SavedRegister) error

// SetOnAttendanceSaved sets the hook told of every saved register. It is set
// once, before the service is used.
func (s *Service) SetOnAttendanceSaved(fn RegisterHook) { s.onSaved = fn }

// NewService creates a new attendance service backed by the given
// PostgreSQL connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// InTx returns a copy of s whose reads run on tx, one query after another, so
// a caller can gather several services' figures in a single transaction. It
// holds no pool, so it is for reads only.
func (s *Service) InTx(tx pgx.Tx) *Service {
	return &Service{q: s.q.WithTx(tx), serial: true}
}

// SeedDemoAttendance marks the past week of school days in the demo
// institutions' sections, unless a section already has attendance.
func (s *Service) SeedDemoAttendance(ctx context.Context) (int64, error) {
	days := recentSchoolDays(nowFunc(), demoSchoolDays)
	dates := make([]pgtype.Date, len(days))
	for i, d := range days {
		dates[i] = pgDate(d)
	}
	n, err := s.q.SeedDemoAttendance(ctx, db.SeedDemoAttendanceParams{Days: dates, Domains: demoDomains})
	if err != nil {
		return 0, fmt.Errorf("failed to seed demo attendance: %w", err)
	}
	return n, nil
}

// GetRoster lists a section's active students with their attendance for a
// date and period, or for the day when periodID is nil.
func (s *Service) GetRoster(ctx context.Context, actor Actor, sectionID int64, date time.Time, periodID *int32) (*RosterResponse, error) {
	section, err := loadSection(ctx, s.q, actor, sectionID)
	if err != nil {
		return nil, err
	}
	periodName, err := loadPeriod(ctx, s.q, actor.InstitutionID, periodID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.GetSectionAttendanceRoster(ctx, db.GetSectionAttendanceRosterParams{
		InstitutionID:  actor.InstitutionID,
		AttendanceDate: pgDate(date),
		PeriodID:       optInt4(periodID),
		SectionID:      pgtype.Int8{Int64: sectionID, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load roster: %w", err)
	}

	roster := &RosterResponse{
		Section:    toSectionSummary(section),
		Date:       date.Format(dateLayout),
		PeriodID:   periodID,
		PeriodName: periodName,
		Students:   make([]RosterStudent, 0, len(rows)),
	}
	var present, absent, late, excused int64
	for _, row := range rows {
		student := RosterStudent{
			StudentID:       row.StudentID,
			AdmissionNumber: row.AdmissionNumber,
			RollNumber:      row.RollNumber,
			FullName:        row.StudentName,
			Email:           row.StudentEmail,
			Status:          AttendanceStatus(row.Status),
			Remarks:         row.Remarks,
		}
		if row.AttendanceID.Valid {
			student.AttendanceID = &row.AttendanceID.Int64
		}
		if row.MarkedByName.Valid {
			student.MarkedByName = &row.MarkedByName.String
		}
		if row.MarkedAt.Valid {
			at := row.MarkedAt.Time.UTC().Format(time.RFC3339)
			student.MarkedAt = &at
		}
		switch student.Status {
		case StatusPresent:
			present++
		case StatusAbsent:
			absent++
		case StatusLate:
			late++
		case StatusExcused:
			excused++
		}
		roster.Students = append(roster.Students, student)
	}
	roster.Summary = newCounts(int64(len(rows)), present, absent, late, excused)
	roster.IsMarked = roster.Summary.Unmarked < roster.Summary.Total
	return roster, nil
}

// SaveBatch records a section's attendance for a date and period (or the day)
// in one transaction, updating students already marked. The term recorded is
// the section's own, so records always agree with the section they belong to.
func (s *Service) SaveBatch(ctx context.Context, actor Actor, req BatchAttendanceRequest, date time.Time) (*BatchAttendanceResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	section, err := loadSection(ctx, q, actor, req.SectionID)
	if err != nil {
		return nil, err
	}
	if section.Status != "active" {
		return nil, ErrSectionClosed
	}
	if date.Before(section.TermStart.Time) || date.After(section.TermEnd.Time) {
		return nil, fmt.Errorf("%w (%s runs %s to %s)", ErrDateOutsideTerm, section.TermName,
			section.TermStart.Time.Format(dateLayout), section.TermEnd.Time.Format(dateLayout))
	}
	if _, err := loadPeriod(ctx, q, actor.InstitutionID, req.PeriodID); err != nil {
		return nil, err
	}

	ids, err := q.ListActiveSectionStudentIDs(ctx, db.ListActiveSectionStudentIDsParams{
		SectionID:     pgtype.Int8{Int64: req.SectionID, Valid: true},
		InstitutionID: actor.InstitutionID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list section students: %w", err)
	}
	enrolled := make(map[int64]bool, len(ids))
	for _, id := range ids {
		enrolled[id] = true
	}

	// Checked up front so a stray student is named, then written in one statement
	studentIDs := make([]int64, len(req.Records))
	statuses := make([]string, len(req.Records))
	remarks := make([]string, len(req.Records))
	for i, rec := range req.Records {
		if !enrolled[rec.StudentID] {
			return nil, fmt.Errorf("%w: student %d", ErrStudentNotInSection, rec.StudentID)
		}
		studentIDs[i] = rec.StudentID
		statuses[i] = string(rec.Status)
		remarks[i] = rec.Remarks
	}

	termID := section.AcademicTermID.Int32
	if len(req.Records) > 0 {
		if req.PeriodID == nil {
			_, err = q.UpsertDailyAttendanceRecords(ctx, db.UpsertDailyAttendanceRecordsParams{
				InstitutionID:  actor.InstitutionID,
				AcademicTermID: termID,
				SectionID:      req.SectionID,
				Date:           pgDate(date),
				MarkedByUserID: actor.UserID,
				StudentIds:     studentIDs,
				Statuses:       statuses,
				Remarks:        remarks,
			})
		} else {
			_, err = q.UpsertPeriodAttendanceRecords(ctx, db.UpsertPeriodAttendanceRecordsParams{
				InstitutionID:  actor.InstitutionID,
				AcademicTermID: termID,
				SectionID:      req.SectionID,
				Date:           pgDate(date),
				PeriodID:       *req.PeriodID,
				MarkedByUserID: actor.UserID,
				StudentIds:     studentIDs,
				Statuses:       statuses,
				Remarks:        remarks,
			})
		}
		if err != nil {
			return nil, fmt.Errorf("failed to save attendance: %w", err)
		}
		if err := logBatch(ctx, q, actor, section, req, date, statuses); err != nil {
			return nil, err
		}
		if s.onSaved != nil {
			if err := s.onSaved(ctx, q, SavedRegister{
				InstitutionID: actor.InstitutionID,
				SectionID:     section.ID,
				SectionName:   section.ClassName,
				Date:          date,
				PeriodID:      req.PeriodID,
				MarkedBy:      actor.UserID,
				StudentIDs:    studentIDs,
				Statuses:      statuses,
			}); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit attendance: %w", err)
	}

	roster, err := s.GetRoster(ctx, actor, req.SectionID, date, req.PeriodID)
	if err != nil {
		return nil, err
	}
	return &BatchAttendanceResponse{Saved: len(req.Records), Roster: *roster}, nil
}

// logBatch records a saved register as one event: how many students, and
// how many of each status. Overriding a past day's register under oversight
// (attendance.edit) is a warning.
func logBatch(ctx context.Context, q *db.Queries, actor Actor, section db.GetAttendanceSectionRow,
	req BatchAttendanceRequest, date time.Time, statuses []string) error {
	counts := map[string]int{}
	for _, st := range statuses {
		counts[st]++
	}
	day := date.Format(dateLayout)
	historical := day < time.Now().Format(dateLayout)
	severity := audit.SeverityInfo
	if historical && schoolWide(actor) {
		severity = audit.SeverityWarning
	}
	session := "the day"
	metadata := map[string]any{
		"date":             day,
		"period_id":        nil,
		"academic_term_id": section.AcademicTermID.Int32,
		"saved_count":      len(statuses),
		"status_counts":    counts,
		"historical":       historical,
		"oversight":        schoolWide(actor),
	}
	if req.PeriodID != nil {
		session = fmt.Sprintf("period #%d", *req.PeriodID)
		metadata["period_id"] = *req.PeriodID
	}
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategoryAttendance,
		Action:        "attendance.batch.saved",
		Severity:      severity,
		ResourceType:  "section",
		ResourceID:    audit.ID(section.ID),
		ResourceLabel: section.ClassName,
		Summary: fmt.Sprintf("Saved attendance for %d students of %s on %s (%s): %d present, %d absent, %d late, %d excused",
			len(statuses), section.ClassName, day, session,
			counts["present"], counts["absent"], counts["late"], counts["excused"]),
		Metadata: metadata,
	})
}

// GetActiveSession finds the class a teacher can take attendance for now: the
// period under way on their timetable, or else the section they are class
// teacher of, so homeroom can be taken before or between lessons.
func (s *Service) GetActiveSession(ctx context.Context, institutionID int32, userID int64, now time.Time) (*ActiveSessionResponse, error) {
	resp := &ActiveSessionResponse{Date: now.Format(dateLayout)}

	slot, err := s.q.GetTeacherCurrentSession(ctx, db.GetTeacherCurrentSessionParams{
		InstitutionID: institutionID,
		TeacherID:     userID,
		DayOfWeek:     isoWeekday(now),
		OnDate:        pgDate(now),
		AtTime:        clockOf(now),
	})
	switch {
	case err == nil:
		resp.HasActiveSession = true
		resp.Type = SessionPeriod
		resp.SectionID = slot.SectionID
		resp.ClassName = slot.ClassName
		resp.SectionName = slot.SectionName
		resp.GradeName = slot.GradeName
		resp.PeriodID = &slot.PeriodID
		resp.PeriodName = slot.PeriodName
		resp.StartTime = formatClock(slot.StartTime)
		resp.EndTime = formatClock(slot.EndTime)
		resp.CourseName = slot.CourseName
		resp.RoomNumber = slot.RoomNumber
		return resp, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("failed to find current class: %w", err)
	}

	homeroom, err := s.q.GetTeacherHomeroomSection(ctx, db.GetTeacherHomeroomSectionParams{
		InstitutionID: int4(institutionID),
		TeacherID:     pgtype.Int8{Int64: userID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return resp, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to find homeroom: %w", err)
	}
	resp.HasActiveSession = true
	resp.Type = SessionHomeroom
	resp.SectionID = homeroom.SectionID
	resp.ClassName = homeroom.ClassName
	resp.SectionName = homeroom.SectionName
	resp.GradeName = homeroom.GradeName
	resp.RoomNumber = homeroom.RoomNumber
	return resp, nil
}

// GetStats totals attendance for a date and period (or the day): the
// institution's, or for an actor without oversight that of the sections they
// are assigned to.
func (s *Service) GetStats(ctx context.Context, actor Actor, date time.Time, periodID *int32) (*StatsResponse, error) {
	institutionID := actor.InstitutionID
	if _, err := loadPeriod(ctx, s.q, institutionID, periodID); err != nil {
		return nil, err
	}
	row, err := s.q.GetDailyAttendanceMetrics(ctx, db.GetDailyAttendanceMetricsParams{
		InstitutionID:  institutionID,
		AttendanceDate: pgDate(date),
		PeriodID:       optInt4(periodID),
		TeacherID:      teacherScope(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load attendance totals: %w", err)
	}
	return &StatsResponse{
		Date:     date.Format(dateLayout),
		PeriodID: periodID,
		Counts:   newCounts(row.TotalEnrolled, row.PresentCount, row.AbsentCount, row.LateCount, row.ExcusedCount),
	}, nil
}

// ListSectionsSummary lists a term's sections (the current term by default)
// with their attendance for a date. Without attendance oversight, only the
// sections the actor is assigned to.
func (s *Service) ListSectionsSummary(ctx context.Context, actor Actor, date time.Time, periodID, termID *int32) (*SectionsSummaryResponse, error) {
	term, err := s.resolveTerm(ctx, actor.InstitutionID, termID)
	if err != nil {
		return nil, err
	}
	if _, err := loadPeriod(ctx, s.q, actor.InstitutionID, periodID); err != nil {
		return nil, err
	}
	params := db.GetSectionDailyStatsParams{
		AttendanceDate: pgDate(date),
		PeriodID:       optInt4(periodID),
		InstitutionID:  int4(actor.InstitutionID),
		AcademicTermID: int4(term.ID),
		TeacherID:      teacherScope(actor),
	}
	rows, err := s.q.GetSectionDailyStats(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to load section attendance: %w", err)
	}
	resp := &SectionsSummaryResponse{
		Date:     date.Format(dateLayout),
		PeriodID: periodID,
		Term:     term,
		Sections: make([]SectionStats, 0, len(rows)),
	}
	for _, row := range rows {
		resp.Sections = append(resp.Sections, SectionStats{
			SectionID:        row.SectionID,
			ClassName:        row.ClassName,
			SectionName:      row.SectionName,
			GradeName:        row.GradeName,
			RoomNumber:       row.RoomNumber,
			ClassTeacherName: row.ClassTeacherName,
			IsMarked:         row.IsMarked,
			Counts:           newCounts(row.TotalStudents, row.PresentCount, row.AbsentCount, row.LateCount, row.ExcusedCount),
		})
	}
	return resp, nil
}

// ListAtRisk lists a term's students (the current term by default) attending
// under 90% of at least three marked days. It spans the school, so it needs
// attendance oversight.
func (s *Service) ListAtRisk(ctx context.Context, actor Actor, termID *int32) (*AtRiskResponse, error) {
	if !schoolWide(actor) {
		return nil, ErrOversightOnly
	}
	institutionID := actor.InstitutionID
	term, err := s.resolveTerm(ctx, institutionID, termID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListAtRiskStudents(ctx, db.ListAtRiskStudentsParams{InstitutionID: institutionID, AcademicTermID: term.ID})
	if err != nil {
		return nil, fmt.Errorf("failed to list at-risk students: %w", err)
	}
	resp := &AtRiskResponse{Term: term, Students: make([]AtRiskStudent, 0, len(rows))}
	for _, row := range rows {
		resp.Students = append(resp.Students, AtRiskStudent{
			StudentID:            row.StudentID,
			AdmissionNumber:      row.AdmissionNumber,
			RollNumber:           row.RollNumber,
			FullName:             row.StudentName,
			ClassName:            row.ClassName,
			SectionName:          row.SectionName,
			TotalDays:            row.TotalDays,
			AbsentDays:           row.AbsentDays,
			LateDays:             row.LateDays,
			ExcusedDays:          row.ExcusedDays,
			AttendancePercentage: row.AttendancePercentage,
		})
	}
	return resp, nil
}

// MyHistory returns a student's attendance in a term (the current term by
// default). Who the student is comes from the account, never the request
// alone:
//
//   - an account that may see attendance (attendance.view or attendance.edit)
//     and names a student with studentID gets that student, when it oversees
//     attendance or is assigned to the student's section;
//   - otherwise, with attendance.self, the account's own student profile
//     (studentID is ignored), or else the linked ward studentID names (by
//     default the first);
//   - anyone else is refused.
func (s *Service) MyHistory(ctx context.Context, actor Actor, studentID *int64, termID *int32) (*HistoryResponse, error) {
	resp := &HistoryResponse{}
	faculty := actor.HasAny(rbac.AttendanceView, rbac.AttendanceEdit)

	switch {
	case studentID != nil && faculty:
		row, err := s.q.GetAttendanceStudent(ctx, db.GetAttendanceStudentParams{ID: *studentID, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrStudentNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("failed to fetch student: %w", err)
		}
		if !schoolWide(actor) {
			if !row.SectionID.Valid {
				return nil, ErrNotAssigned
			}
			if _, err := loadSection(ctx, s.q, actor, row.SectionID.Int64); err != nil {
				return nil, err
			}
		}
		resp.Student = StudentSummary{ID: row.ID, FullName: row.FullName, AdmissionNumber: row.AdmissionNumber, ClassName: row.ClassName}

	case actor.Has(rbac.AttendanceSelf):
		student, wards, err := s.ownLearner(ctx, actor, studentID)
		if err != nil {
			return nil, err
		}
		resp.Student, resp.Wards = student, wards

	case faculty:
		return nil, fmt.Errorf("%w: student_id is required", ErrInvalidReference)

	default:
		return nil, fmt.Errorf("%w: your role cannot see attendance histories", ErrNoHistory)
	}

	params := db.GetStudentAttendanceHistoryParams{StudentID: resp.Student.ID, InstitutionID: actor.InstitutionID}
	term, err := s.resolveTerm(ctx, actor.InstitutionID, termID)
	switch {
	case err == nil:
		resp.Term = &term
		params.AcademicTermID = int4(term.ID)
	case termID != nil || !errors.Is(err, ErrTermNotFound):
		return nil, err
	}
	// Without a current term, the whole history is shown

	rows, err := s.q.GetStudentAttendanceHistory(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to load attendance history: %w", err)
	}
	resp.Records = make([]HistoryRecord, 0, len(rows))
	for _, row := range rows {
		rec := HistoryRecord{
			ID:      row.ID,
			Date:    row.Date.Time.Format(dateLayout),
			Status:  AttendanceStatus(row.Status),
			Remarks: row.Remarks,
		}
		if row.PeriodID.Valid {
			rec.PeriodID = &row.PeriodID.Int32
		}
		if row.PeriodName.Valid {
			rec.PeriodName = &row.PeriodName.String
		}
		if row.CourseName.Valid {
			rec.CourseName = &row.CourseName.String
		}
		resp.Records = append(resp.Records, rec)
	}
	resp.Days, resp.Summary = summarizeDays(resp.Records)
	return resp, nil
}

// resolveTerm returns the institution's given term, or its current term.
func (s *Service) resolveTerm(ctx context.Context, institutionID int32, termID *int32) (TermSummary, error) {
	if termID != nil {
		term, err := s.q.GetAcademicTerm(ctx, db.GetAcademicTermParams{InstitutionID: institutionID, ID: *termID})
		if errors.Is(err, pgx.ErrNoRows) {
			return TermSummary{}, ErrTermNotFound
		}
		if err != nil {
			return TermSummary{}, fmt.Errorf("failed to fetch term: %w", err)
		}
		return TermSummary{ID: term.ID, Name: term.Name, IsCurrent: term.IsCurrent}, nil
	}
	term, err := s.q.GetCurrentAcademicTerm(ctx, institutionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TermSummary{}, fmt.Errorf("%w: the institution has no current term", ErrTermNotFound)
	}
	if err != nil {
		return TermSummary{}, fmt.Errorf("failed to fetch current term: %w", err)
	}
	return TermSummary{ID: term.ID, Name: term.Name, IsCurrent: term.IsCurrent}, nil
}

// ownLearner is the student an account's own history is of: its student
// profile, or else the linked ward studentID names (by default the first),
// with every ward listed. An account with neither has no history.
func (s *Service) ownLearner(ctx context.Context, actor Actor, studentID *int64) (StudentSummary, []WardItem, error) {
	row, err := s.q.GetAttendanceStudentByUser(ctx, db.GetAttendanceStudentByUserParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err == nil {
		// A student only ever sees their own, whatever student_id says
		return StudentSummary{ID: row.ID, FullName: row.FullName, AdmissionNumber: row.AdmissionNumber, ClassName: row.ClassName}, nil, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return StudentSummary{}, nil, fmt.Errorf("failed to fetch student profile: %w", err)
	}

	rows, err := s.q.ListGuardianWards(ctx, db.ListGuardianWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return StudentSummary{}, nil, fmt.Errorf("failed to list children: %w", err)
	}
	if len(rows) == 0 {
		return StudentSummary{}, nil, fmt.Errorf("%w: your account has no student profile or linked children", ErrNoHistory)
	}
	chosen := -1
	wards := make([]WardItem, 0, len(rows))
	for i, row := range rows {
		ward := WardItem{StudentID: row.StudentID, FullName: row.FullName}
		if row.ClassName.Valid {
			ward.ClassName = &row.ClassName.String
		}
		wards = append(wards, ward)
		if chosen < 0 && (studentID == nil || *studentID == row.StudentID) {
			chosen = i
		}
	}
	if chosen < 0 {
		return StudentSummary{}, nil, fmt.Errorf("%w: student_id is not one of your children", ErrInvalidReference)
	}
	ward, err := s.q.GetAttendanceStudent(ctx, db.GetAttendanceStudentParams{ID: rows[chosen].StudentID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return StudentSummary{}, nil, ErrStudentNotFound
	}
	if err != nil {
		return StudentSummary{}, nil, fmt.Errorf("failed to fetch student: %w", err)
	}
	return StudentSummary{ID: ward.ID, FullName: ward.FullName, AdmissionNumber: ward.AdmissionNumber, ClassName: ward.ClassName}, wards, nil
}

// loadSection fetches a section of the actor's institution, refusing an actor
// without attendance oversight a section they are not assigned to.
func loadSection(ctx context.Context, q *db.Queries, actor Actor, sectionID int64) (db.GetAttendanceSectionRow, error) {
	scoped := !schoolWide(actor)
	var teacherID int64
	if scoped {
		teacherID = actor.UserID
	}
	section, err := q.GetAttendanceSection(ctx, db.GetAttendanceSectionParams{
		TeacherID:     teacherID,
		SectionID:     sectionID,
		InstitutionID: int4(actor.InstitutionID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return section, ErrSectionNotFound
	}
	if err != nil {
		return section, fmt.Errorf("failed to fetch section: %w", err)
	}
	if scoped && !section.IsAssigned {
		return section, ErrNotAssigned
	}
	return section, nil
}

// loadPeriod returns the name of a teaching period of the institution; a nil
// period is the homeroom and has no name.
func loadPeriod(ctx context.Context, q *db.Queries, institutionID int32, periodID *int32) (string, error) {
	if periodID == nil {
		return "", nil
	}
	period, err := q.GetAttendancePeriod(ctx, db.GetAttendancePeriodParams{ID: *periodID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrPeriodNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to fetch period: %w", err)
	}
	if period.IsBreak {
		return "", ErrBreakPeriod
	}
	return period.Name, nil
}

// summarizeDays folds a student's records into one status per date, oldest
// first, and tallies them. A date's homeroom record decides it; otherwise its
// periods do: present when all were present, late when some were attended,
// excused when all were excused, absent when none were attended.
func summarizeDays(records []HistoryRecord) ([]HistoryDay, HistorySummary) {
	type dayRecords struct {
		daily   AttendanceStatus
		periods []AttendanceStatus
	}
	byDate := make(map[string]*dayRecords)
	for _, rec := range records {
		d := byDate[rec.Date]
		if d == nil {
			d = &dayRecords{}
			byDate[rec.Date] = d
		}
		if rec.PeriodID == nil {
			d.daily = rec.Status
		} else {
			d.periods = append(d.periods, rec.Status)
		}
	}

	days := make([]HistoryDay, 0, len(byDate))
	for date, d := range byDate {
		status := d.daily
		if status == "" {
			status = foldPeriods(d.periods)
		}
		days = append(days, HistoryDay{Date: date, Status: status, Periods: len(d.periods)})
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })

	summary := HistorySummary{Days: len(days)}
	for _, d := range days {
		switch d.Status {
		case StatusPresent:
			summary.Present++
		case StatusAbsent:
			summary.Absent++
		case StatusLate:
			summary.Late++
		case StatusExcused:
			summary.Excused++
		}
	}
	summary.AttendanceRate = rate(int64(summary.Present+summary.Late), int64(summary.Days))
	// Excused days neither extend nor break the streak
	for i := len(days) - 1; i >= 0; i-- {
		if days[i].Status == StatusExcused {
			continue
		}
		if days[i].Status != StatusPresent && days[i].Status != StatusLate {
			break
		}
		summary.Streak++
	}
	return days, summary
}

func foldPeriods(periods []AttendanceStatus) AttendanceStatus {
	var present, attended, excused int
	for _, p := range periods {
		switch p {
		case StatusPresent:
			present++
			attended++
		case StatusLate:
			attended++
		case StatusExcused:
			excused++
		}
	}
	switch {
	case present == len(periods):
		return StatusPresent
	case attended > 0:
		return StatusLate
	case excused == len(periods):
		return StatusExcused
	default:
		return StatusAbsent
	}
}

// newCounts tallies attendance out of total students.
func newCounts(total, present, absent, late, excused int64) Counts {
	marked := present + absent + late + excused
	return Counts{
		Total:          total,
		Present:        present,
		Absent:         absent,
		Late:           late,
		Excused:        excused,
		Unmarked:       max(total-marked, 0),
		AttendanceRate: rate(present+late, marked),
	}
}

// rate is part out of whole as a percentage to one decimal, or nil when whole is zero.
func rate(part, whole int64) *float64 {
	if whole == 0 {
		return nil
	}
	v := math.Round(float64(part)*1000/float64(whole)) / 10
	return &v
}

// recentSchoolDays returns the n weekdays before now, oldest first.
func recentSchoolDays(now time.Time, n int) []time.Time {
	days := make([]time.Time, 0, n)
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for len(days) < n {
		d = d.AddDate(0, 0, -1)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			days = append(days, d)
		}
	}
	for i, j := 0, len(days)-1; i < j; i, j = i+1, j-1 {
		days[i], days[j] = days[j], days[i]
	}
	return days
}

func toSectionSummary(s db.GetAttendanceSectionRow) SectionSummary {
	return SectionSummary{
		ID:          s.ID,
		ClassName:   s.ClassName,
		SectionName: s.SectionName,
		GradeName:   s.GradeName,
		RoomNumber:  s.RoomNumber,
		TermID:      s.AcademicTermID.Int32,
		TermName:    s.TermName,
	}
}

// isoWeekday is the day of the week of t as 1 = Monday … 7 = Sunday.
func isoWeekday(t time.Time) int16 {
	if t.Weekday() == time.Sunday {
		return 7
	}
	return int16(t.Weekday())
}

// clockOf is the time of day of t.
func clockOf(t time.Time) pgtype.Time {
	return pgtype.Time{Microseconds: int64(t.Hour()*3600+t.Minute()*60+t.Second()) * 1_000_000, Valid: true}
}

// formatClock formats a time of day as "HH:MM".
func formatClock(t pgtype.Time) string {
	minutes := t.Microseconds / 60_000_000
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func int4(v int32) pgtype.Int4 {
	return pgtype.Int4{Int32: v, Valid: true}
}

func optInt4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return int4(*v)
}

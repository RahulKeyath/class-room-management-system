package timetable

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

const (
	clockLayout = "15:04"
	dateLayout  = "2006-01-02"
)

var (
	// ErrSlotNotFound is returned when a slot is missing or belongs to another institution.
	ErrSlotNotFound = errors.New("timetable slot not found")
	// ErrSectionNotFound is returned when a section is missing or belongs to another institution.
	ErrSectionNotFound = errors.New("section not found")
	// ErrTeacherNotFound is returned when a teacher is missing or belongs to another institution.
	ErrTeacherNotFound = errors.New("teacher not found")
	// ErrTermNotFound is returned when the requested term, or a current term, does not exist.
	ErrTermNotFound = errors.New("academic term not found")
	// ErrNoTimetable is returned when the signed-in account has no timetable of its own.
	ErrNoTimetable = errors.New("no timetable is available")
	// ErrInvalidReference is returned when a referenced record is not part of the caller's institution.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrBreakPeriod is returned when a class is scheduled into a break.
	ErrBreakPeriod = errors.New("classes cannot be scheduled during a break")
	// ErrSectionClosed is returned when a section or its term is archived.
	ErrSectionClosed = errors.New("section is archived")
	// ErrCourseArchived is returned when an archived course is scheduled.
	ErrCourseArchived = errors.New("course is archived")
	// ErrPeriodNotFound is returned when a period is missing or belongs to another institution.
	ErrPeriodNotFound = errors.New("period not found")
	// ErrPeriodInUse is returned when a change would orphan the classes booked into a period.
	ErrPeriodInUse = errors.New("classes are scheduled in this period")
	// ErrPeriodNumberTaken is returned when the period number is already used in the institution.
	ErrPeriodNumberTaken = errors.New("period number is already in use")
	// ErrPeriodOverlap is returned when a period shares time with another period.
	ErrPeriodOverlap = errors.New("period timing overlaps with an existing period or break")
	// ErrSectionBusy is returned when the section already has a class in the period.
	ErrSectionBusy = errors.New("section already has a class in this period")
	// ErrTeacherBusy is returned when the teacher is already teaching in the period.
	ErrTeacherBusy = errors.New("teacher is already teaching in this period")
	// ErrRoomBusy is returned when the room is already booked in the period.
	ErrRoomBusy = errors.New("room is already booked in this period")
)

// ConflictError is a double booking with the slots it collides with. It
// unwraps to ErrSectionBusy, ErrTeacherBusy or ErrRoomBusy for the first one.
type ConflictError struct {
	Conflicts []ConflictItem
}

func (e *ConflictError) Error() string {
	return e.Conflicts[0].Message
}

func (e *ConflictError) Unwrap() error {
	switch e.Conflicts[0].Kind {
	case ConflictSection:
		return ErrSectionBusy
	case ConflictTeacher:
		return ErrTeacherBusy
	default:
		return ErrRoomBusy
	}
}

// PeriodInUseError is a period change refused because classes are booked into
// the period. It unwraps to ErrPeriodInUse.
type PeriodInUseError struct {
	Action           string // what was refused, e.g. "delete period"
	ScheduledClasses int64
}

func (e *PeriodInUseError) Error() string {
	noun := "classes are"
	if e.ScheduledClasses == 1 {
		noun = "class is"
	}
	return fmt.Sprintf("cannot %s: %d %s currently scheduled", e.Action, e.ScheduledClasses, noun)
}

func (e *PeriodInUseError) Unwrap() error {
	return ErrPeriodInUse
}

// Service encapsulates the business logic for bell schedules and weekly
// timetables. Every method is scoped to the institution it is given, which
// handlers take from the authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// Set on a copy bound to a transaction (InTx), whose reads run in turn
	serial bool
}

// NewService creates a new timetable service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// InTx returns a copy of s whose reads run on tx, one query after another, so
// a caller can gather several services' figures in a single transaction. It
// holds no pool, so it is for reads only.
func (s *Service) InTx(tx pgx.Tx) *Service {
	return &Service{q: s.q.WithTx(tx), serial: true}
}

// SeedDemoTimetable gives institutions without a bell schedule the standard
// school day and fills the demo sections' weeks for the demo teacher. Existing
// records are left untouched.
func (s *Service) SeedDemoTimetable(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	institutionIDs, err := q.ListInstitutionsWithoutPeriods(ctx)
	if err != nil {
		return fmt.Errorf("failed to list institutions without periods: %w", err)
	}
	for _, institutionID := range institutionIDs {
		for i, p := range defaultPeriods {
			start, err := parseClock(p.StartTime)
			if err != nil {
				return fmt.Errorf("invalid default period %s: %w", p.Name, err)
			}
			end, err := parseClock(p.EndTime)
			if err != nil {
				return fmt.Errorf("invalid default period %s: %w", p.Name, err)
			}
			if _, err := q.CreateTimetablePeriod(ctx, db.CreateTimetablePeriodParams{
				InstitutionID: institutionID,
				Name:          p.Name,
				PeriodNumber:  int32(i + 1),
				StartTime:     start,
				EndTime:       end,
				IsBreak:       p.IsBreak,
				SortOrder:     int32(i + 1),
			}); err != nil {
				return fmt.Errorf("failed to seed period %s: %w", p.Name, err)
			}
		}
	}

	for _, t := range demoTimetables {
		sections, err := q.ListDemoTimetableSections(ctx, db.ListDemoTimetableSectionsParams{
			LocalPart:   t.LocalPart,
			GradeCode:   t.GradeCode,
			SectionName: t.SectionName,
		})
		if err != nil {
			return fmt.Errorf("failed to list demo sections %s-%s: %w", t.GradeCode, t.SectionName, err)
		}
		for _, sec := range sections {
			for _, slot := range t.Slots {
				if err := q.SeedDemoTimetableSlot(ctx, db.SeedDemoTimetableSlotParams{
					InstitutionID:  sec.InstitutionID,
					AcademicTermID: sec.AcademicTermID.Int32,
					SectionID:      sec.SectionID,
					DayOfWeek:      slot.Day,
					TeacherID:      sec.TeacherID,
					RoomNumber:     slot.Room,
					CourseCode:     slot.Course,
					PeriodNumber:   slot.Period,
				}); err != nil {
					return fmt.Errorf("failed to seed demo slot for %s-%s: %w", t.GradeCode, t.SectionName, err)
				}
			}
		}
	}
	return tx.Commit(ctx)
}

// ListPeriods retrieves the institution's bell schedule in the order of the day.
func (s *Service) ListPeriods(ctx context.Context, institutionID int32) ([]PeriodItem, error) {
	rows, err := s.q.ListTimetablePeriods(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list periods: %w", err)
	}
	periods := make([]PeriodItem, 0, len(rows))
	for _, row := range rows {
		periods = append(periods, toPeriodItem(db.TimetablePeriod{
			ID:           row.ID,
			Name:         row.Name,
			PeriodNumber: row.PeriodNumber,
			StartTime:    row.StartTime,
			EndTime:      row.EndTime,
			IsBreak:      row.IsBreak,
			SortOrder:    row.SortOrder,
		}))
	}
	return periods, nil
}

// ListBellSchedule is ListPeriods with the number of classes booked into each
// period, so administrators see what a change to a period affects.
func (s *Service) ListBellSchedule(ctx context.Context, institutionID int32) ([]PeriodItem, error) {
	periods, err := s.ListPeriods(ctx, institutionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.CountSlotsPerPeriod(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to count scheduled classes: %w", err)
	}
	counts := make(map[int32]int64, len(rows))
	for _, row := range rows {
		counts[row.PeriodID] = row.SlotCount
	}
	for i := range periods {
		n := counts[periods[i].ID]
		periods[i].ScheduledClasses = &n
	}
	return periods, nil
}

// CreatePeriod adds a period to the bell schedule. Periods may not share time,
// since a teacher booked in two overlapping periods would be in two places.
func (s *Service) CreatePeriod(ctx context.Context, institutionID int32, req CreatePeriodRequest, start, end pgtype.Time) (*PeriodItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	if err := q.LockInstitutionPeriods(ctx, institutionID); err != nil {
		return nil, fmt.Errorf("failed to lock bell schedule: %w", err)
	}
	overlapping, err := q.CountOverlappingPeriods(ctx, db.CountOverlappingPeriodsParams{
		InstitutionID: institutionID,
		StartTime:     start,
		EndTime:       end,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to check overlapping periods: %w", err)
	}
	if overlapping > 0 {
		return nil, ErrPeriodOverlap
	}

	created, err := q.CreateTimetablePeriod(ctx, db.CreateTimetablePeriodParams{
		InstitutionID: institutionID,
		Name:          req.Name,
		PeriodNumber:  req.PeriodNumber,
		StartTime:     start,
		EndTime:       end,
		IsBreak:       req.IsBreak,
		SortOrder:     *req.SortOrder,
	})
	if err != nil {
		return nil, mapWriteError("failed to create period", err)
	}
	period, err := resequencePeriods(ctx, q, institutionID, created.ID)
	if err != nil {
		return nil, err
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryTimetable,
		Action:        "timetable.period.created",
		ResourceType:  "timetable_period",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: period.Name,
		Summary:       fmt.Sprintf("Added %s (%s–%s) to the bell schedule", period.Name, period.StartTime, period.EndTime),
		Metadata: map[string]any{
			"period_number": period.PeriodNumber,
			"start_time":    period.StartTime,
			"end_time":      period.EndTime,
			"is_break":      period.IsBreak,
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit period", err)
	}
	return period, nil
}

// UpdatePeriod retimes, renames or reclassifies a period. Its classes keep
// pointing at it, so they move with its new times. A period with classes
// booked into it cannot become a break.
func (s *Service) UpdatePeriod(ctx context.Context, institutionID, periodID int32, req CreatePeriodRequest, start, end pgtype.Time) (*PeriodItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	if err := q.LockInstitutionPeriods(ctx, institutionID); err != nil {
		return nil, fmt.Errorf("failed to lock bell schedule: %w", err)
	}
	current, err := q.GetTimetablePeriodForUpdate(ctx, db.GetTimetablePeriodForUpdateParams{ID: periodID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPeriodNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch period: %w", err)
	}

	overlapping, err := q.CountOverlappingPeriodsExcluding(ctx, db.CountOverlappingPeriodsExcludingParams{
		InstitutionID: institutionID,
		ExcludeID:     periodID,
		StartTime:     start,
		EndTime:       end,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to check overlapping periods: %w", err)
	}
	if overlapping > 0 {
		return nil, ErrPeriodOverlap
	}

	if req.IsBreak && !current.IsBreak {
		booked, err := q.CountSlotsByPeriodID(ctx, db.CountSlotsByPeriodIDParams{PeriodID: periodID, InstitutionID: institutionID})
		if err != nil {
			return nil, fmt.Errorf("failed to count scheduled classes: %w", err)
		}
		if booked > 0 {
			return nil, &PeriodInUseError{Action: "turn period into a break", ScheduledClasses: booked}
		}
	}

	if _, err := q.UpdateTimetablePeriod(ctx, db.UpdateTimetablePeriodParams{
		ID:            periodID,
		InstitutionID: institutionID,
		Name:          req.Name,
		PeriodNumber:  req.PeriodNumber,
		StartTime:     start,
		EndTime:       end,
		IsBreak:       req.IsBreak,
		SortOrder:     *req.SortOrder,
	}); err != nil {
		return nil, mapWriteError("failed to update period", err)
	}
	period, err := resequencePeriods(ctx, q, institutionID, periodID)
	if err != nil {
		return nil, err
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryTimetable,
		Action:        "timetable.period.updated",
		ResourceType:  "timetable_period",
		ResourceID:    audit.ID(periodID),
		ResourceLabel: period.Name,
		Summary:       fmt.Sprintf("Updated period %s", period.Name),
		Changes: audit.Changes{}.
			Set("name", current.Name, period.Name).
			Set("period_number", current.PeriodNumber, period.PeriodNumber).
			Set("start_time", formatClock(current.StartTime), period.StartTime).
			Set("end_time", formatClock(current.EndTime), period.EndTime).
			Set("is_break", current.IsBreak, period.IsBreak),
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit period", err)
	}
	return period, nil
}

// DeletePeriod removes a period from the bell schedule. Classes booked into it
// are only removed with it when force is set. The period stays locked from the
// count to the delete, so no class can be booked into it in between.
func (s *Service) DeletePeriod(ctx context.Context, institutionID, periodID int32, force bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	if err := q.LockInstitutionPeriods(ctx, institutionID); err != nil {
		return fmt.Errorf("failed to lock bell schedule: %w", err)
	}
	current, err := q.GetTimetablePeriodForUpdate(ctx, db.GetTimetablePeriodForUpdateParams{ID: periodID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPeriodNotFound
	} else if err != nil {
		return fmt.Errorf("failed to fetch period: %w", err)
	}

	booked, err := q.CountSlotsByPeriodID(ctx, db.CountSlotsByPeriodIDParams{PeriodID: periodID, InstitutionID: institutionID})
	if err != nil {
		return fmt.Errorf("failed to count scheduled classes: %w", err)
	}
	if booked > 0 && !force {
		return &PeriodInUseError{Action: "delete period", ScheduledClasses: booked}
	}

	// The period's slots are removed by ON DELETE CASCADE in this statement
	if _, err := q.DeleteTimetablePeriod(ctx, db.DeleteTimetablePeriodParams{ID: periodID, InstitutionID: institutionID}); err != nil {
		return fmt.Errorf("failed to delete period: %w", err)
	}
	if err := q.ResequenceTimetablePeriods(ctx, institutionID); err != nil {
		return fmt.Errorf("failed to reorder periods: %w", err)
	}
	severity := audit.SeverityInfo
	if booked > 0 {
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryTimetable,
		Action:        "timetable.period.deleted",
		Severity:      severity,
		ResourceType:  "timetable_period",
		ResourceID:    audit.ID(periodID),
		ResourceLabel: current.Name,
		Summary:       fmt.Sprintf("Removed %s from the bell schedule", current.Name),
		Metadata:      map[string]any{"force": force, "classes_removed": booked},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// resequencePeriods puts the bell schedule back in the order of the clock
// after a period was written, and returns that period as it now stands.
func resequencePeriods(ctx context.Context, q *db.Queries, institutionID, periodID int32) (*PeriodItem, error) {
	if err := q.ResequenceTimetablePeriods(ctx, institutionID); err != nil {
		return nil, fmt.Errorf("failed to reorder periods: %w", err)
	}
	row, err := q.GetTimetablePeriod(ctx, db.GetTimetablePeriodParams{InstitutionID: institutionID, ID: periodID})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch period: %w", err)
	}
	period := toPeriodItem(db.TimetablePeriod{
		ID:           row.ID,
		Name:         row.Name,
		PeriodNumber: row.PeriodNumber,
		StartTime:    row.StartTime,
		EndTime:      row.EndTime,
		IsBreak:      row.IsBreak,
		SortOrder:    row.SortOrder,
	})
	return &period, nil
}

// SectionTimetable builds a section's week. Sections belong to one term, so a
// given term only has to match it.
func (s *Service) SectionTimetable(ctx context.Context, institutionID int32, sectionID int64, termID *int32) (*TimetableGridResponse, error) {
	section, err := s.q.GetTimetableSection(ctx, db.GetTimetableSectionParams{InstitutionID: int4(institutionID), ID: sectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSectionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}
	if termID != nil && *termID != section.AcademicTermID.Int32 {
		return nil, fmt.Errorf("%w: section does not belong to term_id", ErrInvalidReference)
	}

	periods, err := s.ListPeriods(ctx, institutionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListTimetableBySection(ctx, db.ListTimetableBySectionParams{
		InstitutionID:  institutionID,
		AcademicTermID: section.AcademicTermID.Int32,
		SectionID:      section.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list section timetable: %w", err)
	}

	return &TimetableGridResponse{
		Perspective: PerspectiveSection,
		Term:        TermSummary{ID: section.AcademicTermID.Int32, Name: section.TermName, IsCurrent: section.TermIsCurrent},
		Section: &SectionSummary{
			ID:          section.ID,
			ClassName:   section.Name,
			SectionName: section.SectionName,
			GradeName:   section.GradeName,
			GradeCode:   section.GradeCode,
			RoomNumber:  section.RoomNumber,
		},
		Periods: periods,
		Slots:   toSlotItems(rows),
	}, nil
}

// TeacherTimetable builds a teacher's teaching week for the given term, or the
// current term when none is given. The teacher is addressed by their user id.
func (s *Service) TeacherTimetable(ctx context.Context, institutionID int32, teacherID int64, termID *int32) (*TimetableGridResponse, error) {
	teacher, err := s.q.GetTimetableTeacher(ctx, db.GetTimetableTeacherParams{InstitutionID: int4(institutionID), ID: teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeacherNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch teacher: %w", err)
	}
	term, err := s.resolveTerm(ctx, institutionID, termID)
	if err != nil {
		return nil, err
	}

	periods, err := s.ListPeriods(ctx, institutionID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListTimetableByTeacher(ctx, db.ListTimetableByTeacherParams{
		InstitutionID:  institutionID,
		AcademicTermID: term.ID,
		TeacherID:      teacher.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list teacher timetable: %w", err)
	}
	sectionRows := make([]db.ListTimetableBySectionRow, 0, len(rows))
	for _, row := range rows {
		sectionRows = append(sectionRows, db.ListTimetableBySectionRow(row))
	}

	return &TimetableGridResponse{
		Perspective: PerspectiveTeacher,
		Term:        term,
		Teacher:     &TeacherSummary{ID: teacher.ID, FullName: teacher.FullName, Email: teacher.Email, Title: teacher.Title},
		Periods:     periods,
		Slots:       toSlotItems(sectionRows),
	}, nil
}

// MyTimetable resolves the signed-in account's own timetable (see
// resolveMine): its teaching week, its own section, or a linked ward's
// section. A guardian picks a ward with studentID, otherwise the first placed
// in a section.
func (s *Service) MyTimetable(ctx context.Context, actor Actor, termID *int32, studentID *int64) (*TimetableGridResponse, error) {
	institutionID := actor.InstitutionID
	mine, err := s.resolveMine(ctx, actor, studentID)
	if err != nil {
		return nil, err
	}
	if mine.teacherID != 0 {
		return s.TeacherTimetable(ctx, institutionID, mine.teacherID, termID)
	}
	grid, err := s.SectionTimetable(ctx, institutionID, mine.sectionID, nil)
	if err != nil {
		return nil, err
	}
	grid.Wards = mine.wards
	return grid, nil
}

// DayTimetable builds one date of a section's or a teacher's timetable, from
// the term whose dates cover it. Exactly one of sectionID and teacherID is set.
// now places the date relative to today and finds the period under way.
func (s *Service) DayTimetable(ctx context.Context, institutionID int32, date time.Time, sectionID, teacherID *int64, now time.Time) (*DayTimetableResponse, error) {
	if sectionID != nil {
		section, err := s.q.GetTimetableSection(ctx, db.GetTimetableSectionParams{InstitutionID: int4(institutionID), ID: *sectionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSectionNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("failed to fetch section: %w", err)
		}
		day, err := s.newDay(ctx, institutionID, date, now)
		if err != nil {
			return nil, err
		}
		day.Perspective = PerspectiveSection
		day.Section = &SectionSummary{
			ID:          section.ID,
			ClassName:   section.Name,
			SectionName: section.SectionName,
			GradeName:   section.GradeName,
			GradeCode:   section.GradeCode,
			RoomNumber:  section.RoomNumber,
		}
		// A section belongs to one term, so it has no classes on days of another
		if day.Term == nil || day.Term.ID != section.AcademicTermID.Int32 {
			return day, nil
		}
		rows, err := s.q.ListTimetableBySectionDay(ctx, db.ListTimetableBySectionDayParams{
			InstitutionID:  institutionID,
			AcademicTermID: day.Term.ID,
			SectionID:      section.ID,
			DayOfWeek:      day.DayOfWeek,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to list section day: %w", err)
		}
		sectionRows := make([]db.ListTimetableBySectionRow, 0, len(rows))
		for _, row := range rows {
			sectionRows = append(sectionRows, db.ListTimetableBySectionRow(row))
		}
		day.Slots = toSlotItems(sectionRows)
		return day, nil
	}

	teacher, err := s.q.GetTimetableTeacher(ctx, db.GetTimetableTeacherParams{InstitutionID: int4(institutionID), ID: *teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTeacherNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch teacher: %w", err)
	}
	day, err := s.newDay(ctx, institutionID, date, now)
	if err != nil {
		return nil, err
	}
	day.Perspective = PerspectiveTeacher
	day.Teacher = &TeacherSummary{ID: teacher.ID, FullName: teacher.FullName, Email: teacher.Email, Title: teacher.Title}
	if day.Term == nil {
		return day, nil
	}
	rows, err := s.q.ListTimetableByTeacherDay(ctx, db.ListTimetableByTeacherDayParams{
		InstitutionID:  institutionID,
		AcademicTermID: day.Term.ID,
		TeacherID:      teacher.ID,
		DayOfWeek:      day.DayOfWeek,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list teacher day: %w", err)
	}
	sectionRows := make([]db.ListTimetableBySectionRow, 0, len(rows))
	for _, row := range rows {
		sectionRows = append(sectionRows, db.ListTimetableBySectionRow(row))
	}
	day.Slots = toSlotItems(sectionRows)
	return day, nil
}

// MyDayTimetable is DayTimetable for the signed-in account, resolved as in MyTimetable.
func (s *Service) MyDayTimetable(ctx context.Context, actor Actor, date time.Time, studentID *int64, now time.Time) (*DayTimetableResponse, error) {
	institutionID := actor.InstitutionID
	mine, err := s.resolveMine(ctx, actor, studentID)
	if err != nil {
		return nil, err
	}
	if mine.teacherID != 0 {
		return s.DayTimetable(ctx, institutionID, date, nil, &mine.teacherID, now)
	}
	day, err := s.DayTimetable(ctx, institutionID, date, &mine.sectionID, nil, now)
	if err != nil {
		return nil, err
	}
	day.Wards = mine.wards
	return day, nil
}

// newDay lays out a date on the bell schedule, without its classes.
func (s *Service) newDay(ctx context.Context, institutionID int32, date, now time.Time) (*DayTimetableResponse, error) {
	periods, err := s.ListPeriods(ctx, institutionID)
	if err != nil {
		return nil, err
	}
	day := &DayTimetableResponse{
		Date:      date.Format(dateLayout),
		DayOfWeek: isoWeekday(date),
		DayName:   date.Weekday().String(),
		IsToday:   date.Format(dateLayout) == now.Format(dateLayout),
		Periods:   periods,
		Slots:     []SlotItem{},
	}
	if day.IsToday {
		day.ActivePeriodID = activePeriodID(periods, now.Format(clockLayout))
	}

	term, err := s.q.GetAcademicTermForDate(ctx, db.GetAcademicTermForDateParams{
		InstitutionID: institutionID,
		OnDate:        pgtype.Date{Time: date, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return day, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch term for date: %w", err)
	}
	day.Term = &TermSummary{ID: term.ID, Name: term.Name, IsCurrent: term.IsCurrent}
	return day, nil
}

// mine is whose timetable the signed-in account sees: a teacher's own, or a
// section's, with a parent's children alongside.
type mine struct {
	teacherID int64
	sectionID int64
	wards     []WardItem
}

// teachesByRole reports whether the actor's role grants teaching delivery
// (taking attendance, grading or recording syllabus progress), which makes
// its personal timetable a teaching one.
func teachesByRole(actor Actor) bool {
	return actor.HasAny(rbac.AttendanceMark, rbac.AcademicsGrades, rbac.SyllabusDeliver)
}

// resolveMine finds the signed-in account's timetable from what it is linked
// to, never from the request alone:
//
//   - a teaching role's account that teaches anything sees its teaching week;
//   - else, with academics.timetable_self, an account with a student profile
//     sees its section, and a guardian a linked ward's (studentID picks one,
//     by default the first placed in a section);
//   - else a teaching role's account sees its (empty) teaching week;
//   - anyone else has no personal timetable.
func (s *Service) resolveMine(ctx context.Context, actor Actor, studentID *int64) (mine, error) {
	institutionID, userID := actor.InstitutionID, actor.UserID
	faculty := teachesByRole(actor)
	if faculty {
		teaches, err := s.q.UserHasTeachingAssignments(ctx, db.UserHasTeachingAssignmentsParams{UserID: userID, InstitutionID: institutionID})
		if err != nil {
			return mine{}, fmt.Errorf("failed to check teaching assignments: %w", err)
		}
		if teaches {
			return mine{teacherID: userID}, nil
		}
	}

	if actor.Has(rbac.AcademicsTimetableSelf) {
		student, err := s.q.GetStudentSectionByUser(ctx, db.GetStudentSectionByUserParams{UserID: userID, InstitutionID: institutionID})
		switch {
		case err == nil && !student.SectionID.Valid:
			return mine{}, fmt.Errorf("%w: you are not placed in a class section yet", ErrNoTimetable)
		case err == nil:
			return mine{sectionID: student.SectionID.Int64}, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return mine{}, fmt.Errorf("failed to fetch student profile: %w", err)
		}

		rows, err := s.q.ListGuardianWards(ctx, db.ListGuardianWardsParams{UserID: userID, InstitutionID: institutionID})
		if err != nil {
			return mine{}, fmt.Errorf("failed to list children: %w", err)
		}
		if len(rows) > 0 {
			return wardTimetable(rows, studentID)
		}
	}

	if faculty {
		return mine{teacherID: userID}, nil
	}
	if actor.Has(rbac.AcademicsTimetableSelf) {
		return mine{}, fmt.Errorf("%w: your account has no student profile or linked children", ErrNoTimetable)
	}
	return mine{}, fmt.Errorf("%w: your role has no personal timetable", ErrNoTimetable)
}

// wardTimetable picks a guardian's ward: the one studentID names, else the
// first placed in a section.
func wardTimetable(rows []db.ListGuardianWardsRow, studentID *int64) (mine, error) {
	wards := make([]WardItem, 0, len(rows))
	var chosen *WardItem
	for _, row := range rows {
		ward := WardItem{StudentID: row.StudentID, FullName: row.FullName}
		if row.SectionID.Valid {
			ward.SectionID = &row.SectionID.Int64
			ward.ClassName = &row.ClassName.String
		}
		wards = append(wards, ward)
	}
	for i := range wards {
		if studentID != nil && wards[i].StudentID == *studentID || studentID == nil && wards[i].SectionID != nil {
			chosen = &wards[i]
			break
		}
	}
	switch {
	case chosen == nil && studentID != nil:
		return mine{}, fmt.Errorf("%w: student_id is not one of your children", ErrInvalidReference)
	case chosen == nil:
		return mine{}, fmt.Errorf("%w: your children are not placed in a class section yet", ErrNoTimetable)
	case chosen.SectionID == nil:
		return mine{}, fmt.Errorf("%w: %s is not placed in a class section yet", ErrNoTimetable, chosen.FullName)
	}
	return mine{sectionID: *chosen.SectionID, wards: wards}, nil
}

// CheckConflict reports the existing slots a booking would collide with.
func (s *Service) CheckConflict(ctx context.Context, institutionID int32, req CheckConflictRequest) (*CheckConflictResponse, error) {
	section, err := s.q.GetTimetableSection(ctx, db.GetTimetableSectionParams{InstitutionID: int4(institutionID), ID: req.SectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: section_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}

	conflicts, err := findConflicts(ctx, s.q, section.AcademicTermID.Int32, req)
	if err != nil {
		return nil, err
	}
	resp := &CheckConflictResponse{Conflicts: conflicts}
	for _, c := range conflicts {
		switch c.Kind {
		case ConflictSection:
			resp.SectionBusy = true
		case ConflictTeacher:
			resp.TeacherBusy = true
		case ConflictRoom:
			resp.RoomBusy = true
		}
	}
	return resp, nil
}

// CreateSlot schedules a class. The section, period, course and teacher must
// all belong to the caller's institution, and nothing may be double-booked.
func (s *Service) CreateSlot(ctx context.Context, institutionID int32, req CreateSlotRequest) (*SlotItem, error) {
	return s.writeSlot(ctx, institutionID, nil, req)
}

// UpdateSlot reschedules a class, with the same checks as CreateSlot.
func (s *Service) UpdateSlot(ctx context.Context, institutionID int32, slotID int64, req CreateSlotRequest) (*SlotItem, error) {
	return s.writeSlot(ctx, institutionID, &slotID, req)
}

// DeleteSlot removes one of the institution's slots.
func (s *Service) DeleteSlot(ctx context.Context, institutionID int32, slotID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	removed, err := q.DeleteTimetableSlot(ctx, db.DeleteTimetableSlotParams{ID: slotID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSlotNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to delete slot: %w", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryTimetable,
		Action:        "timetable.slot.deleted",
		ResourceType:  "timetable_slot",
		ResourceID:    audit.ID(removed.ID),
		ResourceLabel: fmt.Sprintf("Section #%d, %s, period #%d", removed.SectionID, dayName(removed.DayOfWeek), removed.PeriodID),
		Summary:       fmt.Sprintf("Removed a class from section #%d on %s", removed.SectionID, dayName(removed.DayOfWeek)),
		Metadata:      slotMetadata(removed),
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// slotMetadata is what the audit trail keeps of a slot.
func slotMetadata(slot db.TimetableSlot) map[string]any {
	return map[string]any{
		"academic_term_id": slot.AcademicTermID,
		"section_id":       slot.SectionID,
		"day_of_week":      slot.DayOfWeek,
		"period_id":        slot.PeriodID,
		"course_id":        slot.CourseID,
		"teacher_id":       slot.TeacherID,
		"room_number":      slot.RoomNumber,
	}
}

// dayName names a day of the week, 1 (Monday) to 7.
func dayName(day int16) string {
	if day >= 1 && day <= 7 {
		return time.Weekday(day % 7).String()
	}
	return fmt.Sprintf("day %d", day)
}

// writeSlot creates a slot, or updates it when slotID is set. Conflicts are
// checked up front for a detailed error; the unique indexes catch any booking
// made concurrently.
func (s *Service) writeSlot(ctx context.Context, institutionID int32, slotID *int64, req CreateSlotRequest) (*SlotItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	var before db.TimetableSlot
	if slotID != nil {
		if before, err = q.GetTimetableSlot(ctx, db.GetTimetableSlotParams{ID: *slotID, InstitutionID: institutionID}); errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSlotNotFound
		} else if err != nil {
			return nil, fmt.Errorf("failed to fetch slot: %w", err)
		}
	}

	section, err := q.GetTimetableSection(ctx, db.GetTimetableSectionParams{InstitutionID: int4(institutionID), ID: req.SectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: section_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}
	termID := section.AcademicTermID.Int32
	if req.AcademicTermID != nil && *req.AcademicTermID != termID {
		return nil, fmt.Errorf("%w: section_id does not belong to academic_term_id", ErrInvalidReference)
	}
	if section.Status != "active" || section.TermStatus == "archived" {
		return nil, ErrSectionClosed
	}

	period, err := q.GetTimetablePeriod(ctx, db.GetTimetablePeriodParams{InstitutionID: institutionID, ID: req.PeriodID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: period_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch period: %w", err)
	}
	if period.IsBreak {
		return nil, ErrBreakPeriod
	}

	course, err := q.GetCourse(ctx, db.GetCourseParams{InstitutionID: institutionID, ID: req.CourseID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: course_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch course: %w", err)
	}
	if course.Status != "active" {
		return nil, ErrCourseArchived
	}

	teacher, err := q.GetInstitutionTeacher(ctx, db.GetInstitutionTeacherParams{InstitutionID: int4(institutionID), ID: req.TeacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: teacher_id is not an active teacher of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch teacher: %w", err)
	}

	conflicts, err := findConflicts(ctx, q, termID, CheckConflictRequest{
		SectionID:     req.SectionID,
		DayOfWeek:     req.DayOfWeek,
		PeriodID:      req.PeriodID,
		TeacherID:     req.TeacherID,
		RoomNumber:    req.RoomNumber,
		ExcludeSlotID: slotID,
	})
	if err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{Conflicts: conflicts}
	}

	var saved db.TimetableSlot
	if slotID == nil {
		saved, err = q.CreateTimetableSlot(ctx, db.CreateTimetableSlotParams{
			InstitutionID:  institutionID,
			AcademicTermID: termID,
			SectionID:      section.ID,
			DayOfWeek:      req.DayOfWeek,
			PeriodID:       period.ID,
			CourseID:       course.ID,
			TeacherID:      teacher.ID,
			RoomNumber:     req.RoomNumber,
		})
	} else {
		saved, err = q.UpdateTimetableSlot(ctx, db.UpdateTimetableSlotParams{
			ID:             *slotID,
			InstitutionID:  institutionID,
			AcademicTermID: termID,
			SectionID:      section.ID,
			DayOfWeek:      req.DayOfWeek,
			PeriodID:       period.ID,
			CourseID:       course.ID,
			TeacherID:      teacher.ID,
			RoomNumber:     req.RoomNumber,
		})
	}
	if err != nil {
		return nil, mapWriteError("failed to save slot", err)
	}
	ev := audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryTimetable,
		Action:        "timetable.slot.created",
		ResourceType:  "timetable_slot",
		ResourceID:    audit.ID(saved.ID),
		ResourceLabel: fmt.Sprintf("%s · %s, %s", course.Code, dayName(saved.DayOfWeek), period.Name),
		Summary:       fmt.Sprintf("Scheduled %s for section #%d on %s, %s", course.Name, saved.SectionID, dayName(saved.DayOfWeek), period.Name),
		Metadata:      slotMetadata(saved),
	}
	if slotID != nil {
		ev.Action = "timetable.slot.updated"
		ev.Summary = fmt.Sprintf("Rescheduled %s for section #%d to %s, %s", course.Name, saved.SectionID, dayName(saved.DayOfWeek), period.Name)
		ev.Changes = audit.Changes{}.
			Set("section_id", before.SectionID, saved.SectionID).
			Set("day_of_week", before.DayOfWeek, saved.DayOfWeek).
			Set("period_id", before.PeriodID, saved.PeriodID).
			Set("course_id", before.CourseID, saved.CourseID).
			Set("teacher_id", before.TeacherID, saved.TeacherID).
			Set("room_number", before.RoomNumber, saved.RoomNumber)
	}
	if err := audit.LogTx(ctx, q, ev); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit slot", err)
	}

	return &SlotItem{
		ID:             saved.ID,
		AcademicTermID: saved.AcademicTermID,
		SectionID:      saved.SectionID,
		DayOfWeek:      saved.DayOfWeek,
		PeriodID:       period.ID,
		PeriodName:     period.Name,
		PeriodNumber:   period.PeriodNumber,
		StartTime:      formatClock(period.StartTime),
		EndTime:        formatClock(period.EndTime),
		CourseID:       course.ID,
		CourseName:     course.Name,
		CourseCode:     course.Code,
		TeacherID:      teacher.ID,
		TeacherName:    teacher.FullName,
		TeacherEmail:   teacher.Email,
		ClassName:      section.Name,
		SectionName:    section.SectionName,
		GradeName:      section.GradeName,
		GradeCode:      section.GradeCode,
		RoomNumber:     saved.RoomNumber,
	}, nil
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

// findConflicts lists what a booking would collide with: the section first,
// then the teacher, then the room. A slot can collide in more than one way.
func findConflicts(ctx context.Context, q *db.Queries, termID int32, req CheckConflictRequest) ([]ConflictItem, error) {
	params := db.ListTimetableConflictsParams{
		AcademicTermID: termID,
		DayOfWeek:      req.DayOfWeek,
		PeriodID:       req.PeriodID,
		SectionID:      req.SectionID,
		TeacherID:      req.TeacherID,
		RoomNumber:     req.RoomNumber,
	}
	if req.ExcludeSlotID != nil {
		params.ExcludeID = pgtype.Int8{Int64: *req.ExcludeSlotID, Valid: true}
	}
	rows, err := q.ListTimetableConflicts(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to check conflicts: %w", err)
	}

	var section, teacher, room []ConflictItem
	for _, row := range rows {
		item := ConflictItem{
			SlotID:      row.ID,
			CourseName:  row.CourseName,
			ClassName:   row.ClassName,
			TeacherName: row.TeacherName,
			RoomNumber:  row.RoomNumber,
		}
		if row.SectionID == req.SectionID {
			c := item
			c.Kind = ConflictSection
			c.Message = fmt.Sprintf("%s already has %s in this period", row.ClassName, row.CourseName)
			section = append(section, c)
		}
		if req.TeacherID != 0 && row.TeacherID == req.TeacherID {
			c := item
			c.Kind = ConflictTeacher
			c.Message = fmt.Sprintf("%s is already teaching %s to %s in this period", row.TeacherName, row.CourseName, row.ClassName)
			teacher = append(teacher, c)
		}
		if req.RoomNumber != "" && row.RoomNumber == req.RoomNumber {
			c := item
			c.Kind = ConflictRoom
			c.Message = fmt.Sprintf("Room %s is already booked for %s (%s) in this period", row.RoomNumber, row.ClassName, row.CourseName)
			room = append(room, c)
		}
	}
	conflicts := make([]ConflictItem, 0, len(section)+len(teacher)+len(room))
	conflicts = append(conflicts, section...)
	conflicts = append(conflicts, teacher...)
	return append(conflicts, room...), nil
}

// mapWriteError turns unique violations into domain errors by the constraint hit.
func mapWriteError(msg string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_periods_institution_number":
			return ErrPeriodNumberTaken
		case "uq_timetable_section_slot":
			return ErrSectionBusy
		case "uq_timetable_teacher_slot":
			return ErrTeacherBusy
		case "uq_timetable_room_slot":
			return ErrRoomBusy
		}
	}
	return fmt.Errorf("%s: %w", msg, err)
}

// parseClock parses "HH:MM" into a time of day.
func parseClock(v string) (pgtype.Time, error) {
	t, err := time.Parse(clockLayout, v)
	if err != nil {
		return pgtype.Time{}, err
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*60+t.Minute()) * 60_000_000, Valid: true}, nil
}

// isoWeekday is the day of the week of t as 1 = Monday … 7 = Sunday.
func isoWeekday(t time.Time) int16 {
	if t.Weekday() == time.Sunday {
		return 7
	}
	return int16(t.Weekday())
}

// activePeriodID is the period under way at the given "HH:MM", if any. A
// period runs from its start up to, but not including, its end, so at a
// boundary the next period is the one under way.
func activePeriodID(periods []PeriodItem, clock string) *int32 {
	for _, p := range periods {
		if p.StartTime <= clock && clock < p.EndTime {
			return &p.ID
		}
	}
	return nil
}

// formatClock formats a time of day as "HH:MM".
func formatClock(t pgtype.Time) string {
	minutes := t.Microseconds / 60_000_000
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func int4(v int32) pgtype.Int4 {
	return pgtype.Int4{Int32: v, Valid: true}
}

func toPeriodItem(p db.TimetablePeriod) PeriodItem {
	return PeriodItem{
		ID:           p.ID,
		Name:         p.Name,
		PeriodNumber: p.PeriodNumber,
		StartTime:    formatClock(p.StartTime),
		EndTime:      formatClock(p.EndTime),
		IsBreak:      p.IsBreak,
		SortOrder:    p.SortOrder,
	}
}

func toSlotItems(rows []db.ListTimetableBySectionRow) []SlotItem {
	slots := make([]SlotItem, 0, len(rows))
	for _, row := range rows {
		slots = append(slots, SlotItem{
			ID:             row.ID,
			AcademicTermID: row.AcademicTermID,
			SectionID:      row.SectionID,
			DayOfWeek:      row.DayOfWeek,
			PeriodID:       row.PeriodID,
			PeriodName:     row.PeriodName,
			PeriodNumber:   row.PeriodNumber,
			StartTime:      formatClock(row.StartTime),
			EndTime:        formatClock(row.EndTime),
			CourseID:       row.CourseID,
			CourseName:     row.CourseName,
			CourseCode:     row.CourseCode,
			TeacherID:      row.TeacherID,
			TeacherName:    row.TeacherName,
			TeacherEmail:   row.TeacherEmail,
			ClassName:      row.ClassName,
			SectionName:    row.SectionName,
			GradeName:      row.GradeName,
			GradeCode:      row.GradeCode,
			RoomNumber:     row.RoomNumber,
		})
	}
	return slots
}

// Package syllabus is the curriculum engine: blueprints of chapters and topics
// that administrators define once per (term, grade, course), and each
// section's progress through them, which its teachers record and its
// students and parents follow.
package syllabus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

const dateLayout = "2006-01-02"

var (
	// ErrTermNotFound is returned when the requested term, or a current term, does not exist.
	ErrTermNotFound = errors.New("academic term not found")
	// ErrTermArchived is returned when an archived term's syllabus would change.
	ErrTermArchived = errors.New("this academic term is archived, so its syllabus can no longer change")
	// ErrUnitNotFound is returned when a chapter is missing or belongs to another institution.
	ErrUnitNotFound = errors.New("chapter not found")
	// ErrTopicNotFound is returned when a topic is missing or belongs to another institution.
	ErrTopicNotFound = errors.New("topic not found")
	// ErrSectionNotFound is returned when a section is missing or belongs to another institution.
	ErrSectionNotFound = errors.New("section not found")
	// ErrSectionArchived is returned when an archived section's progress would change.
	ErrSectionArchived = errors.New("this section is archived, so its syllabus progress can no longer change")
	// ErrInvalidReference is returned when a referenced record is not one the caller may use.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrCurriculumMismatch is returned when a chapter or topic is marked against
	// a section of another grade or term than its blueprint's.
	ErrCurriculumMismatch = errors.New("this chapter is not part of the section's curriculum: it belongs to another grade or term")
	// ErrNotAssigned is returned when a teacher works on a course they do not teach in the section.
	ErrNotAssigned = errors.New("you do not teach this course in this section")
	// ErrAdminOnly is returned when an account without syllabus.manage changes a blueprint.
	ErrAdminOnly = errors.New("changing the curriculum needs curriculum authoring")
	// ErrDeliveryOnly is returned when an account that neither delivers nor
	// manages the syllabus records progress or asks for a section's checklist.
	ErrDeliveryOnly = errors.New("recording syllabus progress needs syllabus delivery or curriculum authoring")
	// ErrLearnerOnly is returned when an account without syllabus.self asks for the learner view.
	ErrLearnerOnly = errors.New("this view is for learners and their guardians")
	// ErrNoLearner is returned when an account has no student profile or ward to show.
	ErrNoLearner = errors.New("no syllabus is available")
	// ErrOrderChanged is returned when a reorder does not list exactly the
	// chapters or topics there are now (someone changed them meanwhile).
	ErrOrderChanged = errors.New("the list has changed since it was loaded; reload it and try again")
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// manages reports whether the actor authors the curriculum, and so may also
// record progress in any section.
func manages(actor Actor) bool { return actor.Has(rbac.SyllabusManage) }

// oversees reports whether the actor sees every section's progress.
func oversees(actor Actor) bool { return actor.HasAny(rbac.SyllabusView, rbac.SyllabusManage) }

// delivers reports whether the actor records progress, in the sections they
// teach unless they also manage the curriculum.
func delivers(actor Actor) bool { return actor.HasAny(rbac.SyllabusDeliver, rbac.SyllabusManage) }

// Service is the syllabus domain's business logic. Every method is scoped to
// the institution of the actor it is given, which handlers take from the
// authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewService creates a syllabus service backed by the given connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// read runs fn in a read-only, repeatable-read transaction, so the several
// queries of one response see the same snapshot and their figures agree.
func (s *Service) read(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// write runs fn in a read-committed transaction, committing when it succeeds.
func (s *Service) write(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// resolveTerm is the institution's given term, else its current term.
func resolveTerm(ctx context.Context, q *db.Queries, institutionID int32, termID *int32) (TermSummary, error) {
	if termID != nil {
		t, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: *termID, InstitutionID: institutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return TermSummary{}, ErrTermNotFound
		}
		if err != nil {
			return TermSummary{}, fmt.Errorf("failed to fetch term: %w", err)
		}
		return termSummary(t.ID, t.Name, t.Status, t.IsCurrent, t.StartDate, t.EndDate), nil
	}
	t, err := q.GetCurrentSyllabusTerm(ctx, institutionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TermSummary{}, fmt.Errorf("%w: the institution has no current term", ErrTermNotFound)
	}
	if err != nil {
		return TermSummary{}, fmt.Errorf("failed to fetch current term: %w", err)
	}
	return termSummary(t.ID, t.Name, t.Status, t.IsCurrent, t.StartDate, t.EndDate), nil
}

func termSummary(id int32, name, status string, current bool, start, end pgtype.Date) TermSummary {
	return TermSummary{
		ID: id, Name: name, Status: status, IsCurrent: current,
		StartDate: start.Time.Format(dateLayout), EndDate: end.Time.Format(dateLayout),
	}
}

func lookupGrade(ctx context.Context, q *db.Queries, institutionID, gradeID int32) (GradeRef, error) {
	g, err := q.GetSyllabusGrade(ctx, db.GetSyllabusGradeParams{ID: gradeID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return GradeRef{}, fmt.Errorf("%w: grade_id is not a grade of your institution", ErrInvalidReference)
	}
	if err != nil {
		return GradeRef{}, fmt.Errorf("failed to fetch grade: %w", err)
	}
	return GradeRef{ID: g.ID, Name: g.Name}, nil
}

func lookupCourse(ctx context.Context, q *db.Queries, institutionID, courseID int32) (CourseRef, error) {
	c, err := q.GetSyllabusCourse(ctx, db.GetSyllabusCourseParams{ID: courseID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return CourseRef{}, fmt.Errorf("%w: course_id is not a course of your institution", ErrInvalidReference)
	}
	if err != nil {
		return CourseRef{}, fmt.Errorf("failed to fetch course: %w", err)
	}
	return CourseRef{ID: c.ID, Name: c.Name, Code: c.Code, Status: c.Status}, nil
}

func lookupSection(ctx context.Context, q *db.Queries, institutionID int32, sectionID int64) (db.GetSyllabusSectionRow, error) {
	sec, err := q.GetSyllabusSection(ctx, db.GetSyllabusSectionParams{ID: sectionID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sec, ErrSectionNotFound
	}
	if err != nil {
		return sec, fmt.Errorf("failed to fetch section: %w", err)
	}
	return sec, nil
}

func lookupUnit(ctx context.Context, q *db.Queries, institutionID int32, unitID int64) (db.GetSyllabusUnitRow, error) {
	u, err := q.GetSyllabusUnit(ctx, db.GetSyllabusUnitParams{ID: unitID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrUnitNotFound
	}
	if err != nil {
		return u, fmt.Errorf("failed to fetch chapter: %w", err)
	}
	return u, nil
}

func lookupTopic(ctx context.Context, q *db.Queries, institutionID int32, topicID int64) (db.GetSyllabusTopicRow, error) {
	t, err := q.GetSyllabusTopic(ctx, db.GetSyllabusTopicParams{ID: topicID, InstitutionID: institutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrTopicNotFound
	}
	if err != nil {
		return t, fmt.Errorf("failed to fetch topic: %w", err)
	}
	return t, nil
}

func sectionRef(sec db.GetSyllabusSectionRow) SectionRef {
	return SectionRef{
		ID: sec.ID, ClassName: sec.ClassName, SectionName: sec.SectionName,
		GradeID: sec.GradeID, GradeName: sec.GradeName, Status: sec.Status,
	}
}

func sectionTerm(sec db.GetSyllabusSectionRow) TermSummary {
	return termSummary(sec.AcademicTermID, sec.TermName, sec.TermStatus, sec.TermIsCurrent, sec.TermStart, sec.TermEnd)
}

// checkTermOpen refuses changes to an archived term's syllabus.
func checkTermOpen(status string) error {
	if status == "archived" {
		return ErrTermArchived
	}
	return nil
}

// checkDateInTerm refuses a target date outside the term.
func checkDateInTerm(date pgtype.Date, start, end pgtype.Date) error {
	if !date.Valid {
		return nil
	}
	if date.Time.Before(start.Time) || date.Time.After(end.Time) {
		return fmt.Errorf("%w: target_date must fall within the term (%s to %s)", ErrInvalidReference,
			start.Time.Format(dateLayout), end.Time.Format(dateLayout))
	}
	return nil
}

// teaches reports whether the actor teaches a course in a section.
func teaches(ctx context.Context, q *db.Queries, actor Actor, sectionID int64, courseID int32) (bool, error) {
	ok, err := q.TeacherTeachesSectionCourse(ctx, db.TeacherTeachesSectionCourseParams{
		InstitutionID: actor.InstitutionID, SectionID: sectionID, CourseID: courseID, TeacherID: actor.UserID,
	})
	if err != nil {
		return false, fmt.Errorf("failed to check teaching assignment: %w", err)
	}
	return ok, nil
}

func errorsIsNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

// isForeignKeyViolation reports whether err is a foreign key violation, as when
// a row being referenced was deleted meanwhile.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func optDate(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format(dateLayout)
	return &s
}

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func optText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func optInt4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func optInt8(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

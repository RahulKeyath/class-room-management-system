package gradebook

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/dbx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

const dateLayout = "2006-01-02"

var (
	// ErrAssessmentNotFound is returned when an assessment is missing or belongs to another institution.
	ErrAssessmentNotFound = errors.New("assessment not found")
	// ErrNotAssigned is returned when a teacher assesses a course they do not teach in the section.
	ErrNotAssigned = errors.New("you do not teach this course in this section")
	// ErrStudentNotOnRoster is returned when marks name a student the assessment is not for.
	ErrStudentNotOnRoster = errors.New("student is not on this assessment's roster")
	// ErrMarksOutOfRange is returned when marks exceed the assessment's total.
	ErrMarksOutOfRange = errors.New("marks exceed the assessment's total")
	// ErrTermNotFound is returned when the requested term, or a current term, does not exist.
	ErrTermNotFound = errors.New("academic term not found")
	// ErrDateOutsideTerm is returned when an assessment falls outside its term.
	ErrDateOutsideTerm = errors.New("date is outside the academic term")
	// ErrSectionClosed is returned when an assessment is set for an archived section.
	ErrSectionClosed = errors.New("section is archived")
	// ErrStudentNotFound is returned when a student is missing or belongs to another institution.
	ErrStudentNotFound = errors.New("student not found")
	// ErrNoReportCard is returned when the signed-in account has no results of its own.
	ErrNoReportCard = errors.New("no report card is available")
	// ErrInvalidReference is returned when a referenced record is not one the caller may use.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrNotYourStudent is returned when a teacher asks for the results of a student they do not teach.
	ErrNotYourStudent = errors.New("you do not teach this student")
	// ErrGradeWideNotAllowed is returned when a teacher sets or changes an
	// assessment for a whole grade without teaching its course in every section.
	ErrGradeWideNotAllowed = errors.New("only accounts with gradebook oversight can set or change a grade-wide assessment for sections you do not teach")
	// ErrAssessmentHasResults is returned when an assessment with recorded results is deleted.
	ErrAssessmentHasResults = errors.New("assessment has recorded results; clear them before deleting it")
	// ErrResultsIncomplete is returned when results are released before every
	// student on the assessment has marks or an absence recorded.
	ErrResultsIncomplete = errors.New("every student needs marks or an absence before results are published")
	// ErrAdminOnly is returned when an account without gradebook oversight
	// asks for a school-wide report.
	ErrAdminOnly = errors.New("school-wide performance reports need gradebook oversight")
	// ErrSelfNotGranted is returned when an account without gradebook.self asks
	// for its own results (OwnStudent).
	ErrSelfNotGranted = errors.New("this role cannot view its own results")
	// ErrClassTeacherOnly is returned when a subject teacher asks for a view of
	// every course a student takes (their report card or analytics), which only
	// their class teacher and administrators may see.
	ErrClassTeacherOnly = errors.New("comprehensive 360° analytics and report cards are restricted to the student's class teacher and administrators")
)

// Actor is the signed-in account a request is made by, with what its role grants.
type Actor = httpx.Actor

// canSeeSchool reports whether the actor oversees the whole school's
// gradebook. Anyone else who grades (academics.grades) is held to the courses
// and sections they teach.
func canSeeSchool(actor Actor) bool {
	return actor.Has(rbac.GradebookOversight)
}

// isGrader reports whether the actor may look up any student's results by id
// (within the scope canSeeSchool sets), rather than only their own.
func isGrader(actor Actor) bool {
	return actor.HasAny(rbac.AcademicsGrades, rbac.GradebookOversight)
}

// Scope is whose results a learner-facing request resolves to.
type Scope int

const (
	// AnyStudent is the default: a grader's named student, else the
	// account's own (see resolveStudent).
	AnyStudent Scope = iota
	// OwnStudent is the account's own student profile, or its linked ward
	// studentID names, even when it also grades: a teacher who is also a
	// parent reads their own child's results as a parent, released results
	// only, without needing to teach them. It takes gradebook.self.
	OwnStudent
)

// Service encapsulates the business logic for assessments and results. Every
// method is scoped to the institution it is given, which handlers take from
// the authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
	// Set on a copy bound to a transaction (InTx), whose reads run in turn
	serial bool
	// Told of results released and withdrawn, inside the transaction that
	// does it (SetOnResultsPublished, SetOnResultsWithdrawn)
	onPublished, onWithdrawn ResultsHook
}

// ResultsReleased is an assessment whose results were just released, or
// withdrawn.
type ResultsReleased struct {
	InstitutionID int32
	AssessmentID  int64
	Title         string
	CourseName    string
	GradeID       int32
	// SectionID is the assessment's section; nil for one set for its whole grade
	SectionID *int64
	// By is the account that released (or withdrew) them
	By int64
}

// ResultsHook is told of a release or withdrawal with q bound to the
// transaction making it, before it commits: an error rolls the change back,
// so whatever the hook writes commits with it or not at all.
type ResultsHook func(ctx context.Context, q *db.Queries, ev ResultsReleased) error

// SetOnResultsPublished sets the hook told of every release. It is set once,
// before the service is used.
func (s *Service) SetOnResultsPublished(fn ResultsHook) { s.onPublished = fn }

// SetOnResultsWithdrawn sets the hook told of every withdrawal of released
// results. It is set once, before the service is used.
func (s *Service) SetOnResultsWithdrawn(fn ResultsHook) { s.onWithdrawn = fn }

func releasedOf(actor Actor, a db.GetAssessmentRow) ResultsReleased {
	ev := ResultsReleased{
		InstitutionID: actor.InstitutionID,
		AssessmentID:  a.ID,
		Title:         a.Title,
		CourseName:    a.CourseName,
		GradeID:       a.GradeID,
		By:            actor.UserID,
	}
	if a.SectionID.Valid {
		ev.SectionID = &a.SectionID.Int64
	}
	return ev
}

// withdrawn tells the withdrawal hook, when there is one, that a's released
// results are withdrawn.
func (s *Service) withdrawn(ctx context.Context, q *db.Queries, actor Actor, a db.GetAssessmentRow) error {
	if s.onWithdrawn == nil || a.Status != StatusCompleted {
		return nil
	}
	return s.onWithdrawn(ctx, q, releasedOf(actor, a))
}

// NewService creates a new gradebook service backed by the given PostgreSQL
// connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// InTx returns a copy of s whose reads run on tx, one query after another, so
// a caller can gather several services' figures in a single transaction. It
// holds no pool, so it is for reads only.
func (s *Service) InTx(tx pgx.Tx) *Service {
	return &Service{q: s.q.WithTx(tx), serial: true}
}

// SeedDemoGradebook sets the demo assessments in the demo institutions'
// sections that have none yet and marks every student, returning how many
// results were recorded. Marks are derived from the ids involved, so each
// student has a steady ability, stronger and weaker subjects and a slight
// upward trend through the term.
func (s *Service) SeedDemoGradebook(ctx context.Context) (int64, error) {
	now := nowFunc()
	params := db.SeedDemoAssessmentsParams{CourseCodes: demoCourseCodes, Domains: demoDomains}
	position := make(map[string]int, len(demoAssessments))
	for i, a := range demoAssessments {
		params.Titles = append(params.Titles, a.Title)
		params.Kinds = append(params.Kinds, string(a.Kind))
		params.Totals = append(params.Totals, a.Total)
		params.Passing = append(params.Passing, a.Passing)
		params.Weights = append(params.Weights, a.Weight)
		params.Days = append(params.Days, pgDate(schoolDayBefore(now, a.DaysAgo)))
		position[a.Title] = i
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	created, err := q.SeedDemoAssessments(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("failed to seed demo assessments: %w", err)
	}
	var n int64
	for _, a := range created {
		ids, err := q.ListActiveSectionStudentIDs(ctx, db.ListActiveSectionStudentIDsParams{SectionID: a.SectionID, InstitutionID: a.InstitutionID})
		if err != nil {
			return 0, fmt.Errorf("failed to list section students: %w", err)
		}
		for _, studentID := range ids {
			params := db.UpsertAssessmentResultParams{
				InstitutionID:  a.InstitutionID,
				AssessmentID:   a.ID,
				StudentID:      studentID,
				GradedByUserID: pgtype.Int8{Int64: a.CreatedByUserID, Valid: true},
				// Backdated to the release, so historical demo results never read as new.
				UpdatedAt: a.ResultsReleasedAt,
			}
			if pct, sat := demoPercent(studentID, a.CourseID, a.ID, position[a.Title]); sat {
				marks := math.Round(a.TotalMarks*pct/100*2) / 2
				params.MarksObtained = pgtype.Float8{Float64: marks, Valid: true}
				params.Grade = DeriveGrade(marks, a.TotalMarks)
			} else {
				params.IsAbsent = true
				params.Grade = GradeAbsent
			}
			params.Remarks = demoRemarks[params.Grade]
			if err := q.UpsertAssessmentResult(ctx, params); err != nil {
				return 0, fmt.Errorf("failed to seed demo result: %w", err)
			}
			n++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit demo gradebook: %w", err)
	}
	return n, nil
}

// demoPercent is a student's demo score in an assessment, or false when they
// were absent (about one sitting in thirty).
func demoPercent(studentID int64, courseID int32, assessmentID int64, position int) (float64, bool) {
	if demoHash(studentID, assessmentID, 7)%30 == 0 {
		return 0, false
	}
	ability := 55 + float64(demoHash(studentID, 1)%31)              // 55–85
	subject := float64(demoHash(studentID, int64(courseID))%17) - 8 // ±8
	noise := float64(demoHash(studentID, assessmentID)%13) - 6      // ±6
	trend := 1.5 * float64(position)
	return min(max(ability+subject+noise+trend, 20), 99), true
}

func demoHash(parts ...int64) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		fmt.Fprintf(h, "%d/", p)
	}
	return h.Sum64()
}

// schoolDayBefore is the latest weekday at least days before now.
func schoolDayBefore(now time.Time, days int) time.Time {
	d := now.AddDate(0, 0, -days)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// ListClasses lists a term's sections (the current term by default) with the
// courses that may be assessed in each. Teachers only get the courses they
// teach, and the sections they are class teacher of, perhaps with no course.
func (s *Service) ListClasses(ctx context.Context, actor Actor, termID *int32) (*ClassesResponse, error) {
	term, err := s.resolveTerm(ctx, actor.InstitutionID, termID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListGradebookClasses(ctx, db.ListGradebookClassesParams{
		InstitutionID:  actor.InstitutionID,
		AcademicTermID: term.ID,
		TeacherID:      teacherFilter(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list classes: %w", err)
	}
	resp := &ClassesResponse{Term: term, Sections: []GradebookClass{}}
	for _, row := range rows {
		n := len(resp.Sections)
		if n == 0 || resp.Sections[n-1].SectionID != row.SectionID {
			resp.Sections = append(resp.Sections, GradebookClass{
				SectionID:   row.SectionID,
				ClassName:   row.ClassName,
				SectionName: row.SectionName,
				GradeID:     row.GradeID,
				GradeName:   row.GradeName,
				Courses:     []CourseOption{},
			})
			n++
		}
		if row.CourseID.Valid {
			resp.Sections[n-1].Courses = append(resp.Sections[n-1].Courses, CourseOption{ID: row.CourseID.Int32, Name: row.CourseName.String, Code: row.CourseCode.String})
		}
	}
	return resp, nil
}

// ListAssessments lists a term's assessments (the current term by default),
// optionally of one section (with its grade's) or course. Teachers only see the
// assessments of courses they teach.
func (s *Service) ListAssessments(ctx context.Context, actor Actor, termID *int32, sectionID *int64, courseID *int32) (*AssessmentsResponse, error) {
	term, err := s.resolveTerm(ctx, actor.InstitutionID, termID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListAssessments(ctx, db.ListAssessmentsParams{
		InstitutionID:  actor.InstitutionID,
		AcademicTermID: term.ID,
		SectionID:      optInt8(sectionID),
		CourseID:       optInt4(courseID),
		TeacherID:      teacherFilter(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list assessments: %w", err)
	}
	resp := &AssessmentsResponse{Term: term, Assessments: make([]AssessmentItem, 0, len(rows))}
	for _, row := range rows {
		item := toAssessmentItem(db.GetAssessmentRow{
			ID: row.ID, AcademicTermID: row.AcademicTermID, GradeID: row.GradeID, SectionID: row.SectionID,
			CourseID: row.CourseID, Title: row.Title, AssessmentType: row.AssessmentType,
			TotalMarks: row.TotalMarks, PassingMarks: row.PassingMarks, WeightPercentage: row.WeightPercentage,
			AssessmentDate: row.AssessmentDate, Status: row.Status, CourseName: row.CourseName,
			CourseCode: row.CourseCode, GradeName: row.GradeName, ClassName: row.ClassName, SectionName: row.SectionName,
		})
		item.StudentCount = row.StudentCount
		item.GradedCount = row.GradedCount
		if row.GradedCount > 0 {
			item.AveragePercentage = &row.AveragePercentage
		}
		resp.Assessments = append(resp.Assessments, item)
	}
	return resp, nil
}

// CreateAssessment sets an assessment and returns its (empty) gradebook. Its
// section must be an active section of its grade and term, and its date must
// fall in the term.
func (s *Service) CreateAssessment(ctx context.Context, actor Actor, req CreateAssessmentRequest, date time.Time) (*RosterResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	term, err := q.GetGradebookTerm(ctx, db.GetGradebookTermParams{ID: req.AcademicTermID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTermNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch term: %w", err)
	}
	if err := checkDateInTerm(term, date); err != nil {
		return nil, err
	}
	if _, err := q.GetGradebookGrade(ctx, db.GetGradebookGradeParams{ID: req.GradeID, InstitutionID: actor.InstitutionID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: grade_id is not a grade of your institution", ErrInvalidReference)
		}
		return nil, fmt.Errorf("failed to fetch grade: %w", err)
	}
	if req.SectionID != nil {
		section, err := q.GetGradebookSection(ctx, db.GetGradebookSectionParams{ID: *req.SectionID, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: section_id is not a section of your institution", ErrInvalidReference)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to fetch section: %w", err)
		}
		if section.GradeID.Int32 != req.GradeID || section.AcademicTermID.Int32 != req.AcademicTermID {
			return nil, fmt.Errorf("%w: the section is not in this grade and term", ErrInvalidReference)
		}
		if section.Status != "active" {
			return nil, ErrSectionClosed
		}
	}
	course, err := q.GetGradebookCourse(ctx, db.GetGradebookCourseParams{ID: req.CourseID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: course_id is not a course of your institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch course: %w", err)
	}
	if course.Status != "active" {
		return nil, fmt.Errorf("%w: %s is archived", ErrInvalidReference, course.Name)
	}
	switch {
	case canSeeSchool(actor):
	case req.SectionID == nil:
		// A teacher may only set a grade-wide assessment for sections they all teach
		if err := checkTeachesWholeGrade(ctx, q, actor, req.AcademicTermID, req.GradeID, req.CourseID); err != nil {
			return nil, err
		}
	default:
		teaches, err := q.TeacherTeachesCourse(ctx, db.TeacherTeachesCourseParams{
			InstitutionID:  actor.InstitutionID,
			AcademicTermID: req.AcademicTermID,
			GradeID:        req.GradeID,
			SectionID:      optInt8(req.SectionID),
			CourseID:       req.CourseID,
			TeacherID:      actor.UserID,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to check teaching assignment: %w", err)
		}
		if !teaches {
			return nil, ErrNotAssigned
		}
	}

	id, err := q.CreateAssessment(ctx, db.CreateAssessmentParams{
		InstitutionID:    actor.InstitutionID,
		AcademicTermID:   req.AcademicTermID,
		GradeID:          req.GradeID,
		SectionID:        optInt8(req.SectionID),
		CourseID:         req.CourseID,
		Title:            req.Title,
		AssessmentType:   string(req.AssessmentType),
		TotalMarks:       req.TotalMarks,
		PassingMarks:     req.PassingMarks,
		WeightPercentage: req.WeightPercentage,
		AssessmentDate:   pgDate(date),
		CreatedByUserID:  actor.UserID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create assessment: %w", err)
	}
	scope := "the whole grade"
	if req.SectionID != nil {
		scope = fmt.Sprintf("section #%d", *req.SectionID)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategoryGradebook,
		Action:        "gradebook.assessment.created",
		ResourceType:  "assessment",
		ResourceID:    audit.ID(id),
		ResourceLabel: req.Title,
		Summary:       fmt.Sprintf("Set %s (%s) in %s for %s", req.Title, req.AssessmentType, course.Name, scope),
		Metadata: map[string]any{
			"academic_term_id":  req.AcademicTermID,
			"grade_id":          req.GradeID,
			"section_id":        req.SectionID,
			"course_id":         req.CourseID,
			"assessment_type":   req.AssessmentType,
			"total_marks":       req.TotalMarks,
			"passing_marks":     req.PassingMarks,
			"weight_percentage": req.WeightPercentage,
			"assessment_date":   date.Format(time.DateOnly),
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit assessment: %w", err)
	}
	return s.GetRoster(ctx, actor, id)
}

// UpdateAssessment changes an assessment's details, keeping its date in its
// term and its total at or above the marks already recorded. When the total
// changes, the recorded results' grades are derived afresh.
func (s *Service) UpdateAssessment(ctx context.Context, actor Actor, id int64, req AssessmentDetails, date time.Time) (*RosterResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	a, err := loadManagedAssessment(ctx, q, actor, id)
	if err != nil {
		return nil, err
	}
	term, err := q.GetGradebookTerm(ctx, db.GetGradebookTermParams{ID: a.AcademicTermID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch term: %w", err)
	}
	if err := checkDateInTerm(term, date); err != nil {
		return nil, err
	}
	var marks []db.ListRecordedMarksRow
	if req.TotalMarks != a.TotalMarks {
		marks, err = q.ListRecordedMarks(ctx, db.ListRecordedMarksParams{InstitutionID: actor.InstitutionID, AssessmentID: id})
		if err != nil {
			return nil, fmt.Errorf("failed to load recorded marks: %w", err)
		}
		for _, m := range marks {
			if m.MarksObtained > req.TotalMarks {
				return nil, fmt.Errorf("%w: a student already has %g, so total_marks must be at least that", ErrMarksOutOfRange, m.MarksObtained)
			}
		}
	}

	err = q.UpdateAssessment(ctx, db.UpdateAssessmentParams{
		ID:               id,
		InstitutionID:    actor.InstitutionID,
		Title:            req.Title,
		AssessmentType:   string(req.AssessmentType),
		TotalMarks:       req.TotalMarks,
		PassingMarks:     req.PassingMarks,
		WeightPercentage: req.WeightPercentage,
		AssessmentDate:   pgDate(date),
	})
	if isCheckViolation(err) {
		return nil, ErrMarksOutOfRange
	}
	if err != nil {
		return nil, fmt.Errorf("failed to update assessment: %w", err)
	}
	regraded := 0
	for _, m := range marks {
		if grade := DeriveGrade(m.MarksObtained, req.TotalMarks); grade != m.Grade {
			if err := q.SetResultGrade(ctx, db.SetResultGradeParams{ID: m.ID, InstitutionID: actor.InstitutionID, Grade: grade}); err != nil {
				return nil, fmt.Errorf("failed to regrade result: %w", err)
			}
			regraded++
		}
	}
	severity := audit.SeverityInfo
	if a.Status == StatusCompleted {
		// Released results move with it
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategoryGradebook,
		Action:        "gradebook.assessment.updated",
		Severity:      severity,
		ResourceType:  "assessment",
		ResourceID:    audit.ID(id),
		ResourceLabel: req.Title,
		Summary:       fmt.Sprintf("Updated assessment %s (%s)", req.Title, a.CourseName),
		Changes: audit.Changes{}.
			Set("title", a.Title, req.Title).
			Set("assessment_type", a.AssessmentType, string(req.AssessmentType)).
			Set("total_marks", a.TotalMarks, req.TotalMarks).
			Set("passing_marks", a.PassingMarks, req.PassingMarks).
			Set("weight_percentage", a.WeightPercentage, req.WeightPercentage).
			Set("assessment_date", a.AssessmentDate.Time.Format(time.DateOnly), date.Format(time.DateOnly)),
		Metadata: map[string]any{"status": a.Status, "results_regraded": regraded},
	}); err != nil {
		return nil, err
	}
	// Released results' alert is re-raised under the new title: still live,
	// it keeps its place in feeds and who has read it
	if a.Status == StatusCompleted && req.Title != a.Title && s.onPublished != nil {
		renamed := a
		renamed.Title = req.Title
		if err := s.onPublished(ctx, q, releasedOf(actor, renamed)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit assessment: %w", err)
	}
	return s.GetRoster(ctx, actor, id)
}

// UpdateAssessmentStatus moves an assessment to draft (seen by faculty alone),
// published (on students' calendars, its results withheld) or completed,
// which releases its results as PublishAssessmentResults does.
func (s *Service) UpdateAssessmentStatus(ctx context.Context, actor Actor, id int64, status string) (*RosterResponse, error) {
	if status == StatusCompleted {
		return s.PublishAssessmentResults(ctx, actor, id)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	a, err := loadManagedAssessment(ctx, q, actor, id)
	if err != nil {
		return nil, err
	}
	if err := q.UpdateAssessmentStatus(ctx, db.UpdateAssessmentStatusParams{ID: id, InstitutionID: actor.InstitutionID, Status: status}); err != nil {
		return nil, fmt.Errorf("failed to update assessment status: %w", err)
	}
	if err := logStatusChange(ctx, q, actor, a, status, 0); err != nil {
		return nil, err
	}
	// Released results going back to draft or published are withdrawn
	if err := s.withdrawn(ctx, q, actor, a); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit status: %w", err)
	}
	return s.GetRoster(ctx, actor, id)
}

// logStatusChange records an assessment moving between draft, published and
// completed. Releasing results, or withdrawing released ones, is a warning.
func logStatusChange(ctx context.Context, q *db.Queries, actor Actor, a db.GetAssessmentRow, status string, released int64) error {
	if a.Status == status {
		return nil
	}
	severity := audit.SeverityInfo
	summary := fmt.Sprintf("Moved %s (%s) from %s to %s", a.Title, a.CourseName, a.Status, status)
	switch {
	case status == StatusCompleted:
		severity = audit.SeverityWarning
		summary = fmt.Sprintf("Released the results of %s (%s): %d results", a.Title, a.CourseName, released)
	case a.Status == StatusCompleted:
		severity = audit.SeverityWarning
		summary = fmt.Sprintf("Withdrew the released results of %s (%s), now %s", a.Title, a.CourseName, status)
	}
	metadata := map[string]any{"course_id": a.CourseID, "academic_term_id": a.AcademicTermID}
	if status == StatusCompleted {
		metadata["results_released"] = released
	}
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategoryGradebook,
		Action:        "gradebook.assessment.status_changed",
		Severity:      severity,
		ResourceType:  "assessment",
		ResourceID:    audit.ID(a.ID),
		ResourceLabel: a.Title,
		Summary:       summary,
		Changes:       audit.Changes{}.Set("status", a.Status, status),
		Metadata:      metadata,
	})
}

// PublishAssessmentResults releases an assessment's results to its students
// and their parents, and onto report cards, ranks and analytics, by completing
// it. Every student it is for (in every section, whoever publishes) must have
// marks or an absence recorded; when some do not, the error says how many, and
// for a grade-wide assessment in which sections. Results already released stay
// dated as they were.
func (s *Service) PublishAssessmentResults(ctx context.Context, actor Actor, id int64) (*RosterResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	a, err := loadManagedAssessment(ctx, q, actor, id)
	if err != nil {
		return nil, err
	}
	// Completed first, so the assessment's row is locked: results being saved
	// meanwhile (whose trigger share-locks it) wait, and are counted below
	if err := q.UpdateAssessmentStatus(ctx, db.UpdateAssessmentStatusParams{ID: id, InstitutionID: actor.InstitutionID, Status: StatusCompleted}); err != nil {
		return nil, fmt.Errorf("failed to update assessment status: %w", err)
	}
	recorded, err := q.CountRecordedResults(ctx, db.CountRecordedResultsParams{InstitutionID: actor.InstitutionID, AssessmentID: id})
	if err != nil {
		return nil, fmt.Errorf("failed to count results: %w", err)
	}
	if recorded == 0 {
		return nil, fmt.Errorf("%w: no results are recorded yet", ErrResultsIncomplete)
	}
	bySection, err := q.CountUnrecordedResultsBySection(ctx, db.CountUnrecordedResultsBySectionParams{InstitutionID: actor.InstitutionID, AssessmentID: id})
	if err != nil {
		return nil, fmt.Errorf("failed to count missing results: %w", err)
	}
	if len(bySection) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrResultsIncomplete, missingResults(bySection, !a.SectionID.Valid))
	}
	if err := logStatusChange(ctx, q, actor, a, StatusCompleted, recorded); err != nil {
		return nil, err
	}
	if s.onPublished != nil {
		if err := s.onPublished(ctx, q, releasedOf(actor, a)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit status: %w", err)
	}
	return s.GetRoster(ctx, actor, id)
}

// DeleteAssessment removes an assessment that has no recorded results, so no
// student's marks are ever deleted with it.
func (s *Service) DeleteAssessment(ctx context.Context, actor Actor, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	a, err := loadManagedAssessment(ctx, q, actor, id)
	if err != nil {
		return err
	}
	recorded, err := q.CountRecordedResults(ctx, db.CountRecordedResultsParams{InstitutionID: actor.InstitutionID, AssessmentID: id})
	if err != nil {
		return fmt.Errorf("failed to count results: %w", err)
	}
	if recorded > 0 {
		return ErrAssessmentHasResults
	}
	deleted, err := q.DeleteAssessment(ctx, db.DeleteAssessmentParams{ID: id, InstitutionID: actor.InstitutionID})
	if err != nil {
		return fmt.Errorf("failed to delete assessment: %w", err)
	}
	if deleted == 0 {
		return ErrAssessmentNotFound
	}
	if err := s.withdrawn(ctx, q, actor, a); err != nil {
		return err
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategoryGradebook,
		Action:        "gradebook.assessment.deleted",
		ResourceType:  "assessment",
		ResourceID:    audit.ID(id),
		ResourceLabel: a.Title,
		Summary:       fmt.Sprintf("Deleted assessment %s (%s)", a.Title, a.CourseName),
		Metadata: map[string]any{
			"course_id":        a.CourseID,
			"academic_term_id": a.AcademicTermID,
			"status":           a.Status,
			"assessment_type":  a.AssessmentType,
		},
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit assessment deletion: %w", err)
	}
	return nil
}

// GetRoster returns an assessment's gradebook: the students it is for (for a
// teacher, those of the sections where they teach the course) with their
// results and the class metrics.
func (s *Service) GetRoster(ctx context.Context, actor Actor, assessmentID int64) (*RosterResponse, error) {
	a, err := loadAssessment(ctx, s.q, actor, assessmentID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.GetAssessmentRoster(ctx, db.GetAssessmentRosterParams{
		AssessmentID:  assessmentID,
		InstitutionID: actor.InstitutionID,
		TeacherID:     teacherFilter(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load roster: %w", err)
	}

	resp := &RosterResponse{
		Assessment: toAssessmentItem(a),
		TermName:   a.TermName,
		Students:   make([]RosterStudent, 0, len(rows)),
	}
	for _, row := range rows {
		st := RosterStudent{
			StudentID:       row.StudentID,
			AdmissionNumber: row.AdmissionNumber,
			RollNumber:      row.RollNumber,
			FullName:        row.StudentName,
			ClassName:       row.ClassName,
			MarksObtained:   optFloat(row.MarksObtained),
			IsAbsent:        row.IsAbsent,
			IsExcused:       row.IsExcused,
			Grade:           row.Grade,
			Remarks:         row.Remarks,
		}
		if row.ResultID.Valid {
			st.ResultID = &row.ResultID.Int64
		}
		st.Passed = passedResult(st.MarksObtained, st.IsAbsent, st.IsExcused, a.PassingMarks)
		if row.GradedByName.Valid {
			st.GradedByName = &row.GradedByName.String
		}
		if row.GradedAt.Valid {
			at := row.GradedAt.Time.UTC().Format(time.RFC3339)
			st.GradedAt = &at
		}
		resp.Students = append(resp.Students, st)
	}
	resp.Metrics = computeMetrics(resp.Students, a.TotalMarks, a.PassingMarks)
	resp.Assessment.StudentCount = int64(resp.Metrics.TotalStudents)
	resp.Assessment.GradedCount = int64(resp.Metrics.Graded + resp.Metrics.Absent)
	resp.Assessment.AveragePercentage = resp.Metrics.Average
	return resp, nil
}

// SaveMarks records results for an assessment in one transaction, updating
// students already graded, deleting results that are cleared and deriving each
// letter grade from the marks.
func (s *Service) SaveMarks(ctx context.Context, actor Actor, req SaveMarksRequest) (*SaveMarksResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	a, err := loadAssessment(ctx, q, actor, req.AssessmentID)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetAssessmentRoster(ctx, db.GetAssessmentRosterParams{
		AssessmentID:  req.AssessmentID,
		InstitutionID: actor.InstitutionID,
		TeacherID:     teacherFilter(actor),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load roster: %w", err)
	}
	onRoster := make(map[int64]bool, len(rows))
	for _, row := range rows {
		onRoster[row.StudentID] = true
	}

	// Every mark is checked first, so a problem names its student; then the
	// cleared results go in one statement and the rest in another
	var cleared []int64
	upsert := db.UpsertAssessmentResultsParams{
		InstitutionID:  actor.InstitutionID,
		AssessmentID:   req.AssessmentID,
		GradedByUserID: actor.UserID,
	}
	for _, m := range req.Marks {
		if !onRoster[m.StudentID] {
			return nil, fmt.Errorf("%w: student %d", ErrStudentNotOnRoster, m.StudentID)
		}
		if !m.IsAbsent && m.MarksObtained == nil {
			cleared = append(cleared, m.StudentID)
			continue
		}
		var marks float64
		var grade string
		switch {
		case m.IsExcused:
			grade = GradeExcused
		case m.IsAbsent:
			grade = GradeAbsent
		default:
			if *m.MarksObtained > a.TotalMarks {
				return nil, fmt.Errorf("%w: student %d scored %g of %g", ErrMarksOutOfRange, m.StudentID, *m.MarksObtained, a.TotalMarks)
			}
			marks = *m.MarksObtained
			grade = DeriveGrade(marks, a.TotalMarks)
		}
		upsert.StudentIds = append(upsert.StudentIds, m.StudentID)
		upsert.Marks = append(upsert.Marks, marks)
		upsert.IsAbsent = append(upsert.IsAbsent, m.IsAbsent)
		upsert.IsExcused = append(upsert.IsExcused, m.IsExcused)
		upsert.Grades = append(upsert.Grades, grade)
		upsert.Remarks = append(upsert.Remarks, m.Remarks)
	}

	if len(cleared) > 0 {
		if err := q.DeleteAssessmentResults(ctx, db.DeleteAssessmentResultsParams{
			InstitutionID: actor.InstitutionID,
			AssessmentID:  req.AssessmentID,
			StudentIds:    cleared,
		}); err != nil {
			return nil, fmt.Errorf("failed to clear marks: %w", err)
		}
	}
	if len(upsert.StudentIds) > 0 {
		err := q.UpsertAssessmentResults(ctx, upsert)
		if isCheckViolation(err) {
			// The total was lowered since the assessment was loaded
			return nil, fmt.Errorf("%w: the assessment's total marks changed while saving; reload and try again", ErrMarksOutOfRange)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to save marks: %w", err)
		}
	}
	if len(req.Marks) > 0 {
		absent, excused := 0, 0
		for _, m := range req.Marks {
			switch {
			case m.IsExcused:
				excused++
			case m.IsAbsent:
				absent++
			}
		}
		severity := audit.SeverityInfo
		if a.Status == StatusCompleted {
			// Changing results already released to students and parents
			severity = audit.SeverityWarning
		}
		if err := audit.LogTx(ctx, q, audit.Event{
			InstitutionID: actor.InstitutionID,
			Category:      audit.CategoryGradebook,
			Action:        "gradebook.marks.saved",
			Severity:      severity,
			ResourceType:  "assessment",
			ResourceID:    audit.ID(a.ID),
			ResourceLabel: a.Title,
			Summary: fmt.Sprintf("Saved marks for %d students in %s (%s)",
				len(upsert.StudentIds), a.Title, a.CourseName),
			Metadata: map[string]any{
				"saved_count":   len(upsert.StudentIds),
				"cleared_count": len(cleared),
				"absent_count":  absent,
				"excused_count": excused,
				"status":        a.Status,
				"course_id":     a.CourseID,
			},
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit marks: %w", err)
	}

	roster, err := s.GetRoster(ctx, actor, req.AssessmentID)
	if err != nil {
		return nil, err
	}
	return &SaveMarksResponse{Saved: len(req.Marks), Roster: *roster}, nil
}

// GetReportCard returns a student's released results in a term (the current
// term by default, else every term): a student's own, a parent's child's
// (chosen with studentID, else the first), or for faculty any student named by
// studentID. A teacher must be the student's class teacher, as the report card
// spans every course.
func (s *Service) GetReportCard(ctx context.Context, actor Actor, studentID *int64, termID *int32) (*StudentReportCardResponse, error) {
	return s.GetReportCardScoped(ctx, actor, AnyStudent, studentID, termID)
}

// GetReportCardScoped is GetReportCard, resolving the student in scope.
func (s *Service) GetReportCardScoped(ctx context.Context, actor Actor, scope Scope, studentID *int64, termID *int32) (*StudentReportCardResponse, error) {
	st, term, err := s.studentTerm(ctx, actor, scope, studentID, termID)
	if err != nil {
		return nil, err
	}
	return s.reportCard(ctx, actor, st, term)
}

// Learner is a student whose results an actor may see, and the term they are
// seen in, resolved once (ResolveLearner) to build several of their reports.
type Learner struct {
	ref  studentRef
	term *TermSummary
}

// StudentID is the learner's student id.
func (l Learner) StudentID() int64 { return l.ref.id }

// FullName is the learner's name.
func (l Learner) FullName() string { return l.ref.fullName }

// ClassName is the learner's class, "" when they are not placed in one.
func (l Learner) ClassName() string { return l.ref.className }

// Wards are a parent's children, nil for anyone else.
func (l Learner) Wards() []WardItem { return l.ref.wards }

// ResolveLearner resolves whose results the actor may see, as GetReportCard
// does, in the current term (else every term). A subject teacher, who sees only
// some of a student's courses, may not ask for one.
func (s *Service) ResolveLearner(ctx context.Context, actor Actor, studentID *int64) (Learner, error) {
	st, term, err := s.studentTerm(ctx, actor, AnyStudent, studentID, nil)
	if err != nil {
		return Learner{}, err
	}
	if st.courses != nil {
		return Learner{}, ErrClassTeacherOnly
	}
	return Learner{ref: st, term: term}, nil
}

// ResolveOwnLearner resolves the account's own learner, in the current term
// (else every term): its student profile, or else the linked ward studentID
// names (by default the first). Their results show once released. It fails
// with ErrNoReportCard when the account has neither; it checks no permission,
// so callers decide which of the learner's reports the actor may see.
func (s *Service) ResolveOwnLearner(ctx context.Context, actor Actor, studentID *int64) (Learner, error) {
	st, err := s.ownStudent(ctx, actor, studentID)
	if err != nil {
		return Learner{}, err
	}
	term, err := s.termOrAll(ctx, actor.InstitutionID, nil)
	if err != nil {
		return Learner{}, err
	}
	return Learner{ref: st, term: term}, nil
}

// LearnerReportCard is GetReportCard for a resolved learner.
func (s *Service) LearnerReportCard(ctx context.Context, actor Actor, l Learner) (*StudentReportCardResponse, error) {
	return s.reportCard(ctx, actor, l.ref, l.term)
}

// LearnerAnalytics is GetPerformanceAnalytics for a resolved learner, built on
// their report card when the caller has it already (its rank is not used),
// else on their results.
func (s *Service) LearnerAnalytics(ctx context.Context, actor Actor, l Learner, report *StudentReportCardResponse) (*PerformanceAnalyticsResponse, error) {
	if report == nil {
		var err error
		if report, _, err = s.standingsOf(ctx, actor, l.ref, l.term); err != nil {
			return nil, err
		}
	}
	return s.analytics(ctx, actor, report)
}

// LearnerTestFeed is GetStudentTestFeed for a resolved learner: every course,
// unfiltered.
func (s *Service) LearnerTestFeed(ctx context.Context, actor Actor, l Learner) (*StudentTestFeedResponse, error) {
	return s.testFeed(ctx, actor, l.ref, l.term, nil, "")
}

// reportCard is the student's standings in the term, ranked in their section.
func (s *Service) reportCard(ctx context.Context, actor Actor, st studentRef, term *TermSummary) (*StudentReportCardResponse, error) {
	resp, sectionID, err := s.standingsOf(ctx, actor, st, term)
	if err != nil {
		return nil, err
	}
	if sectionID.Valid && len(resp.Subjects) > 0 {
		rank, err := s.q.GetStudentClassRank(ctx, db.GetStudentClassRankParams{
			StudentID:      resp.StudentID,
			InstitutionID:  actor.InstitutionID,
			SectionID:      sectionID.Int64,
			AcademicTermID: optInt4(resp.TermID),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to rank student: %w", err)
		}
		// A student who has left the section is neither ranked nor withheld
		if rank.ClassRank > 0 || rank.RankWithheld {
			resp.ClassRank, resp.RankTied, resp.RankWithheld = rank.ClassRank, rank.RankTied, rank.RankWithheld
			resp.TotalCohort = rank.TotalCohort
		}
	}
	return resp, nil
}

// GetPerformanceAnalytics measures a student in a term (chosen as GetReportCard
// chooses them, and from their released results alone) against the mastery
// bands and their own record, never their classmates': each subject's band and
// the distance to the next, how steady their results are, the kinds of
// assessment they do best in and their attendance, with their month-by-month
// progression through the term.
func (s *Service) GetPerformanceAnalytics(ctx context.Context, actor Actor, studentID *int64, termID *int32) (*PerformanceAnalyticsResponse, error) {
	return s.GetPerformanceAnalyticsScoped(ctx, actor, AnyStudent, studentID, termID)
}

// GetPerformanceAnalyticsScoped is GetPerformanceAnalytics, resolving the
// student in scope.
func (s *Service) GetPerformanceAnalyticsScoped(ctx context.Context, actor Actor, scope Scope, studentID *int64, termID *int32) (*PerformanceAnalyticsResponse, error) {
	st, term, err := s.studentTerm(ctx, actor, scope, studentID, termID)
	if err != nil {
		return nil, err
	}
	report, _, err := s.standingsOf(ctx, actor, st, term)
	if err != nil {
		return nil, err
	}
	return s.analytics(ctx, actor, report)
}

// analytics measures the student of a report card, as GetPerformanceAnalytics
// describes.
func (s *Service) analytics(ctx context.Context, actor Actor, report *StudentReportCardResponse) (*PerformanceAnalyticsResponse, error) {
	resp := &PerformanceAnalyticsResponse{
		StudentID:         report.StudentID,
		StudentName:       report.StudentName,
		ClassName:         report.ClassName,
		Wards:             report.Wards,
		TermID:            report.TermID,
		TermName:          report.TermName,
		OverallAverage:    report.Percentage,
		SubjectInsights:   make([]SubjectSelfInsight, 0, len(report.Subjects)),
		ModalityBreakdown: []ModalityPerformance{},
		ProgressionTrend:  []PersonalTrendPoint{},
	}
	term := optInt4(report.TermID)

	// The student's figures are independent reads, fetched side by side on the
	// pool (or in turn, in a caller's transaction: see InTx)
	var (
		spreads    []db.GetStudentSubjectConsistencyRow
		attendance []db.GetStudentCourseAttendanceRateRow
		daily      db.GetStudentDailyAttendanceRateRow
		modalities []db.GetStudentModalityBreakdownRow
		trend      []db.GetStudentPersonalProgressionRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		spreads, err = s.q.GetStudentSubjectConsistency(gctx, db.GetStudentSubjectConsistencyParams{
			StudentID: report.StudentID, InstitutionID: actor.InstitutionID, AcademicTermID: term,
		})
		if err != nil {
			return fmt.Errorf("failed to load score consistency: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		attendance, err = s.q.GetStudentCourseAttendanceRate(gctx, db.GetStudentCourseAttendanceRateParams{
			StudentID: report.StudentID, InstitutionID: actor.InstitutionID, AcademicTermID: term,
		})
		if err != nil {
			return fmt.Errorf("failed to load course attendance: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		daily, err = s.q.GetStudentDailyAttendanceRate(gctx, db.GetStudentDailyAttendanceRateParams{
			StudentID: report.StudentID, InstitutionID: actor.InstitutionID, AcademicTermID: term,
		})
		if err != nil {
			return fmt.Errorf("failed to load daily attendance: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		modalities, err = s.q.GetStudentModalityBreakdown(gctx, db.GetStudentModalityBreakdownParams{
			StudentID: report.StudentID, InstitutionID: actor.InstitutionID, AcademicTermID: term,
		})
		if err != nil {
			return fmt.Errorf("failed to load assessment formats: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		trend, err = s.q.GetStudentPersonalProgression(gctx, db.GetStudentPersonalProgressionParams{
			StudentID: report.StudentID, InstitutionID: actor.InstitutionID, AcademicTermID: term,
		})
		if err != nil {
			return fmt.Errorf("failed to load progression: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}

	spreadByCourse := make(map[int32]db.GetStudentSubjectConsistencyRow, len(spreads))
	for _, row := range spreads {
		spreadByCourse[row.CourseID] = row
	}
	attendanceByCourse := make(map[int32]float64, len(attendance))
	for _, row := range attendance {
		attendanceByCourse[row.CourseID] = row.AttendanceRate
	}

	var spreadSum float64
	var spreadCourses int
	for _, sub := range report.Subjects {
		if sub.Excused {
			// No standing to measure
			continue
		}
		// Excused absences say nothing about how the student does
		counted := int(spreadByCourse[sub.CourseID].AssessmentCount)
		in := SubjectSelfInsight{
			CourseID:         sub.CourseID,
			Subject:          sub.CourseName,
			Code:             sub.CourseCode,
			Score:            sub.Percentage,
			StabilityLabel:   calibratingLabel(counted),
			AssessmentsCount: counted,
		}
		in.MasteryTier, in.TargetNextTier, in.PointsToNextTier = MasteryBand(sub.Percentage)
		if counted >= minStabilityResults {
			row := spreadByCourse[sub.CourseID]
			in.ScoreVolatility = row.ScoreVolatility
			in.StabilityLabel = stabilityLabel(row.ScoreVolatility, "Very Stable")
			spreadSum += row.ScoreVolatility
			spreadCourses++
		}
		if rate, ok := attendanceByCourse[sub.CourseID]; ok {
			in.AttendanceRate, in.AttendanceBasis = &rate, AttendanceSubject
		} else if daily.TotalDays > 0 {
			rate := daily.AttendanceRate
			in.AttendanceRate, in.AttendanceBasis = &rate, AttendanceDaily
		}
		resp.SubjectInsights = append(resp.SubjectInsights, in)
	}
	resp.TargetMilestone = targetMilestone(resp.SubjectInsights)
	if spreadCourses > 0 {
		// Rated on the rounded figure, so the label agrees with the number shown
		resp.ConsistencyScore = round(spreadSum/float64(spreadCourses), 1)
		resp.ConsistencyRating = stabilityLabel(resp.ConsistencyScore, "High Stability")
	}

	for _, row := range modalities {
		kind := AssessmentType(row.AssessmentType)
		resp.ModalityBreakdown = append(resp.ModalityBreakdown, ModalityPerformance{
			AssessmentType:  kind,
			AssessmentCount: row.AssessmentCount,
			AverageScore:    row.AverageScore,
			HighestScore:    row.HighestScore,
			LearningStyle:   kind.LearningStyle(),
		})
	}
	// Rows come best first
	if len(resp.ModalityBreakdown) > 0 {
		resp.TopModality = resp.ModalityBreakdown[0].AssessmentType
		resp.TopModalityScore = resp.ModalityBreakdown[0].AverageScore
	}

	months := make([]monthScore, 0, len(trend))
	for _, row := range trend {
		resp.ProgressionTrend = append(resp.ProgressionTrend, PersonalTrendPoint{
			Label:     row.Month.Time.Format("Jan 2006"),
			Term:      row.TermName,
			Score:     row.Score,
			PeakScore: row.PeakScore,
		})
		months = append(months, monthScore{month: row.Month.Time, score: row.Score})
	}
	resp.GrowthVelocity, resp.GrowthMonths = growthVelocity(months)
	return resp, nil
}

// targetMilestone names the nearest step up for a student: the subject closest
// to its next band, or once every subject is at Mastery, the one closest to a
// full 100%.
func targetMilestone(subjects []SubjectSelfInsight) string {
	nearest, peak := -1, -1
	for i, in := range subjects {
		switch {
		case in.MasteryTier != BandMastery:
			if nearest < 0 || in.PointsToNextTier < subjects[nearest].PointsToNextTier {
				nearest = i
			}
		case in.PointsToNextTier > 0:
			if peak < 0 || in.PointsToNextTier < subjects[peak].PointsToNextTier {
				peak = i
			}
		}
	}
	switch {
	case nearest >= 0:
		in := subjects[nearest]
		return fmt.Sprintf("%.1f pts to %s Band in %s", in.PointsToNextTier, in.TargetNextTier, in.Subject)
	case peak >= 0:
		in := subjects[peak]
		return fmt.Sprintf("%.1f pts to 100%% Peak Mastery in %s", in.PointsToNextTier, in.Subject)
	case len(subjects) > 0:
		return "Peak Mastery Achieved (100%) in every subject"
	}
	return ""
}

// velocityMonths is how many of the latest months growth is measured over.
const velocityMonths = 3

type monthScore struct {
	month time.Time
	score float64
}

// growthVelocity is how many points a month a student's score is moving, as
// the least-squares slope through their latest months (at most velocityMonths
// of them, oldest first, spaced by the calendar), and how many months that is.
// A single month is no trend, so it is 0 and 0 then. A slope weighs every
// month rather than setting the latest against one perhaps unrepresentative
// first month.
func growthVelocity(months []monthScore) (float64, int) {
	if len(months) < 2 {
		return 0, 0
	}
	months = months[max(0, len(months)-velocityMonths):]
	index := func(t time.Time) float64 { return float64(t.Year()*12 + int(t.Month())) }
	var mx, my float64
	for _, m := range months {
		mx += index(m.month)
		my += m.score
	}
	n := float64(len(months))
	mx, my = mx/n, my/n
	var cov, vx float64
	for _, m := range months {
		dx := index(m.month) - mx
		cov += dx * (m.score - my)
		vx += dx * dx
	}
	if vx == 0 {
		return 0, 0
	}
	return round(cov/vx, 1), len(months)
}

// recentWindow is how long a newly published result is highlighted as new.
const recentWindow = 24 * time.Hour

// GetStudentTestFeed lists a student's assessments in a term (choosing the
// student and term as GetReportCard does), newest first, each with its result
// or why there is none yet: optionally of one course, and narrowed to one
// evaluation status or to FeedRecent. The summary counts every assessment of
// the course, whatever the filter. Students and parents see a result only once
// its assessment's results are released; faculty see it as soon as it is
// recorded. A subject teacher sees only the courses they teach the student.
func (s *Service) GetStudentTestFeed(ctx context.Context, actor Actor, studentID *int64, termID *int32, courseID *int32, filter string) (*StudentTestFeedResponse, error) {
	return s.GetStudentTestFeedScoped(ctx, actor, AnyStudent, studentID, termID, courseID, filter)
}

// GetStudentTestFeedScoped is GetStudentTestFeed, resolving the student in scope.
func (s *Service) GetStudentTestFeedScoped(ctx context.Context, actor Actor, scope Scope, studentID *int64, termID *int32, courseID *int32, filter string) (*StudentTestFeedResponse, error) {
	st, term, err := s.studentTerm(ctx, actor, scope, studentID, termID)
	if err != nil {
		return nil, err
	}
	return s.testFeed(ctx, actor, st, term, courseID, filter)
}

// testFeed is the student's test feed in the term, as GetStudentTestFeed describes.
func (s *Service) testFeed(ctx context.Context, actor Actor, st studentRef, term *TermSummary, courseID *int32, filter string) (*StudentTestFeedResponse, error) {
	resp := &StudentTestFeedResponse{
		Access:          AccessFull,
		StudentID:       st.id,
		StudentName:     st.fullName,
		AdmissionNumber: st.admissionNumber,
		ClassName:       st.className,
		Wards:           st.wards,
	}
	resp.TermID, resp.TermName = termFields(term)
	if st.courses != nil {
		// A subject teacher sees only the courses they teach the student
		resp.Access = AccessSubject
		if courseID != nil && !slices.Contains(st.courses, *courseID) {
			return nil, ErrNotAssigned
		}
	}

	now := nowFunc()
	rows, err := s.q.GetStudentAssessmentFeed(ctx, db.GetStudentAssessmentFeedParams{
		Today:             pgDate(now),
		RecentSince:       pgtype.Timestamptz{Time: now.Add(-recentWindow), Valid: true},
		StudentID:         st.id,
		IncludeUnreleased: !st.self, // a learner's own results show only once released
		InstitutionID:     actor.InstitutionID,
		AcademicTermID:    optInt4(resp.TermID),
		CourseID:          optInt4(courseID),
		CourseIds:         st.courses,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load test feed: %w", err)
	}
	resp.Tests = make([]StudentTestItem, 0, len(rows))
	var sum float64
	var scored int
	for _, row := range rows {
		item := StudentTestItem{
			AssessmentID:     row.AssessmentID,
			Title:            row.AssessmentTitle,
			AssessmentType:   AssessmentType(row.AssessmentType),
			AssessmentDate:   row.AssessmentDate.Time.Format(dateLayout),
			TotalMarks:       row.TotalMarks,
			PassingMarks:     row.PassingMarks,
			WeightPercentage: row.WeightPercentage,
			CourseID:         row.CourseID,
			CourseName:       row.CourseName,
			CourseCode:       row.CourseCode,
			ResultsReleased:  row.ResultsReleased,
			MarksObtained:    optFloat(row.MarksObtained),
			Percentage:       optFloat(row.Percentage),
			IsAbsent:         row.IsAbsent,
			IsExcused:        row.IsExcused,
			Grade:            row.Grade,
			Remarks:          row.Remarks,
			EvaluationStatus: EvaluationStatus(row.EvaluationStatus),
			IsRecent:         row.IsRecent,
		}
		if row.ResultID.Valid {
			item.ResultID = &row.ResultID.Int64
		}
		if row.GradedAt.Valid {
			at := row.GradedAt.Time.UTC().Format(time.RFC3339)
			item.GradedAt = &at
		}
		if row.GradedByName.Valid {
			item.GradedByName = &row.GradedByName.String
		}
		item.Passed = passedResult(item.MarksObtained, item.IsAbsent, item.IsExcused, item.PassingMarks)
		// As on the report card, an unexcused absence scores zero
		switch item.EvaluationStatus {
		case StatusGraded:
			sum += *item.Percentage
			scored++
		case StatusAbsent:
			scored++
		}

		resp.Summary.TotalTests++
		switch item.EvaluationStatus {
		case StatusGraded:
			resp.Summary.GradedTests++
		case StatusAbsent:
			resp.Summary.AbsentTests++
		case StatusExcused:
			resp.Summary.ExcusedTests++
		case StatusPending:
			resp.Summary.PendingTests++
		case StatusUpcoming:
			resp.Summary.UpcomingTests++
		}
		if item.IsRecent {
			resp.Summary.NewThisWeek++
		}

		switch filter {
		case "":
		case FeedRecent:
			if !item.IsRecent {
				continue
			}
		default:
			if string(item.EvaluationStatus) != filter {
				continue
			}
		}
		resp.Tests = append(resp.Tests, item)
	}
	if scored > 0 {
		avg := round(sum/float64(scored), 1)
		resp.Summary.AverageScore = &avg
	}
	return resp, nil
}

// standingsOf sums up a student's standing in each course of a term (nil:
// every term) from released results, the student and term resolved as
// studentTerm resolves them. It also returns the student's section, for
// ranking them in it. It spans every course, so a subject teacher may not ask
// for it.
func (s *Service) standingsOf(ctx context.Context, actor Actor, st studentRef, term *TermSummary) (*StudentReportCardResponse, pgtype.Int8, error) {
	if st.courses != nil {
		return nil, pgtype.Int8{}, ErrClassTeacherOnly
	}
	resp := &StudentReportCardResponse{
		StudentID:       st.id,
		StudentName:     st.fullName,
		AdmissionNumber: st.admissionNumber,
		ClassName:       st.className,
		Wards:           st.wards,
	}
	resp.TermID, resp.TermName = termFields(term)

	rows, err := s.q.GetStudentReportCard(ctx, db.GetStudentReportCardParams{
		StudentID:      st.id,
		InstitutionID:  actor.InstitutionID,
		AcademicTermID: optInt4(resp.TermID),
	})
	if err != nil {
		return nil, pgtype.Int8{}, fmt.Errorf("failed to load results: %w", err)
	}
	resp.Subjects = summarizeSubjects(rows)
	summarizeOverall(resp)
	return resp, st.sectionID, nil
}

// studentRef identifies the student a report is for.
type studentRef struct {
	id              int64
	fullName        string
	admissionNumber string
	className       string
	sectionID       pgtype.Int8
	wards           []WardItem
	// The only courses the actor may see the student's results in, for a
	// subject teacher; nil when they may see every course
	courses []int32
	// Resolved as the actor's own results (or their ward's), which show
	// released results only
	self bool
}

// resolveStudent finds whose results the actor may see. Who the student is
// comes from the account, never the request alone:
//
//   - a grader (academics.grades or gradebook.oversight) naming a student with
//     studentID gets that student: with oversight in every course; otherwise
//     every course when they are the student's class teacher, and only the
//     courses they teach the student for anyone else they teach;
//   - otherwise, with gradebook.self, the account's own student profile
//     (studentID is ignored), or else the linked ward studentID names (by
//     default the first), released results only;
//   - anyone else is refused.
//
// In OwnStudent scope only the second applies, whatever else the account may
// do, so an account that both grades and has wards of its own can tell the
// two apart.
func (s *Service) resolveStudent(ctx context.Context, actor Actor, scope Scope, studentID *int64) (studentRef, error) {
	var ref studentRef
	if scope == OwnStudent {
		if !actor.Has(rbac.GradebookSelf) {
			return ref, ErrSelfNotGranted
		}
		return s.ownStudent(ctx, actor, studentID)
	}
	switch {
	case studentID != nil && isGrader(actor):
		return s.gradedStudent(ctx, actor, *studentID)
	case actor.Has(rbac.GradebookSelf):
		return s.ownStudent(ctx, actor, studentID)
	case isGrader(actor):
		return ref, fmt.Errorf("%w: student_id is required", ErrInvalidReference)
	default:
		return ref, fmt.Errorf("%w: your role cannot see student results", ErrNoReportCard)
	}
}

// gradedStudent is a student a grader names, scoped as resolveStudent says.
func (s *Service) gradedStudent(ctx context.Context, actor Actor, studentID int64) (studentRef, error) {
	var ref studentRef
	row, err := s.q.GetAttendanceStudent(ctx, db.GetAttendanceStudentParams{ID: studentID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ref, ErrStudentNotFound
	}
	if err != nil {
		return ref, fmt.Errorf("failed to fetch student: %w", err)
	}
	if !canSeeSchool(actor) {
		access, err := s.q.GetTeacherStudentAccess(ctx, db.GetTeacherStudentAccessParams{
			StudentID:     row.ID,
			InstitutionID: actor.InstitutionID,
			TeacherID:     actor.UserID,
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ref, ErrNotYourStudent
		case err != nil:
			return ref, fmt.Errorf("failed to check teaching assignment: %w", err)
		case access.IsClassTeacher:
		case len(access.CourseIds) == 0:
			return ref, ErrNotYourStudent
		default:
			ref.courses = access.CourseIds
		}
	}
	ref.id, ref.fullName, ref.admissionNumber, ref.className, ref.sectionID = row.ID, row.FullName, row.AdmissionNumber, row.ClassName, row.SectionID
	return ref, nil
}

// ownStudent is the account's own student profile, or else its linked ward
// studentID names (by default the first), with every ward listed.
func (s *Service) ownStudent(ctx context.Context, actor Actor, studentID *int64) (studentRef, error) {
	ref := studentRef{self: true}
	row, err := s.q.GetAttendanceStudentByUser(ctx, db.GetAttendanceStudentByUserParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err == nil {
		// A student only ever sees their own, whatever student_id says
		ref.id, ref.fullName, ref.admissionNumber, ref.className, ref.sectionID = row.ID, row.FullName, row.AdmissionNumber, row.ClassName, row.SectionID
		return ref, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ref, fmt.Errorf("failed to fetch student profile: %w", err)
	}

	rows, err := s.q.ListGuardianWards(ctx, db.ListGuardianWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
	if err != nil {
		return ref, fmt.Errorf("failed to list children: %w", err)
	}
	if len(rows) == 0 {
		return ref, fmt.Errorf("%w: your account has no student profile or linked children", ErrNoReportCard)
	}
	chosen := -1
	ref.wards = make([]WardItem, 0, len(rows))
	for i, row := range rows {
		ward := WardItem{StudentID: row.StudentID, FullName: row.FullName}
		if row.ClassName.Valid {
			ward.ClassName = &row.ClassName.String
		}
		ref.wards = append(ref.wards, ward)
		if chosen < 0 && (studentID == nil || *studentID == row.StudentID) {
			chosen = i
		}
	}
	if chosen < 0 {
		return ref, fmt.Errorf("%w: student_id is not one of your children", ErrInvalidReference)
	}
	ward, err := s.q.GetAttendanceStudent(ctx, db.GetAttendanceStudentParams{ID: rows[chosen].StudentID, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ref, ErrStudentNotFound
	}
	if err != nil {
		return ref, fmt.Errorf("failed to fetch student: %w", err)
	}
	ref.id, ref.fullName, ref.admissionNumber, ref.className, ref.sectionID = ward.ID, ward.FullName, ward.AdmissionNumber, ward.ClassName, ward.SectionID
	return ref, nil
}

// studentTerm resolves whose results the actor may see (see resolveStudent)
// and in which term: the one named, else the current term. Without a current
// term, the term is nil and every term's results are shown.
func (s *Service) studentTerm(ctx context.Context, actor Actor, scope Scope, studentID *int64, termID *int32) (studentRef, *TermSummary, error) {
	st, err := s.resolveStudent(ctx, actor, scope, studentID)
	if err != nil {
		return st, nil, err
	}
	term, err := s.termOrAll(ctx, actor.InstitutionID, termID)
	return st, term, err
}

// termOrAll is the term named, else the current term; without a current term
// it is nil, for every term.
func (s *Service) termOrAll(ctx context.Context, institutionID int32, termID *int32) (*TermSummary, error) {
	term, err := s.resolveTerm(ctx, institutionID, termID)
	switch {
	case err == nil:
		return &term, nil
	case termID == nil && errors.Is(err, ErrTermNotFound):
		return nil, nil
	default:
		return nil, err
	}
}

// termFields is a term's id and name for a response, or every term's when nil.
func termFields(term *TermSummary) (*int32, string) {
	if term == nil {
		return nil, "All terms"
	}
	return &term.ID, term.Name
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
		return TermSummary{ID: term.ID, Name: term.Name}, nil
	}
	term, err := s.q.GetCurrentAcademicTerm(ctx, institutionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TermSummary{}, fmt.Errorf("%w: the institution has no current term", ErrTermNotFound)
	}
	if err != nil {
		return TermSummary{}, fmt.Errorf("failed to fetch current term: %w", err)
	}
	return TermSummary{ID: term.ID, Name: term.Name}, nil
}

// cohortStudent is a student's overall standing, summed course by course as
// their report card sums it.
type cohortStudent struct {
	gradeID                   pgtype.Int4
	sectionID                 pgtype.Int8
	weighted, credits, points float64
}

// overall is the student's credit-weighted percentage, rounded as their
// report card shows it.
func (c *cohortStudent) overall() float64 { return round(c.weighted/c.credits, 1) }

// gpa is the student's credit-weighted grade point, rounded as their report
// card shows it.
func (c *cohortStudent) gpa() float64 { return round(c.points/c.credits, 2) }

// cohortCourse is how the students taking a course stand in it.
type cohortCourse struct {
	credits          float64
	high, low        float64
	tenths           int64 // the sum of the students' percentages, in tenths
	students, passed int64
}

// cohort is the standing of every active student with released results, by
// student and by course, and the spread of their courses' results.
type cohort struct {
	students  map[int64]*cohortStudent
	courses   map[int32]*cohortCourse
	spreadSum float64
	spreads   int
}

// loadCohort sums up the standings of the institution's (or a grade's) active
// students in a term (or every term).
func (s *Service) loadCohort(ctx context.Context, institutionID int32, term, grade pgtype.Int4) (*cohort, error) {
	rows, err := s.q.ListCohortStandings(ctx, db.ListCohortStandingsParams{
		InstitutionID: institutionID, AcademicTermID: term, GradeID: grade,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load standings: %w", err)
	}
	c := &cohort{students: map[int64]*cohortStudent{}, courses: map[int32]*cohortCourse{}}
	for _, row := range rows {
		st := c.students[row.StudentID]
		if st == nil {
			st = &cohortStudent{gradeID: row.GradeID, sectionID: row.SectionID}
			c.students[row.StudentID] = st
		}
		st.weighted += row.Credits * row.Percentage
		st.credits += row.Credits
		st.points += row.Credits * GradePoint(DeriveGrade(row.Percentage, 100))

		co := c.courses[row.CourseID]
		if co == nil {
			co = &cohortCourse{credits: row.Credits, high: row.Percentage, low: row.Percentage}
			c.courses[row.CourseID] = co
		}
		co.tenths += scaled(row.Percentage, 1)
		co.high, co.low = max(co.high, row.Percentage), min(co.low, row.Percentage)
		co.students++
		if row.Percentage >= row.PassMark {
			co.passed++
		}
		if row.ResultCount >= minStabilityResults {
			c.spreadSum += row.Spread
			c.spreads++
		}
	}
	return c, nil
}

// standingTally sums up a group of students' overall standings. The sums are
// kept exactly, in tenths of a percent and hundredths of a grade point, so a
// mean never depends on the order students are added in.
type standingTally struct {
	n, passed          int64
	pctTenths, gpaHund int64
}

func (t *standingTally) add(st *cohortStudent) {
	t.n++
	t.pctTenths += scaled(st.overall(), 1)
	t.gpaHund += scaled(st.gpa(), 2)
	if st.overall() >= passingOverall {
		t.passed++
	}
}

// summary is the group's mean percentage, mean GPA and the share passing; all
// 0 for an empty group.
func (t *standingTally) summary() (average, gpa, passing float64) {
	if t.n == 0 {
		return 0, 0, 0
	}
	return meanOf(t.pctTenths, t.n, 1), meanOf(t.gpaHund, t.n, 2), round(float64(t.passed)*100/float64(t.n), 1)
}

// scaled is v, which has at most places decimal places, as a whole number of
// those places: scaled(86.7, 1) is 867.
func scaled(v float64, places int) int64 {
	return int64(math.Round(v * math.Pow(10, float64(places))))
}

// meanOf is the mean of n values summed as scaled numbers, rounded half away
// from zero to places: meanOf(1206, 4, 2) is 3.02, not the 3.01 that
// rounding 3.015 as a float would give.
func meanOf(sum, n int64, places int) float64 {
	return math.Round(float64(sum)/float64(n)) / math.Pow(10, float64(places))
}

// tallyOf finds or adds a group's tally.
func tallyOf[K comparable](m map[K]*standingTally, key K) *standingTally {
	if m[key] == nil {
		m[key] = &standingTally{}
	}
	return m[key]
}

// zeroCounts is a count for every key, so a distribution lists each one.
func zeroCounts(keys []string) map[string]int {
	m := make(map[string]int, len(keys))
	for _, k := range keys {
		m[k] = 0
	}
	return m
}

// GetInstitutionalReportCard sums up every active student's report card for a
// term (the current term by default, else every term): the school's mean
// standing, letter grades and pass rate, each grade's and section's (by where
// students are placed now), and each course's. Administrators and staff only.
func (s *Service) GetInstitutionalReportCard(ctx context.Context, actor Actor, termID *int32) (*InstitutionalReportCardResponse, error) {
	if !canSeeSchool(actor) {
		return nil, ErrAdminOnly
	}
	term, err := s.termOrAll(ctx, actor.InstitutionID, termID)
	if err != nil {
		return nil, err
	}
	resp := newInstitutionalReport(term)
	termArg := optInt4(resp.TermID)

	// Independent reads, fetched side by side on the pool
	var (
		c          *cohort
		placements []db.ListCohortPlacementsRow
		courses    []db.ListCohortCoursesRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		c, err = s.loadCohort(gctx, actor.InstitutionID, termArg, pgtype.Int4{})
		return err
	})
	g.Go(func() (err error) {
		if resp.TotalStudents, err = s.q.CountCohortStudents(gctx, db.CountCohortStudentsParams{InstitutionID: actor.InstitutionID}); err != nil {
			return fmt.Errorf("failed to count students: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if placements, err = s.q.ListCohortPlacements(gctx, db.ListCohortPlacementsParams{InstitutionID: actor.InstitutionID}); err != nil {
			return fmt.Errorf("failed to load placements: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if courses, err = s.q.ListCohortCourses(gctx, db.ListCohortCoursesParams{InstitutionID: actor.InstitutionID, AcademicTermID: termArg}); err != nil {
			return fmt.Errorf("failed to load courses: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}
	summarizeSchool(resp, c, placements)
	benchmarkSubjects(resp, c, courses)
	return resp, nil
}

// newInstitutionalReport is an empty school report card for a term (nil: every term).
func newInstitutionalReport(term *TermSummary) *InstitutionalReportCardResponse {
	resp := &InstitutionalReportCardResponse{
		GradeDistribution: zeroCounts(letterGrades),
		Grades:            []GradePerformanceSummary{},
		Subjects:          []SubjectBenchmarkSummary{},
	}
	resp.TermID, resp.TermName = termFields(term)
	return resp
}

// summarizeSchool fills in a school report card's standings: the school's,
// and each grade's and section's by where students are placed now.
func summarizeSchool(resp *InstitutionalReportCardResponse, c *cohort, placements []db.ListCohortPlacementsRow) {
	var school standingTally
	byGrade, bySection, unplaced := map[int32]*standingTally{}, map[int64]*standingTally{}, map[int32]*standingTally{}
	for _, st := range c.students {
		school.add(st)
		resp.GradeDistribution[DeriveGrade(st.overall(), 100)]++
		if !st.gradeID.Valid {
			continue
		}
		tallyOf(byGrade, st.gradeID.Int32).add(st)
		if st.sectionID.Valid {
			tallyOf(bySection, st.sectionID.Int64).add(st)
		} else {
			tallyOf(unplaced, st.gradeID.Int32).add(st)
		}
	}
	resp.AssessedStudents = school.n
	resp.OverallAverage, resp.OverallGPA, resp.PassingRate = school.summary()
	if school.n > 0 {
		resp.OverallGrade = DeriveGrade(resp.OverallAverage, 100)
	}

	for _, row := range placements {
		n := len(resp.Grades)
		if n == 0 || resp.Grades[n-1].GradeID != row.GradeID {
			g := tallyOf(byGrade, row.GradeID)
			summary := GradePerformanceSummary{
				GradeID: row.GradeID, GradeName: row.GradeName, LevelOrder: row.LevelOrder,
				AssessedCount: g.n, Sections: []SectionPerformanceSummary{},
			}
			summary.AverageScore, summary.GPA, summary.PassingRate = g.summary()
			resp.Grades = append(resp.Grades, summary)
			n++
		}
		grade := &resp.Grades[n-1]
		grade.StudentCount += row.StudentCount
		if row.StudentCount == 0 {
			// A grade without students
			continue
		}
		section := SectionPerformanceSummary{ClassName: row.ClassName, SectionName: row.SectionName, StudentCount: row.StudentCount}
		var t *standingTally
		if row.SectionID.Valid {
			section.SectionID = row.SectionID.Int64
			t = tallyOf(bySection, row.SectionID.Int64)
		} else {
			section.ClassName = "No section"
			t = tallyOf(unplaced, row.GradeID)
		}
		section.AssessedCount = t.n
		section.AverageScore, _, _ = t.summary()
		grade.Sections = append(grade.Sections, section)
	}
}

// benchmarkSubjects fills in how the students taking each course stand in it.
func benchmarkSubjects(resp *InstitutionalReportCardResponse, c *cohort, courses []db.ListCohortCoursesRow) {
	for _, row := range courses {
		item := SubjectBenchmarkSummary{
			CourseID: row.CourseID, CourseName: row.CourseName, CourseCode: row.CourseCode,
			AssessmentCount: row.AssessmentCount,
		}
		if co := c.courses[row.CourseID]; co != nil {
			n := float64(co.students)
			item.Credits, item.StudentCount = co.credits, co.students
			item.AverageScore = meanOf(co.tenths, co.students, 1)
			item.PassingRate = round(float64(co.passed)*100/n, 1)
			item.HighestScore, item.LowestScore = co.high, co.low
		}
		resp.Subjects = append(resp.Subjects, item)
	}
}

// GetInstitutionalAnalytics measures the student body (or one grade of it) in
// a term (the current term by default, else every term) against the mastery
// bands, grade by grade, by kind of assessment and month by month. Each
// student counts once, by their overall standing. Administrators and staff only.
func (s *Service) GetInstitutionalAnalytics(ctx context.Context, actor Actor, termID *int32, gradeID *int32) (*InstitutionalAnalyticsResponse, error) {
	if !canSeeSchool(actor) {
		return nil, ErrAdminOnly
	}
	term, err := s.termOrAll(ctx, actor.InstitutionID, termID)
	if err != nil {
		return nil, err
	}
	resp := newInstitutionalAnalytics(term, gradeID)
	if gradeID != nil {
		grade, err := s.q.GetGradebookGrade(ctx, db.GetGradebookGradeParams{ID: *gradeID, InstitutionID: actor.InstitutionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: grade_id is not a grade of your institution", ErrInvalidReference)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to fetch grade: %w", err)
		}
		resp.GradeName = grade.Name
	}
	termArg, gradeArg := optInt4(resp.TermID), optInt4(gradeID)

	// Independent reads, fetched side by side on the pool
	var (
		c          *cohort
		placements []db.ListCohortPlacementsRow
		modalities []db.GetCohortModalityBreakdownRow
		trend      []db.GetCohortProgressionRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		c, err = s.loadCohort(gctx, actor.InstitutionID, termArg, gradeArg)
		return err
	})
	g.Go(func() (err error) {
		if resp.TotalStudents, err = s.q.CountCohortStudents(gctx, db.CountCohortStudentsParams{InstitutionID: actor.InstitutionID, GradeID: gradeArg}); err != nil {
			return fmt.Errorf("failed to count students: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if placements, err = s.q.ListCohortPlacements(gctx, db.ListCohortPlacementsParams{InstitutionID: actor.InstitutionID, GradeID: gradeArg}); err != nil {
			return fmt.Errorf("failed to load placements: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if modalities, err = s.q.GetCohortModalityBreakdown(gctx, db.GetCohortModalityBreakdownParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: termArg, GradeID: gradeArg,
		}); err != nil {
			return fmt.Errorf("failed to load assessment formats: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if trend, err = s.q.GetCohortProgression(gctx, db.GetCohortProgressionParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: termArg, GradeID: gradeArg,
		}); err != nil {
			return fmt.Errorf("failed to load progression: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}
	measureMastery(resp, c, placements)
	for _, row := range modalities {
		kind := AssessmentType(row.AssessmentType)
		resp.ModalityBreakdown = append(resp.ModalityBreakdown, ModalityPerformance{
			AssessmentType:  kind,
			AssessmentCount: row.AssessmentCount,
			AverageScore:    row.AverageScore,
			HighestScore:    row.HighestScore,
			LearningStyle:   kind.LearningStyle(),
		})
	}
	appendCohortTrend(resp, trend)
	return resp, nil
}

// SchoolOverview is the school's report card and analytics for the current
// term (else every term), as GetInstitutionalReportCard and
// GetInstitutionalAnalytics give them for every grade, built from a single
// load of the cohort for the dashboard. The report card has no subject
// benchmarks, nor the analytics a breakdown by kind of assessment.
// Administrators and staff only.
func (s *Service) SchoolOverview(ctx context.Context, actor Actor) (*InstitutionalReportCardResponse, *InstitutionalAnalyticsResponse, error) {
	if !canSeeSchool(actor) {
		return nil, nil, ErrAdminOnly
	}
	term, err := s.termOrAll(ctx, actor.InstitutionID, nil)
	if err != nil {
		return nil, nil, err
	}
	report, analytics := newInstitutionalReport(term), newInstitutionalAnalytics(term, nil)
	termArg := optInt4(report.TermID)

	var (
		c          *cohort
		placements []db.ListCohortPlacementsRow
		trend      []db.GetCohortProgressionRow
	)
	g, gctx := dbx.NewGroup(ctx, s.serial)
	g.Go(func() (err error) {
		c, err = s.loadCohort(gctx, actor.InstitutionID, termArg, pgtype.Int4{})
		return err
	})
	g.Go(func() (err error) {
		if report.TotalStudents, err = s.q.CountCohortStudents(gctx, db.CountCohortStudentsParams{InstitutionID: actor.InstitutionID}); err != nil {
			return fmt.Errorf("failed to count students: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if placements, err = s.q.ListCohortPlacements(gctx, db.ListCohortPlacementsParams{InstitutionID: actor.InstitutionID}); err != nil {
			return fmt.Errorf("failed to load placements: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		if trend, err = s.q.GetCohortProgression(gctx, db.GetCohortProgressionParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: termArg,
		}); err != nil {
			return fmt.Errorf("failed to load progression: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	summarizeSchool(report, c, placements)
	analytics.TotalStudents = report.TotalStudents
	measureMastery(analytics, c, placements)
	appendCohortTrend(analytics, trend)
	return report, analytics, nil
}

// newInstitutionalAnalytics is empty analytics for a term (nil: every term)
// and a grade (nil: every grade).
func newInstitutionalAnalytics(term *TermSummary, gradeID *int32) *InstitutionalAnalyticsResponse {
	resp := &InstitutionalAnalyticsResponse{
		GradeID:             gradeID,
		GradeName:           "All grades",
		MasteryDistribution: zeroCounts(masteryBands),
		MasteryPercentages:  make(map[string]float64, len(masteryBands)),
		GradeMastery:        []GradeMasterySummary{},
		ModalityBreakdown:   []ModalityPerformance{},
		ProgressionTrend:    []CohortTrendPoint{},
	}
	resp.TermID, resp.TermName = termFields(term)
	return resp
}

// measureMastery fills in how the cohort spreads across the mastery bands,
// overall and grade by grade, and how steady its results are.
func measureMastery(resp *InstitutionalAnalyticsResponse, c *cohort, placements []db.ListCohortPlacementsRow) {
	var all standingTally
	byGrade, bandsByGrade := map[int32]*standingTally{}, map[int32]map[string]int{}
	for _, st := range c.students {
		all.add(st)
		band, _, _ := MasteryBand(st.overall())
		resp.MasteryDistribution[band]++
		if st.gradeID.Valid {
			tallyOf(byGrade, st.gradeID.Int32).add(st)
			if bandsByGrade[st.gradeID.Int32] == nil {
				bandsByGrade[st.gradeID.Int32] = zeroCounts(masteryBands)
			}
			bandsByGrade[st.gradeID.Int32][band]++
		}
	}
	resp.AssessedStudents = all.n
	resp.OverallAverage, _, _ = all.summary()
	for _, band := range masteryBands {
		if all.n > 0 {
			resp.MasteryPercentages[band] = round(float64(resp.MasteryDistribution[band])*100/float64(all.n), 1)
		} else {
			resp.MasteryPercentages[band] = 0
		}
	}
	for _, row := range placements {
		if n := len(resp.GradeMastery); n > 0 && resp.GradeMastery[n-1].GradeID == row.GradeID {
			continue
		}
		g := tallyOf(byGrade, row.GradeID)
		bands := bandsByGrade[row.GradeID]
		if bands == nil {
			bands = zeroCounts(masteryBands)
		}
		summary := GradeMasterySummary{
			GradeID: row.GradeID, GradeName: row.GradeName, LevelOrder: row.LevelOrder,
			AssessedCount: g.n, MasteryDistribution: bands,
		}
		summary.AverageScore, _, _ = g.summary()
		resp.GradeMastery = append(resp.GradeMastery, summary)
	}
	if c.spreads > 0 {
		// Rated on the rounded figure, so the label agrees with the number shown
		resp.ConsistencyScore = round(c.spreadSum/float64(c.spreads), 1)
		resp.ConsistencyRating = stabilityLabel(resp.ConsistencyScore, "High Stability")
	}
}

// appendCohortTrend adds the cohort's month-by-month results.
func appendCohortTrend(resp *InstitutionalAnalyticsResponse, trend []db.GetCohortProgressionRow) {
	for _, row := range trend {
		resp.ProgressionTrend = append(resp.ProgressionTrend, CohortTrendPoint{
			Label:          row.Month.Time.Format("Jan 2006"),
			AverageScore:   row.AverageScore,
			TopDecileScore: row.TopDecileScore,
			StudentCount:   row.StudentCount,
		})
	}
}

// loadAssessment fetches an assessment of the actor's institution, refusing
// teachers one of a course they do not teach there.
func loadAssessment(ctx context.Context, q *db.Queries, actor Actor, id int64) (db.GetAssessmentRow, error) {
	a, err := q.GetAssessment(ctx, db.GetAssessmentParams{ID: id, InstitutionID: actor.InstitutionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrAssessmentNotFound
	}
	if err != nil {
		return a, fmt.Errorf("failed to fetch assessment: %w", err)
	}
	if !canSeeSchool(actor) {
		teaches, err := q.TeacherTeachesCourse(ctx, db.TeacherTeachesCourseParams{
			InstitutionID:  actor.InstitutionID,
			AcademicTermID: a.AcademicTermID,
			GradeID:        a.GradeID,
			SectionID:      a.SectionID,
			CourseID:       a.CourseID,
			TeacherID:      actor.UserID,
		})
		if err != nil {
			return a, fmt.Errorf("failed to check teaching assignment: %w", err)
		}
		if !teaches {
			return a, ErrNotAssigned
		}
	}
	return a, nil
}

// loadManagedAssessment fetches an assessment the actor may change. A teacher
// must teach its course in every section it is for, not just one of them.
func loadManagedAssessment(ctx context.Context, q *db.Queries, actor Actor, id int64) (db.GetAssessmentRow, error) {
	a, err := loadAssessment(ctx, q, actor, id)
	if err != nil {
		return a, err
	}
	if !canSeeSchool(actor) && !a.SectionID.Valid {
		if err := checkTeachesWholeGrade(ctx, q, actor, a.AcademicTermID, a.GradeID, a.CourseID); err != nil {
			return a, err
		}
	}
	return a, nil
}

// checkTeachesWholeGrade refuses a teacher who does not teach the course in
// every active section of the grade.
func checkTeachesWholeGrade(ctx context.Context, q *db.Queries, actor Actor, termID, gradeID, courseID int32) error {
	teaches, err := q.TeacherTeachesWholeGrade(ctx, db.TeacherTeachesWholeGradeParams{
		InstitutionID:  actor.InstitutionID,
		AcademicTermID: termID,
		GradeID:        gradeID,
		CourseID:       courseID,
		TeacherID:      actor.UserID,
	})
	if err != nil {
		return fmt.Errorf("failed to check teaching assignments: %w", err)
	}
	if !teaches {
		return ErrGradeWideNotAllowed
	}
	return nil
}

func checkDateInTerm(term db.GetGradebookTermRow, date time.Time) error {
	if date.Before(term.StartDate.Time) || date.After(term.EndDate.Time) {
		return fmt.Errorf("%w (%s runs %s to %s)", ErrDateOutsideTerm, term.Name,
			term.StartDate.Time.Format(dateLayout), term.EndDate.Time.Format(dateLayout))
	}
	return nil
}

// summarizeOverall totals a report card's subjects, leaving out those with no
// standing. The overall percentage and GPA weigh each subject by its credits
// (1 when none are set), so a subject counts the same however many marks its
// assessments are out of.
func summarizeOverall(resp *StudentReportCardResponse) {
	var weightedPct, credits, points float64
	for _, sub := range resp.Subjects {
		if sub.Excused {
			continue
		}
		resp.TotalMarks += sub.MarksObtained
		resp.MaxMarks += sub.TotalMarks
		weight := sub.Credits
		if weight <= 0 {
			weight = 1
		}
		credits += weight
		weightedPct += weight * sub.Percentage
		points += weight * sub.GradePoint
	}
	resp.TotalMarks = round(resp.TotalMarks, 2)
	resp.MaxMarks = round(resp.MaxMarks, 2)
	if credits > 0 {
		resp.Percentage = round(weightedPct/credits, 1)
		resp.OverallGrade = DeriveGrade(resp.Percentage, 100)
		resp.GPA = round(points/credits, 2)
	}
}

// summarizeSubjects folds a student's results, grouped by course in the order
// given, into one standing per course. Each assessment counts by its weight
// and an absence counts as zero; an excused absence is left out altogether,
// and a course with nothing else is Excused. A course is passed when its
// percentage reaches its assessments' pass marks weighed the same way.
func summarizeSubjects(rows []db.GetStudentReportCardRow) []SubjectResultItem {
	type acc struct {
		item     SubjectResultItem
		weighted float64 // Σ weight × obtained / total
		weights  float64 // Σ weight
		// Σ weight × passing / total: the pass mark weighed as the score is
		weightedPassing float64
	}
	var order []int32
	byCourse := map[int32]*acc{}
	for _, row := range rows {
		a := byCourse[row.CourseID]
		if a == nil {
			a = &acc{item: SubjectResultItem{
				CourseID:    row.CourseID,
				CourseName:  row.CourseName,
				CourseCode:  row.CourseCode,
				Credits:     row.Credits,
				Assessments: []AssessmentResultItem{},
			}}
			byCourse[row.CourseID] = a
			order = append(order, row.CourseID)
		}
		marks := optFloat(row.MarksObtained)
		if !row.IsExcused {
			var obtained float64
			if marks != nil {
				obtained = *marks
			}
			a.weighted += row.WeightPercentage * obtained / row.TotalMarks
			a.weights += row.WeightPercentage
			a.weightedPassing += row.WeightPercentage * row.PassingMarks / row.TotalMarks
			a.item.MarksObtained += obtained
			a.item.TotalMarks += row.TotalMarks
		}
		// Rows come newest first: only the latest assessment's remark stands for
		// the subject, so an old remark never reads as current
		if len(a.item.Assessments) == 0 && row.Remarks != "" {
			a.item.Remarks, a.item.RemarksAssessment = row.Remarks, row.AssessmentTitle
		}
		a.item.Assessments = append(a.item.Assessments, AssessmentResultItem{
			AssessmentID:     row.AssessmentID,
			Title:            row.AssessmentTitle,
			AssessmentType:   AssessmentType(row.AssessmentType),
			AssessmentDate:   row.AssessmentDate.Time.Format(dateLayout),
			MarksObtained:    marks,
			TotalMarks:       row.TotalMarks,
			WeightPercentage: row.WeightPercentage,
			IsAbsent:         row.IsAbsent,
			IsExcused:        row.IsExcused,
			Grade:            row.Grade,
			Remarks:          row.Remarks,
		})
	}

	subjects := make([]SubjectResultItem, 0, len(order))
	for _, id := range order {
		a := byCourse[id]
		item := a.item
		if a.weights == 0 {
			item.Excused = true
			subjects = append(subjects, item)
			continue
		}
		item.MarksObtained = round(item.MarksObtained, 2)
		item.TotalMarks = round(item.TotalMarks, 2)
		item.Percentage = round(a.weighted*100/a.weights, 1)
		item.Grade = DeriveGrade(item.Percentage, 100)
		item.GradePoint = GradePoint(item.Grade)
		// Compared on the same rounding as the percentage shown
		item.Passed = item.Percentage >= round(a.weightedPassing*100/a.weights, 1)
		subjects = append(subjects, item)
	}
	return subjects
}

// missingResults says how many students still have nothing recorded: "2
// students have nothing recorded". A grade-wide assessment also names the
// sections they are in, as every section of the grade must be marked.
func missingResults(bySection []db.CountUnrecordedResultsBySectionRow, gradeWide bool) string {
	var total int64
	parts := make([]string, 0, len(bySection))
	for _, row := range bySection {
		total += row.Missing
		name := row.ClassName
		if name == "" {
			name = "no section"
		}
		parts = append(parts, fmt.Sprintf("%s: %d", name, row.Missing))
	}
	noun := "students have"
	if total == 1 {
		noun = "student has"
	}
	msg := fmt.Sprintf("%d %s nothing recorded", total, noun)
	if gradeWide {
		msg = fmt.Sprintf("a grade-wide assessment needs every section of the grade marked, and %s (%s)", msg, strings.Join(parts, ", "))
	}
	return msg
}

// passedResult is whether a result reached the pass mark: an absence did not,
// and an excused absence, or no result yet, is no judgement (nil).
func passedResult(marks *float64, absent, excused bool, passing float64) *bool {
	var passed bool
	switch {
	case excused:
		return nil
	case marks != nil:
		passed = *marks >= passing
	case !absent:
		return nil
	}
	return &passed
}

// computeMetrics sums up a roster's results; percentages are of those who sat it.
func computeMetrics(students []RosterStudent, total, passing float64) GradebookMetrics {
	m := GradebookMetrics{TotalStudents: len(students), GradeDistribution: map[string]int{}}
	var sum, hi, lo float64
	var passed int
	for _, st := range students {
		switch {
		case st.IsAbsent:
			m.Absent++
		case st.MarksObtained != nil:
			pct := *st.MarksObtained * 100 / total
			if m.Graded == 0 || pct > hi {
				hi = pct
			}
			if m.Graded == 0 || pct < lo {
				lo = pct
			}
			sum += pct
			m.Graded++
			if *st.MarksObtained >= passing {
				passed++
			}
			m.GradeDistribution[st.Grade]++
		default:
			m.Pending++
		}
	}
	if m.Graded > 0 {
		avg, high, low := round(sum/float64(m.Graded), 1), round(hi, 1), round(lo, 1)
		rate := round(float64(passed)*100/float64(m.Graded), 1)
		m.Average, m.Highest, m.Lowest, m.PassingRate = &avg, &high, &low, &rate
	}
	return m
}

func toAssessmentItem(a db.GetAssessmentRow) AssessmentItem {
	item := AssessmentItem{
		ID:               a.ID,
		AcademicTermID:   a.AcademicTermID,
		GradeID:          a.GradeID,
		GradeName:        a.GradeName,
		ClassName:        a.ClassName,
		SectionName:      a.SectionName,
		CourseID:         a.CourseID,
		CourseName:       a.CourseName,
		CourseCode:       a.CourseCode,
		Title:            a.Title,
		AssessmentType:   AssessmentType(a.AssessmentType),
		TotalMarks:       a.TotalMarks,
		PassingMarks:     a.PassingMarks,
		WeightPercentage: a.WeightPercentage,
		AssessmentDate:   a.AssessmentDate.Time.Format(dateLayout),
		Status:           a.Status,
	}
	if a.SectionID.Valid {
		item.SectionID = &a.SectionID.Int64
	}
	return item
}

// teacherFilter limits a query to what the actor teaches, unless they oversee
// the whole school's gradebook.
func teacherFilter(actor Actor) pgtype.Int8 {
	if canSeeSchool(actor) {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: actor.UserID, Valid: true}
}

func optFloat(v pgtype.Numeric) *float64 {
	f, err := v.Float64Value()
	if err != nil || !f.Valid {
		return nil
	}
	return &f.Float64
}

// isCheckViolation reports whether err is a CHECK constraint (or trigger) violation.
func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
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

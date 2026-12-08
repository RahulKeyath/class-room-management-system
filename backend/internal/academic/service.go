package academic

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

const dateLayout = "2006-01-02"

var (
	// ErrNotFound is returned when a term is missing or belongs to another institution.
	ErrNotFound = errors.New("not found")
	// ErrConflict is returned when a create or update violates a uniqueness rule.
	ErrConflict = errors.New("conflicts with an existing record")
	// ErrArchivedTerm is returned when an archived term is made current or given new sections.
	ErrArchivedTerm = errors.New("term is archived")
	// ErrInvalidReference is returned when a referenced record is not part of the caller's institution.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrGradeHasSections is returned when a grade with sections is deleted without force.
	ErrGradeHasSections = errors.New("grade has active class sections")
	// ErrSectionHasEnrolments is returned when a section with students is deleted without force.
	ErrSectionHasEnrolments = errors.New("section has enrolled students")
	// ErrSectionHasAssessments is returned when a section with assessments is deleted, even with
	// force, so that no student's results are lost with it.
	ErrSectionHasAssessments = errors.New("section has assessments; delete them from the gradebook first")
)

// Service encapsulates the business logic for the academic structure. Every
// method is scoped to the institution it is given, which handlers take from the
// authenticated token and never from the request.
type Service struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewService creates a new academic service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

// SeedDefaults gives institutions without terms or grades the standard academic year and Grades 1-12.
func (s *Service) SeedDefaults(ctx context.Context) error {
	return seedDefaults(ctx, s.q, pgtype.Int4{})
}

// SeedInstitutionDefaults gives one institution the default academic year and
// grades within tx, so a newly registered institution is usable at once.
func (s *Service) SeedInstitutionDefaults(ctx context.Context, tx pgx.Tx, institutionID int32) error {
	return seedDefaults(ctx, s.q.WithTx(tx), pgtype.Int4{Int32: institutionID, Valid: true})
}

// seedDefaults seeds the default term and grades into the institution, or
// into every institution without them when none is given.
func seedDefaults(ctx context.Context, q *db.Queries, institutionID pgtype.Int4) error {
	term := defaultTerm
	term.InstitutionID = institutionID
	if err := q.SeedDefaultAcademicTerm(ctx, term); err != nil {
		return fmt.Errorf("failed to seed default term: %w", err)
	}
	if err := q.SeedDefaultGrades(ctx, db.SeedDefaultGradesParams{GradeCount: defaultGradeCount, InstitutionID: institutionID}); err != nil {
		return fmt.Errorf("failed to seed default grades: %w", err)
	}
	return nil
}

// ListTerms retrieves the institution's terms, most recent first.
func (s *Service) ListTerms(ctx context.Context, institutionID int32) ([]TermResponse, error) {
	rows, err := s.q.ListAcademicTerms(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list terms: %w", err)
	}
	terms := make([]TermResponse, 0, len(rows))
	for _, row := range rows {
		terms = append(terms, toTermResponse(db.GetAcademicTermRow(row)))
	}
	return terms, nil
}

// CreateTerm creates a term; a new current term takes over from the previous one.
func (s *Service) CreateTerm(ctx context.Context, institutionID int32, req CreateTermRequest, start, end pgtype.Date) (*TermResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	if req.IsCurrent {
		if err := q.ClearCurrentAcademicTerm(ctx, institutionID); err != nil {
			return nil, fmt.Errorf("failed to clear current term: %w", err)
		}
	}
	row, err := q.CreateAcademicTerm(ctx, db.CreateAcademicTermParams{
		InstitutionID: institutionID,
		Name:          req.Name,
		Code:          req.Code,
		StartDate:     start,
		EndDate:       end,
		IsCurrent:     req.IsCurrent,
		Status:        req.Status,
	})
	if err != nil {
		return nil, mapWriteError("failed to create term", err)
	}
	summary := fmt.Sprintf("Created term %s", row.Name)
	if row.IsCurrent {
		summary += " as the current term"
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.term.created",
		ResourceType:  "term",
		ResourceID:    audit.ID(row.ID),
		ResourceLabel: row.Name,
		Summary:       summary,
		Metadata: map[string]any{
			"code":       row.Code,
			"start_date": req.StartDate,
			"end_date":   req.EndDate,
			"is_current": row.IsCurrent,
			"status":     row.Status,
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit term", err)
	}
	term := toTermResponse(db.GetAcademicTermRow(row))
	return &term, nil
}

// SetCurrentTerm makes the term the institution's only current term.
func (s *Service) SetCurrentTerm(ctx context.Context, institutionID, termID int32) (*TermResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	existing, err := q.GetAcademicTerm(ctx, db.GetAcademicTermParams{InstitutionID: institutionID, ID: termID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch term: %w", err)
	}
	if existing.Status == "archived" {
		return nil, ErrArchivedTerm
	}

	if err := q.ClearCurrentAcademicTerm(ctx, institutionID); err != nil {
		return nil, fmt.Errorf("failed to clear current term: %w", err)
	}
	row, err := q.SetCurrentAcademicTerm(ctx, db.SetCurrentAcademicTermParams{InstitutionID: institutionID, ID: termID})
	if err != nil {
		return nil, mapWriteError("failed to set current term", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.term.activated",
		ResourceType:  "term",
		ResourceID:    audit.ID(row.ID),
		ResourceLabel: row.Name,
		Summary:       fmt.Sprintf("Made %s the current term", row.Name),
		Changes:       audit.Changes{}.Set("is_current", existing.IsCurrent, row.IsCurrent),
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit current term", err)
	}
	term := toTermResponse(db.GetAcademicTermRow(row))
	return &term, nil
}

// ListGrades retrieves the institution's grades in level order.
func (s *Service) ListGrades(ctx context.Context, institutionID int32) ([]GradeResponse, error) {
	rows, err := s.q.ListGrades(ctx, institutionID)
	if err != nil {
		return nil, fmt.Errorf("failed to list grades: %w", err)
	}
	grades := make([]GradeResponse, 0, len(rows))
	for _, row := range rows {
		grades = append(grades, toGradeResponse(row))
	}
	return grades, nil
}

// CreateGrade creates a grade level.
func (s *Service) CreateGrade(ctx context.Context, institutionID int32, req CreateGradeRequest) (*GradeResponse, error) {
	var grade GradeResponse
	err := s.inTx(ctx, func(q *db.Queries) error {
		row, err := q.CreateGrade(ctx, db.CreateGradeParams{
			InstitutionID: institutionID,
			Name:          req.Name,
			Code:          req.Code,
			LevelOrder:    req.LevelOrder,
			Curriculum:    req.Curriculum,
			Description:   pgtype.Text{String: req.Description, Valid: true},
		})
		if err != nil {
			return mapWriteError("failed to create grade", err)
		}
		grade = toGradeResponse(row)
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: institutionID,
			Category:      audit.CategoryAcademics,
			Action:        "academic.grade.created",
			ResourceType:  "grade",
			ResourceID:    audit.ID(row.ID),
			ResourceLabel: row.Name,
			Summary:       fmt.Sprintf("Created grade %s (%s)", row.Name, row.Code),
			Metadata:      map[string]any{"code": row.Code, "level_order": row.LevelOrder, "curriculum": row.Curriculum},
		})
	})
	if err != nil {
		return nil, err
	}
	return &grade, nil
}

// ListSections retrieves the institution's sections, optionally for one term.
func (s *Service) ListSections(ctx context.Context, institutionID int32, termID *int32) ([]SectionResponse, error) {
	params := db.ListSectionsWithDetailsParams{InstitutionID: int4(institutionID)}
	if termID != nil {
		params.TermID = int4(*termID)
	}
	rows, err := s.q.ListSectionsWithDetails(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to list sections: %w", err)
	}
	sections := make([]SectionResponse, 0, len(rows))
	for _, row := range rows {
		sections = append(sections, toSectionResponse(row))
	}
	return sections, nil
}

// CreateSection creates a class section. The foreign keys cannot tell tenants
// apart, so the term, grade and teacher are each checked against the institution.
func (s *Service) CreateSection(ctx context.Context, institutionID int32, req CreateSectionRequest) (*SectionResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	term, err := q.GetAcademicTerm(ctx, db.GetAcademicTermParams{InstitutionID: institutionID, ID: req.AcademicTermID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: academic_term_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch term: %w", err)
	}
	if term.Status == "archived" {
		return nil, ErrArchivedTerm
	}

	grade, err := q.GetGrade(ctx, db.GetGradeParams{InstitutionID: institutionID, ID: req.GradeID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: grade_id is not part of this institution", ErrInvalidReference)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch grade: %w", err)
	}

	row := db.ListSectionsWithDetailsRow{GradeName: grade.Name, GradeCode: grade.Code, LevelOrder: grade.LevelOrder}
	if err := setTeacher(ctx, q, institutionID, req.TeacherID, &row); err != nil {
		return nil, err
	}

	name := req.Name
	if name == "" {
		name = sectionDisplayName(grade.Name, req.SectionName)
	}
	params := db.CreateSectionParams{
		InstitutionID:  int4(institutionID),
		AcademicTermID: int4(req.AcademicTermID),
		GradeID:        int4(req.GradeID),
		Name:           name,
		SectionName:    req.SectionName,
		RoomNumber:     req.RoomNumber,
		Capacity:       req.Capacity,
		Status:         req.Status,
	}
	if req.TeacherID != nil {
		params.TeacherID = pgtype.Int8{Int64: *req.TeacherID, Valid: true}
	}
	created, err := q.CreateSection(ctx, params)
	if err != nil {
		return nil, mapWriteError("failed to create section", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.section.created",
		ResourceType:  "section",
		ResourceID:    audit.ID(created.ID),
		ResourceLabel: created.Name,
		Summary:       fmt.Sprintf("Created section %s in %s", created.Name, term.Name),
		Metadata: map[string]any{
			"academic_term_id": req.AcademicTermID,
			"grade_id":         req.GradeID,
			"teacher_id":       req.TeacherID,
			"capacity":         created.Capacity,
			"room_number":      created.RoomNumber,
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit section", err)
	}

	row.ID = created.ID
	row.AcademicTermID = created.AcademicTermID
	row.GradeID = created.GradeID
	row.Name = created.Name
	row.SectionName = created.SectionName
	row.RoomNumber = created.RoomNumber
	row.Capacity = created.Capacity
	row.Status = created.Status
	row.TeacherID = created.TeacherID
	section := toSectionResponse(row)
	return &section, nil
}

// UpdateGrade replaces a grade level's details.
func (s *Service) UpdateGrade(ctx context.Context, institutionID, gradeID int32, req UpdateGradeRequest) (*GradeResponse, error) {
	var grade GradeResponse
	err := s.inTx(ctx, func(q *db.Queries) error {
		before, err := q.GetGrade(ctx, db.GetGradeParams{InstitutionID: institutionID, ID: gradeID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("failed to fetch grade: %w", err)
		}
		row, err := q.UpdateGrade(ctx, db.UpdateGradeParams{
			InstitutionID: institutionID,
			ID:            gradeID,
			Name:          req.Name,
			Code:          req.Code,
			LevelOrder:    req.LevelOrder,
			Curriculum:    req.Curriculum,
			Description:   pgtype.Text{String: req.Description, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return mapWriteError("failed to update grade", err)
		}
		grade = toGradeResponse(row)
		return audit.LogTx(ctx, q, audit.Event{
			InstitutionID: institutionID,
			Category:      audit.CategoryAcademics,
			Action:        "academic.grade.updated",
			ResourceType:  "grade",
			ResourceID:    audit.ID(row.ID),
			ResourceLabel: row.Name,
			Summary:       fmt.Sprintf("Updated grade %s", row.Name),
			Changes: audit.Changes{}.
				Set("name", before.Name, row.Name).
				Set("code", before.Code, row.Code).
				Set("level_order", before.LevelOrder, row.LevelOrder).
				Set("curriculum", before.Curriculum, row.Curriculum).
				Set("description", before.Description.String, row.Description.String),
		})
	})
	if err != nil {
		return nil, err
	}
	return &grade, nil
}

// DeleteGrade removes a grade level. Its sections in every term go with it, so
// unless forced a grade that still has sections is refused.
func (s *Service) DeleteGrade(ctx context.Context, institutionID, gradeID int32, force bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	grade, err := q.GetGrade(ctx, db.GetGradeParams{InstitutionID: institutionID, ID: gradeID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to fetch grade: %w", err)
	}
	sections, err := q.CountSectionsForGrade(ctx, db.CountSectionsForGradeParams{InstitutionID: int4(institutionID), GradeID: int4(gradeID)})
	if err != nil {
		return fmt.Errorf("failed to count sections: %w", err)
	}
	if !force && sections > 0 {
		return ErrGradeHasSections
	}
	deleted, err := q.DeleteGrade(ctx, db.DeleteGradeParams{InstitutionID: institutionID, ID: gradeID})
	if err != nil {
		return fmt.Errorf("failed to delete grade: %w", err)
	}
	if deleted == 0 {
		return ErrNotFound
	}
	severity := audit.SeverityInfo
	if sections > 0 {
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.grade.deleted",
		Severity:      severity,
		ResourceType:  "grade",
		ResourceID:    audit.ID(gradeID),
		ResourceLabel: grade.Name,
		Summary:       fmt.Sprintf("Deleted grade %s", grade.Name),
		Metadata:      map[string]any{"force": force, "sections_deleted": sections, "code": grade.Code},
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit grade deletion: %w", err)
	}
	return nil
}

// UpdateSection replaces a section's details and rebuilds its display name from
// the grade it belongs to.
func (s *Service) UpdateSection(ctx context.Context, institutionID int32, sectionID int64, req UpdateSectionRequest) (*SectionResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	before, err := q.GetSectionForUpdate(ctx, db.GetSectionForUpdateParams{InstitutionID: int4(institutionID), ID: sectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}
	grade, err := q.GetSectionGrade(ctx, db.GetSectionGradeParams{InstitutionID: int4(institutionID), ID: sectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to fetch section: %w", err)
	}

	row := db.ListSectionsWithDetailsRow{GradeName: grade.Name, GradeCode: grade.Code, LevelOrder: grade.LevelOrder}
	if err := setTeacher(ctx, q, institutionID, req.TeacherID, &row); err != nil {
		return nil, err
	}

	params := db.UpdateSectionParams{
		InstitutionID: int4(institutionID),
		ID:            sectionID,
		SectionName:   req.SectionName,
		Name:          sectionDisplayName(grade.Name, req.SectionName),
		RoomNumber:    req.RoomNumber,
		Capacity:      req.Capacity,
		Status:        req.Status,
	}
	if req.TeacherID != nil {
		params.TeacherID = pgtype.Int8{Int64: *req.TeacherID, Valid: true}
	}
	updated, err := q.UpdateSection(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, mapWriteError("failed to update section", err)
	}
	enrolled, err := q.CountEnrolmentsForSection(ctx, sectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to count enrolments: %w", err)
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.section.updated",
		ResourceType:  "section",
		ResourceID:    audit.ID(sectionID),
		ResourceLabel: updated.Name,
		Summary:       fmt.Sprintf("Updated section %s", updated.Name),
		Changes: audit.Changes{}.
			Set("name", before.Name, updated.Name).
			Set("room_number", before.RoomNumber, updated.RoomNumber).
			Set("capacity", before.Capacity, updated.Capacity).
			Set("teacher_id", optionalID(before.TeacherID), optionalID(updated.TeacherID)).
			Set("status", before.Status, updated.Status),
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapWriteError("failed to commit section", err)
	}

	row.ID = updated.ID
	row.AcademicTermID = updated.AcademicTermID
	row.GradeID = updated.GradeID
	row.Name = updated.Name
	row.SectionName = updated.SectionName
	row.RoomNumber = updated.RoomNumber
	row.Capacity = updated.Capacity
	row.Status = updated.Status
	row.TeacherID = updated.TeacherID
	row.EnrolledCount = enrolled
	section := toSectionResponse(row)
	return &section, nil
}

// DeleteSection removes a class section. Its enrolments go with it, so unless
// forced a section that still has students is refused.
func (s *Service) DeleteSection(ctx context.Context, institutionID int32, sectionID int64, force bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	// Enrolments are counted by class id alone, so ownership is checked first
	section, err := q.GetSectionForUpdate(ctx, db.GetSectionForUpdateParams{InstitutionID: int4(institutionID), ID: sectionID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("failed to fetch section: %w", err)
	}
	enrolled, err := q.CountEnrolmentsForSection(ctx, sectionID)
	if err != nil {
		return fmt.Errorf("failed to count enrolments: %w", err)
	}
	if !force && enrolled > 0 {
		return ErrSectionHasEnrolments
	}
	deleted, err := q.DeleteSection(ctx, db.DeleteSectionParams{InstitutionID: int4(institutionID), ID: sectionID})
	// Assessments hold on to their section (ON DELETE NO ACTION)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "assessments_section_id_fkey" {
		return ErrSectionHasAssessments
	}
	if err != nil {
		return fmt.Errorf("failed to delete section: %w", err)
	}
	if deleted == 0 {
		return ErrNotFound
	}
	severity := audit.SeverityInfo
	if enrolled > 0 {
		severity = audit.SeverityWarning
	}
	if err := audit.LogTx(ctx, q, audit.Event{
		InstitutionID: institutionID,
		Category:      audit.CategoryAcademics,
		Action:        "academic.section.deleted",
		Severity:      severity,
		ResourceType:  "section",
		ResourceID:    audit.ID(sectionID),
		ResourceLabel: section.Name,
		Summary:       fmt.Sprintf("Deleted section %s", section.Name),
		Metadata:      map[string]any{"force": force, "enrolments_removed": enrolled},
	}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit section deletion: %w", err)
	}
	return nil
}

// setTeacher fills in the section's class teacher, checking they are an active
// teacher of the institution since the foreign key cannot tell tenants apart.
func setTeacher(ctx context.Context, q *db.Queries, institutionID int32, teacherID *int64, row *db.ListSectionsWithDetailsRow) error {
	if teacherID == nil {
		return nil
	}
	teacher, err := q.GetInstitutionTeacher(ctx, db.GetInstitutionTeacherParams{InstitutionID: int4(institutionID), ID: *teacherID})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: teacher_id is not an active teacher of this institution", ErrInvalidReference)
	}
	if err != nil {
		return fmt.Errorf("failed to fetch teacher: %w", err)
	}
	row.TeacherName = pgtype.Text{String: teacher.FullName, Valid: true}
	row.TeacherEmail = pgtype.Text{String: teacher.Email, Valid: true}
	return nil
}

func optionalID(v pgtype.Int8) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// inTx runs fn in a transaction, committing when it succeeds.
func (s *Service) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return mapWriteError("failed to commit", err)
	}
	return nil
}

func sectionDisplayName(gradeName, sectionName string) string {
	return gradeName + " - Section " + sectionName
}

// ListTeachers retrieves the institution's active teachers.
func (s *Service) ListTeachers(ctx context.Context, institutionID int32) ([]TeacherResponse, error) {
	rows, err := s.q.ListInstitutionTeachers(ctx, int4(institutionID))
	if err != nil {
		return nil, fmt.Errorf("failed to list teachers: %w", err)
	}
	teachers := make([]TeacherResponse, 0, len(rows))
	for _, row := range rows {
		teachers = append(teachers, TeacherResponse(row))
	}
	return teachers, nil
}

// Overview builds the institution's academic hierarchy for the given term. Without
// a term it uses the current term, falling back to the most recent one.
func (s *Service) Overview(ctx context.Context, institutionID int32, termID *int32) (*AcademicOverviewResponse, error) {
	terms, err := s.ListTerms(ctx, institutionID)
	if err != nil {
		return nil, err
	}
	current, selected, err := selectTerm(terms, termID)
	if err != nil {
		return nil, err
	}
	grades, err := s.ListGrades(ctx, institutionID)
	if err != nil {
		return nil, err
	}

	sections := []SectionResponse{}
	if selected != nil {
		sections, err = s.ListSections(ctx, institutionID, &selected.ID)
		if err != nil {
			return nil, err
		}
	}
	return &AcademicOverviewResponse{
		CurrentTerm:  current,
		SelectedTerm: selected,
		Terms:        terms,
		Grades:       groupSections(grades, sections),
	}, nil
}

// selectTerm returns the current term and the term the overview should show.
func selectTerm(terms []TermResponse, termID *int32) (current, selected *TermResponse, err error) {
	for i := range terms {
		if terms[i].IsCurrent {
			current = &terms[i]
		}
		if termID != nil && terms[i].ID == *termID {
			selected = &terms[i]
		}
	}
	switch {
	case termID != nil && selected == nil:
		return nil, nil, ErrNotFound
	case selected != nil:
		return current, selected, nil
	case current != nil:
		return current, current, nil
	case len(terms) > 0:
		return nil, &terms[0], nil
	}
	return nil, nil, nil
}

// groupSections maps sections under their grades, keeping grades without sections.
func groupSections(grades []GradeResponse, sections []SectionResponse) []GradeOverview {
	byGrade := make(map[int32][]SectionResponse, len(grades))
	for _, section := range sections {
		byGrade[section.GradeID] = append(byGrade[section.GradeID], section)
	}
	overview := make([]GradeOverview, 0, len(grades))
	for _, grade := range grades {
		gradeSections := byGrade[grade.ID]
		if gradeSections == nil {
			gradeSections = []SectionResponse{}
		}
		overview = append(overview, GradeOverview{GradeResponse: grade, Sections: gradeSections})
	}
	return overview
}

func mapWriteError(msg string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return fmt.Errorf("%s: %w", msg, err)
}

func int4(v int32) pgtype.Int4 {
	return pgtype.Int4{Int32: v, Valid: true}
}

func toTermResponse(row db.GetAcademicTermRow) TermResponse {
	return TermResponse{
		ID:        row.ID,
		Name:      row.Name,
		Code:      row.Code,
		StartDate: row.StartDate.Time.Format(dateLayout),
		EndDate:   row.EndDate.Time.Format(dateLayout),
		IsCurrent: row.IsCurrent,
		Status:    row.Status,
	}
}

func toGradeResponse(row db.Grade) GradeResponse {
	return GradeResponse{
		ID:          row.ID,
		Name:        row.Name,
		Code:        row.Code,
		LevelOrder:  row.LevelOrder,
		Curriculum:  row.Curriculum,
		Description: row.Description.String,
	}
}

func toSectionResponse(row db.ListSectionsWithDetailsRow) SectionResponse {
	section := SectionResponse{
		ID:             row.ID,
		AcademicTermID: row.AcademicTermID.Int32,
		GradeID:        row.GradeID.Int32,
		Name:           row.Name,
		SectionName:    row.SectionName,
		RoomNumber:     row.RoomNumber,
		Capacity:       row.Capacity,
		Status:         row.Status,
		GradeName:      row.GradeName,
		GradeCode:      row.GradeCode,
		LevelOrder:     row.LevelOrder,
		EnrolledCount:  row.EnrolledCount,
	}
	if row.TeacherID.Valid {
		section.TeacherID = &row.TeacherID.Int64
	}
	if row.TeacherName.Valid {
		section.TeacherName = &row.TeacherName.String
	}
	if row.TeacherEmail.Valid {
		section.TeacherEmail = &row.TeacherEmail.String
	}
	return section
}

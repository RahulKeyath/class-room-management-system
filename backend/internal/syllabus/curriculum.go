package syllabus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// ErrOversightOnly is returned when an account without syllabus oversight asks
// for a blueprint or the section oversight.
var ErrOversightOnly = errors.New("the curriculum and section oversight need syllabus oversight")

// TopicInput is a topic's details once checked: trimmed, defaulted and parsed.
type TopicInput struct {
	Title            string
	Description      string
	EstimatedPeriods int32
	TargetDate       pgtype.Date
}

// requireAdmin refuses an actor who may not author the curriculum.
func requireAdmin(actor Actor) error {
	if !manages(actor) {
		return ErrAdminOnly
	}
	return nil
}

// requireOversight refuses an actor who may not see every section's progress.
func requireOversight(actor Actor) error {
	if !oversees(actor) {
		return ErrOversightOnly
	}
	return nil
}

// GetCurriculum is a term's blueprint coverage (the current term by default)
// and, when a grade and course are both given, that course's blueprint.
func (s *Service) GetCurriculum(ctx context.Context, actor Actor, termID, gradeID, courseID *int32) (*CurriculumResponse, error) {
	if err := requireOversight(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.read(ctx, func(q *db.Queries) error {
		term, err := resolveTerm(ctx, q, actor.InstitutionID, termID)
		if err != nil {
			return err
		}
		resp, err = curriculum(ctx, q, actor.InstitutionID, term, gradeID, courseID)
		return err
	})
	return resp, err
}

// curriculum builds a CurriculumResponse; see GetCurriculum.
func curriculum(ctx context.Context, q *db.Queries, institutionID int32, term TermSummary, gradeID, courseID *int32) (*CurriculumResponse, error) {
	resp := &CurriculumResponse{Term: term, Units: []BlueprintUnit{}, Coverage: []CoverageItem{}}
	if gradeID != nil {
		grade, err := lookupGrade(ctx, q, institutionID, *gradeID)
		if err != nil {
			return nil, err
		}
		resp.Grade = &grade
	}
	if courseID != nil {
		course, err := lookupCourse(ctx, q, institutionID, *courseID)
		if err != nil {
			return nil, err
		}
		resp.Course = &course
	}

	coverage, err := q.ListTermCurriculumCoverage(ctx, db.ListTermCurriculumCoverageParams{
		InstitutionID: institutionID, AcademicTermID: term.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list curriculum coverage: %w", err)
	}
	for _, c := range coverage {
		resp.Coverage = append(resp.Coverage, CoverageItem(c))
	}
	if resp.Grade == nil || resp.Course == nil {
		return resp, nil
	}

	rows, err := q.GetTermCourseBlueprint(ctx, db.GetTermCourseBlueprintParams{
		InstitutionID: institutionID, AcademicTermID: term.ID, GradeID: *gradeID, CourseID: *courseID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load the curriculum: %w", err)
	}
	for _, row := range rows {
		n := len(resp.Units)
		if n == 0 || resp.Units[n-1].ID != row.UnitID {
			resp.Units = append(resp.Units, BlueprintUnit{
				ID: row.UnitID, Title: row.UnitTitle, Description: row.UnitDescription,
				SortOrder: row.UnitSortOrder, Topics: []BlueprintTopic{},
			})
			n++
		}
		if !row.TopicID.Valid {
			continue
		}
		u := &resp.Units[n-1]
		u.Topics = append(u.Topics, BlueprintTopic{
			ID: row.TopicID.Int64, UnitID: row.UnitID, Title: row.TopicTitle.String,
			Description: row.TopicDescription.String, SortOrder: row.TopicSortOrder.Int32,
			EstimatedPeriods: row.EstimatedPeriods.Int32, TargetDate: optDate(row.TargetDate),
			CompletedSections: row.CompletedSections,
		})
		u.TopicCount++
		u.TotalPeriods += int(row.EstimatedPeriods.Int32)
		resp.TopicCount++
		resp.TotalPeriods += int(row.EstimatedPeriods.Int32)
	}
	resp.SectionCount, err = q.CountActiveGradeSections(ctx, db.CountActiveGradeSectionsParams{
		InstitutionID: institutionID, AcademicTermID: term.ID, GradeID: *gradeID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to count sections: %w", err)
	}
	return resp, nil
}

// scopeCurriculum is the curriculum of one (term, grade, course), as every
// blueprint change answers with.
func scopeCurriculum(ctx context.Context, q *db.Queries, institutionID, termID, gradeID, courseID int32) (*CurriculumResponse, error) {
	term, err := resolveTerm(ctx, q, institutionID, &termID)
	if err != nil {
		return nil, err
	}
	return curriculum(ctx, q, institutionID, term, &gradeID, &courseID)
}

// openTerm is a term named in a request body, which must be one of the
// institution's and not archived.
func openTerm(ctx context.Context, q *db.Queries, institutionID, termID int32) (db.GetSyllabusTermRow, error) {
	t, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: termID, InstitutionID: institutionID})
	if err != nil {
		if errorsIsNoRows(err) {
			return t, fmt.Errorf("%w: academic_term_id is not a term of your institution", ErrInvalidReference)
		}
		return t, fmt.Errorf("failed to fetch term: %w", err)
	}
	return t, checkTermOpen(t.Status)
}

// CreateUnit adds a chapter, last, to a course's blueprint for a grade in a
// term, answering with that blueprint.
func (s *Service) CreateUnit(ctx context.Context, actor Actor, req CreateUnitRequest) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		if _, err := openTerm(ctx, q, actor.InstitutionID, req.AcademicTermID); err != nil {
			return err
		}
		if _, err := lookupGrade(ctx, q, actor.InstitutionID, req.GradeID); err != nil {
			return err
		}
		course, err := lookupCourse(ctx, q, actor.InstitutionID, req.CourseID)
		if err != nil {
			return err
		}
		if course.Status != "active" {
			return fmt.Errorf("%w: %s is archived", ErrInvalidReference, course.Name)
		}
		unit, err := q.CreateSyllabusUnit(ctx, db.CreateSyllabusUnitParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: req.AcademicTermID, GradeID: req.GradeID,
			CourseID: req.CourseID, Title: req.Title, Description: req.Description,
			CreatedByUserID: pgtype.Int8{Int64: actor.UserID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("failed to create chapter: %w", err)
		}
		if err := logCurriculum(ctx, q, actor, "syllabus.unit.created", "syllabus_unit", unit.ID, unit.Title,
			fmt.Sprintf("Added chapter %s to %s", unit.Title, course.Name), nil,
			blueprint(req.AcademicTermID, req.GradeID, req.CourseID)); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, req.AcademicTermID, req.GradeID, req.CourseID)
		return err
	})
	return resp, err
}

// UpdateUnit renames or redescribes a chapter, answering with its blueprint.
func (s *Service) UpdateUnit(ctx context.Context, actor Actor, id int64, req UnitDetails) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		u, err := lookupUnit(ctx, q, actor.InstitutionID, id)
		if err != nil {
			return err
		}
		if err := checkTermOpen(u.TermStatus); err != nil {
			return err
		}
		if _, err := q.UpdateSyllabusUnit(ctx, db.UpdateSyllabusUnitParams{
			ID: id, InstitutionID: actor.InstitutionID, Title: req.Title, Description: req.Description,
		}); err != nil {
			if errorsIsNoRows(err) {
				return ErrUnitNotFound
			}
			return fmt.Errorf("failed to update chapter: %w", err)
		}
		if err := logCurriculum(ctx, q, actor, "syllabus.unit.updated", "syllabus_unit", id, req.Title,
			fmt.Sprintf("Updated chapter %s", req.Title),
			audit.Changes{}.Set("title", u.Title, req.Title).Set("description", u.Description, req.Description),
			blueprint(u.AcademicTermID, u.GradeID, u.CourseID)); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, u.AcademicTermID, u.GradeID, u.CourseID)
		return err
	})
	return resp, err
}

// DeleteUnit deletes a chapter with its topics and every section's progress
// on them, answering with its blueprint; percentages everywhere follow at once.
func (s *Service) DeleteUnit(ctx context.Context, actor Actor, id int64) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		u, err := lookupUnit(ctx, q, actor.InstitutionID, id)
		if err != nil {
			return err
		}
		if err := checkTermOpen(u.TermStatus); err != nil {
			return err
		}
		n, err := q.DeleteSyllabusUnit(ctx, db.DeleteSyllabusUnitParams{ID: id, InstitutionID: actor.InstitutionID})
		if err != nil {
			return fmt.Errorf("failed to delete chapter: %w", err)
		}
		if n == 0 {
			return ErrUnitNotFound
		}
		if err := logCurriculum(ctx, q, actor, "syllabus.unit.deleted", "syllabus_unit", id, u.Title,
			fmt.Sprintf("Deleted chapter %s with its topics and their progress", u.Title), nil,
			blueprint(u.AcademicTermID, u.GradeID, u.CourseID)); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, u.AcademicTermID, u.GradeID, u.CourseID)
		return err
	})
	return resp, err
}

// ReorderUnits numbers a course's chapters in the order given, which must list
// every one of them exactly once.
func (s *Service) ReorderUnits(ctx context.Context, actor Actor, req ReorderUnitsRequest) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		if _, err := openTerm(ctx, q, actor.InstitutionID, req.AcademicTermID); err != nil {
			return err
		}
		current, err := q.LockSyllabusUnitScope(ctx, db.LockSyllabusUnitScopeParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: req.AcademicTermID,
			GradeID: req.GradeID, CourseID: req.CourseID,
		})
		if err != nil {
			return fmt.Errorf("failed to lock chapters: %w", err)
		}
		if err := sameMembers(current, req.UnitIDs, "unit_ids", "chapters of this course"); err != nil {
			return err
		}
		if _, err := q.ReorderSyllabusUnits(ctx, db.ReorderSyllabusUnitsParams{
			InstitutionID: actor.InstitutionID, AcademicTermID: req.AcademicTermID,
			GradeID: req.GradeID, CourseID: req.CourseID, UnitIds: req.UnitIDs,
		}); err != nil {
			return fmt.Errorf("failed to reorder chapters: %w", err)
		}
		metadata := blueprint(req.AcademicTermID, req.GradeID, req.CourseID)
		metadata["unit_ids"] = req.UnitIDs
		if err := logCurriculum(ctx, q, actor, "syllabus.unit.reordered", "syllabus_course", int64(req.CourseID),
			fmt.Sprintf("Course #%d, grade #%d", req.CourseID, req.GradeID),
			fmt.Sprintf("Reordered %d chapters", len(req.UnitIDs)), nil, metadata); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, req.AcademicTermID, req.GradeID, req.CourseID)
		return err
	})
	return resp, err
}

// CreateTopic adds a topic, last, to a chapter, answering with its blueprint.
func (s *Service) CreateTopic(ctx context.Context, actor Actor, unitID int64, in TopicInput) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		u, err := lookupUnit(ctx, q, actor.InstitutionID, unitID)
		if err != nil {
			return err
		}
		if err := checkTermOpen(u.TermStatus); err != nil {
			return err
		}
		if err := checkDateInTerm(in.TargetDate, u.TermStart, u.TermEnd); err != nil {
			return err
		}
		topic, err := q.CreateSyllabusTopic(ctx, db.CreateSyllabusTopicParams{
			InstitutionID: actor.InstitutionID, UnitID: unitID, Title: in.Title, Description: in.Description,
			EstimatedPeriods: in.EstimatedPeriods, TargetDate: in.TargetDate,
		})
		if err != nil {
			if isForeignKeyViolation(err) {
				return ErrUnitNotFound // deleted meanwhile
			}
			return fmt.Errorf("failed to create topic: %w", err)
		}
		metadata := blueprint(u.AcademicTermID, u.GradeID, u.CourseID)
		metadata["unit_id"] = unitID
		metadata["estimated_periods"] = in.EstimatedPeriods
		if err := logCurriculum(ctx, q, actor, "syllabus.topic.created", "syllabus_topic", topic.ID, topic.Title,
			fmt.Sprintf("Added topic %s to chapter %s", topic.Title, u.Title), nil, metadata); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, u.AcademicTermID, u.GradeID, u.CourseID)
		return err
	})
	return resp, err
}

// UpdateTopic changes a topic's details, answering with its blueprint. A new
// weight changes every section's percentages at once.
func (s *Service) UpdateTopic(ctx context.Context, actor Actor, id int64, in TopicInput) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		t, err := lookupTopic(ctx, q, actor.InstitutionID, id)
		if err != nil {
			return err
		}
		if err := checkTermOpen(t.TermStatus); err != nil {
			return err
		}
		if err := checkDateInTerm(in.TargetDate, t.TermStart, t.TermEnd); err != nil {
			return err
		}
		if _, err := q.UpdateSyllabusTopic(ctx, db.UpdateSyllabusTopicParams{
			ID: id, InstitutionID: actor.InstitutionID, Title: in.Title, Description: in.Description,
			EstimatedPeriods: in.EstimatedPeriods, TargetDate: in.TargetDate,
		}); err != nil {
			if errorsIsNoRows(err) {
				return ErrTopicNotFound
			}
			return fmt.Errorf("failed to update topic: %w", err)
		}
		metadata := blueprint(t.AcademicTermID, t.GradeID, t.CourseID)
		metadata["unit_id"] = t.UnitID
		if err := logCurriculum(ctx, q, actor, "syllabus.topic.updated", "syllabus_topic", id, in.Title,
			fmt.Sprintf("Updated topic %s", in.Title),
			audit.Changes{}.
				Set("title", t.Title, in.Title).
				Set("description", t.Description, in.Description).
				Set("estimated_periods", t.EstimatedPeriods, in.EstimatedPeriods).
				Set("target_date", dateString(t.TargetDate), dateString(in.TargetDate)),
			metadata); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, t.AcademicTermID, t.GradeID, t.CourseID)
		return err
	})
	return resp, err
}

// DeleteTopic deletes a topic and every section's progress on it, answering
// with its blueprint.
func (s *Service) DeleteTopic(ctx context.Context, actor Actor, id int64) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		t, err := lookupTopic(ctx, q, actor.InstitutionID, id)
		if err != nil {
			return err
		}
		if err := checkTermOpen(t.TermStatus); err != nil {
			return err
		}
		n, err := q.DeleteSyllabusTopic(ctx, db.DeleteSyllabusTopicParams{ID: id, InstitutionID: actor.InstitutionID})
		if err != nil {
			return fmt.Errorf("failed to delete topic: %w", err)
		}
		if n == 0 {
			return ErrTopicNotFound
		}
		metadata := blueprint(t.AcademicTermID, t.GradeID, t.CourseID)
		metadata["unit_id"] = t.UnitID
		if err := logCurriculum(ctx, q, actor, "syllabus.topic.deleted", "syllabus_topic", id, t.Title,
			fmt.Sprintf("Deleted topic %s and its progress", t.Title), nil, metadata); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, t.AcademicTermID, t.GradeID, t.CourseID)
		return err
	})
	return resp, err
}

// ReorderTopics numbers a chapter's topics in the order given, which must list
// every one of them exactly once.
func (s *Service) ReorderTopics(ctx context.Context, actor Actor, req ReorderTopicsRequest) (*CurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	var resp *CurriculumResponse
	err := s.write(ctx, func(q *db.Queries) error {
		u, err := lookupUnit(ctx, q, actor.InstitutionID, req.UnitID)
		if err != nil {
			return err
		}
		if err := checkTermOpen(u.TermStatus); err != nil {
			return err
		}
		current, err := q.LockSyllabusUnitTopics(ctx, db.LockSyllabusUnitTopicsParams{
			InstitutionID: actor.InstitutionID, UnitID: req.UnitID,
		})
		if err != nil {
			return fmt.Errorf("failed to lock topics: %w", err)
		}
		if err := sameMembers(current, req.TopicIDs, "topic_ids", "topics of this chapter"); err != nil {
			return err
		}
		if _, err := q.ReorderSyllabusTopics(ctx, db.ReorderSyllabusTopicsParams{
			InstitutionID: actor.InstitutionID, UnitID: req.UnitID, TopicIds: req.TopicIDs,
		}); err != nil {
			return fmt.Errorf("failed to reorder topics: %w", err)
		}
		metadata := blueprint(u.AcademicTermID, u.GradeID, u.CourseID)
		metadata["topic_ids"] = req.TopicIDs
		if err := logCurriculum(ctx, q, actor, "syllabus.topic.reordered", "syllabus_unit", req.UnitID, u.Title,
			fmt.Sprintf("Reordered %d topics of chapter %s", len(req.TopicIDs), u.Title), nil, metadata); err != nil {
			return err
		}
		resp, err = scopeCurriculum(ctx, q, actor.InstitutionID, u.AcademicTermID, u.GradeID, u.CourseID)
		return err
	})
	return resp, err
}

// sameMembers checks that a reorder names exactly the ids there are: an id
// that is not one of them is a bad request, one left out means the list
// changed since it was loaded.
func sameMembers(current, requested []int64, field, what string) error {
	have := make(map[int64]bool, len(current))
	for _, id := range current {
		have[id] = true
	}
	for _, id := range requested {
		if !have[id] {
			return fmt.Errorf("%w: %s must only name %s", ErrInvalidReference, field, what)
		}
	}
	if len(requested) != len(current) {
		return ErrOrderChanged
	}
	return nil
}

// CopyCurriculum copies one term's blueprints into another in one
// transaction: every (grade, course) of the source, or of the grade and/or
// course given, that has no chapters in the target yet. Those that do are
// reported as skipped and left alone, so copying again changes nothing.
func (s *Service) CopyCurriculum(ctx context.Context, actor Actor, req CopyCurriculumRequest) (*CopyCurriculumResponse, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	resp := &CopyCurriculumResponse{CopiedCourses: []CopyScope{}, SkippedCourses: []CopyScope{}}
	err := s.write(ctx, func(q *db.Queries) error {
		// Copies into one term run one at a time
		if err := q.LockSyllabusCopyTarget(ctx, req.TargetTermID); err != nil {
			return fmt.Errorf("failed to lock the target term: %w", err)
		}
		source, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: req.SourceTermID, InstitutionID: actor.InstitutionID})
		if err != nil {
			if errorsIsNoRows(err) {
				return fmt.Errorf("%w: source_term_id is not a term of your institution", ErrInvalidReference)
			}
			return fmt.Errorf("failed to fetch source term: %w", err)
		}
		target, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: req.TargetTermID, InstitutionID: actor.InstitutionID})
		if err != nil {
			if errorsIsNoRows(err) {
				return fmt.Errorf("%w: target_term_id is not a term of your institution", ErrInvalidReference)
			}
			return fmt.Errorf("failed to fetch target term: %w", err)
		}
		if err := checkTermOpen(target.Status); err != nil {
			return err
		}
		if req.GradeID != nil {
			if _, err := lookupGrade(ctx, q, actor.InstitutionID, *req.GradeID); err != nil {
				return err
			}
		}
		if req.CourseID != nil {
			if _, err := lookupCourse(ctx, q, actor.InstitutionID, *req.CourseID); err != nil {
				return err
			}
		}

		// Which blueprints will be copied and which skipped, for the report
		sourceCoverage, err := q.ListTermCurriculumCoverage(ctx, db.ListTermCurriculumCoverageParams{InstitutionID: actor.InstitutionID, AcademicTermID: source.ID})
		if err != nil {
			return fmt.Errorf("failed to list source curriculum: %w", err)
		}
		targetCoverage, err := q.ListTermCurriculumCoverage(ctx, db.ListTermCurriculumCoverageParams{InstitutionID: actor.InstitutionID, AcademicTermID: target.ID})
		if err != nil {
			return fmt.Errorf("failed to list target curriculum: %w", err)
		}
		type key struct{ grade, course int32 }
		present := make(map[key]bool, len(targetCoverage))
		for _, c := range targetCoverage {
			present[key{c.GradeID, c.CourseID}] = true
		}
		for _, c := range sourceCoverage {
			if (req.GradeID != nil && c.GradeID != *req.GradeID) || (req.CourseID != nil && c.CourseID != *req.CourseID) {
				continue
			}
			scope := CopyScope{GradeID: c.GradeID, GradeName: c.GradeName, CourseID: c.CourseID, CourseName: c.CourseName, CourseCode: c.CourseCode}
			if present[key{c.GradeID, c.CourseID}] {
				resp.SkippedCourses = append(resp.SkippedCourses, scope)
			} else {
				resp.CopiedCourses = append(resp.CopiedCourses, scope)
			}
		}

		mapping, err := q.CopyTermUnits(ctx, db.CopyTermUnitsParams{
			InstitutionID: actor.InstitutionID, SourceTermID: source.ID, TargetTermID: target.ID,
			GradeID: optInt4(req.GradeID), CourseID: optInt4(req.CourseID),
			CreatedByUserID: pgtype.Int8{Int64: actor.UserID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("failed to copy chapters: %w", err)
		}
		resp.CopiedUnits = int64(len(mapping))
		if len(mapping) == 0 {
			return logCopy(ctx, q, actor, req, source, target, resp)
		}
		params := db.CopyTermTopicsParams{
			InstitutionID: actor.InstitutionID,
			TargetStart:   target.StartDate,
			TargetEnd:     target.EndDate,
			ShiftDays:     int32(target.StartDate.Time.Sub(source.StartDate.Time).Hours() / 24),
		}
		for _, m := range mapping {
			params.SourceUnitIds = append(params.SourceUnitIds, m.SourceUnitID)
			params.NewUnitIds = append(params.NewUnitIds, m.NewUnitID)
		}
		resp.CopiedTopics, err = q.CopyTermTopics(ctx, params)
		if err != nil {
			return fmt.Errorf("failed to copy topics: %w", err)
		}
		return logCopy(ctx, q, actor, req, source, target, resp)
	})
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// blueprint names the (term, grade, course) a curriculum change belongs to.
func blueprint(termID, gradeID, courseID int32) map[string]any {
	return map[string]any{"academic_term_id": termID, "grade_id": gradeID, "course_id": courseID}
}

func dateString(d pgtype.Date) any {
	if !d.Valid {
		return nil
	}
	return d.Time.Format(time.DateOnly)
}

// logCurriculum records a change to a curriculum blueprint.
func logCurriculum(ctx context.Context, q *db.Queries, actor Actor, action, resourceType string, id int64, label, summary string,
	changes audit.Changes, metadata map[string]any) error {
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategorySyllabus,
		Action:        action,
		ResourceType:  resourceType,
		ResourceID:    audit.ID(id),
		ResourceLabel: label,
		Summary:       summary,
		Changes:       changes,
		Metadata:      metadata,
	})
}

// logCopy records a copy of one term's blueprints into another, as one event.
func logCopy(ctx context.Context, q *db.Queries, actor Actor, req CopyCurriculumRequest,
	source, target db.GetSyllabusTermRow, resp *CopyCurriculumResponse) error {
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategorySyllabus,
		Action:        "syllabus.curriculum.copied",
		ResourceType:  "term",
		ResourceID:    audit.ID(target.ID),
		ResourceLabel: target.Name,
		Summary: fmt.Sprintf("Copied %d chapters and %d topics from %s into %s",
			resp.CopiedUnits, resp.CopiedTopics, source.Name, target.Name),
		Metadata: map[string]any{
			"source_term_id":  source.ID,
			"target_term_id":  target.ID,
			"grade_id":        req.GradeID,
			"course_id":       req.CourseID,
			"copied_units":    resp.CopiedUnits,
			"copied_topics":   resp.CopiedTopics,
			"copied_courses":  len(resp.CopiedCourses),
			"skipped_courses": len(resp.SkippedCourses),
		},
	})
}

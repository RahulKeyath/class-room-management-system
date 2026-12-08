package syllabus

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// summaryFilter narrows ListSectionCoursesProgressSummary.
type summaryFilter struct {
	grade, course *int32
	section       *int64
	teacher       *int64
}

func listProgress(ctx context.Context, q *db.Queries, institutionID, termID int32, f summaryFilter) ([]SectionCourseProgress, error) {
	rows, err := q.ListSectionCoursesProgressSummary(ctx, db.ListSectionCoursesProgressSummaryParams{
		InstitutionID: institutionID, AcademicTermID: termID,
		GradeID: optInt4(f.grade), CourseID: optInt4(f.course),
		SectionID: optInt8(f.section), TeacherID: optInt8(f.teacher),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to summarize syllabus progress: %w", err)
	}
	items := make([]SectionCourseProgress, 0, len(rows))
	for _, r := range rows {
		items = append(items, SectionCourseProgress{
			SectionID: r.SectionID, ClassName: r.ClassName, SectionName: r.SectionName, SectionStatus: r.SectionStatus,
			GradeID: r.GradeID, GradeName: r.GradeName,
			CourseID: r.CourseID, CourseName: r.CourseName, CourseCode: r.CourseCode,
			TeacherNames: r.TeacherNames, PeriodsPerWeek: r.PeriodsPerWeek,
			TotalUnits: r.TotalUnits, CompletedUnits: r.CompletedUnits,
			Progress:        NewProgress(int(r.TotalTopics), int(r.CompletedTopics), int(r.TotalPeriods), int(r.CompletedPeriods)),
			LastCompletedAt: optTime(r.LastCompletedAt),
		})
	}
	return items, nil
}

// GetOversight compares how far every active section of a term (the current
// term by default) has got in each of its courses, optionally of one grade
// and/or course.
func (s *Service) GetOversight(ctx context.Context, actor Actor, termID, gradeID, courseID *int32) (*OversightResponse, error) {
	if err := requireOversight(actor); err != nil {
		return nil, err
	}
	var resp *OversightResponse
	err := s.read(ctx, func(q *db.Queries) error {
		term, err := resolveTerm(ctx, q, actor.InstitutionID, termID)
		if err != nil {
			return err
		}
		if gradeID != nil {
			if _, err := lookupGrade(ctx, q, actor.InstitutionID, *gradeID); err != nil {
				return err
			}
		}
		if courseID != nil {
			if _, err := lookupCourse(ctx, q, actor.InstitutionID, *courseID); err != nil {
				return err
			}
		}
		items, err := listProgress(ctx, q, actor.InstitutionID, term.ID, summaryFilter{grade: gradeID, course: courseID})
		if err != nil {
			return err
		}
		resp = &OversightResponse{Term: term, Items: items, Summary: summarize(items)}
		return nil
	})
	return resp, err
}

func summarize(items []SectionCourseProgress) OversightSummary {
	sum := OversightSummary{Pairs: len(items)}
	for _, it := range items {
		switch {
		case it.Progress.TotalTopics == 0:
			sum.NoCurriculum++
			continue
		case it.Progress.Complete():
			sum.Completed++
		case it.Progress.CompletedTopics == 0:
			sum.NotStarted++
		}
		sum.Progress = sum.Progress.Plus(it.Progress)
	}
	return sum
}

// ListTeachingClasses lists the (section, course) pairs of a term (the
// current term by default) the actor teaches, with how far each has got; an
// actor who manages the curriculum gets every pair.
func (s *Service) ListTeachingClasses(ctx context.Context, actor Actor, termID *int32) (*TeachingResponse, error) {
	var filter summaryFilter
	switch {
	case manages(actor):
	case actor.Has(rbac.SyllabusDeliver):
		filter.teacher = &actor.UserID
	default:
		return nil, ErrDeliveryOnly
	}
	var resp *TeachingResponse
	err := s.read(ctx, func(q *db.Queries) error {
		term, err := resolveTerm(ctx, q, actor.InstitutionID, termID)
		if err != nil {
			return err
		}
		classes, err := listProgress(ctx, q, actor.InstitutionID, term.ID, filter)
		if err != nil {
			return err
		}
		resp = &TeachingResponse{Term: term, Classes: classes}
		return nil
	})
	return resp, err
}

// GetSectionCourseSyllabus is a section's checklist for a course: its chapters
// and topics with what the section has covered. An actor with syllabus
// oversight may see any section's; one who delivers the syllabus only those of
// courses they teach there. When termID is given it must be the section's term.
func (s *Service) GetSectionCourseSyllabus(ctx context.Context, actor Actor, sectionID int64, courseID int32, termID *int32) (*SectionSyllabusResponse, error) {
	if !oversees(actor) && !delivers(actor) {
		return nil, ErrDeliveryOnly
	}
	var resp *SectionSyllabusResponse
	err := s.read(ctx, func(q *db.Queries) error {
		sec, err := lookupSection(ctx, q, actor.InstitutionID, sectionID)
		if err != nil {
			return err
		}
		if termID != nil && *termID != sec.AcademicTermID {
			return fmt.Errorf("%w: the section is not in this term", ErrInvalidReference)
		}
		course, err := lookupCourse(ctx, q, actor.InstitutionID, courseID)
		if err != nil {
			return err
		}
		mine := false
		if actor.Has(rbac.SyllabusDeliver) && !manages(actor) {
			if mine, err = teaches(ctx, q, actor, sectionID, courseID); err != nil {
				return err
			}
			if !mine && !oversees(actor) {
				return ErrNotAssigned
			}
		}
		resp, err = sectionSyllabus(ctx, q, actor, sec, course, mine)
		return err
	})
	return resp, err
}

// sectionSyllabus builds a SectionSyllabusResponse; mine says the actor
// teaches the course in the section. It is editable by an actor who manages
// the curriculum, or delivers it and teaches the course there.
func sectionSyllabus(ctx context.Context, q *db.Queries, actor Actor, sec db.GetSyllabusSectionRow, course CourseRef, mine bool) (*SectionSyllabusResponse, error) {
	resp := &SectionSyllabusResponse{
		Term: sectionTerm(sec), Section: sectionRef(sec), Course: course,
		TeacherNames: []string{}, Units: []UnitProgress{},
		CanEdit: (manages(actor) || (actor.Has(rbac.SyllabusDeliver) && mine)) &&
			sec.Status == "active" && sec.TermStatus != "archived",
	}
	summary, err := listProgress(ctx, q, actor.InstitutionID, sec.AcademicTermID,
		summaryFilter{section: &sec.ID, course: &course.ID})
	if err != nil {
		return nil, err
	}
	if len(summary) > 0 {
		resp.TeacherNames, resp.PeriodsPerWeek = summary[0].TeacherNames, summary[0].PeriodsPerWeek
	}
	rows, err := q.GetSectionCourseTopicsWithProgress(ctx, db.GetSectionCourseTopicsWithProgressParams{
		InstitutionID: actor.InstitutionID, SectionID: sec.ID, AcademicTermID: sec.AcademicTermID,
		GradeID: sec.GradeID, CourseID: pgtype.Int4{Int32: course.ID, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load the section's syllabus: %w", err)
	}
	if byCourse := groupUnits(rows); len(byCourse) > 0 {
		resp.Units = byCourse[0].units
	}
	for _, u := range resp.Units {
		resp.Progress = resp.Progress.Plus(u.Progress)
	}
	return resp, nil
}

// courseUnits are one course's chapters, in order.
type courseUnits struct {
	courseID int32
	units    []UnitProgress
}

// groupUnits folds topic rows (ordered by course, chapter and topic) into
// chapters with their progress, course by course.
func groupUnits(rows []db.GetSectionCourseTopicsWithProgressRow) []courseUnits {
	var out []courseUnits
	for _, row := range rows {
		if n := len(out); n == 0 || out[n-1].courseID != row.CourseID {
			out = append(out, courseUnits{courseID: row.CourseID})
		}
		c := &out[len(out)-1]
		if n := len(c.units); n == 0 || c.units[n-1].ID != row.UnitID {
			c.units = append(c.units, UnitProgress{
				ID: row.UnitID, Title: row.UnitTitle, Description: row.UnitDescription,
				SortOrder: row.UnitSortOrder, Topics: []TopicProgress{},
			})
		}
		if !row.TopicID.Valid {
			continue
		}
		u := &c.units[len(c.units)-1]
		periods := int(row.EstimatedPeriods.Int32)
		topic := TopicProgress{
			ID: row.TopicID.Int64, UnitID: row.UnitID, Title: row.TopicTitle.String,
			Description: row.TopicDescription.String, SortOrder: row.TopicSortOrder.Int32,
			EstimatedPeriods: row.EstimatedPeriods.Int32, TargetDate: optDate(row.TargetDate),
			IsCompleted: row.IsCompleted, CompletedAt: optTime(row.CompletedAt),
			CompletedByName: optText(row.CompletedByName), Remarks: row.Remarks,
			UpdatedAt: optTime(row.ProgressUpdatedAt),
		}
		u.Topics = append(u.Topics, topic)
		done := NewProgress(1, 0, periods, 0)
		if topic.IsCompleted {
			done = NewProgress(1, 1, periods, periods)
		}
		u.Progress = u.Progress.Plus(done)
	}
	return out
}

// deliveryTarget checks a progress change against the section: it must be
// one of the institution's, active, in an open term, of the chapter's grade
// and term, and (unless the actor manages the curriculum) one they teach the
// course in.
func deliveryTarget(ctx context.Context, q *db.Queries, actor Actor, sectionID int64, termID, gradeID, courseID int32) (db.GetSyllabusSectionRow, error) {
	sec, err := lookupSection(ctx, q, actor.InstitutionID, sectionID)
	if err != nil {
		return sec, err
	}
	if sec.AcademicTermID != termID || sec.GradeID != gradeID {
		return sec, ErrCurriculumMismatch
	}
	if sec.Status != "active" {
		return sec, ErrSectionArchived
	}
	if err := checkTermOpen(sec.TermStatus); err != nil {
		return sec, err
	}
	if !manages(actor) {
		ok, err := teaches(ctx, q, actor, sectionID, courseID)
		if err != nil {
			return sec, err
		}
		if !ok {
			return sec, ErrNotAssigned
		}
	}
	return sec, nil
}

// SetTopicProgress marks a topic covered (or not) by a section, optionally
// with a teaching note, answering with the section's checklist for the course.
func (s *Service) SetTopicProgress(ctx context.Context, actor Actor, sectionID, topicID int64, isCompleted bool, remarks *string) (*SectionSyllabusResponse, error) {
	if !delivers(actor) {
		return nil, ErrDeliveryOnly
	}
	var resp *SectionSyllabusResponse
	err := s.write(ctx, func(q *db.Queries) error {
		topic, err := lookupTopic(ctx, q, actor.InstitutionID, topicID)
		if err != nil {
			return err
		}
		sec, err := deliveryTarget(ctx, q, actor, sectionID, topic.AcademicTermID, topic.GradeID, topic.CourseID)
		if err != nil {
			return err
		}
		params := db.UpsertTopicProgressParams{
			InstitutionID: actor.InstitutionID, SectionID: sectionID, TopicID: topicID,
			IsCompleted: isCompleted, UserID: actor.UserID,
		}
		if remarks != nil {
			params.Remarks = pgtype.Text{String: *remarks, Valid: true}
		}
		if _, err := q.UpsertTopicProgress(ctx, params); err != nil {
			if isForeignKeyViolation(err) {
				return ErrTopicNotFound // deleted meanwhile
			}
			return fmt.Errorf("failed to record progress: %w", err)
		}
		course, err := lookupCourse(ctx, q, actor.InstitutionID, topic.CourseID)
		if err != nil {
			return err
		}
		if err := logProgress(ctx, q, actor, "syllabus.progress.topic_updated", sec, course, topic.Title, isCompleted, map[string]any{
			"topic_id": topicID, "unit_id": topic.UnitID, "has_remarks": remarks != nil && *remarks != "",
		}); err != nil {
			return err
		}
		// deliveryTarget checked that an actor who does not manage teaches it
		resp, err = sectionSyllabus(ctx, q, actor, sec, course, !manages(actor))
		return err
	})
	return resp, err
}

// SetUnitProgress marks every topic of a chapter covered (or not) by a
// section, answering with the section's checklist for the course.
func (s *Service) SetUnitProgress(ctx context.Context, actor Actor, sectionID, unitID int64, isCompleted bool) (*SectionSyllabusResponse, error) {
	if !delivers(actor) {
		return nil, ErrDeliveryOnly
	}
	var resp *SectionSyllabusResponse
	err := s.write(ctx, func(q *db.Queries) error {
		unit, err := lookupUnit(ctx, q, actor.InstitutionID, unitID)
		if err != nil {
			return err
		}
		sec, err := deliveryTarget(ctx, q, actor, sectionID, unit.AcademicTermID, unit.GradeID, unit.CourseID)
		if err != nil {
			return err
		}
		topics, err := q.UpsertUnitProgress(ctx, db.UpsertUnitProgressParams{
			InstitutionID: actor.InstitutionID, SectionID: sectionID, UnitID: unitID,
			IsCompleted: isCompleted, UserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to record progress: %w", err)
		}
		course, err := lookupCourse(ctx, q, actor.InstitutionID, unit.CourseID)
		if err != nil {
			return err
		}
		if err := logProgress(ctx, q, actor, "syllabus.progress.unit_updated", sec, course, unit.Title, isCompleted, map[string]any{
			"unit_id": unitID, "topics_updated": topics,
		}); err != nil {
			return err
		}
		// deliveryTarget checked that an actor who does not manage teaches it
		resp, err = sectionSyllabus(ctx, q, actor, sec, course, !manages(actor))
		return err
	})
	return resp, err
}

// logProgress records a section's progress on a topic or a whole chapter.
func logProgress(ctx context.Context, q *db.Queries, actor Actor, action string, sec db.GetSyllabusSectionRow,
	course CourseRef, title string, isCompleted bool, metadata map[string]any) error {
	status := "pending"
	if isCompleted {
		status = "completed"
	}
	metadata["section_id"] = sec.ID
	metadata["course_id"] = course.ID
	metadata["status"] = status
	return audit.LogTx(ctx, q, audit.Event{
		InstitutionID: actor.InstitutionID,
		Category:      audit.CategorySyllabus,
		Action:        action,
		ResourceType:  "section",
		ResourceID:    audit.ID(sec.ID),
		ResourceLabel: sec.ClassName,
		Summary:       fmt.Sprintf("Marked %s %s in %s (%s)", title, status, sec.ClassName, course.Name),
		Metadata:      metadata,
	})
}

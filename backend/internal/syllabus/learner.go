package syllabus

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// learner is the student a learner view is for, and where they sit.
type learner struct {
	ref       LearnerRef
	sectionID pgtype.Int8
	wards     []WardItem
}

// resolveLearner finds whose syllabus the actor may see: a student their own
// active profile, whatever student_id says; a parent the child named (which
// must be theirs), else their first child placed in a section.
func resolveLearner(ctx context.Context, q *db.Queries, actor Actor, studentID *int64) (learner, error) {
	switch actor.Role {
	case roleStudent:
		row, err := q.GetLearnerStudentByUser(ctx, db.GetLearnerStudentByUserParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
		if errorsIsNoRows(err) {
			return learner{}, fmt.Errorf("%w: your account has no active student profile", ErrNoLearner)
		}
		if err != nil {
			return learner{}, fmt.Errorf("failed to fetch student profile: %w", err)
		}
		return learner{
			ref:       LearnerRef{ID: row.ID, FullName: row.FullName, AdmissionNumber: row.AdmissionNumber, ClassName: row.ClassName},
			sectionID: row.SectionID,
		}, nil

	case roleParent:
		rows, err := q.ListSyllabusWards(ctx, db.ListSyllabusWardsParams{UserID: actor.UserID, InstitutionID: actor.InstitutionID})
		if err != nil {
			return learner{}, fmt.Errorf("failed to list children: %w", err)
		}
		if len(rows) == 0 {
			return learner{}, fmt.Errorf("%w: no children are linked to your account", ErrNoLearner)
		}
		wards := make([]WardItem, 0, len(rows))
		chosen := -1
		for i, row := range rows {
			wards = append(wards, WardItem{StudentID: row.StudentID, FullName: row.FullName, ClassName: optText(row.ClassName)})
			if studentID != nil && *studentID == row.StudentID {
				chosen = i
			}
		}
		if studentID != nil && chosen < 0 {
			return learner{}, fmt.Errorf("%w: student_id is not one of your children", ErrInvalidReference)
		}
		if chosen < 0 {
			chosen = 0
			for i, row := range rows {
				if row.SectionID.Valid && row.EnrollmentStatus == "active" {
					chosen = i
					break
				}
			}
		}
		row := rows[chosen]
		return learner{
			ref: LearnerRef{
				ID: row.StudentID, FullName: row.FullName, AdmissionNumber: row.AdmissionNumber,
				ClassName: row.ClassName.String,
			},
			sectionID: row.SectionID,
			wards:     wards,
		}, nil
	}
	return learner{}, ErrLearnerOnly
}

// GetLearnerSyllabus is a student's syllabus (a parent's child's): every
// subject of their section with its chapters, topics and how far the section
// has got, and the totals across them.
func (s *Service) GetLearnerSyllabus(ctx context.Context, actor Actor, studentID *int64) (*LearnerSyllabusResponse, error) {
	if actor.Role != roleStudent && actor.Role != roleParent {
		return nil, ErrLearnerOnly
	}
	var resp *LearnerSyllabusResponse
	err := s.read(ctx, func(q *db.Queries) error {
		l, err := resolveLearner(ctx, q, actor, studentID)
		if err != nil {
			return err
		}
		resp = &LearnerSyllabusResponse{Student: l.ref, Wards: l.wards, Subjects: []LearnerSubject{}}
		if !l.sectionID.Valid {
			return nil // not placed in a section yet
		}
		sec, err := lookupSection(ctx, q, actor.InstitutionID, l.sectionID.Int64)
		if err != nil {
			return err
		}
		term, ref := sectionTerm(sec), sectionRef(sec)
		resp.Term, resp.Section = &term, &ref

		subjects, err := listProgress(ctx, q, actor.InstitutionID, sec.AcademicTermID, summaryFilter{section: &sec.ID})
		if err != nil {
			return err
		}
		rows, err := q.GetSectionCourseTopicsWithProgress(ctx, db.GetSectionCourseTopicsWithProgressParams{
			InstitutionID: actor.InstitutionID, SectionID: sec.ID,
			AcademicTermID: sec.AcademicTermID, GradeID: sec.GradeID,
		})
		if err != nil {
			return fmt.Errorf("failed to load the section's syllabus: %w", err)
		}
		units := make(map[int32][]UnitProgress)
		for _, c := range groupUnits(rows) {
			units[c.courseID] = c.units
		}
		for _, sub := range subjects {
			item := LearnerSubject{
				CourseID: sub.CourseID, CourseName: sub.CourseName, CourseCode: sub.CourseCode,
				TeacherNames: sub.TeacherNames, PeriodsPerWeek: sub.PeriodsPerWeek,
				Units: units[sub.CourseID],
			}
			if item.Units == nil {
				item.Units = []UnitProgress{}
			}
			for _, u := range item.Units {
				item.Progress = item.Progress.Plus(u.Progress)
				resp.Summary.TotalUnits++
				if u.Progress.Complete() {
					resp.Summary.CompletedUnits++
				}
			}
			resp.Summary.Progress = resp.Summary.Progress.Plus(item.Progress)
			resp.Subjects = append(resp.Subjects, item)
		}
		resp.Summary.ActiveSubjects = len(resp.Subjects)
		return nil
	})
	return resp, err
}

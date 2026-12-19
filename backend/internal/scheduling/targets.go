package scheduling

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/db"
)

// validateTargets checks every selector names a record of the actor's
// institution, active unless it was already a selector (existing), and, for
// an account without the domain's manage permission, one it teaches.
func validateTargets(ctx context.Context, q *db.Queries, actor Actor, d Domain, targets []TargetRef, existing map[string]bool) error {
	byType := map[string][]int64{}
	for _, t := range targets {
		byType[t.Type] = append(byType[t.Type], t.ID)
	}
	inst := actor.InstitutionID
	for typ, ids := range byType {
		found, err := lookupTargets(ctx, q, inst, typ, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			active, ok := found[id]
			if !ok {
				return badRef("%s %d not found", typ, id)
			}
			if !active && !existing[targetKey(TargetRef{Type: typ, ID: id})] {
				return badRef("%s %d is not active", typ, id)
			}
		}
	}
	if canManage(actor, d) {
		return nil
	}
	if ids := byType[TargetSection]; len(ids) > 0 {
		taught, err := q.FilterTeacherSectionIDs(ctx, db.FilterTeacherSectionIDsParams{
			InstitutionID: inst, SectionIds: ids, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught sections: %w", err)
		}
		if len(taught) != len(ids) {
			return forbidden("you can only schedule for active sections you teach")
		}
	}
	if ids := byType[TargetStudent]; len(ids) > 0 {
		taught, err := q.FilterTeacherStudentIDs(ctx, db.FilterTeacherStudentIDsParams{
			InstitutionID: inst, StudentIds: ids, TeacherUserID: actor.UserID,
		})
		if err != nil {
			return fmt.Errorf("failed to check taught students: %w", err)
		}
		if len(taught) != len(ids) {
			return forbidden("you can only schedule for active students in the sections you teach")
		}
	}
	return nil
}

// lookupTargets is which of the ids of one type the institution has, and
// whether each is active (the announcements' selector checks).
func lookupTargets(ctx context.Context, q *db.Queries, inst int32, typ string, ids []int64) (map[int64]bool, error) {
	found := make(map[int64]bool, len(ids))
	var err error
	switch typ {
	case TargetGrade:
		var rows []db.ValidateInstitutionGradesRow
		rows, err = q.ValidateInstitutionGrades(ctx, db.ValidateInstitutionGradesParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetSection:
		var rows []db.ValidateInstitutionSectionsRow
		rows, err = q.ValidateInstitutionSections(ctx, db.ValidateInstitutionSectionsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetRole:
		var rows []db.ValidateInstitutionRolesRow
		rows, err = q.ValidateInstitutionRoles(ctx, db.ValidateInstitutionRolesParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetStudent:
		var rows []db.ValidateInstitutionStudentsRow
		rows, err = q.ValidateInstitutionStudents(ctx, db.ValidateInstitutionStudentsParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	case TargetUser:
		var rows []db.ValidateInstitutionUsersRow
		rows, err = q.ValidateInstitutionUsers(ctx, db.ValidateInstitutionUsersParams{InstitutionID: inst, Ids: ids})
		for _, r := range rows {
			found[r.ID] = r.Active
		}
	default:
		return nil, badRef("unknown target type %q", typ)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to check %s targets: %w", typ, err)
	}
	return found, nil
}

// replaceTargets makes a booking's selectors exactly targets.
func replaceTargets(ctx context.Context, q *db.Queries, inst int32, id int64, targets []TargetRef) error {
	if err := q.DeleteScheduledEventTargets(ctx, db.DeleteScheduledEventTargetsParams{EventID: id, InstitutionID: inst}); err != nil {
		return fmt.Errorf("failed to clear booking targets: %w", err)
	}
	return insertTargets(ctx, q, inst, id, targets)
}

func insertTargets(ctx context.Context, q *db.Queries, inst int32, id int64, targets []TargetRef) error {
	if len(targets) == 0 {
		return nil
	}
	types := make([]string, len(targets))
	ids := make([]int64, len(targets))
	for i, t := range targets {
		types[i], ids[i] = t.Type, t.ID
	}
	if err := q.InsertScheduledEventTargetsBatch(ctx, db.InsertScheduledEventTargetsBatchParams{
		EventID: id, InstitutionID: inst, TargetTypes: types, TargetIds: ids,
	}); err != nil {
		return fmt.Errorf("failed to save booking targets: %w", err)
	}
	return nil
}

// validateLinks checks a booking's term, course, assessment and supervisor,
// completing them: an assessment's course stands for an absent one, and the
// term covering the booking's local start date for an absent term. What a
// booking already links to (old) is kept even if no longer active. Without
// the domain's manage permission, an assessment the actor set or teaches.
func validateLinks(ctx context.Context, q *db.Queries, actor Actor, d Domain, b *booking, old *db.ScheduledEvent) error {
	inst := actor.InstitutionID
	var keptCourse pgtype.Int4
	var keptAssessment, keptSupervisor pgtype.Int8
	if old != nil {
		keptCourse, keptAssessment, keptSupervisor = old.CourseID, old.AssessmentID, old.SupervisorUserID
	}

	if b.assessmentID != nil {
		a, err := q.GetLinkableAssessment(ctx, db.GetLinkableAssessmentParams{ID: *b.assessmentID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return badRef("assessment %d not found", *b.assessmentID)
		}
		if err != nil {
			return fmt.Errorf("failed to load assessment: %w", err)
		}
		if b.courseID != nil && *b.courseID != a.CourseID {
			return invalid("the assessment is of another course")
		}
		if b.courseID == nil {
			course := a.CourseID
			b.courseID = &course
		}
		if !canManage(actor, d) && !sameInt8(b.assessmentID, keptAssessment) && a.CreatedByUserID != actor.UserID {
			taught := false
			if a.SectionID.Valid {
				ids, err := q.FilterTeacherSectionIDs(ctx, db.FilterTeacherSectionIDsParams{
					InstitutionID: inst, SectionIds: []int64{a.SectionID.Int64}, TeacherUserID: actor.UserID,
				})
				if err != nil {
					return fmt.Errorf("failed to check taught sections: %w", err)
				}
				taught = len(ids) == 1
			}
			if !taught {
				return forbidden("you can only link assessments you set or whose section you teach")
			}
		}
	}

	if b.courseID != nil {
		c, err := q.GetSchedulingCourse(ctx, db.GetSchedulingCourseParams{ID: *b.courseID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return badRef("course %d not found", *b.courseID)
		}
		if err != nil {
			return fmt.Errorf("failed to load course: %w", err)
		}
		if c.Status != "active" && !sameInt4(b.courseID, keptCourse) {
			return badRef("course %s is not active", c.Name)
		}
	}

	if b.supervisorID != nil {
		u, err := q.GetSchedulingUser(ctx, db.GetSchedulingUserParams{ID: *b.supervisorID, InstitutionID: inst})
		if errors.Is(err, pgx.ErrNoRows) {
			return badRef("supervisor %d not found", *b.supervisorID)
		}
		if err != nil {
			return fmt.Errorf("failed to load supervisor: %w", err)
		}
		changed := !sameInt8(b.supervisorID, keptSupervisor)
		if changed && !u.Active {
			return badRef("%s's account is not active", u.FullName)
		}
		if changed && u.IsStudent {
			return badRef("a student cannot supervise a booking")
		}
	}

	if b.termID != nil {
		if _, err := q.GetSyllabusTerm(ctx, db.GetSyllabusTermParams{ID: *b.termID, InstitutionID: inst}); errors.Is(err, pgx.ErrNoRows) {
			return badRef("academic term %d not found", *b.termID)
		} else if err != nil {
			return fmt.Errorf("failed to load term: %w", err)
		}
	} else {
		day, _ := time.Parse(time.DateOnly, b.localStart.Format(time.DateOnly))
		term, err := q.GetAcademicTermForDate(ctx, db.GetAcademicTermForDateParams{
			InstitutionID: inst, OnDate: pgtype.Date{Time: day, Valid: true},
		})
		switch {
		case err == nil:
			b.termID = &term.ID
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("failed to find the term: %w", err)
		}
	}
	return nil
}

// TargetOptions is what the actor may book the domain's types for, link and
// assign: with the domain's manage permission the institution's grades,
// sections and roles, its students and accounts matching search, and any
// supervisor; with its book permission alone the sections it teaches and
// their students matching search, supervised by itself. Courses are the
// active ones; assessments a course's (courseID), or for exams without one
// those of every active course (so one can be picked first), and those the
// account set or teaches without managing. People are only listed for a
// search of at least two characters, except supervisors, of whom a manager
// gets the first page without one.
func (s *Service) TargetOptions(ctx context.Context, actor Actor, d Domain, search string, courseID *int32) (*TargetCatalogResponse, error) {
	if err := mayWrite(actor, d); err != nil {
		return nil, err
	}
	manage := canManage(actor, d)
	ctx = scoped(ctx, actor)
	inst := actor.InstitutionID
	resp := &TargetCatalogResponse{
		Scope: "institution", Grades: []TargetOption{}, Sections: []TargetOption{}, Roles: []TargetOption{},
		Students: []TargetOption{}, Users: []TargetOption{}, Courses: []TargetOption{},
		Assessments: []TargetOption{}, Supervisors: []TargetOption{},
	}
	var teacher pgtype.Int8
	if !manage {
		resp.Scope = "teaching"
		teacher = pgtype.Int8{Int64: actor.UserID, Valid: true}
	}
	sections, err := s.q.ListTargetSections(ctx, db.ListTargetSectionsParams{InstitutionID: inst, TeacherUserID: teacher})
	if err != nil {
		return nil, fmt.Errorf("failed to list sections: %w", err)
	}
	for _, r := range sections {
		resp.Sections = append(resp.Sections, TargetOption{Type: TargetSection, ID: r.ID, Label: r.Name, Detail: r.GradeName + " · " + r.TermName})
	}
	courses, err := s.q.ListSchedulingCourses(ctx, inst)
	if err != nil {
		return nil, fmt.Errorf("failed to list courses: %w", err)
	}
	for _, r := range courses {
		resp.Courses = append(resp.Courses, TargetOption{Type: "course", ID: int64(r.ID), Label: r.Name, Detail: r.Code})
	}
	if courseID != nil || d == DomainExams {
		rows, err := s.q.ListLinkableAssessments(ctx, db.ListLinkableAssessmentsParams{
			InstitutionID: inst, CourseID: pgOptInt4(courseID), TeacherUserID: teacher,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to list assessments: %w", err)
		}
		for _, r := range rows {
			detail := r.ScopeName + " · " + r.AssessmentType
			if courseID == nil {
				// Across courses, which one it is of
				detail = r.CourseName + " · " + detail
			}
			if r.AssessmentDate.Valid {
				detail += " · " + r.AssessmentDate.Time.Format(time.DateOnly)
			}
			opt := TargetOption{Type: "assessment", ID: r.ID, Label: r.Title, Detail: detail, CourseID: &r.CourseID, GradeID: &r.GradeID}
			if r.SectionID.Valid {
				opt.SectionID = &r.SectionID.Int64
			}
			resp.Assessments = append(resp.Assessments, opt)
		}
	}

	search = strings.TrimSpace(search)
	pattern, err := likePattern(search)
	if err != nil {
		return nil, err
	}
	if manage {
		grades, err := s.q.ListTargetGrades(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list grades: %w", err)
		}
		for _, r := range grades {
			resp.Grades = append(resp.Grades, TargetOption{Type: TargetGrade, ID: r.ID, Label: r.Name, Detail: r.Code})
		}
		roles, err := s.q.ListTargetRoles(ctx, inst)
		if err != nil {
			return nil, fmt.Errorf("failed to list roles: %w", err)
		}
		for _, r := range roles {
			resp.Roles = append(resp.Roles, TargetOption{Type: TargetRole, ID: r.ID, Label: r.Name, Detail: r.Slug})
		}
		supervisors, err := s.q.SearchSchedulingSupervisors(ctx, db.SearchSchedulingSupervisorsParams{
			InstitutionID: inst, Search: pattern, PageLimit: pickerLimit,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to search supervisors: %w", err)
		}
		for _, r := range supervisors {
			detail := r.Email
			if r.RoleName != "" {
				detail = r.RoleName + " · " + r.Email
			}
			resp.Supervisors = append(resp.Supervisors, TargetOption{Type: TargetUser, ID: r.ID, Label: r.FullName, Detail: detail})
		}
	} else {
		me, err := s.q.GetSchedulingUser(ctx, db.GetSchedulingUserParams{ID: actor.UserID, InstitutionID: inst})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("failed to load your account: %w", err)
		}
		if err == nil {
			resp.Supervisors = append(resp.Supervisors, TargetOption{Type: TargetUser, ID: me.ID, Label: me.FullName, Detail: "You"})
		}
	}

	if utf8.RuneCountInString(search) < 2 {
		return resp, nil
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
		resp.Students = append(resp.Students, TargetOption{Type: TargetStudent, ID: r.ID, Label: r.FullName, Detail: detail})
	}
	if manage {
		users, err := s.q.SearchTargetUsers(ctx, db.SearchTargetUsersParams{InstitutionID: inst, Search: pattern, PageLimit: pickerLimit})
		if err != nil {
			return nil, fmt.Errorf("failed to search accounts: %w", err)
		}
		for _, r := range users {
			detail := r.Email
			if r.RoleName != "" {
				detail = r.RoleName + " · " + r.Email
			}
			resp.Users = append(resp.Users, TargetOption{Type: TargetUser, ID: r.ID, Label: r.FullName, Detail: detail})
		}
	}
	return resp, nil
}

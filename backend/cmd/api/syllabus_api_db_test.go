package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// syllabusFixture gives a test school a current term, a grade with one
// section, a course the school's teacher teaches there, and the school's
// student placed in that section.
type syllabusFixture struct {
	term, grade, course int32
	section             int64
	studentID           int64
}

func (e *env) syllabusFixture(t *testing.T, s school) syllabusFixture {
	t.Helper()
	ctx := context.Background()
	var f syllabusFixture
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := e.owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	scan("term", &f.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Year', 'Y', '2026-06-01', '2027-05-31', TRUE) RETURNING id`, s.id)
	scan("grade", &f.grade, `INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 10', 'G10') RETURNING id`, s.id)
	scan("section", &f.section, `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
		VALUES ($1, $2, $3, 'Grade 10 - A', 'A') RETURNING id`, s.id, f.term, f.grade)
	scan("course", &f.course, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Mathematics', 'MATH') RETURNING id`, s.id)
	if _, err := e.owner.Exec(ctx, `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.id, f.term, f.course, f.section, s.accounts["teacher"]); err != nil {
		t.Fatalf("fixture assignment: %v", err)
	}
	scan("student", &f.studentID, `
		INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
		VALUES ($1, $2, 'S-1', $3, $4) RETURNING id`, s.id, s.accounts["student"], f.grade, f.section)
	return f
}

type curriculumBody struct {
	Units []struct {
		ID     int64 `json:"id"`
		Topics []struct {
			ID int64 `json:"id"`
		} `json:"topics"`
	} `json:"units"`
}

func TestSyllabusRoutesFollowRoles(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	f := e.syllabusFixture(t, s)
	admin := s.token(t, "admin")

	// The administrator sets a chapter with one topic
	res := e.do(t, http.MethodPost, "/api/v1/syllabus/units", admin, map[string]any{
		"academic_term_id": f.term, "grade_id": f.grade, "course_id": f.course, "title": "Real Numbers",
	})
	expect(t, res, http.StatusCreated, "admin creates a chapter")
	var cur curriculumBody
	res.decode(t, &cur)
	unitID := cur.Units[0].ID
	res = e.do(t, http.MethodPost, "/api/v1/syllabus/topics", admin, map[string]any{"unit_id": unitID, "title": "Primes", "estimated_periods": 2})
	expect(t, res, http.StatusCreated, "admin creates a topic")
	res.decode(t, &cur)
	topicID := cur.Units[0].Topics[0].ID

	blueprint := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/syllabus/units", map[string]any{"academic_term_id": f.term, "grade_id": f.grade, "course_id": f.course, "title": "x"}},
		{http.MethodPut, fmt.Sprintf("/api/v1/syllabus/units/%d", unitID), map[string]any{"title": "x"}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/syllabus/units/%d", unitID), nil},
		{http.MethodPut, "/api/v1/syllabus/units/reorder", map[string]any{"academic_term_id": f.term, "grade_id": f.grade, "course_id": f.course, "unit_ids": []int64{unitID}}},
		{http.MethodPost, "/api/v1/syllabus/topics", map[string]any{"unit_id": unitID, "title": "x"}},
		{http.MethodPut, fmt.Sprintf("/api/v1/syllabus/topics/%d", topicID), map[string]any{"title": "x"}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/syllabus/topics/%d", topicID), nil},
		{http.MethodPut, "/api/v1/syllabus/topics/reorder", map[string]any{"unit_id": unitID, "topic_ids": []int64{topicID}}},
		{http.MethodPost, "/api/v1/syllabus/copy", map[string]any{"source_term_id": f.term, "target_term_id": f.term + 1}},
	}
	for _, role := range []string{"teacher", "staff", "student", "parent"} {
		token := s.token(t, role)
		for _, rt := range blueprint {
			expect(t, e.do(t, rt.method, rt.path, token, rt.body), http.StatusForbidden, role+" "+rt.method+" "+rt.path)
		}
	}
	progress := fmt.Sprintf("/api/v1/syllabus/sections/%d/topics/%d/progress", f.section, topicID)
	checklist := fmt.Sprintf("/api/v1/syllabus/sections/%d/courses/%d", f.section, f.course)
	for _, rt := range []struct {
		role, method, path string
		body               any
		want               int
	}{
		{"staff", http.MethodGet, "/api/v1/syllabus/curriculum", nil, http.StatusOK},
		{"staff", http.MethodGet, "/api/v1/syllabus/oversight", nil, http.StatusOK},
		{"staff", http.MethodGet, checklist, nil, http.StatusOK},
		{"staff", http.MethodPut, progress, map[string]any{"is_completed": true}, http.StatusForbidden},
		{"staff", http.MethodGet, "/api/v1/syllabus/teaching", nil, http.StatusForbidden},
		{"teacher", http.MethodGet, "/api/v1/syllabus/curriculum", nil, http.StatusForbidden},
		{"teacher", http.MethodGet, "/api/v1/syllabus/oversight", nil, http.StatusForbidden},
		{"teacher", http.MethodGet, "/api/v1/syllabus/teaching", nil, http.StatusOK},
		{"teacher", http.MethodGet, checklist, nil, http.StatusOK},
		{"teacher", http.MethodPut, progress, map[string]any{"is_completed": true, "remarks": "Covered examples 1–5"}, http.StatusOK},
		{"student", http.MethodGet, "/api/v1/syllabus/curriculum", nil, http.StatusForbidden},
		{"student", http.MethodGet, checklist, nil, http.StatusForbidden},
		{"student", http.MethodPut, progress, map[string]any{"is_completed": false}, http.StatusForbidden},
		{"parent", http.MethodGet, "/api/v1/syllabus/oversight", nil, http.StatusForbidden},
		{"parent", http.MethodGet, "/api/v1/syllabus/teaching", nil, http.StatusForbidden},
		{"admin", http.MethodGet, "/api/v1/syllabus/learner", nil, http.StatusForbidden},
		{"teacher", http.MethodGet, "/api/v1/syllabus/learner", nil, http.StatusForbidden},
		// The parent account has no children linked
		{"parent", http.MethodGet, "/api/v1/syllabus/learner", nil, http.StatusNotFound},
	} {
		expect(t, e.do(t, rt.method, rt.path, s.token(t, rt.role), rt.body), rt.want, rt.role+" "+rt.method+" "+rt.path)
	}

	// The student sees the teacher's mark, whatever student_id they send
	res = e.do(t, http.MethodGet, "/api/v1/syllabus/learner?student_id=999999", s.token(t, "student"), nil)
	expect(t, res, http.StatusOK, "student learner view")
	var learner struct {
		Student struct {
			ID int64 `json:"id"`
		} `json:"student"`
		Summary struct {
			Progress struct {
				CompletionPercentage float64 `json:"completion_percentage"`
			} `json:"progress"`
		} `json:"summary"`
		Subjects []struct {
			Units []struct {
				Topics []struct {
					Remarks string `json:"remarks"`
				} `json:"topics"`
			} `json:"units"`
		} `json:"subjects"`
	}
	res.decode(t, &learner)
	if learner.Student.ID != f.studentID || learner.Summary.Progress.CompletionPercentage != 100 ||
		learner.Subjects[0].Units[0].Topics[0].Remarks != "Covered examples 1–5" {
		t.Fatalf("learner view: %s", res.body)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/syllabus/learner", "", nil), http.StatusUnauthorized, "anonymous")
}

func TestSyllabusValidationAndTenancyOverHTTP(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	fa, fb := e.syllabusFixture(t, a), e.syllabusFixture(t, b)
	adminA, adminB := a.token(t, "admin"), b.token(t, "admin")

	res := e.do(t, http.MethodPost, "/api/v1/syllabus/units", adminB, map[string]any{
		"academic_term_id": fb.term, "grade_id": fb.grade, "course_id": fb.course, "title": "B's chapter",
	})
	expect(t, res, http.StatusCreated, "B creates a chapter")
	var cur curriculumBody
	res.decode(t, &cur)
	bUnit := cur.Units[0].ID

	unit := func(body map[string]any) map[string]any {
		base := map[string]any{"academic_term_id": fa.term, "grade_id": fa.grade, "course_id": fa.course, "title": "Chapter"}
		for k, v := range body {
			base[k] = v
		}
		return base
	}
	for _, rt := range []struct {
		name, method, path string
		body               any
		want               int
	}{
		{"blank title", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"title": "  "}), http.StatusBadRequest},
		{"long title", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"title": strings.Repeat("a", 151)}), http.StatusBadRequest},
		{"long description", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"description": strings.Repeat("a", 2001)}), http.StatusBadRequest},
		{"missing grade", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"grade_id": 0}), http.StatusBadRequest},
		{"B's course", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"course_id": fb.course}), http.StatusBadRequest},
		{"B's term", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"academic_term_id": fb.term}), http.StatusBadRequest},
		{"B's chapter edited", http.MethodPut, fmt.Sprintf("/api/v1/syllabus/units/%d", bUnit), map[string]any{"title": "Mine"}, http.StatusNotFound},
		{"B's chapter deleted", http.MethodDelete, fmt.Sprintf("/api/v1/syllabus/units/%d", bUnit), nil, http.StatusNotFound},
		{"topic under B's chapter", http.MethodPost, "/api/v1/syllabus/topics", map[string]any{"unit_id": bUnit, "title": "x"}, http.StatusNotFound},
		{"zero periods", http.MethodPost, "/api/v1/syllabus/topics", map[string]any{"unit_id": bUnit, "title": "x", "estimated_periods": 0}, http.StatusBadRequest},
		{"51 periods", http.MethodPost, "/api/v1/syllabus/topics", map[string]any{"unit_id": bUnit, "title": "x", "estimated_periods": 51}, http.StatusBadRequest},
		{"bad date", http.MethodPost, "/api/v1/syllabus/topics", map[string]any{"unit_id": bUnit, "title": "x", "target_date": "12/04/2026"}, http.StatusBadRequest},
		{"empty reorder", http.MethodPut, "/api/v1/syllabus/units/reorder", unit(map[string]any{"unit_ids": []int64{}}), http.StatusBadRequest},
		{"duplicate reorder", http.MethodPut, "/api/v1/syllabus/units/reorder", unit(map[string]any{"unit_ids": []int64{5, 5}}), http.StatusBadRequest},
		{"reorder B's chapter", http.MethodPut, "/api/v1/syllabus/units/reorder", unit(map[string]any{"unit_ids": []int64{bUnit}}), http.StatusBadRequest},
		{"copy a term onto itself", http.MethodPost, "/api/v1/syllabus/copy", map[string]any{"source_term_id": fa.term, "target_term_id": fa.term}, http.StatusBadRequest},
		{"copy from B", http.MethodPost, "/api/v1/syllabus/copy", map[string]any{"source_term_id": fb.term, "target_term_id": fa.term}, http.StatusBadRequest},
		{"B's grade in the curriculum", http.MethodGet, fmt.Sprintf("/api/v1/syllabus/curriculum?grade_id=%d&course_id=%d", fb.grade, fa.course), nil, http.StatusBadRequest},
		{"B's term in the oversight", http.MethodGet, fmt.Sprintf("/api/v1/syllabus/oversight?term_id=%d", fb.term), nil, http.StatusNotFound},
		{"B's section's checklist", http.MethodGet, fmt.Sprintf("/api/v1/syllabus/sections/%d/courses/%d", fb.section, fb.course), nil, http.StatusNotFound},
		{"progress without is_completed", http.MethodPut, fmt.Sprintf("/api/v1/syllabus/sections/%d/units/%d/progress", fa.section, bUnit), map[string]any{}, http.StatusBadRequest},
		{"B's chapter in A's section", http.MethodPut, fmt.Sprintf("/api/v1/syllabus/sections/%d/units/%d/progress", fa.section, bUnit), map[string]any{"is_completed": true}, http.StatusNotFound},
		{"chapter-wide remarks", http.MethodPut, fmt.Sprintf("/api/v1/syllabus/sections/%d/units/%d/progress", fa.section, bUnit), map[string]any{"is_completed": true, "remarks": "x"}, http.StatusBadRequest},
		{"bad section id", http.MethodGet, "/api/v1/syllabus/sections/abc/courses/1", nil, http.StatusBadRequest},
		{"bad term parameter", http.MethodGet, "/api/v1/syllabus/curriculum?term_id=-4", nil, http.StatusBadRequest},
		{"long remarks", http.MethodPut, fmt.Sprintf("/api/v1/syllabus/sections/%d/topics/1/progress", fa.section), map[string]any{"is_completed": true, "remarks": strings.Repeat("a", 1001)}, http.StatusBadRequest},
		{"body over 64 KiB", http.MethodPost, "/api/v1/syllabus/units", unit(map[string]any{"description": strings.Repeat("a", 70<<10)}), http.StatusRequestEntityTooLarge},
	} {
		expect(t, e.do(t, rt.method, rt.path, adminA, rt.body), rt.want, rt.name)
	}

	// A sees none of B's curriculum
	res = e.do(t, http.MethodGet, "/api/v1/syllabus/curriculum", adminA, nil)
	expect(t, res, http.StatusOK, "A's coverage")
	var coverage struct {
		Coverage []any `json:"coverage"`
	}
	res.decode(t, &coverage)
	if len(coverage.Coverage) != 0 {
		t.Fatalf("A sees B's blueprints: %s", res.body)
	}
}

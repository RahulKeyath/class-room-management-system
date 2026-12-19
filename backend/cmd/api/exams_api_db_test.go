package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/scheduling"
)

// The examination module (/api/v1/exams) end to end: who reaches which of
// its routes, how it shares rooms with campus events while showing neither
// module's bookings to the other's accounts, and deleting an exam for good.

// examRoutes is every route of the module, with an id where it takes one.
var examRoutes = []struct{ method, path string }{
	{http.MethodGet, "/api/v1/exams/my"},
	{http.MethodGet, "/api/v1/exams/summary"},
	{http.MethodGet, "/api/v1/exams/venues"},
	{http.MethodGet, "/api/v1/exams/venues/availability"},
	{http.MethodGet, "/api/v1/exams"},
	{http.MethodGet, "/api/v1/exams/1"},
	{http.MethodGet, "/api/v1/exams/target-options"},
	{http.MethodPost, "/api/v1/exams/check-conflicts"},
	{http.MethodPost, "/api/v1/exams"},
	{http.MethodPut, "/api/v1/exams/1"},
	{http.MethodPost, "/api/v1/exams/1/cancel"},
	{http.MethodPatch, "/api/v1/exams/1/status"},
	{http.MethodDelete, "/api/v1/exams/1"},
}

// learnerExamRoutes are the routes a learner or guardian (exams.self) reaches.
var learnerExamRoutes = map[string]bool{
	"GET /api/v1/exams/my":      true,
	"GET /api/v1/exams/summary": true,
	"GET /api/v1/exams/1":       true,
}

func (e *env) examSummary(t *testing.T, token, query string) scheduling.ExamSummary {
	t.Helper()
	res := e.do(t, http.MethodGet, "/api/v1/exams/summary"+query, token, nil)
	expect(t, res, http.StatusOK, "exam summary")
	var s scheduling.ExamSummary
	res.decode(t, &s)
	return s
}

func examBody(title string, venue int64, day, from, to int) map[string]any {
	return map[string]any{
		"event_type": "exam", "title": title, "venue_id": venue,
		"starts_at": localSlot(day, from, 0), "ends_at": localSlot(day, to, 0),
		"audience_type": "school", "recipient_group": "students_and_parents",
	}
}

func TestExamRoutesFollowGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	clerk := e.createRole(t, s, "Records Clerk", rbac.StudentsView)
	clerkToken := e.tokenFor(t, e.onboard(t, s, admin, clerk.Slug, http.StatusCreated).UserID)
	// Events and venues alone reach no exam route
	eventsOffice := e.createRole(t, s, "Events Office", rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingManage)
	eventsToken := e.tokenFor(t, e.onboard(t, s, admin, eventsOffice.Slug, http.StatusCreated).UserID)

	for _, r := range examRoutes {
		expect(t, e.do(t, r.method, r.path, "", nil), http.StatusUnauthorized, "anonymous "+r.method+" "+r.path)
		expect(t, e.do(t, r.method, r.path, clerkToken, nil), http.StatusForbidden, "clerk "+r.method+" "+r.path)
		expect(t, e.do(t, r.method, r.path, eventsToken, nil), http.StatusForbidden, "events office "+r.method+" "+r.path)
	}

	// Learners and guardians: their own exams and figures, one exam of
	// theirs; the board, venues, availability and every write are refused
	for _, slug := range []string{"student", "parent"} {
		token := s.token(t, slug)
		for _, r := range examRoutes {
			key := r.method + " " + r.path
			switch {
			case key == "GET /api/v1/exams/1":
				// Admitted, then not found: no such exam of theirs
				expect(t, e.do(t, r.method, r.path, token, nil), http.StatusNotFound, slug+" "+key)
			case learnerExamRoutes[key]:
				expect(t, e.do(t, r.method, r.path, token, nil), http.StatusOK, slug+" "+key)
			default:
				expect(t, e.do(t, r.method, r.path, token, map[string]any{}), http.StatusForbidden, slug+" "+key)
			}
		}
		if got := e.examSummary(t, token, "?offset=330"); got.RoleScope != scheduling.SummarySelf {
			t.Errorf("%s summary = %+v", slug, got)
		}
	}

	// Teachers browse, book for what they teach, and summarise the board
	teacher := s.token(t, "teacher")
	for _, path := range []string{"/api/v1/exams", "/api/v1/exams/venues", "/api/v1/exams/target-options", "/api/v1/exams/my"} {
		expect(t, e.do(t, http.MethodGet, path, teacher, nil), http.StatusOK, "teacher "+path)
	}
	if got := e.examSummary(t, teacher, ""); got.RoleScope != scheduling.SummaryBoard {
		t.Errorf("teacher summary = %+v", got)
	}
	var options scheduling.TargetCatalogResponse
	res := e.do(t, http.MethodGet, "/api/v1/exams/target-options", teacher, nil)
	res.decode(t, &options)
	if options.Scope != "teaching" {
		t.Errorf("teacher exam options = %+v", options)
	}

	// Bad input is a 400, never a 500
	for _, q := range []string{"?offset=841", "?offset=-841", "?offset=abc", "?ward_id=x"} {
		expect(t, e.do(t, http.MethodGet, "/api/v1/exams/summary"+q, admin, nil), http.StatusBadRequest, "summary"+q)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/exams?event_type=event", admin, nil), http.StatusBadRequest, "events asked of the exam board")
	expect(t, e.do(t, http.MethodGet, "/api/v1/exams/my?event_type=event", s.token(t, "student"), nil), http.StatusBadRequest, "events asked of a learner's exams")
	expect(t, e.do(t, http.MethodGet, "/api/v1/exams/abc", admin, nil), http.StatusBadRequest, "a bad id")
	expect(t, e.do(t, http.MethodDelete, "/api/v1/exams/abc", admin, nil), http.StatusBadRequest, "a bad id to delete")
	expect(t, e.do(t, http.MethodDelete, "/api/v1/exams/999999999", admin, nil), http.StatusNotFound, "no such exam")
}

func TestExamOfficeWithoutVenueRights(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	hall := e.createVenue(t, admin, "Exam Hall A", 60)
	// An exam office: examinations in full, nothing of events or venues
	office := e.createRole(t, s, "Exam Office", rbac.ExamsView, rbac.ExamsManage)
	token := e.tokenFor(t, e.onboard(t, s, admin, office.Slug, http.StatusCreated).UserID)
	// An events office: events in full, nothing of exams
	eventsOffice := e.createRole(t, s, "Events Office", rbac.SchedulingView, rbac.SchedulingManage)
	eventsToken := e.tokenFor(t, e.onboard(t, s, admin, eventsOffice.Slug, http.StatusCreated).UserID)

	res := e.do(t, http.MethodGet, "/api/v1/exams/venues", token, nil)
	expect(t, res, http.StatusOK, "the office's venue picker")
	var listed struct{ Venues []scheduling.Venue }
	res.decode(t, &listed)
	if len(listed.Venues) != 1 || listed.Venues[0].ID != hall.ID {
		t.Errorf("venues = %+v", listed.Venues)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/schedules/venues", token, map[string]any{"name": "Annex", "capacity": 30}), http.StatusForbidden, "the office adds a venue")
	expect(t, e.do(t, http.MethodPost, "/api/v1/schedules", token, map[string]any{}), http.StatusForbidden, "the office books an event")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules", token, nil), http.StatusForbidden, "the office reads the event calendar")

	// It books, edits and deletes any exam, for the whole school
	res = e.do(t, http.MethodPost, "/api/v1/exams", token, examBody("Mid-term mathematics", hall.ID, 0, 9, 11))
	expect(t, res, http.StatusCreated, "the office books an exam")
	var midterm scheduling.ScheduledEventItem
	res.decode(t, &midterm)
	if !midterm.CanEdit || !midterm.CanDelete {
		t.Errorf("office's exam = %+v", midterm)
	}
	edit := examBody("Mid-term mathematics (paper 1)", hall.ID, 0, 9, 11)
	edit["event_type"] = "test"
	res = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/exams/%d", midterm.ID), token, edit)
	expect(t, res, http.StatusOK, "the office edits it")
	res.decode(t, &midterm)
	if midterm.EventType != "test" {
		t.Errorf("edited = %+v", midterm)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/exams", admin, map[string]any{
		"event_type": "event", "title": "Assembly", "venue_id": hall.ID,
		"starts_at": localSlot(0, 9, 0), "ends_at": localSlot(0, 10, 0), "audience_type": "school", "recipient_group": "all",
	}), http.StatusBadRequest, "an event under /exams")

	// The events office's fair and the office's exam share the hall's day:
	// each office is shown the other's booking as reserved, never its title
	res = e.do(t, http.MethodPost, "/api/v1/schedules", eventsToken, map[string]any{
		"event_type": "event", "title": "Confidential staff retreat", "venue_id": hall.ID,
		"starts_at": localSlot(0, 13, 0), "ends_at": localSlot(0, 15, 0), "audience_type": "school", "recipient_group": "all",
	})
	expect(t, res, http.StatusCreated, "the events office books the hall")
	from, to := urlTime(localSlot(0, 0, 0)), urlTime(localSlot(1, 0, 0))
	shown := func(token, module string) map[string]bool {
		t.Helper()
		res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/%s/venues/availability?from=%s&to=%s", module, from, to), token, nil)
		expect(t, res, http.StatusOK, module+" availability")
		if strings.Contains(string(res.body), "Confidential staff retreat") && module == "exams" {
			t.Errorf("the exam office was shown the event: %s", res.body)
		}
		var avail scheduling.VenueAvailability
		res.decode(t, &avail)
		out := map[string]bool{}
		for _, v := range avail.Venues {
			for _, b := range v.Bookings {
				out[b.Title] = b.Redacted
			}
		}
		return out
	}
	if got := shown(token, "exams"); len(got) != 2 || got["Mid-term mathematics (paper 1)"] || !got[scheduling.ReservedCampusEvent] {
		t.Errorf("the exam office's hall = %v", got)
	}
	if got := shown(eventsToken, "schedules"); len(got) != 2 || got["Confidential staff retreat"] || !got[scheduling.ReservedExamination] {
		t.Errorf("the events office's hall = %v", got)
	}
	// The 409 refusing an exam over the event says only that it is reserved
	res = e.do(t, http.MethodPost, "/api/v1/exams", token, examBody("Mid-term science", hall.ID, 0, 14, 16))
	expect(t, res, http.StatusConflict, "an exam over the event")
	if strings.Contains(string(res.body), "Confidential staff retreat") || !strings.Contains(string(res.body), scheduling.ReservedCampusEvent) {
		t.Errorf("409 = %s", res.body)
	}
	res = e.do(t, http.MethodPost, "/api/v1/exams/check-conflicts", token, examBody("Mid-term science", hall.ID, 0, 14, 16))
	expect(t, res, http.StatusOK, "previewed")
	if strings.Contains(string(res.body), "Confidential staff retreat") {
		t.Errorf("preview = %s", res.body)
	}
	// And an event over the exam, to the events office
	res = e.do(t, http.MethodPost, "/api/v1/schedules", eventsToken, map[string]any{
		"event_type": "event", "title": "Photo day", "venue_id": hall.ID,
		"starts_at": localSlot(0, 10, 0), "ends_at": localSlot(0, 12, 0), "audience_type": "school", "recipient_group": "all",
	})
	expect(t, res, http.StatusConflict, "an event over the exam")
	if strings.Contains(string(res.body), "Mid-term mathematics") || !strings.Contains(string(res.body), scheduling.ReservedExamination) {
		t.Errorf("events 409 = %s", res.body)
	}

	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/exams/%d", midterm.ID), token, nil), http.StatusNoContent, "the office deletes its exam")
}

func TestDeletingAnExamRetractsItsAlert(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.newNoticeClass(t, s)
	admin, teacher, student := s.token(t, "admin"), s.token(t, "teacher"), s.token(t, "student")
	hall := e.createVenue(t, admin, "Exam Hall", 120)

	body := examBody("Final physics", hall.ID, 0, 9, 11)
	body["audience_type"], body["recipient_group"] = "sections", "students_and_parents"
	body["targets"] = []map[string]any{{"type": "section", "id": c.section}}
	res := e.do(t, http.MethodPost, "/api/v1/exams", admin, body)
	expect(t, res, http.StatusCreated, "publish")
	var exam scheduling.ScheduledEventItem
	res.decode(t, &exam)
	alerts := func() []string {
		t.Helper()
		var out []string
		for _, it := range e.feed(t, student, "?kind=alerts").Items {
			// The alert opens the exam itself
			if it.LinkPath == fmt.Sprintf("/exams?event=%d", exam.ID) {
				out = append(out, it.Title)
			}
		}
		return out
	}
	if got := alerts(); !slices.Equal(got, []string{"Exam scheduled: Final physics"}) {
		t.Fatalf("alerts before deleting = %v", got)
	}
	if n := e.bell(t, student); n.Count != 1 {
		t.Errorf("bell before deleting = %+v", n)
	}
	if got := e.examSummary(t, student, "?offset=330"); got.UpcomingCount != 1 || got.NextExam == nil || got.NextExam.ID != exam.ID {
		t.Errorf("summary before deleting = %+v", got)
	}

	// Only those who may change it delete it, and only as an exam
	path := fmt.Sprintf("/api/v1/exams/%d", exam.ID)
	expect(t, e.do(t, http.MethodDelete, path, student, nil), http.StatusForbidden, "a student deletes it")
	expect(t, e.do(t, http.MethodDelete, path, teacher, nil), http.StatusForbidden, "a teacher deletes the admin's exam")
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/schedules/%d", exam.ID), admin, nil), http.StatusNotFound, "deleted as an event")

	expect(t, e.do(t, http.MethodDelete, path, admin, nil), http.StatusNoContent, "delete")
	expect(t, e.do(t, http.MethodGet, path, admin, nil), http.StatusNotFound, "after deleting")
	expect(t, e.do(t, http.MethodDelete, path, admin, nil), http.StatusNotFound, "deleted twice")
	if got := e.mySchedule(t, student, "exams", "").Items; len(got) != 0 {
		t.Errorf("student exams after deleting = %v", eventTitles(got))
	}
	if got := alerts(); len(got) != 0 {
		t.Errorf("alerts after deleting = %v", got)
	}
	if n := e.bell(t, student); n.Count != 0 {
		t.Errorf("bell after deleting = %+v", n)
	}
	if got := e.examSummary(t, student, "?offset=330"); got.UpcomingCount != 0 || got.NextExam != nil {
		t.Errorf("summary after deleting = %+v", got)
	}
	// The hall it held is free at once
	expect(t, e.do(t, http.MethodPost, "/api/v1/exams", admin, examBody("Retake", hall.ID, 0, 9, 11)), http.StatusCreated, "the freed hall")

	deleted := e.trail(t, s, "scheduling.event.deleted")
	if len(deleted) != 1 || deleted[0].ResourceID != fmt.Sprint(exam.ID) || deleted[0].Severity != "warning" ||
		deleted[0].Metadata["prior_status"] != "scheduled" || deleted[0].Metadata["title"] != "Final physics" ||
		deleted[0].Metadata["targets_count"] != float64(1) {
		t.Errorf("deletion event = %+v", deleted)
	}

	// A held exam is the record of what was held
	now := time.Now().In(time.FixedZone("IST", 330*60))
	held := examBody("Morning quiz", hall.ID, 0, 0, 0)
	held["starts_at"], held["ends_at"] = now.Add(-3*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour).Format(time.RFC3339)
	res = e.do(t, http.MethodPost, "/api/v1/exams", admin, held)
	expect(t, res, http.StatusCreated, "a past exam")
	var quiz scheduling.ScheduledEventItem
	res.decode(t, &quiz)
	quizPath := fmt.Sprintf("/api/v1/exams/%d", quiz.ID)
	expect(t, e.do(t, http.MethodPatch, quizPath+"/status", admin, map[string]any{"status": "completed"}), http.StatusOK, "complete")
	expect(t, e.do(t, http.MethodDelete, quizPath, admin, nil), http.StatusConflict, "delete a completed exam")

	// A teacher deletes their own
	own := examBody("Class quiz", hall.ID, 2, 9, 10)
	own["audience_type"], own["targets"] = "sections", []map[string]any{{"type": "section", "id": c.section}}
	res = e.do(t, http.MethodPost, "/api/v1/exams", teacher, own)
	expect(t, res, http.StatusCreated, "a teacher's quiz")
	var mine scheduling.ScheduledEventItem
	res.decode(t, &mine)
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/exams/%d", mine.ID), teacher, nil), http.StatusNoContent, "a teacher deletes their quiz")
}

package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/scheduling"
)

// These tests drive scheduling end to end: the routes' policies of both
// modules (/schedules for campus events and venues, /exams for tests and
// exams), a booking's lifecycle and its double-booking refusals over HTTP
// (across the modules too), the alerts it raises and retracts through
// announcements, and the audit trail it leaves.

// localSlot is a time on a day a week or more ahead, at UTC+05:30, as RFC 3339.
func localSlot(days, hour, minute int) string {
	ist := time.FixedZone("IST", 330*60)
	now := time.Now().In(ist)
	d := time.Date(now.Year(), now.Month(), now.Day()+7+days, hour, minute, 0, 0, ist)
	return d.Format(time.RFC3339)
}

func (e *env) createVenue(t *testing.T, token, name string, capacity int) scheduling.Venue {
	t.Helper()
	res := e.do(t, http.MethodPost, "/api/v1/schedules/venues", token, map[string]any{
		"name": name, "venue_type": "exam_hall", "building": "Main Block", "floor": "Ground", "capacity": capacity,
	})
	expect(t, res, http.StatusCreated, "create venue "+name)
	var v scheduling.Venue
	res.decode(t, &v)
	return v
}

// mySchedule is an account's own schedule in a module ("schedules" or "exams").
func (e *env) mySchedule(t *testing.T, token, module, query string) scheduling.MySchedulePage {
	t.Helper()
	res := e.do(t, http.MethodGet, "/api/v1/"+module+"/my"+query, token, nil)
	expect(t, res, http.StatusOK, "my "+module)
	var page scheduling.MySchedulePage
	res.decode(t, &page)
	return page
}

func eventTitles(items []scheduling.ScheduledEventItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func TestSchedulingRoutesFollowGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	clerk := e.createRole(t, s, "Records Clerk", rbac.StudentsView)
	clerkToken := e.tokenFor(t, e.onboard(t, s, admin, clerk.Slug, http.StatusCreated).UserID)

	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/schedules/my"},
		{http.MethodGet, "/api/v1/schedules/venues"},
		{http.MethodGet, "/api/v1/schedules/venues/availability"},
		{http.MethodPost, "/api/v1/schedules/venues"},
		{http.MethodPut, "/api/v1/schedules/venues/1"},
		{http.MethodPatch, "/api/v1/schedules/venues/1/status"},
		{http.MethodGet, "/api/v1/schedules"},
		{http.MethodGet, "/api/v1/schedules/1"},
		{http.MethodGet, "/api/v1/schedules/target-options"},
		{http.MethodPost, "/api/v1/schedules/check-conflicts"},
		{http.MethodPost, "/api/v1/schedules"},
		{http.MethodPut, "/api/v1/schedules/1"},
		{http.MethodPost, "/api/v1/schedules/1/cancel"},
		{http.MethodPatch, "/api/v1/schedules/1/status"},
		{http.MethodDelete, "/api/v1/schedules/1"},
	}
	for _, r := range routes {
		expect(t, e.do(t, r.method, r.path, "", nil), http.StatusUnauthorized, "anonymous "+r.method+" "+r.path)
		expect(t, e.do(t, r.method, r.path, clerkToken, nil), http.StatusForbidden, "clerk "+r.method+" "+r.path)
	}
	// Learners and their guardians have a schedule; they browse and book nothing
	for _, slug := range []string{"student", "parent"} {
		token := s.token(t, slug)
		expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/my", token, nil), http.StatusOK, slug+" schedule")
		expect(t, e.do(t, http.MethodGet, "/api/v1/schedules", token, nil), http.StatusForbidden, slug+" board")
		expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/venues", token, nil), http.StatusForbidden, slug+" venues")
		expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/1", token, nil), http.StatusForbidden, slug+" booking")
		expect(t, e.do(t, http.MethodPost, "/api/v1/schedules", token, map[string]any{}), http.StatusForbidden, slug+" book")
		expect(t, e.do(t, http.MethodDelete, "/api/v1/schedules/1", token, nil), http.StatusForbidden, slug+" delete")
	}
	// Teachers browse and book; venues are a manager's
	teacher := s.token(t, "teacher")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules", teacher, nil), http.StatusOK, "teacher board")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/venues", teacher, nil), http.StatusOK, "teacher venues")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/target-options", teacher, nil), http.StatusOK, "teacher options")
	expect(t, e.do(t, http.MethodPost, "/api/v1/schedules/venues", teacher, map[string]any{"name": "Shed", "capacity": 4}), http.StatusForbidden, "teacher venue")
	for _, slug := range []string{"admin", "staff"} {
		e.createVenue(t, s.token(t, slug), "Hall of "+slug, 100)
	}
	// Bad input is a 400, never a 500
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/venues/availability?from=2026-12-01&to=2027-02-01", admin, nil), http.StatusBadRequest, "a 2-month window")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/venues/availability", admin, nil), http.StatusBadRequest, "no window")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules?cursor=nonsense", admin, nil), http.StatusBadRequest, "a bad cursor")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/abc", admin, nil), http.StatusBadRequest, "a bad id")
	expect(t, e.do(t, http.MethodGet, "/api/v1/schedules/999999999", admin, nil), http.StatusNotFound, "no such booking")
}

func TestExamLifecycleOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.newNoticeClass(t, s)
	admin, teacher := s.token(t, "admin"), s.token(t, "teacher")
	student, parent := s.token(t, "student"), s.token(t, "parent")
	hall := e.createVenue(t, admin, "Exam Hall", 120)
	if hall.Code != "EXAM HALL" {
		t.Errorf("venue code = %q", hall.Code)
	}

	booking := map[string]any{
		"event_type": "exam", "title": "Science unit test", "venue_id": hall.ID,
		"starts_at": localSlot(0, 9, 0), "ends_at": localSlot(0, 11, 0),
		"audience_type": "sections", "targets": []map[string]any{{"type": "section", "id": c.section}},
		"course_id": c.course,
	}
	check := e.do(t, http.MethodPost, "/api/v1/exams/check-conflicts", teacher, booking)
	expect(t, check, http.StatusOK, "preview")
	var report scheduling.ConflictReport
	check.decode(t, &report)
	if len(report.BlockingConflicts) != 0 || report.ExpectedHeadcount != 1 || report.VenueCapacity != 120 {
		t.Errorf("preview = %+v", report)
	}
	// An exam is not booked as a campus event, nor the other way round
	expect(t, e.do(t, http.MethodPost, "/api/v1/schedules", admin, booking), http.StatusBadRequest, "an exam booked under /schedules")
	res := e.do(t, http.MethodPost, "/api/v1/exams", teacher, booking)
	expect(t, res, http.StatusCreated, "book")
	var exam scheduling.ScheduledEventItem
	res.decode(t, &exam)
	if !exam.CanEdit || !exam.CanDelete || exam.Status != "scheduled" || exam.CourseName != "Science" || exam.UTCOffsetMinutes != 330 ||
		exam.StartsAt[len(exam.StartsAt)-1] != 'Z' || len(exam.Targets) != 1 || exam.Targets[0].Label != "Grade 7-A" {
		t.Errorf("booked = %+v", exam)
	}

	// The hall is taken, whichever module asks: a structured 409, and the
	// preview says so too
	clash := map[string]any{
		"event_type": "event", "title": "Assembly", "venue_id": hall.ID,
		"starts_at": localSlot(0, 10, 0), "ends_at": localSlot(0, 12, 0), "audience_type": "school", "recipient_group": "all",
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/exams", admin, clash), http.StatusBadRequest, "an event booked under /exams")
	res = e.do(t, http.MethodPost, "/api/v1/schedules", admin, clash)
	expect(t, res, http.StatusConflict, "double booking")
	var conflict scheduling.ConflictResponse
	res.decode(t, &conflict)
	if conflict.Error == "" || len(conflict.Conflicts) != 1 || *conflict.Conflicts[0].EventID != exam.ID ||
		conflict.Conflicts[0].Kind != "venue" || !conflict.Conflicts[0].Blocking || conflict.Conflicts[0].Title != "Science unit test" {
		t.Errorf("409 body = %s", res.body)
	}
	check = e.do(t, http.MethodPost, "/api/v1/schedules/check-conflicts", admin, clash)
	expect(t, check, http.StatusOK, "clash preview")
	check.decode(t, &report)
	if len(report.BlockingConflicts) != 1 {
		t.Errorf("clash preview = %+v", report)
	}

	// On the class's own exam schedules (and not its events), and in their
	// notifications, which open the exams page
	if got := eventTitles(e.mySchedule(t, student, "exams", "").Items); !slices.Equal(got, []string{"Science unit test"}) {
		t.Errorf("student exams = %v", got)
	}
	if got := eventTitles(e.mySchedule(t, student, "schedules", "").Items); len(got) != 0 {
		t.Errorf("student events = %v", got)
	}
	page := e.mySchedule(t, parent, "exams", fmt.Sprintf("?ward_id=%d", c.student))
	if !slices.Equal(eventTitles(page.Items), []string{"Science unit test"}) || len(page.Wards) != 1 || page.Wards[0].StudentID != c.student {
		t.Errorf("parent exams = %+v", page)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/exams/my?ward_id=999999999", parent, nil), http.StatusBadRequest, "another child")
	// The one exam opens for its class, as an exam only
	for _, token := range []string{student, parent} {
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/exams/%d", exam.ID), token, nil), http.StatusOK, "a learner opens their exam")
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/schedules/%d", exam.ID), token, nil), http.StatusForbidden, "a learner opens it as an event")
	}
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/schedules/%d", exam.ID), admin, nil), http.StatusNotFound, "an exam opened as an event")
	alert := func(token string) (string, bool) {
		t.Helper()
		for _, it := range e.feed(t, token, "?kind=alerts").Items {
			if strings.HasPrefix(it.Title, "Exam ") || strings.HasPrefix(it.Title, "Cancelled: ") {
				if it.LinkPath != fmt.Sprintf("/exams?event=%d", exam.ID) || !strings.Contains(it.Body+it.Title, "Science unit test") {
					t.Errorf("exam alert = %+v", it)
				}
				if strings.HasPrefix(it.Title, "Exam ") && !strings.HasSuffix(it.Body, "Open Exams for the details.") {
					t.Errorf("exam alert body = %q", it.Body)
				}
				return it.Title, it.IsRead
			}
		}
		return "", false
	}
	if title, read := alert(student); title != "Exam scheduled: Science unit test" || read {
		t.Errorf("student alert = %q (read %v)", title, read)
	}
	if title, _ := alert(parent); title != "Exam scheduled: Science unit test" {
		t.Errorf("parent alert = %q", title)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/read-all", student, nil), http.StatusOK, "mark all read")
	if n := e.bell(t, student); n.Count != 0 {
		t.Fatalf("bell after reading all = %+v", n)
	}

	// Moved: news again, even behind "mark all as read"
	booking["starts_at"], booking["ends_at"] = localSlot(1, 13, 0), localSlot(1, 15, 0)
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/schedules/%d", exam.ID), teacher, booking), http.StatusBadRequest, "an exam edited under /schedules")
	res = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/exams/%d", exam.ID), teacher, booking)
	expect(t, res, http.StatusOK, "reschedule")
	if title, read := alert(student); title != "Exam rescheduled: Science unit test" || read {
		t.Errorf("rescheduled alert = %q (read %v)", title, read)
	}
	if n := e.bell(t, student); n.Count != 1 {
		t.Errorf("bell after rescheduling = %+v", n)
	}
	// The slot it left is free now, for an event too; its alert opens Events
	res = e.do(t, http.MethodPost, "/api/v1/schedules", admin, clash)
	expect(t, res, http.StatusCreated, "the freed slot")
	var assembly scheduling.ScheduledEventItem
	res.decode(t, &assembly)
	sawEvent := false
	for _, it := range e.feed(t, student, "?kind=alerts").Items {
		if it.Title == "Event scheduled: Assembly" {
			sawEvent = it.LinkPath == "/schedules" && strings.HasSuffix(it.Body, "Open Events for the details.")
		}
	}
	if !sawEvent {
		t.Error("the event's alert does not open Events")
	}
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/exams/%d", assembly.ID), admin, nil), http.StatusNotFound, "an event opened as an exam")

	// Another school's account sees none of it
	other := e.newSchool(t)
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/exams/%d", exam.ID), other.token(t, "admin"), nil), http.StatusNotFound, "another school")
	expect(t, e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/exams/%d/cancel", exam.ID), other.token(t, "admin"), nil), http.StatusNotFound, "another school cancels")
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/exams/%d", exam.ID), other.token(t, "admin"), nil), http.StatusNotFound, "another school deletes")

	// Cancelled: its alert says so, unread
	res = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/exams/%d/cancel", exam.ID), teacher, map[string]any{"reason": "Lab closed"})
	expect(t, res, http.StatusOK, "cancel")
	res.decode(t, &exam)
	if exam.Status != "cancelled" || exam.CancellationReason != "Lab closed" || exam.CanEdit || !exam.CanDelete {
		t.Errorf("cancelled = %+v", exam)
	}
	if title, read := alert(student); title != "Cancelled: Science unit test" || read {
		t.Errorf("cancellation alert = %q (read %v)", title, read)
	}
	// Still on the exam schedule, marked cancelled; the assembly on events
	statuses := map[string]string{}
	for _, it := range e.mySchedule(t, student, "exams", "").Items {
		statuses[it.Title] = it.Status
	}
	if len(statuses) != 1 || statuses["Science unit test"] != "cancelled" {
		t.Errorf("student exams after cancelling = %v", statuses)
	}
	if got := eventTitles(e.mySchedule(t, student, "schedules", "").Items); !slices.Equal(got, []string{"Assembly"}) {
		t.Errorf("student events = %v", got)
	}
	// A cancelled booking never changes again
	expect(t, e.do(t, http.MethodPatch, fmt.Sprintf("/api/v1/exams/%d/status", exam.ID), teacher, map[string]any{"status": "completed"}), http.StatusConflict, "complete a cancelled booking")
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/exams/%d", exam.ID), teacher, booking), http.StatusConflict, "edit a cancelled booking")

	// Teachers book only for what they teach
	var untaught int64
	if err := e.owner.QueryRow(context.Background(), `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status)
		VALUES ($1, $2, $3, 'Grade 7-B', 'B', 'active') RETURNING id`, s.id, c.term, c.grade).Scan(&untaught); err != nil {
		t.Fatalf("fixture section: %v", err)
	}
	booking["targets"] = []map[string]any{{"type": "section", "id": untaught}}
	expect(t, e.do(t, http.MethodPost, "/api/v1/exams", teacher, booking), http.StatusForbidden, "a section not taught")
	booking["audience_type"], booking["targets"] = "school", nil
	expect(t, e.do(t, http.MethodPost, "/api/v1/exams", teacher, booking), http.StatusForbidden, "the whole school")

	// Every change is in the audit trail, under scheduling
	var actions []string
	rows, err := e.owner.Query(context.Background(), `
		SELECT action || ':' || severity FROM audit_logs
		WHERE institution_id = $1 AND category = 'scheduling' ORDER BY created_at, id`, s.id)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatalf("scan: %v", err)
		}
		actions = append(actions, a)
	}
	rows.Close()
	want := []string{
		"scheduling.venue.created:info",
		"scheduling.event.created:warning", // an exam
		"scheduling.event.updated:warning",
		"scheduling.event.created:warning", // the whole school
		"scheduling.event.cancelled:warning",
	}
	if !slices.Equal(actions, want) {
		t.Errorf("audit trail = %v, want %v", actions, want)
	}
	if cancelled := e.trail(t, s, "scheduling.event.cancelled"); len(cancelled) != 1 ||
		cancelled[0].ResourceType != "scheduled_event" || cancelled[0].ResourceID != fmt.Sprint(exam.ID) {
		t.Errorf("cancellation event = %+v", cancelled)
	}
}

func TestVenueAvailabilityOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	hall := e.createVenue(t, admin, "Exam Hall", 120)
	lawn := e.createVenue(t, admin, "Front Lawn", 300)
	for i, title := range []string{"Morning exam", "Afternoon exam"} {
		res := e.do(t, http.MethodPost, "/api/v1/exams", admin, map[string]any{
			"event_type": "exam", "title": title, "venue_id": hall.ID,
			"starts_at": localSlot(0, 9+4*i, 0), "ends_at": localSlot(0, 11+4*i, 0),
			"audience_type": "school", "recipient_group": "students",
		})
		expect(t, res, http.StatusCreated, title)
	}
	from, to := localSlot(0, 0, 0), localSlot(1, 0, 0)
	// One room, the same bookings, from either module
	for _, module := range []string{"schedules", "exams"} {
		res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/%s/venues/availability?from=%s&to=%s",
			module, urlTime(from), urlTime(to)), s.token(t, "teacher"), nil)
		expect(t, res, http.StatusOK, module+" availability")
		var avail scheduling.VenueAvailability
		res.decode(t, &avail)
		byName := map[string]int{}
		for _, v := range avail.Venues {
			byName[v.Venue.Name] = len(v.Bookings)
			for _, b := range v.Bookings {
				if b.Redacted {
					t.Errorf("%s: a teacher browsing both modules is shown %q redacted", module, b.Title)
				}
			}
		}
		if byName["Exam Hall"] != 2 || byName["Front Lawn"] != 0 || avail.Truncated {
			t.Errorf("%s availability = %v (%+v)", module, byName, avail)
		}
	}
	// Deactivating a venue with bookings to come is refused; an idle one goes
	expect(t, e.do(t, http.MethodPatch, fmt.Sprintf("/api/v1/schedules/venues/%d/status", hall.ID), admin, map[string]any{"status": "inactive"}), http.StatusConflict, "deactivate a booked venue")
	expect(t, e.do(t, http.MethodPatch, fmt.Sprintf("/api/v1/schedules/venues/%d/status", lawn.ID), admin, map[string]any{"status": "inactive"}), http.StatusOK, "deactivate an idle venue")
	res := e.do(t, http.MethodGet, "/api/v1/schedules/venues", admin, nil)
	expect(t, res, http.StatusOK, "venues")
	var listed struct{ Venues []scheduling.Venue }
	res.decode(t, &listed)
	if len(listed.Venues) != 1 || listed.Venues[0].ID != hall.ID {
		t.Errorf("active venues = %+v", listed.Venues)
	}
	res = e.do(t, http.MethodPost, "/api/v1/schedules", admin, map[string]any{
		"event_type": "event", "title": "Picnic", "venue_id": lawn.ID,
		"starts_at": localSlot(2, 9, 0), "ends_at": localSlot(2, 11, 0), "audience_type": "school",
	})
	expect(t, res, http.StatusConflict, "book an inactive venue")
	expect(t, e.do(t, http.MethodPost, "/api/v1/schedules/venues", admin, map[string]any{"name": "exam hall", "capacity": 10}), http.StatusConflict, "a duplicate code")
}

// urlTime is an RFC 3339 time as a query value ("+" escaped).
func urlTime(s string) string {
	t, _ := time.Parse(time.RFC3339, s)
	return t.UTC().Format(time.RFC3339)
}

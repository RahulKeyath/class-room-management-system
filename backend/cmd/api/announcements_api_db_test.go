package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/announcements"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// These tests drive announcements end to end: the routes' policies, the
// broadcast studio's lifecycle, the bell, and the alerts the gradebook and
// attendance raise in their own transactions.

// noticeClass is a school's current term with one section, taught by the
// school's teacher account, whose one student is the student account, with
// the parent account as their guardian.
type noticeClass struct {
	term    int32
	grade   int32
	section int64
	course  int32
	student int64 // students.id of the student account
}

func (e *env) newNoticeClass(t *testing.T, s school) noticeClass {
	t.Helper()
	ctx := context.Background()
	var c noticeClass
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := e.owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	today := time.Now()
	scan("term", &c.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current, status)
		VALUES ($1, 'This year', 'AYX', $2, $3, TRUE, 'active') RETURNING id`,
		s.id, today.AddDate(0, -3, 0).Format(time.DateOnly), today.AddDate(0, 6, 0).Format(time.DateOnly))
	scan("grade", &c.grade, `INSERT INTO grades (institution_id, name, code, level_order) VALUES ($1, 'Grade 7', 'G7', 7) RETURNING id`, s.id)
	scan("section", &c.section, `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name, status, teacher_id)
		VALUES ($1, $2, $3, 'Grade 7-A', 'A', 'active', $4) RETURNING id`, s.id, c.term, c.grade, s.accounts["teacher"])
	scan("course", &c.course, `INSERT INTO courses (institution_id, name, code) VALUES ($1, 'Science', 'SCI') RETURNING id`, s.id)
	if _, err := e.owner.Exec(ctx, `
		INSERT INTO course_assignments (institution_id, academic_term_id, course_id, section_id, teacher_id)
		VALUES ($1, $2, $3, $4, $5)`, s.id, c.term, c.course, c.section, s.accounts["teacher"]); err != nil {
		t.Fatalf("fixture assignment: %v", err)
	}
	scan("student", &c.student, `
		INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
		VALUES ($1, $2, 'ADM-1', $3, $4) RETURNING id`, s.id, s.accounts["student"], c.grade, c.section)
	var guardian int64
	scan("guardian", &guardian, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '555-0101') RETURNING id`, s.id, s.accounts["parent"])
	if _, err := e.owner.Exec(ctx, `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, c.student, guardian); err != nil {
		t.Fatalf("fixture guardian link: %v", err)
	}
	t.Cleanup(func() {
		// Registers hold their marker with ON DELETE RESTRICT; the school's
		// accounts are deleted before it
		if _, err := e.owner.Exec(context.Background(), `DELETE FROM attendance_records WHERE institution_id = $1`, s.id); err != nil {
			t.Errorf("cleanup attendance: %v", err)
		}
		if _, err := e.owner.Exec(context.Background(), `DELETE FROM assessments WHERE institution_id = $1`, s.id); err != nil {
			t.Errorf("cleanup assessments: %v", err)
		}
	})
	return c
}

// feed is an account's notifications, over HTTP.
func (e *env) feed(t *testing.T, token, query string) announcements.NotificationPage {
	t.Helper()
	res := e.do(t, http.MethodGet, "/api/v1/notifications"+query, token, nil)
	expect(t, res, http.StatusOK, "feed")
	var page announcements.NotificationPage
	res.decode(t, &page)
	return page
}

func (e *env) bell(t *testing.T, token string) announcements.UnreadCountResponse {
	t.Helper()
	res := e.do(t, http.MethodGet, "/api/v1/notifications/unread-count", token, nil)
	expect(t, res, http.StatusOK, "unread count")
	var n announcements.UnreadCountResponse
	res.decode(t, &n)
	return n
}

func titlesOf(page announcements.NotificationPage) []string {
	out := make([]string, len(page.Items))
	for i, it := range page.Items {
		out[i] = it.Title
	}
	return out
}

func TestAnnouncementRoutesFollowGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	// An account whose role grants nothing of announcements
	clerk := e.createRole(t, s, "Records Clerk", rbac.StudentsView)
	clerkToken := e.tokenFor(t, e.onboard(t, s, admin, clerk.Slug, http.StatusCreated).UserID)

	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/notifications"},
		{http.MethodGet, "/api/v1/notifications/unread-count"},
		{http.MethodPost, "/api/v1/notifications/read-all"},
		{http.MethodPost, "/api/v1/notifications/1/read"},
		{http.MethodPost, "/api/v1/notifications/1/unread"},
		{http.MethodGet, "/api/v1/announcements"},
		{http.MethodGet, "/api/v1/announcements/targets"},
		{http.MethodGet, "/api/v1/announcements/1"},
		{http.MethodPost, "/api/v1/announcements"},
		{http.MethodPut, "/api/v1/announcements/1"},
		{http.MethodPost, "/api/v1/announcements/1/archive"},
	}
	for _, r := range routes {
		expect(t, e.do(t, r.method, r.path, "", nil), http.StatusUnauthorized, "anonymous "+r.path)
		expect(t, e.do(t, r.method, r.path, clerkToken, nil), http.StatusForbidden, "clerk "+r.path)
	}
	// Students and parents receive; they do not send
	for _, slug := range []string{"student", "parent"} {
		token := s.token(t, slug)
		expect(t, e.do(t, http.MethodGet, "/api/v1/notifications", token, nil), http.StatusOK, slug+" feed")
		expect(t, e.do(t, http.MethodGet, "/api/v1/notifications/unread-count", token, nil), http.StatusOK, slug+" bell")
		expect(t, e.do(t, http.MethodGet, "/api/v1/announcements", token, nil), http.StatusForbidden, slug+" studio")
		expect(t, e.do(t, http.MethodPost, "/api/v1/announcements", token, map[string]any{
			"title": "x", "body": "x", "audience_type": "school",
		}), http.StatusForbidden, slug+" broadcast")
	}
	for _, slug := range []string{"admin", "staff", "teacher"} {
		expect(t, e.do(t, http.MethodGet, "/api/v1/announcements", s.token(t, slug), nil), http.StatusOK, slug+" studio")
	}

	// Every refusal is in the audit trail
	e.flush(t)
	denied := e.trail(t, s, "rbac.access.denied")
	var onNotifications, onStudio int
	for _, d := range denied {
		switch {
		case d.ResourceLabel == "GET /api/v1/notifications" || d.ResourceLabel == "GET /api/v1/notifications/unread-count":
			onNotifications++
		case d.ResourceLabel == "GET /api/v1/announcements" || d.ResourceLabel == "POST /api/v1/announcements":
			onStudio++
		}
	}
	if onNotifications < 2 || onStudio < 3 {
		t.Errorf("refusals recorded: %d on the feed, %d on the studio (of %d): %+v", onNotifications, onStudio, len(denied), denied)
	}
}

func TestBroadcastLifecycleOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.newNoticeClass(t, s)
	admin, teacher, student, parent := s.token(t, "admin"), s.token(t, "teacher"), s.token(t, "student"), s.token(t, "parent")

	// A manager publishes to the whole school
	res := e.do(t, http.MethodPost, "/api/v1/announcements", admin, map[string]any{
		"title": "Sports day", "body": "<script>alert(1)</script> Friday on the field.", "audience_type": "school",
		"recipient_group": "all", "priority": "important", "pinned": true,
	})
	expect(t, res, http.StatusCreated, "publish")
	var item announcements.AnnouncementItem
	res.decode(t, &item)
	if item.State != announcements.StatePublished || !item.Pinned || !item.CanEdit || item.AuthorName != "Test admin" {
		t.Errorf("published = %+v", item)
	}
	id := fmt.Sprint(item.ID)

	// Everyone has it: plain text, stored as written
	for _, token := range []string{admin, teacher, student, parent} {
		page := e.feed(t, token, "")
		if len(page.Items) != 1 || page.Items[0].Body != "<script>alert(1)</script> Friday on the field." || page.Items[0].IsRead {
			t.Fatalf("feed = %+v", page)
		}
		if n := e.bell(t, token); n.Count != 1 || n.Capped {
			t.Errorf("bell = %+v", n)
		}
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/"+id+"/read", student, nil), http.StatusNoContent, "read")
	if n := e.bell(t, student); n.Count != 0 {
		t.Errorf("bell after reading = %+v", n)
	}
	// Marked unread again it counts again, until everything is marked read
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/"+id+"/unread", student, nil), http.StatusNoContent, "unread")
	if n := e.bell(t, student); n.Count != 1 || n.LatestUnreadAt == nil {
		t.Errorf("bell after marking unread = %+v", n)
	}
	if page := e.feed(t, student, "?unread=true"); len(page.Items) != 1 || page.Items[0].IsRead || page.Items[0].ReadAt != nil {
		t.Errorf("unread feed after marking unread = %+v", page)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/read-all", student, nil), http.StatusOK, "read all after unread")
	if n := e.bell(t, student); n.Count != 0 {
		t.Errorf("bell after marking all read = %+v", n)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/"+id+"/read", student, nil), http.StatusNoContent, "read again")
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/999999999/unread", student, nil), http.StatusNotFound, "unread an unknown item")
	res = e.do(t, http.MethodGet, "/api/v1/announcements/"+id, admin, nil)
	expect(t, res, http.StatusOK, "detail")
	res.decode(t, &item)
	if item.ReadCount == nil || *item.ReadCount != 1 || strings.Contains(string(res.body), "dismissed_count") {
		t.Errorf("detail = %s, want a read count of 1 and nothing dismissed", res.body)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/read-all", parent, map[string]any{"up_to": item.PublishAt}), http.StatusOK, "read all")
	if n := e.bell(t, parent); n.Count != 0 {
		t.Errorf("bell after marking all read = %+v", n)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/read-all", teacher, nil), http.StatusOK, "read all, no body")
	// Nothing can be dismissed: the route is gone, and the item stays
	for _, token := range []string{teacher, student, parent} {
		expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/"+id+"/dismiss", token, nil), http.StatusNotFound, "dismiss")
	}
	if page := e.feed(t, teacher, ""); len(page.Items) != 1 || !page.Items[0].IsRead {
		t.Errorf("teacher's feed after a dismissal attempt = %+v, want the item, read", page)
	}

	// Edited, then archived: gone from every feed, and final
	edit := map[string]any{"title": "Sports day moved", "body": "Now Saturday.", "audience_type": "school", "recipient_group": "students_and_parents"}
	expect(t, e.do(t, http.MethodPut, "/api/v1/announcements/"+id, admin, edit), http.StatusOK, "edit")
	if titles := titlesOf(e.feed(t, parent, "")); !slices.Equal(titles, []string{"Sports day moved"}) {
		t.Errorf("parent's feed after the edit = %q", titles)
	}
	if page := e.feed(t, admin, ""); len(page.Items) != 0 {
		t.Errorf("the admin still receives a learners' announcement: %q", titlesOf(page))
	}
	res = e.do(t, http.MethodPost, "/api/v1/announcements/"+id+"/archive", admin, nil)
	expect(t, res, http.StatusOK, "archive")
	expect(t, e.do(t, http.MethodPut, "/api/v1/announcements/"+id, admin, edit), http.StatusConflict, "edit archived")
	expect(t, e.do(t, http.MethodPost, "/api/v1/announcements/"+id+"/archive", admin, nil), http.StatusConflict, "archive twice")
	if page := e.feed(t, parent, ""); len(page.Items) != 0 {
		t.Errorf("an archived announcement is still in the feed: %+v", page)
	}
	var studio announcements.AnnouncementPage
	res = e.do(t, http.MethodGet, "/api/v1/announcements?state=archived", admin, nil)
	expect(t, res, http.StatusOK, "studio")
	res.decode(t, &studio)
	if len(studio.Items) != 1 || studio.Items[0].State != announcements.StateArchived || studio.Items[0].CanEdit {
		t.Errorf("archived studio = %+v", studio)
	}

	// A teacher writes to their own section only
	expect(t, e.do(t, http.MethodPost, "/api/v1/announcements", teacher, map[string]any{
		"title": "x", "body": "x", "audience_type": "school",
	}), http.StatusForbidden, "teacher to the school")
	res = e.do(t, http.MethodGet, "/api/v1/announcements/targets", teacher, nil)
	expect(t, res, http.StatusOK, "teacher's pickers")
	var pickers announcements.TargetCatalogResponse
	res.decode(t, &pickers)
	if pickers.Scope != "teaching" || len(pickers.Sections) != 1 || pickers.Sections[0].ID != c.section {
		t.Errorf("teacher's pickers = %+v", pickers)
	}
	res = e.do(t, http.MethodPost, "/api/v1/announcements", teacher, map[string]any{
		"title": "Science fair", "body": "Bring your projects.", "audience_type": "sections", "recipient_group": "parents",
		"targets": []map[string]any{{"type": "section", "id": c.section}},
	})
	expect(t, res, http.StatusCreated, "teacher to their section")
	if titles := titlesOf(e.feed(t, parent, "")); !slices.Equal(titles, []string{"Science fair"}) {
		t.Errorf("parent's feed = %q", titles)
	}
	if page := e.feed(t, student, ""); len(page.Items) != 0 {
		t.Errorf("a parents' announcement reached the student: %q", titlesOf(page))
	}

	// Malformed requests
	expect(t, e.do(t, http.MethodGet, "/api/v1/announcements/abc", admin, nil), http.StatusBadRequest, "bad id")
	expect(t, e.do(t, http.MethodGet, "/api/v1/announcements/999999999", admin, nil), http.StatusNotFound, "unknown id")
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/999999999/read", student, nil), http.StatusNotFound, "unknown item")
	expect(t, e.do(t, http.MethodPost, "/api/v1/announcements", admin, map[string]any{
		"title": "", "body": "x", "audience_type": "school",
	}), http.StatusBadRequest, "no title")
	expect(t, e.do(t, http.MethodPost, "/api/v1/announcements", admin, map[string]any{
		"title": "x", "body": "x", "audience_type": "grades", "recipient_group": "all", "targets": []map[string]any{{"type": "grade", "id": c.grade}},
	}), http.StatusBadRequest, "a grade reaching all")
	expect(t, e.do(t, http.MethodGet, "/api/v1/notifications?limit=500", student, nil), http.StatusBadRequest, "limit")
	expect(t, e.do(t, http.MethodGet, "/api/v1/notifications?cursor=nope", student, nil), http.StatusBadRequest, "cursor")

	// Another institution's account finds none of it
	other := e.newSchool(t)
	expect(t, e.do(t, http.MethodGet, "/api/v1/announcements/"+id, other.token(t, "admin"), nil), http.StatusNotFound, "another school's")
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/"+id+"/read", other.token(t, "student"), nil), http.StatusNotFound, "another school's item")

	// Every change is in the audit trail
	for action, want := range map[string]int{"announcement.created": 2, "announcement.updated": 1, "announcement.archived": 1} {
		if got := len(e.trail(t, s, action)); got != want {
			t.Errorf("%s recorded %d times, want %d", action, got, want)
		}
	}
}

func TestGradebookAndAttendanceRaiseAlerts(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.newNoticeClass(t, s)
	teacher, parent, student := s.token(t, "teacher"), s.token(t, "parent"), s.token(t, "student")
	today := time.Now().Format(time.DateOnly)

	// Results released reach the section's students and guardians
	res := e.do(t, http.MethodPost, "/api/v1/gradebook/assessments", teacher, map[string]any{
		"academic_term_id": c.term, "grade_id": c.grade, "section_id": c.section, "course_id": c.course,
		"title": "Unit test 3", "assessment_type": "quiz", "total_marks": 20, "passing_marks": 8, "assessment_date": today,
	})
	expect(t, res, http.StatusCreated, "create assessment")
	var roster struct {
		Assessment struct {
			ID int64 `json:"id"`
		} `json:"assessment"`
	}
	res.decode(t, &roster)
	assessment := fmt.Sprint(roster.Assessment.ID)
	expect(t, e.do(t, http.MethodPost, "/api/v1/gradebook/assessments/marks", teacher, map[string]any{
		"assessment_id": roster.Assessment.ID, "marks": []map[string]any{{"student_id": c.student, "marks_obtained": 17}},
	}), http.StatusOK, "marks")
	const released = "Results released: Unit test 3"
	if slices.Contains(titlesOf(e.feed(t, parent, "")), released) {
		t.Fatal("results alerted before release")
	}
	expect(t, e.do(t, http.MethodPatch, "/api/v1/gradebook/assessments/"+assessment+"/status", teacher, map[string]any{"status": "completed"}),
		http.StatusOK, "release")
	for _, token := range []string{parent, student} {
		page := e.feed(t, token, "?kind=alerts")
		if !slices.Equal(titlesOf(page), []string{released}) || page.Items[0].LinkPath != "/results" || page.Items[0].Kind != "result_release" {
			t.Errorf("alerts after the release = %+v", page)
		}
	}
	if n := e.bell(t, parent); n.Count != 1 {
		t.Errorf("parent's bell = %+v", n)
	}
	// Renamed once released, the alert takes the new title in place: the
	// same item at the same time, still read by whoever read it
	rename := func(title string) {
		t.Helper()
		expect(t, e.do(t, http.MethodPut, "/api/v1/gradebook/assessments/"+assessment, teacher, map[string]any{
			"title": title, "assessment_type": "quiz", "total_marks": 20, "passing_marks": 8, "assessment_date": today,
		}), http.StatusOK, "rename to "+title)
	}
	alert := e.feed(t, parent, "?kind=alerts").Items[0]
	expect(t, e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/notifications/%d/read", alert.ID), student, nil), http.StatusNoContent, "student reads the alert")
	rename("Unit test 3 (retake)")
	renamed := e.feed(t, parent, "?kind=alerts")
	if len(renamed.Items) != 1 || renamed.Items[0].ID != alert.ID || renamed.Items[0].Title != "Results released: Unit test 3 (retake)" ||
		renamed.Items[0].PublishAt != alert.PublishAt || !strings.Contains(renamed.Items[0].Body, "Unit test 3 (retake)") {
		t.Errorf("parent's alerts after the rename = %+v, want %d renamed in place", renamed.Items, alert.ID)
	}
	if page := e.feed(t, student, "?kind=alerts"); len(page.Items) != 1 || !page.Items[0].IsRead || page.Items[0].Title != "Results released: Unit test 3 (retake)" {
		t.Errorf("student's alerts after the rename = %+v, want it renamed and still read", page.Items)
	}
	// Withdrawn, the alert goes with them
	expect(t, e.do(t, http.MethodPatch, "/api/v1/gradebook/assessments/"+assessment+"/status", teacher, map[string]any{"status": "published"}),
		http.StatusOK, "withdraw")
	if page := e.feed(t, parent, "?kind=alerts"); len(page.Items) != 0 {
		t.Errorf("alerts after the withdrawal = %q", titlesOf(page))
	}
	// Renaming results not released raises nothing
	rename("Unit test 3 (final)")
	if page := e.feed(t, parent, "?kind=alerts"); len(page.Items) != 0 {
		t.Errorf("renaming withheld results alerted: %q", titlesOf(page))
	}

	// An absence reaches the guardians, and a correction retracts it
	register := func(status string) {
		t.Helper()
		expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", teacher, map[string]any{
			"section_id": c.section, "date": today, "records": []map[string]any{{"student_id": c.student, "status": status}},
		}), http.StatusOK, "register "+status)
	}
	register("absent")
	page := e.feed(t, parent, "?kind=attendance_alert")
	if len(page.Items) != 1 || page.Items[0].LinkPath != "/attendance" || page.Items[0].Priority != "important" {
		t.Fatalf("parent's absence alerts = %+v", page)
	}
	if page := e.feed(t, student, "?kind=attendance_alert"); len(page.Items) != 0 {
		t.Errorf("the absence alert reached the student: %q", titlesOf(page))
	}
	register("absent") // saved again: still one alert
	if page := e.feed(t, parent, "?kind=attendance_alert"); len(page.Items) != 1 {
		t.Errorf("a register saved twice raised %d alerts", len(page.Items))
	}
	register("present")
	if page := e.feed(t, parent, "?kind=attendance_alert"); len(page.Items) != 0 {
		t.Errorf("a corrected absence is still alerted: %q", titlesOf(page))
	}
}

// The bell lists newest first, so a school's standing pinned notices never
// hide what just arrived, and marks read up to the newest unread item.
func TestRecentSortAndMarkAllReadOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin, student := s.token(t, "admin"), s.token(t, "student")
	publish := func(title string, pinned bool) int64 {
		t.Helper()
		res := e.do(t, http.MethodPost, "/api/v1/announcements", admin, map[string]any{
			"title": title, "body": "Details.", "audience_type": "school", "recipient_group": "all", "pinned": pinned,
		})
		expect(t, res, http.StatusCreated, "publish "+title)
		var item announcements.AnnouncementItem
		res.decode(t, &item)
		return item.ID
	}
	// Nine standing pinned notices from last week, more than the bell shows
	for i := range 9 {
		publish(fmt.Sprintf("Standing notice %d", i+1), true)
	}
	if _, err := e.owner.Exec(context.Background(), `
		UPDATE announcements SET publish_at = date_trunc('milliseconds', NOW()) - interval '7 days' - id * interval '1 second'
		WHERE institution_id = $1`, s.id); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	fresh := publish("Fresh news", false)

	// Pinned first (the inbox), eight are all old notices
	if titles := titlesOf(e.feed(t, student, "?limit=8")); slices.Contains(titles, "Fresh news") {
		t.Errorf("the pinned-first page holds the fresh item: %q", titles)
	}
	// Newest first (the bell), the fresh item leads
	recent := e.feed(t, student, "?sort=recent&limit=8")
	if len(recent.Items) != 8 || recent.Items[0].ID != fresh || !recent.HasMore {
		t.Fatalf("recent page = %q (more %v), want Fresh news first", titlesOf(recent), recent.HasMore)
	}
	rest := e.feed(t, student, "?sort=recent&limit=8&cursor="+url.QueryEscape(recent.NextCursor))
	seen := map[int64]bool{}
	for _, it := range append(recent.Items, rest.Items...) {
		if seen[it.ID] {
			t.Errorf("%q listed twice", it.Title)
		}
		seen[it.ID] = true
	}
	if len(seen) != 10 || rest.HasMore {
		t.Errorf("recent pages hold %d items (more %v), want 10", len(seen), rest.HasMore)
	}
	// A cursor belongs to its order; an unknown order is refused
	expect(t, e.do(t, http.MethodGet, "/api/v1/notifications?limit=8&cursor="+url.QueryEscape(recent.NextCursor), student, nil),
		http.StatusBadRequest, "a recent cursor in the pinned order")
	expect(t, e.do(t, http.MethodGet, "/api/v1/notifications?sort=oldest", student, nil), http.StatusBadRequest, "sort=oldest")

	// The bell knows the newest unread item: marking all read up to it reads
	// everything counted, however few of them were loaded
	n := e.bell(t, student)
	if n.Count != 10 || n.LatestUnreadAt == nil || *n.LatestUnreadAt != recent.Items[0].PublishAt {
		t.Fatalf("bell = %+v, want 10 up to %s", n, recent.Items[0].PublishAt)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/notifications/read-all", student, map[string]any{"up_to": *n.LatestUnreadAt}),
		http.StatusOK, "read all")
	res := e.do(t, http.MethodGet, "/api/v1/notifications/unread-count", student, nil)
	expect(t, res, http.StatusOK, "bell")
	if strings.Contains(string(res.body), "latest_unread_at") {
		t.Errorf("a bell with nothing unread names a latest item: %s", res.body)
	}
	if n := e.bell(t, student); n.Count != 0 {
		t.Errorf("bell after marking all read = %+v", n)
	}
	// What arrives after is unread
	publish("Later news", false)
	if n := e.bell(t, student); n.Count != 1 {
		t.Errorf("bell after a new item = %+v", n)
	}
}

// Both lists narrow to a window of publish times, given as days (UTC) or
// exact RFC 3339 times; a malformed or inverted window is refused.
func TestDateRangeFiltersOverHTTP(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin, student := s.token(t, "admin"), s.token(t, "student")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	at := map[string]time.Time{}
	for _, d := range []int{20, 15, 10} {
		title := fmt.Sprintf("%d days ago", d)
		res := e.do(t, http.MethodPost, "/api/v1/announcements", admin, map[string]any{
			"title": title, "body": "Details.", "audience_type": "school", "recipient_group": "all",
		})
		expect(t, res, http.StatusCreated, "publish "+title)
		var item announcements.AnnouncementItem
		res.decode(t, &item)
		// Late in that UTC day, so a day's end bound must reach it
		at[title] = today.AddDate(0, 0, -d).Add(23*time.Hour + 59*time.Minute + 59*time.Second + 999*time.Millisecond)
		if _, err := e.owner.Exec(context.Background(), `UPDATE announcements SET publish_at = $2 WHERE id = $1`, item.ID, at[title]); err != nil {
			t.Fatalf("backdate: %v", err)
		}
	}
	day := func(d int) string { return today.AddDate(0, 0, -d).Format(time.DateOnly) }
	exact := func(title string) string { return url.QueryEscape(at[title].Format(time.RFC3339Nano)) }
	studioTitles := func(query string) []string {
		t.Helper()
		res := e.do(t, http.MethodGet, "/api/v1/announcements"+query, admin, nil)
		expect(t, res, http.StatusOK, "studio "+query)
		var page announcements.AnnouncementPage
		res.decode(t, &page)
		var titles []string
		for _, it := range page.Items {
			titles = append(titles, it.Title)
		}
		slices.Sort(titles)
		return titles
	}
	for query, want := range map[string][]string{
		"?from=" + day(15) + "&to=" + day(10): {"10 days ago", "15 days ago"},
		"?to=" + day(15):                      {"15 days ago", "20 days ago"},
		"?from=" + day(10):                    {"10 days ago"},
		"?from=" + exact("15 days ago") + "&to=" + exact("15 days ago"): {"15 days ago"},
		"?from=" + day(14) + "&to=" + day(11):                           nil,
	} {
		got := titlesOf(e.feed(t, student, query))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("feed %s = %q, want %q", query, got, want)
		}
		if got := titlesOf(e.feed(t, student, query+"&sort=recent")); len(got) != len(want) {
			t.Errorf("recent feed %s = %q, want %q", query, got, want)
		}
		if got := studioTitles(query); !slices.Equal(got, want) {
			t.Errorf("studio %s = %q, want %q", query, got, want)
		}
	}
	for _, path := range []string{"/api/v1/notifications", "/api/v1/announcements"} {
		for query, what := range map[string]string{
			"?from=yesterday":                     "a malformed from",
			"?to=" + day(1) + "T99":               "a malformed to",
			"?to=2026-02-30":                      "a day that does not exist",
			"?from=" + day(10) + "&to=" + day(15): "an inverted window",
			"?from=" + exact("10 days ago") + "&to=" + exact("15 days ago"): "an inverted window of times",
		} {
			token := student
			if path == "/api/v1/announcements" {
				token = admin
			}
			expect(t, e.do(t, http.MethodGet, path+query, token, nil), http.StatusBadRequest, path+": "+what)
		}
	}
}

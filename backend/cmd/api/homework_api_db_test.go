package main

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/homework"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

// The homework module (/api/v1/homework) end to end: who reaches which of
// its routes, uploading and downloading files over HTTP, and an assignment
// set, handed in, graded and announced.

// homeworkRoutes is every route of the module, with ids where it takes them.
var homeworkRoutes = []struct{ method, path string }{
	{http.MethodGet, "/api/v1/homework/summary"},
	{http.MethodGet, "/api/v1/homework/my"},
	{http.MethodGet, "/api/v1/homework/resources/my"},
	{http.MethodGet, "/api/v1/homework/999999999"},
	{http.MethodGet, "/api/v1/homework/resources/999999999"},
	{http.MethodGet, "/api/v1/homework/files/999999999/download"},
	{http.MethodGet, "/api/v1/homework"},
	{http.MethodGet, "/api/v1/homework/resources"},
	{http.MethodPost, "/api/v1/homework/files"},
	{http.MethodPut, "/api/v1/homework/999999999/submission"},
	{http.MethodGet, "/api/v1/homework/options"},
	{http.MethodPost, "/api/v1/homework"},
	{http.MethodPut, "/api/v1/homework/999999999"},
	{http.MethodPatch, "/api/v1/homework/999999999/status"},
	{http.MethodDelete, "/api/v1/homework/999999999"},
	{http.MethodGet, "/api/v1/homework/999999999/submissions"},
	{http.MethodGet, "/api/v1/homework/999999999/submissions/999999999"},
	{http.MethodPost, "/api/v1/homework/999999999/submissions/999999999/grade"},
	{http.MethodPost, "/api/v1/homework/resources"},
	{http.MethodPut, "/api/v1/homework/resources/999999999"},
	{http.MethodPatch, "/api/v1/homework/resources/999999999/status"},
	{http.MethodDelete, "/api/v1/homework/resources/999999999"},
}

// homeworkStatus is the status an account with the role's grants gets from
// a route holding nothing (ids that name nothing, empty bodies): 403 when
// the route refuses the role, else what the handler makes of it.
func homeworkStatus(slug, method, path string) int {
	key := method + " " + strings.ReplaceAll(path, "999999999", "{id}")
	learner := slug == "student" || slug == "parent"
	switch key {
	case "GET /api/v1/homework/summary", "GET /api/v1/homework/my", "GET /api/v1/homework/resources/my":
		return http.StatusOK
	case "GET /api/v1/homework/{id}", "GET /api/v1/homework/resources/{id}", "GET /api/v1/homework/files/{id}/download":
		return http.StatusNotFound
	case "POST /api/v1/homework/files":
		if slug == "parent" || slug == "exam_coordinator" {
			return http.StatusForbidden
		}
		return http.StatusUnsupportedMediaType // not multipart
	case "PUT /api/v1/homework/{id}/submission":
		if slug != "student" {
			return http.StatusForbidden
		}
		return http.StatusNotFound
	case "GET /api/v1/homework", "GET /api/v1/homework/resources":
		if learner {
			return http.StatusForbidden
		}
		return http.StatusOK
	}
	// Setting homework, sharing resources and grading
	if learner || slug == "exam_coordinator" {
		return http.StatusForbidden
	}
	switch key {
	case "GET /api/v1/homework/options":
		return http.StatusOK
	case "POST /api/v1/homework", "POST /api/v1/homework/resources", "PATCH /api/v1/homework/resources/{id}/status":
		return http.StatusBadRequest
	case "PATCH /api/v1/homework/{id}/status":
		return http.StatusBadRequest // no status
	case "POST /api/v1/homework/{id}/submissions/{id}/grade":
		return http.StatusNotFound
	}
	return http.StatusNotFound
}

func TestHomeworkRoutesFollowGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	e.newNoticeClass(t, s) // the student account is an enrolled learner
	admin := s.token(t, "admin")
	coordinator := e.tokenFor(t, e.onboard(t, s, admin, "exam_coordinator", http.StatusCreated).UserID)
	clerk := e.createRole(t, s, "Records Clerk", rbac.StudentsView)
	clerkToken := e.tokenFor(t, e.onboard(t, s, admin, clerk.Slug, http.StatusCreated).UserID)

	tokens := map[string]string{
		"admin": admin, "staff": s.token(t, "staff"), "teacher": s.token(t, "teacher"),
		"student": s.token(t, "student"), "parent": s.token(t, "parent"), "exam_coordinator": coordinator,
	}
	for _, r := range homeworkRoutes {
		what := r.method + " " + r.path
		expect(t, e.do(t, r.method, r.path, "", nil), http.StatusUnauthorized, "anonymous "+what)
		expect(t, e.do(t, r.method, r.path, clerkToken, map[string]any{}), http.StatusForbidden, "clerk "+what)
		for slug, token := range tokens {
			var body any
			if r.method != http.MethodGet && r.method != http.MethodDelete {
				body = map[string]any{}
			}
			expect(t, e.do(t, r.method, r.path, token, body), homeworkStatus(slug, r.method, r.path), slug+" "+what)
		}
	}
	// Bad input is a 400, never a 500
	for _, path := range []string{
		"/api/v1/homework/abc", "/api/v1/homework?limit=0", "/api/v1/homework?status=lost", "/api/v1/homework?due_from=soon",
		"/api/v1/homework?mine=maybe", "/api/v1/homework/my?state=lost", "/api/v1/homework/my?ward_id=x",
		"/api/v1/homework/my?cursor=@@", "/api/v1/homework/resources?resource_type=poem", "/api/v1/homework/files/abc/download",
	} {
		expect(t, e.do(t, http.MethodGet, path, admin, nil), http.StatusBadRequest, path)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/homework/my?ward_id=999999", s.token(t, "parent"), nil), http.StatusBadRequest, "a ward that is not theirs")
}

// multipartUpload posts one file as the "file" field.
func (e *env) multipartUpload(t *testing.T, token, name string, content []byte) response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("multipart: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/homework/files", &buf)
	req.RemoteAddr = fmt.Sprintf("10.9.%d.%d:4000", remoteSeq.Add(1)%250, remoteSeq.Load()%200+1)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return response{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

func (e *env) uploadFile(t *testing.T, token, name string, content []byte) homework.FileUpload {
	t.Helper()
	res := e.multipartUpload(t, token, name, content)
	expect(t, res, http.StatusCreated, "upload "+name)
	var f homework.FileUpload
	res.decode(t, &f)
	return f
}

var samplePDF = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")

func TestHomeworkFilesOverHTTP(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.MaxUploadBytes = 4096 })
	s := e.newSchool(t)
	c := e.newNoticeClass(t, s)
	teacher, student, parent := s.token(t, "teacher"), s.token(t, "student"), s.token(t, "parent")

	// Refused uploads: by content, by size, by shape
	expect(t, e.multipartUpload(t, student, "notes.pdf", []byte("<html><script>alert(1)</script></html>")), http.StatusUnsupportedMediaType, "HTML renamed .pdf")
	expect(t, e.multipartUpload(t, student, "logo.svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")), http.StatusUnsupportedMediaType, "an SVG")
	expect(t, e.multipartUpload(t, student, "run.exe", []byte("MZ\x90\x00\x03")), http.StatusUnsupportedMediaType, "an executable")
	expect(t, e.multipartUpload(t, student, "empty.pdf", nil), http.StatusBadRequest, "an empty file")
	// Over the limit as streamed, and (past the multipart allowance) as
	// declared: either way the limit is worded as configured, never "0 MiB"
	big := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 8192)...)
	huge := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 80<<10)...)
	for what, content := range map[string][]byte{"an oversized file": big, "a body past the multipart allowance": huge} {
		res := e.multipartUpload(t, student, "big.pdf", content)
		expect(t, res, http.StatusRequestEntityTooLarge, what)
		if msg := string(res.body); !strings.Contains(msg, "a file must be at most 4 KiB") || strings.Contains(msg, "MiB") {
			t.Errorf("%s: message %s", what, msg)
		}
	}
	expect(t, e.multipartUpload(t, parent, "x.pdf", samplePDF), http.StatusForbidden, "a guardian's upload")

	// The teacher's worksheet, attached to an assignment for the section
	sheet := e.uploadFile(t, teacher, `../../etc/"Work sheet";.pdf`, samplePDF)
	if sheet.Name != "Work sheet.pdf" || sheet.MimeType != "application/pdf" || sheet.Status != "pending" {
		t.Errorf("upload = %+v", sheet)
	}
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/files/%d/download", sheet.ID), student, nil), http.StatusNotFound, "another's pending upload")
	due := time.Now().Add(72 * time.Hour).Truncate(time.Minute).Format(time.RFC3339)
	maxMarks := 10
	res := e.do(t, http.MethodPost, "/api/v1/homework", teacher, map[string]any{
		"title": "Photosynthesis worksheet", "course_id": c.course, "audience_type": "sections",
		"targets": []map[string]any{{"type": "section", "id": c.section}}, "due_at": due, "max_marks": maxMarks,
		"status": "published", "attachments": []map[string]any{{"file_object_id": sheet.ID}},
	})
	expect(t, res, http.StatusCreated, "set homework")
	var assignment homework.AssignmentItem
	res.decode(t, &assignment)
	if len(assignment.Attachments) != 1 || assignment.Attachments[0].FileObjectID == nil || !assignment.CanGrade {
		t.Fatalf("assignment = %+v", assignment)
	}

	// The learner downloads it, as an attachment nothing will render
	download := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/files/%d/download", sheet.ID), student, nil)
	expect(t, download, http.StatusOK, "the learner downloads the worksheet")
	h := download.header
	if !bytes.Equal(download.body, samplePDF) || h.Get("Content-Type") != "application/pdf" ||
		h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") ||
		!strings.Contains(h.Get("Content-Disposition"), "Work sheet.pdf") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") ||
		h.Get("Content-Length") != fmt.Sprint(len(samplePDF)) || !strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Errorf("download headers = %v", h)
	}

	// The learner hands in a file and a link; the guardian cannot
	answers := e.uploadFile(t, student, "answers.pdf", samplePDF)
	submission := map[string]any{"attachments": []map[string]any{
		{"file_object_id": answers.ID}, {"external_url": "https://example.org/my-diagram", "label": "Diagram"},
	}}
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/homework/%d/submission", assignment.ID), parent, submission), http.StatusForbidden, "the guardian hands in")
	bad := map[string]any{"attachments": []map[string]any{{"external_url": "javascript:alert(1)"}}}
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/homework/%d/submission", assignment.ID), student, bad), http.StatusBadRequest, "a javascript: link")
	res = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/homework/%d/submission", assignment.ID), student, submission)
	expect(t, res, http.StatusOK, "the learner hands in")
	var mine homework.AssignmentDetail
	res.decode(t, &mine)
	if mine.Submission == nil || mine.Submission.Status != "submitted" || len(mine.Submission.Attachments) != 2 {
		t.Fatalf("handed in = %+v", mine.Submission)
	}
	// The learner's page checks files against the limits configured
	if mine.MaxUploadBytes != 4096 || mine.MaxAttachments != homework.MaxAttachments || len(mine.AllowedExtensions) == 0 {
		t.Errorf("the learner's upload limits = %d bytes, %d attachments, %v", mine.MaxUploadBytes, mine.MaxAttachments, mine.AllowedExtensions)
	}

	// The guardian and the teacher read the work; the guardian sees it read-only
	for who, token := range map[string]string{"guardian": parent, "teacher": teacher, "admin": s.token(t, "admin")} {
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/files/%d/download", answers.ID), token, nil), http.StatusOK, who+" downloads the work")
	}
	res = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/%d", assignment.ID), parent, nil)
	expect(t, res, http.StatusOK, "the guardian's view")
	var guardianView homework.AssignmentDetail
	res.decode(t, &guardianView)
	if guardianView.CanSubmit || guardianView.Submission == nil || len(guardianView.Assignment.Targets) != 0 {
		t.Errorf("guardian's view = %+v", guardianView)
	}

	// The teacher grades it from the roster; the learner hears of it
	res = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/%d/submissions", assignment.ID), teacher, nil)
	expect(t, res, http.StatusOK, "the roster")
	var roster homework.RosterPage
	res.decode(t, &roster)
	if roster.Summary.Expected != 1 || roster.Summary.Submitted != 1 || len(roster.Items) != 1 || roster.Items[0].SubmissionID == nil {
		t.Fatalf("roster = %+v", roster)
	}
	grade := fmt.Sprintf("/api/v1/homework/%d/submissions/%d/grade", assignment.ID, *roster.Items[0].SubmissionID)
	expect(t, e.do(t, http.MethodPost, grade, teacher, map[string]any{"marks_awarded": 11}), http.StatusBadRequest, "marks over the maximum")
	expect(t, e.do(t, http.MethodPost, grade, teacher, map[string]any{"marks_awarded": 8.5, "teacher_feedback": "Well labelled."}), http.StatusOK, "grade")
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/homework/%d/submission", assignment.ID), student, submission), http.StatusConflict, "changing graded work")
	feed := e.feed(t, student, "")
	var links []string
	for _, n := range feed.Items {
		links = append(links, n.LinkPath)
	}
	want := fmt.Sprintf("/homework?assignment=%d", assignment.ID)
	found := 0
	for _, l := range links {
		if l == want {
			found++
		}
	}
	if found != 2 { // the assignment set, and its grading
		t.Errorf("learner's alerts lead to %v, want two to %s", links, want)
	}

	// Work handed in keeps the assignment from being deleted
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/homework/%d", assignment.ID), teacher, nil), http.StatusConflict, "delete with work handed in")
	expect(t, e.do(t, http.MethodPatch, fmt.Sprintf("/api/v1/homework/%d/status", assignment.ID), teacher, map[string]any{"status": "archived"}), http.StatusOK, "archive")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/files/%d/download", sheet.ID), student, nil), http.StatusNotFound, "an archived assignment's file")

	e.flush(t)
	var n int
	if err := e.owner.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_logs WHERE institution_id = $1 AND category = 'homework'`, s.id).Scan(&n); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if n < 6 {
		t.Errorf("%d homework audit events", n)
	}
}

func TestHomeworkIsIsolatedBetweenInstitutions(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	ca := e.newNoticeClass(t, a)
	f := e.uploadFile(t, a.token(t, "teacher"), "sheet.pdf", samplePDF)
	res := e.do(t, http.MethodPost, "/api/v1/homework/resources", a.token(t, "admin"), map[string]any{
		"title": "Lab safety", "resource_type": "reading", "course_id": ca.course, "audience_type": "school", "status": "published",
		"external_url": "https://example.org/safety",
	})
	expect(t, res, http.StatusCreated, "share with the school")
	var resource homework.ResourceItem
	res.decode(t, &resource)
	other := b.token(t, "admin")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/resources/%d", resource.ID), other, nil), http.StatusNotFound, "another institution's resource")
	expect(t, e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/homework/resources/%d", resource.ID), other, nil), http.StatusNotFound, "delete another institution's resource")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/homework/files/%d/download", f.ID), other, nil), http.StatusNotFound, "another institution's file")
	res = e.do(t, http.MethodGet, "/api/v1/homework/resources", other, nil)
	expect(t, res, http.StatusOK, "another institution's library")
	var page homework.ResourcePage
	res.decode(t, &page)
	if len(page.Items) != 0 {
		t.Errorf("another institution's library = %+v", page.Items)
	}
	// The learner of the school sees it
	res = e.do(t, http.MethodGet, "/api/v1/homework/resources/my", a.token(t, "student"), nil)
	expect(t, res, http.StatusOK, "the learner's library")
	res.decode(t, &page)
	if len(page.Items) != 1 || page.Items[0].ID != resource.ID {
		t.Errorf("the learner's library = %+v", page.Items)
	}
}

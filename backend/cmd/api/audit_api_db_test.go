package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/audit"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

// These tests drive the audit trail end to end: changes made over HTTP and
// the events they leave, sign-ins and refused requests recorded in the
// background, and the trail read back by accounts granted system.audit.

// trailRow is an event as stored.
type trailRow struct {
	Action, Outcome, Severity, Summary      string
	ActorUserID                             *int64
	ActorRoleSlug, ActorIdentifier          string
	ResourceType, ResourceID, ResourceLabel string
	RequestID, IPAddress                    string
	Changes, Metadata                       map[string]any
}

// trail returns the school's events with the action, oldest first.
func (e *env) trail(t *testing.T, s school, action string) []trailRow {
	t.Helper()
	rows, err := e.owner.Query(context.Background(), `
		SELECT action, outcome, severity, summary, actor_user_id, actor_role_slug, actor_identifier,
		       resource_type, resource_id, resource_label, request_id, ip_address, changes, metadata
		FROM audit_logs WHERE institution_id = $1 AND action = $2 ORDER BY created_at, id`, s.id, action)
	if err != nil {
		t.Fatalf("trail: %v", err)
	}
	defer rows.Close()
	var out []trailRow
	for rows.Next() {
		var r trailRow
		var changes, metadata []byte
		if err := rows.Scan(&r.Action, &r.Outcome, &r.Severity, &r.Summary, &r.ActorUserID, &r.ActorRoleSlug, &r.ActorIdentifier,
			&r.ResourceType, &r.ResourceID, &r.ResourceLabel, &r.RequestID, &r.IPAddress, &changes, &metadata); err != nil {
			t.Fatalf("scan: %v", err)
		}
		_ = json.Unmarshal(changes, &r.Changes)
		_ = json.Unmarshal(metadata, &r.Metadata)
		out = append(out, r)
	}
	return out
}

// flush writes what the background writer holds: it closes it, so it is the
// last thing a test does with the router's sign-ins and refusals.
func (e *env) flush(t *testing.T) {
	t.Helper()
	if err := e.app.auditWriter.Close(context.Background()); err != nil {
		t.Fatalf("flush audit writer: %v", err)
	}
}

func TestAuditLogsFollowGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	auditor := e.createRole(t, s, "Auditor", rbac.SystemAudit)
	rolesOnly := e.createRole(t, s, "Access Manager", rbac.SystemRoles, rbac.StaffView)
	auditorToken := e.tokenFor(t, e.onboard(t, s, admin, auditor.Slug, http.StatusCreated).UserID)
	managerToken := e.tokenFor(t, e.onboard(t, s, admin, rolesOnly.Slug, http.StatusCreated).UserID)

	paths := []string{"/api/v1/audit-logs", "/api/v1/audit-logs/stats", "/api/v1/audit-logs/export"}
	for _, path := range paths {
		expect(t, e.do(t, http.MethodGet, path, "", nil), http.StatusUnauthorized, "anonymous "+path)
		expect(t, e.do(t, http.MethodGet, path, admin, nil), http.StatusOK, "admin "+path)
		// system.audit alone is enough; managing roles is not
		expect(t, e.do(t, http.MethodGet, path, auditorToken, nil), http.StatusOK, "auditor "+path)
		expect(t, e.do(t, http.MethodGet, path, managerToken, nil), http.StatusForbidden, "access manager "+path)
		for _, slug := range []string{"teacher", "student", "parent", "staff"} {
			expect(t, e.do(t, http.MethodGet, path, s.token(t, slug), nil), http.StatusForbidden, slug+" "+path)
		}
	}

	// Taking system.audit away closes the trail on the next request
	e.setGrants(t, s, auditor, rbac.StaffView)
	expect(t, e.do(t, http.MethodGet, "/api/v1/audit-logs", auditorToken, nil), http.StatusForbidden, "auditor without system.audit")

	// Every refusal is itself recorded, with who was refused
	e.flush(t)
	denied := e.trail(t, s, audit.ActionAccessDenied)
	if len(denied) != 3*5+1 {
		t.Fatalf("%d refusals recorded, want %d", len(denied), 3*5+1)
	}
	teacher := denied[1]
	if teacher.ActorUserID == nil || *teacher.ActorUserID != s.accounts["teacher"] || teacher.ActorRoleSlug != "teacher" ||
		teacher.Outcome != audit.OutcomeDenied || teacher.Metadata["required"] != "any of system.audit" ||
		teacher.Metadata["path"] != "/api/v1/audit-logs" || teacher.RequestID == "" || teacher.IPAddress == "" {
		t.Errorf("teacher's refusal = %+v", teacher)
	}
}

func TestChangesLeaveTheirEvents(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")

	expect(t, e.do(t, http.MethodPost, "/api/v1/departments", admin, map[string]string{"name": "Forensics"}), http.StatusCreated, "create department")
	created := e.trail(t, s, "department.created")
	if len(created) != 1 {
		t.Fatalf("%d department.created events, want 1", len(created))
	}
	if ev := created[0]; ev.ActorUserID == nil || *ev.ActorUserID != s.accounts["admin"] || ev.ResourceLabel != "Forensics" ||
		ev.RequestID == "" || !strings.HasPrefix(ev.IPAddress, "10.") || ev.ResourceID == "" {
		t.Errorf("department.created = %+v", ev)
	}

	// A role's grants, diffed; touching a system permission is critical
	clerk := e.createRole(t, s, "Clerk", rbac.StaffView)
	e.setGrants(t, s, clerk, rbac.StaffView, rbac.StudentsView)
	e.setGrants(t, s, clerk, rbac.StudentsView, rbac.SystemAudit)
	updates := e.trail(t, s, "role.updated")
	if len(updates) != 2 {
		t.Fatalf("%d role.updated events, want 2", len(updates))
	}
	diff := updates[0].Changes["permissions"].(map[string]any)
	if fmt.Sprint(diff["added"]) != "[students.view]" || fmt.Sprint(diff["removed"]) != "[]" || updates[0].Severity != audit.SeverityWarning {
		t.Errorf("first edit = %v (%s)", diff, updates[0].Severity)
	}
	diff = updates[1].Changes["permissions"].(map[string]any)
	if fmt.Sprint(diff["added"]) != "[system.audit]" || fmt.Sprint(diff["removed"]) != "[staff.view]" || updates[1].Severity != audit.SeverityCritical {
		t.Errorf("second edit = %v (%s)", diff, updates[1].Severity)
	}

	// A refused change leaves nothing: the last role manager's role keeps system.roles
	adminRole := fmt.Sprintf("/api/v1/institutional-roles/%d", s.roleIDs["admin"])
	expect(t, e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Administrator", Permissions: rbac.Strings(rbac.StaffEdit)}),
		http.StatusConflict, "admin role drops system.roles")
	if n := len(e.trail(t, s, "role.updated")); n != 2 {
		t.Errorf("%d role.updated events after a refused change, want still 2", n)
	}
	// Nor does an update refused for its input
	expect(t, e.do(t, http.MethodPut, "/api/v1/staff/999999999", admin, map[string]any{"full_name": "Nobody", "employee_id": "X"}),
		http.StatusNotFound, "update a missing staff member")
	if n := len(e.trail(t, s, "staff.updated")); n != 0 {
		t.Errorf("%d staff.updated events for a refused update", n)
	}

	// A register is one event, however many students it marks
	c := e.classroom(t, s)
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", admin, c.batch()), http.StatusOK, "save attendance")
	batches := e.trail(t, s, "attendance.batch.saved")
	if len(batches) != 1 || batches[0].Metadata["saved_count"] != float64(1) || batches[0].ResourceID != fmt.Sprint(c.section) {
		t.Errorf("attendance batches = %+v", batches)
	}
}

func TestSignInsAndRefusalsAreRecorded(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	email := "admin@" + s.domain
	e.setPassword(t, s.accounts["admin"], "Correct#Horse1")

	expect(t, login(t, e, s.id, email, "Correct#Horse1"), http.StatusOK, "sign in")
	for i := 0; i < 5; i++ {
		expect(t, login(t, e, s.id, email, "wrong"), http.StatusUnauthorized, "wrong password")
	}
	expect(t, login(t, e, s.id, email, "wrong"), http.StatusTooManyRequests, "throttled")
	expect(t, login(t, e, s.id, "nobody@"+s.domain, "whatever"), http.StatusUnauthorized, "unknown account")
	// Probes of institutions that do not exist are answered alike, and never
	// reach the trail (nor stop the rest of it being written)
	for i := 0; i < 3; i++ {
		expect(t, login(t, e, 999_999_999, email, "x"), http.StatusUnauthorized, "unknown institution")
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/staff", s.token(t, "student"), nil), http.StatusForbidden, "student reads staff")
	e.flush(t)

	ok := e.trail(t, s, audit.ActionLoginSucceeded)
	if len(ok) != 1 || ok[0].ActorUserID == nil || *ok[0].ActorUserID != s.accounts["admin"] || ok[0].ActorIdentifier != email {
		t.Errorf("sign-ins = %+v", ok)
	}
	failed := e.trail(t, s, audit.ActionLoginFailed)
	if len(failed) != 6 {
		t.Fatalf("%d failed sign-ins recorded, want 6", len(failed))
	}
	if f := failed[0]; f.Metadata["reason"] != "wrong_password" || f.ResourceID != fmt.Sprint(s.accounts["admin"]) || f.ActorUserID != nil {
		t.Errorf("wrong password = %+v", f)
	}
	if f := failed[5]; f.Metadata["reason"] != "unknown_account" || f.ResourceID != "" || f.ActorIdentifier != "nobody@"+s.domain {
		t.Errorf("unknown account = %+v", f)
	}
	var leaked int
	if err := e.owner.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM audit_logs
		WHERE institution_id = $1 AND (summary || changes::TEXT || metadata::TEXT || actor_identifier) ~ '(Correct#Horse1|whatever|"wrong")'`,
		s.id).Scan(&leaked); err != nil || leaked != 0 {
		t.Errorf("%d events hold a password (%v)", leaked, err)
	}
	throttled := e.trail(t, s, audit.ActionLoginThrottled)
	if len(throttled) != 1 || throttled[0].Outcome != audit.OutcomeDenied || throttled[0].Metadata["retry_after_s"] == nil {
		t.Errorf("throttled = %+v", throttled)
	}
	if n := len(e.trail(t, s, audit.ActionAccessDenied)); n != 1 {
		t.Errorf("%d refusals recorded, want 1", n)
	}
	var probes int
	if err := e.owner.QueryRow(context.Background(), "SELECT COUNT(*) FROM audit_logs WHERE institution_id = 999999999").Scan(&probes); err != nil || probes != 0 {
		t.Errorf("%d rows for an institution that does not exist (%v)", probes, err)
	}
	if st := e.app.auditWriter.Stats(); st.Failed != 0 || st.Dropped != 0 {
		t.Errorf("writer stats = %+v", st)
	}
}

// seedEvent writes an event straight into the school's trail.
func (e *env) seedEvent(t *testing.T, s school, action, summary, identifier string) {
	t.Helper()
	if _, err := e.owner.Exec(context.Background(), `
		INSERT INTO audit_logs (institution_id, category, action, outcome, summary, actor_identifier)
		VALUES ($1, 'system', $2, 'success', $3, $4)`, s.id, action, summary, identifier); err != nil {
		t.Fatalf("seed event: %v", err)
	}
}

func TestAuditLogsAreIsolatedAndPaged(t *testing.T) {
	e := newEnv(t)
	a, b := e.newSchool(t), e.newSchool(t)
	for i := 0; i < 7; i++ {
		e.seedEvent(t, a, "test.mine", fmt.Sprintf("A event %d", i), "")
	}
	e.seedEvent(t, b, "test.theirs", "B secret event", "")

	// Three pages of A's own events, and nothing of B's
	var summaries []string
	next := ""
	for pages := 0; ; pages++ {
		path := "/api/v1/audit-logs?limit=3&action=test.mine"
		if next != "" {
			path += "&cursor=" + url.QueryEscape(next)
		}
		res := e.do(t, http.MethodGet, path, a.token(t, "admin"), nil)
		expect(t, res, http.StatusOK, "page")
		var page audit.Page
		res.decode(t, &page)
		for _, it := range page.Items {
			summaries = append(summaries, it.Summary)
		}
		if !page.HasMore {
			if pages != 2 {
				t.Errorf("%d pages, want 3", pages+1)
			}
			break
		}
		next = page.NextCursor
	}
	if len(summaries) != 7 || summaries[0] != "A event 6" || summaries[6] != "A event 0" {
		t.Errorf("pages = %v", summaries)
	}
	res := e.do(t, http.MethodGet, "/api/v1/audit-logs?q=secret", a.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "search")
	if strings.Contains(string(res.body), "B secret") {
		t.Error("A's administrator read B's trail")
	}
	res = e.do(t, http.MethodGet, "/api/v1/audit-logs/export", a.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "export")
	if strings.Contains(string(res.body), "B secret") {
		t.Error("A's export holds B's trail")
	}
	var stats audit.Stats
	res = e.do(t, http.MethodGet, "/api/v1/audit-logs/stats?days=30", a.token(t, "admin"), nil)
	expect(t, res, http.StatusOK, "stats")
	res.decode(t, &stats)
	if stats.Days != 30 || stats.TotalEvents < 7 {
		t.Errorf("stats = %+v", stats)
	}

	for _, bad := range []string{
		"?limit=0", "?limit=101", "?limit=x", "?cursor=not-a-cursor", "?category=grades", "?outcome=ok",
		"?severity=high", "?from=yesterday", "?from=2026-11-02&to=2026-11-01", "?actor_user_id=-3",
		"?before_created_at=2026-01-01T00:00:00Z", "?action=DROP%20TABLE",
	} {
		expect(t, e.do(t, http.MethodGet, "/api/v1/audit-logs"+bad, a.token(t, "admin"), nil), http.StatusBadRequest, "list"+bad)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/audit-logs/stats?days=91", a.token(t, "admin"), nil), http.StatusBadRequest, "stats over 90 days")
}

func TestAuditExport(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	// Formulas, some hidden behind leading whitespace spreadsheets skip
	formulas := []string{"=cmd|' /C calc'!A0", "+1", "-1", "@SUM(A1:A9)", " =1+1", "\t+cmd", "  -2"}
	for _, cell := range formulas {
		e.seedEvent(t, s, "test.formula", cell, cell)
	}
	// Prose that merely starts with spaces is left as written
	e.seedEvent(t, s, "test.prose", "  hello", "  hello")

	res := e.do(t, http.MethodGet, "/api/v1/audit-logs/export?action=test.formula", admin, nil)
	expect(t, res, http.StatusOK, "export")
	if ct := res.header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q", ct)
	}
	if res.header.Get("X-Export-Count") != fmt.Sprint(len(formulas)) || res.header.Get("X-Export-Truncated") != "false" ||
		!strings.Contains(res.header.Get("Content-Disposition"), "attachment") {
		t.Errorf("headers = %v", res.header)
	}
	records, err := csv.NewReader(strings.NewReader(string(res.body))).ReadAll()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if len(records) != len(formulas)+1 || records[0][0] != "id" {
		t.Fatalf("%d records, header %v", len(records), records[0])
	}
	summary, identifier := -1, -1
	for i, h := range records[0] {
		switch h {
		case "summary":
			summary = i
		case "actor_identifier":
			identifier = i
		}
	}
	for _, rec := range records[1:] {
		for _, cell := range []string{rec[summary], rec[identifier]} {
			if !strings.HasPrefix(cell, "'") {
				t.Errorf("formula cell %q was not neutralized", cell)
			}
		}
	}
	res = e.do(t, http.MethodGet, "/api/v1/audit-logs/export?action=test.prose", admin, nil)
	expect(t, res, http.StatusOK, "export prose")
	if records, err = csv.NewReader(strings.NewReader(string(res.body))).ReadAll(); err != nil || len(records) != 2 ||
		records[1][summary] != "  hello" || records[1][identifier] != "  hello" {
		t.Errorf("prose export = %q, %v", records, err)
	}

	// The export is itself on the record, with what it was asked for
	exported := e.trail(t, s, audit.ActionExported)
	if len(exported) != 2 {
		t.Fatalf("%d exports recorded, want 2", len(exported))
	}
	ev := exported[0]
	filters, _ := ev.Metadata["filters"].(map[string]any)
	if ev.ActorUserID == nil || *ev.ActorUserID != s.accounts["admin"] || ev.Metadata["exported_count"] != float64(len(formulas)) ||
		ev.Metadata["truncated"] != false || filters["action"] != "test.formula" || ev.Severity != audit.SeverityWarning {
		t.Errorf("audit.exported = %+v", ev)
	}

	// The window is bounded, and so is every export
	expect(t, e.do(t, http.MethodGet, "/api/v1/audit-logs/export?from=2020-01-01&to="+time.Now().Format("2006-01-02"), admin, nil),
		http.StatusBadRequest, "export over years")
}

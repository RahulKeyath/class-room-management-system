package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/config"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

// These tests need no database: pgx pools connect lazily, and nothing here
// gets as far as a query.

// publicOrSelfRoutes are the only routes that may be served without a
// permission policy: those open to anyone, and those every signed-in account
// may call about itself. Anything else must declare the permissions it needs;
// adding a route to this list is a security decision, not a fix for a test.
var publicOrSelfRoutes = map[string]bool{
	"GET /health":                   true,
	"GET /ready":                    true,
	"POST /api/v1/auth/login":       true,
	"GET /api/v1/auth/me":           true,
	"GET /api/v1/institutions/":     true,
	"POST /api/v1/institutions/":    true,
	"GET /api/v1/institutions/{id}": true,
	"GET /api/v1/permissions/":      true,
	"GET /api/v1/dashboard/summary": true,
}

// unauthenticatedRoutes are the routes served without a token at all.
var unauthenticatedRoutes = map[string]bool{
	"GET /health":                   true,
	"GET /ready":                    true,
	"POST /api/v1/auth/login":       true,
	"GET /api/v1/institutions/":     true,
	"POST /api/v1/institutions/":    true,
	"GET /api/v1/institutions/{id}": true,
}

func testRouter(t *testing.T) chi.Routes {
	t.Helper()
	poolCfg, err := pgxpool.ParseConfig("postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	cfg := config.Config{Env: "development", JWTSecret: testSecret, RequestTimeout: 5 * time.Second}
	a := newApp(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = a.auditWriter.Close(context.Background()) })
	routes, ok := a.router().(chi.Routes)
	if !ok {
		t.Fatal("the router is not a chi router")
	}
	return routes
}

// routePolicy is a route and the permission policies it is served through.
type routePolicy struct {
	key      string // "GET /api/v1/students/"
	method   string
	pattern  string
	policies []httpx.Policy
}

// routePolicies walks every route, collecting the policies of the middleware
// it is served through: the routers' (r.Use) and the inline ones (r.With and
// r.Group), which chi chains into the endpoint.
func routePolicies(t *testing.T, routes chi.Routes) []routePolicy {
	t.Helper()
	probe := http.NotFoundHandler()
	var out []routePolicy
	err := chi.Walk(routes, func(method, pattern string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		rp := routePolicy{key: method + " " + pattern, method: method, pattern: pattern}
		collect := func(mws []func(http.Handler) http.Handler) {
			for _, mw := range mws {
				if ph, ok := mw(probe).(*httpx.PolicyHandler); ok {
					rp.policies = append(rp.policies, ph.Policy)
				}
			}
		}
		collect(middlewares)
		for h := handler; h != nil; {
			switch v := h.(type) {
			case *chi.ChainHandler:
				collect(v.Middlewares)
				h = v.Endpoint
			case *httpx.PolicyHandler:
				rp.policies = append(rp.policies, v.Policy)
				h = v.Next
			default:
				h = nil
			}
		}
		out = append(out, rp)
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

func TestAllAuthenticatedRoutesDeclarePermissionPolicy(t *testing.T) {
	routes := routePolicies(t, testRouter(t))
	seen := map[string]bool{}
	for _, rp := range routes {
		seen[rp.key] = true
		switch {
		case publicOrSelfRoutes[rp.key] && len(rp.policies) > 0:
			t.Errorf("%s is listed as public or self-only but declares %v; take it off the list", rp.key, rp.policies)
		case !publicOrSelfRoutes[rp.key] && len(rp.policies) == 0:
			t.Errorf("%s declares no permission policy: wrap it in httpx.RequirePermission, RequireAnyPermission or RequireAllPermissions", rp.key)
		}
	}
	for key := range publicOrSelfRoutes {
		if !seen[key] {
			t.Errorf("%s is allow-listed but no longer exists; remove it from publicOrSelfRoutes", key)
		}
	}
	// The walk reaches routes nested in groups and inline routers
	for _, key := range []string{
		"POST /api/v1/gradebook/assessments/marks",
		"GET /api/v1/syllabus/sections/{section_id}/courses/{course_id}",
		"GET /api/v1/attendance/at-risk",
		"POST /api/v1/staff/{id}/courses",
		"PATCH /api/v1/schedules/venues/{id}/status",
		"POST /api/v1/schedules/{id}/cancel",
		"DELETE /api/v1/schedules/{id}",
		"GET /api/v1/exams/summary",
		"DELETE /api/v1/exams/{id}",
		"POST /api/v1/homework/files",
		"GET /api/v1/homework/files/{id}/download",
		"PUT /api/v1/homework/{id}/submission",
		"POST /api/v1/homework/{id}/submissions/{submission_id}/grade",
		"PATCH /api/v1/homework/resources/{id}/status",
		"GET /api/v1/homework/resources/my",
		"POST /api/v1/staff-attendance/self/check-in",
		"POST /api/v1/staff-attendance/leaves/{id}/cancel",
		"POST /api/v1/staff-attendance/leaves/{id}/approve",
		"PATCH /api/v1/staff-attendance/coverages/{id}/status",
		"GET /api/v1/staff-attendance/coverages/candidates",
		"POST /api/v1/staff-attendance/register/batch",
		"GET /api/v1/staff-attendance/export",
		"PUT /api/v1/staff-attendance/leave-types/{id}",
	} {
		if !seen[key] {
			t.Errorf("the walk missed %s", key)
		}
	}
}

func TestRoutePoliciesNameKnownPermissions(t *testing.T) {
	for _, rp := range routePolicies(t, testRouter(t)) {
		for _, p := range rp.policies {
			if len(p.Permissions) == 0 {
				t.Errorf("%s: a policy naming no permission admits nobody", rp.key)
			}
			for _, perm := range p.Permissions {
				if !rbac.Known(perm) || len(perm) > rbac.MaxIDLen {
					t.Errorf("%s needs %q, which is not in rbac.Catalog", rp.key, perm)
				}
			}
		}
	}
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// Every route but the public ones refuses a request without a token: policies
// are only ever checked after authentication.
func TestProtectedRoutesRequireAToken(t *testing.T) {
	routes := testRouter(t)
	handler := routes.(http.Handler)
	for _, rp := range routePolicies(t, routes) {
		if unauthenticatedRoutes[rp.key] {
			continue
		}
		path := pathParam.ReplaceAllString(rp.pattern, "1")
		req := httptest.NewRequest(rp.method, path, strings.NewReader("{}"))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a token: status %d, want 401", rp.key, rec.Code)
		}
	}
}

func TestDefaultRolesGrantKnownPermissions(t *testing.T) {
	for _, dr := range role.DefaultInitialRoles {
		for _, p := range dr.Permissions {
			if !rbac.Known(rbac.Permission(p)) {
				t.Errorf("default role %s grants %q, which is not in rbac.Catalog", dr.Slug, p)
			}
		}
	}
	// The catalog the database is seeded with is the one the routes enforce
	if len(role.DefaultPermissions) != len(rbac.Catalog) {
		t.Fatalf("role.DefaultPermissions has %d entries, rbac.Catalog %d", len(role.DefaultPermissions), len(rbac.Catalog))
	}
	for i, p := range role.DefaultPermissions {
		if p.ID != string(rbac.Catalog[i].ID) {
			t.Errorf("permission %d: %s seeded, %s enforced", i, p.ID, rbac.Catalog[i].ID)
		}
	}
}

// The default roles keep each standard role's reach: no learner role can reach
// faculty or school-wide data, and the administrator can do everything there is.
func TestDefaultRoleGrants(t *testing.T) {
	admin := role.DefaultPermissionsFor("admin")
	for _, p := range []rbac.Permission{rbac.SystemRoles, rbac.StaffEdit, rbac.GradebookOversight, rbac.SyllabusManage, rbac.AttendanceEdit, rbac.AcademicsManage} {
		if !admin.Has(p) {
			t.Errorf("admin lacks %s", p)
		}
	}
	faculty := []rbac.Permission{
		rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit, rbac.AcademicsGrades,
		rbac.GradebookOversight, rbac.AcademicsTimetable, rbac.StudentsView, rbac.StaffView, rbac.SyllabusView,
		rbac.SyllabusDeliver, rbac.SyllabusManage, rbac.AcademicsCourses, rbac.SystemRoles,
	}
	for _, slug := range []string{"student", "parent"} {
		grants := role.DefaultPermissionsFor(slug)
		if !grants.HasAll(rbac.AttendanceSelf, rbac.GradebookSelf, rbac.SyllabusSelf, rbac.AcademicsTimetableSelf) {
			t.Errorf("%s lacks self-service: %v", slug, grants.Slice())
		}
		for _, p := range faculty {
			if grants.Has(p) {
				t.Errorf("%s is granted %s", slug, p)
			}
		}
	}
	teacher := role.DefaultPermissionsFor("teacher")
	for _, p := range []rbac.Permission{rbac.AttendanceEdit, rbac.GradebookOversight, rbac.SyllabusManage, rbac.AcademicsCourses, rbac.StaffEdit, rbac.SystemRoles} {
		if teacher.Has(p) {
			t.Errorf("teacher is granted the school-wide %s", p)
		}
	}
	// Announcements: everyone receives them; teachers send to what they
	// teach; administrators, staff and exam coordinators manage the board
	for _, slug := range []string{"admin", "staff", "exam_coordinator", "teacher", "student", "parent"} {
		if !role.DefaultPermissionsFor(slug).Has(rbac.AnnouncementsRead) {
			t.Errorf("%s does not receive announcements", slug)
		}
	}
	for _, slug := range []string{"student", "parent"} {
		if grants := role.DefaultPermissionsFor(slug); grants.HasAny(rbac.AnnouncementsSend, rbac.AnnouncementsManage) {
			t.Errorf("%s may send announcements: %v", slug, grants.Slice())
		}
	}
	if !teacher.Has(rbac.AnnouncementsSend) || teacher.Has(rbac.AnnouncementsManage) {
		t.Errorf("teacher should send to what they teach, and not manage: %v", teacher.Slice())
	}
	for _, slug := range []string{"admin", "staff", "exam_coordinator"} {
		if !role.DefaultPermissionsFor(slug).Has(rbac.AnnouncementsManage) {
			t.Errorf("%s does not manage announcements", slug)
		}
	}
	// Broadcasting is not administering access
	for _, p := range []rbac.Permission{rbac.AnnouncementsRead, rbac.AnnouncementsSend, rbac.AnnouncementsManage} {
		if slices.Contains(rbac.SystemPrivileges(), p) {
			t.Errorf("%s is a system privilege", p)
		}
	}
	// Scheduling: everyone has a schedule of their own but the operational
	// roles; teachers book for what they teach; administrators, staff and
	// exam coordinators manage venues and anyone's bookings
	for _, slug := range []string{"admin", "teacher", "student", "parent"} {
		if !role.DefaultPermissionsFor(slug).Has(rbac.SchedulingSelf) {
			t.Errorf("%s has no schedule of their own", slug)
		}
	}
	for _, slug := range []string{"admin", "staff", "exam_coordinator"} {
		if grants := role.DefaultPermissionsFor(slug); !grants.HasAll(rbac.SchedulingView, rbac.SchedulingManage) {
			t.Errorf("%s does not manage scheduling: %v", slug, grants.Slice())
		}
	}
	if !teacher.HasAll(rbac.SchedulingView, rbac.SchedulingBook) || teacher.Has(rbac.SchedulingManage) {
		t.Errorf("teacher should view and book for what they teach, and not manage: %v", teacher.Slice())
	}
	for _, slug := range []string{"student", "parent"} {
		if grants := role.DefaultPermissionsFor(slug); grants.HasAny(rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage) {
			t.Errorf("%s may browse or book schedules: %v", slug, grants.Slice())
		}
	}
	for _, p := range []rbac.Permission{rbac.SchedulingSelf, rbac.SchedulingView, rbac.SchedulingBook, rbac.SchedulingManage} {
		if slices.Contains(rbac.SystemPrivileges(), p) {
			t.Errorf("%s is a system privilege", p)
		}
	}
	// Examinations: learners and guardians see their own exams and nothing
	// else of the module; teachers book for what they teach; administrators,
	// staff and exam coordinators manage every exam
	for _, slug := range []string{"admin", "teacher", "student", "parent"} {
		if !role.DefaultPermissionsFor(slug).Has(rbac.ExamsSelf) {
			t.Errorf("%s has no exam schedule of their own", slug)
		}
	}
	for _, slug := range []string{"admin", "staff", "exam_coordinator"} {
		if grants := role.DefaultPermissionsFor(slug); !grants.HasAll(rbac.ExamsView, rbac.ExamsManage) {
			t.Errorf("%s does not manage examinations: %v", slug, grants.Slice())
		}
	}
	if !teacher.HasAll(rbac.ExamsView, rbac.ExamsBook) || teacher.Has(rbac.ExamsManage) {
		t.Errorf("teacher should view and book exams for what they teach, and not manage: %v", teacher.Slice())
	}
	for _, slug := range []string{"student", "parent"} {
		if grants := role.DefaultPermissionsFor(slug); grants.HasAny(rbac.ExamsView, rbac.ExamsBook, rbac.ExamsManage) {
			t.Errorf("%s may browse or book exams: %v", slug, grants.Slice())
		}
	}
	for _, p := range []rbac.Permission{rbac.ExamsSelf, rbac.ExamsView, rbac.ExamsBook, rbac.ExamsManage} {
		if slices.Contains(rbac.SystemPrivileges(), p) {
			t.Errorf("%s is a system privilege", p)
		}
	}
	// Homework: learners read and hand in their own; guardians read their
	// wards' and never hand anything in; teachers set and grade work for
	// what they teach; administrators and staff manage all of it; exam
	// coordinators read the board
	for _, slug := range []string{"admin", "teacher", "student", "parent"} {
		if !role.DefaultPermissionsFor(slug).Has(rbac.HomeworkSelf) {
			t.Errorf("%s has no homework of their own", slug)
		}
	}
	if student := role.DefaultPermissionsFor("student"); !student.Has(rbac.HomeworkSubmit) ||
		student.HasAny(rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage) {
		t.Errorf("student should hand in their own homework and nothing more: %v", student.Slice())
	}
	if parent := role.DefaultPermissionsFor("parent"); parent.HasAny(rbac.HomeworkSubmit, rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage) {
		t.Errorf("parent may hand in, browse or set homework: %v", parent.Slice())
	}
	if !teacher.HasAll(rbac.HomeworkView, rbac.HomeworkTeach) || teacher.HasAny(rbac.HomeworkManage, rbac.HomeworkSubmit) {
		t.Errorf("teacher should set homework for what they teach, and not manage or submit: %v", teacher.Slice())
	}
	for _, slug := range []string{"admin", "staff"} {
		if grants := role.DefaultPermissionsFor(slug); !grants.HasAll(rbac.HomeworkView, rbac.HomeworkManage) {
			t.Errorf("%s does not manage homework: %v", slug, grants.Slice())
		}
	}
	if coordinator := role.DefaultPermissionsFor("exam_coordinator"); !coordinator.Has(rbac.HomeworkView) ||
		coordinator.HasAny(rbac.HomeworkTeach, rbac.HomeworkManage, rbac.HomeworkSubmit) {
		t.Errorf("exam coordinator should only read the homework board: %v", coordinator.Slice())
	}
	for _, p := range []rbac.Permission{rbac.HomeworkSelf, rbac.HomeworkSubmit, rbac.HomeworkView, rbac.HomeworkTeach, rbac.HomeworkManage} {
		if slices.Contains(rbac.SystemPrivileges(), p) {
			t.Errorf("%s is a system privilege", p)
		}
	}
	// Staff attendance: every member of staff has their own attendance and
	// leave; staff keep the register, assign cover and export; only
	// administrators decide leave and set the policy. Learners and
	// guardians have none of it.
	staffAttendance := []rbac.Permission{
		rbac.StaffAttendanceSelf, rbac.StaffAttendanceView, rbac.StaffAttendanceMark,
		rbac.StaffAttendanceManage, rbac.StaffAttendanceExport,
	}
	if !admin.HasAll(staffAttendance...) {
		t.Errorf("admin lacks staff attendance: %v", admin.Slice())
	}
	for _, slug := range []string{"student", "parent"} {
		if grants := role.DefaultPermissionsFor(slug); grants.HasAny(staffAttendance...) {
			t.Errorf("%s is granted staff attendance: %v", slug, grants.Slice())
		}
	}
	if !teacher.Has(rbac.StaffAttendanceSelf) || teacher.HasAny(rbac.StaffAttendanceView, rbac.StaffAttendanceMark,
		rbac.StaffAttendanceManage, rbac.StaffAttendanceExport) {
		t.Errorf("teacher should have their own staff attendance and nothing more: %v", teacher.Slice())
	}
	if staffRole := role.DefaultPermissionsFor("staff"); !staffRole.HasAll(rbac.StaffAttendanceSelf, rbac.StaffAttendanceView,
		rbac.StaffAttendanceMark, rbac.StaffAttendanceExport) || staffRole.Has(rbac.StaffAttendanceManage) {
		t.Errorf("staff should keep the register and export, and not manage: %v", staffRole.Slice())
	}
	if coordinator := role.DefaultPermissionsFor("exam_coordinator"); !coordinator.Has(rbac.StaffAttendanceSelf) ||
		coordinator.HasAny(rbac.StaffAttendanceView, rbac.StaffAttendanceMark, rbac.StaffAttendanceManage, rbac.StaffAttendanceExport) {
		t.Errorf("exam coordinator should have their own staff attendance and nothing more: %v", coordinator.Slice())
	}
	for _, p := range staffAttendance {
		if slices.Contains(rbac.SystemPrivileges(), p) {
			t.Errorf("%s is a system privilege", p)
		}
	}
	if role.DefaultPermissionsFor("no_such_role") != nil {
		t.Error("an unknown slug has default grants")
	}
}

// Every staff attendance route is gated by staff attendance permissions
// alone, and none admits a learner's or a guardian's default grants.
func TestStaffAttendanceRoutePolicies(t *testing.T) {
	const prefix = "/api/v1/staff-attendance/"
	learners := map[string]rbac.Set{"student": role.DefaultPermissionsFor("student"), "parent": role.DefaultPermissionsFor("parent")}
	found := 0
	for _, rp := range routePolicies(t, testRouter(t)) {
		if !strings.HasPrefix(rp.pattern, prefix) {
			continue
		}
		found++
		if len(rp.policies) == 0 {
			t.Errorf("%s declares no policy", rp.key)
			continue
		}
		for _, p := range rp.policies {
			for _, perm := range p.Permissions {
				if !strings.HasPrefix(string(perm), "staff_attendance.") {
					t.Errorf("%s is gated by %s, not a staff attendance permission", rp.key, perm)
				}
			}
		}
		for slug, grants := range learners {
			admitted := true
			for _, p := range rp.policies {
				admitted = admitted && p.Allows(grants)
			}
			if admitted {
				t.Errorf("%s admits the default %s role", rp.key, slug)
			}
		}
	}
	if found != 25 {
		t.Errorf("found %d staff attendance routes, want 25", found)
	}
}

// Only uploads and downloads get the file-transfer deadline and skip compression
func TestFileTransferRoutes(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/v1/homework/files":              true,
		"/api/v1/homework/files/12/download":  true,
		"/api/v1/homework/files/12":           false,
		"/api/v1/homework/12":                 false,
		"/api/v1/homework/files/12/download/": false,
		"/api/v1/homeworkfiles":               false,
		"/api/v1/audit-logs/export":           false,
	} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if got := fileTransfer(r); got != want {
			t.Errorf("fileTransfer(%s) = %v, want %v", path, got, want)
		}
	}
}

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
)

// These tests drive the permission engine end to end: grants edited over
// HTTP, custom roles, scopes, escalation and lockout, each checked on the very
// next request with the tokens accounts already hold.

// tokenFor signs a token for an account as signing in would: its institution,
// role, key and token version as they are now.
func (e *env) tokenFor(t *testing.T, userID int64) string {
	t.Helper()
	var claims auth.Claims
	if err := e.owner.QueryRow(context.Background(), `
		SELECT id, institution_id, role_id, role, email, token_version FROM users WHERE id = $1`, userID).
		Scan(&claims.UserID, &claims.InstitutionID, &claims.RoleID, &claims.RoleSlug, &claims.Email, &claims.TokenVersion); err != nil {
		t.Fatalf("account %d: %v", userID, err)
	}
	token, err := auth.GenerateToken(claims, testSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return token
}

// createRole creates a custom role as the school's administrator.
func (e *env) createRole(t *testing.T, s school, name string, perms ...rbac.Permission) role.RoleDetail {
	t.Helper()
	res := e.do(t, http.MethodPost, "/api/v1/institutional-roles", s.token(t, "admin"),
		role.RoleRequest{Name: name, Department: "Academics", Permissions: rbac.Strings(perms...)})
	expect(t, res, http.StatusCreated, "create role "+name)
	var created role.RoleDetail
	res.decode(t, &created)
	return created
}

// setGrants replaces a role's permissions, keeping the rest of it.
func (e *env) setGrants(t *testing.T, s school, r role.RoleDetail, perms ...rbac.Permission) {
	t.Helper()
	res := e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", r.ID), s.token(t, "admin"), role.RoleRequest{
		Name: r.Name, Slug: r.Slug, Department: r.DepartmentName, Status: r.Status, Permissions: rbac.Strings(perms...),
	})
	expect(t, res, http.StatusOK, "edit role "+r.Slug)
}

var staffSeq int

// onboard makes a staff member with the role, as token (staff.edit) would.
func (e *env) onboard(t *testing.T, s school, token, roleSlug string, want int) staff.StaffProfileResponse {
	t.Helper()
	staffSeq++
	res := e.do(t, http.MethodPost, "/api/v1/staff", token, map[string]any{
		"full_name": fmt.Sprintf("Staff %d", staffSeq), "employee_id": fmt.Sprintf("EMP-%d-%d", staffSeq, time.Now().UnixNano()%1e6),
		"email": fmt.Sprintf("staff%d.%d@%s", staffSeq, time.Now().UnixNano()%1e6, s.domain), "role": roleSlug,
	})
	expect(t, res, want, "onboard as "+roleSlug)
	var created staff.StaffProfileResponse
	if want == http.StatusCreated {
		res.decode(t, &created)
	}
	return created
}

// classroom is a current term with one active section and one student in it.
type classroom struct {
	term, grade int32
	section     int64
	student     int64
}

func (e *env) classroom(t *testing.T, s school) classroom {
	t.Helper()
	ctx := context.Background()
	var c classroom
	today := time.Now()
	scan := func(what string, dest any, sql string, args ...any) {
		t.Helper()
		if err := e.owner.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatalf("fixture %s: %v", what, err)
		}
	}
	scan("term", &c.term, `
		INSERT INTO academic_terms (institution_id, name, code, start_date, end_date, is_current)
		VALUES ($1, 'Year', 'Y', $2, $3, TRUE) RETURNING id`, s.id, today.AddDate(0, -2, 0), today.AddDate(0, 6, 0))
	scan("grade", &c.grade, `INSERT INTO grades (institution_id, name, code) VALUES ($1, 'Grade 5', 'G5') RETURNING id`, s.id)
	scan("section", &c.section, `
		INSERT INTO classes (institution_id, academic_term_id, grade_id, name, section_name)
		VALUES ($1, $2, $3, 'Grade 5 - A', 'A') RETURNING id`, s.id, c.term, c.grade)
	scan("student", &c.student, `
		INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
		VALUES ($1, $2, 'R-1', $3, $4) RETURNING id`, s.id, s.accounts["student"], c.grade, c.section)
	// Attendance names its author with ON DELETE RESTRICT, so it goes before the school's accounts
	t.Cleanup(func() {
		if _, err := e.owner.Exec(context.Background(), "DELETE FROM attendance_records WHERE institution_id = $1", s.id); err != nil {
			t.Errorf("cleanup attendance: %v", err)
		}
	})
	return c
}

func (c classroom) batch() map[string]any {
	return map[string]any{
		"section_id": c.section, "date": time.Now().Format(time.DateOnly),
		"records": []map[string]any{{"student_id": c.student, "status": "present"}},
	}
}

func TestPermissionEditsTakeEffectOnTheNextRequest(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	teacher := s.token(t, "teacher")
	teacherRole := role.RoleDetail{ID: s.roleIDs["teacher"], Name: "Faculty", Slug: "teacher", DepartmentName: "Academics", Status: "active"}

	// The token is admitted to the register (an empty batch fails validation, past the policy)
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", teacher, map[string]any{}), http.StatusBadRequest, "teacher marks (cached)")

	// Revoking attendance.mark bites at once, for the token already held, with the grants just cached
	grants := role.DefaultPermissionsFor("teacher")
	delete(grants, rbac.AttendanceMark)
	e.setGrants(t, s, teacherRole, permissionsOf(grants)...)
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", teacher, map[string]any{}), http.StatusForbidden, "teacher marks after revocation")
	// ...and only that: the register can still be read with attendance.view
	expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/sections", teacher, nil), http.StatusNotFound, "teacher reads registers (no current term)")

	// Granting it back works the same way
	grants[rbac.AttendanceMark] = struct{}{}
	e.setGrants(t, s, teacherRole, permissionsOf(grants)...)
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", teacher, map[string]any{}), http.StatusBadRequest, "teacher marks after re-grant")

	// /auth/me says what the role grants now, never null
	res := e.do(t, http.MethodGet, "/api/v1/auth/me", teacher, nil)
	expect(t, res, http.StatusOK, "me")
	var me auth.UserResponse
	res.decode(t, &me)
	if me.RoleID != s.roleIDs["teacher"] || !slices.Contains(me.Permissions, string(rbac.AttendanceMark)) {
		t.Errorf("me = role %d, permissions %v", me.RoleID, me.Permissions)
	}
	empty := e.createRole(t, s, "Observer")
	observer := e.onboard(t, s, s.token(t, "admin"), empty.Slug, http.StatusCreated)
	res = e.do(t, http.MethodGet, "/api/v1/auth/me", e.tokenFor(t, observer.UserID), nil)
	expect(t, res, http.StatusOK, "observer me")
	if !bytes.Contains(res.body, []byte(`"permissions":[]`)) {
		t.Errorf("a role granting nothing lists %s, want permissions []", res.body)
	}
}

func permissionsOf(s rbac.Set) []rbac.Permission {
	out := make([]rbac.Permission, 0, len(s))
	for p := range s {
		out = append(out, p)
	}
	return out
}

func TestCustomRoleEndToEnd(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	e.classroom(t, s)
	dean := e.createRole(t, s, "Academic Dean", rbac.AcademicsView, rbac.AcademicsGrades, rbac.GradebookOversight, rbac.StudentsView)
	if dean.Slug != "academic_dean" {
		t.Fatalf("slug = %q", dean.Slug)
	}
	member := e.onboard(t, s, s.token(t, "admin"), dean.Slug, http.StatusCreated)
	if member.Role != "academic_dean" {
		t.Fatalf("onboarded with role %q", member.Role)
	}
	token := e.tokenFor(t, member.UserID)

	for _, rt := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/gradebook/institutional-overview"},
		{http.MethodGet, "/api/v1/gradebook/institutional-analytics"},
		{http.MethodGet, "/api/v1/gradebook/assessments"},
		{http.MethodGet, "/api/v1/students"},
		{http.MethodGet, "/api/v1/academics/terms"},
	} {
		expect(t, e.do(t, rt.method, rt.path, token, nil), http.StatusOK, "dean "+rt.method+" "+rt.path)
	}
	for _, rt := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/staff", map[string]any{}},
		{http.MethodPost, "/api/v1/attendance/batch", map[string]any{}},
		{http.MethodPost, "/api/v1/institutional-roles", role.RoleRequest{Name: "Sneaky"}},
		{http.MethodGet, "/api/v1/staff", nil},
		{http.MethodGet, "/api/v1/attendance/at-risk", nil},
		{http.MethodPost, "/api/v1/academics/terms", map[string]any{}},
		{http.MethodPost, "/api/v1/syllabus/units", map[string]any{}},
	} {
		expect(t, e.do(t, rt.method, rt.path, token, rt.body), http.StatusForbidden, "dean "+rt.method+" "+rt.path)
	}

	// The dashboard is the cards the role opens: the school's results and students
	res := e.do(t, http.MethodGet, "/api/v1/dashboard/summary", token, nil)
	expect(t, res, http.StatusOK, "dean dashboard")
	var sum struct {
		Role      string `json:"role"`
		Supported bool   `json:"supported"`
		School    *struct {
			StudentStats        *struct{} `json:"student_stats"`
			StaffStats          *struct{} `json:"staff_stats"`
			AttendanceStats     *struct{} `json:"attendance_stats"`
			InstitutionalReport *struct{} `json:"institutional_report"`
		} `json:"school"`
		Teacher *struct{} `json:"teacher"`
		Learner *struct{} `json:"learner"`
	}
	res.decode(t, &sum)
	if !sum.Supported || sum.Role != "academic_dean" || sum.School == nil || sum.School.StudentStats == nil ||
		sum.School.InstitutionalReport == nil || sum.School.StaffStats != nil || sum.School.AttendanceStats != nil {
		t.Errorf("dean dashboard = %s", res.body)
	}
	// It grades, but oversees the school too and teaches nothing: no teaching cards
	if sum.Teacher != nil || sum.Learner != nil {
		t.Errorf("dean dashboard has teaching or learner cards: %s", res.body)
	}
}

func TestAssignedScopeFollowsGrants(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.classroom(t, s)
	clerkRole := e.createRole(t, s, "Attendance Clerk", rbac.AttendanceView, rbac.AttendanceMark)
	clerk := e.onboard(t, s, s.token(t, "admin"), clerkRole.Slug, http.StatusCreated)
	token := e.tokenFor(t, clerk.UserID)

	// Without attendance.edit, only sections the account is assigned to
	res := e.do(t, http.MethodPost, "/api/v1/attendance/batch", token, c.batch())
	expect(t, res, http.StatusForbidden, "clerk marks an unassigned section")
	if !bytes.Contains(res.body, []byte("you do not teach this section")) {
		t.Errorf("refusal = %s, want ErrNotAssigned", res.body)
	}
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/attendance/roster?section_id=%d", c.section), token, nil), http.StatusForbidden, "clerk reads an unassigned roster")
	var summary struct {
		Sections []struct{} `json:"sections"`
	}
	res = e.do(t, http.MethodGet, "/api/v1/attendance/sections", token, nil)
	expect(t, res, http.StatusOK, "clerk lists sections")
	res.decode(t, &summary)
	if len(summary.Sections) != 0 {
		t.Errorf("clerk sees %d sections, want none", len(summary.Sections))
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/at-risk", token, nil), http.StatusForbidden, "clerk reads the school's at-risk list")

	// Assigned as class teacher, the section opens
	if _, err := e.owner.Exec(context.Background(), "UPDATE classes SET teacher_id = $1 WHERE id = $2", clerk.UserID, c.section); err != nil {
		t.Fatalf("assign: %v", err)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", token, c.batch()), http.StatusOK, "clerk marks an assigned section")
	if _, err := e.owner.Exec(context.Background(), "UPDATE classes SET teacher_id = NULL WHERE id = $1", c.section); err != nil {
		t.Fatalf("unassign: %v", err)
	}
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", token, c.batch()), http.StatusForbidden, "clerk marks after unassignment")

	// attendance.edit widens the scope to every section, on the next request
	e.setGrants(t, s, clerkRole, rbac.AttendanceView, rbac.AttendanceMark, rbac.AttendanceEdit)
	expect(t, e.do(t, http.MethodPost, "/api/v1/attendance/batch", token, c.batch()), http.StatusOK, "clerk with oversight marks any section")
	res = e.do(t, http.MethodGet, "/api/v1/attendance/sections", token, nil)
	expect(t, res, http.StatusOK, "clerk with oversight lists sections")
	res.decode(t, &summary)
	if len(summary.Sections) != 1 {
		t.Errorf("clerk with oversight sees %d sections, want 1", len(summary.Sections))
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/at-risk", token, nil), http.StatusOK, "clerk with oversight reads at-risk")
}

func TestLearnersOnlyEverSeeTheirOwn(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.classroom(t, s)
	ctx := context.Background()
	// Another student of the school, and a guardian linked to the first alone
	var otherUser, other, guardian int64
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO users (institution_id, role_id, email, full_name, role, status)
		VALUES ($1, $2, $3, 'Other Student', 'student', 'active') RETURNING id`,
		s.id, s.roleIDs["student"], "other@"+s.domain).Scan(&otherUser); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
		VALUES ($1, $2, 'R-2', $3, $4) RETURNING id`, s.id, otherUser, c.grade, c.section).Scan(&other); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if err := e.owner.QueryRow(ctx, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '1') RETURNING id`,
		s.id, s.accounts["parent"]).Scan(&guardian); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if _, err := e.owner.Exec(ctx, `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, c.student, guardian); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	var history struct {
		Student struct {
			ID int64 `json:"id"`
		} `json:"student"`
	}
	// A student naming another student still gets their own
	res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/attendance/my?student_id=%d", other), s.token(t, "student"), nil)
	expect(t, res, http.StatusOK, "student history")
	res.decode(t, &history)
	if history.Student.ID != c.student {
		t.Errorf("student was shown student %d, want their own %d", history.Student.ID, c.student)
	}
	// A guardian gets their ward, and is refused anyone else's child
	parent := s.token(t, "parent")
	res = e.do(t, http.MethodGet, "/api/v1/attendance/my", parent, nil)
	expect(t, res, http.StatusOK, "guardian history")
	res.decode(t, &history)
	if history.Student.ID != c.student {
		t.Errorf("guardian was shown student %d, want their ward %d", history.Student.ID, c.student)
	}
	for _, path := range []string{"/api/v1/attendance/my", "/api/v1/gradebook/report-card", "/api/v1/timetable/my"} {
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s?student_id=%d", path, other), parent, nil), http.StatusBadRequest, "guardian names another child: "+path)
	}
	// An account linked to no learner has none, whatever its grants say
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/attendance/my?student_id=%d", other), e.tokenFor(t, otherUser), nil), http.StatusOK, "other student")
	selfOnly := e.createRole(t, s, "Self Service", rbac.AttendanceSelf, rbac.GradebookSelf)
	nobody := e.onboard(t, s, s.token(t, "admin"), selfOnly.Slug, http.StatusCreated)
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/attendance/my?student_id=%d", c.student), e.tokenFor(t, nobody.UserID), nil), http.StatusNotFound, "unlinked account")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/gradebook/report-card?student_id=%d", c.student), e.tokenFor(t, nobody.UserID), nil), http.StatusNotFound, "unlinked account's results")
}

func TestPrivilegeEscalationIsRefused(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	hrRole := e.createRole(t, s, "HR Officer", rbac.StaffView, rbac.StaffEdit)
	auditor := e.createRole(t, s, "Auditor", rbac.SystemAudit)
	hr := e.onboard(t, s, admin, hrRole.Slug, http.StatusCreated)
	token := e.tokenFor(t, hr.UserID)

	// Staff editors list roles (to pick one) but cannot change them
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", token, nil), http.StatusOK, "hr lists roles")
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", token, role.RoleRequest{Name: "Sneaky"}), http.StatusForbidden, "hr creates a role")

	// ...and hand out unprivileged roles, custom ones included, but nothing administering access
	e.onboard(t, s, token, "teacher", http.StatusCreated)
	e.onboard(t, s, token, hrRole.Slug, http.StatusCreated)
	e.onboard(t, s, token, "admin", http.StatusForbidden)
	e.onboard(t, s, token, auditor.Slug, http.StatusForbidden)
	e.onboard(t, s, token, "student", http.StatusBadRequest)
	e.onboard(t, s, token, "no_such_role", http.StatusBadRequest)
	inactive := e.createRole(t, s, "Retired Role")
	e.setGrants(t, s, role.RoleDetail{ID: inactive.ID, Name: inactive.Name, Slug: inactive.Slug, DepartmentName: "Academics", Status: "inactive"})
	e.onboard(t, s, token, inactive.Slug, http.StatusBadRequest)

	// Nor move anyone into, or out of, such a role
	teacher := e.onboard(t, s, admin, "teacher", http.StatusCreated)
	update := func(token string, id int64, roleSlug string) response {
		return e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/staff/%d", id), token, map[string]any{
			"full_name": teacher.FullName, "employee_id": fmt.Sprintf("UPD-%d", id), "role": roleSlug,
		})
	}
	expect(t, update(token, teacher.ID, "admin"), http.StatusForbidden, "hr promotes a teacher to admin")
	expect(t, update(token, teacher.ID, auditor.Slug), http.StatusForbidden, "hr makes a teacher an auditor")
	principal := e.onboard(t, s, admin, "admin", http.StatusCreated)
	expect(t, update(token, principal.ID, "teacher"), http.StatusForbidden, "hr demotes an administrator")

	// An administrator may; the account's tokens stop working at once
	before := e.tokenFor(t, teacher.UserID)
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", before, nil), http.StatusOK, "teacher before the change")
	res := update(admin, teacher.ID, hrRole.Slug)
	expect(t, res, http.StatusOK, "admin moves a teacher to HR")
	var moved staff.StaffProfileResponse
	res.decode(t, &moved)
	if moved.Role != hrRole.Slug {
		t.Errorf("moved to %q, want %q", moved.Role, hrRole.Slug)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", before, nil), http.StatusUnauthorized, "teacher's old token after the change")
	expect(t, e.do(t, http.MethodGet, "/api/v1/staff", e.tokenFor(t, teacher.UserID), nil), http.StatusOK, "new token with the new role")
}

func TestInstitutionKeepsSomeoneWhoCanManageRoles(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	adminRole := fmt.Sprintf("/api/v1/institutional-roles/%d", s.roleIDs["admin"])

	// The administrator role may not give up system.roles while nobody else holds it
	res := e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Administrator", Permissions: rbac.Strings(rbac.StaffEdit)})
	expect(t, res, http.StatusConflict, "admin role drops system.roles")
	if !bytes.Contains(res.body, []byte(role.ErrLastRoleAdmin.Error())) {
		t.Errorf("refusal = %s", res.body)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", admin, nil), http.StatusOK, "admin still manages roles")

	// Nor may the last administrator be moved to another role
	var staffID int64
	if err := e.owner.QueryRow(context.Background(), `
		INSERT INTO staff_profiles (institution_id, user_id, employee_id, designation) VALUES ($1, $2, 'ADM-1', 'Principal') RETURNING id`,
		s.id, s.accounts["admin"]).Scan(&staffID); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/staff/%d", staffID), admin, map[string]any{
		"full_name": "Test admin", "employee_id": "ADM-1", "role": "teacher",
	}), http.StatusConflict, "last administrator demoted")

	// With a second role manager, either change is fine
	deputy := e.createRole(t, s, "Deputy", rbac.SystemRoles)
	e.onboard(t, s, admin, deputy.Slug, http.StatusCreated)
	expect(t, e.do(t, http.MethodPut, adminRole, admin, role.RoleRequest{Name: "Administrator", Permissions: rbac.Strings(rbac.StaffEdit, rbac.StaffView)}), http.StatusOK, "admin role drops system.roles with a deputy")
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", admin, nil), http.StatusOK, "admin keeps staff.edit to list roles")
	expect(t, e.do(t, http.MethodPost, "/api/v1/institutional-roles", admin, role.RoleRequest{Name: "Too Late"}), http.StatusForbidden, "admin without system.roles creates a role")
}

func TestDeactivatedRoleLocksOutItsTokens(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	registrar := e.createRole(t, s, "Registrar", rbac.StudentsView)
	member := e.onboard(t, s, s.token(t, "admin"), registrar.Slug, http.StatusCreated)
	token := e.tokenFor(t, member.UserID)
	expect(t, e.do(t, http.MethodGet, "/api/v1/students", token, nil), http.StatusOK, "registrar before deactivation")

	e.setGrants(t, s, role.RoleDetail{ID: registrar.ID, Name: registrar.Name, Slug: registrar.Slug, DepartmentName: "Academics", Status: "inactive"}, rbac.StudentsView)
	expect(t, e.do(t, http.MethodGet, "/api/v1/students", token, nil), http.StatusUnauthorized, "registrar after deactivation")
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", token, nil), http.StatusUnauthorized, "registrar's profile after deactivation")

	// Reactivated, the same token works again: nothing about the account changed
	e.setGrants(t, s, role.RoleDetail{ID: registrar.ID, Name: registrar.Name, Slug: registrar.Slug, DepartmentName: "Academics", Status: "active"}, rbac.StudentsView)
	expect(t, e.do(t, http.MethodGet, "/api/v1/students", token, nil), http.StatusOK, "registrar after reactivation")
}

func TestRoleKeyRenameFollowsItsAccounts(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	r := e.createRole(t, s, "Counselor", rbac.StudentsView)
	member := e.onboard(t, s, s.token(t, "admin"), r.Slug, http.StatusCreated)
	old := e.tokenFor(t, member.UserID)

	expect(t, e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/institutional-roles/%d", r.ID), s.token(t, "admin"), role.RoleRequest{
		Name: "Student Counselor", Slug: "student_counselor", Department: "Academics", Permissions: rbac.Strings(rbac.StudentsView),
	}), http.StatusOK, "rekey role")
	var slug string
	if err := e.owner.QueryRow(context.Background(), "SELECT role FROM users WHERE id = $1", member.UserID).Scan(&slug); err != nil || slug != "student_counselor" {
		t.Fatalf("account's role key = %q, %v", slug, err)
	}
	// A token naming the old key no longer matches the account, so it signs in again
	expect(t, e.do(t, http.MethodGet, "/api/v1/students", old, nil), http.StatusUnauthorized, "token with the old key")
	expect(t, e.do(t, http.MethodGet, "/api/v1/students", e.tokenFor(t, member.UserID), nil), http.StatusOK, "token with the new key")
}

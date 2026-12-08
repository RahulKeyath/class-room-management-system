package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/staff"
)

// These tests check that an account's sign-in follows the profile it signs in
// for: staff who leave, and students who leave, are signed out at once and
// cannot sign in again until they return.

const lifecyclePassword = "Lifecycle#2026"

// loginStatus signs in with the account's email and the lifecycle password.
func (e *env) loginStatus(t *testing.T, s school, email string) int {
	t.Helper()
	return login(t, e, s.id, email, lifecyclePassword).status
}

func (e *env) loginStatusOf(t *testing.T, s school, userID int64) string {
	t.Helper()
	var status string
	if err := e.owner.QueryRow(context.Background(), "SELECT status FROM users WHERE id = $1", userID).Scan(&status); err != nil {
		t.Fatalf("account %d: %v", userID, err)
	}
	return status
}

// updateStaff replaces a staff member's details, keeping all but the status.
func (e *env) updateStaff(t *testing.T, token string, member staff.StaffProfileResponse, status string) response {
	t.Helper()
	return e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/staff/%d", member.ID), token, map[string]any{
		"full_name": member.FullName, "employee_id": member.EmployeeID, "status": status,
	})
}

func TestStaffWhoLeaveAreSignedOut(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	member := e.onboard(t, s, admin, "teacher", http.StatusCreated)
	e.setPassword(t, member.UserID, lifecyclePassword)
	if got := e.loginStatus(t, s, member.Email); got != http.StatusOK {
		t.Fatalf("login before leaving: %d", got)
	}
	token := e.tokenFor(t, member.UserID)
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", token, nil), http.StatusOK, "session before leaving")

	for _, left := range []string{"resigned", "retired"} {
		expect(t, e.updateStaff(t, admin, member, left), http.StatusOK, "mark "+left)
		// The token held is refused on its next request, and signing in fails
		expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", token, nil), http.StatusUnauthorized, "session after "+left)
		if got := e.loginStatus(t, s, member.Email); got != http.StatusUnauthorized {
			t.Fatalf("login after %s: %d, want 401", left, got)
		}
		if got := e.loginStatusOf(t, s, member.UserID); got != "inactive" {
			t.Fatalf("account status after %s = %q", left, got)
		}
	}

	// Back on the payroll (on leave counts), they sign in again
	expect(t, e.updateStaff(t, admin, member, "on_leave"), http.StatusOK, "mark on leave")
	if got := e.loginStatus(t, s, member.Email); got != http.StatusOK {
		t.Fatalf("login on leave: %d, want 200", got)
	}
	expect(t, e.updateStaff(t, admin, member, "active"), http.StatusOK, "mark active")
	if got := e.loginStatus(t, s, member.Email); got != http.StatusOK {
		t.Fatalf("login back at work: %d, want 200", got)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", e.tokenFor(t, member.UserID), nil), http.StatusOK, "new session")

	// Onboarding someone who has already left records them without a sign-in
	departed := e.onboard(t, s, admin, "teacher", http.StatusCreated)
	if got := e.loginStatusOf(t, s, departed.UserID); got != "active" {
		t.Fatalf("new member status = %q", got)
	}
	retired := func() staff.StaffProfileResponse {
		staffSeq++
		res := e.do(t, http.MethodPost, "/api/v1/staff", admin, map[string]any{
			"full_name": "Retired Teacher", "employee_id": fmt.Sprintf("RET-%d", staffSeq),
			"email": fmt.Sprintf("retired%d@%s", staffSeq, s.domain), "role": "teacher", "status": "retired",
		})
		expect(t, res, http.StatusCreated, "onboard retired")
		var created staff.StaffProfileResponse
		res.decode(t, &created)
		return created
	}()
	if got := e.loginStatusOf(t, s, retired.UserID); got != "inactive" {
		t.Fatalf("retired onboarding status = %q, want inactive", got)
	}

	// A suspension made elsewhere is never lifted by a profile edit
	if _, err := e.owner.Exec(context.Background(), "UPDATE users SET status = 'suspended' WHERE id = $1", member.UserID); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	expect(t, e.updateStaff(t, admin, member, "active"), http.StatusOK, "edit a suspended member")
	if got := e.loginStatusOf(t, s, member.UserID); got != "suspended" {
		t.Fatalf("suspension lifted by an edit: %q", got)
	}
}

func TestLastRoleManagerCannotLeave(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	admin := s.token(t, "admin")
	var principal staff.StaffProfileResponse
	if err := e.owner.QueryRow(context.Background(), `
		INSERT INTO staff_profiles (institution_id, user_id, employee_id, designation) VALUES ($1, $2, 'ADM-1', 'Principal')
		RETURNING id, user_id, employee_id`, s.id, s.accounts["admin"]).Scan(&principal.ID, &principal.UserID, &principal.EmployeeID); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	principal.FullName = "Test admin"

	for _, left := range []string{"resigned", "retired"} {
		res := e.updateStaff(t, admin, principal, left)
		expect(t, res, http.StatusConflict, "last role manager "+left)
	}
	if got := e.loginStatusOf(t, s, principal.UserID); got != "active" {
		t.Fatalf("last role manager's status = %q", got)
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/institutional-roles", admin, nil), http.StatusOK, "admin still signed in")

	// A staff editor may not sign out an account administering access at all
	hrRole := e.createRole(t, s, "HR Officer", rbac.StaffView, rbac.StaffEdit)
	hr := e.tokenFor(t, e.onboard(t, s, admin, hrRole.Slug, http.StatusCreated).UserID)
	deputy := e.onboard(t, s, admin, "admin", http.StatusCreated)
	expect(t, e.updateStaff(t, hr, deputy, "resigned"), http.StatusForbidden, "hr signs out an administrator")
	if got := e.loginStatusOf(t, s, deputy.UserID); got != "active" {
		t.Fatalf("deputy's status = %q", got)
	}

	// With a second role manager, either may leave
	expect(t, e.updateStaff(t, admin, deputy, "resigned"), http.StatusOK, "deputy resigns")
	expect(t, e.updateStaff(t, admin, principal, "resigned"), http.StatusConflict, "principal resigns once the deputy has")
	expect(t, e.updateStaff(t, admin, deputy, "active"), http.StatusOK, "deputy returns")
	expect(t, e.updateStaff(t, admin, principal, "retired"), http.StatusOK, "principal retires with a deputy in place")
	expect(t, e.do(t, http.MethodGet, "/api/v1/auth/me", admin, nil), http.StatusUnauthorized, "retired principal's session")
}

func TestStudentsWhoLeaveAreSignedOut(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.classroom(t, s)
	registrar := s.token(t, "staff")
	userID := s.accounts["student"]
	email := "student@" + s.domain
	e.setPassword(t, userID, lifecyclePassword)
	token := e.tokenFor(t, userID)
	update := func(status string) response {
		return e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/students/%d", c.student), registrar, map[string]any{
			"full_name": "Test student", "admission_number": "R-1", "grade_id": c.grade, "section_id": c.section,
			"enrollment_status": status,
		})
	}
	expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/my", token, nil), http.StatusOK, "student before leaving")

	for _, left := range []string{"inactive", "transferred", "graduated"} {
		expect(t, update(left), http.StatusOK, "mark "+left)
		expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/my", token, nil), http.StatusUnauthorized, "session after "+left)
		if got := e.loginStatus(t, s, email); got != http.StatusUnauthorized {
			t.Fatalf("login after %s: %d, want 401", left, got)
		}
		// Back again before the next way of leaving
		expect(t, update("active"), http.StatusOK, "re-enrol after "+left)
		if got := e.loginStatus(t, s, email); got != http.StatusOK {
			t.Fatalf("login after re-enrolling: %d, want 200", got)
		}
		token = e.tokenFor(t, userID)
		expect(t, e.do(t, http.MethodGet, "/api/v1/attendance/my", token, nil), http.StatusOK, "new session after re-enrolling")
	}
}

// addStudent enrols another student in the classroom's section.
func (e *env) addStudent(t *testing.T, s school, c classroom, admission string) (userID, studentID int64) {
	t.Helper()
	ctx := context.Background()
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO users (institution_id, role_id, email, full_name, role, status)
		VALUES ($1, $2, $3, $4, 'student', 'active') RETURNING id`,
		s.id, s.roleIDs["student"], admission+"@"+s.domain, "Student "+admission).Scan(&userID); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if err := e.owner.QueryRow(ctx, `
		INSERT INTO students (institution_id, user_id, admission_number, grade_id, section_id)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, s.id, userID, admission, c.grade, c.section).Scan(&studentID); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return userID, studentID
}

// A teacher who is also a parent reads their own children's results as a
// parent (scope=self), even children they do not teach, while their faculty
// look-ups stay held to the students they teach.
func TestGraderWithWardsReadsTheirOwnInSelfScope(t *testing.T) {
	e := newEnv(t)
	s := e.newSchool(t)
	c := e.classroom(t, s)
	_, ward2 := e.addStudent(t, s, c, "W-2")
	parentRole := e.createRole(t, s, "Teaching Parent", rbac.AcademicsView, rbac.AcademicsGrades, rbac.GradebookSelf)
	member := e.onboard(t, s, s.token(t, "admin"), parentRole.Slug, http.StatusCreated)
	ctx := context.Background()
	var guardian int64
	if err := e.owner.QueryRow(ctx, `INSERT INTO guardians (institution_id, user_id, phone) VALUES ($1, $2, '1') RETURNING id`,
		s.id, member.UserID).Scan(&guardian); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	for _, ward := range []int64{c.student, ward2} {
		if _, err := e.owner.Exec(ctx, `INSERT INTO student_guardians (student_id, guardian_id) VALUES ($1, $2)`, ward, guardian); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	token := e.tokenFor(t, member.UserID)

	var who struct {
		StudentID int64 `json:"student_id"`
		Wards     []struct {
			StudentID int64 `json:"student_id"`
		} `json:"wards"`
	}
	for _, path := range []string{"/api/v1/gradebook/report-card", "/api/v1/gradebook/performance", "/api/v1/gradebook/test-feed"} {
		res := e.do(t, http.MethodGet, fmt.Sprintf("%s?scope=self&student_id=%d", path, ward2), token, nil)
		expect(t, res, http.StatusOK, "own ward in self scope: "+path)
		res.decode(t, &who)
		if who.StudentID != ward2 || len(who.Wards) != 2 {
			t.Errorf("%s: student %d with %d wards, want ward %d of 2", path, who.StudentID, len(who.Wards), ward2)
		}
		// Without the scope it is a faculty look-up, held to who they teach
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s?student_id=%d", path, ward2), token, nil), http.StatusForbidden, "faculty look-up of an untaught child: "+path)
		expect(t, e.do(t, http.MethodGet, fmt.Sprintf("%s?scope=foo&student_id=%d", path, ward2), token, nil), http.StatusBadRequest, "unknown scope: "+path)
	}
	// Self scope names only their own children
	_, stranger := e.addStudent(t, s, c, "X-9")
	expect(t, e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/gradebook/report-card?scope=self&student_id=%d", stranger), token, nil), http.StatusBadRequest, "another child in self scope")
	// It takes gradebook.self: a plain teacher has no own results to read
	expect(t, e.do(t, http.MethodGet, "/api/v1/gradebook/report-card?scope=self", s.token(t, "teacher"), nil), http.StatusForbidden, "teacher in self scope")
	// And for a student it is what it always was: their own
	res := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/gradebook/report-card?scope=self&student_id=%d", ward2), s.token(t, "student"), nil)
	expect(t, res, http.StatusOK, "student in self scope")
	res.decode(t, &who)
	if who.StudentID != c.student {
		t.Errorf("student in self scope shown %d, want their own %d", who.StudentID, c.student)
	}
}

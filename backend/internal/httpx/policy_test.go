package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
)

func TestPermissionMiddleware(t *testing.T) {
	grader := rbac.Of(rbac.AcademicsGrades, rbac.StudentsView)
	for _, c := range []struct {
		name   string
		mw     func(http.Handler) http.Handler
		perms  rbac.Set
		status int
	}{
		{"has the permission", RequirePermission(rbac.AcademicsGrades), grader, http.StatusNoContent},
		{"lacks the permission", RequirePermission(rbac.GradebookOversight), grader, http.StatusForbidden},
		{"has one of several", RequireAnyPermission(rbac.GradebookOversight, rbac.AcademicsGrades), grader, http.StatusNoContent},
		{"has none of several", RequireAnyPermission(rbac.GradebookOversight, rbac.SystemRoles), grader, http.StatusForbidden},
		{"has all", RequireAllPermissions(rbac.AcademicsGrades, rbac.StudentsView), grader, http.StatusNoContent},
		{"lacks one of all", RequireAllPermissions(rbac.AcademicsGrades, rbac.StudentsEdit), grader, http.StatusForbidden},
		{"no grants at all", RequirePermission(rbac.AcademicsGrades), nil, http.StatusForbidden},
		{"a policy naming nothing", RequireAnyPermission(), grader, http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.perms != nil {
				req = req.WithContext(auth.WithPermissions(req.Context(), c.perms))
			}
			rec := httptest.NewRecorder()
			c.mw(next).ServeHTTP(rec, req)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d", rec.Code, c.status)
			}
			if c.status == http.StatusForbidden && !strings.Contains(rec.Body.String(), `"error"`) {
				t.Errorf("refusal is not JSON: %s", rec.Body)
			}
		})
	}
}

func TestPolicyHandlerExposesItsPolicy(t *testing.T) {
	h, ok := RequireAllPermissions(rbac.StaffEdit, rbac.SystemRoles)(http.NotFoundHandler()).(*PolicyHandler)
	if !ok {
		t.Fatal("the middleware does not return a *PolicyHandler")
	}
	if h.Policy.Mode != AllOf || len(h.Policy.Permissions) != 2 || h.Policy.String() != "all of staff.edit, system.roles" {
		t.Errorf("policy = %+v (%s)", h.Policy, h.Policy)
	}
}

func TestActorPermissionChecks(t *testing.T) {
	a := Actor{Role: "admin", Permissions: rbac.Of(rbac.AttendanceView)}
	if !a.Has(rbac.AttendanceView) || a.Has(rbac.AttendanceEdit) || !a.HasAny(rbac.AttendanceEdit, rbac.AttendanceView) || a.HasAll(rbac.AttendanceEdit, rbac.AttendanceView) {
		t.Error("Actor checks do not follow its permissions")
	}
	// The role key grants nothing by itself
	if (Actor{Role: "admin"}).HasAny(rbac.SystemRoles, rbac.StaffEdit) {
		t.Error("an actor with no grants was granted by its role key")
	}
}

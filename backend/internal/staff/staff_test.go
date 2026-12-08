package staff

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RahulKeyath/class-room-management-system/backend/internal/auth"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/httpx"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/rbac"
	"github.com/RahulKeyath/class-room-management-system/backend/internal/role"
)

const testSecret = "test-secret"

var testNow = time.Date(2026, time.November, 4, 0, 0, 0, 0, time.UTC)

// Course assignments need academics.courses: administrators and registrars (staff) by default
func TestCourseAssignmentsNeedCourses(t *testing.T) {
	for slug, want := range map[string]int{
		"admin":   http.StatusNoContent,
		"staff":   http.StatusNoContent,
		"teacher": http.StatusForbidden,
		"student": http.StatusForbidden,
		"parent":  http.StatusForbidden,
	} {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
			UserID:           7,
			InstitutionID:    3,
			RoleSlug:         slug,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
		}).SignedString([]byte(testSecret))
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}

		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequirePermission(rbac.AcademicsCourses)(next)).ServeHTTP(rec, req)

		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestParseListFilter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?q=50%25_off&department_id=3&status=On_Leave&employment_type=contract&page=2&limit=50", nil)
	filter, msg := parseListFilter(req)
	if msg != "" {
		t.Fatalf("valid filter rejected: %s", msg)
	}
	if *filter.DepartmentID != 3 || *filter.Status != "on_leave" || *filter.EmploymentType != "contract" || filter.Page != 2 || filter.Limit != 50 {
		t.Errorf("filter not parsed: %+v", filter)
	}
	if *filter.Search != `50\%\_off` {
		t.Errorf("search wildcards not escaped: %q", *filter.Search)
	}

	filter, msg = parseListFilter(httptest.NewRequest(http.MethodGet, "/?status=all&employment_type=all", nil))
	if msg != "" || filter.Status != nil || filter.EmploymentType != nil || filter.Page != 1 || filter.Limit != defaultLimit {
		t.Errorf("defaults not applied: %+v, msg %q", filter, msg)
	}

	for _, query := range []string{"department_id=0", "department_id=x", "status=fired", "employment_type=intern", "page=0", "limit=101"} {
		if _, msg := parseListFilter(httptest.NewRequest(http.MethodGet, "/?"+query, nil)); msg == "" {
			t.Errorf("%s: want rejection", query)
		}
	}
}

func validOnboarding() CreateStaffRequest {
	return CreateStaffRequest{
		StaffFields: StaffFields{
			FullName:   " Ritu Menon ",
			EmployeeID: " emp-t-42 ",
			Phone:      "+91 (98) 7654-3210",
		},
		Email: " Ritu@School.EDU ",
	}
}

func TestNormalizeCreate(t *testing.T) {
	req := validOnboarding()
	joiningDate, msg := normalizeCreate(&req, testNow)
	if msg != "" {
		t.Fatalf("valid onboarding rejected: %s", msg)
	}
	if req.FullName != "Ritu Menon" || req.EmployeeID != "EMP-T-42" || req.Email != "ritu@school.edu" ||
		req.Role != roleTeacher || req.Designation != "Faculty Member" || req.EmploymentType != "full_time" || req.Status != "active" {
		t.Errorf("onboarding not normalized: %+v", req)
	}
	if !joiningDate.Valid || !joiningDate.Time.Equal(testNow) {
		t.Errorf("joining_date should default to today: %+v", joiningDate)
	}

	for name, mutate := range map[string]func(*CreateStaffRequest){
		"missing name":        func(r *CreateStaffRequest) { r.FullName = " " },
		"missing employee id": func(r *CreateStaffRequest) { r.EmployeeID = "" },
		"bad email":           func(r *CreateStaffRequest) { r.Email = "not-an-email" },
		"malformed role":      func(r *CreateStaffRequest) { r.Role = "Head Teacher" },
		"learner role":        func(r *CreateStaffRequest) { r.Role = "student" },
		"guardian role":       func(r *CreateStaffRequest) { r.Role = "parent" },
		"bad phone":           func(r *CreateStaffRequest) { r.Phone = "call me" },
		"bad employment type": func(r *CreateStaffRequest) { r.EmploymentType = "intern" },
		"bad status":          func(r *CreateStaffRequest) { r.Status = "fired" },
		"bad department":      func(r *CreateStaffRequest) { zero := int32(0); r.DepartmentID = &zero },
		"bad joining date":    func(r *CreateStaffRequest) { r.JoiningDate = "01/06/2020" },
		"far future joining":  func(r *CreateStaffRequest) { r.JoiningDate = "2030-01-01" },
	} {
		req := validOnboarding()
		mutate(&req)
		if _, msg := normalizeCreate(&req, testNow); msg == "" {
			t.Errorf("%s: want rejection", name)
		}
	}
}

func TestNormalizeStaffKeepsMissingJoiningDate(t *testing.T) {
	req := validOnboarding().StaffFields
	joiningDate, msg := normalizeStaff(&req, testNow)
	if msg != "" || joiningDate.Valid {
		t.Errorf("update without joining_date: msg %q, date %+v", msg, joiningDate)
	}
}

func TestNormalizeAssignment(t *testing.T) {
	req := AssignCourseRequest{CourseID: 1, SectionID: 2}
	if msg := normalizeAssignment(&req); msg != "" || req.PeriodsPerWeek != defaultPeriodsPerWeek {
		t.Errorf("default periods not applied: msg %q, %+v", msg, req)
	}

	zero := int32(0)
	for name, req := range map[string]AssignCourseRequest{
		"missing course":  {SectionID: 2},
		"missing section": {CourseID: 1},
		"bad term":        {CourseID: 1, SectionID: 2, AcademicTermID: &zero},
		"too many":        {CourseID: 1, SectionID: 2, PeriodsPerWeek: 31},
		"negative":        {CourseID: 1, SectionID: 2, PeriodsPerWeek: -1},
	} {
		if msg := normalizeAssignment(&req); msg == "" {
			t.Errorf("%s: want rejection", name)
		}
	}
}

func TestNormalizeCourse(t *testing.T) {
	req := CreateCourseRequest{Name: " Biology ", Code: " bio "}
	if msg := normalizeCourse(&req); msg != "" {
		t.Fatalf("valid course rejected: %s", msg)
	}
	if req.Name != "Biology" || req.Code != "BIO" || req.Status != "active" || *req.Credits != 1.0 {
		t.Errorf("course not normalized: %+v", req)
	}

	tooMany := 25.0
	for name, req := range map[string]CreateCourseRequest{
		"missing name": {Code: "BIO"},
		"missing code": {Name: "Biology"},
		"bad credits":  {Name: "Biology", Code: "BIO", Credits: &tooMany},
		"bad status":   {Name: "Biology", Code: "BIO", Status: "draft"},
	} {
		if msg := normalizeCourse(&req); msg == "" {
			t.Errorf("%s: want rejection", name)
		}
	}
}

func TestCreditsRoundTrip(t *testing.T) {
	for _, v := range []float64{0.5, 1, 1.5, 12.3} {
		if got := credits(numeric(v)); got != v {
			t.Errorf("credits(numeric(%v)) = %v", v, got)
		}
	}
}

func TestStaffUserStatus(t *testing.T) {
	for profile, want := range map[string]string{
		"active": "active", "on_leave": "active", "resigned": "inactive", "retired": "inactive",
	} {
		if got := staffUserStatus(profile); got != want {
			t.Errorf("staffUserStatus(%q) = %q, want %q", profile, got, want)
		}
	}
}

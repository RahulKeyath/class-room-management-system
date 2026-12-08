package student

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

// Enrolment needs students.edit: administrators and registrars (staff) by default
func TestEnrolmentNeedsStudentsEdit(t *testing.T) {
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
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequirePermission(rbac.StudentsEdit)(next)).ServeHTTP(rec, req)

		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestParseListFilter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?q=50%25_off&grade_id=3&section_id=9&status=Active&page=2&limit=50", nil)
	filter, msg := parseListFilter(req)
	if msg != "" {
		t.Fatalf("valid filter rejected: %s", msg)
	}
	if *filter.GradeID != 3 || *filter.SectionID != 9 || *filter.Status != "active" || filter.Page != 2 || filter.Limit != 50 {
		t.Errorf("filter not parsed: %+v", filter)
	}
	if *filter.Search != `50\%\_off` {
		t.Errorf("search wildcards not escaped: %q", *filter.Search)
	}

	filter, msg = parseListFilter(httptest.NewRequest(http.MethodGet, "/?status=all", nil))
	if msg != "" || filter.Status != nil || filter.Page != 1 || filter.Limit != defaultLimit {
		t.Errorf("defaults not applied: %+v, msg %q", filter, msg)
	}

	for _, query := range []string{"grade_id=0", "grade_id=x", "section_id=-1", "status=expelled", "page=0", "limit=101", "limit=0"} {
		if _, msg := parseListFilter(httptest.NewRequest(http.MethodGet, "/?"+query, nil)); msg == "" {
			t.Errorf("%s: want rejection", query)
		}
	}
}

func validEnrollment() EnrollStudentRequest {
	return EnrollStudentRequest{
		StudentFields: StudentFields{
			FullName:        " Priya Nair ",
			AdmissionNumber: " adm-42 ",
			DateOfBirth:     "2012-05-01",
			BloodGroup:      "o+",
		},
		Email: " Priya@School.EDU ",
		Guardian: &GuardianInput{
			FullName: "Anil Nair",
			Email:    "anil@example.com",
			Phone:    "+91 (98) 7654-3210",
		},
	}
}

func TestNormalizeEnrollment(t *testing.T) {
	req := validEnrollment()
	dob, enrolledAt, msg := normalizeEnrollment(&req, testNow)
	if msg != "" {
		t.Fatalf("valid enrolment rejected: %s", msg)
	}
	if req.FullName != "Priya Nair" || req.AdmissionNumber != "ADM-42" || req.Email != "priya@school.edu" ||
		req.BloodGroup != "O+" || req.Gender != "unspecified" || req.EnrollmentStatus != "active" {
		t.Errorf("enrolment not normalized: %+v", req)
	}
	if req.EmergencyContact != req.Guardian.Phone {
		t.Errorf("emergency contact should default to the guardian's phone, got %q", req.EmergencyContact)
	}
	if req.Guardian.Relationship != "guardian" {
		t.Errorf("relationship should default to guardian, got %q", req.Guardian.Relationship)
	}
	if !dob.Valid || dob.Time.Format(dateLayout) != "2012-05-01" {
		t.Errorf("date of birth not parsed: %+v", dob)
	}
	if !enrolledAt.Valid || !enrolledAt.Time.Equal(testNow) {
		t.Errorf("enrolled_at should default to today: %+v", enrolledAt)
	}

	for name, mutate := range map[string]func(*EnrollStudentRequest){
		"missing name":           func(r *EnrollStudentRequest) { r.FullName = " " },
		"missing admission":      func(r *EnrollStudentRequest) { r.AdmissionNumber = "" },
		"bad email":              func(r *EnrollStudentRequest) { r.Email = "not-an-email" },
		"display-name email":     func(r *EnrollStudentRequest) { r.Email = "Priya <priya@school.edu>" },
		"future birth date":      func(r *EnrollStudentRequest) { r.DateOfBirth = "2030-01-01" },
		"bad birth date":         func(r *EnrollStudentRequest) { r.DateOfBirth = "01/05/2012" },
		"bad gender":             func(r *EnrollStudentRequest) { r.Gender = "x" },
		"bad blood group":        func(r *EnrollStudentRequest) { r.BloodGroup = "C+" },
		"bad status":             func(r *EnrollStudentRequest) { r.EnrollmentStatus = "expelled" },
		"bad grade":              func(r *EnrollStudentRequest) { zero := int32(0); r.GradeID = &zero },
		"bad enrolled_at":        func(r *EnrollStudentRequest) { r.EnrolledAt = "yesterday" },
		"guardian missing phone": func(r *EnrollStudentRequest) { r.Guardian.Phone = "" },
		"guardian bad relation":  func(r *EnrollStudentRequest) { r.Guardian.Relationship = "uncle" },
		"guardian same email":    func(r *EnrollStudentRequest) { r.Guardian.Email = "PRIYA@school.edu" },
	} {
		req := validEnrollment()
		mutate(&req)
		if _, _, msg := normalizeEnrollment(&req, testNow); msg == "" {
			t.Errorf("%s: want rejection", name)
		}
	}

	req = validEnrollment()
	req.Guardian = nil
	if _, _, msg := normalizeEnrollment(&req, testNow); msg != "" || req.EmergencyContact != "" {
		t.Errorf("enrolment without guardian: msg %q, emergency contact %q", msg, req.EmergencyContact)
	}
}

func TestNormalizeLink(t *testing.T) {
	id := int64(4)
	guardian := &GuardianInput{FullName: "A", Email: "a@example.com", Phone: "9876543210"}
	for name, tc := range map[string]struct {
		req   LinkGuardianRequest
		valid bool
	}{
		"existing guardian": {LinkGuardianRequest{GuardianID: &id}, true},
		"new guardian":      {LinkGuardianRequest{Guardian: guardian}, true},
		"neither":           {LinkGuardianRequest{}, false},
		"both":              {LinkGuardianRequest{GuardianID: &id, Guardian: guardian}, false},
		"invalid new":       {LinkGuardianRequest{Guardian: &GuardianInput{FullName: "A"}}, false},
	} {
		if msg := normalizeLink(&tc.req); (msg == "") != tc.valid {
			t.Errorf("%s: got msg %q, want valid=%v", name, msg, tc.valid)
		}
	}
}

func TestValidPhone(t *testing.T) {
	for phone, want := range map[string]bool{
		"+91 98765 43210":  true,
		"(555) 123-4567":   true,
		"555.123.4567":     true,
		"12345":            false,
		"98765x43210":      false,
		"1+2345678":        false,
		"1234567890123456": false,
	} {
		if got := httpx.ValidPhone(phone); got != want {
			t.Errorf("ValidPhone(%q) = %v, want %v", phone, got, want)
		}
	}
}

func TestStudentUserStatus(t *testing.T) {
	for enrolment, want := range map[string]string{
		"active": "active", "inactive": "inactive", "graduated": "inactive", "transferred": "inactive",
	} {
		if got := studentUserStatus(enrolment); got != want {
			t.Errorf("studentUserStatus(%q) = %q, want %q", enrolment, got, want)
		}
	}
}

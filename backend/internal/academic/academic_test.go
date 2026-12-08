package academic

import (
	"errors"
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

// Academic structure changes need academics.manage, which only administrators hold by default
func TestAcademicWritesNeedManage(t *testing.T) {
	for slug, want := range map[string]int{
		"admin":   http.StatusNoContent,
		"teacher": http.StatusForbidden,
		"student": http.StatusForbidden,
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
		auth.AuthMiddleware(testSecret, auth.WithPermissionsFor(func(c *auth.Claims) rbac.Set { return role.DefaultPermissionsFor(c.RoleSlug) }))(httpx.RequirePermission(rbac.AcademicsManage)(next)).ServeHTTP(rec, req)

		if rec.Code != want {
			t.Errorf("role %s: got status %d, want %d", slug, rec.Code, want)
		}
	}
}

func TestNormalizeTerm(t *testing.T) {
	valid := CreateTermRequest{Name: " Fall ", Code: " fall-26 ", StartDate: "2026-06-01", EndDate: "2027-05-31"}
	req := valid
	if _, _, msg := normalizeTerm(&req); msg != "" {
		t.Fatalf("valid term rejected: %s", msg)
	}
	if req.Name != "Fall" || req.Code != "FALL-26" || req.Status != "active" {
		t.Errorf("term not normalized: %+v", req)
	}

	req = valid
	req.Status, req.IsCurrent = "upcoming", true
	if _, _, msg := normalizeTerm(&req); msg != "" || req.Status != "active" {
		t.Errorf("current term should become active: status %q, msg %q", req.Status, msg)
	}

	for name, mutate := range map[string]func(*CreateTermRequest){
		"missing name":     func(r *CreateTermRequest) { r.Name = " " },
		"missing code":     func(r *CreateTermRequest) { r.Code = "" },
		"bad date":         func(r *CreateTermRequest) { r.StartDate = "01/06/2026" },
		"inverted dates":   func(r *CreateTermRequest) { r.EndDate = "2026-01-01" },
		"same dates":       func(r *CreateTermRequest) { r.EndDate = r.StartDate },
		"bad status":       func(r *CreateTermRequest) { r.Status = "open" },
		"archived current": func(r *CreateTermRequest) { r.Status, r.IsCurrent = "archived", true },
	} {
		req := valid
		mutate(&req)
		if _, _, msg := normalizeTerm(&req); msg == "" {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestNormalizeSectionDefaults(t *testing.T) {
	req := CreateSectionRequest{AcademicTermID: 1, GradeID: 2}
	if msg := normalizeSection(&req); msg != "" {
		t.Fatalf("valid section rejected: %s", msg)
	}
	if req.SectionName != "A" || req.Capacity != 40 || req.Status != "active" {
		t.Errorf("defaults not applied: %+v", req)
	}

	for name, bad := range map[string]CreateSectionRequest{
		"missing term":      {GradeID: 2},
		"missing grade":     {AcademicTermID: 1},
		"negative capacity": {AcademicTermID: 1, GradeID: 2, Capacity: -1},
		"bad status":        {AcademicTermID: 1, GradeID: 2, Status: "upcoming"},
	} {
		if msg := normalizeSection(&bad); msg == "" {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestSelectTerm(t *testing.T) {
	terms := []TermResponse{{ID: 3}, {ID: 2, IsCurrent: true}, {ID: 1}}
	id := func(v int32) *int32 { return &v }

	if current, selected, err := selectTerm(terms, nil); err != nil || current.ID != 2 || selected.ID != 2 {
		t.Errorf("default should select the current term: %v %v %v", current, selected, err)
	}
	if current, selected, err := selectTerm(terms, id(1)); err != nil || current.ID != 2 || selected.ID != 1 {
		t.Errorf("explicit term not selected: %v %v %v", current, selected, err)
	}
	if _, _, err := selectTerm(terms, id(99)); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign term should be not found, got %v", err)
	}
	if current, selected, err := selectTerm([]TermResponse{{ID: 3}, {ID: 1}}, nil); err != nil || current != nil || selected.ID != 3 {
		t.Errorf("no current term should fall back to the latest: %v %v %v", current, selected, err)
	}
	if current, selected, err := selectTerm(nil, nil); err != nil || current != nil || selected != nil {
		t.Errorf("no terms should select nothing: %v %v %v", current, selected, err)
	}
}

func TestGroupSections(t *testing.T) {
	grades := []GradeResponse{{ID: 1}, {ID: 2}}
	sections := []SectionResponse{{ID: 10, GradeID: 2}, {ID: 11, GradeID: 2}}

	overview := groupSections(grades, sections)
	if len(overview) != 2 || len(overview[1].Sections) != 2 {
		t.Fatalf("sections not grouped: %+v", overview)
	}
	if overview[0].Sections == nil {
		t.Error("a grade without sections must encode as an empty list, not null")
	}
}

func TestNormalizeSectionUpdate(t *testing.T) {
	req := UpdateSectionRequest{SectionName: " B ", RoomNumber: " 12 "}
	if msg := normalizeSectionUpdate(&req); msg != "" {
		t.Fatalf("valid section rejected: %s", msg)
	}
	if req.SectionName != "B" || req.RoomNumber != "12" || req.Capacity != 40 || req.Status != "active" {
		t.Errorf("section not normalized: %+v", req)
	}

	for name, bad := range map[string]UpdateSectionRequest{
		"missing section":   {SectionName: " "},
		"negative capacity": {SectionName: "A", Capacity: -1},
		"bad status":        {SectionName: "A", Status: "closed"},
	} {
		if msg := normalizeSectionUpdate(&bad); msg == "" {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

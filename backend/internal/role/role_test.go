package role

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestNormalizeRole(t *testing.T) {
	req := RoleRequest{Name: "  Exam Coordinator ", Permissions: []string{"a", " a", "", "b"}}
	if msg := normalizeRole(&req, true); msg != "" {
		t.Fatalf("valid role rejected: %s", msg)
	}
	if req.Name != "Exam Coordinator" || req.Slug != "exam_coordinator" || req.Status != "active" ||
		req.Color != defaultColor || req.IconName != defaultIcon {
		t.Errorf("defaults = %+v", req)
	}
	if strings.Join(req.Permissions, ",") != "a,b" {
		t.Errorf("permissions = %q", req.Permissions)
	}

	// Colors are preset names or CSS hex colors (the role dialog sends hex), stored lowercased
	for in, want := range map[string]string{
		"indigo":    "indigo",
		"#6366f1":   "#6366f1",
		" #6366F1 ": "#6366f1",
		"#ff0000":   "#ff0000",
		"#abc":      "#abc",
		"#ABC":      "#abc",
	} {
		req := RoleRequest{Name: "Colored", Color: in}
		if msg := normalizeRole(&req, true); msg != "" || req.Color != want {
			t.Errorf("color %q: msg %q, stored %q, want %q", in, msg, req.Color, want)
		}
	}

	// An update without a key keeps the role's current one
	update := RoleRequest{Name: "Principal"}
	if msg := normalizeRole(&update, false); msg != "" || update.Slug != "" {
		t.Errorf("update: msg %q, slug %q", msg, update.Slug)
	}

	for name, req := range map[string]RoleRequest{
		"no name":      {},
		"long name":    {Name: strings.Repeat("n", maxRoleNameLen+1)},
		"bad slug":     {Name: "X", Slug: "Has Spaces"},
		"long slug":    {Name: "X", Slug: strings.Repeat("s", maxSlugLen+1)},
		"no slug":      {Name: "!!!"},
		"bad status":   {Name: "X", Status: "paused"},
		"short hex":    {Name: "X", Color: "#12"},
		"non-hex":      {Name: "X", Color: "#gggggg"},
		"css function": {Name: "X", Color: "rgb(1,2,3)"},
		"tailwind":     {Name: "X", Color: "indigo-500"},
		"long color":   {Name: "X", Color: strings.Repeat("a", 31)},
		"bad icon":     {Name: "X", IconName: "<script>"},
		"long dept":    {Name: "X", Department: strings.Repeat("d", maxDepartmentNameLen+1)},
		"many perms":   {Name: "X", Permissions: manyPermissions(maxPermissionsPerRole + 1)},
		"long details": {Name: "X", Description: strings.Repeat("d", maxDescriptionLen+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if msg := normalizeRole(&req, true); msg == "" {
				t.Error("invalid role accepted")
			}
		})
	}
}

func manyPermissions(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strings.Repeat("p", i+1)
	}
	return out
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Exam Coordinator":        "exam_coordinator",
		"  Lab -- Assistant (2) ": "lab_assistant_2",
		"Head of Dept.":           "head_of_dept",
		strings.Repeat("ab ", 30): strings.TrimRight(strings.Repeat("ab_", 30)[:maxSlugLen], "_"),
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeDepartmentName(t *testing.T) {
	if name, msg := normalizeDepartmentName("  Science Labs "); msg != "" || name != "Science Labs" {
		t.Errorf("valid name: %q, %q", name, msg)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", maxDepartmentNameLen+1), "tab\there"} {
		if _, msg := normalizeDepartmentName(bad); msg == "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDepartmentParamUnescapes(t *testing.T) {
	for path, want := range map[string]string{
		"/departments/Student%20Affairs": "Student Affairs",
		"/departments/R%26D%2FLabs":      "R&D/Labs",
		"/departments/100%25":            "100%",
	} {
		var got string
		r := chi.NewRouter()
		r.Get("/departments/{name}", func(w http.ResponseWriter, r *http.Request) {
			got, _ = departmentParam(w, r)
		})
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if got != want {
			t.Errorf("%s: name = %q, want %q", path, got, want)
		}
	}
}

package rbac

import (
	"regexp"
	"slices"
	"testing"
)

func TestCatalogIsWellFormed(t *testing.T) {
	// domain.capability: a domain is one or more lowercase words joined by
	// single underscores (staff_attendance)
	idPattern := regexp.MustCompile(`^[a-z]+(_[a-z]+)*\.[a-z_]+$`)
	for _, ok := range []string{"attendance.view", "staff_attendance.self", "academics.timetable_manage"} {
		if !idPattern.MatchString(ok) {
			t.Errorf("the id pattern refuses %s", ok)
		}
	}
	for _, bad := range []string{
		"attendance", "Attendance.view", "staff-attendance.view", "_staff.view", "staff_.view",
		"staff__attendance.view", "staff_attendance.", ".view", "staff.attendance.view", "staff1.view",
	} {
		if idPattern.MatchString(bad) {
			t.Errorf("the id pattern admits %s", bad)
		}
	}
	seen := map[Permission]bool{}
	for _, d := range Catalog {
		switch {
		case seen[d.ID]:
			t.Errorf("%s is listed twice", d.ID)
		case len(d.ID) > MaxIDLen:
			t.Errorf("%s is longer than permissions.id allows (%d)", d.ID, MaxIDLen)
		case !idPattern.MatchString(string(d.ID)):
			t.Errorf("%s is not of the form domain.capability", d.ID)
		case d.Name == "" || d.Description == "" || d.Category == "":
			t.Errorf("%s needs a name, description and category", d.ID)
		case len(d.Name) > 100 || len(d.Category) > 50:
			t.Errorf("%s: name or category longer than the permissions table allows", d.ID)
		}
		seen[d.ID] = true
		if !Known(d.ID) {
			t.Errorf("Known(%s) = false", d.ID)
		}
	}
	for _, p := range SystemPrivileges() {
		if !Known(p) {
			t.Errorf("system privilege %s is not in the catalog", p)
		}
	}
	if Known("nope.nothing") {
		t.Error("an unknown permission is known")
	}
}

// The 13 permissions the platform shipped with keep their IDs, so the roles
// institutions have already built on them keep working.
func TestOriginalPermissionIDsAreKept(t *testing.T) {
	for _, id := range []Permission{
		"attendance.view", "attendance.mark", "attendance.edit", "attendance.export",
		"academics.courses", "academics.grades", "academics.timetable",
		"students.view", "students.edit", "students.guardians",
		"system.roles", "system.users", "system.audit",
	} {
		if !Known(id) {
			t.Errorf("%s was dropped from the catalog", id)
		}
	}
}

func TestSet(t *testing.T) {
	s := NewSet("attendance.view", "attendance.mark", "attendance.view")
	if !s.Has(AttendanceView) || s.Has(AttendanceEdit) {
		t.Fatalf("Has: %v", s)
	}
	if !s.HasAny(AttendanceEdit, AttendanceMark) || s.HasAny(AttendanceEdit, SystemRoles) || s.HasAny() {
		t.Fatal("HasAny")
	}
	if !s.HasAll(AttendanceView, AttendanceMark) || s.HasAll(AttendanceView, AttendanceEdit) || !s.HasAll() {
		t.Fatal("HasAll")
	}
	if got := s.Slice(); !slices.Equal(got, []string{"attendance.mark", "attendance.view"}) {
		t.Fatalf("Slice = %v", got)
	}

	var none Set
	if none.Has(SystemRoles) || none.HasAny(SystemRoles) || none.Slice() == nil || len(none.Slice()) != 0 {
		t.Fatal("the nil set must grant nothing and list as []")
	}
	if !Of(SystemRoles).Has(SystemRoles) {
		t.Fatal("Of")
	}
	if got := Strings(SystemRoles, StaffView); !slices.Equal(got, []string{"system.roles", "staff.view"}) {
		t.Fatalf("Strings = %v", got)
	}
}

func TestMayAssign(t *testing.T) {
	staffEditor := Of(StaffView, StaffEdit)
	userAdmin := Of(StaffEdit, SystemUsers)
	roleAdmin := Of(SystemRoles)

	teacher := Of(AttendanceMark, AcademicsGrades)
	auditor := Of(SystemAudit)
	provisioner := Of(SystemUsers)
	principal := Of(SystemRoles, StaffEdit)

	for _, c := range []struct {
		name          string
		actor, target Set
		want          bool
	}{
		{"staff editor gives a teaching role", staffEditor, teacher, true},
		{"staff editor gives an empty role", staffEditor, Set{}, true},
		{"staff editor gives audit access", staffEditor, auditor, false},
		{"staff editor gives account provisioning", staffEditor, provisioner, false},
		{"staff editor gives role management", staffEditor, principal, false},
		{"user admin gives audit access", userAdmin, auditor, true},
		{"user admin gives account provisioning", userAdmin, provisioner, true},
		{"user admin gives role management", userAdmin, principal, false},
		{"role admin gives role management", roleAdmin, principal, true},
		{"role admin gives audit access", roleAdmin, auditor, true},
	} {
		if got := MayAssign(c.actor, c.target); got != c.want {
			t.Errorf("%s: MayAssign = %v, want %v", c.name, got, c.want)
		}
	}
}

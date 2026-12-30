import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

import {
  CAPABILITIES,
  NO_PERMISSIONS,
  PERMISSIONS as P,
  PERMISSION_IDS,
  gatePermissions,
  hasCapability,
  isPermissionId,
  mayAssignRole,
  satisfiesGate,
  toPermissionSet,
} from "../permissions";
import { DEFAULT_GRANTS, customRole, grantsOf } from "./role-grants";

const backend = (path: string) =>
  readFileSync(
    fileURLToPath(new URL(`../../../../backend/${path}`, import.meta.url)),
    "utf8",
  );

/** The API's permission constants: Go name → id (internal/rbac/rbac.go). */
function backendCatalog(): Map<string, string> {
  const src = backend("internal/rbac/rbac.go");
  const out = new Map<string, string>();
  for (const m of src.matchAll(/^\s+(\w+)\s+Permission = "([^"]+)"/gm))
    out.set(m[1], m[2]);
  return out;
}

describe("the permission vocabulary", () => {
  it("is exactly the API's catalog, so neither side can drift", () => {
    const api = [...backendCatalog().values()].sort();
    expect(api.length).toBeGreaterThan(20);
    expect([...PERMISSION_IDS].sort()).toEqual(api);
  });

  it("names the default roles' grants as the API seeds them", () => {
    const names = backendCatalog();
    const src = backend("internal/role/default_roles.go");
    const seeded: Record<string, string[]> = {};
    for (const block of src.split(/\n\t\{\n/).slice(1)) {
      const slug = block.match(/Slug:\s+"(\w+)"/)?.[1];
      const grants = block.match(/Permissions: rbac\.Strings\(([\s\S]*?)\),/);
      if (!slug || !grants) continue;
      seeded[slug] = [...grants[1].matchAll(/rbac\.(\w+)/g)]
        .map((m) => names.get(m[1]) ?? `unknown ${m[1]}`)
        .sort();
    }
    const fixtures = Object.fromEntries(
      Object.entries(DEFAULT_GRANTS).map(([slug, perms]) => [
        slug,
        [...perms].sort(),
      ]),
    );
    expect(fixtures).toEqual(seeded);
  });

  it("knows its own ids", () => {
    expect(isPermissionId("gradebook.oversight")).toBe(true);
    expect(isPermissionId("gradebook.everything")).toBe(false);
  });
});

describe("satisfiesGate", () => {
  const grader = customRole(P.AcademicsGrades, P.StudentsView);

  it("admits by any and by all", () => {
    expect(satisfiesGate(grader, P.AcademicsGrades)).toBe(true);
    expect(satisfiesGate(grader, P.GradebookOversight)).toBe(false);
    expect(
      satisfiesGate(grader, { any: [P.GradebookOversight, P.AcademicsGrades] }),
    ).toBe(true);
    expect(
      satisfiesGate(grader, { all: [P.AcademicsGrades, P.StudentsView] }),
    ).toBe(true);
    expect(
      satisfiesGate(grader, { all: [P.AcademicsGrades, P.StudentsEdit] }),
    ).toBe(false);
    // Both: every one of all, and one of any
    expect(
      satisfiesGate(grader, {
        all: [P.StudentsView],
        any: [P.SystemRoles, P.AcademicsGrades],
      }),
    ).toBe(true);
    expect(
      satisfiesGate(grader, { all: [P.StudentsView], any: [P.SystemRoles] }),
    ).toBe(false);
  });

  it("fails closed: an empty gate, or no grants, admits nobody", () => {
    expect(satisfiesGate(grantsOf("admin"), {})).toBe(false);
    expect(satisfiesGate(grantsOf("admin"), { any: [], all: [] })).toBe(false);
    expect(satisfiesGate(NO_PERMISSIONS, P.AttendanceSelf)).toBe(false);
    expect(toPermissionSet(undefined)).toBe(NO_PERMISSIONS);
    expect(toPermissionSet([])).toBe(NO_PERMISSIONS);
  });

  it("knows nothing of role keys", () => {
    // A permission set is all that is checked; "admin" is not a permission
    expect(satisfiesGate(toPermissionSet(["admin"]), P.SystemRoles)).toBe(
      false,
    );
  });
});

describe("CAPABILITIES", () => {
  it.each(Object.entries(CAPABILITIES))(
    "%s names known permissions",
    (_, gate) => {
      const perms = gatePermissions(gate);
      expect(perms.length).toBeGreaterThan(0);
      for (const p of perms) expect(PERMISSION_IDS).toContain(p);
    },
  );

  it("draws scopes as the API does", () => {
    // Teachers grade and mark their own sections; they oversee nothing
    const teacher = grantsOf("teacher");
    expect(hasCapability(teacher, "grading")).toBe(true);
    expect(hasCapability(teacher, "takeAttendance")).toBe(true);
    expect(hasCapability(teacher, "gradebookOversight")).toBe(false);
    expect(hasCapability(teacher, "attendanceOversight")).toBe(false);
    expect(hasCapability(teacher, "manageCurriculum")).toBe(false);
    // Learners only ever have self-service
    for (const learner of [grantsOf("student"), grantsOf("parent")]) {
      expect(hasCapability(learner, "gradebookSelf")).toBe(true);
      expect(hasCapability(learner, "grading")).toBe(false);
      expect(hasCapability(learner, "attendanceRegisters")).toBe(false);
      expect(hasCapability(learner, "browseTimetables")).toBe(false);
    }
  });
});

describe("scheduling capabilities", () => {
  it("draws scopes as the API does", () => {
    for (const learner of [grantsOf("student"), grantsOf("parent")]) {
      expect(hasCapability(learner, "viewMySchedule")).toBe(true);
      expect(hasCapability(learner, "browseSchedules")).toBe(false);
      expect(hasCapability(learner, "bookSchedules")).toBe(false);
    }
    const teacher = grantsOf("teacher");
    expect(hasCapability(teacher, "browseSchedules")).toBe(true);
    expect(hasCapability(teacher, "bookSchedules")).toBe(true);
    expect(hasCapability(teacher, "manageScheduling")).toBe(false);
    for (const role of ["admin", "staff", "exam_coordinator"] as const) {
      expect(hasCapability(grantsOf(role), "manageScheduling")).toBe(true);
      expect(hasCapability(grantsOf(role), "bookSchedules")).toBe(true);
    }
    // Booking alone still browses (the board holds it to its own bookings)
    expect(hasCapability(customRole(P.SchedulingBook), "browseSchedules")).toBe(
      true,
    );
    expect(hasCapability(customRole(P.SchedulingView), "bookSchedules")).toBe(
      false,
    );
  });

  it("are not system privileges", () => {
    expect(
      mayAssignRole(
        customRole(P.StaffEdit),
        [P.SchedulingManage, P.SchedulingBook],
        "scheduler",
      ),
    ).toBe(true);
  });
});

describe("homework capabilities", () => {
  it("draws scopes as the API does", () => {
    // Learners read their own; only the learner hands work in
    const student = grantsOf("student");
    expect(hasCapability(student, "viewMyHomework")).toBe(true);
    expect(hasCapability(student, "submitHomework")).toBe(true);
    expect(hasCapability(student, "browseHomework")).toBe(false);
    expect(hasCapability(student, "teachHomework")).toBe(false);
    // Guardians follow a ward's homework and never hand it in
    const parent = grantsOf("parent");
    expect(hasCapability(parent, "viewMyHomework")).toBe(true);
    expect(hasCapability(parent, "submitHomework")).toBe(false);
    expect(hasCapability(parent, "browseHomework")).toBe(false);
    // Teachers set work for what they teach; they manage nothing
    const teacher = grantsOf("teacher");
    expect(hasCapability(teacher, "browseHomework")).toBe(true);
    expect(hasCapability(teacher, "teachHomework")).toBe(true);
    expect(hasCapability(teacher, "manageHomework")).toBe(false);
    expect(hasCapability(teacher, "submitHomework")).toBe(false);
    for (const role of ["admin", "staff"] as const) {
      expect(hasCapability(grantsOf(role), "manageHomework")).toBe(true);
      expect(hasCapability(grantsOf(role), "teachHomework")).toBe(true);
    }
    // The exam coordinator reads the board
    const coordinator = grantsOf("exam_coordinator");
    expect(hasCapability(coordinator, "browseHomework")).toBe(true);
    expect(hasCapability(coordinator, "teachHomework")).toBe(false);
    // Teaching alone still browses (the board holds it to its own)
    expect(hasCapability(customRole(P.HomeworkTeach), "browseHomework")).toBe(
      true,
    );
    expect(hasCapability(customRole(P.HomeworkView), "teachHomework")).toBe(
      false,
    );
  });
});

describe("staff attendance capabilities", () => {
  const all = [
    "viewStaffAttendanceModule",
    "staffAttendanceSelf",
    "viewStaffAttendance",
    "markStaffAttendance",
    "manageStaffAttendance",
    "exportStaffAttendance",
  ] as const;

  it("never reach learners or guardians", () => {
    for (const role of ["student", "parent"] as const) {
      for (const c of all) expect(hasCapability(grantsOf(role), c)).toBe(false);
      expect(
        DEFAULT_GRANTS[role].some((p) => p.startsWith("staff_attendance.")),
      ).toBe(false);
    }
  });

  it("draws scopes as the API does", () => {
    // Teachers and exam coordinators have their own attendance and leave only
    for (const role of ["teacher", "exam_coordinator"] as const) {
      const grants = grantsOf(role);
      expect(hasCapability(grants, "viewStaffAttendanceModule")).toBe(true);
      expect(hasCapability(grants, "staffAttendanceSelf")).toBe(true);
      expect(hasCapability(grants, "viewStaffAttendance")).toBe(false);
      expect(hasCapability(grants, "markStaffAttendance")).toBe(false);
      expect(hasCapability(grants, "manageStaffAttendance")).toBe(false);
      expect(hasCapability(grants, "exportStaffAttendance")).toBe(false);
    }
    // Staff keep the register and cover, and export; they decide no leave
    const staff = grantsOf("staff");
    expect(hasCapability(staff, "viewStaffAttendance")).toBe(true);
    expect(hasCapability(staff, "markStaffAttendance")).toBe(true);
    expect(hasCapability(staff, "exportStaffAttendance")).toBe(true);
    expect(hasCapability(staff, "manageStaffAttendance")).toBe(false);
    // Administrators have all of it
    for (const c of all) expect(hasCapability(grantsOf("admin"), c)).toBe(true);
  });

  it("follows permissions, not role names", () => {
    // Managing implies browsing and marking, but not one's own attendance
    const manager = customRole(P.StaffAttendanceManage);
    expect(hasCapability(manager, "viewStaffAttendance")).toBe(true);
    expect(hasCapability(manager, "markStaffAttendance")).toBe(true);
    expect(hasCapability(manager, "staffAttendanceSelf")).toBe(false);
    // Exporting alone opens the page, and nothing else of it
    const exporter = customRole(P.StaffAttendanceExport);
    expect(hasCapability(exporter, "viewStaffAttendanceModule")).toBe(true);
    expect(hasCapability(exporter, "viewStaffAttendance")).toBe(false);
    const viewer = customRole(P.StaffAttendanceView);
    expect(hasCapability(viewer, "viewStaffAttendance")).toBe(true);
    expect(hasCapability(viewer, "markStaffAttendance")).toBe(false);
    expect(hasCapability(NO_PERMISSIONS, "viewStaffAttendanceModule")).toBe(
      false,
    );
  });
});

describe("mayAssignRole", () => {
  const hr = customRole(P.StaffView, P.StaffEdit);
  it("guards roles that administer access, as the API does", () => {
    expect(mayAssignRole(hr, [P.AttendanceMark], "teacher")).toBe(true);
    expect(mayAssignRole(hr, [], "observer")).toBe(true);
    expect(mayAssignRole(hr, [P.SystemAudit], "auditor")).toBe(false);
    expect(mayAssignRole(hr, [P.SystemRoles], "deputy")).toBe(false);
    // The administrator role is guarded whatever it was left granting
    expect(mayAssignRole(hr, [], "admin")).toBe(false);
    expect(mayAssignRole(grantsOf("admin"), [P.SystemRoles], "admin")).toBe(
      true,
    );
    expect(
      mayAssignRole(customRole(P.SystemUsers), [P.SystemAudit], "auditor"),
    ).toBe(true);
    expect(
      mayAssignRole(customRole(P.SystemUsers), [P.SystemRoles], "deputy"),
    ).toBe(false);
  });
});

import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

import {
  NO_PERMISSIONS,
  PERMISSIONS as P,
  PERMISSION_IDS,
  gatePermissions,
  type PermissionSet,
} from "@/lib/permissions";
import {
  DEFAULT_ROLES,
  customRole,
  grantsOf,
  type DefaultRole,
} from "@/lib/__tests__/role-grants";
import {
  FEATURE_DEFINITIONS,
  FEATURE_PATHS,
  FEATURE_REGISTRY,
  canOpen,
  featuresFor,
  navFor,
  searchFeatures,
  type Feature,
  type FeaturePath,
} from "../feature-catalog";

const everything = (perms: PermissionSet): Feature[] => {
  const f = featuresFor(perms);
  return [...f.modules, ...f.workflows];
};

const routesDir = fileURLToPath(new URL("../../../routes", import.meta.url));
// Pages every visitor reaches: the sign-in page, the dashboard (any signed-in
// account; it shows what the account's grants open) and the root layout
const OPEN_ROUTES = new Set(["__root.tsx", "index.tsx", "login.tsx"]);

describe("FEATURE_REGISTRY", () => {
  it("has an entry, with a gate, for every page under src/routes", () => {
    const pages = readdirSync(routesDir).filter(
      (f) => f.endsWith(".tsx") && !OPEN_ROUTES.has(f),
    );
    expect(pages.length).toBeGreaterThan(0);
    for (const file of pages) {
      const path = `/${file.replace(/\.tsx$/, "")}`;
      expect(FEATURE_PATHS, `${file} has no FEATURE_REGISTRY entry`).toContain(
        path,
      );
      // ...and the page guards itself by that entry
      const source = readFileSync(`${routesDir}/${file}`, "utf8");
      expect(
        source,
        `${file} must render <PermissionGuard path="${path}">`,
      ).toContain(`<PermissionGuard path="${path}">`);
    }
    // Nor does the registry list a page that is gone
    for (const path of FEATURE_PATHS)
      expect(readdirSync(routesDir)).toContain(`${path.slice(1)}.tsx`);
  });

  it.each(FEATURE_PATHS)(
    "gives %s a non-empty gate of known permissions",
    (path) => {
      const perms = gatePermissions(FEATURE_REGISTRY[path].access);
      expect(perms.length).toBeGreaterThan(0);
      for (const p of perms) expect(PERMISSION_IDS).toContain(p);
    },
  );

  it("gates every page by permission, as the API does", () => {
    expect(
      Object.fromEntries(
        FEATURE_PATHS.map((path) => [
          path,
          DEFAULT_ROLES.filter((r) => canOpen(grantsOf(r), path)),
        ]),
      ),
    ).toEqual({
      "/students": ["admin", "teacher", "staff", "exam_coordinator"],
      "/staff": ["admin", "staff"],
      "/staff-attendance": ["admin", "teacher", "staff", "exam_coordinator"],
      "/academics": ["admin", "teacher", "staff", "exam_coordinator"],
      "/roles": ["admin"],
      "/audit-logs": ["admin"],
      "/attendance": DEFAULT_ROLES,
      "/timetable": DEFAULT_ROLES,
      "/schedules": DEFAULT_ROLES,
      "/exams": DEFAULT_ROLES,
      "/announcements": DEFAULT_ROLES,
      "/homework": DEFAULT_ROLES,
      "/results": DEFAULT_ROLES,
      "/performance": DEFAULT_ROLES,
      "/syllabus": ["admin", "teacher", "student", "staff", "parent"],
    });
  });
});

describe("the audit trail", () => {
  it("opens to system.audit, alone or with other grants, and to nothing else", () => {
    const auditor = customRole(P.SystemAudit);
    expect(canOpen(auditor, "/audit-logs")).toBe(true);
    expect(featuresFor(auditor).modules.map((f) => f.to)).toEqual([
      "/audit-logs",
    ]);
    expect(navFor(auditor)).toEqual([
      {
        label: "Management",
        items: [FEATURE_REGISTRY["/audit-logs"]],
      },
    ]);

    const registrar = customRole(P.SystemAudit, P.StudentsView, P.StaffView);
    expect(canOpen(registrar, "/audit-logs")).toBe(true);
    expect(featuresFor(registrar).modules.map((f) => f.to)).toContain(
      "/audit-logs",
    );

    // Managing roles or accounts is not reading their history
    for (const perms of [
      customRole(P.SystemRoles),
      customRole(P.SystemUsers, P.StaffEdit),
      customRole(P.AttendanceEdit, P.GradebookOversight),
    ]) {
      expect(canOpen(perms, "/audit-logs")).toBe(false);
      expect(everything(perms).some((f) => f.to === "/audit-logs")).toBe(false);
    }
  });

  it("is found by search", () => {
    const titles = searchFeatures(everything(grantsOf("admin")), "audit").map(
      (f) => f.title,
    );
    expect(titles[0]).toBe("Audit & Activity Logs");
  });
});

describe("announcements", () => {
  const tile = (perms: PermissionSet) =>
    featuresFor(perms).modules.find((f) => f.to === "/announcements");
  const broadcast = (perms: PermissionSet) =>
    featuresFor(perms).workflows.some(
      (f) => f.id === "workflow-broadcast-announcement",
    );

  it.each([
    ["admin", "Announcements & Broadcasts", true],
    ["staff", "Announcements & Broadcasts", true],
    ["exam_coordinator", "Announcements & Broadcasts", true],
    ["teacher", "Class Announcements", true],
    ["student", "Announcements", false],
    ["parent", "Announcements", false],
  ] as const)("gives %s the tile %j, broadcasting %s", (role, title, sends) => {
    expect(tile(grantsOf(role))?.title).toBe(title);
    expect(broadcast(grantsOf(role))).toBe(sends);
  });

  it("opens to any one of its grants, and to nothing else", () => {
    for (const p of [
      P.AnnouncementsRead,
      P.AnnouncementsSend,
      P.AnnouncementsManage,
    ])
      expect(canOpen(customRole(p), "/announcements")).toBe(true);
    // Reading is not sending
    expect(broadcast(customRole(P.AnnouncementsRead))).toBe(false);
    expect(broadcast(customRole(P.AnnouncementsSend))).toBe(true);
    for (const perms of [
      customRole(P.SystemRoles, P.SystemAudit),
      customRole(P.StudentsEdit, P.StaffEdit),
    ])
      expect(canOpen(perms, "/announcements")).toBe(false);
  });

  it("is found by search", () => {
    const titles = searchFeatures(
      everything(grantsOf("teacher")),
      "announcement",
    ).map((f) => f.title);
    expect(titles[0]).toBe("Class Announcements");
    expect(titles).toContain("Broadcast an Announcement");
  });
});

describe("campus events (/schedules)", () => {
  const tile = (perms: PermissionSet) =>
    featuresFor(perms).modules.find((f) => f.to === "/schedules");
  const workflows = (perms: PermissionSet) =>
    featuresFor(perms)
      .workflows.filter((f) => f.to === "/schedules")
      .map((f) => f.id);

  it.each([
    [
      "admin",
      "Campus Events & Venues",
      ["workflow-book-event", "workflow-manage-venues"],
    ],
    [
      "staff",
      "Campus Events & Venues",
      ["workflow-book-event", "workflow-manage-venues"],
    ],
    [
      "exam_coordinator",
      "Campus Events & Venues",
      ["workflow-book-event", "workflow-manage-venues"],
    ],
    ["teacher", "Campus Events", ["workflow-book-event"]],
    ["student", "My Campus Events", []],
    ["parent", "My Campus Events", []],
  ] as const)("gives %s the tile %j and the tasks %j", (role, title, tasks) => {
    expect(tile(grantsOf(role))?.title).toBe(title);
    expect(workflows(grantsOf(role))).toEqual(tasks);
  });

  it("opens to any one of its grants, and to nothing else", () => {
    for (const p of [
      P.SchedulingSelf,
      P.SchedulingView,
      P.SchedulingBook,
      P.SchedulingManage,
    ])
      expect(canOpen(customRole(p), "/schedules")).toBe(true);
    // Viewing is not booking, and booking is not managing venues
    expect(workflows(customRole(P.SchedulingView))).toEqual([]);
    expect(workflows(customRole(P.SchedulingBook))).toEqual([
      "workflow-book-event",
    ]);
    for (const perms of [
      customRole(P.AcademicsTimetableManage, P.AnnouncementsManage),
      customRole(P.ExamsSelf, P.ExamsView, P.ExamsBook, P.ExamsManage),
      customRole(P.SystemRoles),
    ])
      expect(canOpen(perms, "/schedules")).toBe(false);
  });

  it("is in the classroom group, and found by search", () => {
    expect(FEATURE_REGISTRY["/schedules"].nav).toMatchObject({
      label: "Events",
      group: "Classroom",
    });
    const titles = searchFeatures(everything(grantsOf("teacher")), "event").map(
      (f) => f.title,
    );
    expect(titles).toContain("Campus Events");
    expect(titles).toContain("Book a Campus Event");
    expect(
      searchFeatures(everything(grantsOf("admin")), "venues").map(
        (f) => f.title,
      ),
    ).toContain("Classrooms & Campus Venues");
  });
});

describe("examinations (/exams)", () => {
  const tile = (perms: PermissionSet) =>
    featuresFor(perms).modules.find((f) => f.to === "/exams");
  const workflows = (perms: PermissionSet) =>
    featuresFor(perms)
      .workflows.filter((f) => f.to === "/exams")
      .map((f) => f.id);

  it.each([
    [
      "admin",
      "Examination Management",
      ["workflow-book-exam", "workflow-view-exams"],
    ],
    [
      "staff",
      "Examination Management",
      ["workflow-book-exam", "workflow-view-exams"],
    ],
    [
      "exam_coordinator",
      "Examination Management",
      ["workflow-book-exam", "workflow-view-exams"],
    ],
    ["teacher", "Tests & Exams", ["workflow-book-exam", "workflow-view-exams"]],
    ["student", "My Exams", ["workflow-view-exams"]],
    ["parent", "My Exams", ["workflow-view-exams"]],
  ] as const)("gives %s the tile %j and the tasks %j", (role, title, tasks) => {
    expect(tile(grantsOf(role))?.title).toBe(title);
    expect(workflows(grantsOf(role))).toEqual(tasks);
  });

  it("opens to any one of its grants, and to nothing else", () => {
    for (const p of [P.ExamsSelf, P.ExamsView, P.ExamsBook, P.ExamsManage])
      expect(canOpen(customRole(p), "/exams")).toBe(true);
    // Viewing the board is not scheduling
    expect(workflows(customRole(P.ExamsView))).toEqual(["workflow-view-exams"]);
    expect(tile(customRole(P.ExamsView))?.title).toBe("Examination Board");
    // Campus events and venues reach no exam
    for (const perms of [
      customRole(
        P.SchedulingSelf,
        P.SchedulingView,
        P.SchedulingBook,
        P.SchedulingManage,
      ),
      customRole(P.GradebookOversight),
    ])
      expect(canOpen(perms, "/exams")).toBe(false);
  });

  it("is in the academics group, and found by search", () => {
    expect(FEATURE_REGISTRY["/exams"].nav).toMatchObject({
      label: "Exams",
      group: "Academics",
    });
    const titles = searchFeatures(everything(grantsOf("teacher")), "exam").map(
      (f) => f.title,
    );
    expect(titles).toContain("Tests & Exams");
    expect(titles).toContain("Schedule a Test or Exam");
    expect(
      searchFeatures(everything(grantsOf("student")), "date sheet").map(
        (f) => f.title,
      ),
    ).toContain("Exam Date Sheet");
  });
});

describe("homework and resources (/homework)", () => {
  const tile = (perms: PermissionSet) =>
    featuresFor(perms).modules.find((f) => f.to === "/homework");
  const workflows = (perms: PermissionSet) =>
    featuresFor(perms)
      .workflows.filter((f) => f.to === "/homework")
      .map((f) => f.id);
  const teaching = [
    "workflow-view-homework",
    "workflow-create-homework",
    "workflow-share-resource",
  ];

  it.each([
    ["admin", "Homework & Resources", teaching],
    ["staff", "Homework & Resources", teaching],
    ["teacher", "Homework & Resources", teaching],
    ["exam_coordinator", "Homework Board", ["workflow-view-homework"]],
    ["student", "My Homework", ["workflow-view-homework"]],
    ["parent", "My Homework", ["workflow-view-homework"]],
  ] as const)("gives %s the tile %j and the tasks %j", (role, title, tasks) => {
    expect(tile(grantsOf(role))?.title).toBe(title);
    expect(workflows(grantsOf(role))).toEqual(tasks);
  });

  it("opens to any one of its grants, and to nothing else", () => {
    for (const p of [
      P.HomeworkSelf,
      P.HomeworkSubmit,
      P.HomeworkView,
      P.HomeworkTeach,
      P.HomeworkManage,
    ])
      expect(canOpen(customRole(p), "/homework")).toBe(true);
    // Reading the board is not setting homework
    expect(workflows(customRole(P.HomeworkView))).toEqual([
      "workflow-view-homework",
    ]);
    for (const perms of [
      customRole(P.SyllabusManage, P.GradebookOversight),
      customRole(P.ExamsManage, P.SchedulingManage),
    ])
      expect(canOpen(perms, "/homework")).toBe(false);
  });

  it("is in the classroom group, and found by search", () => {
    expect(FEATURE_REGISTRY["/homework"]).toMatchObject({
      title: "Homework & Resources",
      nav: { label: "Homework", group: "Classroom" },
    });
    const titles = searchFeatures(
      everything(grantsOf("teacher")),
      "homework",
    ).map((f) => f.title);
    expect(titles[0]).toBe("Homework & Resources");
    expect(titles).toContain("Set Homework");
    expect(
      searchFeatures(everything(grantsOf("teacher")), "notes").map(
        (f) => f.title,
      ),
    ).toContain("Share a Learning Resource");
    expect(
      searchFeatures(everything(grantsOf("student")), "homework").map(
        (f) => f.title,
      ),
    ).toContain("My Homework");
  });
});

describe("staff attendance (/staff-attendance)", () => {
  const tile = (perms: PermissionSet) =>
    featuresFor(perms).modules.find((f) => f.to === "/staff-attendance");
  const workflows = (perms: PermissionSet) =>
    featuresFor(perms)
      .workflows.filter((f) => f.to === "/staff-attendance")
      .map((f) => f.id);

  it.each([
    [
      "admin",
      "Staff Attendance & Leave",
      [
        "workflow-apply-leave",
        "workflow-staff-register",
        "workflow-approve-leave",
        "workflow-assign-substitute",
      ],
    ],
    [
      "staff",
      "Staff Register & Cover",
      [
        "workflow-apply-leave",
        "workflow-staff-register",
        "workflow-assign-substitute",
      ],
    ],
    ["teacher", "My Attendance & Leave", ["workflow-apply-leave"]],
    ["exam_coordinator", "My Attendance & Leave", ["workflow-apply-leave"]],
  ] as const)("gives %s the tile %j and the tasks %j", (role, title, tasks) => {
    expect(tile(grantsOf(role))?.title).toBe(title);
    expect(workflows(grantsOf(role))).toEqual(tasks);
  });

  it("is closed to learners and guardians, and opens by permission alone", () => {
    for (const role of ["student", "parent"] as const) {
      expect(canOpen(grantsOf(role), "/staff-attendance")).toBe(false);
      expect(tile(grantsOf(role))).toBeUndefined();
      expect(workflows(grantsOf(role))).toEqual([]);
    }
    for (const p of [
      P.StaffAttendanceSelf,
      P.StaffAttendanceView,
      P.StaffAttendanceMark,
      P.StaffAttendanceManage,
      P.StaffAttendanceExport,
    ])
      expect(canOpen(customRole(p), "/staff-attendance")).toBe(true);
    expect(
      canOpen(customRole(P.StaffView, P.StaffEdit), "/staff-attendance"),
    ).toBe(false);
    // Viewing alone offers no task that changes anything
    expect(workflows(customRole(P.StaffAttendanceView))).toEqual([]);
  });

  it("is in the management group, and found by search", () => {
    expect(FEATURE_REGISTRY["/staff-attendance"]).toMatchObject({
      title: "Staff Attendance",
      nav: { label: "Staff Attendance", group: "Management" },
    });
    expect(
      navFor(grantsOf("teacher"))
        .find((g) => g.label === "Management")
        ?.items.map((i) => i.path),
    ).toContain("/staff-attendance");
    expect(
      searchFeatures(everything(grantsOf("admin")), "substitute").map(
        (f) => f.title,
      ),
    ).toContain("Assign a Substitute");
    expect(
      searchFeatures(everything(grantsOf("teacher")), "leave").map(
        (f) => f.title,
      ),
    ).toContain("Apply for Leave");
  });
});

describe("feature definitions", () => {
  it.each(FEATURE_DEFINITIONS.map((d) => [d.id, d] as const))(
    "%s has a gate of known permissions and a page",
    (_, def) => {
      const perms = gatePermissions(def.access);
      expect(perms.length).toBeGreaterThan(0);
      for (const p of perms) expect(PERMISSION_IDS).toContain(p);
      expect(FEATURE_PATHS).toContain(def.to);
    },
  );
});

describe("featuresFor", () => {
  it.each(DEFAULT_ROLES)(
    "offers %s exactly the pages it may open",
    (role: DefaultRole) => {
      const perms = grantsOf(role);
      const features = everything(perms);
      expect(features.length).toBeGreaterThan(0);
      for (const f of features) expect(canOpen(perms, f.to)).toBe(true);
      // Every page the role may reach has a tile
      const tiles = new Set(featuresFor(perms).modules.map((f) => f.to));
      for (const path of FEATURE_PATHS)
        expect(tiles.has(path as FeaturePath)).toBe(canOpen(perms, path));
    },
  );

  it("gives an account whose role grants nothing nothing", () => {
    expect(featuresFor(NO_PERMISSIONS)).toEqual({ modules: [], workflows: [] });
    expect(navFor(NO_PERMISSIONS)).toEqual([]);
  });

  it("gives a custom role the pages its grants open, and no others", () => {
    const dean = customRole(
      P.AcademicsGrades,
      P.GradebookOversight,
      P.StudentsView,
    );
    const tiles = featuresFor(dean).modules.map((f) => f.to);
    expect(tiles).toEqual(["/results", "/performance", "/students"]);
    // The same pages in the sidebar
    const nav = navFor(dean).flatMap((g) => g.items.map((i) => i.path));
    expect(nav.sort()).toEqual(["/performance", "/results", "/students"]);
    for (const closed of ["/roles", "/staff"] as const) {
      expect(canOpen(dean, closed)).toBe(false);
      expect(everything(dean).some((f) => f.to === closed)).toBe(false);
    }
    // Described by what it can do: school-wide results
    const results = featuresFor(dean).modules.find((f) => f.to === "/results");
    expect(results?.title).toBe("Results & Gradebook");
  });

  it("follows grants, not role keys: a grant added or removed moves the tile", () => {
    const clerk = customRole(P.AttendanceView, P.AttendanceMark);
    expect(featuresFor(clerk).modules.map((f) => f.to)).toEqual([
      "/attendance",
    ]);
    const tile = featuresFor(clerk).modules[0];
    expect(tile.description).toBe(
      "Mark attendance for the class in front of you",
    );
    // With oversight, the same page is described as the school's
    const overseer = customRole(P.AttendanceView, P.AttendanceEdit);
    expect(featuresFor(overseer).modules[0].description).toMatch(/Oversight/);
    expect(featuresFor(overseer).modules[0].badge).toBe("at-risk");
  });

  it.each([
    ["admin", "Curriculum & Syllabus"],
    ["staff", "Curriculum & Syllabus"],
    ["teacher", "Syllabus"],
    ["student", "My Syllabus"],
    ["parent", "My Syllabus"],
  ] as const)("gives %s the syllabus tile %j", (role, title) => {
    const perms = grantsOf(role);
    const tile = featuresFor(perms).modules.find((f) => f.to === "/syllabus");
    expect(tile?.title).toBe(title);
    // Its search task comes along
    expect(featuresFor(perms).workflows.some((f) => f.to === "/syllabus")).toBe(
      true,
    );
  });

  it("names pages by capability: a teacher's students are their own", () => {
    const tile = (perms: PermissionSet) =>
      featuresFor(perms).modules.find((f) => f.to === "/students")?.title;
    expect(tile(grantsOf("teacher"))).toBe("My Students");
    expect(tile(grantsOf("admin"))).toBe("Students");
    // Grading while overseeing the school is not teaching one's own students
    expect(tile(grantsOf("exam_coordinator"))).toBe("Students");
  });

  it("badges a learner's results and nobody else's", () => {
    const badge = (perms: PermissionSet) =>
      featuresFor(perms).modules.find((f) => f.to === "/results")?.badge;
    expect(badge(grantsOf("student"))).toBe("new-results");
    expect(badge(grantsOf("parent"))).toBe("new-results");
    expect(badge(grantsOf("teacher"))).toBeUndefined();
    expect(badge(grantsOf("admin"))).toBeUndefined();
  });
});

describe("navFor", () => {
  it("groups an administrator's pages and leaves learners the classroom and academics", () => {
    expect(navFor(grantsOf("admin")).map((g) => g.label)).toEqual([
      "Management",
      "Classroom",
      "Academics",
    ]);
    const student = navFor(grantsOf("student"));
    expect(student.map((g) => g.label)).toEqual(["Classroom", "Academics"]);
    expect(student.flatMap((g) => g.items.map((i) => i.nav.label))).toEqual([
      "Attendance",
      "Timetable",
      "Events",
      "Announcements",
      "Homework",
      "Exams",
      "Results",
      "Performance",
      "Syllabus",
    ]);
  });
});

describe("searchFeatures", () => {
  const admin = everything(grantsOf("admin"));
  const titles = (q: string, features = admin) =>
    searchFeatures(features, q).map((f) => f.title);

  it("finds nothing for an empty or blank query", () => {
    expect(searchFeatures(admin, "")).toEqual([]);
    expect(searchFeatures(admin, "   ")).toEqual([]);
    expect(searchFeatures(admin, "—")).toEqual([]);
  });

  it("puts a title starting with the query first, the page before its tasks", () => {
    const results = searchFeatures(admin, "attendance");
    expect(results[0]).toMatchObject({ title: "Attendance", kind: "module" });
    // Staff attendance has the word inside its title, so it is found too,
    // after the page whose title starts with it
    expect(results.map((f) => [f.title, f.kind, f.to])).toEqual([
      ["Attendance", "module", "/attendance"],
      ["Attendance Oversight & At-Risk Alerts", "workflow", "/attendance"],
      ["Staff Attendance & Leave", "module", "/staff-attendance"],
      ["Take Class Attendance", "workflow", "/attendance"],
    ]);
    // Each page comes before its own tasks
    for (const to of ["/attendance", "/staff-attendance"] as const) {
      const page = results.findIndex((f) => f.to === to && f.kind === "module");
      expect(page).toBeGreaterThanOrEqual(0);
      results.forEach((f, i) => {
        if (f.to === to && f.kind === "workflow")
          expect(i).toBeGreaterThan(page);
      });
    }
  });

  it("ranks a title match above a keyword or description match", () => {
    // "Timetable" has it in its title; others only mention schedules
    expect(titles("timetable")[0]).toBe("Timetable");
  });

  it("needs every word of the query to match somewhere", () => {
    expect(titles("attendance syllabus")).toEqual([]);
    expect(titles("roles permissions")).toContain("Roles & Permissions");
  });

  it("ignores case, diacritics and punctuation", () => {
    expect(titles("ATTENDANCE")[0]).toBe("Attendance");
    expect(titles("Atténdânce")[0]).toBe("Attendance");
    expect(titles("  attendance!! ")[0]).toBe("Attendance");
    expect(titles("time-table")).toContain("Timetable");
    // "&" reads as "and"
    expect(titles("roles & permissions")[0]).toBe("Roles & Permissions");
    expect(titles("roles and permissions")[0]).toBe("Roles & Permissions");
  });

  it("only searches what the account was offered", () => {
    expect(titles("roles", everything(grantsOf("teacher")))).not.toContain(
      "Roles & Permissions",
    );
    expect(searchFeatures(everything(NO_PERMISSIONS), "attendance")).toEqual(
      [],
    );
  });
});

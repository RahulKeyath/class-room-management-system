// @vitest-environment jsdom
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import type { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import {
  PERMISSIONS as P,
  satisfiesGate,
  type PermissionGate,
  type PermissionId,
  type PermissionSet,
} from "@/lib/permissions";
import { customRole, grantsOf } from "@/lib/__tests__/role-grants";
import { AttendanceManager } from "@/modules/attendance/components/attendance-manager";
import { ResultsManager } from "@/modules/gradebook/components/results-manager";
import { PerformanceManager } from "@/modules/gradebook/components/performance-view";
import { SyllabusManager } from "@/modules/syllabus/components/syllabus-manager";
import { TimetableManager } from "@/modules/timetable/components/timetable-manager";

// An account granted more than one view of a page (faculty and self-service,
// say) switches between them; one granted a single view sees it alone.

const account = vi.hoisted(() => ({
  permissions: new Set<string>() as PermissionSet,
}));

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: { id: "7", institution_id: 1, role: "custom", role_id: 99 },
    permissions: account.permissions,
    can: (gate: PermissionGate | PermissionId) =>
      satisfiesGate(account.permissions, gate),
  }),
}));

// Every API call is recorded and never answers: the views render their
// loading states, and which calls they make tells them apart
const calls = vi.hoisted(() => new Map<string, ReturnType<typeof vi.fn>>());
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  const api = new Proxy(
    {},
    {
      get: (_, name: string) => {
        if (!calls.has(name))
          calls.set(
            name,
            vi.fn(() => new Promise(() => {})),
          );
        return calls.get(name);
      },
    },
  );
  return { ...actual, api };
});
const called = (name: string) => calls.get(name)?.mock.calls ?? [];

// The URL's search, which navigating to "." updates as the router would: the
// views keep their scope, ward and faculty look-up in it
type Search = Record<string, unknown>;
const url = vi.hoisted(() => {
  let search: Record<string, unknown> = {};
  const listeners = new Set<() => void>();
  return {
    get: () => search,
    set: (next: Record<string, unknown>) => {
      // As in a URL, a key without a value is left out
      search = Object.fromEntries(
        Object.entries(next).filter(([, v]) => v !== undefined),
      );
      listeners.forEach((l) => l());
    },
    subscribe: (l: () => void) => {
      listeners.add(l);
      return () => {
        listeners.delete(l);
      };
    },
  };
});
vi.mock("@tanstack/react-router", async () => {
  const { useSyncExternalStore } = await import("react");
  return {
    useSearch: () => useSyncExternalStore(url.subscribe, url.get),
    useNavigate:
      () =>
      ({ search }: { search?: Search | ((prev: Search) => Search) }) => {
        url.set(typeof search === "function" ? search(url.get()) : {});
        return Promise.resolve();
      },
    Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
  };
});

// Views kept in files of their own stand in for themselves
vi.mock("@/modules/syllabus/components/admin-curriculum-view", () => ({
  AdminCurriculumView: ({ canEdit }: { canEdit: boolean }) => (
    <p>curriculum view{canEdit ? " (editable)" : " (read-only)"}</p>
  ),
}));
vi.mock("@/modules/syllabus/components/teacher-syllabus-view", () => ({
  TeacherSyllabusView: () => <p>delivery view</p>,
}));
vi.mock("@/modules/syllabus/components/learner-syllabus-view", () => ({
  LearnerSyllabusView: () => <p>learner syllabus view</p>,
}));
vi.mock("@/modules/attendance/components/student-attendance-view", () => ({
  StudentAttendanceView: () => <p>own attendance view</p>,
}));
vi.mock("@/modules/gradebook/components/gradebook-manager", () => ({
  GradebookManager: () => <p>gradebook view</p>,
}));
vi.mock("@/modules/gradebook/components/institutional-performance", () => ({
  InstitutionalPerformanceDashboard: () => <p>school analytics view</p>,
}));

beforeAll(() => {
  // Radix measures elements jsdom does not lay out
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
});

function renderAs(
  permissions: PermissionSet,
  page: ReactNode,
  search: Search = {},
) {
  account.permissions = permissions;
  calls.clear();
  url.set(search);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(<QueryClientProvider client={client}>{page}</QueryClientProvider>);
}

const tab = (name: string | RegExp) => screen.getByRole("tab", { name });
const noTabs = () => expect(screen.queryAllByRole("tab")).toEqual([]);

afterEach(() => {
  cleanup();
  sessionStorage.clear();
});

// The account of the mocked useAuth: user 7 of institution 1
const WARD_KEY = "gradebook.ward.1.7";
const FACULTY_KEY = "gradebook.faculty.student.1.7";
// A teacher who is also a parent, with no oversight of the school
const teacherParent = () => customRole(P.AcademicsGrades, P.GradebookSelf);
const selected = (name: string | RegExp) =>
  tab(name).getAttribute("aria-selected") === "true";

describe("AttendanceManager", () => {
  it("lets an overseer with a record of their own switch to it", async () => {
    renderAs(
      customRole(P.AttendanceEdit, P.AttendanceSelf),
      <AttendanceManager />,
    );
    expect(tab("Registers & Oversight").getAttribute("aria-selected")).toBe(
      "true",
    );
    await waitFor(() => expect(called("getAttendanceStats").length).toBe(1));
    await userEvent.setup().click(tab("My / Ward Attendance"));
    expect(screen.getByText("own attendance view")).toBeTruthy();
  });

  it("offers a teacher's registers beside their own record", async () => {
    renderAs(
      customRole(P.AttendanceView, P.AttendanceMark, P.AttendanceSelf),
      <AttendanceManager />,
    );
    expect(tab("My Registers")).toBeTruthy();
    await waitFor(() =>
      expect(called("getActiveAttendanceSession").length).toBe(1),
    );
    expect(called("getAttendanceStats")).toEqual([]);
  });

  it("shows a single view alone", () => {
    renderAs(grantsOf("student"), <AttendanceManager />);
    noTabs();
    expect(screen.getByText("own attendance view")).toBeTruthy();
  });
});

describe("SyllabusManager", () => {
  it("switches an overseer who also teaches between curriculum and teaching", async () => {
    renderAs(
      customRole(P.SyllabusView, P.SyllabusDeliver),
      <SyllabusManager />,
    );
    expect(screen.getByText("curriculum view (read-only)")).toBeTruthy();
    await userEvent.setup().click(tab("My Teaching"));
    expect(screen.getByText("delivery view")).toBeTruthy();
  });

  it("offers an author with wards all that is theirs", async () => {
    renderAs(
      customRole(P.SyllabusManage, P.SyllabusDeliver, P.SyllabusSelf),
      <SyllabusManager />,
    );
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "Curriculum",
      "Record Progress",
      "My / Ward Syllabus",
    ]);
    expect(screen.getByText("curriculum view (editable)")).toBeTruthy();
    await userEvent.setup().click(tab("My / Ward Syllabus"));
    expect(screen.getByText("learner syllabus view")).toBeTruthy();
  });

  it("shows a single view alone", () => {
    renderAs(grantsOf("teacher"), <SyllabusManager />);
    noTabs();
    expect(screen.getByText("delivery view")).toBeTruthy();
  });
});

describe("TimetableManager", () => {
  it("switches between the school's timetables and the account's own", async () => {
    renderAs(
      customRole(P.AcademicsTimetable, P.AcademicsTimetableSelf),
      <TimetableManager />,
    );
    expect(tab("School Timetable").getAttribute("aria-selected")).toBe("true");
    expect(called("getMyTimetable")).toEqual([]);
    await userEvent.setup().click(tab("My / Ward Timetable"));
    await waitFor(() => expect(called("getMyTimetable").length).toBe(1));
  });

  it("shows a learner their own alone", async () => {
    renderAs(grantsOf("parent"), <TimetableManager />);
    // (Its own week / day tabs aside)
    expect(screen.queryByRole("tab", { name: "School Timetable" })).toBeNull();
    expect(
      screen.queryByRole("tab", { name: "My / Ward Timetable" }),
    ).toBeNull();
    await waitFor(() => expect(called("getMyTimetable").length).toBe(1));
    expect(called("getTeachers")).toEqual([]);
  });
});

describe("ResultsManager", () => {
  it("gives a grader with wards their own results in self scope", async () => {
    renderAs(
      customRole(P.AcademicsGrades, P.GradebookSelf),
      <ResultsManager />,
    );
    expect(screen.getByText("gradebook view")).toBeTruthy();
    await userEvent.setup().click(tab("My / Ward Results"));
    await waitFor(() =>
      expect(called("getStudentReportCard")).toContainEqual([
        undefined,
        undefined,
        "self",
      ]),
    );
    expect(
      called("getStudentTestFeed").some(([params]) => params.scope === "self"),
    ).toBe(true);
  });

  it("leaves a grader without self-service to the gradebook", () => {
    renderAs(grantsOf("teacher"), <ResultsManager />);
    expect(screen.queryByRole("tab", { name: "My / Ward Results" })).toBeNull();
  });

  it("shows a learner their own, as a learner's, with no tabs of the gradebook", async () => {
    renderAs(grantsOf("student"), <ResultsManager />);
    expect(screen.queryByRole("tab", { name: /gradebook/i })).toBeNull();
    await waitFor(() =>
      expect(called("getStudentReportCard")).toContainEqual([
        undefined,
        undefined,
        undefined,
      ]),
    );
  });
});

describe("PerformanceManager", () => {
  it("switches a grader with wards to their own analytics in self scope", async () => {
    renderAs(
      customRole(P.GradebookOversight, P.GradebookSelf),
      <PerformanceManager />,
    );
    expect(screen.getByText("school analytics view")).toBeTruthy();
    expect(called("getPerformanceAnalytics")).toEqual([]);
    await userEvent.setup().click(tab("My / Ward Analytics"));
    await waitFor(() =>
      expect(called("getPerformanceAnalytics")).toContainEqual([
        undefined,
        undefined,
        "self",
      ]),
    );
    expect(screen.queryByText("school analytics view")).toBeNull();
  });

  it("shows one view alone", () => {
    renderAs(grantsOf("student"), <PerformanceManager />);
    noTabs();
  });
});

// One account may be a guardian and look students up as faculty: the ward it
// picked and the student it looked up are kept apart, in the URL and in the
// tab's storage, and ?scope=self opens its own view.
describe("a ward and a faculty look-up kept apart", () => {
  const facultyLookups = (id: number) => [
    ...called("getStudentTestFeed").filter(
      ([p]) => p.student_id === id && p.scope === undefined,
    ),
    ...called("getStudentReportCard").filter(
      ([, studentId, scope]) => studentId === id && scope === undefined,
    ),
    ...called("getPerformanceAnalytics").filter(
      ([, studentId, scope]) => studentId === id && scope === undefined,
    ),
  ];

  it("never looks up the remembered ward as faculty on /results", async () => {
    sessionStorage.setItem(WARD_KEY, "55");
    renderAs(teacherParent(), <ResultsManager />);
    expect(selected("Assessment & Gradebook Manager")).toBe(true);
    // Its students' results, with no one looked up yet
    await userEvent.setup().click(tab("Student Results"));
    expect(
      screen.getByText("Choose a section and student to see their results."),
    ).toBeTruthy();
    expect(facultyLookups(55)).toEqual([]);
  });

  it("never looks up the remembered ward as faculty on /performance", async () => {
    sessionStorage.setItem(WARD_KEY, "55");
    renderAs(teacherParent(), <PerformanceManager />);
    expect(selected("Student Analytics")).toBe(true);
    expect(
      screen.getByText("Choose a section and student to see their analytics."),
    ).toBeTruthy();
    // Give any query a chance to start
    await waitFor(() => expect(calls.size).toBeGreaterThan(0));
    expect(facultyLookups(55)).toEqual([]);
  });

  it("reopens the ward's results in self scope on a reload", async () => {
    renderAs(teacherParent(), <ResultsManager />, {
      scope: "self",
      ward_id: 55,
    });
    expect(selected("My / Ward Results")).toBe(true);
    await waitFor(() =>
      expect(called("getStudentReportCard")).toContainEqual([
        undefined,
        55,
        "self",
      ]),
    );
    expect(called("getStudentTestFeed")).toContainEqual([
      { term_id: undefined, student_id: 55, scope: "self" },
    ]);
    expect(facultyLookups(55)).toEqual([]);
  });

  it("reopens the ward's analytics in self scope on a reload", async () => {
    renderAs(teacherParent(), <PerformanceManager />, {
      scope: "self",
      ward_id: 55,
    });
    expect(selected("My / Ward Analytics")).toBe(true);
    await waitFor(() =>
      expect(called("getPerformanceAnalytics")).toContainEqual([
        undefined,
        55,
        "self",
      ]),
    );
    expect(facultyLookups(55)).toEqual([]);
  });

  it("switches between the ward and the student looked up, keeping both", async () => {
    renderAs(teacherParent(), <PerformanceManager />, {
      student_id: 99,
      ward_id: 55,
      scope: "self",
    });
    await waitFor(() =>
      expect(called("getPerformanceAnalytics")).toContainEqual([
        undefined,
        55,
        "self",
      ]),
    );
    expect(facultyLookups(99)).toEqual([]);

    await userEvent.setup().click(tab("Student Analytics"));
    await waitFor(() =>
      expect(called("getPerformanceAnalytics")).toContainEqual([
        undefined,
        99,
        undefined,
      ]),
    );
    expect(url.get()).toEqual({ student_id: 99, ward_id: 55 });
    expect(facultyLookups(55)).toEqual([]);

    // And back, to the same ward
    await userEvent.setup().click(tab("My / Ward Analytics"));
    expect(selected("My / Ward Analytics")).toBe(true);
    expect(url.get()).toEqual({ student_id: 99, ward_id: 55, scope: "self" });
  });

  it("remembers each choice under its own key", () => {
    renderAs(teacherParent(), <PerformanceManager />, {
      student_id: 99,
      ward_id: 55,
    });
    expect(sessionStorage.getItem(WARD_KEY)).toBe("55");
    expect(sessionStorage.getItem(FACULTY_KEY)).toBe("99");
  });

  it("opens the student looked up as faculty, not the ward, on /results", async () => {
    sessionStorage.setItem(WARD_KEY, "55");
    sessionStorage.setItem(FACULTY_KEY, "99");
    renderAs(teacherParent(), <ResultsManager />);
    expect(selected("Student Results")).toBe(true);
    await waitFor(() =>
      expect(called("getStudentTestFeed")).toContainEqual([
        { term_id: undefined, student_id: 99 },
      ]),
    );
    expect(facultyLookups(55)).toEqual([]);
  });
});

describe("?scope=self on a page with a faculty view", () => {
  it("opens an overseer's own attendance, and leaves it on switching away", async () => {
    renderAs(
      customRole(P.AttendanceEdit, P.AttendanceSelf),
      <AttendanceManager />,
      { scope: "self" },
    );
    expect(selected("My / Ward Attendance")).toBe(true);
    expect(screen.getByText("own attendance view")).toBeTruthy();
    expect(called("getAttendanceStats")).toEqual([]);

    await userEvent.setup().click(tab("Registers & Oversight"));
    expect(selected("Registers & Oversight")).toBe(true);
    expect(url.get()).toEqual({});
  });

  it("opens a teacher's own syllabus", () => {
    renderAs(
      customRole(P.SyllabusDeliver, P.SyllabusSelf),
      <SyllabusManager />,
      { scope: "self" },
    );
    expect(selected("My / Ward Syllabus")).toBe(true);
    expect(screen.getByText("learner syllabus view")).toBeTruthy();
  });

  it("opens the account's own timetable", async () => {
    renderAs(
      customRole(P.AcademicsTimetable, P.AcademicsTimetableSelf),
      <TimetableManager />,
      { scope: "self" },
    );
    expect(selected("My / Ward Timetable")).toBe(true);
    await waitFor(() => expect(called("getMyTimetable").length).toBe(1));
  });

  it("is ignored by an account without a view of its own", () => {
    renderAs(grantsOf("teacher"), <ResultsManager />, { scope: "self" });
    expect(screen.getByText("gradebook view")).toBeTruthy();
    expect(screen.queryByRole("tab", { name: "My / Ward Results" })).toBeNull();
  });
});

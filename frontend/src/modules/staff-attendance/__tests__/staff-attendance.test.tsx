// @vitest-environment jsdom
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type {
  CoverageDay,
  CoveragePeriod,
  LeaveBalances,
  LeaveItem,
  LeavePage,
  LeaveType,
  StaffAttendancePolicy,
  StaffAttendanceSummary,
  StaffRef,
  StaffRegisterPage,
  StaffRegisterRow,
  StaffSelfView,
} from "@/lib/api";
import { staffAttendanceApi } from "@/lib/api/staff-attendance";
import { PERMISSIONS as P, type PermissionSet } from "@/lib/permissions";
import { customRole, grantsOf } from "@/lib/__tests__/role-grants";
import { StaffAttendanceCenter } from "../staff-attendance-center";
import {
  EMPTY_LEAVE_FORM,
  addDays,
  formatDays,
  formatInstant,
  formatMinutes,
  formatYmd,
  isStaffAttendanceTab,
  isYmd,
  leaveFormError,
  leaveInput,
  leaveTypeError,
  leaveTypeForm,
  localYmdNow,
  markable,
  policyError,
  registerEntries,
  shiftMonth,
  tabsFor,
  type RegisterDraft,
  type StaffAttendanceTab,
} from "../lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "staff", role_id: 3 },
  permissions: new Set<string>() as PermissionSet,
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getStaffAttendanceSummary: vi.fn(),
  getStaffAttendancePolicy: vi.fn(),
  updateStaffAttendancePolicy: vi.fn(),
  getLeaveTypes: vi.fn(),
  createLeaveType: vi.fn(),
  updateLeaveType: vi.fn(),
  getStaffSelf: vi.fn(),
  staffCheckIn: vi.fn(),
  staffCheckOut: vi.fn(),
  getMyLeave: vi.fn(),
  getLeaveBalances: vi.fn(),
  applyLeave: vi.fn(),
  getLeave: vi.fn(),
  cancelLeave: vi.fn(),
  getMyCoverages: vi.fn(),
  getStaffRegister: vi.fn(),
  saveStaffRegister: vi.fn(),
  getLeaveQueue: vi.fn(),
  approveLeave: vi.fn(),
  rejectLeave: vi.fn(),
  getCoverageDay: vi.fn(),
  getSubstituteCandidates: vi.fn(),
  assignSubstitute: vi.fn(),
  setCoverageStatus: vi.fn(),
  exportStaffAttendanceCSV: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

const saveFile = vi.hoisted(() => vi.fn());
vi.mock("@/modules/audit/lib", async () => {
  const actual = await vi.importActual<typeof import("@/modules/audit/lib")>(
    "@/modules/audit/lib",
  );
  return { ...actual, saveFile };
});

const toast = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
}));
vi.mock("sonner", () => ({ toast }));

/* ── Fixtures ───────────────────────────────────────────────────── */

const TODAY = "2026-03-04";

const POLICY: StaffAttendancePolicy = {
  work_days: [1, 2, 3, 4, 5],
  work_start_time: "08:30",
  late_grace_minutes: 15,
  half_day_minutes: 240,
  allow_self_checkin: true,
  is_default: false,
  updated_at: "2026-03-01T00:00:00Z",
};

const ref = (
  id: number,
  name: string,
  over: Partial<StaffRef> = {},
): StaffRef => ({
  staff_id: id,
  user_id: 100 + id,
  full_name: name,
  employee_id: `E${id}`,
  designation: "Teacher",
  department_id: 1,
  department_name: "Science",
  staff_status: "active",
  ...over,
});

const COUNTS = {
  total: 4,
  unmarked: 2,
  present: 1,
  late: 0,
  absent: 0,
  half_day: 0,
  on_leave: 1,
  holiday: 0,
  on_duty: 0,
};

function summary(
  over: Partial<StaffAttendanceSummary> = {},
): StaffAttendanceSummary {
  return {
    today: TODAY,
    has_staff_profile: true,
    staff: ref(1, "Asha Rao"),
    can_self: true,
    can_browse: false,
    can_mark: false,
    can_manage: false,
    can_export: false,
    sole_manager: false,
    allow_self_checkin: true,
    self: {
      today_status: "",
      checked_in: false,
      checked_out: false,
      pending_leave: 1,
      upcoming_duties: 2,
    },
    register: null,
    pending_leave: null,
    uncovered_periods: null,
    ...over,
  };
}

const MONTH = {
  working_days: 3,
  present: 1,
  late: 1,
  absent: 0,
  half_day: 0,
  on_leave: 0,
  holiday: 0,
  on_duty: 0,
  unmarked: 1,
  work_minutes: 450,
};

function selfView(over: Partial<StaffSelfView> = {}): StaffSelfView {
  return {
    has_staff_profile: true,
    staff: ref(1, "Asha Rao"),
    policy: POLICY,
    today: TODAY,
    today_record: null,
    can_check_in: true,
    can_check_out: false,
    check_in_blocked: "",
    month: "2026-03",
    days: [
      {
        id: 501,
        date: "2026-03-02",
        status: "present",
        check_in_at: "2026-03-02T03:00:00Z",
        check_out_at: "2026-03-02T10:30:00Z",
        work_minutes: 450,
        source: "self_checkin",
        leave_request_id: null,
        remarks: "",
        marked_by_name: "",
        updated_at: "2026-03-02T10:30:00Z",
      },
    ],
    month_summary: MONTH,
    ...over,
  };
}

function row(
  id: number,
  name: string,
  over: Partial<StaffRegisterRow> = {},
): StaffRegisterRow {
  return {
    ...ref(id, name),
    record_id: null,
    attendance_status: "",
    check_in_at: null,
    check_out_at: null,
    work_minutes: null,
    source: "",
    leave_request_id: null,
    remarks: "",
    marked_by_name: "",
    updated_at: null,
    locked: false,
    ...over,
  };
}

const ROWS: StaffRegisterRow[] = [
  row(1, "Asha Rao", {
    record_id: 11,
    attendance_status: "present",
    check_in_at: "2026-03-04T03:05:00Z",
    source: "self_checkin",
  }),
  row(2, "Bina Das"),
  row(3, "Chitra Iyer", {
    record_id: 13,
    attendance_status: "on_leave",
    source: "leave_approval",
    leave_request_id: 70,
    locked: true,
  }),
  row(4, "Dev Menon"),
];

function registerPage(
  over: Partial<StaffRegisterPage> = {},
): StaffRegisterPage {
  return {
    date: TODAY,
    is_work_day: true,
    items: ROWS,
    next_cursor: null,
    counts: COUNTS,
    departments: [{ id: 1, name: "Science" }],
    can_mark: true,
    can_override: false,
    ...over,
  };
}

function leave(id: number, over: Partial<LeaveItem> = {}): LeaveItem {
  return {
    id,
    staff_id: 2,
    staff_user_id: 102,
    staff_name: "Bina Das",
    employee_id: "E2",
    designation: "Teacher",
    department_name: "Science",
    leave_type_id: 1,
    leave_type_code: "casual",
    leave_type_name: "Casual leave",
    is_paid: true,
    start_date: "2026-03-09",
    end_date: "2026-03-11",
    is_half_day: false,
    half_day_session: "",
    days_count: 3,
    reason: "Family wedding",
    status: "pending",
    reviewed_by_user_id: null,
    reviewer_name: "",
    reviewed_at: null,
    review_note: "",
    created_at: "2026-03-03T00:00:00Z",
    updated_at: "2026-03-03T00:00:00Z",
    is_own: false,
    can_decide: false,
    can_cancel: false,
    ...over,
  };
}

const leavePage = (items: LeaveItem[], over: Partial<LeavePage> = {}) => ({
  items,
  next_cursor: null,
  sole_manager: false,
  has_staff_profile: true,
  ...over,
});

const type = (
  id: number,
  code: string,
  name: string,
  over: Partial<LeaveType> = {},
): LeaveType => ({
  id,
  code,
  name,
  annual_quota: 12,
  is_paid: true,
  requires_reason: true,
  status: "active",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  ...over,
});

const TYPES: LeaveType[] = [
  type(1, "casual", "Casual leave"),
  type(2, "short", "Short leave", { annual_quota: 0, requires_reason: false }),
  type(3, "old", "Old leave", { status: "archived" }),
];

const BALANCES: LeaveBalances = {
  has_staff_profile: true,
  year: 2026,
  items: [
    {
      leave_type_id: 1,
      code: "casual",
      name: "Casual leave",
      annual_quota: 12,
      unlimited: false,
      is_paid: true,
      requires_reason: true,
      status: "active",
      used_days: 2.5,
      pending_days: 1,
      available_days: 8.5,
    },
    {
      leave_type_id: 2,
      code: "short",
      name: "Short leave",
      annual_quota: 0,
      unlimited: true,
      is_paid: true,
      requires_reason: false,
      status: "active",
      used_days: 0,
      pending_days: 0,
      available_days: null,
    },
  ],
};

function period(
  slot: number,
  over: Partial<CoveragePeriod> = {},
): CoveragePeriod {
  return {
    slot_id: slot,
    period_id: 1,
    period_name: "P1",
    period_number: 1,
    start_time: "09:00:00",
    end_time: "09:45:00",
    section_id: 41,
    section_name: "Grade 10-A",
    course_id: 5,
    course_name: "Physics",
    course_code: "PHY",
    room_number: "101",
    teacher_user_id: 103,
    teacher_name: "Chitra Iyer",
    absent_staff_id: 3,
    day_status: "on_leave",
    leave_request_id: 70,
    leave_session: "",
    coverage: null,
    ...over,
  };
}

function coverageDay(over: Partial<CoverageDay> = {}): CoverageDay {
  return {
    date: TODAY,
    items: [
      period(61),
      period(62, {
        period_id: 2,
        period_name: "P2",
        start_time: "09:50:00",
        end_time: "10:35:00",
        coverage: {
          id: 900,
          substitute_staff_id: 4,
          substitute_name: "Dev Menon",
          status: "assigned",
          note: "",
          updated_at: "2026-03-04T02:00:00Z",
        },
      }),
    ],
    uncovered: 1,
    covered: 1,
    truncated: false,
    can_assign: true,
    ...over,
  };
}

/* ── Harness ────────────────────────────────────────────────────── */

beforeAll(() => {
  // Radix measures and captures pointers, which jsdom does not do
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.releasePointerCapture ??= () => {};
  Element.prototype.scrollIntoView ??= () => {};
});

beforeEach(() => {
  Object.values(api).forEach((fn) => fn.mockReset());
  Object.values(toast).forEach((fn) => fn.mockReset());
  saveFile.mockReset();
  api.getStaffAttendanceSummary.mockImplementation(async () => {
    const p = auth.permissions;
    const browse =
      p.has(P.StaffAttendanceView) ||
      p.has(P.StaffAttendanceMark) ||
      p.has(P.StaffAttendanceManage);
    return summary({
      can_self: p.has(P.StaffAttendanceSelf),
      can_browse: browse,
      can_mark: p.has(P.StaffAttendanceMark) || p.has(P.StaffAttendanceManage),
      can_manage: p.has(P.StaffAttendanceManage),
      can_export: p.has(P.StaffAttendanceExport),
      register: browse ? COUNTS : null,
      pending_leave: browse ? 2 : null,
      uncovered_periods: browse ? 1 : null,
    });
  });
  api.getStaffSelf.mockResolvedValue(selfView());
  api.getMyCoverages.mockResolvedValue({
    has_staff_profile: true,
    items: [],
    next_cursor: null,
  });
  api.getStaffRegister.mockResolvedValue(registerPage());
  api.getLeaveBalances.mockResolvedValue(BALANCES);
  api.getMyLeave.mockResolvedValue(leavePage([]));
  api.getLeaveQueue.mockResolvedValue(leavePage([]));
  api.getLeaveTypes.mockResolvedValue({ items: TYPES });
  api.getStaffAttendancePolicy.mockResolvedValue(POLICY);
  api.getCoverageDay.mockResolvedValue(coverageDay());
});

afterEach(cleanup);

function renderCenter(
  perms: PermissionSet,
  props: { tab?: StaffAttendanceTab; date?: string; openLeaveId?: number } = {},
) {
  auth.permissions = perms;
  const onTabChange = vi.fn();
  const onDateChange = vi.fn();
  const onLinkHandled = vi.fn();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <StaffAttendanceCenter
        tab={props.tab}
        date={props.date}
        openLeaveId={props.openLeaveId}
        onTabChange={onTabChange}
        onDateChange={onDateChange}
        onLinkHandled={onLinkHandled}
      />
    </QueryClientProvider>,
  );
  return { onTabChange, onDateChange, onLinkHandled };
}

const tabNames = () =>
  screen.queryAllByRole("tab").map((t) => t.textContent?.trim());

async function choose(trigger: HTMLElement, option: string | RegExp) {
  const user = userEvent.setup();
  await user.click(trigger);
  await user.click(await screen.findByRole("option", { name: option }));
}

/* ── lib ────────────────────────────────────────────────────────── */

describe("staff attendance helpers", () => {
  it("knows its tabs, and nothing else", () => {
    for (const t of ["self", "register", "leaves", "coverages", "settings"])
      expect(isStaffAttendanceTab(t), t).toBe(true);
    for (const t of [
      "",
      "payroll",
      "Self",
      "__proto__",
      "constructor",
      1,
      null,
    ])
      expect(isStaffAttendanceTab(t), String(t)).toBe(false);
  });

  it("opens tabs by permission, never by role", () => {
    expect(tabsFor(grantsOf("teacher"))).toEqual(["self", "leaves"]);
    expect(tabsFor(grantsOf("exam_coordinator"))).toEqual(["self", "leaves"]);
    expect(tabsFor(grantsOf("staff"))).toEqual([
      "self",
      "register",
      "leaves",
      "coverages",
    ]);
    expect(tabsFor(grantsOf("admin"))).toEqual([
      "self",
      "register",
      "leaves",
      "coverages",
      "settings",
    ]);
    expect(tabsFor(grantsOf("student"))).toEqual([]);
    expect(tabsFor(grantsOf("parent"))).toEqual([]);
    // Managing without a staff profile of one's own
    expect(tabsFor(customRole(P.StaffAttendanceManage))).toEqual([
      "register",
      "leaves",
      "coverages",
      "settings",
    ]);
    expect(tabsFor(customRole(P.StaffAttendanceExport))).toEqual([]);
  });

  it("knows the device's today by its own clock and zone", () => {
    expect(localYmdNow(new Date(2026, 2, 4, 23, 59))).toBe("2026-03-04");
    expect(localYmdNow(new Date(2026, 2, 5, 0, 1))).toBe("2026-03-05");
    expect(localYmdNow(new Date(2026, 0, 1, 0, 0))).toBe("2026-01-01");
    expect(localYmdNow(new Date(2026, 11, 31, 12))).toBe("2026-12-31");
  });

  it("reads calendar days exactly, never shifted by a zone", () => {
    expect(isYmd("2026-03-04")).toBe(true);
    expect(isYmd("2028-02-29")).toBe(true);
    for (const bad of ["2026-02-29", "2026-13-01", "2026-3-4", "", 20260304])
      expect(isYmd(bad), String(bad)).toBe(false);
    expect(addDays("2026-02-28", 1)).toBe("2026-03-01");
    expect(addDays("2026-01-01", -1)).toBe("2025-12-31");
    expect(addDays("2026-03-29", 1)).toBe("2026-03-30");
    expect(shiftMonth("2026-01", -1)).toBe("2025-12");
    expect(shiftMonth("2026-12", 1)).toBe("2027-01");
  });

  it("words days and minutes", () => {
    expect(formatDays(1)).toBe("1 day");
    expect(formatDays(0.5)).toBe("0.5 day");
    expect(formatDays(2.5)).toBe("2.5 days");
    expect(formatDays(3)).toBe("3 days");
    expect(formatMinutes(null)).toBe("—");
    expect(formatMinutes(45)).toBe("45m");
    expect(formatMinutes(120)).toBe("2h");
    expect(formatMinutes(450)).toBe("7h 30m");
  });

  it("checks a leave application before the API does", () => {
    const form = {
      ...EMPTY_LEAVE_FORM,
      leave_type_id: "1",
      start_date: "2026-03-09",
      end_date: "2026-03-11",
    };
    expect(leaveFormError(EMPTY_LEAVE_FORM, TYPES)).toBe(
      "Choose a type of leave.",
    );
    expect(leaveFormError(form, TYPES)).toBe("Casual leave needs a reason.");
    expect(leaveFormError({ ...form, reason: "   " }, TYPES)).toBe(
      "Casual leave needs a reason.",
    );
    expect(leaveFormError({ ...form, reason: "Wedding" }, TYPES)).toBeNull();
    // A type that needs no reason takes none
    expect(leaveFormError({ ...form, leave_type_id: "2" }, TYPES)).toBeNull();
    expect(
      leaveFormError({ ...form, reason: "x", end_date: "2026-03-08" }, TYPES),
    ).toBe("The last day cannot be before the first.");
    expect(
      leaveFormError({ ...form, reason: "x", start_date: "2026-02-30" }, TYPES),
    ).toBe("Choose the first day of leave.");
    expect(
      leaveFormError(
        { ...form, reason: "x", is_half_day: true, half_day_session: "" },
        TYPES,
      ),
    ).toBe("Choose the morning or the afternoon.");
    expect(
      leaveFormError({ ...form, reason: "x".repeat(2001) }, TYPES),
    ).toMatch(/under 2000/);
    expect(leaveFormError({ ...form, leave_type_id: "99" }, TYPES)).toBe(
      "Choose a type of leave.",
    );
  });

  it("sends a leave application without a count of days", () => {
    const input = leaveInput({
      leave_type_id: "1",
      start_date: "2026-03-09",
      end_date: "2026-03-20",
      is_half_day: true,
      half_day_session: "afternoon",
      reason: "  Clinic  ",
    });
    expect(input).toEqual({
      leave_type_id: 1,
      start_date: "2026-03-09",
      end_date: "2026-03-09",
      is_half_day: true,
      half_day_session: "afternoon",
      reason: "Clinic",
    });
    expect(input).not.toHaveProperty("days_count");
    expect(
      leaveInput({
        ...EMPTY_LEAVE_FORM,
        leave_type_id: "2",
        start_date: "2026-03-09",
        end_date: "2026-03-10",
        half_day_session: "morning",
      }),
    ).toMatchObject({ end_date: "2026-03-10", half_day_session: "" });
  });

  it("checks a policy as the API does", () => {
    const ok = {
      work_days: [1, 2, 3, 4, 5],
      work_start_time: "08:30",
      late_grace_minutes: 15,
      half_day_minutes: 240,
      allow_self_checkin: false,
    };
    expect(policyError(ok)).toBeNull();
    expect(policyError({ ...ok, work_days: [] })).toMatch(/at least one/);
    expect(policyError({ ...ok, work_start_time: "8:30" })).toMatch(/HH:MM/);
    expect(policyError({ ...ok, work_start_time: "24:00" })).toMatch(/HH:MM/);
    expect(policyError({ ...ok, late_grace_minutes: 241 })).toMatch(/0 to 240/);
    expect(policyError({ ...ok, late_grace_minutes: -1 })).toMatch(/0 to 240/);
    expect(policyError({ ...ok, late_grace_minutes: NaN })).toMatch(/0 to 240/);
    expect(policyError({ ...ok, half_day_minutes: 29 })).toMatch(/30 to 720/);
    expect(policyError({ ...ok, half_day_minutes: 721 })).toMatch(/30 to 720/);
  });

  it("checks a leave type as the API does", () => {
    const form = { ...leaveTypeForm(), code: "study", name: "Study leave" };
    expect(leaveTypeError(form, true)).toBeNull();
    for (const code of ["", "s", "Study", "9study", "study-leave"])
      expect(leaveTypeError({ ...form, code }, true), code).toMatch(/code/);
    // The code is fixed once created: an edit does not check it
    expect(leaveTypeError({ ...form, code: "" }, false)).toBeNull();
    expect(leaveTypeError({ ...form, name: "  " }, true)).toMatch(/name/);
    for (const quota of ["", "-1", "365.5", "0.25", "abc"])
      expect(
        leaveTypeError({ ...form, annual_quota: quota }, true),
        quota,
      ).toMatch(/allowance/);
    expect(leaveTypeError({ ...form, annual_quota: "7.5" }, true)).toBeNull();
    expect(leaveTypeForm(TYPES[1])).toEqual({
      code: "short",
      name: "Short leave",
      annual_quota: "0",
      is_paid: true,
      requires_reason: false,
      status: "active",
    });
  });

  it("sends only the register changes that change something", () => {
    const drafts = new Map<number, RegisterDraft>([
      // Unchanged: left out
      [1, { status: "present", remarks: "" }],
      [2, { status: "absent", remarks: " Unwell " }],
      // Written by approved leave: kept only for a manager
      [3, { status: "present", remarks: "" }],
    ]);
    expect(registerEntries(ROWS, drafts, false)).toEqual([
      { staff_id: 2, status: "absent", remarks: "Unwell" },
    ]);
    expect(registerEntries(ROWS, drafts, true)).toEqual([
      { staff_id: 2, status: "absent", remarks: "Unwell" },
      { staff_id: 3, status: "present", remarks: "" },
    ]);
    // A checked-in day keeps its times when it has times...
    const late = new Map<number, RegisterDraft>([
      [1, { status: "late", remarks: "" }],
    ]);
    expect(registerEntries(ROWS, late, false)).toEqual([
      {
        staff_id: 1,
        status: "late",
        remarks: "",
        check_in_at: "2026-03-04T03:05:00Z",
      },
    ]);
    // ...and loses them when it has none
    const absent = new Map<number, RegisterDraft>([
      [1, { status: "absent", remarks: "" }],
    ]);
    expect(registerEntries(ROWS, absent, false)).toEqual([
      { staff_id: 1, status: "absent", remarks: "" },
    ]);
    expect(markable({ staff_status: "active" })).toBe(true);
    expect(markable({ staff_status: "on_leave" })).toBe(true);
    expect(markable({ staff_status: "resigned" })).toBe(false);
    expect(markable({ staff_status: "retired" })).toBe(false);
  });
});

/* ── The page ───────────────────────────────────────────────────── */

describe("StaffAttendanceCenter", () => {
  it("shows a teacher only their own attendance and leave", async () => {
    renderCenter(grantsOf("teacher"));
    expect(await screen.findByRole("heading", { level: 1 })).toHaveProperty(
      "textContent",
      "My Attendance & Leave",
    );
    expect(tabNames()).toEqual(["My attendance", "Leave"]);
    expect(screen.queryByRole("button", { name: /Export CSV/ })).toBeNull();
    expect((await screen.findByTestId("figure-duties")).textContent).toContain(
      "2",
    );
    await waitFor(() => expect(api.getStaffSelf).toHaveBeenCalled());
    expect(api.getStaffRegister).not.toHaveBeenCalled();
    expect(api.getLeaveQueue).not.toHaveBeenCalled();
    expect(api.getStaffAttendancePolicy).not.toHaveBeenCalled();
  });

  it("gives staff the register, cover and export, and no policy", async () => {
    renderCenter(grantsOf("staff"));
    expect((await screen.findByRole("heading", { level: 1 })).textContent).toBe(
      "Staff Register & Cover",
    );
    expect(tabNames()).toEqual([
      "My attendance",
      "Daily register",
      "Leave",
      "Substitute cover",
    ]);
    expect(screen.getByRole("button", { name: /Export CSV/ })).toBeTruthy();
    expect(
      (await screen.findByTestId("figure-unmarked")).textContent,
    ).toContain("1 period to cover");
  });

  it("gives an administrator every tab", async () => {
    renderCenter(grantsOf("admin"));
    expect((await screen.findByRole("heading", { level: 1 })).textContent).toBe(
      "Staff Attendance & Leave",
    );
    expect(tabNames()).toEqual([
      "My attendance",
      "Daily register",
      "Leave",
      "Substitute cover",
      "Policy & leave types",
    ]);
  });

  it("offers an export-only role its reports and nothing else", async () => {
    renderCenter(customRole(P.StaffAttendanceExport));
    expect(
      await screen.findByText(/Your access covers reports only/),
    ).toBeTruthy();
    expect(tabNames()).toEqual([]);
    expect(screen.getByRole("button", { name: /Export CSV/ })).toBeTruthy();
    expect(api.getStaffSelf).not.toHaveBeenCalled();
    expect(api.getStaffRegister).not.toHaveBeenCalled();
  });

  it("falls back to the first tab for one the account lacks", async () => {
    renderCenter(grantsOf("teacher"), { tab: "settings" });
    await waitFor(() => expect(api.getStaffSelf).toHaveBeenCalled());
    expect(api.getStaffAttendancePolicy).not.toHaveBeenCalled();
    expect(
      screen
        .getByRole("tab", { name: "My attendance" })
        .getAttribute("aria-selected"),
    ).toBe("true");
  });

  it("switches tabs through the URL", async () => {
    const { onTabChange } = renderCenter(grantsOf("staff"));
    const user = userEvent.setup();
    await user.click(await screen.findByRole("tab", { name: "Leave" }));
    expect(onTabChange).toHaveBeenCalledWith("leaves");
  });

  it("opens a linked leave request, then clears the link", async () => {
    api.getLeave.mockResolvedValue(
      leave(42, { status: "approved", reviewer_name: "Head Teacher" }),
    );
    const { onLinkHandled } = renderCenter(grantsOf("teacher"), {
      openLeaveId: 42,
    });
    const detail = await screen.findByTestId("leave-detail");
    expect(api.getLeave).toHaveBeenCalledWith(42);
    expect(onLinkHandled).toHaveBeenCalledTimes(1);
    expect(detail.textContent).toContain("Approved");
    expect(detail.textContent).toContain("3 days");
    expect(detail.textContent).toContain("Head Teacher");
  });

  it("says so when a linked request is not the account's to see", async () => {
    api.getLeave.mockRejectedValue(
      new Error('API Error 404: {"error":"leave request not found"}'),
    );
    renderCenter(grantsOf("teacher"), { openLeaveId: 99 });
    expect(
      await screen.findByText(/does not exist or is not yours to see/),
    ).toBeTruthy();
  });
});

describe("own attendance", () => {
  it("checks in, and says what the API said", async () => {
    api.staffCheckIn.mockResolvedValue({
      record: selfView().days[0],
      late: true,
      marked_half_day: false,
      message: "Checked in at 09:05 — late.",
    });
    renderCenter(grantsOf("teacher"), { tab: "self" });
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /Check in/ }));
    await waitFor(() => expect(api.staffCheckIn).toHaveBeenCalledTimes(1));
    expect(toast.success).toHaveBeenCalledWith("Checked in at 09:05 — late.");
    expect(
      (screen.getByRole("button", { name: /Check out/ }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });

  it("says why checking in is not offered", async () => {
    api.getStaffSelf.mockResolvedValue(
      selfView({
        can_check_in: false,
        check_in_blocked: "You are on leave today.",
      }),
    );
    renderCenter(grantsOf("teacher"), { tab: "self" });
    expect(await screen.findByText("You are on leave today.")).toBeTruthy();
    expect(
      (screen.getByRole("button", { name: /Check in/ }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });

  it("offers no check-in where the policy turns it off", async () => {
    api.getStaffSelf.mockResolvedValue(
      selfView({
        policy: { ...POLICY, allow_self_checkin: false },
        can_check_in: false,
      }),
    );
    renderCenter(grantsOf("teacher"), { tab: "self" });
    expect(await screen.findByText(/self check-in is turned off/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Check in/ })).toBeNull();
  });

  it("shows the month, and moves back but not past this month", async () => {
    renderCenter(grantsOf("teacher"), { tab: "self" });
    expect((await screen.findByTestId("month-present")).textContent).toContain(
      "2",
    );
    expect(screen.getByTestId("month-worked").textContent).toContain("7h 30m");
    expect(
      (screen.getByRole("button", { name: "Next month" }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Previous month" }));
    await waitFor(() =>
      expect(api.getStaffSelf).toHaveBeenLastCalledWith("2026-02"),
    );
  });

  it("says when the account has no staff profile", async () => {
    api.getStaffSelf.mockResolvedValue(
      selfView({ has_staff_profile: false, staff: null, days: [] }),
    );
    renderCenter(customRole(P.StaffAttendanceSelf), { tab: "self" });
    expect(await screen.findByText("No staff profile")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Check in/ })).toBeNull();
  });
});

describe("an open shift", () => {
  const open = {
    ...selfView().days[0],
    id: 502,
    date: "2026-03-03",
    status: "present" as const,
    check_in_at: "2026-03-03T14:30:00Z",
    check_out_at: null,
    work_minutes: null,
  };

  it("closes yesterday's open shift before a new check-in", async () => {
    api.getStaffSelf.mockResolvedValue(
      selfView({
        today_record: null,
        open_check_in: open,
        can_check_in: false,
        can_check_out: true,
        check_in_blocked: "Check out from yesterday before checking in today.",
      }),
    );
    api.staffCheckOut.mockResolvedValue({
      record: {
        ...open,
        check_out_at: "2026-03-04T00:30:00Z",
        work_minutes: 600,
      },
      late: false,
      marked_half_day: false,
      message: "Checked out after 10h 0m.",
    });
    renderCenter(grantsOf("teacher"), { tab: "self" });
    const line = await screen.findByTestId("open-shift");
    expect(line.textContent).toBe(
      `Open shift from ${formatYmd("2026-03-03")} · In ${formatInstant("2026-03-03T14:30:00Z")}`,
    );
    expect(
      screen.getByText("Check out from yesterday before checking in today."),
    ).toBeTruthy();
    const checkIn = screen.getByRole("button", {
      name: /Check in/,
    }) as HTMLButtonElement;
    const checkOut = screen.getByRole("button", {
      name: /Check out/,
    }) as HTMLButtonElement;
    expect(checkIn.disabled).toBe(true);
    expect(checkOut.disabled).toBe(false);
    await userEvent.setup().click(checkOut);
    await waitFor(() => expect(api.staffCheckOut).toHaveBeenCalledTimes(1));
    expect(api.staffCheckIn).not.toHaveBeenCalled();
    expect(toast.success).toHaveBeenCalledWith("Checked out after 10h 0m.");
  });

  it("says nothing of an open shift for today's own check-in", async () => {
    const today = { ...open, date: TODAY, check_in_at: "2026-03-04T03:00:00Z" };
    api.getStaffSelf.mockResolvedValue(
      selfView({
        today_record: today,
        open_check_in: today,
        can_check_in: false,
        can_check_out: true,
        check_in_blocked: "You have already checked in today.",
      }),
    );
    renderCenter(grantsOf("teacher"), { tab: "self" });
    const checkOut = (await screen.findByRole("button", {
      name: /Check out/,
    })) as HTMLButtonElement;
    expect(checkOut.disabled).toBe(false);
    expect(screen.queryByTestId("open-shift")).toBeNull();
    expect(screen.queryByText("You have already checked in today.")).toBeNull();
  });

  it("offers no check-out for an open shift the API does not", async () => {
    api.getStaffSelf.mockResolvedValue(
      selfView({
        open_check_in: open,
        can_check_in: false,
        can_check_out: false,
        check_in_blocked: "Self check-in is turned off for this institution.",
      }),
    );
    renderCenter(grantsOf("teacher"), { tab: "self" });
    expect(
      await screen.findByText(
        "Self check-in is turned off for this institution.",
      ),
    ).toBeTruthy();
    expect(screen.queryByTestId("open-shift")).toBeNull();
    expect(
      (screen.getByRole("button", { name: /Check out/ }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });

  it("says on the summary that yesterday's shift is still open", async () => {
    api.getStaffAttendanceSummary.mockResolvedValue(
      summary({
        self: {
          today_status: "",
          checked_in: true,
          checked_out: false,
          open_check_in_date: "2026-03-03",
          pending_leave: 0,
          upcoming_duties: 0,
        },
      }),
    );
    renderCenter(grantsOf("teacher"), { tab: "self" });
    expect((await screen.findByTestId("figure-today")).textContent).toContain(
      `Checked in ${formatYmd("2026-03-03")}, not out yet`,
    );
  });
});

describe("the daily register", () => {
  it("lists every member of staff, marked or not, for the day", async () => {
    renderCenter(grantsOf("staff"), { tab: "register" });
    expect(await screen.findByTestId("register-row-2")).toBeTruthy();
    expect(api.getStaffRegister).toHaveBeenCalledWith(
      expect.objectContaining({ date: TODAY, limit: 50 }),
    );
    expect(api.getStaffRegister.mock.calls[0][0]).not.toHaveProperty(
      "institution_id",
    );
    expect(screen.getByTestId("register-counts").textContent).toContain(
      "2 unmarked",
    );
  });

  it("saves a marker's changes together, and only those", async () => {
    api.saveStaffRegister.mockResolvedValue({
      date: TODAY,
      saved: 1,
      counts: { absent: 1 },
    });
    renderCenter(grantsOf("staff"), { tab: "register" });
    await choose(
      await screen.findByRole("combobox", { name: "Status for Bina Das" }),
      "Absent",
    );
    fireEvent.change(screen.getByLabelText("Remarks for Bina Das"), {
      target: { value: "Unwell" },
    });
    const save = screen.getByRole("button", { name: /Save \(1\)/ });
    const user = userEvent.setup();
    await user.click(save);
    await waitFor(() =>
      expect(api.saveStaffRegister).toHaveBeenCalledWith(TODAY, [
        { staff_id: 2, status: "absent", remarks: "Unwell" },
      ]),
    );
    expect(toast.success).toHaveBeenCalledWith(
      expect.stringContaining("Saved 1 entry"),
    );
  });

  it("marks the unmarked present in one go, leaving leave and leavers", async () => {
    api.getStaffRegister.mockResolvedValue(
      registerPage({
        items: [...ROWS, row(5, "Esha Kapoor", { staff_status: "resigned" })],
      }),
    );
    api.saveStaffRegister.mockResolvedValue({
      date: TODAY,
      saved: 2,
      counts: { present: 2 },
    });
    renderCenter(grantsOf("staff"), { tab: "register" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: /Mark unmarked present/ }),
    );
    await user.click(screen.getByRole("button", { name: /Save \(2\)/ }));
    await waitFor(() =>
      expect(api.saveStaffRegister).toHaveBeenCalledWith(TODAY, [
        { staff_id: 2, status: "present", remarks: "" },
        { staff_id: 4, status: "present", remarks: "" },
      ]),
    );
  });

  it("keeps the changes a failed batch held, once earlier batches saved", async () => {
    // 250 unmarked: two batches, of 200 and 50
    const many = Array.from({ length: 250 }, (_, i) =>
      row(1000 + i, `Staff ${1000 + i}`),
    );
    api.getStaffRegister.mockResolvedValue(registerPage({ items: many }));
    api.saveStaffRegister
      .mockResolvedValueOnce({ date: TODAY, saved: 200, counts: {} })
      .mockRejectedValueOnce(
        new Error('API Error 409: {"error":"the register changed"}'),
      )
      .mockResolvedValueOnce({ date: TODAY, saved: 50, counts: {} });
    renderCenter(grantsOf("staff"), { tab: "register" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: /Mark unmarked present/ }),
    );
    expect(toast.info).not.toHaveBeenCalled();
    const loads = api.getStaffRegister.mock.calls.length;
    await user.click(screen.getByRole("button", { name: /Save \(250\)/ }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        `Saved 200 entries for ${formatYmd(TODAY)}, but the rest were not saved: the register changed`,
      ),
    );
    expect(toast.success).not.toHaveBeenCalled();
    const [first, second] = api.saveStaffRegister.mock.calls;
    expect(first[1].map((e: { staff_id: number }) => e.staff_id)).toEqual(
      many.slice(0, 200).map((r) => r.staff_id),
    );
    expect(second[1]).toHaveLength(50);
    // The saved 200 are no longer changes; the register reloads
    expect(
      await screen.findByRole("button", { name: /Save \(50\)/ }),
    ).toBeTruthy();
    await waitFor(() =>
      expect(api.getStaffRegister.mock.calls.length).toBeGreaterThan(loads),
    );
    // Saving again sends only what was not saved
    await user.click(screen.getByRole("button", { name: /Save \(50\)/ }));
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith(
        `Saved 50 entries for ${formatYmd(TODAY)}.`,
      ),
    );
    expect(api.saveStaffRegister).toHaveBeenCalledTimes(3);
    expect(
      api.saveStaffRegister.mock.calls[2][1].map(
        (e: { staff_id: number }) => e.staff_id,
      ),
    ).toEqual(many.slice(200).map((r) => r.staff_id));
  }, 30_000);

  it("drops every change when the first batch fails", async () => {
    api.saveStaffRegister.mockRejectedValue(
      new Error('API Error 400: {"error":"remarks are too long"}'),
    );
    renderCenter(grantsOf("staff"), { tab: "register" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: /Mark unmarked present/ }),
    );
    await user.click(screen.getByRole("button", { name: /Save \(2\)/ }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("remarks are too long"),
    );
    // Nothing was saved: every change is kept to try again
    expect(screen.getByRole("button", { name: /Save \(2\)/ })).toBeTruthy();
  });

  it("says only the loaded staff were marked while there are more", async () => {
    api.getStaffRegister.mockResolvedValue(
      registerPage({ next_cursor: "page-2" }),
    );
    renderCenter(grantsOf("staff"), { tab: "register" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: /Mark unmarked present/ }),
    );
    expect(toast.info).toHaveBeenCalledWith(
      "Marked 2 loaded members of staff present. More staff are not loaded yet: choose Load more staff to mark them too.",
    );
    expect(screen.getByRole("button", { name: /Save \(2\)/ })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Load more staff" }),
    ).toBeTruthy();
    // Marked already: a second go marks none
    await user.click(
      screen.getByRole("button", { name: /Mark unmarked present/ }),
    );
    expect(toast.info).toHaveBeenLastCalledWith(
      "Marked 0 loaded members of staff present. More staff are not loaded yet: choose Load more staff to mark them too.",
    );
  });

  it("locks a day approved leave wrote, unless the account manages leave", async () => {
    renderCenter(grantsOf("staff"), { tab: "register" });
    const locked = await screen.findByTestId("register-row-3");
    expect(within(locked).queryByRole("combobox")).toBeNull();
    expect(locked.textContent).toContain("Approved leave");
    cleanup();

    api.getStaffRegister.mockResolvedValue(
      registerPage({ can_override: true }),
    );
    renderCenter(grantsOf("admin"), { tab: "register" });
    const open = await screen.findByTestId("register-row-3");
    expect(
      within(open).getByRole("combobox", { name: "Status for Chitra Iyer" }),
    ).toBeTruthy();
  });

  it("is read only for an account that views it", async () => {
    api.getStaffRegister.mockResolvedValue(
      registerPage({ can_mark: false, can_override: false }),
    );
    renderCenter(customRole(P.StaffAttendanceView), { tab: "register" });
    expect(await screen.findByTestId("register-row-2")).toBeTruthy();
    expect(screen.queryAllByRole("combobox", { name: /^Status for/ })).toEqual(
      [],
    );
    expect(screen.queryByRole("button", { name: /Save/ })).toBeNull();
    expect(
      screen.queryByRole("button", { name: /Mark unmarked present/ }),
    ).toBeNull();
  });

  it("says what the API refused", async () => {
    api.saveStaffRegister.mockRejectedValue(
      new Error(
        'API Error 403: {"error":"overriding approved leave needs staff_attendance.manage"}',
      ),
    );
    renderCenter(grantsOf("staff"), { tab: "register" });
    await choose(
      await screen.findByRole("combobox", { name: "Status for Dev Menon" }),
      "Present",
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /Save \(1\)/ }));
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "overriding approved leave needs staff_attendance.manage",
      ),
    );
  });

  it("moves between days through the URL, not past today", async () => {
    const { onDateChange } = renderCenter(grantsOf("staff"), {
      tab: "register",
    });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: "Previous day" }),
    );
    expect(onDateChange).toHaveBeenCalledWith("2026-03-03");
    expect(
      (screen.getByRole("button", { name: "Next day" }) as HTMLButtonElement)
        .disabled,
    ).toBe(true);
  });
});

describe("leave", () => {
  it("applies with a reason where the type needs one, and never a day count", async () => {
    api.applyLeave.mockResolvedValue(
      leave(80, { is_own: true, leave_type_name: "Casual leave" }),
    );
    renderCenter(grantsOf("teacher"), { tab: "leaves" });
    expect((await screen.findByTestId("balance-casual")).textContent).toContain(
      "8.5 days",
    );
    expect(screen.getByTestId("balance-short").textContent).toContain(
      "No limit",
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /Apply for leave/ }));
    const dialog = await screen.findByRole("dialog");
    await choose(
      within(dialog).getByRole("combobox", { name: "Type of leave" }),
      "Casual leave",
    );
    // An archived type is not offered
    expect(screen.queryByRole("option", { name: "Old leave" })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("First day"), {
      target: { value: "2026-03-09" },
    });
    fireEvent.change(within(dialog).getByLabelText("Last day"), {
      target: { value: "2026-03-11" },
    });
    await user.click(within(dialog).getByRole("button", { name: "Apply" }));
    expect((await within(dialog).findByRole("alert")).textContent).toBe(
      "Casual leave needs a reason.",
    );
    expect(api.applyLeave).not.toHaveBeenCalled();

    fireEvent.change(within(dialog).getByLabelText(/Reason/), {
      target: { value: "Family wedding" },
    });
    await user.click(within(dialog).getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(api.applyLeave).toHaveBeenCalledWith({
        leave_type_id: 1,
        start_date: "2026-03-09",
        end_date: "2026-03-11",
        is_half_day: false,
        half_day_session: "",
        reason: "Family wedding",
      }),
    );
    expect(toast.success).toHaveBeenCalledWith(
      "Leave requested: 3 days of Casual leave.",
    );
  });

  it("lets a manager decide a request, with a note", async () => {
    api.getLeaveQueue.mockResolvedValue(
      leavePage([leave(7, { can_decide: true, can_cancel: true })]),
    );
    api.approveLeave.mockResolvedValue(leave(7, { status: "approved" }));
    renderCenter(grantsOf("admin"), { tab: "leaves" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("radio", { name: "Staff requests" }),
    );
    const item = await screen.findByTestId("leave-7");
    expect(api.getLeaveQueue).toHaveBeenCalledWith(
      expect.objectContaining({ status: "pending" }),
    );
    await user.click(within(item).getByRole("button", { name: /Approve/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Note/), {
      target: { value: "  Enjoy  " },
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Approve leave" }),
    );
    await waitFor(() =>
      expect(api.approveLeave).toHaveBeenCalledWith(7, "Enjoy"),
    );
    expect(api.rejectLeave).not.toHaveBeenCalled();
    expect(toast.success).toHaveBeenCalledWith("Approved Bina Das's leave.");
  });

  it("offers only what the API allows on each request", async () => {
    api.getLeaveQueue.mockResolvedValue(
      leavePage([
        leave(8, { can_decide: false, can_cancel: false }),
        leave(9, { status: "approved", can_decide: false, can_cancel: true }),
      ]),
    );
    renderCenter(customRole(P.StaffAttendanceView), { tab: "leaves" });
    const viewOnly = await screen.findByTestId("leave-8");
    expect(
      within(viewOnly).queryByRole("button", { name: /Approve/ }),
    ).toBeNull();
    expect(
      within(viewOnly).queryByRole("button", { name: /Reject/ }),
    ).toBeNull();
    expect(
      within(viewOnly).queryByRole("button", { name: /Cancel leave/ }),
    ).toBeNull();
    const cancellable = screen.getByTestId("leave-9");
    expect(
      within(cancellable).queryByRole("button", { name: /Approve/ }),
    ).toBeNull();
    expect(
      within(cancellable).getByRole("button", { name: /Cancel leave/ }),
    ).toBeTruthy();
  });

  it("cancels one's own leave after confirming", async () => {
    api.getMyLeave.mockResolvedValue(
      leavePage([leave(11, { is_own: true, can_cancel: true })]),
    );
    api.cancelLeave.mockResolvedValue(leave(11, { status: "cancelled" }));
    renderCenter(grantsOf("teacher"), { tab: "leaves" });
    const user = userEvent.setup();
    const item = await screen.findByTestId("leave-11");
    await user.click(
      within(item).getByRole("button", { name: /Cancel leave/ }),
    );
    const confirm = await screen.findByRole("alertdialog");
    expect(api.cancelLeave).not.toHaveBeenCalled();
    await user.click(
      within(confirm).getByRole("button", { name: "Cancel leave" }),
    );
    await waitFor(() => expect(api.cancelLeave).toHaveBeenCalledWith(11));
    expect(toast.success).toHaveBeenCalledWith("Leave cancelled.");
  });
});

describe("leave filters", () => {
  it("filters one's own requests by status", async () => {
    api.getMyLeave.mockImplementation(async (p: { status?: string }) =>
      p.status === "approved"
        ? leavePage([leave(21, { is_own: true, status: "approved" })])
        : p.status === undefined
          ? leavePage([
              leave(20, { is_own: true }),
              leave(21, { is_own: true, status: "approved" }),
            ])
          : leavePage([]),
    );
    renderCenter(grantsOf("teacher"), { tab: "leaves" });
    const group = await screen.findByRole("radiogroup", {
      name: "My request status",
    });
    expect(
      within(group)
        .getAllByRole("radio")
        .map((r) => r.textContent),
    ).toEqual(["All", "Pending", "Approved", "Rejected", "Cancelled"]);
    expect(
      within(group)
        .getByRole("radio", { name: "All" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    expect(await screen.findByTestId("leave-20")).toBeTruthy();
    expect(api.getMyLeave).toHaveBeenLastCalledWith({
      status: undefined,
      cursor: undefined,
      limit: 25,
    });
    const user = userEvent.setup();
    await user.click(within(group).getByRole("radio", { name: "Approved" }));
    await waitFor(() =>
      expect(api.getMyLeave).toHaveBeenLastCalledWith({
        status: "approved",
        cursor: undefined,
        limit: 25,
      }),
    );
    await waitFor(() => expect(screen.queryByTestId("leave-20")).toBeNull());
    expect(screen.getByTestId("leave-21")).toBeTruthy();
    await user.click(within(group).getByRole("radio", { name: "Rejected" }));
    expect(
      await screen.findByText("You have no rejected requests."),
    ).toBeTruthy();
    expect(api.getMyLeave).toHaveBeenLastCalledWith(
      expect.objectContaining({ status: "rejected" }),
    );
    for (const call of api.getMyLeave.mock.calls)
      expect(call[0]).not.toHaveProperty("institution_id");
  });

  it("narrows the staff requests to leave over chosen days", async () => {
    renderCenter(customRole(P.StaffAttendanceView), { tab: "leaves" });
    const from = (await screen.findByLabelText(
      "Leave from",
    )) as HTMLInputElement;
    const to = screen.getByLabelText("Leave to") as HTMLInputElement;
    await waitFor(() =>
      expect(api.getLeaveQueue).toHaveBeenLastCalledWith(
        expect.objectContaining({
          status: "pending",
          from: undefined,
          to: undefined,
        }),
      ),
    );
    fireEvent.change(from, { target: { value: "2026-03-09" } });
    await waitFor(() =>
      expect(api.getLeaveQueue).toHaveBeenLastCalledWith(
        expect.objectContaining({
          status: "pending",
          from: "2026-03-09",
          to: undefined,
        }),
      ),
    );
    // A last day before the first is refused here, and never sent
    fireEvent.change(to, { target: { value: "2026-03-01" } });
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The last day cannot be before the first.",
    );
    fireEvent.change(to, { target: { value: "2026-03-13" } });
    await waitFor(() =>
      expect(api.getLeaveQueue).toHaveBeenLastCalledWith(
        expect.objectContaining({ from: "2026-03-09", to: "2026-03-13" }),
      ),
    );
    expect(screen.queryByRole("alert")).toBeNull();
    expect(
      api.getLeaveQueue.mock.calls.some(
        (call) => (call[0] as { to?: string }).to === "2026-03-01",
      ),
    ).toBe(false);
    // With the status too
    const user = userEvent.setup();
    await user.click(screen.getByRole("radio", { name: "Approved" }));
    await waitFor(() =>
      expect(api.getLeaveQueue).toHaveBeenLastCalledWith(
        expect.objectContaining({
          status: "approved",
          from: "2026-03-09",
          to: "2026-03-13",
        }),
      ),
    );
    await user.click(screen.getByRole("button", { name: "Any dates" }));
    expect(from.value).toBe("");
    expect(to.value).toBe("");
    await waitFor(() =>
      expect(api.getLeaveQueue).toHaveBeenLastCalledWith(
        expect.objectContaining({
          status: "approved",
          from: undefined,
          to: undefined,
        }),
      ),
    );
  });
});

describe("substitute cover", () => {
  it("assigns a free colleague to an uncovered period", async () => {
    api.getSubstituteCandidates.mockResolvedValue({
      items: [
        {
          staff_id: 2,
          user_id: 102,
          full_name: "Bina Das",
          employee_id: "E2",
          designation: "Teacher",
          department_name: "Science",
          match: "subject",
          month_duties: 1,
          periods_that_day: 3,
        },
      ],
    });
    api.assignSubstitute.mockResolvedValue({
      id: 901,
      coverage_date: TODAY,
      status: "assigned",
      substitute_name: "Bina Das",
    });
    renderCenter(grantsOf("staff"), { tab: "coverages" });
    expect((await screen.findByTestId("cover-counts")).textContent).toContain(
      "1 to cover · 1 covered",
    );
    const user = userEvent.setup();
    const p1 = screen.getByTestId("period-61");
    await user.click(within(p1).getByRole("button", { name: /Assign/ }));
    const dialog = await screen.findByRole("dialog");
    expect(api.getSubstituteCandidates).toHaveBeenCalledWith(TODAY, 61);
    const assign = within(dialog).getByRole("button", { name: "Assign" });
    expect((assign as HTMLButtonElement).disabled).toBe(true);
    await user.click(
      await within(dialog).findByRole("radio", { name: /Bina Das/ }),
    );
    expect(
      within(dialog).getByText(/Teaches this subject/).textContent,
    ).toContain("3 periods that day");
    await user.click(assign);
    await waitFor(() =>
      expect(api.assignSubstitute).toHaveBeenCalledWith({
        coverage_date: TODAY,
        timetable_slot_id: 61,
        substitute_staff_id: 2,
        note: "",
      }),
    );
  });

  it("closes a cover once taught", async () => {
    api.setCoverageStatus.mockResolvedValue({ id: 900, status: "completed" });
    renderCenter(grantsOf("staff"), { tab: "coverages" });
    const p2 = await screen.findByTestId("period-62");
    expect(p2.textContent).toContain("Dev Menon");
    const user = userEvent.setup();
    await user.click(within(p2).getByRole("button", { name: "Taught" }));
    await waitFor(() =>
      expect(api.setCoverageStatus).toHaveBeenCalledWith(900, "completed"),
    );
  });

  it("is read only without marking", async () => {
    api.getCoverageDay.mockResolvedValue(coverageDay({ can_assign: false }));
    renderCenter(customRole(P.StaffAttendanceView), { tab: "coverages" });
    const p1 = await screen.findByTestId("period-61");
    expect(p1.textContent).toContain("Not covered");
    expect(screen.queryByRole("button", { name: /Assign/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Taught" })).toBeNull();
  });
});

describe("policy and leave types", () => {
  it("refuses a week without working days, and saves a valid policy", async () => {
    api.updateStaffAttendancePolicy.mockResolvedValue({
      ...POLICY,
      work_days: [1, 2, 3, 4, 5, 6],
    });
    renderCenter(grantsOf("admin"), { tab: "settings" });
    const user = userEvent.setup();
    const policy = await screen.findByRole("region", {
      name: "Attendance policy",
    });
    // The policy as loaded: Monday to Friday on, the weekend off
    expect(
      (await within(policy).findByRole("button", { name: "Mon" })).getAttribute(
        "aria-pressed",
      ),
    ).toBe("true");
    expect(
      within(policy)
        .getByRole("button", { name: "Sat" })
        .getAttribute("aria-pressed"),
    ).toBe("false");
    for (const d of ["Mon", "Tue", "Wed", "Thu", "Fri"])
      await user.click(within(policy).getByRole("button", { name: d }));
    await user.click(
      within(policy).getByRole("button", { name: /Save policy/ }),
    );
    expect((await within(policy).findByRole("alert")).textContent).toBe(
      "Choose at least one working day.",
    );
    expect(api.updateStaffAttendancePolicy).not.toHaveBeenCalled();

    for (const d of ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat"])
      await user.click(within(policy).getByRole("button", { name: d }));
    await user.click(
      within(policy).getByRole("button", { name: /Save policy/ }),
    );
    await waitFor(() =>
      expect(api.updateStaffAttendancePolicy).toHaveBeenCalledWith({
        work_days: [1, 2, 3, 4, 5, 6],
        work_start_time: "08:30",
        late_grace_minutes: 15,
        half_day_minutes: 240,
        allow_self_checkin: true,
      }),
    );
  });

  it("creates a leave type with a valid code", async () => {
    api.createLeaveType.mockResolvedValue(type(4, "study", "Study leave"));
    renderCenter(grantsOf("admin"), { tab: "settings" });
    expect(await screen.findByTestId("leave-type-old")).toBeTruthy();
    expect(api.getLeaveTypes).toHaveBeenCalledWith(true);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /New leave type/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("Code"), {
      target: { value: "9x" },
    });
    fireEvent.change(within(dialog).getByLabelText("Name"), {
      target: { value: "Study leave" },
    });
    fireEvent.change(within(dialog).getByLabelText(/Allowance/), {
      target: { value: "5.5" },
    });
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    expect((await within(dialog).findByRole("alert")).textContent).toMatch(
      /code/,
    );
    expect(api.createLeaveType).not.toHaveBeenCalled();
    fireEvent.change(within(dialog).getByLabelText("Code"), {
      target: { value: "Study" },
    });
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.createLeaveType).toHaveBeenCalledWith({
        code: "study",
        name: "Study leave",
        annual_quota: 5.5,
        is_paid: true,
        requires_reason: true,
      }),
    );
  });

  it("archives a leave type rather than deleting it", async () => {
    api.updateLeaveType.mockResolvedValue(
      type(1, "casual", "Casual leave", { status: "archived" }),
    );
    renderCenter(grantsOf("admin"), { tab: "settings" });
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: "Edit Casual leave" }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByLabelText("Code")).toBeNull();
    await choose(
      within(dialog).getByRole("combobox", { name: "Status" }),
      /Archived/,
    );
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.updateLeaveType).toHaveBeenCalledWith(1, {
        name: "Casual leave",
        annual_quota: 12,
        is_paid: true,
        requires_reason: true,
        status: "archived",
      }),
    );
  });
});

describe("export", () => {
  it("downloads this month to today by default", async () => {
    const blob = new Blob(["a,b\n"], { type: "text/csv" });
    api.exportStaffAttendanceCSV.mockResolvedValue({
      blob,
      filename: "staff-attendance-summary-2026-03-01-to-2026-03-04.csv",
      count: 3,
      truncated: false,
    });
    renderCenter(grantsOf("staff"));
    const user = userEvent.setup();
    await waitFor(() =>
      expect(api.getStaffAttendanceSummary).toHaveBeenCalled(),
    );
    await screen.findByTestId("figure-present");
    await user.click(screen.getByRole("button", { name: /Export CSV/ }));
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: /Download/ }));
    await waitFor(() =>
      expect(api.exportStaffAttendanceCSV).toHaveBeenCalledWith({
        kind: "summary",
        from: "2026-03-01",
        to: TODAY,
      }),
    );
    expect(saveFile).toHaveBeenCalledWith(
      blob,
      "staff-attendance-summary-2026-03-01-to-2026-03-04.csv",
    );
    expect(toast.success).toHaveBeenCalledWith("Downloaded 3 rows.");
  });

  it("says when a report was cut, and refuses a window past 93 days", async () => {
    api.exportStaffAttendanceCSV.mockResolvedValue({
      blob: new Blob([""]),
      filename: "x.csv",
      count: 5000,
      truncated: true,
    });
    renderCenter(grantsOf("staff"));
    await screen.findByTestId("figure-present");
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /Export CSV/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("From"), {
      target: { value: "2025-12-01" },
    });
    expect(within(dialog).getByRole("alert").textContent).toBe(
      "A report covers at most 93 days.",
    );
    expect(
      (
        within(dialog).getByRole("button", {
          name: /Download/,
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(true);
    fireEvent.change(within(dialog).getByLabelText("From"), {
      target: { value: "2025-12-02" },
    });
    expect(within(dialog).queryByRole("alert")).toBeNull();
    await user.click(within(dialog).getByRole("button", { name: /Download/ }));
    await waitFor(() =>
      expect(toast.info).toHaveBeenCalledWith(
        "Downloaded the first 5000 rows: narrow the dates for the rest.",
      ),
    );
  });
});

describe("export before today is known", () => {
  // 10:00 on Wednesday 4 March by this device's clock
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date(2026, 2, 4, 10, 0));
  });
  afterEach(() => vi.useRealTimers());

  function pendingSummary() {
    let resolve!: (s: StaffAttendanceSummary) => void;
    api.getStaffAttendanceSummary.mockImplementation(
      () =>
        new Promise<StaffAttendanceSummary>((r) => {
          resolve = r;
        }),
    );
    return (s: StaffAttendanceSummary) => act(async () => resolve(s));
  }

  it("starts on the device's month, then follows the API's today", async () => {
    const arrive = pendingSummary();
    renderCenter(grantsOf("staff"));
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /Export CSV/ }));
    const dialog = await screen.findByRole("dialog");
    const from = within(dialog).getByLabelText("From") as HTMLInputElement;
    const to = within(dialog).getByLabelText("To") as HTMLInputElement;
    expect([from.value, to.value, from.max, to.max]).toEqual([
      "2026-03-01",
      "2026-03-04",
      "2026-03-04",
      "2026-03-04",
    ]);
    expect(within(dialog).queryByRole("alert")).toBeNull();
    expect(
      (
        within(dialog).getByRole("button", {
          name: /Download/,
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(false);
    // The API's today is a day on (past midnight where it counts)
    await arrive(summary({ today: "2026-03-05", can_export: true }));
    await waitFor(() => expect(to.value).toBe("2026-03-05"));
    expect([from.value, from.max, to.max]).toEqual([
      "2026-03-01",
      "2026-03-05",
      "2026-03-05",
    ]);
  });

  it("keeps the days the user chose when the API's today arrives", async () => {
    api.exportStaffAttendanceCSV.mockResolvedValue({
      blob: new Blob([""]),
      filename: "x.csv",
      count: 1,
      truncated: false,
    });
    const arrive = pendingSummary();
    renderCenter(grantsOf("staff"));
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /Export CSV/ }));
    const dialog = await screen.findByRole("dialog");
    const from = within(dialog).getByLabelText("From") as HTMLInputElement;
    const to = within(dialog).getByLabelText("To") as HTMLInputElement;
    fireEvent.change(from, { target: { value: "2026-02-15" } });
    await arrive(summary({ today: "2026-04-02", can_export: true }));
    await waitFor(() => expect(to.max).toBe("2026-04-02"));
    expect([from.value, to.value]).toEqual(["2026-02-15", "2026-03-04"]);
    await user.click(within(dialog).getByRole("button", { name: /Download/ }));
    await waitFor(() =>
      expect(api.exportStaffAttendanceCSV).toHaveBeenCalledWith({
        kind: "summary",
        from: "2026-02-15",
        to: "2026-03-04",
      }),
    );
  });
});

/* ── The API client ─────────────────────────────────────────────── */

describe("staffAttendanceApi", () => {
  const calls: { url: string; init?: RequestInit }[] = [];
  beforeEach(() => {
    calls.length = 0;
    sessionStorage.setItem("crm_auth_token", "tok-123");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        calls.push({ url, init });
        return new Response(url.includes("/export") ? "a,b\n" : "{}", {
          status: 200,
          headers: url.includes("/export")
            ? {
                "Content-Type": "text/csv",
                "Content-Disposition":
                  'attachment; filename="staff-attendance-daily-2026-03-01-to-2026-03-04.csv"',
                "X-Export-Count": "12",
                "X-Export-Truncated": "false",
              }
            : { "Content-Type": "application/json" },
        });
      }),
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    sessionStorage.clear();
  });

  it("never names an institution, in a URL or a body", async () => {
    const a = staffAttendanceApi;
    await a.getStaffAttendanceSummary();
    await a.getStaffAttendancePolicy();
    await a.updateStaffAttendancePolicy({
      work_days: [1],
      work_start_time: "08:00",
      late_grace_minutes: 0,
      half_day_minutes: 30,
      allow_self_checkin: false,
    });
    await a.getLeaveTypes(true);
    await a.createLeaveType({
      code: "x1",
      name: "X",
      annual_quota: 1,
      is_paid: true,
      requires_reason: false,
    });
    await a.updateLeaveType(1, {
      name: "X",
      annual_quota: 1,
      is_paid: true,
      requires_reason: false,
    });
    await a.getStaffSelf("2026-03");
    await a.staffCheckIn();
    await a.staffCheckOut();
    await a.getMyLeave({ status: "pending" });
    await a.getLeaveBalances(2026);
    await a.applyLeave({
      leave_type_id: 1,
      start_date: "2026-03-09",
      end_date: "2026-03-09",
      is_half_day: false,
      half_day_session: "",
      reason: "x",
    });
    await a.getLeave(5);
    await a.cancelLeave(5);
    await a.getMyCoverages();
    await a.getStaffRegister({ date: TODAY, department_id: 2 });
    await a.saveStaffRegister(TODAY, [{ staff_id: 1, status: "present" }]);
    await a.getLeaveQueue({ status: "pending", q: "bina" });
    await a.approveLeave(5, "ok");
    await a.rejectLeave(6);
    await a.getCoverageDay(TODAY);
    await a.getSubstituteCandidates(TODAY, 61);
    await a.assignSubstitute({
      coverage_date: TODAY,
      timetable_slot_id: 61,
      substitute_staff_id: 2,
    });
    await a.setCoverageStatus(900, "completed");
    await a.exportStaffAttendanceCSV({ kind: "daily" });
    // One request per route the API serves
    expect(calls).toHaveLength(25);
    for (const { url, init } of calls) {
      expect(url.startsWith("http"), url).toBe(true);
      expect(new URL(url).pathname.startsWith("/api/v1/staff-attendance")).toBe(
        true,
      );
      expect(url.toLowerCase(), url).not.toContain("institution");
      expect(String(init?.body ?? "").toLowerCase()).not.toContain(
        "institution",
      );
      // The token goes in a header, never the URL
      expect(url).not.toContain("tok-123");
      expect(new Headers(init?.headers).get("Authorization"), url).toBe(
        "Bearer tok-123",
      );
    }
  });

  it("sends a leave application with the device's offset and no day count", async () => {
    await staffAttendanceApi.applyLeave({
      leave_type_id: 1,
      start_date: "2026-03-09",
      end_date: "2026-03-10",
      is_half_day: false,
      half_day_session: "",
      reason: "x",
    });
    const body = JSON.parse(String(calls[0].init?.body));
    expect(calls[0].init?.method).toBe("POST");
    expect(body).not.toHaveProperty("days_count");
    expect(body.utc_offset_minutes).toBe(-new Date().getTimezoneOffset());
  });

  it("tells the API the device's offset wherever today is the default", async () => {
    const offset = String(-new Date().getTimezoneOffset());
    const a = staffAttendanceApi;
    await a.getStaffRegister({ date: TODAY, status: "unmarked" });
    await a.getStaffRegister();
    await a.getCoverageDay(TODAY);
    await a.getCoverageDay();
    await a.approveLeave(5, "ok");
    await a.rejectLeave(6);
    await a.exportStaffAttendanceCSV();
    const query = (i: number) =>
      Object.fromEntries(new URL(calls[i].url).searchParams);
    expect(query(0)).toEqual({
      date: TODAY,
      status: "unmarked",
      utc_offset_minutes: offset,
    });
    expect(query(1)).toEqual({ utc_offset_minutes: offset });
    expect(query(2)).toEqual({ date: TODAY, utc_offset_minutes: offset });
    expect(query(3)).toEqual({ utc_offset_minutes: offset });
    expect(new URL(calls[4].url).pathname).toBe(
      "/api/v1/staff-attendance/leaves/5/approve",
    );
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({
      note: "ok",
      utc_offset_minutes: Number(offset),
    });
    expect(new URL(calls[5].url).pathname).toBe(
      "/api/v1/staff-attendance/leaves/6/reject",
    );
    expect(JSON.parse(String(calls[5].init?.body))).toEqual({
      note: "",
      utc_offset_minutes: Number(offset),
    });
    expect(query(6)).toEqual({ utc_offset_minutes: offset });
  });

  it("downloads a report with the token in a header, and reads its count", async () => {
    const out = await staffAttendanceApi.exportStaffAttendanceCSV({
      kind: "daily",
      from: "2026-03-01",
      to: TODAY,
    });
    const url = new URL(calls[0].url);
    expect(url.pathname).toBe("/api/v1/staff-attendance/export");
    expect(Object.fromEntries(url.searchParams)).toEqual({
      kind: "daily",
      from: "2026-03-01",
      to: TODAY,
      utc_offset_minutes: String(-new Date().getTimezoneOffset()),
    });
    expect(new Headers(calls[0].init?.headers).get("Authorization")).toBe(
      "Bearer tok-123",
    );
    expect(out.filename).toBe(
      "staff-attendance-daily-2026-03-01-to-2026-03-04.csv",
    );
    expect(out.count).toBe(12);
    expect(out.truncated).toBe(false);
    expect(await out.blob.text()).toBe("a,b\n");
  });
});

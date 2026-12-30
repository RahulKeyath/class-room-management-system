import { fetchAPI, fetchFile, queryString } from "./client";

/*
 * ── Staff attendance, leave and substitute cover (backend/internal/staffattendance) ──
 *
 * The register is sparse: a day is written only when it is marked, checked
 * into, or covered by approved leave. The institution is always the signed-in
 * account's (the API refuses a request naming one); leave's working days are
 * the API's to count.
 */

export const STAFF_ATTENDANCE_STATUSES = [
  "present",
  "late",
  "absent",
  "half_day",
  "on_leave",
  "on_duty",
  "holiday",
] as const;
export type StaffAttendanceStatus = (typeof STAFF_ATTENDANCE_STATUSES)[number];

export const LEAVE_STATUSES = [
  "pending",
  "approved",
  "rejected",
  "cancelled",
] as const;
export type LeaveStatus = (typeof LEAVE_STATUSES)[number];

export const COVERAGE_STATUSES = [
  "assigned",
  "completed",
  "cancelled",
] as const;
export type CoverageStatus = (typeof COVERAGE_STATUSES)[number];

export type HalfDaySession = "morning" | "afternoon";
export type AttendanceSource = "register" | "self_checkin" | "leave_approval";

export interface StaffAttendancePolicy {
  /** ISO weekdays, 1 = Monday .. 7 = Sunday */
  work_days: number[];
  /** "HH:MM" */
  work_start_time: string;
  late_grace_minutes: number;
  half_day_minutes: number;
  allow_self_checkin: boolean;
  /** The institution has never changed it */
  is_default: boolean;
  updated_at: string | null;
}

export type StaffAttendancePolicyInput = Omit<
  StaffAttendancePolicy,
  "is_default" | "updated_at"
>;

export interface LeaveType {
  id: number;
  code: string;
  name: string;
  /** Working days a year; 0 is uncapped */
  annual_quota: number;
  is_paid: boolean;
  requires_reason: boolean;
  status: "active" | "archived";
  created_at: string;
  updated_at: string;
}

export interface LeaveTypeInput {
  /** Fixed once created (ignored on update) */
  code?: string;
  name: string;
  annual_quota: number;
  is_paid: boolean;
  requires_reason: boolean;
  status?: "active" | "archived";
}

export interface StaffRef {
  staff_id: number;
  user_id: number;
  full_name: string;
  employee_id: string;
  designation: string;
  department_id: number | null;
  department_name: string;
  staff_status: "active" | "on_leave" | "resigned" | "retired";
}

export interface StaffDepartment {
  id: number;
  name: string;
}

export interface StaffRegisterCounts {
  total: number;
  unmarked: number;
  present: number;
  late: number;
  absent: number;
  half_day: number;
  on_leave: number;
  holiday: number;
  on_duty: number;
}

export interface StaffRegisterRow extends StaffRef {
  record_id: number | null;
  /** "" while unmarked */
  attendance_status: StaffAttendanceStatus | "";
  check_in_at: string | null;
  check_out_at: string | null;
  work_minutes: number | null;
  source: AttendanceSource | "";
  leave_request_id: number | null;
  remarks: string;
  marked_by_name: string;
  updated_at: string | null;
  /** An approved leave's day, which only a leave manager overrides */
  locked: boolean;
}

export interface StaffRegisterPage {
  date: string;
  is_work_day: boolean;
  items: StaffRegisterRow[];
  next_cursor: string | null;
  /** First page only */
  counts?: StaffRegisterCounts;
  departments?: StaffDepartment[];
  can_mark: boolean;
  can_override: boolean;
}

export interface StaffRegisterParams {
  date?: string;
  department_id?: number;
  /** A status, or "unmarked" */
  status?: StaffAttendanceStatus | "unmarked";
  q?: string;
  cursor?: string;
  limit?: number;
}

export interface StaffRegisterEntry {
  staff_id: number;
  status: StaffAttendanceStatus;
  /** RFC 3339 with its offset, "" for none */
  check_in_at?: string;
  check_out_at?: string;
  remarks?: string;
}

export interface StaffRegisterSaveResult {
  date: string;
  saved: number;
  counts: Partial<Record<StaffAttendanceStatus, number>>;
}

export interface StaffDayRecord {
  id: number;
  date: string;
  status: StaffAttendanceStatus;
  check_in_at: string | null;
  check_out_at: string | null;
  work_minutes: number | null;
  source: AttendanceSource;
  leave_request_id: number | null;
  remarks: string;
  marked_by_name: string;
  updated_at: string;
}

export interface StaffMonthSummary {
  working_days: number;
  present: number;
  late: number;
  absent: number;
  half_day: number;
  on_leave: number;
  holiday: number;
  on_duty: number;
  unmarked: number;
  work_minutes: number;
}

export interface StaffSelfView {
  has_staff_profile: boolean;
  staff: StaffRef | null;
  policy: StaffAttendancePolicy;
  today: string;
  today_record: StaffDayRecord | null;
  can_check_in: boolean;
  can_check_out: boolean;
  /**
   * The check-in checking out would close: today's, or yesterday's still
   * open (a shift past midnight). Absent while there is none.
   */
  open_check_in?: StaffDayRecord;
  /** Why checking in is not offered ("" when it is) */
  check_in_blocked: string;
  month: string;
  days: StaffDayRecord[];
  month_summary: StaffMonthSummary;
}

export interface StaffCheckResult {
  record: StaffDayRecord;
  late: boolean;
  marked_half_day: boolean;
  message: string;
}

export interface LeaveInput {
  leave_type_id: number;
  start_date: string;
  end_date: string;
  is_half_day: boolean;
  half_day_session: HalfDaySession | "";
  reason: string;
  utc_offset_minutes?: number;
}

export interface LeaveItem {
  id: number;
  staff_id: number;
  staff_user_id: number;
  staff_name: string;
  employee_id: string;
  designation: string;
  department_name: string;
  leave_type_id: number;
  leave_type_code: string;
  leave_type_name: string;
  is_paid: boolean;
  start_date: string;
  end_date: string;
  is_half_day: boolean;
  half_day_session: HalfDaySession | "";
  days_count: number;
  reason: string;
  status: LeaveStatus;
  reviewed_by_user_id: number | null;
  reviewer_name: string;
  reviewed_at: string | null;
  review_note: string;
  created_at: string;
  updated_at: string;
  is_own: boolean;
  can_decide: boolean;
  can_cancel: boolean;
}

export interface LeavePage {
  items: LeaveItem[];
  next_cursor: string | null;
  /** The account is the only active leave manager: it decides its own leave too */
  sole_manager: boolean;
  has_staff_profile: boolean;
}

export interface LeaveListParams {
  status?: LeaveStatus;
  staff_id?: number;
  department_id?: number;
  from?: string;
  to?: string;
  q?: string;
  cursor?: string;
  limit?: number;
}

export interface LeaveBalance {
  leave_type_id: number;
  code: string;
  name: string;
  annual_quota: number;
  unlimited: boolean;
  is_paid: boolean;
  requires_reason: boolean;
  status: "active" | "archived";
  used_days: number;
  pending_days: number;
  /** null when uncapped */
  available_days: number | null;
}

export interface LeaveBalances {
  has_staff_profile: boolean;
  year: number;
  items: LeaveBalance[];
}

export interface CoverageRef {
  id: number;
  substitute_staff_id: number;
  substitute_name: string;
  status: CoverageStatus;
  note: string;
  updated_at: string;
}

export interface CoveragePeriod {
  slot_id: number;
  period_id: number;
  period_name: string;
  period_number: number;
  start_time: string;
  end_time: string;
  section_id: number;
  section_name: string;
  course_id: number;
  course_name: string;
  course_code: string;
  room_number: string;
  teacher_user_id: number;
  teacher_name: string;
  absent_staff_id: number;
  day_status: StaffAttendanceStatus | "";
  leave_request_id: number | null;
  leave_session: HalfDaySession | "";
  coverage: CoverageRef | null;
}

export interface CoverageDay {
  date: string;
  items: CoveragePeriod[];
  uncovered: number;
  covered: number;
  truncated: boolean;
  can_assign: boolean;
}

export interface SubstituteCandidate {
  staff_id: number;
  user_id: number;
  full_name: string;
  employee_id: string;
  designation: string;
  department_name: string;
  /** Why they suit it */
  match: "subject" | "department" | "none";
  month_duties: number;
  periods_that_day: number;
}

export interface CoverageInput {
  coverage_date: string;
  timetable_slot_id: number;
  substitute_staff_id: number;
  note?: string;
}

export interface CoverageItem {
  id: number;
  coverage_date: string;
  status: CoverageStatus;
  note: string;
  timetable_slot_id: number;
  period_id: number;
  period_name: string;
  period_number: number;
  start_time: string;
  end_time: string;
  section_id: number;
  section_name: string;
  course_id: number;
  course_name: string;
  room_number: string;
  absent_staff_id: number;
  absent_name: string;
  substitute_staff_id?: number;
  substitute_name?: string;
  leave_request_id?: number | null;
  assigned_by_name?: string;
  created_at?: string;
  updated_at?: string;
}

export interface CoveragePage {
  has_staff_profile: boolean;
  items: CoverageItem[];
  next_cursor: string | null;
}

export interface StaffSelfSummary {
  today_status: StaffAttendanceStatus | "";
  checked_in: boolean;
  checked_out: boolean;
  /** Set while yesterday's check-in is still open (checked_in is then true) */
  open_check_in_date?: string;
  pending_leave: number;
  upcoming_duties: number;
}

export interface StaffAttendanceSummary {
  today: string;
  has_staff_profile: boolean;
  staff: StaffRef | null;
  can_self: boolean;
  can_browse: boolean;
  can_mark: boolean;
  can_manage: boolean;
  can_export: boolean;
  sole_manager: boolean;
  allow_self_checkin: boolean;
  self: StaffSelfSummary | null;
  register: StaffRegisterCounts | null;
  pending_leave: number | null;
  uncovered_periods: number | null;
}

export interface StaffAttendanceExportParams {
  kind?: "summary" | "daily";
  from?: string;
  to?: string;
  department_id?: number;
  staff_id?: number;
}

/** A CSV report: capped at 5,000 rows, and says when it was cut. */
export interface StaffAttendanceExport {
  blob: Blob;
  filename: string;
  count: number;
  truncated: boolean;
}

const BASE = "/api/v1/staff-attendance";

const withQuery = (path: string, params: object) => {
  const flat: Record<string, string | number | undefined> = {};
  for (const [k, v] of Object.entries(params)) {
    if (typeof v === "boolean") flat[k] = v ? "true" : undefined;
    else flat[k] = v as string | number | undefined;
  }
  const qs = queryString(flat);
  return qs ? `${path}?${qs}` : path;
};

const json = (method: string, body?: unknown): RequestInit => ({
  method,
  ...(body === undefined ? {} : { body: JSON.stringify(body) }),
});

/** This device's offset from UTC in minutes (UTC+05:30 is 330), which decides "today". */
export function deviceUtcOffsetMinutes(at: Date = new Date()): number {
  return -at.getTimezoneOffset();
}

export const staffAttendanceApi = {
  getStaffAttendanceSummary: () =>
    fetchAPI<StaffAttendanceSummary>(
      withQuery(`${BASE}/summary`, {
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  getStaffAttendancePolicy: () =>
    fetchAPI<StaffAttendancePolicy>(`${BASE}/policy`),
  updateStaffAttendancePolicy: (input: StaffAttendancePolicyInput) =>
    fetchAPI<StaffAttendancePolicy>(`${BASE}/policy`, json("PUT", input)),
  getLeaveTypes: (includeArchived = false) =>
    fetchAPI<{ items: LeaveType[] }>(
      withQuery(`${BASE}/leave-types`, { include_archived: includeArchived }),
    ),
  createLeaveType: (input: LeaveTypeInput) =>
    fetchAPI<LeaveType>(`${BASE}/leave-types`, json("POST", input)),
  updateLeaveType: (id: number, input: LeaveTypeInput) =>
    fetchAPI<LeaveType>(`${BASE}/leave-types/${id}`, json("PUT", input)),

  getStaffSelf: (month?: string) =>
    fetchAPI<StaffSelfView>(
      withQuery(`${BASE}/self`, {
        month,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  staffCheckIn: () =>
    fetchAPI<StaffCheckResult>(
      `${BASE}/self/check-in`,
      json("POST", { utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  staffCheckOut: () =>
    fetchAPI<StaffCheckResult>(
      `${BASE}/self/check-out`,
      json("POST", { utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  getMyLeave: (
    p: { status?: LeaveStatus; cursor?: string; limit?: number } = {},
  ) =>
    fetchAPI<LeavePage>(
      withQuery(`${BASE}/leaves/my`, {
        ...p,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  getLeaveBalances: (year?: number) =>
    fetchAPI<LeaveBalances>(
      withQuery(`${BASE}/leaves/balances`, {
        year,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  applyLeave: (input: LeaveInput) =>
    fetchAPI<LeaveItem>(
      `${BASE}/leaves`,
      json("POST", { ...input, utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  getLeave: (id: number) =>
    fetchAPI<LeaveItem>(
      withQuery(`${BASE}/leaves/${id}`, {
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  cancelLeave: (id: number) =>
    fetchAPI<LeaveItem>(
      `${BASE}/leaves/${id}/cancel`,
      json("POST", { utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  getMyCoverages: (p: { cursor?: string; limit?: number } = {}) =>
    fetchAPI<CoveragePage>(withQuery(`${BASE}/coverages/my`, p)),

  getStaffRegister: (p: StaffRegisterParams = {}) =>
    fetchAPI<StaffRegisterPage>(
      withQuery(`${BASE}/register`, {
        ...p,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  saveStaffRegister: (date: string, entries: StaffRegisterEntry[]) =>
    fetchAPI<StaffRegisterSaveResult>(
      `${BASE}/register/batch`,
      json("POST", { date, entries }),
    ),
  getLeaveQueue: (p: LeaveListParams = {}) =>
    fetchAPI<LeavePage>(
      withQuery(`${BASE}/leaves`, {
        ...p,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  approveLeave: (id: number, note = "") =>
    fetchAPI<LeaveItem>(
      `${BASE}/leaves/${id}/approve`,
      json("POST", { note, utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  rejectLeave: (id: number, note = "") =>
    fetchAPI<LeaveItem>(
      `${BASE}/leaves/${id}/reject`,
      json("POST", { note, utc_offset_minutes: deviceUtcOffsetMinutes() }),
    ),
  /** A day's cover board; an omitted date is this device's today. */
  getCoverageDay: (date?: string) =>
    fetchAPI<CoverageDay>(
      withQuery(`${BASE}/coverages`, {
        date,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
    ),
  getSubstituteCandidates: (date: string, slotId: number) =>
    fetchAPI<{ items: SubstituteCandidate[] }>(
      withQuery(`${BASE}/coverages/candidates`, { date, slot_id: slotId }),
    ),
  assignSubstitute: (input: CoverageInput) =>
    fetchAPI<CoverageItem>(`${BASE}/coverages`, json("POST", input)),
  setCoverageStatus: (
    id: number,
    status: "completed" | "cancelled",
    note?: string,
  ) =>
    fetchAPI<CoverageItem>(
      `${BASE}/coverages/${id}/status`,
      json("PATCH", note === undefined ? { status } : { status, note }),
    ),

  /** Downloads a CSV report with the Bearer token (never in the URL). */
  exportStaffAttendanceCSV: async (
    p: StaffAttendanceExportParams = {},
  ): Promise<StaffAttendanceExport> => {
    const file = await fetchFile(
      withQuery(`${BASE}/export`, {
        ...p,
        utc_offset_minutes: deviceUtcOffsetMinutes(),
      }),
      `staff-attendance-${p.kind ?? "summary"}.csv`,
    );
    return {
      blob: file.blob,
      filename: file.filename,
      count: Number(file.headers.get("X-Export-Count") ?? 0),
      truncated: file.headers.get("X-Export-Truncated") === "true",
    };
  },
};

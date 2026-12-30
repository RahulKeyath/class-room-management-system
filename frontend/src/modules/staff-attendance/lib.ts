import type {
  CoverageStatus,
  LeaveItem,
  LeaveStatus,
  LeaveType,
  StaffAttendancePolicyInput,
  StaffAttendanceStatus,
  StaffRegisterEntry,
  StaffRegisterRow,
} from "@/lib/api";
import type { PermissionSet } from "@/lib/permissions";
import { hasCapability } from "@/lib/permissions";

/*
 * ── The staff attendance page (/staff-attendance) ──
 *
 * Helpers the page's parts share: its tabs, query keys, labels and the
 * checks a form makes before the API makes them again.
 */

export const STAFF_ATTENDANCE_TABS = [
  "self",
  "register",
  "leaves",
  "coverages",
  "settings",
] as const;
export type StaffAttendanceTab = (typeof STAFF_ATTENDANCE_TABS)[number];

export function isStaffAttendanceTab(v: unknown): v is StaffAttendanceTab {
  return (
    typeof v === "string" &&
    (STAFF_ATTENDANCE_TABS as readonly string[]).includes(v)
  );
}

export const TAB_LABELS: Record<StaffAttendanceTab, string> = {
  self: "My attendance",
  register: "Daily register",
  leaves: "Leave",
  coverages: "Substitute cover",
  settings: "Policy & leave types",
};

/**
 * The tabs an account's grants open, in order. Its own attendance needs
 * staff_attendance.self; the register and cover, view (or mark, or manage);
 * leave, either (one's own, or the queue); the policy, manage. Exporting
 * alone opens no tab: the export sits in the page's header.
 */
export function tabsFor(perms: PermissionSet): StaffAttendanceTab[] {
  const self = hasCapability(perms, "staffAttendanceSelf");
  const browse = hasCapability(perms, "viewStaffAttendance");
  const out: StaffAttendanceTab[] = [];
  if (self) out.push("self");
  if (browse) out.push("register");
  if (self || browse) out.push("leaves");
  if (browse) out.push("coverages");
  if (hasCapability(perms, "manageStaffAttendance")) out.push("settings");
  return out;
}

/**
 * Every staff attendance query starts with this key, so one invalidation
 * after a change refreshes figures, lists and the register. Keys hold the
 * institution at index 2 (see sameInstitutionPlaceholder).
 */
export const STAFF_ATTENDANCE_KEY = ["staff-attendance"] as const;

export const staffAttendanceKeys = {
  all: STAFF_ATTENDANCE_KEY,
  summary: (institutionId: number | undefined) =>
    [...STAFF_ATTENDANCE_KEY, "summary", institutionId] as const,
  policy: (institutionId: number | undefined) =>
    [...STAFF_ATTENDANCE_KEY, "policy", institutionId] as const,
  leaveTypes: (institutionId: number | undefined, archived: boolean) =>
    [...STAFF_ATTENDANCE_KEY, "leave-types", institutionId, archived] as const,
  self: (institutionId: number | undefined, month: string | undefined) =>
    [...STAFF_ATTENDANCE_KEY, "self", institutionId, month] as const,
  register: (institutionId: number | undefined, filters: unknown) =>
    [...STAFF_ATTENDANCE_KEY, "register", institutionId, filters] as const,
  myLeave: (institutionId: number | undefined, filters: unknown) =>
    [...STAFF_ATTENDANCE_KEY, "my-leave", institutionId, filters] as const,
  balances: (institutionId: number | undefined) =>
    [...STAFF_ATTENDANCE_KEY, "balances", institutionId] as const,
  leaveQueue: (institutionId: number | undefined, filters: unknown) =>
    [...STAFF_ATTENDANCE_KEY, "leave-queue", institutionId, filters] as const,
  leave: (institutionId: number | undefined, id: number) =>
    [...STAFF_ATTENDANCE_KEY, "leave", institutionId, id] as const,
  coverageDay: (institutionId: number | undefined, date: string) =>
    [...STAFF_ATTENDANCE_KEY, "coverage-day", institutionId, date] as const,
  candidates: (
    institutionId: number | undefined,
    date: string,
    slotId: number,
  ) =>
    [
      ...STAFF_ATTENDANCE_KEY,
      "candidates",
      institutionId,
      date,
      slotId,
    ] as const,
  myCoverages: (institutionId: number | undefined) =>
    [...STAFF_ATTENDANCE_KEY, "my-coverages", institutionId] as const,
};

/* ── Labels ─────────────────────────────────────────────────────── */

export const STATUS_LABELS: Record<StaffAttendanceStatus, string> = {
  present: "Present",
  late: "Late",
  absent: "Absent",
  half_day: "Half day",
  on_leave: "On leave",
  on_duty: "On duty",
  holiday: "Holiday",
};

/** What a register's marker picks from, in order. */
export const MARKABLE_STATUSES: readonly StaffAttendanceStatus[] = [
  "present",
  "late",
  "absent",
  "half_day",
  "on_duty",
  "on_leave",
  "holiday",
];

export const STATUS_CLASSES: Record<StaffAttendanceStatus | "", string> = {
  present:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  late: "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  absent: "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  half_day:
    "bg-orange-500/10 text-orange-800 border-orange-500/30 dark:text-orange-300",
  on_leave: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  on_duty:
    "bg-indigo-500/10 text-indigo-700 border-indigo-500/25 dark:text-indigo-300",
  holiday:
    "bg-violet-500/10 text-violet-700 border-violet-500/25 dark:text-violet-300",
  "": "bg-muted text-muted-foreground border-dashed",
};

export const LEAVE_STATUS_LABELS: Record<LeaveStatus, string> = {
  pending: "Pending",
  approved: "Approved",
  rejected: "Rejected",
  cancelled: "Cancelled",
};

export const LEAVE_STATUS_CLASSES: Record<LeaveStatus, string> = {
  pending:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  approved:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  rejected:
    "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  cancelled: "bg-muted text-muted-foreground",
};

export const COVERAGE_STATUS_LABELS: Record<CoverageStatus, string> = {
  assigned: "Assigned",
  completed: "Completed",
  cancelled: "Cancelled",
};

/** ISO weekdays, Monday first. */
export const WEEKDAYS: readonly { day: number; short: string }[] = [
  { day: 1, short: "Mon" },
  { day: 2, short: "Tue" },
  { day: 3, short: "Wed" },
  { day: 4, short: "Thu" },
  { day: 5, short: "Fri" },
  { day: 6, short: "Sat" },
  { day: 7, short: "Sun" },
];

/* ── Dates (calendar days, never shifted by the viewer's zone) ─── */

const YMD = /^(\d{4})-(\d{2})-(\d{2})$/;

/** Whether v is a real calendar day, "YYYY-MM-DD". */
export function isYmd(v: unknown): v is string {
  if (typeof v !== "string") return false;
  const m = YMD.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(+m[1], +m[2] - 1, +m[3]));
  return (
    d.getUTCFullYear() === +m[1] &&
    d.getUTCMonth() === +m[2] - 1 &&
    d.getUTCDate() === +m[3]
  );
}

const ymdToDate = (ymd: string) => {
  const [y, m, d] = ymd.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d));
};

const dateToYmd = (d: Date) => d.toISOString().slice(0, 10);

/**
 * This device's today (YYYY-MM-DD), by its own clock and zone: what the
 * API's "today" will be (it is told the device's offset), until it says so.
 */
export function localYmdNow(at: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}`;
}

/** The day n days after ymd (before, for a negative n). */
export function addDays(ymd: string, n: number): string {
  const d = ymdToDate(ymd);
  d.setUTCDate(d.getUTCDate() + n);
  return dateToYmd(d);
}

/** The month of a day: "2026-03". */
export function monthOf(ymd: string): string {
  return ymd.slice(0, 7);
}

/** The month n months after "YYYY-MM". */
export function shiftMonth(month: string, n: number): string {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(Date.UTC(y, m - 1 + n, 1));
  return dateToYmd(d).slice(0, 7);
}

const DAY_LABEL = new Intl.DateTimeFormat(undefined, {
  weekday: "short",
  day: "numeric",
  month: "short",
  year: "numeric",
  timeZone: "UTC",
});
const SHORT_DAY = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
  timeZone: "UTC",
});
const MONTH_LABEL = new Intl.DateTimeFormat(undefined, {
  month: "long",
  year: "numeric",
  timeZone: "UTC",
});
const CLOCK = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
});

/** "Wed, 4 Mar 2026" for a calendar day. */
export function formatYmd(ymd: string): string {
  return isYmd(ymd) ? DAY_LABEL.format(ymdToDate(ymd)) : ymd;
}

/** "March 2026" for "2026-03". */
export function formatMonth(month: string): string {
  return isYmd(`${month}-01`)
    ? MONTH_LABEL.format(ymdToDate(`${month}-01`))
    : month;
}

/** "09:05" for an instant, in the viewer's zone; "—" for none. */
export function formatInstant(iso: string | null | undefined): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "—" : CLOCK.format(d);
}

/** "08:30" for a "HH:MM[:SS]" time of day. */
export function formatTimeOfDay(hms: string): string {
  return hms.slice(0, 5);
}

/** "7h 30m" for minutes worked; "—" for none. */
export function formatMinutes(minutes: number | null | undefined): string {
  if (minutes === null || minutes === undefined) return "—";
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  if (h === 0) return `${m}m`;
  return m === 0 ? `${h}h` : `${h}h ${m}m`;
}

/** "1 day", "0.5 day", "2.5 days". */
export function formatDays(n: number): string {
  const v = Number.isInteger(n) ? String(n) : n.toFixed(1).replace(/\.0$/, "");
  return `${v} ${n === 1 || n === 0.5 ? "day" : "days"}`;
}

/** "3 Mar – 5 Mar 2026", "4 Mar 2026 · morning". */
export function leaveSpan(
  item: Pick<
    LeaveItem,
    "start_date" | "end_date" | "is_half_day" | "half_day_session"
  >,
): string {
  if (item.start_date === item.end_date) {
    const day = formatYmd(item.start_date);
    return item.is_half_day && item.half_day_session
      ? `${day} · ${item.half_day_session}`
      : day;
  }
  return `${SHORT_DAY.format(ymdToDate(item.start_date))} – ${formatYmd(item.end_date)}`;
}

/* ── Forms ──────────────────────────────────────────────────────── */

export interface LeaveForm {
  leave_type_id: string;
  start_date: string;
  end_date: string;
  is_half_day: boolean;
  half_day_session: "" | "morning" | "afternoon";
  reason: string;
}

export const EMPTY_LEAVE_FORM: LeaveForm = {
  leave_type_id: "",
  start_date: "",
  end_date: "",
  is_half_day: false,
  half_day_session: "",
  reason: "",
};

export const MAX_REASON_LENGTH = 2000;
export const MAX_REMARKS_LENGTH = 300;

/**
 * Why a leave application cannot be sent yet, or null. The API checks all
 * of it again, and counts the working days itself.
 */
export function leaveFormError(
  form: LeaveForm,
  types: readonly LeaveType[],
): string | null {
  const type = types.find((t) => String(t.id) === form.leave_type_id);
  if (!type) return "Choose a type of leave.";
  if (!isYmd(form.start_date)) return "Choose the first day of leave.";
  const end = form.is_half_day ? form.start_date : form.end_date;
  if (!isYmd(end)) return "Choose the last day of leave.";
  if (end < form.start_date) return "The last day cannot be before the first.";
  if (form.is_half_day && !form.half_day_session)
    return "Choose the morning or the afternoon.";
  const reason = form.reason.trim();
  if (type.requires_reason && !reason) return `${type.name} needs a reason.`;
  if (reason.length > MAX_REASON_LENGTH)
    return `Keep the reason under ${MAX_REASON_LENGTH} characters.`;
  return null;
}

/** The input for a valid form (see leaveFormError). */
export function leaveInput(form: LeaveForm) {
  return {
    leave_type_id: Number(form.leave_type_id),
    start_date: form.start_date,
    end_date: form.is_half_day ? form.start_date : form.end_date,
    is_half_day: form.is_half_day,
    half_day_session: form.is_half_day ? form.half_day_session : "",
    reason: form.reason.trim(),
  } as const;
}

/** Why a policy cannot be saved, or null. */
export function policyError(p: StaffAttendancePolicyInput): string | null {
  if (p.work_days.length === 0) return "Choose at least one working day.";
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(p.work_start_time))
    return "The start of the day is a time, HH:MM.";
  if (
    !Number.isInteger(p.late_grace_minutes) ||
    p.late_grace_minutes < 0 ||
    p.late_grace_minutes > 240
  )
    return "Grace for lateness is 0 to 240 minutes.";
  if (
    !Number.isInteger(p.half_day_minutes) ||
    p.half_day_minutes < 30 ||
    p.half_day_minutes > 720
  )
    return "A half day is 30 to 720 minutes of work.";
  return null;
}

/* ── The register ───────────────────────────────────────────────── */

/** The statuses a day may carry check-in and check-out times with. */
const TIMED_STATUSES: ReadonlySet<StaffAttendanceStatus> = new Set([
  "present",
  "late",
  "half_day",
  "on_duty",
]);

/** A marker's unsaved change to one row. */
export interface RegisterDraft {
  status: StaffAttendanceStatus;
  remarks: string;
}

/**
 * The entries to send for the drafts that change something. A day an
 * approved leave wrote is left out unless the account may override it.
 */
export function registerEntries(
  rows: readonly StaffRegisterRow[],
  drafts: ReadonlyMap<number, RegisterDraft>,
  canOverride: boolean,
): StaffRegisterEntry[] {
  const out: StaffRegisterEntry[] = [];
  for (const row of rows) {
    const draft = drafts.get(row.staff_id);
    if (!draft) continue;
    if (row.locked && !canOverride) continue;
    const remarks = draft.remarks.trim();
    if (draft.status === row.attendance_status && remarks === row.remarks)
      continue;
    const entry: StaffRegisterEntry = {
      staff_id: row.staff_id,
      status: draft.status,
      remarks,
    };
    // A marker's change keeps the times a check-in recorded, on a day that
    // has times (absence, leave and holidays have none)
    if (TIMED_STATUSES.has(draft.status)) {
      if (row.check_in_at) entry.check_in_at = row.check_in_at;
      if (row.check_in_at && row.check_out_at)
        entry.check_out_at = row.check_out_at;
    }
    out.push(entry);
  }
  return out;
}

/** Whether a staff member may be marked on a day (not yet left, still employed). */
export function markable(row: Pick<StaffRegisterRow, "staff_status">) {
  return row.staff_status === "active" || row.staff_status === "on_leave";
}

/* ── Leave types ────────────────────────────────────────────────── */

export const MAX_LEAVE_TYPE_NAME_LENGTH = 80;

export interface LeaveTypeForm {
  code: string;
  name: string;
  annual_quota: string;
  is_paid: boolean;
  requires_reason: boolean;
  status: "active" | "archived";
}

export function leaveTypeForm(t?: LeaveType): LeaveTypeForm {
  return t
    ? {
        code: t.code,
        name: t.name,
        annual_quota: String(t.annual_quota),
        is_paid: t.is_paid,
        requires_reason: t.requires_reason,
        status: t.status,
      }
    : {
        code: "",
        name: "",
        annual_quota: "0",
        is_paid: true,
        requires_reason: true,
        status: "active",
      };
}

/** Why a leave type cannot be saved, or null (creating checks the code too). */
export function leaveTypeError(
  form: LeaveTypeForm,
  creating: boolean,
): string | null {
  if (creating && !/^[a-z][a-z0-9_]{1,31}$/.test(form.code.trim()))
    return "The code is 2 to 32 lowercase letters, digits or underscores, starting with a letter.";
  const name = form.name.trim();
  if (!name) return "Give the leave type a name.";
  if (name.length > MAX_LEAVE_TYPE_NAME_LENGTH)
    return `Keep the name under ${MAX_LEAVE_TYPE_NAME_LENGTH} characters.`;
  const quota = Number(form.annual_quota);
  if (form.annual_quota.trim() === "" || !Number.isFinite(quota))
    return "The yearly allowance is a number of days (0 for no limit).";
  if (quota < 0 || quota > 365) return "The yearly allowance is 0 to 365 days.";
  if (Math.abs(Math.round(quota * 2) / 2 - quota) > 1e-9)
    return "The yearly allowance is counted in half days.";
  return null;
}

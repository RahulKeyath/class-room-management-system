import type {
  AuditCategory,
  AuditFilterParams,
  AuditOutcome,
  AuditSeverity,
} from "@/lib/api";
import {
  isDateRangeInvalid,
  localDayEndISO,
  localDayStartISO,
  parseYmd,
} from "@/lib/date-range";

export const CATEGORY_LABELS: Record<AuditCategory, string> = {
  auth: "Sign-ins",
  access: "Access control",
  staff: "Staff",
  students: "Students",
  academics: "Academics",
  timetable: "Timetable",
  attendance: "Attendance",
  gradebook: "Gradebook",
  syllabus: "Syllabus",
  announcements: "Announcements",
  scheduling: "Scheduling",
  homework: "Homework",
  staff_attendance: "Staff attendance",
  system: "System",
};

export const OUTCOME_LABELS: Record<AuditOutcome, string> = {
  success: "Success",
  failure: "Failure",
  denied: "Denied",
};

export const OUTCOME_CLASSES: Record<AuditOutcome, string> = {
  success:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  failure: "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  denied:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
};

export const SEVERITY_LABELS: Record<AuditSeverity, string> = {
  info: "Info",
  warning: "Warning",
  critical: "Critical",
};

export const SEVERITY_CLASSES: Record<AuditSeverity, string> = {
  info: "bg-muted text-muted-foreground border-border",
  warning:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  critical: "bg-rose-600 text-white border-rose-600",
};

/** The spans the console reads over; custom takes two dates. */
export const WINDOW_PRESETS = [
  { value: "24h", label: "Last 24 hours", hours: 24 },
  { value: "7d", label: "Last 7 days", hours: 24 * 7 },
  { value: "30d", label: "Last 30 days", hours: 24 * 30 },
  { value: "custom", label: "Custom range", hours: 0 },
] as const;
export type WindowPreset = (typeof WINDOW_PRESETS)[number]["value"];

/** What the console filters by, as its controls hold it. */
export interface AuditFilters {
  q: string;
  category?: AuditCategory;
  outcome?: AuditOutcome;
  severity?: AuditSeverity;
  resourceType: string;
  resourceId: string;
  /** Set from an event: its actor */
  actor?: { id: number; label: string };
  /** Set from an event: its request */
  requestId?: string;
  window: WindowPreset;
  /** YYYY-MM-DD, for a custom window */
  from: string;
  to: string;
}

export const EMPTY_FILTERS: AuditFilters = {
  q: "",
  resourceType: "",
  resourceId: "",
  window: "7d",
  from: "",
  to: "",
};

/** Whether any filter is narrower than the console's opening view. */
export function hasFilters(f: AuditFilters): boolean {
  return (
    f.q.trim() !== "" ||
    f.category !== undefined ||
    f.outcome !== undefined ||
    f.severity !== undefined ||
    f.resourceType.trim() !== "" ||
    f.resourceId.trim() !== "" ||
    f.actor !== undefined ||
    f.requestId !== undefined ||
    f.window !== EMPTY_FILTERS.window
  );
}

// Calendar-day math is shared with every date filter of the portal
export { localDayEndISO, localDayStartISO, parseYmd };

/** Whether a custom range ends before it starts (it is then never sent). */
export function isCustomRangeInvalid(f: AuditFilters): boolean {
  return f.window === "custom" && isDateRangeInvalid(f.from, f.to);
}

/**
 * The API's filter parameters for the console's filters, the window resolved
 * as of now (a preset reaching back from now; a custom range from the start
 * of its first day to the end of its last, in the viewer's time zone).
 */
export function toParams(f: AuditFilters, now = new Date()): AuditFilterParams {
  const params: AuditFilterParams = {
    q: f.q.trim() || undefined,
    category: f.category,
    outcome: f.outcome,
    severity: f.severity,
    resource_type: f.resourceType.trim() || undefined,
    resource_id: f.resourceId.trim() || undefined,
    actor_user_id: f.actor?.id,
    request_id: f.requestId,
  };
  if (f.window === "custom") {
    // Whole days in the viewer's zone, sent as instants: a bare date would
    // be read as a UTC day, a few hours off anywhere else
    params.from = f.from ? (localDayStartISO(f.from) ?? f.from) : undefined;
    params.to = f.to ? (localDayEndISO(f.to) ?? f.to) : undefined;
  } else {
    const hours = WINDOW_PRESETS.find((p) => p.value === f.window)?.hours ?? 0;
    params.from = new Date(now.getTime() - hours * 3_600_000).toISOString();
  }
  return params;
}

const RELATIVE = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });

/** "3 minutes ago", "yesterday"… */
export function relativeTime(iso: string, now = new Date()): string {
  const seconds = Math.round((new Date(iso).getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 45) return "just now";
  if (abs < 3600) return RELATIVE.format(Math.round(seconds / 60), "minute");
  if (abs < 86_400) return RELATIVE.format(Math.round(seconds / 3600), "hour");
  if (abs < 86_400 * 30)
    return RELATIVE.format(Math.round(seconds / 86_400), "day");
  return new Date(iso).toLocaleDateString();
}

/** The full time, in the viewer's zone. */
export function localTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "medium",
  });
}

/** A resource type as people read it: "course_assignment" → "Course assignment". */
export function resourceLabel(type: string): string {
  const words = type.replace(/[_.]+/g, " ").trim();
  return words ? words[0].toUpperCase() + words.slice(1) : "";
}

/** One field of an event's changes, as the inspector shows it. */
export type ChangeView =
  | { kind: "scalar"; from: unknown; to: unknown }
  | { kind: "set"; added: unknown[]; removed: unknown[] }
  | { kind: "changed" }
  | { kind: "truncated"; bytes?: number; items?: number }
  | { kind: "value"; value: unknown };

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);

/** Reads a field of an event's changes by its shape. */
export function viewChange(value: unknown): ChangeView {
  if (isRecord(value)) {
    if (value._truncated === true)
      return {
        kind: "truncated",
        bytes: typeof value.bytes === "number" ? value.bytes : undefined,
        items: typeof value.items === "number" ? value.items : undefined,
      };
    if ("from" in value || "to" in value)
      return { kind: "scalar", from: value.from, to: value.to };
    if (Array.isArray(value.added) || Array.isArray(value.removed))
      return {
        kind: "set",
        added: Array.isArray(value.added) ? value.added : [],
        removed: Array.isArray(value.removed) ? value.removed : [],
      };
    if (value.changed === true && Object.keys(value).length === 1)
      return { kind: "changed" };
  }
  return { kind: "value", value };
}

/** A value of an event's details, as text. */
export function showValue(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean")
    return String(value);
  return JSON.stringify(value);
}

/** A field name as people read it: "login_status" → "Login status". */
export function fieldLabel(key: string): string {
  return resourceLabel(key);
}

/** Offers the browser a file to save. */
export function saveFile(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  // Revoked once the download has had a chance to start
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

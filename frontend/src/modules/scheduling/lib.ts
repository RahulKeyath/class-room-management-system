import type {
  ConflictItem,
  EventType,
  ScheduleStatus,
  ScheduledEventItem,
  VenueSummary,
  VenueType,
} from "@/lib/api";
import { parseYmd } from "@/lib/date-range";

/**
 * Every scheduling query starts with this key, so one invalidation after a
 * booking or venue change refreshes the schedules, the board and availability.
 * List keys hold the institution at index 2 (see sameInstitutionPlaceholder).
 */
export const SCHEDULES_KEY = ["schedules"] as const;

export const scheduleKeys = {
  all: SCHEDULES_KEY,
  my: (institutionId: number | undefined, filters: unknown) =>
    [...SCHEDULES_KEY, "my", institutionId, filters] as const,
  board: (institutionId: number | undefined, filters: unknown) =>
    [...SCHEDULES_KEY, "board", institutionId, filters] as const,
  venues: (institutionId: number | undefined, status: string) =>
    [...SCHEDULES_KEY, "venues", institutionId, status] as const,
  availability: (institutionId: number | undefined, from: string, to: string) =>
    [...SCHEDULES_KEY, "availability", institutionId, from, to] as const,
  options: (
    institutionId: number | undefined,
    q: string,
    courseId: number | undefined,
  ) => [...SCHEDULES_KEY, "options", institutionId, q, courseId] as const,
  conflicts: (institutionId: number | undefined, input: unknown) =>
    [...SCHEDULES_KEY, "conflicts", institutionId, input] as const,
};

export const EVENT_TYPE_LABELS: Record<EventType, string> = {
  test: "Test",
  exam: "Exam",
  event: "Event",
};

export const EVENT_TYPE_CLASSES: Record<EventType, string> = {
  test: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  exam: "bg-violet-500/10 text-violet-700 border-violet-500/25 dark:text-violet-300",
  event:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
};

export const STATUS_LABELS: Record<ScheduleStatus, string> = {
  draft: "Draft",
  scheduled: "Scheduled",
  cancelled: "Cancelled",
  completed: "Completed",
};

export const STATUS_CLASSES: Record<ScheduleStatus, string> = {
  draft: "bg-muted text-muted-foreground border-border",
  scheduled:
    "bg-teal-500/10 text-teal-700 border-teal-500/25 dark:text-teal-300",
  cancelled:
    "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  completed: "bg-muted text-muted-foreground border-border",
};

export const VENUE_TYPE_LABELS: Record<VenueType, string> = {
  classroom: "Classroom",
  exam_hall: "Exam hall",
  lab: "Lab",
  auditorium: "Auditorium",
  ground: "Ground",
  library: "Library",
  other: "Other area",
};

/** "Main Block · Floor 2", or "" when neither is known. */
export function venuePlace(
  v: Pick<VenueSummary, "building" | "floor">,
): string {
  return [v.building, v.floor && `Floor ${v.floor}`]
    .filter(Boolean)
    .join(" · ");
}

/** A booking's people: "Grade 10-A, Grade 10-B", "Whole school". */
export function targetSummary(
  item: Pick<ScheduledEventItem, "audience_type" | "targets">,
): string {
  if (item.audience_type === "school") return "Whole school";
  const names = item.targets
    .slice(0, 3)
    .map((t) => t.label || `#${t.id}`)
    .join(", ");
  const more = item.targets.length > 3 ? ` +${item.targets.length - 3}` : "";
  return names ? `${names}${more}` : "No one yet";
}

const DAY = new Intl.DateTimeFormat(undefined, {
  weekday: "short",
  day: "numeric",
  month: "short",
  year: "numeric",
});
const CLOCK = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
});

/** "Mon, 7 Dec 2026", in the viewer's zone. */
export function formatDay(iso: string): string {
  return DAY.format(new Date(iso));
}

/** "09:00", in the viewer's zone. */
export function formatClock(iso: string): string {
  return CLOCK.format(new Date(iso));
}

/** A YYYY-MM-DD for an instant, in the viewer's zone. */
export function localYmd(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** An "HH:mm" for an instant, in the viewer's zone. */
export function localHm(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/**
 * A booking's time: "Mon, 7 Dec 2026 · 09:00–11:00", or both days of one
 * running past midnight. In the viewer's zone.
 */
export function formatRange(startsAt: string, endsAt: string): string {
  const start = new Date(startsAt);
  const end = new Date(endsAt);
  if (localYmd(start) === localYmd(end))
    return `${formatDay(startsAt)} · ${formatClock(startsAt)}–${formatClock(endsAt)}`;
  return `${formatDay(startsAt)} ${formatClock(startsAt)} – ${formatDay(endsAt)} ${formatClock(endsAt)}`;
}

/**
 * A local day and time ("YYYY-MM-DD", "HH:mm") as RFC 3339 with the viewer's
 * own UTC offset ("2026-12-07T09:00:00+05:30"), never converted to UTC: the
 * API checks the timetable against this local day and time. Undefined for a
 * day or time that does not exist.
 */
export function localOffsetISO(ymd: string, hm: string): string | undefined {
  const day = parseYmd(ymd);
  const time = /^(\d{2}):(\d{2})$/.exec(hm);
  if (!day || !time) return undefined;
  const [year, month, dom] = day;
  const [hour, minute] = [Number(time[1]), Number(time[2])];
  if (hour > 23 || minute > 59) return undefined;
  const d = new Date(year, month - 1, dom, hour, minute, 0, 0);
  if (
    d.getFullYear() !== year ||
    d.getMonth() !== month - 1 ||
    d.getDate() !== dom ||
    d.getHours() !== hour ||
    d.getMinutes() !== minute
  )
    return undefined;
  const offset = -d.getTimezoneOffset();
  const sign = offset >= 0 ? "+" : "-";
  const abs = Math.abs(offset);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${ymd}T${hm}:00${sign}${pad(Math.floor(abs / 60))}:${pad(abs % 60)}`;
}

/** The first instant of a local day plus some days, as RFC 3339 (UTC). */
export function dayStartISO(ymd: string, plusDays = 0): string | undefined {
  const day = parseYmd(ymd);
  if (!day) return undefined;
  const d = new Date(day[0], day[1] - 1, day[2] + plusDays, 0, 0, 0, 0);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

/** A failed save's conflicts, from a 409's {"error", "conflicts"} body. */
export function conflictsFromError(err: unknown): ConflictItem[] | null {
  const message = err instanceof Error ? err.message : String(err);
  if (!/^API Error 409\b/.test(message)) return null;
  const match = message.match(/\{.*\}/s);
  if (!match) return null;
  try {
    const body = JSON.parse(match[0]) as { conflicts?: ConflictItem[] };
    return Array.isArray(body.conflicts) ? body.conflicts : null;
  } catch {
    return null;
  }
}

/** Whether a booking has started by now. */
export function hasStarted(item: Pick<ScheduledEventItem, "starts_at">) {
  return Date.parse(item.starts_at) <= Date.now();
}

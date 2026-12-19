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
 * Every scheduling query, of both modules, starts with this key, so one
 * invalidation after a booking or venue change refreshes the schedules, the
 * boards, availability and the exam summary (an exam and an event share
 * rooms). List keys hold the institution at index 2 (see
 * sameInstitutionPlaceholder); a module's own keys name it ("exams",
 * "events").
 */
export const SCHEDULES_KEY = ["schedules"] as const;

type DomainKey = "exams" | "events";

export const scheduleKeys = {
  all: SCHEDULES_KEY,
  my: (
    institutionId: number | undefined,
    domain: DomainKey,
    filters: unknown,
  ) => [...SCHEDULES_KEY, "my", institutionId, domain, filters] as const,
  board: (
    institutionId: number | undefined,
    domain: DomainKey,
    filters: unknown,
  ) => [...SCHEDULES_KEY, "board", institutionId, domain, filters] as const,
  detail: (institutionId: number | undefined, domain: DomainKey, id: number) =>
    [...SCHEDULES_KEY, "detail", institutionId, domain, id] as const,
  venues: (
    institutionId: number | undefined,
    domain: DomainKey,
    status: string,
  ) => [...SCHEDULES_KEY, "venues", institutionId, domain, status] as const,
  availability: (
    institutionId: number | undefined,
    domain: DomainKey,
    from: string,
    to: string,
  ) =>
    [
      ...SCHEDULES_KEY,
      "availability",
      institutionId,
      domain,
      from,
      to,
    ] as const,
  options: (
    institutionId: number | undefined,
    domain: DomainKey,
    q: string,
    courseId: number | undefined,
  ) =>
    [...SCHEDULES_KEY, "options", institutionId, domain, q, courseId] as const,
  conflicts: (
    institutionId: number | undefined,
    domain: DomainKey,
    input: unknown,
  ) => [...SCHEDULES_KEY, "conflicts", institutionId, domain, input] as const,
  summary: (
    institutionId: number | undefined,
    offsetMinutes: number,
    wardId: number | undefined,
  ) =>
    [
      ...SCHEDULES_KEY,
      "summary",
      institutionId,
      offsetMinutes,
      wardId,
    ] as const,
};

export const EVENT_TYPE_LABELS: Record<EventType, string> = {
  test: "Test",
  exam: "Exam",
  event: "Event",
};

/** A type's name in full, for the exams page's chips. */
export const EVENT_TYPE_TITLES: Record<EventType, string> = {
  test: "Unit Test",
  exam: "Examination",
  event: "Campus Event",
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

/** A booking's length: "45m", "2h", "2h 30m", "1d 3h". */
export function formatDuration(startsAt: string, endsAt: string): string {
  const minutes = Math.max(
    0,
    Math.round((Date.parse(endsAt) - Date.parse(startsAt)) / 60_000),
  );
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const mins = minutes % 60;
  const parts = [
    days && `${days}d`,
    hours && `${hours}h`,
    mins && !days && `${mins}m`,
  ].filter(Boolean);
  return parts.length ? parts.join(" ") : "0m";
}

/** How soon a booking is, as a chip shows it. */
export type CountdownTone = "live" | "soon" | "later" | "past" | "muted";

/**
 * A booking's status as a countdown, in the viewer's days: "Live now",
 * "Today", "Tomorrow", "In 3 days", "In 2 weeks", "Ended"; drafts,
 * cancelled and completed bookings say so.
 */
export function countdown(
  item: Pick<ScheduledEventItem, "starts_at" | "ends_at" | "status">,
  now: Date = new Date(),
): { label: string; tone: CountdownTone } {
  if (item.status !== "scheduled")
    return { label: STATUS_LABELS[item.status], tone: "muted" };
  const start = Date.parse(item.starts_at);
  const end = Date.parse(item.ends_at);
  const at = now.getTime();
  if (at >= end) return { label: "Ended", tone: "past" };
  if (at >= start) return { label: "Live now", tone: "live" };
  const day = (d: Date) =>
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86_400_000;
  const days = day(new Date(start)) - day(now);
  if (days <= 0) return { label: "Today", tone: "soon" };
  if (days === 1) return { label: "Tomorrow", tone: "soon" };
  if (days < 14) return { label: `In ${days} days`, tone: "later" };
  return { label: `In ${Math.floor(days / 7)} weeks`, tone: "later" };
}

/** Bookings grouped by the viewer's local day of their start, in order. */
export function groupByDay<T extends Pick<ScheduledEventItem, "starts_at">>(
  items: readonly T[],
): { day: string; label: string; items: T[] }[] {
  const out: { day: string; label: string; items: T[] }[] = [];
  for (const it of items) {
    const day = localYmd(new Date(it.starts_at));
    if (out.at(-1)?.day !== day)
      out.push({ day, label: formatDay(it.starts_at), items: [] });
    out.at(-1)!.items.push(it);
  }
  return out;
}

/** The viewer's UTC offset in minutes east, as the API takes it. */
export function viewerOffsetMinutes(at: Date = new Date()): number {
  return -at.getTimezoneOffset();
}

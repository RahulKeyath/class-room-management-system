import type { FeaturePath } from "@/modules/dashboard/feature-catalog";
import {
  isStaffAttendanceTab,
  type StaffAttendanceTab,
} from "@/modules/staff-attendance/lib";
import type {
  AnnouncementCategory,
  AnnouncementItem,
  AnnouncementKind,
  AnnouncementPriority,
  AnnouncementState,
  AudienceType,
  NotificationItem,
  RecipientGroup,
  TargetRef,
} from "@/lib/api";

/**
 * Every query of the feed and the bell starts with this key, so one
 * invalidation (after any change made anywhere: router.tsx) refreshes both.
 */
export const NOTIFICATIONS_KEY = ["notifications"] as const;

export const notificationKeys = {
  unread: (institutionId: number | undefined) =>
    [...NOTIFICATIONS_KEY, "unread-count", institutionId] as const,
  feed: (institutionId: number | undefined, filters: unknown) =>
    [...NOTIFICATIONS_KEY, "feed", institutionId, filters] as const,
  latest: (institutionId: number | undefined) =>
    [...NOTIFICATIONS_KEY, "latest", institutionId] as const,
};

export const broadcastKeys = {
  all: ["announcements"] as const,
  list: (institutionId: number | undefined, filters: unknown) =>
    ["announcements", "list", institutionId, filters] as const,
  detail: (institutionId: number | undefined, id: number) =>
    ["announcements", "detail", institutionId, id] as const,
  targets: (institutionId: number | undefined, q: string) =>
    ["announcements", "targets", institutionId, q] as const,
};

/**
 * A list's placeholderData: while a new search, tab or date range loads, the
 * last results stay on screen (no skeleton, no jump) — but only the same
 * institution's. Every list key holds the institution at index 2
 * (notificationKeys.feed and .latest, broadcastKeys.list), so another
 * tenant's results are never shown for this one's.
 */
export function sameInstitutionPlaceholder<TData>(
  institutionId: number | undefined,
) {
  return (
    previousData: TData | undefined,
    previousQuery: { queryKey: readonly unknown[] } | undefined,
  ): TData | undefined =>
    previousQuery?.queryKey[2] === institutionId ? previousData : undefined;
}

/** The bell's badge: nothing at zero, "99+" past 99 or when the API capped it. */
export function badgeLabel(count: number, capped: boolean): string | null {
  if (count <= 0 && !capped) return null;
  return capped || count > 99 ? "99+" : String(count);
}

export const KIND_LABELS: Record<AnnouncementKind, string> = {
  announcement: "Announcement",
  result_release: "Results",
  attendance_alert: "Attendance alert",
  system: "System",
};

export const CATEGORY_LABELS: Record<AnnouncementCategory, string> = {
  general: "General",
  academic: "Academic",
  exam: "Exams",
  attendance: "Attendance",
  event: "Event",
  urgent: "Urgent",
};

export const PRIORITY_LABELS: Record<AnnouncementPriority, string> = {
  normal: "Normal",
  important: "Important",
  urgent: "Urgent",
};

export const PRIORITY_CLASSES: Record<AnnouncementPriority, string> = {
  normal: "bg-muted text-muted-foreground border-border",
  important:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  urgent: "bg-rose-600 text-white border-rose-600",
};

export const STATE_LABELS: Record<AnnouncementState, string> = {
  draft: "Draft",
  scheduled: "Scheduled",
  published: "Live",
  expired: "Expired",
  archived: "Archived",
};

export const STATE_CLASSES: Record<AnnouncementState, string> = {
  draft: "bg-muted text-muted-foreground border-border",
  scheduled: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  published:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  expired: "bg-muted text-muted-foreground border-border",
  archived: "bg-muted text-muted-foreground border-border line-through",
};

export const AUDIENCE_LABELS: Record<AudienceType, string> = {
  school: "Whole school",
  roles: "Roles",
  grades: "Grades",
  sections: "Sections",
  individuals: "Specific people",
};

export const RECIPIENT_LABELS: Record<RecipientGroup, string> = {
  students_and_parents: "Students & parents",
  students: "Students only",
  parents: "Parents only",
  all: "Everyone",
};

/** Which recipient groups an audience may reach, its default first (as the API). */
export const RECIPIENTS_FOR: Record<AudienceType, RecipientGroup[]> = {
  school: ["students_and_parents", "students", "parents", "all"],
  roles: ["all"],
  grades: ["students_and_parents", "students", "parents"],
  sections: ["students_and_parents", "students", "parents"],
  individuals: ["students_and_parents", "students", "parents", "all"],
};

/** "Whole school · Everyone", "Grade 10-A, Grade 10-B · Parents only" */
export function audienceSummary(
  item: Pick<AnnouncementItem, "audience_type" | "recipient_group"> & {
    targets?: TargetRef[];
  },
): string {
  const group = RECIPIENT_LABELS[item.recipient_group];
  if (item.audience_type === "school") return `Whole school · ${group}`;
  const targets = item.targets ?? [];
  const names = targets
    .slice(0, 3)
    .map((t) => t.label || `#${t.id}`)
    .join(", ");
  const more = targets.length > 3 ? ` +${targets.length - 3}` : "";
  const who = names ? `${names}${more}` : AUDIENCE_LABELS[item.audience_type];
  return item.audience_type === "roles" ? who : `${who} · ${group}`;
}

/** The pages of the portal an item may link to, with their call to action. */
const LINKS: Partial<Record<FeaturePath, string>> = {
  "/results": "Open Results",
  "/attendance": "Open Attendance",
  "/timetable": "Open Timetable",
  "/syllabus": "Open Syllabus",
  "/schedules": "Open Events",
  "/exams": "Open Exams",
  "/homework": "Open Homework",
  "/staff-attendance": "Open Staff Attendance",
};

/** The search a deep link opens its page with: one item of it, by id. */
export type DeepLinkSearch =
  | { event: number }
  | { assignment: number }
  | { resource: number }
  | { leave: number }
  | { tab: StaffAttendanceTab };

// The links with a query, each exactly one positive id: an exam's alert
// opens that exam, a homework alert its assignment, a resource's alert it
const QUERY_LINKS: readonly {
  pattern: RegExp;
  to: FeaturePath;
  key: "event" | "assignment" | "resource" | "leave";
}[] = [
  { pattern: /^\/exams\?event=([1-9]\d{0,15})$/, to: "/exams", key: "event" },
  {
    pattern: /^\/homework\?assignment=([1-9]\d{0,15})$/,
    to: "/homework",
    key: "assignment",
  },
  {
    pattern: /^\/homework\?resource=([1-9]\d{0,15})$/,
    to: "/homework",
    key: "resource",
  },
  {
    pattern: /^\/staff-attendance\?leave=([1-9]\d{0,15})$/,
    to: "/staff-attendance",
    key: "leave",
  },
];

// A staff attendance alert may open one of the page's tabs (a substitute's
// duties): exactly one of its known tabs, nothing else
const TAB_LINK = /^\/staff-attendance\?tab=([a-z]+)$/;

/**
 * An item's deep link, only ever to a known page of the portal, or to one
 * item of a page: an exam ("/exams?event=<id>"), an assignment
 * ("/homework?assignment=<id>"), a resource ("/homework?resource=<id>"), a
 * staff leave request ("/staff-attendance?leave=<id>") or a tab of the staff
 * attendance page ("/staff-attendance?tab=coverages"), exactly so (each page
 * itself checks the account may see it). Whether the
 * account may open the page is the caller's to check (canOpen).
 */
export function deepLink(item: Pick<NotificationItem, "link_path">): {
  to: FeaturePath;
  search?: DeepLinkSearch;
  label: string;
} | null {
  for (const { pattern, to, key } of QUERY_LINKS) {
    const m = pattern.exec(item.link_path);
    if (!m) continue;
    const id = Number(m[1]);
    if (!Number.isSafeInteger(id)) return null;
    return {
      to,
      search: { [key]: id } as DeepLinkSearch,
      label: LINKS[to]!,
    };
  }
  const tab = TAB_LINK.exec(item.link_path)?.[1];
  if (tab !== undefined) {
    if (!isStaffAttendanceTab(tab)) return null;
    return {
      to: "/staff-attendance",
      search: { tab },
      label: LINKS["/staff-attendance"]!,
    };
  }
  if (!Object.hasOwn(LINKS, item.link_path)) return null;
  const to = item.link_path as FeaturePath;
  return { to, label: LINKS[to]! };
}

/** The newest publish time among loaded items, as the API sent it. */
export function latestPublishAt(
  items: Pick<NotificationItem, "publish_at">[],
): string | undefined {
  let latest: string | undefined;
  let latestMs = -Infinity;
  for (const it of items) {
    const ms = Date.parse(it.publish_at);
    if (ms > latestMs) {
      latestMs = ms;
      latest = it.publish_at;
    }
  }
  return latest;
}

/**
 * What "mark all as read" sends as up_to: the newest of the loaded items and
 * the server's newest unread item (the bell's latest_unread_at), so items a
 * view has not loaded (crowded out by pinned ones, or on a later page) are
 * read too, while anything published after stays unread.
 */
export function markAllUpTo(
  items: Pick<NotificationItem, "publish_at">[],
  latestUnreadAt: string | undefined,
): string | undefined {
  return latestPublishAt(
    latestUnreadAt ? [...items, { publish_at: latestUnreadAt }] : items,
  );
}

const RELATIVE = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });

/** "5 minutes ago", "yesterday", or a date past a week. */
export function relativeTime(iso: string, now = new Date()): string {
  const seconds = Math.round((new Date(iso).getTime() - now.getTime()) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 45) return "just now";
  if (abs < 3600) return RELATIVE.format(Math.round(seconds / 60), "minute");
  if (abs < 86_400) return RELATIVE.format(Math.round(seconds / 3600), "hour");
  if (abs < 86_400 * 7)
    return RELATIVE.format(Math.round(seconds / 86_400), "day");
  return new Date(iso).toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

/** The full time, in the viewer's zone. */
export function localTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

/** A datetime-local input's value ("YYYY-MM-DDTHH:mm", local) for an instant. */
export function toLocalInput(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** The instant a datetime-local value names in the viewer's zone, or undefined. */
export function fromLocalInput(value: string): string | undefined {
  if (!value) return undefined;
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

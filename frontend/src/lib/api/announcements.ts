import { fetchAPI, queryString } from "./client";

/* ── Announcements & notifications (matching backend/internal/announcements) ── */

export const ANNOUNCEMENT_KINDS = [
  "announcement",
  "result_release",
  "attendance_alert",
  "system",
] as const;
export type AnnouncementKind = (typeof ANNOUNCEMENT_KINDS)[number];

export const ANNOUNCEMENT_CATEGORIES = [
  "general",
  "academic",
  "exam",
  "attendance",
  "event",
  "urgent",
] as const;
export type AnnouncementCategory = (typeof ANNOUNCEMENT_CATEGORIES)[number];

export const ANNOUNCEMENT_PRIORITIES = [
  "normal",
  "important",
  "urgent",
] as const;
export type AnnouncementPriority = (typeof ANNOUNCEMENT_PRIORITIES)[number];

export const AUDIENCE_TYPES = [
  "school",
  "roles",
  "grades",
  "sections",
  "individuals",
] as const;
export type AudienceType = (typeof AUDIENCE_TYPES)[number];

export const RECIPIENT_GROUPS = [
  "students_and_parents",
  "students",
  "parents",
  "all",
] as const;
export type RecipientGroup = (typeof RECIPIENT_GROUPS)[number];

export type TargetType = "grade" | "section" | "role" | "student" | "user";

/** A broadcast's status as it stands now. */
export type AnnouncementState =
  | "draft"
  | "scheduled"
  | "published"
  | "expired"
  | "archived";

/** What the studio filters by: every state. */
export type AnnouncementStateFilter = AnnouncementState;

/** One selector of a broadcast: a grade, section, role, student or account. */
export interface TargetRef {
  type: TargetType;
  id: number;
  /** Its name, in responses */
  label?: string;
}

/** One item of the signed-in account's feed. Title and body are plain text. */
export interface NotificationItem {
  id: number;
  kind: AnnouncementKind;
  category: AnnouncementCategory;
  priority: AnnouncementPriority;
  title: string;
  body: string;
  audience_type: AudienceType;
  recipient_group: RecipientGroup;
  pinned: boolean;
  /** RFC 3339, to the millisecond; sent back as-is in mark-all-read's up_to */
  publish_at: string;
  expires_at: string | null;
  /** A page of the portal the item is about, e.g. "/results"; "" for none */
  link_path: string;
  author_name: string;
  is_read: boolean;
  read_at: string | null;
}

/** A page of the feed: pinned first, then newest. */
export interface NotificationPage {
  items: NotificationItem[];
  next_cursor?: string;
  has_more: boolean;
}

/** The bell's figure; capped means at least 100 ("99+"). */
export interface UnreadCountResponse {
  count: number;
  capped: boolean;
  /**
   * The newest unread item's publish_at, absent with none: marking all read
   * up to it reads everything counted, however little of it is loaded.
   */
  latest_unread_at?: string;
}

/** A broadcast as the studio shows it. */
export interface AnnouncementItem {
  id: number;
  kind: AnnouncementKind;
  category: AnnouncementCategory;
  priority: AnnouncementPriority;
  title: string;
  body: string;
  audience_type: AudienceType;
  recipient_group: RecipientGroup;
  targets: TargetRef[];
  pinned: boolean;
  status: "draft" | "published" | "archived";
  state: AnnouncementState;
  publish_at: string;
  expires_at: string | null;
  archived_at: string | null;
  created_at: string;
  updated_at: string;
  author_user_id: number | null;
  author_name: string;
  /** Whether the signed-in account may edit or archive it */
  can_edit: boolean;
  /** How many recipients opened it, on a single broadcast's detail only */
  read_count?: number;
}

export interface AnnouncementPage {
  items: AnnouncementItem[];
  next_cursor?: string;
  has_more: boolean;
}

/** A broadcast as written; updates replace every field. */
export interface AnnouncementInput {
  title: string;
  body: string;
  category: AnnouncementCategory;
  priority: AnnouncementPriority;
  audience_type: AudienceType;
  recipient_group: RecipientGroup;
  targets: Pick<TargetRef, "type" | "id">[];
  pinned: boolean;
  status: "draft" | "published";
  /** RFC 3339; absent publishes now */
  publish_at?: string;
  expires_at?: string;
}

/** Something a broadcast may be addressed to. */
export interface TargetOption {
  type: TargetType;
  id: number;
  label: string;
  detail: string;
}

/**
 * What the composer offers: "institution" scope (announcements.manage) is
 * everything; "teaching" the sections and students the account teaches.
 * Students and users are the matches of a search of two characters or more.
 */
export interface TargetCatalogResponse {
  scope: "institution" | "teaching";
  grades: TargetOption[];
  sections: TargetOption[];
  roles: TargetOption[];
  students: TargetOption[];
  users: TargetOption[];
}

export interface NotificationParams {
  /** "pinned" (the default) puts pinned items first; "recent" is newest first */
  sort?: "pinned" | "recent";
  unread?: boolean;
  /** A kind, or "alerts" for every automated kind */
  kind?: AnnouncementKind | "alerts";
  category?: AnnouncementCategory;
  q?: string;
  /** RFC 3339: only items published at or after it */
  from?: string;
  /** RFC 3339: only items published at or before it */
  to?: string;
  cursor?: string;
  /** 1 to 50; 20 by default */
  limit?: number;
}

export interface BroadcastParams {
  state?: AnnouncementStateFilter;
  category?: AnnouncementCategory;
  audience_type?: AudienceType;
  q?: string;
  /** RFC 3339: only broadcasts whose publish_at is at or after it */
  from?: string;
  /** RFC 3339: only broadcasts whose publish_at is at or before it */
  to?: string;
  cursor?: string;
  limit?: number;
}

const withQuery = (path: string, params: Record<string, unknown>) => {
  const qs = queryString(
    Object.fromEntries(
      Object.entries(params).map(([k, v]) => [
        k,
        typeof v === "boolean" ? (v ? "true" : undefined) : (v as string),
      ]),
    ),
  );
  return qs ? `${path}?${qs}` : path;
};

const json = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
});

export const announcementsApi = {
  // The signed-in account's feed and bell
  getNotifications: (p: NotificationParams = {}) =>
    fetchAPI<NotificationPage>(withQuery("/api/v1/notifications", { ...p })),
  getUnreadNotificationCount: () =>
    fetchAPI<UnreadCountResponse>("/api/v1/notifications/unread-count"),
  markNotificationRead: (id: number) =>
    fetchAPI<null>(`/api/v1/notifications/${id}/read`, json("POST")),
  /** Unread again, even behind a "mark all as read", until opened or marked read again */
  markNotificationUnread: (id: number) =>
    fetchAPI<null>(`/api/v1/notifications/${id}/unread`, json("POST")),
  /** Marks read every item published up to upTo (an item's publish_at, as sent) */
  markAllNotificationsRead: (upTo?: string) =>
    fetchAPI<{ read_all_before: string }>(
      "/api/v1/notifications/read-all",
      json("POST", upTo ? { up_to: upTo } : {}),
    ),

  // The broadcast studio
  getBroadcasts: (p: BroadcastParams = {}) =>
    fetchAPI<AnnouncementPage>(withQuery("/api/v1/announcements", { ...p })),
  getBroadcast: (id: number) =>
    fetchAPI<AnnouncementItem>(`/api/v1/announcements/${id}`),
  getAnnouncementTargets: (q = "") =>
    fetchAPI<TargetCatalogResponse>(
      withQuery("/api/v1/announcements/targets", { q }),
    ),
  createBroadcast: (input: AnnouncementInput) =>
    fetchAPI<AnnouncementItem>("/api/v1/announcements", json("POST", input)),
  updateBroadcast: (id: number, input: AnnouncementInput) =>
    fetchAPI<AnnouncementItem>(
      `/api/v1/announcements/${id}`,
      json("PUT", input),
    ),
  archiveBroadcast: (id: number) =>
    fetchAPI<AnnouncementItem>(
      `/api/v1/announcements/${id}/archive`,
      json("POST"),
    ),
};

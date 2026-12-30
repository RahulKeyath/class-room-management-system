import { fetchAPI, fetchFile, queryString } from "./client";

/* ── Audit trail (matching backend/internal/audit) ───────── */

export const AUDIT_CATEGORIES = [
  "auth",
  "access",
  "staff",
  "students",
  "academics",
  "timetable",
  "attendance",
  "gradebook",
  "syllabus",
  "announcements",
  "scheduling",
  "homework",
  "staff_attendance",
  "system",
] as const;
export type AuditCategory = (typeof AUDIT_CATEGORIES)[number];

export const AUDIT_OUTCOMES = ["success", "failure", "denied"] as const;
export type AuditOutcome = (typeof AUDIT_OUTCOMES)[number];

export const AUDIT_SEVERITIES = ["info", "warning", "critical"] as const;
export type AuditSeverity = (typeof AUDIT_SEVERITIES)[number];

/** One event of the institution's audit trail. */
export interface AuditLogItem {
  id: number;
  /** RFC 3339, UTC */
  created_at: string;
  category: AuditCategory;
  /** "<resource>.<verb>", e.g. role.updated */
  action: string;
  outcome: AuditOutcome;
  severity: AuditSeverity;
  /** The account that acted; null for a failed sign-in or a deleted account */
  actor_user_id: number | null;
  actor_role_id: number | null;
  actor_role_slug: string;
  /** Who acted when there is no account to name, e.g. a failed sign-in's email */
  actor_identifier: string;
  actor_name: string;
  actor_email: string;
  resource_type: string;
  resource_id: string;
  resource_label: string;
  summary: string;
  /** What moved, by field: {from, to} or {added, removed}; secrets redacted */
  changes: Record<string, unknown>;
  metadata: Record<string, unknown>;
  request_id: string;
  ip_address: string;
  user_agent: string;
}

/** A page of events, newest first. */
export interface AuditLogPage {
  items: AuditLogItem[];
  /** Fetches the next (older) page; absent on the last */
  next_cursor?: string;
  has_more: boolean;
  /** The span the page was read over (RFC 3339) */
  window: { from: string; to: string };
}

/** The console's headline figures. */
export interface AuditStats {
  /** The window the totals cover */
  days: number;
  total_events: number;
  last_24h: number;
  failed_logins_24h: number;
  denied_requests_24h: number;
  /** Role and department changes over the window */
  access_changes_7d: number;
  critical_events_7d: number;
}

/** Filters a read or an export; every field optional. */
export interface AuditFilterParams {
  category?: AuditCategory;
  action?: string;
  outcome?: AuditOutcome;
  severity?: AuditSeverity;
  actor_user_id?: number;
  resource_type?: string;
  resource_id?: string;
  request_id?: string;
  q?: string;
  /** RFC 3339 or YYYY-MM-DD; the API defaults to the last 30 days */
  from?: string;
  to?: string;
}

export interface AuditPageParams extends AuditFilterParams {
  cursor?: string;
  /** 1 to 100; 50 by default */
  limit?: number;
}

/** A CSV export: capped at 10,000 events, and says when it was cut. */
export interface AuditExport {
  blob: Blob;
  filename: string;
  count: number;
  truncated: boolean;
}

const params = (p: AuditPageParams) => {
  const qs = queryString({ ...p });
  return qs ? `?${qs}` : "";
};

export const auditApi = {
  getAuditLogs: (p: AuditPageParams = {}) =>
    fetchAPI<AuditLogPage>(`/api/v1/audit-logs${params(p)}`),
  getAuditStats: (days?: number) =>
    fetchAPI<AuditStats>(
      `/api/v1/audit-logs/stats${days ? `?days=${days}` : ""}`,
    ),
  exportAuditLogsCsv: async (
    p: AuditFilterParams = {},
  ): Promise<AuditExport> => {
    const file = await fetchFile(
      `/api/v1/audit-logs/export${params(p)}`,
      "audit-log.csv",
    );
    return {
      blob: file.blob,
      filename: file.filename,
      count: Number(file.headers.get("X-Export-Count") ?? 0),
      truncated: file.headers.get("X-Export-Truncated") === "true",
    };
  },
};

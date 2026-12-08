import { fetchAPI, queryString } from "./client";
import type { AudienceType, RecipientGroup, TargetType } from "./announcements";

/* ── Tests, exams, events and venues (matching backend/internal/scheduling) ── */

export const EVENT_TYPES = ["test", "exam", "event"] as const;
export type EventType = (typeof EVENT_TYPES)[number];

export const SCHEDULE_STATUSES = [
  "draft",
  "scheduled",
  "cancelled",
  "completed",
] as const;
export type ScheduleStatus = (typeof SCHEDULE_STATUSES)[number];

export const VENUE_TYPES = [
  "classroom",
  "exam_hall",
  "lab",
  "auditorium",
  "ground",
  "library",
  "other",
] as const;
export type VenueType = (typeof VENUE_TYPES)[number];

export type VenueStatus = "active" | "inactive";

/** A classroom, exam hall, lab or campus area. */
export interface Venue {
  id: number;
  name: string;
  /** Upper-cased; matched against the timetable's room numbers */
  code: string;
  venue_type: VenueType;
  building: string;
  floor: string;
  capacity: number;
  notes: string;
  status: VenueStatus;
  created_at: string;
  updated_at: string;
}

/** A venue as written; updates replace every field. An empty code is derived from the name. */
export interface VenueInput {
  name: string;
  code?: string;
  venue_type: VenueType;
  building: string;
  floor: string;
  capacity: number;
  notes: string;
}

/** One confirmed booking of a venue. */
export interface VenueBooking {
  id: number;
  event_type: EventType;
  title: string;
  status: ScheduleStatus;
  starts_at: string;
  ends_at: string;
}

/** Every active venue with its confirmed bookings in [from, to). */
export interface VenueAvailability {
  from: string;
  to: string;
  venues: { venue: Venue; bookings: VenueBooking[] }[];
  /** More bookings fell in the window than were returned */
  truncated: boolean;
}

/** One selector of a booking. */
export interface ScheduleTargetRef {
  type: TargetType;
  id: number;
  label?: string;
}

/** A booking's venue. */
export interface VenueSummary {
  id: number;
  name: string;
  code: string;
  venue_type: VenueType;
  building: string;
  floor: string;
  capacity: number;
  status: VenueStatus;
}

/** A booked test, exam or event. */
export interface ScheduledEventItem {
  id: number;
  event_type: EventType;
  title: string;
  description: string;
  status: ScheduleStatus;
  /** RFC 3339 UTC, to the millisecond */
  starts_at: string;
  ends_at: string;
  /** The author's UTC offset when it was written */
  utc_offset_minutes: number;
  venue: VenueSummary;
  audience_type: AudienceType;
  recipient_group: RecipientGroup;
  targets: ScheduleTargetRef[];
  academic_term_id: number | null;
  course_id: number | null;
  course_name: string;
  assessment_id: number | null;
  assessment_title: string;
  supervisor_user_id: number | null;
  supervisor_name: string;
  created_by_user_id: number | null;
  created_by_name: string;
  cancelled_at: string | null;
  cancellation_reason: string;
  created_at: string;
  updated_at: string;
  /** Whether the signed-in account may edit, complete or cancel it */
  can_edit: boolean;
}

export interface ScheduledEventPage {
  items: ScheduledEventItem[];
  next_cursor?: string;
  has_more: boolean;
}

/** A guardian's ward, for the schedule's ward picker. */
export interface ScheduleWard {
  student_id: number;
  full_name: string;
  class_name: string;
}

/** A page of the account's own schedule, with a guardian's wards. */
export interface MySchedulePage extends ScheduledEventPage {
  wards: ScheduleWard[];
  ward_id: number | null;
}

/**
 * A booking as written; updates replace every field. Times are RFC 3339
 * with the author's own UTC offset (localOffsetISO), whose local day and
 * times the timetable is checked against.
 */
export interface ScheduleInput {
  event_type: EventType;
  title: string;
  description: string;
  venue_id: number;
  starts_at: string;
  ends_at: string;
  status: "draft" | "scheduled";
  audience_type: AudienceType;
  recipient_group: RecipientGroup;
  targets: Pick<ScheduleTargetRef, "type" | "id">[];
  course_id?: number | null;
  assessment_id?: number | null;
  supervisor_user_id?: number | null;
  /** Absent is true; a draft never notifies */
  notify_recipients?: boolean;
}

export type ConflictKind =
  | "venue"
  | "supervisor"
  | "audience"
  | "timetable"
  | "capacity";

/** One thing a booking runs into. */
export interface ConflictItem {
  conflict_kind: ConflictKind;
  blocking: boolean;
  message: string;
  event_id?: number;
  event_type?: EventType;
  title?: string;
  starts_at?: string;
  ends_at?: string;
  venue_name?: string;
  section_name?: string;
  course_name?: string;
  period_name?: string;
  /** A timetable class's local times, "HH:mm" */
  local_start?: string;
  local_end?: string;
}

/** What a booking would run into: refusals once confirmed, and warnings. */
export interface ConflictReport {
  blocking_conflicts: ConflictItem[];
  advisories: ConflictItem[];
  expected_headcount: number;
  venue_capacity: number;
}

export interface ScheduleOption {
  type: string;
  id: number;
  label: string;
  detail: string;
}

/**
 * What the composer offers: "institution" scope (scheduling.manage) is
 * everything; "teaching" the sections and students the account teaches,
 * supervised by itself. Students and users are a search's matches.
 */
export interface ScheduleOptionsResponse {
  scope: "institution" | "teaching";
  grades: ScheduleOption[];
  sections: ScheduleOption[];
  roles: ScheduleOption[];
  students: ScheduleOption[];
  users: ScheduleOption[];
  courses: ScheduleOption[];
  assessments: ScheduleOption[];
  supervisors: ScheduleOption[];
}

export interface ScheduleBoardParams {
  event_type?: EventType;
  status?: ScheduleStatus;
  venue_id?: number;
  course_id?: number;
  q?: string;
  /** RFC 3339: bookings ending after it */
  from?: string;
  /** RFC 3339: bookings starting before it */
  to?: string;
  cursor?: string;
  limit?: number;
}

export interface MyScheduleParams {
  event_type?: EventType;
  status?: ScheduleStatus;
  ward_id?: number;
  from?: string;
  to?: string;
  cursor?: string;
  limit?: number;
}

const withQuery = (path: string, params: object) => {
  const qs = queryString(params as Record<string, string | number | undefined>);
  return qs ? `${path}?${qs}` : path;
};

const json = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
});

export const schedulingApi = {
  getMySchedule: (p: MyScheduleParams = {}) =>
    fetchAPI<MySchedulePage>(withQuery("/api/v1/schedules/my", p)),
  getScheduleBoard: (p: ScheduleBoardParams = {}) =>
    fetchAPI<ScheduledEventPage>(withQuery("/api/v1/schedules", p)),
  getScheduledEvent: (id: number) =>
    fetchAPI<ScheduledEventItem>(`/api/v1/schedules/${id}`),
  getScheduleOptions: (q = "", courseId?: number) =>
    fetchAPI<ScheduleOptionsResponse>(
      withQuery("/api/v1/schedules/target-options", {
        q,
        course_id: courseId,
      }),
    ),
  checkScheduleConflicts: (
    input: ScheduleInput & { exclude_event_id?: number },
  ) =>
    fetchAPI<ConflictReport>(
      "/api/v1/schedules/check-conflicts",
      json("POST", input),
    ),
  createScheduledEvent: (input: ScheduleInput) =>
    fetchAPI<ScheduledEventItem>("/api/v1/schedules", json("POST", input)),
  updateScheduledEvent: (id: number, input: ScheduleInput) =>
    fetchAPI<ScheduledEventItem>(`/api/v1/schedules/${id}`, json("PUT", input)),
  /** Confirms a draft ("scheduled") or marks a held booking "completed" */
  setScheduledEventStatus: (
    id: number,
    status: "scheduled" | "completed",
    notifyRecipients = true,
  ) =>
    fetchAPI<ScheduledEventItem>(
      `/api/v1/schedules/${id}/status`,
      json("PATCH", { status, notify_recipients: notifyRecipients }),
    ),
  cancelScheduledEvent: (id: number, reason: string, notifyRecipients = true) =>
    fetchAPI<ScheduledEventItem>(
      `/api/v1/schedules/${id}/cancel`,
      json("POST", { reason, notify_recipients: notifyRecipients }),
    ),

  // Venues
  getVenues: (
    p: { status?: VenueStatus | "all"; venue_type?: VenueType } = {},
  ) => fetchAPI<{ venues: Venue[] }>(withQuery("/api/v1/schedules/venues", p)),
  getVenueAvailability: (from: string, to: string) =>
    fetchAPI<VenueAvailability>(
      withQuery("/api/v1/schedules/venues/availability", { from, to }),
    ),
  createVenue: (input: VenueInput) =>
    fetchAPI<Venue>("/api/v1/schedules/venues", json("POST", input)),
  updateVenue: (id: number, input: VenueInput) =>
    fetchAPI<Venue>(`/api/v1/schedules/venues/${id}`, json("PUT", input)),
  setVenueStatus: (id: number, status: VenueStatus) =>
    fetchAPI<Venue>(
      `/api/v1/schedules/venues/${id}/status`,
      json("PATCH", { status }),
    ),
};

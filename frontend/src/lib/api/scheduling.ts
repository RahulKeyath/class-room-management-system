import { fetchAPI, queryString } from "./client";
import type { AudienceType, RecipientGroup, TargetType } from "./announcements";

/*
 * ── Tests, exams, events and venues (matching backend/internal/scheduling) ──
 *
 * Two modules share one bookings table and its venues: examinations (tests
 * and exams, /api/v1/exams) and campus events (/api/v1/schedules, which
 * also manages the venues). Their routes are alike; each serves its own
 * types only.
 */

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

/**
 * One confirmed booking of a venue. One of the module the account does not
 * browse is redacted: its title only says it is reserved.
 */
export interface VenueBooking {
  id: number;
  event_type: EventType;
  title: string;
  status: ScheduleStatus;
  starts_at: string;
  ends_at: string;
  redacted?: boolean;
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
  /** Whether it may delete it for good (never once completed) */
  can_delete: boolean;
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
  /** The booking run into is of the other module: its title only says reserved */
  redacted?: boolean;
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
  /** An assessment's course, grade and section (if one section's) */
  course_id?: number;
  grade_id?: number;
  section_id?: number;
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

/**
 * GET /api/v1/exams/summary: the exams page's figures. "board" for accounts
 * that browse the examination board (the institution's, or a booker's own);
 * "self" for learners and guardians.
 */
export interface ExamSummary {
  role_scope: "board" | "self";
  upcoming_count: number;
  today_count: number;
  this_week_count: number;
  /** The board's drafts (the account's own unless managing); 0 for "self" */
  draft_count: number;
  completed_count: number;
  /** Venues today's sessions hold; 0 for "self" */
  halls_booked_today: number;
  /** The account's own next exam, under way or the next to start */
  next_exam?: ScheduledEventItem | null;
}

const withQuery = (path: string, params: object) => {
  const qs = queryString(params as Record<string, string | number | undefined>);
  return qs ? `${path}?${qs}` : path;
};

const json = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
});

/**
 * One module's booking endpoints, under its base path: the same calls for
 * exams and events, so neither duplicates the other's.
 */
function bookingEndpoints(base: "/api/v1/schedules" | "/api/v1/exams") {
  return {
    my: (p: MyScheduleParams = {}) =>
      fetchAPI<MySchedulePage>(withQuery(`${base}/my`, p)),
    board: (p: ScheduleBoardParams = {}) =>
      fetchAPI<ScheduledEventPage>(withQuery(base, p)),
    get: (id: number) => fetchAPI<ScheduledEventItem>(`${base}/${id}`),
    options: (q = "", courseId?: number) =>
      fetchAPI<ScheduleOptionsResponse>(
        withQuery(`${base}/target-options`, { q, course_id: courseId }),
      ),
    checkConflicts: (input: ScheduleInput & { exclude_event_id?: number }) =>
      fetchAPI<ConflictReport>(`${base}/check-conflicts`, json("POST", input)),
    create: (input: ScheduleInput) =>
      fetchAPI<ScheduledEventItem>(base, json("POST", input)),
    update: (id: number, input: ScheduleInput) =>
      fetchAPI<ScheduledEventItem>(`${base}/${id}`, json("PUT", input)),
    /** Confirms a draft ("scheduled") or marks a held booking "completed" */
    setStatus: (
      id: number,
      status: "scheduled" | "completed",
      notifyRecipients = true,
    ) =>
      fetchAPI<ScheduledEventItem>(
        `${base}/${id}/status`,
        json("PATCH", { status, notify_recipients: notifyRecipients }),
      ),
    cancel: (id: number, reason: string, notifyRecipients = true) =>
      fetchAPI<ScheduledEventItem>(
        `${base}/${id}/cancel`,
        json("POST", { reason, notify_recipients: notifyRecipients }),
      ),
    /** Deletes it for good (204); its alert is retracted */
    remove: (id: number) => fetchAPI<void>(`${base}/${id}`, json("DELETE")),
    venues: (
      p: { status?: VenueStatus | "all"; venue_type?: VenueType } = {},
    ) => fetchAPI<{ venues: Venue[] }>(withQuery(`${base}/venues`, p)),
    availability: (from: string, to: string) =>
      fetchAPI<VenueAvailability>(
        withQuery(`${base}/venues/availability`, { from, to }),
      ),
  };
}

const events = bookingEndpoints("/api/v1/schedules");
const exams = bookingEndpoints("/api/v1/exams");

export const schedulingApi = {
  // Campus events (/api/v1/schedules)
  getMySchedule: events.my,
  getScheduleBoard: events.board,
  getScheduledEvent: events.get,
  getScheduleOptions: events.options,
  checkScheduleConflicts: events.checkConflicts,
  createScheduledEvent: events.create,
  updateScheduledEvent: events.update,
  setScheduledEventStatus: events.setStatus,
  cancelScheduledEvent: events.cancel,
  deleteScheduledEvent: events.remove,

  // Venues: listed by either module, managed under /schedules
  getVenues: events.venues,
  getVenueAvailability: events.availability,
  createVenue: (input: VenueInput) =>
    fetchAPI<Venue>("/api/v1/schedules/venues", json("POST", input)),
  updateVenue: (id: number, input: VenueInput) =>
    fetchAPI<Venue>(`/api/v1/schedules/venues/${id}`, json("PUT", input)),
  setVenueStatus: (id: number, status: VenueStatus) =>
    fetchAPI<Venue>(
      `/api/v1/schedules/venues/${id}/status`,
      json("PATCH", { status }),
    ),

  // Tests and examinations (/api/v1/exams)
  getMyExams: exams.my,
  getExamBoard: exams.board,
  getExam: exams.get,
  getExamOptions: exams.options,
  checkExamConflicts: exams.checkConflicts,
  createExam: exams.create,
  updateExam: exams.update,
  setExamStatus: exams.setStatus,
  cancelExam: exams.cancel,
  deleteExam: exams.remove,
  getExamVenues: exams.venues,
  getExamVenueAvailability: exams.availability,
  /**
   * The exams page's figures, "today" being the viewer's day: its UTC
   * offset in minutes east (the negated Date.getTimezoneOffset()).
   */
  getExamSummary: (offsetMinutes: number, wardId?: number) =>
    fetchAPI<ExamSummary>(
      withQuery("/api/v1/exams/summary", {
        offset: offsetMinutes,
        ward_id: wardId,
      }),
    ),
};

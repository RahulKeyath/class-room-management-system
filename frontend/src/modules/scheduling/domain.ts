import { createContext, useContext } from "react";

import {
  api,
  type ConflictReport,
  type EventType,
  type MyScheduleParams,
  type MySchedulePage,
  type ScheduleBoardParams,
  type ScheduleInput,
  type ScheduleOptionsResponse,
  type ScheduledEventItem,
  type ScheduledEventPage,
  type Venue,
  type VenueAvailability,
} from "@/lib/api";
import type { Capability } from "@/lib/permissions";

/**
 * One module's calls. Each wraps `api` at call time (never captures its
 * functions), so tests that mock `api` reach every module.
 */
export interface BookingClient {
  my(p: MyScheduleParams): Promise<MySchedulePage>;
  board(p: ScheduleBoardParams): Promise<ScheduledEventPage>;
  get(id: number): Promise<ScheduledEventItem>;
  options(q: string, courseId?: number): Promise<ScheduleOptionsResponse>;
  checkConflicts(
    input: ScheduleInput & { exclude_event_id?: number },
  ): Promise<ConflictReport>;
  create(input: ScheduleInput): Promise<ScheduledEventItem>;
  update(id: number, input: ScheduleInput): Promise<ScheduledEventItem>;
  setStatus(
    id: number,
    status: "scheduled" | "completed",
    notify?: boolean,
  ): Promise<ScheduledEventItem>;
  cancel(
    id: number,
    reason: string,
    notify?: boolean,
  ): Promise<ScheduledEventItem>;
  remove(id: number): Promise<void>;
  venues(p?: { status?: "active" | "inactive" | "all" }): Promise<{
    venues: Venue[];
  }>;
  availability(from: string, to: string): Promise<VenueAvailability>;
}

/** What a module calls the things it books, in its own words. */
interface DomainCopy {
  /** "exam", "event": a booking, in a sentence */
  noun: string;
  /** "Exam", "Event": a booking, in a label */
  Noun: string;
  /** "tests and exams", "campus events" */
  plural: string;
  /** The supervisor's role: "Invigilator", "Person in charge" */
  supervisor: string;
  /** Starting a booking of a free venue: "Schedule in", "Book" (+ its name) */
  bookVenue: string;
  /** The same as a button: "Schedule in this hall", "Book this venue" */
  bookThisVenue: string;
  /** No clashes in the composer's preview */
  allClear: string;
  /** While the preview loads */
  checking: string;
  /** Confirming a draft */
  confirm: string;
  /** What deleting one for good does, in its confirmation */
  deleteWarning: string;
  /** Where a cancelled booking stays listed: "the date sheet", "schedules" */
  listedOn: string;
}

/**
 * A module of the scheduling engine: examinations (tests and exams, under
 * exams.*) or campus events (under scheduling.*). Both book the same venues,
 * so the board, schedule, composer, detail sheet and availability views are
 * one set of components, given the module they serve by context.
 */
export interface SchedulingDomain {
  key: "exams" | "events";
  /** The event types the module books (its type filter and composer) */
  types: readonly EventType[];
  client: BookingClient;
  caps: {
    mine: Capability;
    browse: Capability;
    book: Capability;
    manage: Capability;
  };
  copy: DomainCopy;
}

export const EVENTS_DOMAIN: SchedulingDomain = {
  key: "events",
  types: ["event"],
  client: {
    my: (p) => api.getMySchedule(p),
    board: (p) => api.getScheduleBoard(p),
    get: (id) => api.getScheduledEvent(id),
    options: (q, courseId) => api.getScheduleOptions(q, courseId),
    checkConflicts: (input) => api.checkScheduleConflicts(input),
    create: (input) => api.createScheduledEvent(input),
    update: (id, input) => api.updateScheduledEvent(id, input),
    setStatus: (id, status, notify) =>
      api.setScheduledEventStatus(id, status, notify),
    cancel: (id, reason, notify) =>
      api.cancelScheduledEvent(id, reason, notify),
    remove: (id) => api.deleteScheduledEvent(id),
    venues: (p) => api.getVenues(p),
    availability: (from, to) => api.getVenueAvailability(from, to),
  },
  caps: {
    mine: "viewMySchedule",
    browse: "browseSchedules",
    book: "bookSchedules",
    manage: "manageScheduling",
  },
  copy: {
    noun: "event",
    Noun: "Event",
    plural: "campus events",
    supervisor: "Person in charge",
    bookVenue: "Book",
    bookThisVenue: "Book this venue",
    allClear: "No clashes found.",
    checking: "Checking the venue, person in charge and timetable…",
    confirm: "Confirm booking",
    deleteWarning:
      "It is removed for good, its venue freed, and the notification sent for it is retracted at once. To tell everyone it is off, cancel it instead.",
    listedOn: "schedules",
  },
};

export const EXAMS_DOMAIN: SchedulingDomain = {
  key: "exams",
  types: ["exam", "test"],
  client: {
    my: (p) => api.getMyExams(p),
    board: (p) => api.getExamBoard(p),
    get: (id) => api.getExam(id),
    options: (q, courseId) => api.getExamOptions(q, courseId),
    checkConflicts: (input) => api.checkExamConflicts(input),
    create: (input) => api.createExam(input),
    update: (id, input) => api.updateExam(id, input),
    setStatus: (id, status, notify) => api.setExamStatus(id, status, notify),
    cancel: (id, reason, notify) => api.cancelExam(id, reason, notify),
    remove: (id) => api.deleteExam(id),
    venues: (p) => api.getExamVenues(p),
    availability: (from, to) => api.getExamVenueAvailability(from, to),
  },
  caps: {
    mine: "viewMyExams",
    browse: "browseExams",
    book: "bookExams",
    manage: "manageExams",
  },
  copy: {
    noun: "exam",
    Noun: "Exam",
    plural: "tests and exams",
    supervisor: "Invigilator",
    bookVenue: "Schedule in",
    bookThisVenue: "Schedule in this hall",
    allClear:
      "All clear: the hall, the invigilator and the students' timetables are free.",
    checking: "Checking the hall, invigilator and timetables…",
    confirm: "Publish & notify",
    deleteWarning:
      "It is removed for good, its hall freed, and published student and parent notifications are retracted immediately. To tell them it is off, cancel it instead.",
    listedOn: "the date sheet",
  },
};

/**
 * The module the scheduling components below a provider serve:
 * `<SchedulingDomainContext.Provider value={EXAMS_DOMAIN}>`. Events unless
 * provided.
 */
export const SchedulingDomainContext =
  createContext<SchedulingDomain>(EVENTS_DOMAIN);

/** The module the scheduling components serve. */
export function useSchedulingDomain(): SchedulingDomain {
  return useContext(SchedulingDomainContext);
}

import { fetchAPI } from "./client";

/* ── Timetable Types (Matching backend Go models) ────────── */
export interface TimetablePeriod {
  id: number;
  name: string;
  period_number: number;
  start_time: string; // "HH:MM"
  end_time: string; // "HH:MM"
  is_break: boolean;
  sort_order: number;
  scheduled_classes?: number; // classes booked into it across all terms; bell schedule listing only
}

export interface CreatePeriodPayload {
  name: string;
  period_number: number;
  start_time: string; // "HH:MM"
  end_time: string; // "HH:MM"
  is_break?: boolean;
  sort_order?: number; // defaults to period_number
}

// Periods are kept in the order of the clock, so sort_order is reassigned on save
export interface UpdatePeriodPayload {
  name: string;
  period_number: number;
  start_time: string; // "HH:MM"
  end_time: string; // "HH:MM"
  is_break: boolean;
  sort_order?: number;
}

// 1 = Monday … 7 = Sunday
export type DayOfWeek = 1 | 2 | 3 | 4 | 5 | 6 | 7;

export interface TimetableSlot {
  id: number;
  academic_term_id: number;
  section_id: number;
  day_of_week: DayOfWeek;
  period_id: number;
  period_name: string;
  period_number: number;
  start_time: string; // "HH:MM"
  end_time: string; // "HH:MM"
  course_id: number;
  course_name: string;
  course_code: string;
  teacher_id: number; // the teacher's user id
  teacher_name: string;
  teacher_email: string;
  class_name: string;
  section_name: string;
  grade_name: string;
  grade_code: string;
  room_number: string;
}

export interface TimetableWard {
  student_id: number;
  full_name: string;
  section_id: number | null;
  class_name: string | null;
}

export interface TimetableGrid {
  perspective: "section" | "teacher";
  term: { id: number; name: string; is_current: boolean };
  section?: {
    id: number;
    class_name: string;
    section_name: string;
    grade_name: string;
    grade_code: string;
    room_number: string;
  };
  teacher?: { id: number; full_name: string; email: string; title: string };
  wards?: TimetableWard[]; // parents only
  periods: TimetablePeriod[];
  slots: TimetableSlot[];
}

// One date laid out on the bell schedule. The term is the one whose dates cover
// the day; it is null, with no slots, when no term does.
export interface DayTimetableResponse {
  date: string; // "2026-11-20"
  day_of_week: DayOfWeek;
  day_name: string; // "Friday"
  is_today: boolean; // by the server's clock
  active_period_id?: number; // the period under way by the server's clock
  perspective: TimetableGrid["perspective"];
  term: TimetableGrid["term"] | null;
  section?: TimetableGrid["section"];
  teacher?: TimetableGrid["teacher"];
  wards?: TimetableWard[]; // parents only
  periods: TimetablePeriod[];
  slots: TimetableSlot[];
}

// The term is the section's; academic_term_id is only checked against it
export interface CreateSlotPayload {
  academic_term_id?: number;
  section_id: number;
  day_of_week: DayOfWeek;
  period_id: number;
  course_id: number;
  teacher_id: number;
  room_number?: string;
}

// The teacher and room are optional while the form is being filled in
export interface CheckConflictPayload {
  section_id: number;
  day_of_week: DayOfWeek;
  period_id: number;
  teacher_id?: number;
  room_number?: string;
  exclude_slot_id?: number; // the slot being edited
}

export interface TimetableConflict {
  kind: "section" | "teacher" | "room";
  slot_id: number;
  course_name: string;
  class_name: string;
  teacher_name: string;
  room_number: string;
  message: string;
}

export interface CheckConflictResult {
  teacher_busy: boolean;
  section_busy: boolean;
  room_busy: boolean;
  conflicts: TimetableConflict[];
}

export const timetableApi = {
  // Timetable endpoints (always scoped to the signed-in user's institution)
  getTimetablePeriods: () =>
    fetchAPI<TimetablePeriod[]>("/api/v1/timetable/periods"),
  createTimetablePeriod: (payload: CreatePeriodPayload) =>
    fetchAPI<TimetablePeriod>("/api/v1/timetable/periods", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateTimetablePeriod: (periodId: number, payload: UpdatePeriodPayload) =>
    fetchAPI<TimetablePeriod>(`/api/v1/timetable/periods/${periodId}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  // Refused while classes are booked into the period, unless force removes them too
  deleteTimetablePeriod: (periodId: number, force = false) =>
    fetchAPI<void>(
      `/api/v1/timetable/periods/${periodId}${force ? "?force=true" : ""}`,
      { method: "DELETE" },
    ),
  // One date ("YYYY-MM-DD") of a section's or a teacher's timetable
  getDayTimetable: (
    date: string,
    subject: { sectionId: number | string } | { teacherId: number | string },
  ) => {
    const search = new URLSearchParams({ date });
    if ("sectionId" in subject)
      search.set("section_id", String(subject.sectionId));
    else search.set("teacher_id", String(subject.teacherId));
    return fetchAPI<DayTimetableResponse>(`/api/v1/timetable/day?${search}`);
  },
  getMyDayTimetable: (date: string, studentId?: number) => {
    const search = new URLSearchParams({ date });
    if (studentId !== undefined) search.set("student_id", String(studentId));
    return fetchAPI<DayTimetableResponse>(`/api/v1/timetable/my/day?${search}`);
  },
  getTimetableBySection: (sectionId: number | string, termId?: number) =>
    fetchAPI<TimetableGrid>(
      termId !== undefined
        ? `/api/v1/timetable/section/${sectionId}?term_id=${termId}`
        : `/api/v1/timetable/section/${sectionId}`,
    ),
  // Teachers are addressed by their user id
  getTimetableByTeacher: (teacherId: number | string, termId?: number) =>
    fetchAPI<TimetableGrid>(
      termId !== undefined
        ? `/api/v1/timetable/teacher/${teacherId}?term_id=${termId}`
        : `/api/v1/timetable/teacher/${teacherId}`,
    ),
  // A parent picks a child with studentId, otherwise their first placed child is shown
  getMyTimetable: (termId?: number, studentId?: number) => {
    const search = new URLSearchParams();
    if (termId !== undefined) search.set("term_id", String(termId));
    if (studentId !== undefined) search.set("student_id", String(studentId));
    const query = search.toString();
    return fetchAPI<TimetableGrid>(
      query ? `/api/v1/timetable/my?${query}` : "/api/v1/timetable/my",
    );
  },
  createTimetableSlot: (payload: CreateSlotPayload) =>
    fetchAPI<TimetableSlot>("/api/v1/timetable/slots", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateTimetableSlot: (slotId: number | string, payload: CreateSlotPayload) =>
    fetchAPI<TimetableSlot>(`/api/v1/timetable/slots/${slotId}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  checkTimetableConflict: (payload: CheckConflictPayload) =>
    fetchAPI<CheckConflictResult>("/api/v1/timetable/check-conflict", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteTimetableSlot: (slotId: number | string) =>
    fetchAPI<void>(`/api/v1/timetable/slots/${slotId}`, {
      method: "DELETE",
    }),
};

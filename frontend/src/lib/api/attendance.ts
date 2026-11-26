import { fetchAPI, queryString } from "./client";

/* ── Attendance Types (Matching backend Go models) ────────── */
export type AttendanceStatus = "present" | "absent" | "late" | "excused";

// Tallies of a roster, section or the whole institution; unmarked students have no record
export interface AttendanceCounts {
  total: number;
  present: number;
  absent: number;
  late: number;
  excused: number;
  unmarked: number;
  attendance_rate: number | null; // present + late out of marked, as a percentage
}

export interface AttendanceSectionSummary {
  id: number;
  class_name: string;
  section_name: string;
  grade_name: string;
  room_number: string;
  term_id: number;
  term_name: string;
}

export interface AttendanceRosterStudent {
  student_id: number;
  admission_number: string;
  roll_number: string;
  full_name: string;
  email: string;
  attendance_id: number | null;
  status: AttendanceStatus | ""; // "" when unmarked
  remarks: string;
  marked_by_name: string | null;
  marked_at: string | null; // RFC 3339
}

// A section's active students with their attendance for a date and period,
// or for the day (homeroom) when period_id is null
export interface AttendanceRoster {
  section: AttendanceSectionSummary;
  date: string; // "YYYY-MM-DD"
  period_id: number | null;
  period_name?: string;
  is_marked: boolean;
  summary: AttendanceCounts;
  students: AttendanceRosterStudent[];
}

export interface BatchMarkItem {
  student_id: number;
  status: AttendanceStatus;
  remarks: string;
}

// Students left out of records are not changed
export interface BatchAttendanceRequest {
  section_id: number;
  date: string; // "YYYY-MM-DD", today or earlier
  period_id: number | null; // null = homeroom
  records: BatchMarkItem[];
}

export interface BatchAttendanceResponse {
  saved: number;
  roster: AttendanceRoster;
}

// The class a teacher can take attendance for now: the period under way on
// their timetable, or else the section they are class teacher of
export interface ActiveAttendanceSession {
  has_active_session: boolean;
  type?: "period" | "homeroom";
  date: string;
  section_id?: number;
  class_name?: string;
  section_name?: string;
  grade_name?: string;
  period_id?: number;
  period_name?: string;
  start_time?: string; // "HH:MM"
  end_time?: string; // "HH:MM"
  course_name?: string;
  room_number?: string;
}

export interface AttendanceStats extends AttendanceCounts {
  date: string;
  period_id: number | null;
}

export interface AttendanceTerm {
  id: number;
  name: string;
  is_current: boolean;
}

export interface SectionAttendanceStats extends AttendanceCounts {
  section_id: number;
  class_name: string;
  section_name: string;
  grade_name: string;
  room_number: string;
  class_teacher_name: string;
  is_marked: boolean;
}

// Teachers only get the sections they teach
export interface SectionAttendanceSummary {
  date: string;
  period_id: number | null;
  term: AttendanceTerm;
  sections: SectionAttendanceStats[];
}

export interface AtRiskStudent {
  student_id: number;
  admission_number: string;
  roll_number: string;
  full_name: string;
  class_name: string;
  section_name: string;
  total_days: number;
  absent_days: number;
  late_days: number;
  excused_days: number;
  attendance_percentage: number;
}

export interface AtRiskResponse {
  term: AttendanceTerm;
  students: AtRiskStudent[];
}

export interface AttendanceHistoryRecord {
  id: number;
  date: string;
  status: AttendanceStatus;
  remarks: string;
  period_id: number | null;
  period_name: string | null;
  course_name: string | null;
}

// One status per date: the homeroom record, or what the day's periods add up to
export interface AttendanceHistoryDay {
  date: string;
  status: AttendanceStatus;
  periods: number;
}

export interface AttendanceHistory {
  student: {
    id: number;
    full_name: string;
    admission_number: string;
    class_name: string;
  };
  wards?: {
    student_id: number;
    full_name: string;
    class_name: string | null;
  }[]; // parents only
  term: AttendanceTerm | null; // null when the whole history is shown
  summary: {
    days: number;
    present: number;
    absent: number;
    late: number;
    excused: number;
    attendance_rate: number | null;
    streak: number; // most recent days attended in a row
  };
  days: AttendanceHistoryDay[]; // oldest first
  records: AttendanceHistoryRecord[]; // newest first
}

export const attendanceApi = {
  // Attendance endpoints (always scoped to the signed-in user's institution).
  // A null or missing periodId means the day's homeroom attendance.
  getAttendanceRoster: (
    sectionId: number,
    date: string,
    periodId?: number | null,
  ) =>
    fetchAPI<AttendanceRoster>(
      `/api/v1/attendance/roster?${queryString({ section_id: sectionId, date, period_id: periodId })}`,
    ),
  saveAttendanceBatch: (payload: BatchAttendanceRequest) =>
    fetchAPI<BatchAttendanceResponse>("/api/v1/attendance/batch", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  getAttendanceStats: (date: string, periodId?: number | null) =>
    fetchAPI<AttendanceStats>(
      `/api/v1/attendance/stats?${queryString({ date, period_id: periodId })}`,
    ),
  getSectionAttendanceSummary: (
    date: string,
    periodId?: number | null,
    termId?: number,
  ) =>
    fetchAPI<SectionAttendanceSummary>(
      `/api/v1/attendance/sections?${queryString({ date, period_id: periodId, term_id: termId })}`,
    ),
  getActiveAttendanceSession: () =>
    fetchAPI<ActiveAttendanceSession>("/api/v1/attendance/active-session"),
  // A parent picks a child with studentId; faculty must name the student
  getMyAttendanceHistory: (studentId?: number, termId?: number) =>
    fetchAPI<AttendanceHistory>(
      `/api/v1/attendance/my?${queryString({ student_id: studentId, term_id: termId })}`,
    ),
  getAtRiskStudents: (termId?: number) =>
    fetchAPI<AtRiskResponse>(
      `/api/v1/attendance/at-risk?${queryString({ term_id: termId })}`,
    ),
};

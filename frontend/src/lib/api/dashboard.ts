import { fetchAPI, queryString } from "./client";
import type {
  ActiveAttendanceSession,
  AtRiskStudent,
  AttendanceHistory,
  AttendanceStats,
  AttendanceTerm,
  SectionAttendanceSummary,
} from "./attendance";
import type {
  Assessment,
  GradebookTerm,
  GradebookWard,
  InstitutionalAnalytics,
  PersonalTrendPoint,
  StudentTestItem,
  SubjectSelfInsight,
  TestFeedSummary,
} from "./gradebook";
import type { StaffStats } from "./staff";
import type { StudentStats } from "./students";
import type { DayTimetableResponse } from "./timetable";

/* ── Dashboard summary (matching backend/internal/dashboard/models.go) ──
 *
 * One request, and one database transaction, for every card of the signed-in
 * account's dashboard. Within a portal a card's field is null when its
 * figures could not be loaded (no current term, say); the others still are.
 */

export interface DashboardAtRisk {
  term: AttendanceTerm;
  students: AtRiskStudent[]; // lowest attendance first, at most 5
  total: number;
}

export interface DashboardGradeStanding {
  grade_id: number;
  grade_name: string;
  level_order: number;
  student_count: number;
  assessed_count: number;
  average_score: number;
  gpa: number;
  passing_rate: number;
}

export interface DashboardInstitutionalReport {
  term_id: number | null;
  term_name: string;
  overall_average: number;
  overall_gpa: number;
  overall_grade: string; // "" before any result
  total_students: number;
  assessed_students: number;
  passing_rate: number;
  grades: DashboardGradeStanding[]; // grades with students, lowest level first, at most 6
}

export type DashboardInstitutionalAnalytics = Pick<
  InstitutionalAnalytics,
  | "term_id"
  | "term_name"
  | "assessed_students"
  | "mastery_distribution"
  | "mastery_percentages"
  | "progression_trend"
>;

export interface DashboardSchool {
  student_stats: StudentStats | null;
  staff_stats: StaffStats | null;
  attendance_stats: AttendanceStats | null;
  sections_summary: SectionAttendanceSummary | null;
  at_risk: DashboardAtRisk | null;
  institutional_report: DashboardInstitutionalReport | null;
  institutional_analytics: DashboardInstitutionalAnalytics | null;
}

export interface DashboardTeacherAssessments {
  term: GradebookTerm;
  total: number;
  open: number; // draft and published: still to grade or publish
  draft: number;
  published: number;
  completed: number;
  graded: number; // with results recorded
  graded_average: number | null; // the mean of their class averages
  queue: Assessment[]; // open first, then completed, newest first; at most 5
  recent_graded: Assessment[]; // newest first, at most 8
}

export interface DashboardTeacher {
  active_session: ActiveAttendanceSession | null;
  my_day_timetable: DayTimetableResponse | null;
  sections_summary: SectionAttendanceSummary | null;
  assessments: DashboardTeacherAssessments | null;
}

export interface DashboardSubjectStanding {
  course_id: number;
  course_name: string;
  course_code: string;
  percentage: number;
  grade: string;
}

export interface DashboardReportCard {
  term_id: number | null;
  term_name: string;
  percentage: number;
  overall_grade: string; // "" before any result
  gpa: number;
  class_rank: number; // 0 when unranked
  rank_tied: boolean;
  rank_withheld: boolean;
  total_cohort: number;
  subject_count: number;
  graded_subject_count: number; // subjects with a standing, not every result excused
  subjects: DashboardSubjectStanding[]; // graded subjects, best first, at most 6
}

export interface DashboardPerformance {
  term_id: number | null;
  term_name: string;
  overall_average: number;
  growth_velocity: number;
  growth_months: number;
  target_milestone: string;
  progression_trend: PersonalTrendPoint[];
  subject_count: number;
  subject_insights: SubjectSelfInsight[]; // best first, at most 6
}

export interface DashboardTestFeed {
  term_id: number | null;
  term_name: string;
  summary: TestFeedSummary;
  // New results first, then other results, pending, upcoming; at most 5
  tests: StudentTestItem[];
}

export interface DashboardLearner {
  wards: GradebookWard[]; // a parent's children; empty for a student
  active_student_id: number;
  student_name: string;
  class_name: string;
  attendance_summary: AttendanceHistory["summary"] | null;
  report_card_summary: DashboardReportCard | null;
  performance_summary: DashboardPerformance | null;
  test_feed_summary: DashboardTestFeed | null;
  my_day_timetable: DayTimetableResponse | null;
}

export interface DashboardSummary {
  role: string;
  /** false when the account's role opens no card at all */
  supported: boolean;
  date: string;
  school?: DashboardSchool;
  teacher?: DashboardTeacher;
  learner?: DashboardLearner;
}

export const dashboardApi = {
  // student_id is a guardian's choice of ward; the API ignores it for a student
  getDashboardSummary: (params: { date: string; student_id?: number }) =>
    fetchAPI<DashboardSummary>(
      `/api/v1/dashboard/summary?${queryString(params)}`,
    ),
};

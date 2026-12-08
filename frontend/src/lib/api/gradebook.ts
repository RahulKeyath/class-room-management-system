import { fetchAPI, queryString } from "./client";

/**
 * Whose results a learner request is about: "self" is the account's own
 * student profile, or its linked ward, even for an account that also grades.
 */
export type GradebookScope = "self";

/* ── Gradebook Types (Matching backend Go models) ─────────── */
export type AssessmentType =
  | "exam"
  | "midterm"
  | "final"
  | "quiz"
  | "assignment"
  | "project";

export interface GradebookTerm {
  id: number;
  name: string;
}

// A section with the courses the caller may assess in it (teachers: those they teach)
export interface GradebookClass {
  section_id: number;
  class_name: string;
  section_name: string;
  grade_id: number;
  grade_name: string;
  courses: { id: number; name: string; code: string }[];
}

export interface GradebookClassesResponse {
  term: GradebookTerm;
  sections: GradebookClass[];
}

export interface Assessment {
  id: number;
  academic_term_id: number;
  grade_id: number;
  grade_name: string;
  section_id: number | null; // null = the whole grade
  class_name: string;
  section_name: string;
  course_id: number;
  course_name: string;
  course_code: string;
  title: string;
  assessment_type: AssessmentType;
  total_marks: number;
  passing_marks: number;
  weight_percentage: number;
  assessment_date: string; // "YYYY-MM-DD"
  status: AssessmentStatus;
  student_count: number;
  graded_count: number;
  average_percentage: number | null; // null until someone has sat it
}

// Who sees an assessment's results: a draft only faculty; a published one is
// on students' calendars with its marks withheld; completing it releases them
// to students and parents, report cards, ranks and analytics
export type AssessmentStatus = "draft" | "published" | "completed";

export interface AssessmentsResponse {
  term: GradebookTerm;
  assessments: Assessment[]; // newest first
}

export interface CreateAssessmentPayload {
  academic_term_id: number;
  grade_id: number;
  section_id: number | null; // null = every section of the grade
  course_id: number;
  title: string;
  assessment_type: AssessmentType;
  total_marks: number;
  passing_marks: number;
  weight_percentage: number;
  assessment_date: string; // "YYYY-MM-DD", inside the term
}

// What can change once an assessment is set; its class and course stay fixed
export type UpdateAssessmentPayload = Pick<
  CreateAssessmentPayload,
  | "title"
  | "assessment_type"
  | "total_marks"
  | "passing_marks"
  | "weight_percentage"
  | "assessment_date"
>;

export interface GradebookRosterStudent {
  student_id: number;
  admission_number: string;
  roll_number: string;
  full_name: string;
  class_name: string;
  result_id: number | null;
  marks_obtained: number | null;
  is_absent: boolean;
  is_excused: boolean; // an absence left out of the student's standing
  grade: string; // "" until graded, "AB" when absent, "EX" when excused
  passed: boolean | null; // null until a result, and for an excused absence
  remarks: string;
  graded_by_name: string | null;
  graded_at: string | null; // RFC 3339
}

// Percentages are of the students who sat it; null until someone has
export interface GradebookMetrics {
  total_students: number;
  graded: number;
  absent: number;
  pending: number;
  average: number | null;
  highest: number | null;
  lowest: number | null;
  passing_rate: number | null;
  grade_distribution: Record<string, number>;
}

export interface GradebookRoster {
  assessment: Assessment;
  term_name: string;
  metrics: GradebookMetrics;
  students: GradebookRosterStudent[];
}

// Marks are null for an absent student, or to clear a result. Only an absence can be excused.
export interface MarkEntryItem {
  student_id: number;
  marks_obtained: number | null;
  is_absent: boolean;
  is_excused: boolean;
  remarks: string;
}

// Students left out of marks are not changed
export interface SaveMarksPayload {
  assessment_id: number;
  marks: MarkEntryItem[];
}

export interface SaveMarksResponse {
  saved: number;
  roster: GradebookRoster;
}

export interface GradebookWard {
  student_id: number;
  full_name: string;
  class_name: string | null;
}

export interface AssessmentResult {
  assessment_id: number;
  title: string;
  assessment_type: AssessmentType;
  assessment_date: string;
  marks_obtained: number | null;
  total_marks: number;
  weight_percentage: number;
  is_absent: boolean;
  is_excused: boolean; // left out of the subject's standing
  grade: string;
  remarks: string;
}

// A course's percentage weighs each assessment by its weight; an absence
// counts as zero and an excused one is left out. A course excused throughout
// has no standing and is left out of the overall.
export interface SubjectResult {
  course_id: number;
  course_name: string;
  course_code: string;
  credits: number;
  marks_obtained: number;
  total_marks: number;
  percentage: number;
  grade: string;
  grade_point: number;
  passed: boolean;
  excused: boolean; // every result excused: no percentage or grade
  remarks: string; // the latest remark left on one of its assessments...
  remarks_assessment: string; // ...and which assessment that was
  assessments: AssessmentResult[]; // newest first
}

export interface StudentReportCard {
  student_id: number;
  student_name: string;
  admission_number: string;
  class_name: string;
  wards?: GradebookWard[]; // parents only
  term_id: number | null; // null when every term is shown
  term_name: string;
  total_marks: number;
  max_marks: number;
  percentage: number;
  overall_grade: string; // "" before any result
  gpa: number; // credit-weighted, 4.0 scale
  class_rank: number; // 0 when unranked
  rank_tied: boolean; // shared with another student
  rank_withheld: boolean; // unranked: sat under half the term's assessment weight, the rest excused
  total_cohort: number;
  subjects: SubjectResult[];
}

// Where a student's sitting of an assessment stands: pending is held by today
// with nothing recorded yet; upcoming is not held yet
// excused is an excused absence, left out of the student's standing; absent scores zero
export type EvaluationStatus =
  | "graded"
  | "pending"
  | "absent"
  | "excused"
  | "upcoming";

// Narrows a test feed: one evaluation status, or "recent" (published within the last 24 hours)
export type TestFeedFilter = EvaluationStatus | "recent";

export interface StudentTestItem {
  assessment_id: number;
  title: string;
  assessment_type: AssessmentType;
  assessment_date: string; // "YYYY-MM-DD"
  total_marks: number;
  passing_marks: number;
  weight_percentage: number;
  course_id: number;
  course_name: string;
  course_code: string;
  // Until released, students and parents see no result (it reads as pending);
  // faculty see it, to check before release
  results_released: boolean;
  result_id?: number;
  marks_obtained?: number;
  percentage?: number;
  is_absent: boolean;
  is_excused: boolean; // an absence left out of their standing
  grade: string; // "" until graded, "AB" when absent, "EX" when excused
  passed?: boolean; // false when absent; unset until a result, and when excused
  remarks: string;
  graded_at?: string; // RFC 3339
  graded_by_name?: string;
  evaluation_status: EvaluationStatus;
  is_recent: boolean; // published within the last 24 hours
}

// Counts every assessment of the feed's course, whatever the status filter
export interface TestFeedSummary {
  total_tests: number;
  graded_tests: number;
  pending_tests: number;
  absent_tests: number;
  excused_tests: number;
  upcoming_tests: number;
  new_this_week: number;
  // Mean percentage of graded tests and unexcused absences (scoring zero, as
  // on the report card); excused absences left out
  average_score?: number;
}

export interface StudentTestFeedResponse {
  // subject: a subject teacher, who sees only the courses they teach the
  // student (the report card and analytics are the class teacher's)
  access: "full" | "subject";
  student_id: number;
  student_name: string;
  admission_number: string;
  class_name: string;
  wards?: GradebookWard[]; // parents only
  term_id: number | null; // null when every term is shown
  term_name: string;
  summary: TestFeedSummary;
  tests: StudentTestItem[]; // newest first
}

export type MasteryTier =
  | "Foundational" // below 60%
  | "Developing" // 60–69%
  | "Proficient" // 70–79%
  | "Advanced" // 80–89%
  | "Mastery"; // 90%+

export interface SubjectSelfInsight {
  course_id: number;
  subject: string;
  code: string;
  score: number;
  mastery_tier: MasteryTier;
  score_volatility: number; // standard deviation in points; 0 until three results
  stability_label: string; // "Very Stable", "Moderate", "Fluctuating", or "Calibrating baseline (2 results)"
  assessments_count: number; // excused absences left out
  target_next_tier: MasteryTier | "Peak Mastery"; // Peak Mastery (100%) at Mastery
  points_to_next_tier: number; // 0 only at 100%
  attendance_rate: number | null; // late arrivals count as attended; null without records
  attendance_basis: "subject" | "daily" | ""; // daily = homeroom, when the subject has no period records
}

export interface ModalityPerformance {
  assessment_type: AssessmentType;
  assessment_count: number;
  average_score: number; // weighted; an absence counts as zero
  highest_score: number;
  learning_style: string; // "Continuous Builder", "Recall Sprinter", ...
}

export interface PersonalTrendPoint {
  label: string; // "Nov 2026"
  term: string;
  score: number;
  peak_score: number; // best single result of the month
}

// A student measured against fixed mastery bands and their own record, never their classmates'
export interface PerformanceAnalytics {
  student_id: number;
  student_name: string;
  class_name: string;
  wards?: GradebookWard[]; // parents only
  term_id: number | null;
  term_name: string;
  overall_average: number;
  growth_velocity: number; // points a month: the slope of the latest growth_months months
  growth_months: number; // at most 3; 0 until there are two months
  consistency_rating: "High Stability" | "Moderate" | "Fluctuating" | ""; // "" until a subject has three results
  consistency_score: number; // mean standard deviation, in points
  top_modality: AssessmentType | ""; // "" before any result
  top_modality_score: number;
  target_milestone: string; // "2.4 pts to Advanced Band in Mathematics"
  subject_insights: SubjectSelfInsight[];
  modality_breakdown: ModalityPerformance[]; // best first
  progression_trend: PersonalTrendPoint[]; // the term's months, oldest first
}

// School-wide reports (administrators and staff). Each student counts once, by
// the overall percentage and GPA on their report card; grades and sections are
// as students are placed now.
export interface SectionPerformanceSummary {
  section_id: number; // 0 for students in no section
  section_name: string;
  class_name: string;
  student_count: number;
  assessed_count: number;
  average_score: number; // of the assessed
}

export interface GradePerformanceSummary {
  grade_id: number;
  grade_name: string;
  level_order: number;
  student_count: number;
  assessed_count: number;
  average_score: number;
  gpa: number;
  passing_rate: number; // of the assessed, overall 50%+
  sections: SectionPerformanceSummary[];
}

export interface SubjectBenchmarkSummary {
  course_id: number;
  course_name: string;
  course_code: string;
  credits: number;
  student_count: number;
  average_score: number; // students' course percentages
  passing_rate: number; // reaching the course's weighted pass mark
  assessment_count: number; // released
  highest_score: number;
  lowest_score: number;
}

export interface InstitutionalReportCard {
  term_id: number | null; // null when every term is shown
  term_name: string;
  overall_average: number;
  overall_gpa: number;
  overall_grade: string; // "" before any result
  total_students: number;
  assessed_students: number;
  passing_rate: number;
  grade_distribution: Record<string, number>; // students by overall letter grade
  grades: GradePerformanceSummary[];
  subjects: SubjectBenchmarkSummary[];
}

export interface GradeMasterySummary {
  grade_id: number;
  grade_name: string;
  level_order: number;
  assessed_count: number;
  average_score: number;
  mastery_distribution: Record<MasteryTier, number>;
}

// A month of students' results: the mean of each student's weighted
// percentage that month, and the score the top tenth reached
export interface CohortTrendPoint {
  label: string; // "Nov 2026"
  average_score: number;
  top_decile_score: number;
  student_count: number;
}

export interface InstitutionalAnalytics {
  term_id: number | null;
  term_name: string;
  grade_id: number | null; // null for every grade
  grade_name: string;
  total_students: number;
  assessed_students: number;
  overall_average: number;
  mastery_distribution: Record<MasteryTier, number>; // students by band
  mastery_percentages: Record<MasteryTier, number>; // of the assessed
  grade_mastery: GradeMasterySummary[];
  modality_breakdown: ModalityPerformance[]; // best first
  progression_trend: CohortTrendPoint[]; // oldest first
  consistency_rating: "High Stability" | "Moderate" | "Fluctuating" | "";
  consistency_score: number;
}

export const gradebookApi = {
  // Gradebook endpoints (scoped to the signed-in user's institution). Terms
  // default to the current term; teachers only reach the courses they teach.
  getGradebookClasses: (termId?: number) =>
    fetchAPI<GradebookClassesResponse>(
      `/api/v1/gradebook/classes?${queryString({ term_id: termId })}`,
    ),
  getAssessments: (termId?: number, sectionId?: number, courseId?: number) =>
    fetchAPI<AssessmentsResponse>(
      `/api/v1/gradebook/assessments?${queryString({ term_id: termId, section_id: sectionId, course_id: courseId })}`,
    ),
  // Returns the new assessment's (empty) gradebook
  createAssessment: (payload: CreateAssessmentPayload) =>
    fetchAPI<GradebookRoster>("/api/v1/gradebook/assessments", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  // The total cannot drop below marks already recorded; grades follow a new total
  updateAssessment: (assessmentId: number, payload: UpdateAssessmentPayload) =>
    fetchAPI<GradebookRoster>(`/api/v1/gradebook/assessments/${assessmentId}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  updateAssessmentStatus: (assessmentId: number, status: AssessmentStatus) =>
    fetchAPI<GradebookRoster>(
      `/api/v1/gradebook/assessments/${assessmentId}/status`,
      { method: "PATCH", body: JSON.stringify({ status }) },
    ),
  // Releases the results to students and parents; refused (409) until every
  // student has marks or an absence
  publishAssessmentResults: (assessmentId: number) =>
    fetchAPI<GradebookRoster>(
      `/api/v1/gradebook/assessments/${assessmentId}/status`,
      { method: "PATCH", body: JSON.stringify({ status: "completed" }) },
    ),
  // Refused (409) while the assessment has recorded results
  deleteAssessment: (assessmentId: number) =>
    fetchAPI<void>(`/api/v1/gradebook/assessments/${assessmentId}`, {
      method: "DELETE",
    }),
  getGradebookRoster: (assessmentId: number) =>
    fetchAPI<GradebookRoster>(
      `/api/v1/gradebook/assessments/${assessmentId}/roster`,
    ),
  saveAssessmentMarks: (payload: SaveMarksPayload) =>
    fetchAPI<SaveMarksResponse>("/api/v1/gradebook/assessments/marks", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  // A parent picks a child with studentId; faculty must name the student
  // scope "self" reads the account's own results (or its ward's) even when it
  // also grades; otherwise a grader's student_id is a faculty look-up
  getStudentReportCard: (
    termId?: number,
    studentId?: number,
    scope?: GradebookScope,
  ) =>
    fetchAPI<StudentReportCard>(
      `/api/v1/gradebook/report-card?${queryString({ term_id: termId, student_id: studentId, scope })}`,
    ),
  getPerformanceAnalytics: (
    termId?: number,
    studentId?: number,
    scope?: GradebookScope,
  ) =>
    fetchAPI<PerformanceAnalytics>(
      `/api/v1/gradebook/performance?${queryString({ term_id: termId, student_id: studentId, scope })}`,
    ),
  // School-wide reports, for administrators and staff
  getInstitutionalReportCard: (termId?: number) =>
    fetchAPI<InstitutionalReportCard>(
      `/api/v1/gradebook/institutional-overview?${queryString({ term_id: termId })}`,
    ),
  getInstitutionalAnalytics: (termId?: number, gradeId?: number) =>
    fetchAPI<InstitutionalAnalytics>(
      `/api/v1/gradebook/institutional-analytics?${queryString({ term_id: termId, grade_id: gradeId })}`,
    ),
  getStudentTestFeed: (params: {
    term_id?: number;
    student_id?: number;
    course_id?: number;
    status?: TestFeedFilter;
    scope?: GradebookScope;
  }) =>
    fetchAPI<StudentTestFeedResponse>(
      `/api/v1/gradebook/test-feed?${queryString(params)}`,
    ),
};

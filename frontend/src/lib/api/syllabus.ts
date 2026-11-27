import { fetchAPI, queryString } from "./client";
import type { GradebookWard } from "./gradebook";

/* ── Syllabus types (matching backend/internal/syllabus/models.go) ──
 *
 * A curriculum blueprint is a course's ordered chapters (units) and topics for
 * one grade in one term, set by administrators and shared by every section of
 * that grade. Progress is recorded per section, so students and parents read
 * their section's. Every percentage is computed by the server from topic
 * weights in periods: completed_periods / total_periods, to one decimal place.
 */

export interface SyllabusProgress {
  total_topics: number;
  completed_topics: number;
  total_periods: number;
  completed_periods: number;
  completion_percentage: number; // 0 when there is nothing to complete
}

export type SyllabusTermStatus = "active" | "upcoming" | "archived";

// An archived term's syllabus is read-only
export interface SyllabusTerm {
  id: number;
  name: string;
  status: SyllabusTermStatus;
  is_current: boolean;
  start_date: string; // "YYYY-MM-DD"
  end_date: string; // "YYYY-MM-DD"
}

export interface SyllabusGradeRef {
  id: number;
  name: string;
}

export interface SyllabusCourseRef {
  id: number;
  name: string;
  code: string;
  status: "active" | "archived";
}

export interface SyllabusSectionRef {
  id: number;
  class_name: string;
  section_name: string;
  grade_id: number;
  grade_name: string;
  status: "active" | "archived";
}

/* ── Blueprint (administrators and staff) ─────────────────── */

export interface BlueprintTopic {
  id: number;
  unit_id: number;
  title: string;
  description: string;
  sort_order: number;
  estimated_periods: number; // 1..50
  target_date: string | null; // "YYYY-MM-DD"
  completed_sections: number; // sections of the grade that have covered it
}

export interface BlueprintUnit {
  id: number;
  title: string;
  description: string;
  sort_order: number;
  topic_count: number;
  total_periods: number;
  topics: BlueprintTopic[];
}

// A (grade, course) of the term that has a blueprint
export interface CurriculumCoverage {
  grade_id: number;
  grade_name: string;
  course_id: number;
  course_name: string;
  course_code: string;
  unit_count: number;
  topic_count: number;
  total_periods: number;
}

export interface CurriculumResponse {
  term: SyllabusTerm;
  grade: SyllabusGradeRef | null; // null until a grade is chosen
  course: SyllabusCourseRef | null; // null until a course is chosen
  units: BlueprintUnit[]; // empty unless both are chosen
  topic_count: number;
  total_periods: number;
  section_count: number; // the grade's active sections, which share the blueprint
  coverage: CurriculumCoverage[];
}

export interface CreateUnitPayload {
  academic_term_id: number;
  grade_id: number;
  course_id: number;
  title: string; // at most 150 characters
  description?: string; // at most 2000 characters
}

export type UpdateUnitPayload = Pick<
  CreateUnitPayload,
  "title" | "description"
>;

export interface ReorderUnitsPayload {
  academic_term_id: number;
  grade_id: number;
  course_id: number;
  unit_ids: number[]; // every chapter of the course, in the new order
}

export interface TopicDetailsPayload {
  title: string; // at most 200 characters
  description?: string; // at most 2000 characters
  estimated_periods?: number; // 1..50, default 1
  target_date?: string | null; // "YYYY-MM-DD", inside the term
}

export interface CreateTopicPayload extends TopicDetailsPayload {
  unit_id: number;
}

export interface ReorderTopicsPayload {
  unit_id: number;
  topic_ids: number[]; // every topic of the chapter, in the new order
}

export interface CopyCurriculumPayload {
  source_term_id: number;
  target_term_id: number;
  grade_id?: number | null; // only this grade's blueprints
  course_id?: number | null; // only this course's blueprints
}

export interface CopyScope {
  grade_id: number;
  grade_name: string;
  course_id: number;
  course_name: string;
  course_code: string;
}

// Blueprints the target term already had chapters for are skipped, never merged
export interface CopyCurriculumResponse {
  copied_units: number;
  copied_topics: number;
  copied_courses: CopyScope[];
  skipped_courses: CopyScope[];
}

/* ── Delivery ─────────────────────────────────────────────── */

// How far one section has got through one course
export interface SectionCourseProgress {
  section_id: number;
  class_name: string;
  section_name: string;
  section_status: "active" | "archived";
  grade_id: number;
  grade_name: string;
  course_id: number;
  course_name: string;
  course_code: string;
  teacher_names: string[]; // empty when nobody teaches it there yet
  periods_per_week: number;
  total_units: number;
  completed_units: number; // chapters with every topic covered
  progress: SyllabusProgress;
  last_completed_at: string | null; // ISO timestamp
}

export interface OversightSummary {
  pairs: number;
  no_curriculum: number; // the grade has no blueprint for the course
  not_started: number;
  completed: number;
  progress: SyllabusProgress; // across every pair with a blueprint
}

export interface OversightResponse {
  term: SyllabusTerm;
  summary: OversightSummary;
  items: SectionCourseProgress[];
}

export interface TeachingResponse {
  term: SyllabusTerm;
  classes: SectionCourseProgress[];
}

export interface TopicProgress {
  id: number;
  unit_id: number;
  title: string;
  description: string;
  sort_order: number;
  estimated_periods: number;
  target_date: string | null; // "YYYY-MM-DD"
  is_completed: boolean;
  completed_at: string | null; // ISO timestamp
  completed_by_name: string | null;
  remarks: string;
  updated_at: string | null; // the section's last change to it
}

export interface UnitProgress {
  id: number;
  title: string;
  description: string;
  sort_order: number;
  progress: SyllabusProgress;
  topics: TopicProgress[];
}

// One section's checklist for one course
export interface SectionSyllabus {
  term: SyllabusTerm;
  section: SyllabusSectionRef;
  course: SyllabusCourseRef;
  teacher_names: string[];
  periods_per_week: number;
  progress: SyllabusProgress;
  units: UnitProgress[];
  // An administrator, or a teacher of the course there, while the section is
  // active and the term not archived
  can_edit: boolean;
}

export interface SetProgressPayload {
  is_completed: boolean;
  remarks?: string; // at most 1000 characters; omit to keep the current note
}

/* ── Students and parents ─────────────────────────────────── */

export interface LearnerSubject {
  course_id: number;
  course_name: string;
  course_code: string;
  teacher_names: string[];
  periods_per_week: number;
  progress: SyllabusProgress;
  units: UnitProgress[];
}

export interface LearnerSyllabus {
  student: {
    id: number;
    full_name: string;
    admission_number: string;
    class_name: string;
  };
  wards?: GradebookWard[]; // parents only
  term: SyllabusTerm | null; // null when the student is not placed in a section
  section: SyllabusSectionRef | null;
  summary: {
    progress: SyllabusProgress; // across every subject
    total_units: number;
    completed_units: number;
    active_subjects: number;
  };
  subjects: LearnerSubject[];
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
});

export const syllabusApi = {
  // Students see their own; a parent's student_id must be one of their children
  getLearnerSyllabus: (studentId?: number) =>
    fetchAPI<LearnerSyllabus>(
      `/api/v1/syllabus/learner?${queryString({ student_id: studentId })}`,
    ),
  getCurriculum: (params: {
    term_id?: number;
    grade_id?: number;
    course_id?: number;
  }) =>
    fetchAPI<CurriculumResponse>(
      `/api/v1/syllabus/curriculum?${queryString(params)}`,
    ),
  getSyllabusOversight: (params: {
    term_id?: number;
    grade_id?: number;
    course_id?: number;
  }) =>
    fetchAPI<OversightResponse>(
      `/api/v1/syllabus/oversight?${queryString(params)}`,
    ),
  getTeachingClasses: (termId?: number) =>
    fetchAPI<TeachingResponse>(
      `/api/v1/syllabus/teaching?${queryString({ term_id: termId })}`,
    ),
  getSectionSyllabus: (sectionId: number, courseId: number, termId?: number) =>
    fetchAPI<SectionSyllabus>(
      `/api/v1/syllabus/sections/${sectionId}/courses/${courseId}?${queryString({ term_id: termId })}`,
    ),
  setTopicProgress: (
    sectionId: number,
    topicId: number,
    payload: SetProgressPayload,
  ) =>
    fetchAPI<SectionSyllabus>(
      `/api/v1/syllabus/sections/${sectionId}/topics/${topicId}/progress`,
      json("PUT", payload),
    ),
  setUnitProgress: (sectionId: number, unitId: number, isCompleted: boolean) =>
    fetchAPI<SectionSyllabus>(
      `/api/v1/syllabus/sections/${sectionId}/units/${unitId}/progress`,
      json("PUT", { is_completed: isCompleted }),
    ),

  // Blueprint changes (administrators); each answers with the course's blueprint
  createSyllabusUnit: (payload: CreateUnitPayload) =>
    fetchAPI<CurriculumResponse>(
      "/api/v1/syllabus/units",
      json("POST", payload),
    ),
  updateSyllabusUnit: (id: number, payload: UpdateUnitPayload) =>
    fetchAPI<CurriculumResponse>(
      `/api/v1/syllabus/units/${id}`,
      json("PUT", payload),
    ),
  deleteSyllabusUnit: (id: number) =>
    fetchAPI<CurriculumResponse>(`/api/v1/syllabus/units/${id}`, {
      method: "DELETE",
    }),
  reorderSyllabusUnits: (payload: ReorderUnitsPayload) =>
    fetchAPI<CurriculumResponse>(
      "/api/v1/syllabus/units/reorder",
      json("PUT", payload),
    ),
  createSyllabusTopic: (payload: CreateTopicPayload) =>
    fetchAPI<CurriculumResponse>(
      "/api/v1/syllabus/topics",
      json("POST", payload),
    ),
  updateSyllabusTopic: (id: number, payload: TopicDetailsPayload) =>
    fetchAPI<CurriculumResponse>(
      `/api/v1/syllabus/topics/${id}`,
      json("PUT", payload),
    ),
  deleteSyllabusTopic: (id: number) =>
    fetchAPI<CurriculumResponse>(`/api/v1/syllabus/topics/${id}`, {
      method: "DELETE",
    }),
  reorderSyllabusTopics: (payload: ReorderTopicsPayload) =>
    fetchAPI<CurriculumResponse>(
      "/api/v1/syllabus/topics/reorder",
      json("PUT", payload),
    ),
  copyCurriculum: (payload: CopyCurriculumPayload) =>
    fetchAPI<CopyCurriculumResponse>(
      "/api/v1/syllabus/copy",
      json("POST", payload),
    ),
};

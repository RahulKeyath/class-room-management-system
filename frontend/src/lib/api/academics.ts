import { fetchAPI } from "./client";

/* ── Academic Types (Matching backend Go models) ────────── */
export type AcademicTermStatus = "active" | "upcoming" | "archived";

export interface AcademicTerm {
  id: number;
  name: string;
  code: string;
  start_date: string; // "YYYY-MM-DD"
  end_date: string; // "YYYY-MM-DD"
  is_current: boolean;
  status: AcademicTermStatus;
}

export interface CreateAcademicTermPayload {
  name: string;
  code: string;
  start_date: string; // "YYYY-MM-DD"
  end_date: string; // "YYYY-MM-DD"
  is_current?: boolean;
  status?: AcademicTermStatus;
}

export interface Grade {
  id: number;
  name: string;
  code: string;
  level_order: number;
  curriculum: string;
  description: string;
}

export interface CreateGradePayload {
  name: string;
  code: string;
  level_order: number;
  curriculum?: string;
  description?: string;
}

export interface UpdateGradePayload {
  name: string;
  code: string;
  level_order: number;
  curriculum?: string;
  description?: string;
}

export interface Section {
  id: number;
  academic_term_id: number;
  grade_id: number;
  name: string;
  section_name: string;
  room_number: string;
  capacity: number;
  status: "active" | "archived";
  grade_name: string;
  grade_code: string;
  level_order: number;
  teacher_id: number | null;
  teacher_name: string | null;
  teacher_email: string | null;
  enrolled_count: number;
}

export interface CreateSectionPayload {
  academic_term_id: number;
  grade_id: number;
  name?: string;
  section_name: string;
  room_number?: string;
  capacity?: number;
  teacher_id?: number | null;
}

// PUT replaces every field, so an omitted teacher_id unassigns the class teacher
export interface UpdateSectionPayload {
  section_name: string;
  room_number?: string;
  capacity?: number;
  teacher_id?: number | null;
  status?: Section["status"];
}

export interface Teacher {
  id: number;
  full_name: string;
  email: string;
  title: string;
}

export interface GradeOverview extends Grade {
  sections: Section[];
}

export interface AcademicOverview {
  current_term: AcademicTerm | null;
  selected_term: AcademicTerm | null;
  terms: AcademicTerm[];
  grades: GradeOverview[];
}

export const academicsApi = {
  // Academic structure endpoints (always scoped to the signed-in user's institution)
  getAcademicTerms: () => fetchAPI<AcademicTerm[]>("/api/v1/academics/terms"),
  createAcademicTerm: (payload: CreateAcademicTermPayload) =>
    fetchAPI<AcademicTerm>("/api/v1/academics/terms", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  setCurrentAcademicTerm: (termId: number) =>
    fetchAPI<AcademicTerm>(`/api/v1/academics/terms/${termId}/set-current`, {
      method: "POST",
    }),
  getGrades: () => fetchAPI<Grade[]>("/api/v1/academics/grades"),
  createGrade: (payload: CreateGradePayload) =>
    fetchAPI<Grade>("/api/v1/academics/grades", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateGrade: (id: number, payload: UpdateGradePayload) =>
    fetchAPI<Grade>(`/api/v1/academics/grades/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteGrade: (id: number, force = false) =>
    fetchAPI<void>(`/api/v1/academics/grades/${id}?force=${force}`, {
      method: "DELETE",
    }),
  getSections: (termId?: number) =>
    fetchAPI<Section[]>(
      termId !== undefined
        ? `/api/v1/academics/sections?term_id=${termId}`
        : "/api/v1/academics/sections",
    ),
  createSection: (payload: CreateSectionPayload) =>
    fetchAPI<Section>("/api/v1/academics/sections", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateSection: (id: number, payload: UpdateSectionPayload) =>
    fetchAPI<Section>(`/api/v1/academics/sections/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteSection: (id: number, force = false) =>
    fetchAPI<void>(`/api/v1/academics/sections/${id}?force=${force}`, {
      method: "DELETE",
    }),
  getTeachers: () => fetchAPI<Teacher[]>("/api/v1/academics/teachers"),
  getAcademicOverview: (termId?: number) =>
    fetchAPI<AcademicOverview>(
      termId !== undefined
        ? `/api/v1/academics/overview?term_id=${termId}`
        : "/api/v1/academics/overview",
    ),
};

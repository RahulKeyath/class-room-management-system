import { fetchAPI } from "./client";

/* ── Student & Guardian Types (Matching backend Go models) ── */
export type EnrollmentStatus =
  | "active"
  | "inactive"
  | "graduated"
  | "transferred";
export type Gender = "male" | "female" | "other" | "unspecified";
export type GuardianRelationship =
  | "father"
  | "mother"
  | "guardian"
  | "grandparent"
  | "sibling"
  | "other";

export interface GuardianSummary {
  id: number;
  full_name: string;
  email: string;
  phone: string;
  relationship: GuardianRelationship;
}

export interface StudentListItem {
  id: number;
  user_id: number;
  full_name: string;
  email: string;
  admission_number: string;
  roll_number: string;
  grade_id: number | null;
  grade_name: string | null;
  grade_code: string | null;
  section_id: number | null;
  section_name: string | null;
  class_name: string | null;
  date_of_birth: string | null; // "YYYY-MM-DD"
  gender: Gender;
  enrollment_status: EnrollmentStatus;
  enrolled_at: string; // "YYYY-MM-DD"
  primary_guardian: GuardianSummary | null;
}

export interface StudentListResponse {
  items: StudentListItem[];
  total: number;
  page: number;
  limit: number;
}

export interface StudentListParams {
  q?: string;
  grade_id?: number;
  section_id?: number;
  status?: EnrollmentStatus | "all";
  page?: number;
  limit?: number;
}

export interface GuardianInfo {
  id: number;
  user_id: number;
  full_name: string;
  email: string;
  relationship: GuardianRelationship;
  phone: string;
  alternate_phone: string;
  occupation: string;
  is_primary: boolean;
  can_pickup: boolean;
}

export interface StudentProfile extends Omit<
  StudentListItem,
  "primary_guardian"
> {
  room_number: string | null;
  term_name: string | null;
  class_teacher_name: string | null;
  class_teacher_email: string | null;
  blood_group: string;
  emergency_contact: string;
  address: string;
  created_at: string;
  guardians: GuardianInfo[];
}

export interface StudentStats {
  total: number;
  active: number;
  inactive: number;
  graduated: number;
  transferred: number;
  unplaced: number; // active students without a grade
  by_grade: {
    grade_id: number;
    grade_name: string;
    grade_code: string;
    level_order: number;
    count: number;
  }[];
}

export interface GuardianPayload {
  full_name: string;
  email: string;
  phone: string;
  alternate_phone?: string;
  relationship?: GuardianRelationship;
  occupation?: string;
  address?: string;
}

// PUT replaces every field, so an omitted section_id removes the student from their section
export interface UpdateStudentPayload {
  full_name: string;
  admission_number: string;
  roll_number?: string;
  grade_id?: number | null;
  section_id?: number | null;
  date_of_birth?: string; // "YYYY-MM-DD"
  gender?: Gender;
  blood_group?: string;
  emergency_contact?: string;
  address?: string;
  enrollment_status?: EnrollmentStatus;
}

export interface EnrollStudentPayload extends UpdateStudentPayload {
  email: string;
  enrolled_at?: string; // "YYYY-MM-DD"
  guardian?: GuardianPayload;
}

export interface LinkGuardianPayload {
  guardian_id?: number;
  guardian?: GuardianPayload;
  is_primary?: boolean;
  can_pickup?: boolean;
}

export const studentsApi = {
  // Student & guardian endpoints (always scoped to the signed-in user's institution)
  getStudents: (params: StudentListParams = {}) => {
    const search = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== "") search.set(key, String(value));
    }
    const query = search.toString();
    return fetchAPI<StudentListResponse>(
      query ? `/api/v1/students?${query}` : "/api/v1/students",
    );
  },
  getStudentStats: () => fetchAPI<StudentStats>("/api/v1/students/stats"),
  getStudentById: (id: number | string) =>
    fetchAPI<StudentProfile>(`/api/v1/students/${id}`),
  enrollStudent: (payload: EnrollStudentPayload) =>
    fetchAPI<StudentProfile>("/api/v1/students/enroll", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateStudent: (id: number | string, payload: UpdateStudentPayload) =>
    fetchAPI<StudentProfile>(`/api/v1/students/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  linkGuardian: (id: number | string, payload: LinkGuardianPayload) =>
    fetchAPI<StudentProfile>(`/api/v1/students/${id}/guardians`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
};

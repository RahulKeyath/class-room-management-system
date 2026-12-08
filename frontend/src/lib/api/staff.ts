import { fetchAPI } from "./client";

/* ── Staff, Course & Assignment Types (Matching backend Go models) ── */
export type StaffStatus = "active" | "on_leave" | "resigned" | "retired";
export type EmploymentType =
  | "full_time"
  | "part_time"
  | "contract"
  | "visiting";
/**
 * The key of one of the institution's roles: "teacher", "staff" or any role
 * it created (learner roles excepted). Which exist is the institution's.
 */
export type StaffRole = string;
export type CourseStatus = "active" | "archived";

export interface StaffListItem {
  id: number;
  user_id: number;
  full_name: string;
  email: string;
  role: string;
  employee_id: string;
  designation: string;
  department_id: number | null;
  department_name: string | null;
  employment_type: EmploymentType;
  phone: string;
  joining_date: string; // "YYYY-MM-DD"
  status: StaffStatus;
  homeroom_sections: string[]; // current term, e.g. "G10-A"
  assigned_courses_count: number; // current term
  weekly_periods: number; // current term
}

export interface StaffListResponse {
  items: StaffListItem[];
  total: number;
  page: number;
  limit: number;
}

export interface StaffListParams {
  q?: string;
  department_id?: number;
  status?: StaffStatus | "all";
  employment_type?: EmploymentType | "all";
  page?: number;
  limit?: number;
}

export interface StaffStats {
  total: number;
  active: number;
  on_leave: number;
  resigned: number;
  retired: number;
  active_teachers: number;
  departments: number;
  active_sections: number; // current term
  covered_sections: number; // current-term sections with at least one subject assigned
  active_assignments: number;
}

export interface StaffHomeroom {
  section_id: number;
  class_name: string;
  section_name: string;
  room_number: string;
  grade_name: string;
  grade_code: string;
  term_id: number;
  term_name: string;
  is_current_term: boolean;
  enrolled_count: number;
}

export interface CourseAssignment {
  id: number;
  academic_term_id: number;
  term_name: string;
  is_current_term: boolean;
  course_id: number;
  course_name: string;
  course_code: string;
  section_id: number;
  class_name: string;
  section_name: string;
  grade_name: string;
  grade_code: string;
  teacher_id: number;
  periods_per_week: number;
  status: "active" | "completed" | "cancelled";
}

export interface StaffProfile extends Omit<
  StaffListItem,
  "homeroom_sections" | "assigned_courses_count" | "weekly_periods"
> {
  qualification: string;
  specialization: string;
  emergency_contact: string;
  address: string;
  created_at: string;
  homerooms: StaffHomeroom[];
  courses: CourseAssignment[];
}

// PUT replaces every field, so an omitted department_id clears the department
export interface UpdateStaffPayload {
  full_name: string;
  employee_id: string;
  designation?: string;
  qualification?: string;
  specialization?: string;
  department_id?: number | null;
  joining_date?: string; // "YYYY-MM-DD"; kept when omitted on update
  employment_type?: EmploymentType;
  phone?: string;
  emergency_contact?: string;
  address?: string;
  status?: StaffStatus;
  /** Moves the account to this role, signing it out everywhere; omitted keeps it */
  role?: StaffRole;
}

export interface CreateStaffPayload extends UpdateStaffPayload {
  email: string;
  /** Defaults to "teacher" */
  role?: StaffRole;
}

export interface AssignCoursePayload {
  course_id: number;
  section_id: number;
  academic_term_id?: number; // defaults to the section's term
  periods_per_week?: number;
}

export interface Course {
  id: number;
  name: string;
  code: string;
  department_id: number | null;
  department_name: string | null;
  description: string;
  credits: number;
  status: CourseStatus;
  active_assignments: number; // current term
  created_at: string;
}

export interface CreateCoursePayload {
  name: string;
  code: string;
  department_id?: number | null;
  description?: string;
  credits?: number;
  status?: CourseStatus;
}

export const staffApi = {
  // Staff, course catalog & assignment endpoints (always scoped to the signed-in user's institution)
  getStaff: (params: StaffListParams = {}) => {
    const search = new URLSearchParams();
    for (const [key, value] of Object.entries(params)) {
      if (value !== undefined && value !== "") search.set(key, String(value));
    }
    const query = search.toString();
    return fetchAPI<StaffListResponse>(
      query ? `/api/v1/staff?${query}` : "/api/v1/staff",
    );
  },
  getStaffStats: () => fetchAPI<StaffStats>("/api/v1/staff/stats"),
  getStaffById: (id: number | string) =>
    fetchAPI<StaffProfile>(`/api/v1/staff/${id}`),
  createStaff: (payload: CreateStaffPayload) =>
    fetchAPI<StaffProfile>("/api/v1/staff", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateStaff: (id: number | string, payload: UpdateStaffPayload) =>
    fetchAPI<StaffProfile>(`/api/v1/staff/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  getCourses: () => fetchAPI<Course[]>("/api/v1/courses"),
  createCourse: (payload: CreateCoursePayload) =>
    fetchAPI<Course>("/api/v1/courses", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  // Teachers are addressed by their staff profile id
  getTeacherCourses: (teacherId: number | string) =>
    fetchAPI<CourseAssignment[]>(`/api/v1/staff/${teacherId}/courses`),
  assignCourseToTeacher: (
    teacherId: number | string,
    payload: AssignCoursePayload,
  ) =>
    fetchAPI<CourseAssignment>(`/api/v1/staff/${teacherId}/courses`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteCourseAssignment: (assignmentId: number | string) =>
    fetchAPI<void>(`/api/v1/staff/courses/${assignmentId}`, {
      method: "DELETE",
    }),
};

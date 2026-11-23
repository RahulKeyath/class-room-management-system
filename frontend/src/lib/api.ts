// frontend/src/lib/api.ts
import type { Institution } from "@/lib/institutions";

const rawUrl = (import.meta.env.VITE_API_URL || "http://localhost:8000").trim();
// Automatically ensure localhost development uses http:// to prevent SSL protocol errors
export const API_BASE_URL = rawUrl.replace(
  /^https:\/\/localhost/,
  "http://localhost",
);

const AUTH_TOKEN_KEY = "crm_auth_token";

export function getAuthToken(): string | null {
  try {
    return sessionStorage.getItem(AUTH_TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setAuthToken(token: string) {
  try {
    sessionStorage.setItem(AUTH_TOKEN_KEY, token);
  } catch {
    // Ignore storage errors
  }
}

export function clearAuthToken() {
  try {
    sessionStorage.removeItem(AUTH_TOKEN_KEY);
  } catch {
    // Ignore storage errors
  }
}

// Helper for standard API calls
async function fetchAPI<T>(
  endpoint: string,
  options?: RequestInit,
): Promise<T> {
  const url = `${API_BASE_URL}${endpoint}`;
  const token = getAuthToken();
  try {
    const response = await fetch(url, {
      ...options,
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...options?.headers,
      },
    });

    if (!response.ok) {
      const errorBody = await response.text();
      throw new Error(`API Error ${response.status}: ${errorBody}`);
    }

    if (response.status === 204) {
      return null as T;
    }

    const text = await response.text();
    return text ? (JSON.parse(text) as T) : (null as T);
  } catch (err) {
    console.error(`[API] Error calling ${url}:`, err);
    throw err;
  }
}

// Extracts the `error` field of a failed API call, falling back to the raw message
export function apiErrorMessage(err: unknown): string {
  const message = err instanceof Error ? err.message : String(err);
  const match = message.match(/\{.*\}/);
  if (match) {
    try {
      const body = JSON.parse(match[0]) as { error?: string };
      if (body.error) return body.error;
    } catch {
      // Fall through to the raw message
    }
  }
  return message;
}

/* ── Auth Types (Matching backend Go models) ────────────── */
export interface ApiUser {
  id: string;
  name: string;
  email: string;
  role: string;
  title: string;
  department: string;
  institution_id: number;
}

export interface LoginResponse {
  token: string;
  user: ApiUser;
}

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

/* ── Role Types (Matching backend Go models) ────────────── */
export interface DbUserRole {
  id: number;
  role: string;
  status: string;
}

export interface DbDepartment {
  id: number;
  name: string;
}

export interface DbPermission {
  id: string;
  name: string;
  description: string;
  category: string;
}

export interface DbInstitutionalRole {
  id: number;
  name: string;
  slug: string;
  department: string;
  description: string;
  status: "active" | "inactive";
  isSystem: boolean;
  color: string;
  iconName: string;
  permissions: string[];
  createdAt: string;
  updatedAt: string;
  institutionId: number;
}

export interface CreateRolePayload {
  institutionId: number;
  name: string;
  slug: string;
  department?: string;
  description?: string;
  status?: "active" | "inactive";
  color?: string;
  iconName?: string;
  permissions: string[];
}

export interface UpdateRolePayload {
  name: string;
  slug: string;
  department?: string;
  description?: string;
  status?: "active" | "inactive";
  color?: string;
  iconName?: string;
  permissions: string[];
}

/* ── Institution Types (Matching backend Go models) ────────── */
export type CreateInstitutionPayload = Omit<Institution, "id">;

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

/* ── Staff, Course & Assignment Types (Matching backend Go models) ── */
export type StaffStatus = "active" | "on_leave" | "resigned" | "retired";
export type EmploymentType =
  | "full_time"
  | "part_time"
  | "contract"
  | "visiting";
export type StaffRole = "teacher" | "staff";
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
}

export interface CreateStaffPayload extends UpdateStaffPayload {
  email: string;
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

// Query string of the parameters that are set
function attendanceQuery(
  params: Record<string, string | number | null | undefined>,
) {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== "")
      search.set(key, String(value));
  }
  return search.toString();
}

/* ── API Methods ─────────────────────────────────────────── */
export const api = {
  // Health check
  getHealth: () => fetchAPI<{ status: string; time: string }>("/health"),

  // Auth endpoints
  login: (email: string, password: string) =>
    fetchAPI<LoginResponse>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ email, password }),
    }),
  getMe: () => fetchAPI<ApiUser>("/api/v1/auth/me"),

  // Institution endpoints
  getInstitutions: () => fetchAPI<Institution[]>("/api/v1/institutions"),
  createInstitution: (payload: CreateInstitutionPayload) =>
    fetchAPI<Institution>("/api/v1/institutions", {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  // Role & Department endpoints
  getUserRoles: () => fetchAPI<DbUserRole[]>("/api/v1/roles"),
  getDepartments: () => fetchAPI<DbDepartment[]>("/api/v1/departments"),
  createDepartment: (name: string) =>
    fetchAPI<DbDepartment>("/api/v1/departments", {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  deleteDepartment: (name: string) =>
    fetchAPI<void>(`/api/v1/departments/${encodeURIComponent(name)}`, {
      method: "DELETE",
    }),

  // Permission endpoints
  getPermissions: () => fetchAPI<DbPermission[]>("/api/v1/permissions"),
  seedPermissions: () =>
    fetchAPI<DbPermission[]>("/api/v1/permissions/seed", {
      method: "POST",
    }),

  // Institutional Roles CRUD (PostgreSQL roles and role_permissions tables)
  getInstitutionalRoles: (institutionId?: number | string) =>
    fetchAPI<DbInstitutionalRole[]>(
      institutionId !== undefined && institutionId !== ""
        ? `/api/v1/institutional-roles?institution_id=${encodeURIComponent(institutionId)}`
        : "/api/v1/institutional-roles",
    ),
  createInstitutionalRole: (payload: CreateRolePayload) =>
    fetchAPI<DbInstitutionalRole>("/api/v1/institutional-roles", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateInstitutionalRole: (id: number | string, payload: UpdateRolePayload) =>
    fetchAPI<DbInstitutionalRole>(`/api/v1/institutional-roles/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteInstitutionalRole: (id: number | string) =>
    fetchAPI<void>(`/api/v1/institutional-roles/${id}`, {
      method: "DELETE",
    }),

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

  // Attendance endpoints (always scoped to the signed-in user's institution).
  // A null or missing periodId means the day's homeroom attendance.
  getAttendanceRoster: (
    sectionId: number,
    date: string,
    periodId?: number | null,
  ) =>
    fetchAPI<AttendanceRoster>(
      `/api/v1/attendance/roster?${attendanceQuery({ section_id: sectionId, date, period_id: periodId })}`,
    ),
  saveAttendanceBatch: (payload: BatchAttendanceRequest) =>
    fetchAPI<BatchAttendanceResponse>("/api/v1/attendance/batch", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  getAttendanceStats: (date: string, periodId?: number | null) =>
    fetchAPI<AttendanceStats>(
      `/api/v1/attendance/stats?${attendanceQuery({ date, period_id: periodId })}`,
    ),
  getSectionAttendanceSummary: (
    date: string,
    periodId?: number | null,
    termId?: number,
  ) =>
    fetchAPI<SectionAttendanceSummary>(
      `/api/v1/attendance/sections?${attendanceQuery({ date, period_id: periodId, term_id: termId })}`,
    ),
  getActiveAttendanceSession: () =>
    fetchAPI<ActiveAttendanceSession>("/api/v1/attendance/active-session"),
  // A parent picks a child with studentId; faculty must name the student
  getMyAttendanceHistory: (studentId?: number, termId?: number) =>
    fetchAPI<AttendanceHistory>(
      `/api/v1/attendance/my?${attendanceQuery({ student_id: studentId, term_id: termId })}`,
    ),
  getAtRiskStudents: (termId?: number) =>
    fetchAPI<AtRiskResponse>(
      `/api/v1/attendance/at-risk?${attendanceQuery({ term_id: termId })}`,
    ),
};

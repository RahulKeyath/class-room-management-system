// The API client, split by domain under ./api/. Everything is re-exported
// here, so `import { api, type X } from "@/lib/api"` keeps working.
import { authApi } from "./api/auth";
import { institutionsApi } from "./api/institutions";
import { rolesApi } from "./api/roles";
import { academicsApi } from "./api/academics";
import { studentsApi } from "./api/students";
import { staffApi } from "./api/staff";
import { timetableApi } from "./api/timetable";
import { attendanceApi } from "./api/attendance";
import { gradebookApi } from "./api/gradebook";
import { dashboardApi } from "./api/dashboard";
import { syllabusApi } from "./api/syllabus";
import { auditApi } from "./api/audit";
import { announcementsApi } from "./api/announcements";
import { schedulingApi } from "./api/scheduling";
import { homeworkApi } from "./api/homework";
import { staffAttendanceApi } from "./api/staff-attendance";

export {
  API_BASE_URL,
  apiErrorMessage,
  apiErrorStatus,
  clearAuthToken,
  getAuthToken,
  setAuthToken,
  FORBIDDEN_EVENT,
  UNAUTHORIZED_EVENT,
} from "./api/client";
export * from "./api/auth";
export * from "./api/institutions";
export * from "./api/roles";
export * from "./api/academics";
export * from "./api/students";
export * from "./api/staff";
export * from "./api/timetable";
export * from "./api/attendance";
export * from "./api/gradebook";
export * from "./api/dashboard";
export * from "./api/syllabus";
export * from "./api/audit";
export * from "./api/announcements";
export * from "./api/scheduling";
export * from "./api/homework";
export * from "./api/staff-attendance";

export const api = {
  ...authApi,
  ...institutionsApi,
  ...rolesApi,
  ...academicsApi,
  ...studentsApi,
  ...staffApi,
  ...timetableApi,
  ...attendanceApi,
  ...gradebookApi,
  ...dashboardApi,
  ...syllabusApi,
  ...auditApi,
  ...announcementsApi,
  ...schedulingApi,
  ...homeworkApi,
  ...staffAttendanceApi,
};

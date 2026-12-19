import {
  PERMISSIONS as P,
  toPermissionSet,
  type PermissionId,
  type PermissionSet,
} from "@/lib/permissions";

/**
 * The grants the API seeds each default role with (backend
 * internal/role/default_roles.go); permissions.test.ts checks they match.
 * Tests use them to stand for an account of each default role.
 */
export const DEFAULT_GRANTS = {
  admin: [
    P.AttendanceView,
    P.AttendanceMark,
    P.AttendanceEdit,
    P.AttendanceExport,
    P.AcademicsView,
    P.AcademicsManage,
    P.AcademicsCourses,
    P.AcademicsGrades,
    P.GradebookOversight,
    P.AcademicsTimetableSelf,
    P.AcademicsTimetable,
    P.AcademicsTimetableManage,
    P.SyllabusView,
    P.SyllabusDeliver,
    P.SyllabusManage,
    P.StudentsView,
    P.StudentsEdit,
    P.StudentsGuardians,
    P.StaffView,
    P.StaffEdit,
    P.AnnouncementsRead,
    P.AnnouncementsManage,
    P.SchedulingSelf,
    P.SchedulingView,
    P.SchedulingManage,
    P.ExamsSelf,
    P.ExamsView,
    P.ExamsManage,
    P.HomeworkSelf,
    P.HomeworkView,
    P.HomeworkManage,
    P.SystemRoles,
    P.SystemUsers,
    P.SystemAudit,
  ],
  teacher: [
    P.AttendanceView,
    P.AttendanceMark,
    P.AttendanceExport,
    P.AcademicsView,
    P.AcademicsGrades,
    P.AcademicsTimetableSelf,
    P.AcademicsTimetable,
    P.SyllabusDeliver,
    P.StudentsView,
    P.AnnouncementsRead,
    P.AnnouncementsSend,
    P.SchedulingSelf,
    P.SchedulingView,
    P.SchedulingBook,
    P.ExamsSelf,
    P.ExamsView,
    P.ExamsBook,
    P.HomeworkSelf,
    P.HomeworkView,
    P.HomeworkTeach,
  ],
  student: [
    P.AttendanceSelf,
    P.GradebookSelf,
    P.AcademicsTimetableSelf,
    P.SyllabusSelf,
    P.AnnouncementsRead,
    P.SchedulingSelf,
    P.ExamsSelf,
    P.HomeworkSelf,
    P.HomeworkSubmit,
  ],
  staff: [
    P.AttendanceView,
    P.AttendanceEdit,
    P.AttendanceExport,
    P.AcademicsView,
    P.AcademicsCourses,
    P.AcademicsTimetable,
    P.AcademicsTimetableManage,
    P.GradebookOversight,
    P.SyllabusView,
    P.StudentsView,
    P.StudentsEdit,
    P.StudentsGuardians,
    P.StaffView,
    P.StaffEdit,
    P.AnnouncementsRead,
    P.AnnouncementsManage,
    P.SchedulingView,
    P.SchedulingManage,
    P.ExamsView,
    P.ExamsManage,
    P.HomeworkView,
    P.HomeworkManage,
  ],
  parent: [
    P.AttendanceSelf,
    P.GradebookSelf,
    P.AcademicsTimetableSelf,
    P.SyllabusSelf,
    P.AnnouncementsRead,
    P.SchedulingSelf,
    P.ExamsSelf,
    P.HomeworkSelf,
  ],
  exam_coordinator: [
    P.AttendanceView,
    P.AcademicsView,
    P.AcademicsGrades,
    P.GradebookOversight,
    P.AcademicsTimetableSelf,
    P.AcademicsTimetable,
    P.StudentsView,
    P.AnnouncementsRead,
    P.AnnouncementsManage,
    P.SchedulingView,
    P.SchedulingManage,
    P.ExamsView,
    P.ExamsManage,
    P.HomeworkView,
  ],
} satisfies Record<string, PermissionId[]>;

export type DefaultRole = keyof typeof DEFAULT_GRANTS;

export const DEFAULT_ROLES = Object.keys(DEFAULT_GRANTS) as DefaultRole[];

/** An account of a default role's grants. */
export function grantsOf(role: DefaultRole): PermissionSet {
  return toPermissionSet(DEFAULT_GRANTS[role]);
}

/** An account of a custom role granting exactly perms. */
export function customRole(...perms: PermissionId[]): PermissionSet {
  return toPermissionSet(perms);
}

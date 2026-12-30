/**
 * The portal's permission vocabulary, mirroring the API's (backend package
 * rbac). What a signed-in account may open, see and do is decided by the
 * permissions its role grants (`user.permissions`), never by the role's key:
 * an institution's roles are its own, renamed and created at will.
 *
 * The API enforces every permission regardless; checks here only decide what
 * to offer, so a page never calls an endpoint that would refuse it.
 */

export const PERMISSIONS = {
  AttendanceSelf: "attendance.self",
  AttendanceView: "attendance.view",
  AttendanceMark: "attendance.mark",
  AttendanceEdit: "attendance.edit",
  AttendanceExport: "attendance.export",
  AcademicsView: "academics.view",
  AcademicsManage: "academics.manage",
  AcademicsCourses: "academics.courses",
  AcademicsGrades: "academics.grades",
  GradebookOversight: "gradebook.oversight",
  GradebookSelf: "gradebook.self",
  AcademicsTimetableSelf: "academics.timetable_self",
  AcademicsTimetable: "academics.timetable",
  AcademicsTimetableManage: "academics.timetable_manage",
  SyllabusSelf: "syllabus.self",
  SyllabusView: "syllabus.view",
  SyllabusDeliver: "syllabus.deliver",
  SyllabusManage: "syllabus.manage",
  StudentsView: "students.view",
  StudentsEdit: "students.edit",
  StudentsGuardians: "students.guardians",
  StaffView: "staff.view",
  StaffEdit: "staff.edit",
  AnnouncementsRead: "announcements.read",
  AnnouncementsSend: "announcements.send",
  AnnouncementsManage: "announcements.manage",
  SchedulingSelf: "scheduling.self",
  SchedulingView: "scheduling.view",
  SchedulingBook: "scheduling.book",
  SchedulingManage: "scheduling.manage",
  ExamsSelf: "exams.self",
  ExamsView: "exams.view",
  ExamsBook: "exams.book",
  ExamsManage: "exams.manage",
  HomeworkSelf: "homework.self",
  HomeworkSubmit: "homework.submit",
  HomeworkView: "homework.view",
  HomeworkTeach: "homework.teach",
  HomeworkManage: "homework.manage",
  StaffAttendanceSelf: "staff_attendance.self",
  StaffAttendanceView: "staff_attendance.view",
  StaffAttendanceMark: "staff_attendance.mark",
  StaffAttendanceManage: "staff_attendance.manage",
  StaffAttendanceExport: "staff_attendance.export",
  SystemRoles: "system.roles",
  SystemUsers: "system.users",
  SystemAudit: "system.audit",
} as const;

export type PermissionId = (typeof PERMISSIONS)[keyof typeof PERMISSIONS];

/** Every permission the portal knows of. */
export const PERMISSION_IDS: readonly PermissionId[] =
  Object.values(PERMISSIONS);

export function isPermissionId(id: string): id is PermissionId {
  return (PERMISSION_IDS as readonly string[]).includes(id);
}

/**
 * Who something is for: an account whose role grants every permission in
 * `all` and at least one in `any`. A gate naming neither admits nobody, so a
 * forgotten gate fails closed.
 */
export interface PermissionGate {
  all?: readonly PermissionId[];
  any?: readonly PermissionId[];
}

/** An account's grants, for constant-time checks. */
export type PermissionSet = ReadonlySet<string>;

export const NO_PERMISSIONS: PermissionSet = new Set<string>();

export function toPermissionSet(
  perms: readonly string[] | null | undefined,
): PermissionSet {
  return perms && perms.length > 0 ? new Set(perms) : NO_PERMISSIONS;
}

export function hasPermission(perms: PermissionSet, p: PermissionId): boolean {
  return perms.has(p);
}

export function hasAnyPermission(
  perms: PermissionSet,
  ps: readonly PermissionId[],
): boolean {
  return ps.some((p) => perms.has(p));
}

export function satisfiesGate(
  perms: PermissionSet,
  gate: PermissionGate | PermissionId,
): boolean {
  if (typeof gate === "string") return perms.has(gate);
  const all = gate.all ?? [];
  const any = gate.any ?? [];
  if (all.length === 0 && any.length === 0) return false;
  return (
    all.every((p) => perms.has(p)) &&
    (any.length === 0 || any.some((p) => perms.has(p)))
  );
}

/** Every permission a gate names, for checking it against the catalog. */
export function gatePermissions(gate: PermissionGate): PermissionId[] {
  return [...(gate.all ?? []), ...(gate.any ?? [])];
}

const P = PERMISSIONS;

/**
 * Capabilities the portal's pages branch on, each the permissions that
 * bring it (as the API's scopes are drawn). Pages choose views and actions
 * by these, so any role, standard or custom, gets the views its grants open.
 */
export const CAPABILITIES = {
  // Attendance
  /** Any section's register and the at-risk list; otherwise only assigned sections */
  attendanceOversight: { any: [P.AttendanceEdit] },
  /** Class registers, of assigned sections unless with oversight */
  attendanceRegisters: {
    any: [P.AttendanceView, P.AttendanceMark, P.AttendanceEdit],
  },
  takeAttendance: { any: [P.AttendanceMark, P.AttendanceEdit] },
  attendanceSelf: { any: [P.AttendanceSelf] },

  // Gradebook
  gradebookOversight: { any: [P.GradebookOversight] },
  /** Assessments and marks, of taught courses unless with oversight */
  grading: { any: [P.AcademicsGrades, P.GradebookOversight] },
  gradebookSelf: { any: [P.GradebookSelf] },

  // Timetable
  browseTimetables: {
    any: [P.AcademicsTimetable, P.AcademicsTimetableManage],
  },
  manageTimetable: { any: [P.AcademicsTimetableManage] },
  timetableSelf: { any: [P.AcademicsTimetableSelf] },
  /** Teaching delivery: an account whose own timetable is a teaching one */
  teaching: {
    any: [P.AttendanceMark, P.AcademicsGrades, P.SyllabusDeliver],
  },

  // Syllabus
  syllabusOversight: { any: [P.SyllabusView, P.SyllabusManage] },
  manageCurriculum: { any: [P.SyllabusManage] },
  deliverSyllabus: { any: [P.SyllabusDeliver] },
  syllabusSelf: { any: [P.SyllabusSelf] },

  // Records
  viewStudents: { any: [P.StudentsView, P.StudentsEdit] },
  manageStudents: { any: [P.StudentsEdit] },
  linkGuardians: { any: [P.StudentsGuardians] },
  viewStaff: { any: [P.StaffView, P.StaffEdit] },
  manageStaff: { any: [P.StaffEdit] },
  manageCourses: { any: [P.AcademicsCourses] },
  manageAcademics: { any: [P.AcademicsManage] },

  // Announcements
  /** The account's own feed and bell: whatever is addressed to it */
  viewNotifications: {
    any: [P.AnnouncementsRead, P.AnnouncementsSend, P.AnnouncementsManage],
  },
  /** The broadcast studio: taught sections and students, unless managing */
  sendAnnouncements: { any: [P.AnnouncementsSend, P.AnnouncementsManage] },
  /** Any audience, pinning, and anyone's broadcasts */
  manageAnnouncements: { any: [P.AnnouncementsManage] },

  // Campus events and venues (/schedules)
  /** The account's own campus events: its classes', wards', duties */
  viewMySchedule: {
    any: [
      P.SchedulingSelf,
      P.SchedulingView,
      P.SchedulingBook,
      P.SchedulingManage,
    ],
  },
  /** The event calendar and venue availability */
  browseSchedules: {
    any: [P.SchedulingView, P.SchedulingBook, P.SchedulingManage],
  },
  /** Booking events: taught sections and students, unless managing */
  bookSchedules: { any: [P.SchedulingBook, P.SchedulingManage] },
  /** Venues, events for any audience, and anyone's event bookings */
  manageScheduling: { any: [P.SchedulingManage] },

  // Examinations (/exams)
  /** The account's own tests and exams: its classes', wards', invigilation */
  viewMyExams: {
    any: [P.ExamsSelf, P.ExamsView, P.ExamsBook, P.ExamsManage],
  },
  /** The examination board and hall availability */
  browseExams: { any: [P.ExamsView, P.ExamsBook, P.ExamsManage] },
  /** Scheduling tests and exams: taught sections and students, unless managing */
  bookExams: { any: [P.ExamsBook, P.ExamsManage] },
  /** Any audience and invigilator, and anyone's exams */
  manageExams: { any: [P.ExamsManage] },

  // Homework and learning resources (/homework)
  /** The page at all: own (or wards') homework, or the board */
  viewMyHomework: {
    any: [
      P.HomeworkSelf,
      P.HomeworkSubmit,
      P.HomeworkView,
      P.HomeworkTeach,
      P.HomeworkManage,
    ],
  },
  /** Handing in the account's own work, as an enrolled learner */
  submitHomework: { any: [P.HomeworkSubmit] },
  /** The homework board and resource library (a teacher's own, without view) */
  browseHomework: {
    any: [P.HomeworkView, P.HomeworkTeach, P.HomeworkManage],
  },
  /** Setting homework, sharing resources and grading: taught sections and students, unless managing */
  teachHomework: { any: [P.HomeworkTeach, P.HomeworkManage] },
  /** Any audience, and anyone's homework and resources */
  manageHomework: { any: [P.HomeworkManage] },

  // Staff attendance, leave and substitute cover (/staff-attendance)
  /** The page at all: one's own attendance and leave, or the institution's */
  viewStaffAttendanceModule: {
    any: [
      P.StaffAttendanceSelf,
      P.StaffAttendanceView,
      P.StaffAttendanceMark,
      P.StaffAttendanceManage,
      P.StaffAttendanceExport,
    ],
  },
  /** One's own check-in, leave and substitute duties, as a member of staff */
  staffAttendanceSelf: { any: [P.StaffAttendanceSelf] },
  /** The daily register, the leave queue and the cover board */
  viewStaffAttendance: {
    any: [
      P.StaffAttendanceView,
      P.StaffAttendanceMark,
      P.StaffAttendanceManage,
    ],
  },
  /** Marking the register and assigning substitutes */
  markStaffAttendance: {
    any: [P.StaffAttendanceMark, P.StaffAttendanceManage],
  },
  /** Deciding leave, the policy and leave types, and overriding any entry */
  manageStaffAttendance: { any: [P.StaffAttendanceManage] },
  /** Downloading staff attendance reports */
  exportStaffAttendance: { any: [P.StaffAttendanceExport] },

  // System
  manageRoles: { any: [P.SystemRoles] },
  /** The institution's audit trail: who did what, and refused requests */
  viewAuditLogs: { any: [P.SystemAudit] },
} as const satisfies Record<string, PermissionGate>;

export type Capability = keyof typeof CAPABILITIES;

/** Whether an account's grants bring a capability. */
export function hasCapability(perms: PermissionSet, c: Capability): boolean {
  return satisfiesGate(perms, CAPABILITIES[c]);
}

/**
 * The permissions that make a role administer access itself: handing out a
 * role granting one takes system.roles (the API refuses otherwise).
 */
export const SYSTEM_PERMISSIONS: readonly PermissionId[] = [
  P.SystemRoles,
  P.SystemUsers,
  P.SystemAudit,
];

/** Whether an account with `actor`'s grants may give a role granting `target`. */
export function mayAssignRole(
  actor: PermissionSet,
  target: readonly string[],
  slug?: string,
): boolean {
  if (slug === "admin" || target.includes(P.SystemRoles))
    return actor.has(P.SystemRoles);
  if (target.includes(P.SystemUsers) || target.includes(P.SystemAudit))
    return actor.has(P.SystemRoles) || actor.has(P.SystemUsers);
  return true;
}

/** The learner roles: given by enrollment, never to staff. */
export const LEARNER_ROLE_SLUGS: readonly string[] = ["student", "parent"];

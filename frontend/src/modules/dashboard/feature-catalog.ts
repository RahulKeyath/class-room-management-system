import {
  Award,
  BarChart3,
  BookOpen,
  BookOpenCheck,
  CalendarCheck,
  CalendarClock,
  CalendarDays,
  CalendarPlus,
  CalendarRange,
  ClipboardCheck,
  FileCheck2,
  FileClock,
  FileText,
  GraduationCap,
  KeyRound,
  Layers,
  Library,
  ListChecks,
  MapPin,
  Megaphone,
  NotebookPen,
  School,
  Send,
  ShieldCheck,
  Sparkles,
  TrendingUp,
  Trophy,
  UserCheck,
  UserPlus,
  Users,
  type LucideIcon,
} from "lucide-react";

import {
  CAPABILITIES,
  PERMISSIONS as P,
  hasCapability,
  satisfiesGate,
  type Capability,
  type PermissionGate,
  type PermissionSet,
} from "@/lib/permissions";

/** The routes the dashboard links to. */
export type FeaturePath =
  | "/students"
  | "/staff"
  | "/staff-attendance"
  | "/attendance"
  | "/roles"
  | "/audit-logs"
  | "/academics"
  | "/timetable"
  | "/schedules"
  | "/exams"
  | "/announcements"
  | "/homework"
  | "/results"
  | "/performance"
  | "/syllabus";

/** The sidebar's groups, in order. */
export const NAV_GROUPS = ["Management", "Classroom", "Academics"] as const;
export type NavGroup = (typeof NAV_GROUPS)[number];

/** A page of the portal, as everything that links to it knows it. */
export interface RouteDefinition {
  path: FeaturePath;
  /** The page's name, for the notice an account it is closed to sees */
  title: string;
  /** Who may open it. Mirrors the API's policies for the page's own calls. */
  access: PermissionGate;
  nav: { label: string; icon: LucideIcon; group: NavGroup };
}

/**
 * The portal's one list of pages and who reaches each, by permission. The
 * routes' guards (PermissionGuard), the sidebar, the dashboard's tiles and
 * search all read it, so a page is offered exactly where it opens. A new page
 * needs an entry here (a test fails for a route without one) and its API
 * routes a policy (router_test.go fails for one without).
 */
export const FEATURE_REGISTRY: Record<FeaturePath, RouteDefinition> = {
  "/students": {
    path: "/students",
    title: "Student directory",
    access: CAPABILITIES.viewStudents,
    nav: { label: "Students", icon: GraduationCap, group: "Management" },
  },
  "/staff": {
    path: "/staff",
    title: "Staff directory",
    access: CAPABILITIES.viewStaff,
    nav: { label: "Staff", icon: Users, group: "Management" },
  },
  "/staff-attendance": {
    path: "/staff-attendance",
    title: "Staff Attendance",
    access: CAPABILITIES.viewStaffAttendanceModule,
    nav: { label: "Staff Attendance", icon: UserCheck, group: "Management" },
  },
  "/academics": {
    path: "/academics",
    title: "Academic structure",
    access: { any: [P.AcademicsView, P.AcademicsManage] },
    nav: { label: "Academics", icon: School, group: "Management" },
  },
  "/roles": {
    path: "/roles",
    title: "Roles & access control",
    access: CAPABILITIES.manageRoles,
    nav: { label: "Roles", icon: ShieldCheck, group: "Management" },
  },
  "/audit-logs": {
    path: "/audit-logs",
    title: "Audit & Activity Logs",
    access: CAPABILITIES.viewAuditLogs,
    nav: { label: "Audit Logs", icon: FileClock, group: "Management" },
  },
  "/attendance": {
    path: "/attendance",
    title: "Attendance",
    access: {
      any: [
        P.AttendanceView,
        P.AttendanceMark,
        P.AttendanceEdit,
        P.AttendanceSelf,
      ],
    },
    nav: { label: "Attendance", icon: CalendarCheck, group: "Classroom" },
  },
  "/timetable": {
    path: "/timetable",
    title: "Timetable",
    access: {
      any: [
        P.AcademicsTimetable,
        P.AcademicsTimetableManage,
        P.AcademicsTimetableSelf,
      ],
    },
    nav: { label: "Timetable", icon: CalendarDays, group: "Classroom" },
  },
  "/schedules": {
    path: "/schedules",
    title: "Campus Events & Venues",
    access: CAPABILITIES.viewMySchedule,
    nav: { label: "Events", icon: CalendarRange, group: "Classroom" },
  },
  "/announcements": {
    path: "/announcements",
    title: "Announcements",
    access: CAPABILITIES.viewNotifications,
    nav: { label: "Announcements", icon: Megaphone, group: "Classroom" },
  },
  "/homework": {
    path: "/homework",
    title: "Homework & Resources",
    access: CAPABILITIES.viewMyHomework,
    nav: { label: "Homework", icon: BookOpenCheck, group: "Classroom" },
  },
  "/exams": {
    path: "/exams",
    title: "Examinations & Tests",
    access: CAPABILITIES.viewMyExams,
    nav: { label: "Exams", icon: FileCheck2, group: "Academics" },
  },
  "/results": {
    path: "/results",
    title: "Results",
    access: { any: [P.AcademicsGrades, P.GradebookOversight, P.GradebookSelf] },
    nav: { label: "Results", icon: Trophy, group: "Academics" },
  },
  "/performance": {
    path: "/performance",
    title: "Performance",
    access: { any: [P.AcademicsGrades, P.GradebookOversight, P.GradebookSelf] },
    nav: { label: "Performance", icon: TrendingUp, group: "Academics" },
  },
  "/syllabus": {
    path: "/syllabus",
    title: "Syllabus",
    access: {
      any: [
        P.SyllabusView,
        P.SyllabusManage,
        P.SyllabusDeliver,
        P.SyllabusSelf,
      ],
    },
    nav: { label: "Syllabus", icon: BookOpen, group: "Academics" },
  },
};

/** Every page, in the sidebar's order. */
export const FEATURE_PATHS = Object.keys(FEATURE_REGISTRY) as FeaturePath[];

/** Whether an account's grants open a page. */
export function canOpen(perms: PermissionSet, path: FeaturePath): boolean {
  return satisfiesGate(perms, FEATURE_REGISTRY[path].access);
}

/** The sidebar's groups for an account: the pages it may open, empty groups left out. */
export function navFor(perms: PermissionSet) {
  return NAV_GROUPS.map((group) => ({
    label: group,
    items: FEATURE_PATHS.map((path) => FEATURE_REGISTRY[path]).filter(
      (r) => r.nav.group === group && canOpen(perms, r.path),
    ),
  })).filter((g) => g.items.length > 0);
}

export type FeatureCategory =
  | "Academics"
  | "Operations"
  | "Analytics"
  | "Portal"
  | "Administration";

/** The hue of a feature's icon badge (see TONE_CLASSES in feature-launcher.tsx). */
export type FeatureTone =
  | "sky"
  | "violet"
  | "emerald"
  | "amber"
  | "rose"
  | "indigo"
  | "teal"
  | "slate";

/** A live count a tile may carry, from a query the dashboard already makes. */
export type FeatureBadgeKey = "new-results" | "at-risk" | "live-session";

/**
 * One value for everyone, or one by what the account can do: the first case
 * whose capability its grants bring, else the default. Copy follows
 * capability, so a custom role is described by what it can do.
 */
type ByCapability<T> =
  | T
  | { cases: readonly (readonly [Capability, T])[]; default: T };

interface FeatureDefinition {
  id: string;
  /** A module is a top-level page (a tile); a workflow is a task inside one (search only). */
  kind: "module" | "workflow";
  to: FeaturePath;
  /** Who is offered it, on top of who may open its page */
  access: PermissionGate;
  title: ByCapability<string>;
  description: ByCapability<string>;
  category: ByCapability<FeatureCategory>;
  icon: LucideIcon;
  tone: FeatureTone;
  keywords: readonly string[];
  badge?: ByCapability<FeatureBadgeKey | undefined>;
}

/** A feature as one account sees it. */
export interface Feature {
  id: string;
  kind: "module" | "workflow";
  to: FeaturePath;
  title: string;
  description: string;
  category: FeatureCategory;
  icon: LucideIcon;
  tone: FeatureTone;
  keywords: readonly string[];
  badge?: FeatureBadgeKey;
}

/** A module is offered to whoever may open its page. */
const routeAccess = (path: FeaturePath) => FEATURE_REGISTRY[path].access;

/** The top-level pages, in the order of the launcher's tiles. */
const MODULES: FeatureDefinition[] = [
  {
    id: "module-attendance",
    kind: "module",
    to: "/attendance",
    access: routeAccess("/attendance"),
    title: "Attendance",
    description: {
      cases: [
        [
          "attendanceOversight",
          "Oversight · today's register and chronic absence",
        ],
        ["takeAttendance", "Mark attendance for the class in front of you"],
        ["attendanceRegisters", "Class registers and attendance figures"],
        ["attendanceSelf", "Attendance record, rate and streak"],
      ],
      default: "Attendance records",
    },
    category: {
      cases: [
        ["attendanceOversight", "Operations"],
        ["attendanceRegisters", "Academics"],
        ["attendanceSelf", "Portal"],
      ],
      default: "Operations",
    },
    icon: CalendarCheck,
    tone: "emerald",
    keywords: ["attendance", "present", "absent", "late", "register", "streak"],
    badge: {
      cases: [
        ["attendanceOversight", "at-risk"],
        ["takeAttendance", "live-session"],
      ],
      default: undefined,
    },
  },
  {
    id: "module-results",
    kind: "module",
    to: "/results",
    access: routeAccess("/results"),
    title: {
      cases: [
        ["gradebookOversight", "Results & Gradebook"],
        ["grading", "Grading & Marks"],
        ["gradebookSelf", "My Results"],
      ],
      default: "Results",
    },
    description: {
      cases: [
        ["gradebookOversight", "Assessments, marks entry and report cards"],
        ["grading", "Set assessments, enter marks and publish"],
        ["gradebookSelf", "Test results, report card and class rank"],
      ],
      default: "Test results and report cards",
    },
    category: {
      cases: [
        ["grading", "Academics"],
        ["gradebookSelf", "Portal"],
      ],
      default: "Academics",
    },
    icon: Trophy,
    tone: "violet",
    keywords: [
      "results",
      "marks",
      "grades",
      "report card",
      "gradebook",
      "tests",
    ],
    badge: {
      cases: [
        ["grading", undefined],
        ["gradebookSelf", "new-results"],
      ],
      default: undefined,
    },
  },
  {
    id: "module-performance",
    kind: "module",
    to: "/performance",
    access: routeAccess("/performance"),
    title: "Performance Analytics",
    description: {
      cases: [
        ["gradebookOversight", "School mastery bands and score trends"],
        ["grading", "Student insights across your subjects"],
        ["gradebookSelf", "Personal growth, mastery and trends"],
      ],
      default: "Growth, mastery and trends",
    },
    category: "Analytics",
    icon: TrendingUp,
    tone: "sky",
    keywords: ["performance", "analytics", "mastery", "growth", "trend"],
  },
  {
    id: "module-timetable",
    kind: "module",
    to: "/timetable",
    access: routeAccess("/timetable"),
    title: "Timetable",
    description: {
      cases: [
        ["manageTimetable", "Master schedule for every section"],
        ["teaching", "My schedule · periods, classes and rooms"],
        ["browseTimetables", "Every section's and teacher's schedule"],
        ["timetableSelf", "Today's and this week's classes"],
      ],
      default: "Class schedules",
    },
    category: {
      cases: [
        ["browseTimetables", "Operations"],
        ["timetableSelf", "Portal"],
      ],
      default: "Operations",
    },
    icon: CalendarDays,
    tone: "indigo",
    keywords: ["timetable", "schedule", "periods", "classes", "rooms"],
  },
  {
    id: "module-exams",
    kind: "module",
    to: "/exams",
    access: routeAccess("/exams"),
    title: {
      cases: [
        ["manageExams", "Examination Management"],
        ["bookExams", "Tests & Exams"],
        ["browseExams", "Examination Board"],
      ],
      default: "My Exams",
    },
    description: {
      cases: [
        [
          "manageExams",
          "Date sheets, exam halls and invigilators, scheduled clash-free",
        ],
        ["bookExams", "Schedule tests for your classes in a free classroom"],
        ["browseExams", "The school's exam board and free halls"],
      ],
      default: "Your tests and exams, with exactly where and when",
    },
    category: {
      cases: [
        ["manageExams", "Operations"],
        ["browseExams", "Academics"],
      ],
      default: "Portal",
    },
    icon: FileCheck2,
    tone: "violet",
    keywords: [
      "exam",
      "examination",
      "test",
      "date sheet",
      "paper",
      "hall",
      "invigilator",
      "invigilation",
      "seating",
    ],
  },
  {
    id: "module-homework",
    kind: "module",
    to: "/homework",
    access: routeAccess("/homework"),
    title: {
      cases: [
        ["teachHomework", "Homework & Resources"],
        ["browseHomework", "Homework Board"],
      ],
      default: "My Homework",
    },
    description: {
      cases: [
        [
          "manageHomework",
          "Assignments, submissions and learning resources for every class",
        ],
        [
          "teachHomework",
          "Set homework, grade submissions and share notes with your classes",
        ],
        ["browseHomework", "Every class's assignments and resource library"],
      ],
      default: "What is due, your submissions, feedback and class resources",
    },
    category: {
      cases: [["browseHomework", "Academics"]],
      default: "Portal",
    },
    icon: BookOpenCheck,
    tone: "sky",
    keywords: [
      "homework",
      "assignment",
      "submission",
      "submit",
      "hand in",
      "worksheet",
      "project",
      "due date",
      "resources",
      "notes",
      "study material",
    ],
  },
  {
    id: "module-schedules",
    kind: "module",
    to: "/schedules",
    access: routeAccess("/schedules"),
    title: {
      cases: [
        ["manageScheduling", "Campus Events & Venues"],
        ["bookSchedules", "Campus Events"],
      ],
      default: "My Campus Events",
    },
    description: {
      cases: [
        [
          "manageScheduling",
          "Book halls and campus areas for events, and run the venues",
        ],
        ["bookSchedules", "Book events for your classes in a free room"],
        ["browseSchedules", "The school's event calendar and free rooms"],
      ],
      default: "Upcoming campus events, with where and when",
    },
    category: {
      cases: [
        ["manageScheduling", "Operations"],
        ["bookSchedules", "Academics"],
      ],
      default: "Portal",
    },
    icon: CalendarRange,
    tone: "teal",
    keywords: [
      "event",
      "events",
      "schedule",
      "assembly",
      "venue",
      "room",
      "hall",
      "booking",
      "calendar",
    ],
  },
  {
    id: "module-announcements",
    kind: "module",
    to: "/announcements",
    access: routeAccess("/announcements"),
    title: {
      cases: [
        ["manageAnnouncements", "Announcements & Broadcasts"],
        ["sendAnnouncements", "Class Announcements"],
      ],
      default: "Announcements",
    },
    description: {
      cases: [
        [
          "manageAnnouncements",
          "School-wide notices, scheduling, pinning and alerts",
        ],
        [
          "sendAnnouncements",
          "Message the classes you teach and their families",
        ],
      ],
      default: "Notices from school, results and attendance alerts",
    },
    category: {
      cases: [
        ["manageAnnouncements", "Operations"],
        ["sendAnnouncements", "Academics"],
      ],
      default: "Portal",
    },
    icon: Megaphone,
    tone: "rose",
    keywords: [
      "announcements",
      "notices",
      "notifications",
      "alerts",
      "circular",
      "messages",
      "inbox",
    ],
  },
  {
    id: "module-students",
    kind: "module",
    to: "/students",
    access: routeAccess("/students"),
    title: {
      // A teacher's students are their own; a school overseer's are everyone's
      cases: [
        ["manageStudents", "Students"],
        ["gradebookOversight", "Students"],
        ["attendanceOversight", "Students"],
        ["teaching", "My Students"],
      ],
      default: "Students",
    },
    description: {
      cases: [["manageStudents", "Directory, enrollment and class placement"]],
      default: "Student profiles and guardian contacts",
    },
    category: {
      cases: [
        ["manageStudents", "Operations"],
        ["teaching", "Academics"],
      ],
      default: "Operations",
    },
    icon: GraduationCap,
    tone: "teal",
    keywords: ["students", "directory", "profiles", "learners"],
  },
  {
    id: "module-staff",
    kind: "module",
    to: "/staff",
    access: routeAccess("/staff"),
    title: "Staff & Courses",
    description: {
      cases: [["manageStaff", "Directory, onboarding and the course catalog"]],
      default: "Faculty profiles and teaching assignments",
    },
    category: "Operations",
    icon: Users,
    tone: "amber",
    keywords: ["staff", "faculty", "teachers", "courses", "catalog"],
  },
  {
    id: "module-staff-attendance",
    kind: "module",
    to: "/staff-attendance",
    access: routeAccess("/staff-attendance"),
    title: {
      cases: [
        ["manageStaffAttendance", "Staff Attendance & Leave"],
        ["markStaffAttendance", "Staff Register & Cover"],
        ["viewStaffAttendance", "Staff Register"],
      ],
      default: "My Attendance & Leave",
    },
    description: {
      cases: [
        [
          "manageStaffAttendance",
          "Daily staff register, leave approvals, substitute cover and policy",
        ],
        [
          "markStaffAttendance",
          "Mark the staff register and cover absent teachers' classes",
        ],
        ["viewStaffAttendance", "Who is in, on leave or absent today"],
        ["staffAttendanceSelf", "Check in, apply for leave, see your duties"],
      ],
      default: "Staff attendance reports",
    },
    category: {
      cases: [
        ["viewStaffAttendance", "Operations"],
        ["staffAttendanceSelf", "Portal"],
      ],
      default: "Operations",
    },
    icon: UserCheck,
    tone: "teal",
    keywords: [
      "staff attendance",
      "check in",
      "leave",
      "absence",
      "substitute",
      "cover",
      "register",
    ],
  },
  {
    id: "module-academics",
    kind: "module",
    to: "/academics",
    access: routeAccess("/academics"),
    title: "Academics",
    description: {
      cases: [
        ["manageAcademics", "Terms, grades, sections and class teachers"],
      ],
      default: "Terms, grades and sections at a glance",
    },
    category: "Academics",
    icon: School,
    tone: "slate",
    keywords: ["academics", "terms", "grades", "sections"],
  },
  {
    id: "module-roles",
    kind: "module",
    to: "/roles",
    access: routeAccess("/roles"),
    title: "Roles & Permissions",
    description: "Access control matrix and departments",
    category: "Administration",
    icon: ShieldCheck,
    tone: "rose",
    keywords: ["roles", "permissions", "access", "departments"],
  },
  {
    id: "module-audit-logs",
    kind: "module",
    to: "/audit-logs",
    access: routeAccess("/audit-logs"),
    title: "Audit & Activity Logs",
    description: "Sign-ins, refused requests and every change, by whom",
    category: "Administration",
    icon: FileClock,
    tone: "slate",
    keywords: [
      "audit",
      "logs",
      "activity",
      "security",
      "history",
      "sign-ins",
      "compliance",
    ],
  },
  {
    id: "module-syllabus",
    kind: "module",
    to: "/syllabus",
    access: routeAccess("/syllabus"),
    title: {
      cases: [
        ["syllabusOversight", "Curriculum & Syllabus"],
        ["deliverSyllabus", "Syllabus"],
        ["syllabusSelf", "My Syllabus"],
      ],
      default: "Syllabus",
    },
    description: {
      cases: [
        [
          "manageCurriculum",
          "Set chapters per grade and compare section progress",
        ],
        [
          "syllabusOversight",
          "Grade curricula and section-by-section completion",
        ],
        ["deliverSyllabus", "Tick off topics as your classes cover them"],
        ["syllabusSelf", "Chapters covered and still to come, by subject"],
      ],
      default: "Syllabus progress",
    },
    category: {
      cases: [
        ["syllabusOversight", "Academics"],
        ["deliverSyllabus", "Academics"],
        ["syllabusSelf", "Portal"],
      ],
      default: "Academics",
    },
    icon: BookOpen,
    tone: "emerald",
    keywords: ["syllabus", "curriculum", "units", "topics", "chapters"],
  },
];

/** Tasks inside the modules, found by search. */
const WORKFLOWS: FeatureDefinition[] = [
  {
    id: "workflow-attendance-oversight",
    kind: "workflow",
    to: "/attendance",
    access: CAPABILITIES.attendanceOversight,
    title: "Attendance Oversight & At-Risk Alerts",
    description:
      "Sections still unmarked today and students below the threshold",
    category: "Operations",
    icon: ListChecks,
    tone: "emerald",
    keywords: [
      "chronic",
      "absent",
      "unmarked",
      "daily",
      "homeroom",
      "at risk",
      "watchlist",
    ],
  },
  {
    id: "workflow-take-attendance",
    kind: "workflow",
    to: "/attendance",
    access: CAPABILITIES.takeAttendance,
    title: "Take Class Attendance",
    description: "Open the register for the period under way or your homeroom",
    category: "Academics",
    icon: ClipboardCheck,
    tone: "emerald",
    keywords: [
      "roll call",
      "mark",
      "period",
      "homeroom",
      "register",
      "present",
    ],
  },
  {
    id: "workflow-attendance-history",
    kind: "workflow",
    to: "/attendance",
    access: CAPABILITIES.attendanceSelf,
    title: "Attendance History",
    description: "Day-by-day record, attendance rate and current streak",
    category: "Portal",
    icon: CalendarClock,
    tone: "emerald",
    keywords: [
      "streak",
      "absent days",
      "late",
      "excused",
      "record",
      "calendar",
    ],
  },
  {
    id: "workflow-gradebook",
    kind: "workflow",
    to: "/results",
    access: CAPABILITIES.grading,
    title: "Assessment & Gradebook Manager",
    description: "Create assessments, enter marks and release results",
    category: "Academics",
    icon: FileText,
    tone: "violet",
    keywords: [
      "marks",
      "exams",
      "publish",
      "release",
      "grades",
      "quiz",
      "marks entry",
    ],
  },
  {
    id: "workflow-report-cards",
    kind: "workflow",
    to: "/results",
    access: routeAccess("/results"),
    title: "Official Report Cards",
    description: {
      cases: [
        [
          "gradebookOversight",
          "Term report cards, school overview and grade cohorts",
        ],
        ["grading", "Report cards of the students you teach"],
      ],
      default: "Term report card with subject grades, GPA and rank",
    },
    category: {
      cases: [
        ["grading", "Academics"],
        ["gradebookSelf", "Portal"],
      ],
      default: "Academics",
    },
    icon: Award,
    tone: "violet",
    keywords: [
      "gpa",
      "rank",
      "transcript",
      "subject grades",
      "print",
      "download",
    ],
  },
  {
    id: "workflow-test-feed",
    kind: "workflow",
    to: "/results",
    access: CAPABILITIES.gradebookSelf,
    title: "New & Upcoming Tests",
    description:
      "Results published in the last day, pending and upcoming tests",
    category: "Portal",
    icon: Sparkles,
    tone: "violet",
    keywords: ["new results", "upcoming", "pending", "test feed", "scores"],
  },
  {
    id: "workflow-mastery-growth",
    kind: "workflow",
    to: "/performance",
    access: routeAccess("/performance"),
    title: "Mastery & Growth Analytics",
    description: {
      cases: [
        [
          "gradebookOversight",
          "Mastery bands, grade comparisons and the school's trajectory",
        ],
        ["grading", "A student's subject mastery, stability and growth"],
      ],
      default: "Subject mastery, consistency and month-by-month growth",
    },
    category: "Analytics",
    icon: BarChart3,
    tone: "sky",
    keywords: [
      "percentile",
      "radar",
      "trend",
      "trajectory",
      "stability",
      "bands",
    ],
  },
  {
    id: "workflow-bell-schedule",
    kind: "workflow",
    to: "/timetable",
    access: CAPABILITIES.manageTimetable,
    title: "Bell Schedule & Room Conflicts",
    description:
      "Periods, timetable slots and clash checks for teachers and rooms",
    category: "Operations",
    icon: CalendarClock,
    tone: "indigo",
    keywords: ["periods", "slots", "clash", "calendar", "bell", "rooms"],
  },
  {
    id: "workflow-book-exam",
    kind: "workflow",
    to: "/exams",
    access: CAPABILITIES.bookExams,
    title: "Schedule a Test or Exam",
    description: {
      cases: [
        ["manageExams", "Reserve a hall for any class, with an invigilator"],
      ],
      default: "Schedule a test for your classes in a free classroom",
    },
    category: {
      cases: [["manageExams", "Operations"]],
      default: "Academics",
    },
    icon: CalendarPlus,
    tone: "violet",
    keywords: [
      "book",
      "schedule exam",
      "schedule test",
      "reserve hall",
      "date sheet",
      "clash",
    ],
  },
  {
    id: "workflow-view-exams",
    kind: "workflow",
    to: "/exams",
    access: CAPABILITIES.viewMyExams,
    title: "Exam Date Sheet",
    description: {
      cases: [["browseExams", "Every test and exam, day by day"]],
      default: "Your upcoming tests and exams, day by day",
    },
    category: {
      cases: [["browseExams", "Academics"]],
      default: "Portal",
    },
    icon: FileCheck2,
    tone: "violet",
    keywords: ["date sheet", "exam timetable", "upcoming exams", "next exam"],
  },
  {
    id: "workflow-view-homework",
    kind: "workflow",
    to: "/homework",
    access: CAPABILITIES.viewMyHomework,
    title: {
      cases: [["browseHomework", "Homework Due This Week"]],
      default: "Homework & Due Dates",
    },
    description: {
      cases: [["browseHomework", "Every class's assignments by due date"]],
      default: "What is due, what is overdue, and feedback on your work",
    },
    category: {
      cases: [["browseHomework", "Academics"]],
      default: "Portal",
    },
    icon: BookOpenCheck,
    tone: "sky",
    keywords: ["due", "overdue", "pending homework", "feedback", "marks"],
  },
  {
    id: "workflow-create-homework",
    kind: "workflow",
    to: "/homework",
    access: CAPABILITIES.teachHomework,
    title: "Set Homework",
    description: {
      cases: [
        [
          "manageHomework",
          "Set an assignment for any grade, section or student",
        ],
      ],
      default: "Set an assignment for your classes, with files and a due date",
    },
    category: "Academics",
    icon: NotebookPen,
    tone: "sky",
    keywords: [
      "create assignment",
      "set homework",
      "worksheet",
      "project",
      "grade submissions",
    ],
  },
  {
    id: "workflow-share-resource",
    kind: "workflow",
    to: "/homework",
    access: CAPABILITIES.teachHomework,
    title: "Share a Learning Resource",
    description: {
      cases: [
        [
          "manageHomework",
          "Notes, slides and links for the whole school or any class",
        ],
      ],
      default: "Notes, slides, worksheets and links for your classes",
    },
    category: "Academics",
    icon: Library,
    tone: "sky",
    keywords: ["upload notes", "slides", "study material", "reading", "link"],
  },
  {
    id: "workflow-book-event",
    kind: "workflow",
    to: "/schedules",
    access: CAPABILITIES.bookSchedules,
    title: "Book a Campus Event",
    description: {
      cases: [
        [
          "manageScheduling",
          "Reserve a hall or area for any audience, with a person in charge",
        ],
      ],
      default: "Book an event for your classes in a free room",
    },
    category: {
      cases: [["manageScheduling", "Operations"]],
      default: "Academics",
    },
    icon: CalendarPlus,
    tone: "teal",
    keywords: ["book", "event", "assembly", "reserve room", "clash"],
  },
  {
    id: "workflow-manage-venues",
    kind: "workflow",
    to: "/schedules",
    access: CAPABILITIES.manageScheduling,
    title: "Classrooms & Campus Venues",
    description: "Exam halls, labs and areas: capacity and availability",
    category: "Operations",
    icon: MapPin,
    tone: "teal",
    keywords: [
      "venues",
      "rooms",
      "classrooms",
      "exam hall",
      "auditorium",
      "capacity",
    ],
  },
  {
    id: "workflow-broadcast-announcement",
    kind: "workflow",
    to: "/announcements",
    access: CAPABILITIES.sendAnnouncements,
    title: "Broadcast an Announcement",
    description: {
      cases: [
        [
          "manageAnnouncements",
          "Publish, schedule or pin a notice to any audience",
        ],
      ],
      default: "Send a notice to the sections and students you teach",
    },
    category: {
      cases: [["manageAnnouncements", "Operations"]],
      default: "Academics",
    },
    icon: Send,
    tone: "rose",
    keywords: [
      "broadcast",
      "notice",
      "circular",
      "message parents",
      "schedule",
      "pin",
    ],
  },
  {
    id: "workflow-roles",
    kind: "workflow",
    to: "/roles",
    access: CAPABILITIES.manageRoles,
    title: "Roles, Permissions & Departments",
    description: "Who can do what, system-protected roles and departments",
    category: "Administration",
    icon: KeyRound,
    tone: "rose",
    keywords: ["rbac", "access", "security", "system roles", "departments"],
  },
  {
    id: "workflow-terms-sections",
    kind: "workflow",
    to: "/academics",
    access: routeAccess("/academics"),
    title: "Terms, Grades & Sections",
    description: "Academic years, grade levels, sections and class teachers",
    category: "Academics",
    icon: Layers,
    tone: "slate",
    keywords: [
      "academic year",
      "classes",
      "rooms",
      "teachers",
      "class teacher",
    ],
  },
  {
    id: "workflow-enrollment",
    kind: "workflow",
    to: "/students",
    access: CAPABILITIES.manageStudents,
    title: "Student Enrollment & Guardians",
    description: "Enroll students, place them in sections and link guardians",
    category: "Operations",
    icon: UserPlus,
    tone: "teal",
    keywords: ["enroll", "parent", "admission", "directory", "guardian"],
  },
  {
    id: "workflow-student-lookup",
    kind: "workflow",
    to: "/students",
    access: CAPABILITIES.viewStudents,
    title: "Look Up a Student",
    description: "A student's profile, section and guardian contacts",
    category: "Academics",
    icon: GraduationCap,
    tone: "teal",
    keywords: ["profile", "guardian", "contact", "roster", "admission number"],
  },
  {
    id: "workflow-staff-directory",
    kind: "workflow",
    to: "/staff",
    access: CAPABILITIES.viewStaff,
    title: "Staff Directory & Course Catalog",
    description: "Faculty profiles, onboarding and teaching assignments",
    category: "Operations",
    icon: Users,
    tone: "amber",
    keywords: [
      "onboarding",
      "hire",
      "faculty",
      "teaching assignments",
      "subjects",
    ],
  },
  {
    id: "workflow-curriculum",
    kind: "workflow",
    to: "/syllabus",
    access: routeAccess("/syllabus"),
    title: {
      cases: [
        ["manageCurriculum", "Curriculum Planner & Section Oversight"],
        ["syllabusOversight", "Section Syllabus Oversight"],
      ],
      default: "Curriculum Progress",
    },
    description: {
      cases: [
        [
          "manageCurriculum",
          "Chapters, topic weights, copying a term and sections falling behind",
        ],
        [
          "syllabusOversight",
          "Which sections are ahead or behind in each subject",
        ],
        [
          "deliverSyllabus",
          "Mark topics covered, add teaching notes, finish chapters",
        ],
      ],
      default: "Topics covered and still to come in each subject",
    },
    category: {
      cases: [
        ["syllabusOversight", "Academics"],
        ["deliverSyllabus", "Academics"],
        ["syllabusSelf", "Portal"],
      ],
      default: "Academics",
    },
    icon: BookOpen,
    tone: "emerald",
    keywords: [
      "syllabus",
      "chapters",
      "units",
      "topics",
      "lesson plan",
      "portions",
      "completion",
    ],
  },
  {
    id: "workflow-apply-leave",
    kind: "workflow",
    to: "/staff-attendance",
    access: CAPABILITIES.staffAttendanceSelf,
    title: "Apply for Leave",
    description: "Request leave and see what is left of your allowance",
    category: "Portal",
    icon: UserCheck,
    tone: "teal",
    keywords: ["leave", "time off", "sick", "casual leave", "holiday request"],
  },
  {
    id: "workflow-staff-register",
    kind: "workflow",
    to: "/staff-attendance",
    access: CAPABILITIES.markStaffAttendance,
    title: "Mark the Staff Register",
    description: "Record who is present, late, absent or on duty today",
    category: "Operations",
    icon: ClipboardCheck,
    tone: "teal",
    keywords: ["staff register", "staff present", "staff absent", "roll call"],
  },
  {
    id: "workflow-approve-leave",
    kind: "workflow",
    to: "/staff-attendance",
    access: CAPABILITIES.manageStaffAttendance,
    title: "Approve Staff Leave",
    description: "Pending leave requests, with balances and overlaps checked",
    category: "Operations",
    icon: ListChecks,
    tone: "teal",
    keywords: ["approve leave", "leave requests", "reject leave", "pending"],
  },
  {
    id: "workflow-assign-substitute",
    kind: "workflow",
    to: "/staff-attendance",
    access: CAPABILITIES.markStaffAttendance,
    title: "Assign a Substitute",
    description: "Cover the classes of absent teachers with free colleagues",
    category: "Operations",
    icon: Users,
    tone: "teal",
    keywords: ["substitute", "cover", "relief", "proxy", "free period"],
  },
];

/** Every feature the catalog defines, for checking it is well formed. */
export const FEATURE_DEFINITIONS: readonly FeatureDefinition[] = [
  ...MODULES,
  ...WORKFLOWS,
];

function pick<T>(value: ByCapability<T>, perms: PermissionSet): T {
  if (typeof value !== "object" || value === null || !("cases" in value))
    return value as T;
  for (const [capability, chosen] of value.cases)
    if (hasCapability(perms, capability)) return chosen;
  return value.default;
}

/** A feature is offered only when both it and its page admit the account. */
function admits(def: FeatureDefinition, perms: PermissionSet) {
  return satisfiesGate(perms, def.access) && canOpen(perms, def.to);
}

function resolve(def: FeatureDefinition, perms: PermissionSet): Feature {
  return {
    id: def.id,
    kind: def.kind,
    to: def.to,
    title: pick(def.title, perms),
    description: pick(def.description, perms),
    category: pick(def.category, perms),
    icon: def.icon,
    tone: def.tone,
    keywords: def.keywords,
    badge: def.badge === undefined ? undefined : pick(def.badge, perms),
  };
}

export interface RoleFeatures {
  /** The top-level pages, one tile each. */
  modules: Feature[];
  /** Tasks inside them, offered by search. */
  workflows: Feature[];
}

/**
 * What an account may open from the dashboard, by what its role grants:
 * any role, standard or custom, is offered the pages its permissions open,
 * and one granting none of them nothing.
 */
export function featuresFor(perms: PermissionSet): RoleFeatures {
  return {
    modules: MODULES.filter((d) => admits(d, perms)).map((d) =>
      resolve(d, perms),
    ),
    workflows: WORKFLOWS.filter((d) => admits(d, perms)).map((d) =>
      resolve(d, perms),
    ),
  };
}

function normalize(text: string) {
  return text
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/&/g, " and ")
    .replace(/[^a-z0-9]+/g, " ")
    .trim();
}

// How much a query word counts for, by where it is found
const WEIGHT = { title: 4, keyword: 3, category: 2, description: 1 };

/**
 * The features matching a query, best first. Every word of the query must be
 * found in the title, a keyword, the category or the description; matches in
 * the title count most, and a title starting with the query comes first.
 * Ties keep modules before workflows, then catalog order.
 */
export function searchFeatures(features: Feature[], query: string): Feature[] {
  const q = normalize(query);
  if (!q) return [];
  const words = q.split(" ");
  const scored: { feature: Feature; score: number; order: number }[] = [];
  features.forEach((feature, order) => {
    const title = normalize(feature.title);
    const keywords = feature.keywords.map(normalize);
    const category = normalize(feature.category);
    const description = normalize(feature.description);
    let score = 0;
    for (const word of words) {
      const best = Math.max(
        title.includes(word) ? WEIGHT.title : 0,
        keywords.some((k) => k.includes(word)) ? WEIGHT.keyword : 0,
        category.includes(word) ? WEIGHT.category : 0,
        description.includes(word) ? WEIGHT.description : 0,
      );
      if (best === 0) return; // every word must match somewhere
      score += best;
    }
    if (title.startsWith(q)) score += 10;
    else if (title.includes(q)) score += 5;
    if (feature.kind === "module") score += 0.5;
    scored.push({ feature, score, order });
  });
  return scored
    .sort((a, b) => b.score - a.score || a.order - b.order)
    .map((s) => s.feature);
}

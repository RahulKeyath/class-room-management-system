import {
  Award,
  BarChart3,
  BookOpen,
  CalendarCheck,
  CalendarClock,
  CalendarDays,
  ClipboardCheck,
  FileText,
  GraduationCap,
  KeyRound,
  Layers,
  ListChecks,
  School,
  ShieldCheck,
  Sparkles,
  TrendingUp,
  Trophy,
  UserPlus,
  Users,
  type LucideIcon,
} from "lucide-react";

import { isStandardRole, type StandardRole } from "./lib";

/** The routes the dashboard links to. */
export type FeaturePath =
  | "/students"
  | "/staff"
  | "/attendance"
  | "/roles"
  | "/academics"
  | "/timetable"
  | "/results"
  | "/performance"
  | "/syllabus";

/**
 * Who reaches each route. Mirrors the API's role gates (backend router.go),
 * the sidebar (app-sidebar.tsx) and the pages' own guards (students.tsx,
 * staff.tsx). Nothing is offered to a role outside its route's list, whatever
 * an item below claims, and a custom role reaches none of them.
 */
export const ROUTE_ACCESS: Record<FeaturePath, readonly StandardRole[]> = {
  "/students": ["admin", "staff", "teacher"],
  "/staff": ["admin", "staff"],
  "/attendance": ["admin", "staff", "teacher", "student", "parent"],
  "/roles": ["admin"],
  "/academics": ["admin", "staff"],
  "/timetable": ["admin", "staff", "teacher", "student", "parent"],
  "/results": ["admin", "staff", "teacher", "student", "parent"],
  "/performance": ["admin", "staff", "teacher", "student", "parent"],
  "/syllabus": ["admin", "staff", "teacher", "student", "parent"],
};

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

/** One value for everyone, or one per role (with an optional default). */
type ByRole<T> = T | (Partial<Record<StandardRole, T>> & { default?: T });

interface FeatureDefinition {
  id: string;
  /** A module is a top-level page (a tile); a workflow is a task inside one (search only). */
  kind: "module" | "workflow";
  to: FeaturePath;
  roles: readonly StandardRole[];
  title: ByRole<string>;
  description: ByRole<string>;
  category: ByRole<FeatureCategory>;
  icon: LucideIcon;
  tone: FeatureTone;
  keywords: readonly string[];
  badge?: Partial<Record<StandardRole, FeatureBadgeKey>>;
}

/** A feature as one role sees it. */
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

const ALL_ROLES: readonly StandardRole[] = [
  "admin",
  "staff",
  "teacher",
  "student",
  "parent",
];

/** The top-level pages, in the order of the launcher's tiles. */
const MODULES: FeatureDefinition[] = [
  {
    id: "module-attendance",
    kind: "module",
    to: "/attendance",
    roles: ALL_ROLES,
    title: "Attendance",
    description: {
      admin: "Oversight · today's register and chronic absence",
      staff: "Oversight · today's register and chronic absence",
      teacher: "Mark attendance for the class in front of you",
      student: "My attendance · record, rate and streak",
      parent: "Ward attendance · record, rate and streak",
    },
    category: {
      teacher: "Academics",
      student: "Portal",
      parent: "Portal",
      default: "Operations",
    },
    icon: CalendarCheck,
    tone: "emerald",
    keywords: ["attendance", "present", "absent", "late", "register", "streak"],
    badge: { admin: "at-risk", staff: "at-risk", teacher: "live-session" },
  },
  {
    id: "module-results",
    kind: "module",
    to: "/results",
    roles: ALL_ROLES,
    title: {
      student: "My Results",
      parent: "Academic Results",
      default: "Results & Gradebook",
    },
    description: {
      admin: "Assessments, marks entry and report cards",
      staff: "Assessments, marks entry and report cards",
      teacher: "Set assessments, enter marks and publish",
      student: "Test results, report card and class rank",
      parent: "Your ward's test results and report card",
    },
    category: { student: "Portal", parent: "Portal", default: "Academics" },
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
    badge: { student: "new-results", parent: "new-results" },
  },
  {
    id: "module-performance",
    kind: "module",
    to: "/performance",
    roles: ALL_ROLES,
    title: "Performance Analytics",
    description: {
      admin: "School mastery bands and score trends",
      staff: "School mastery bands and score trends",
      teacher: "Student insights across your subjects",
      student: "Personal growth, mastery and trends",
      parent: "Ward growth, mastery and trends",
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
    roles: ALL_ROLES,
    title: "Timetable",
    description: {
      admin: "Master schedule for every section",
      staff: "Master schedule for every section",
      teacher: "My schedule · periods, classes and rooms",
      student: "My schedule · today's and this week's classes",
      parent: "Ward schedule · classes and teachers",
    },
    category: { student: "Portal", parent: "Portal", default: "Operations" },
    icon: CalendarDays,
    tone: "indigo",
    keywords: ["timetable", "schedule", "periods", "classes", "rooms"],
  },
  {
    id: "module-students",
    kind: "module",
    to: "/students",
    roles: ["admin", "staff", "teacher"],
    title: { teacher: "My Students", default: "Students" },
    description: {
      teacher: "Student profiles and guardian contacts",
      default: "Directory, enrollment and class placement",
    },
    category: { teacher: "Academics", default: "Operations" },
    icon: GraduationCap,
    tone: "teal",
    keywords: ["students", "directory", "profiles", "learners"],
  },
  {
    id: "module-staff",
    kind: "module",
    to: "/staff",
    roles: ["admin", "staff"],
    title: "Staff & Courses",
    description: "Directory, onboarding and the course catalog",
    category: "Operations",
    icon: Users,
    tone: "amber",
    keywords: ["staff", "faculty", "teachers", "courses", "catalog"],
  },
  {
    id: "module-academics",
    kind: "module",
    to: "/academics",
    roles: ["admin", "staff"],
    title: "Academics",
    description: "Terms, grades, sections and class teachers",
    category: "Academics",
    icon: School,
    tone: "slate",
    keywords: ["academics", "terms", "grades", "sections"],
  },
  {
    id: "module-roles",
    kind: "module",
    to: "/roles",
    roles: ["admin"],
    title: "Roles & Permissions",
    description: "Access control matrix and departments",
    category: "Administration",
    icon: ShieldCheck,
    tone: "rose",
    keywords: ["roles", "permissions", "access", "departments"],
  },
  {
    id: "module-syllabus",
    kind: "module",
    to: "/syllabus",
    roles: ALL_ROLES,
    title: {
      admin: "Curriculum & Syllabus",
      staff: "Curriculum & Syllabus",
      teacher: "Syllabus",
      student: "My Syllabus",
      parent: "Ward Syllabus",
    },
    description: {
      admin: "Set chapters per grade and compare section progress",
      staff: "Grade curricula and section-by-section completion",
      teacher: "Tick off topics as your classes cover them",
      student: "Chapters covered and still to come, by subject",
      parent: "Your ward's chapter-by-chapter progress",
    },
    category: { student: "Portal", parent: "Portal", default: "Academics" },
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
    roles: ["admin", "staff"],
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
    roles: ["teacher"],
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
    roles: ["student", "parent"],
    title: {
      parent: "Ward Attendance History",
      default: "My Attendance History",
    },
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
    roles: ["admin", "staff", "teacher"],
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
    roles: ALL_ROLES,
    title: "Official Report Cards",
    description: {
      admin: "Term report cards, school overview and grade cohorts",
      staff: "Term report cards, school overview and grade cohorts",
      teacher: "Report cards of the students you teach",
      default: "Term report card with subject grades, GPA and rank",
    },
    category: { student: "Portal", parent: "Portal", default: "Academics" },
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
    roles: ["student", "parent"],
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
    roles: ALL_ROLES,
    title: "Mastery & Growth Analytics",
    description: {
      admin: "Mastery bands, grade comparisons and the school's trajectory",
      staff: "Mastery bands, grade comparisons and the school's trajectory",
      teacher: "A student's subject mastery, stability and growth",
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
    roles: ["admin", "staff"],
    title: "Bell Schedule & Room Conflicts",
    description:
      "Periods, timetable slots and clash checks for teachers and rooms",
    category: "Operations",
    icon: CalendarClock,
    tone: "indigo",
    keywords: ["periods", "slots", "clash", "calendar", "bell", "rooms"],
  },
  {
    id: "workflow-roles",
    kind: "workflow",
    to: "/roles",
    roles: ["admin"],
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
    roles: ["admin", "staff"],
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
    roles: ["admin", "staff"],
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
    roles: ["teacher"],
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
    roles: ["admin", "staff"],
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
    roles: ALL_ROLES,
    title: {
      admin: "Curriculum Planner & Section Oversight",
      staff: "Section Syllabus Oversight",
      teacher: "Curriculum Progress",
      student: "Curriculum Progress",
      parent: "Ward Curriculum Progress",
    },
    description: {
      admin:
        "Chapters, topic weights, copying a term and sections falling behind",
      staff: "Which sections are ahead or behind in each subject",
      teacher: "Mark topics covered, add teaching notes, finish chapters",
      default: "Topics covered and still to come in each subject",
    },
    category: { student: "Portal", parent: "Portal", default: "Academics" },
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
];

function pick<T>(value: ByRole<T>, role: StandardRole): T {
  if (typeof value !== "object" || value === null) return value;
  const byRole = value as Partial<Record<StandardRole, T>> & { default?: T };
  const chosen = byRole[role] ?? byRole.default;
  if (chosen === undefined) {
    throw new Error(`feature catalog: no value for role "${role}"`);
  }
  return chosen;
}

/** A feature is offered only when both it and its route admit the role. */
function admits(def: FeatureDefinition, role: StandardRole) {
  return def.roles.includes(role) && ROUTE_ACCESS[def.to].includes(role);
}

function resolve(def: FeatureDefinition, role: StandardRole): Feature {
  return {
    id: def.id,
    kind: def.kind,
    to: def.to,
    title: pick(def.title, role),
    description: pick(def.description, role),
    category: pick(def.category, role),
    icon: def.icon,
    tone: def.tone,
    keywords: def.keywords,
    badge: def.badge?.[role],
  };
}

export interface RoleFeatures {
  /** The top-level pages, one tile each. */
  modules: Feature[];
  /** Tasks inside them, offered by search. */
  workflows: Feature[];
}

const NO_FEATURES: RoleFeatures = { modules: [], workflows: [] };

/**
 * What a role may open from the dashboard. A custom role (any slug outside the
 * five standard ones) gets nothing: no page is open to every signed-in account.
 */
export function featuresFor(role: string): RoleFeatures {
  if (!isStandardRole(role)) return NO_FEATURES;
  return {
    modules: MODULES.filter((d) => admits(d, role)).map((d) =>
      resolve(d, role),
    ),
    workflows: WORKFLOWS.filter((d) => admits(d, role)).map((d) =>
      resolve(d, role),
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

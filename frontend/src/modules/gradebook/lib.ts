import type { AssessmentType, GradebookScope } from "@/lib/api";

export { sectionLabel } from "@/modules/attendance/lib";

export const ASSESSMENT_TYPES: { value: AssessmentType; label: string }[] = [
  { value: "exam", label: "Exam" },
  { value: "midterm", label: "Midterm" },
  { value: "final", label: "Final" },
  { value: "quiz", label: "Quiz / Unit test" },
  { value: "assignment", label: "Assignment" },
  { value: "project", label: "Project" },
];

export function typeLabel(type: AssessmentType) {
  return ASSESSMENT_TYPES.find((t) => t.value === type)?.label ?? type;
}

export const GRADE_ABSENT = "AB";
// An excused absence, left out of the student's standing rather than scored zero
export const GRADE_EXCUSED = "EX";

export const EXCUSED_HINT =
  "Excused absence · not counted against the grade or GPA";

// Mirrors the backend's DeriveGrade so the spreadsheet can preview grades as marks are typed
export function deriveGrade(marks: number, total: number) {
  if (total <= 0) return "F";
  const pct = (marks / total) * 100;
  if (pct >= 90) return "A+";
  if (pct >= 80) return "A";
  if (pct >= 70) return "B+";
  if (pct >= 60) return "B";
  if (pct >= 50) return "C";
  return "F";
}

export const GRADE_SCALE = [
  { grade: "A+", range: "90–100%" },
  { grade: "A", range: "80–89%" },
  { grade: "B+", range: "70–79%" },
  { grade: "B", range: "60–69%" },
  { grade: "C", range: "50–59%" },
  { grade: "F", range: "below 50%" },
];

// Literal class strings so Tailwind keeps them; the grade itself is always printed too
const GRADE_TONES: Record<string, string> = {
  "A+": "bg-emerald-500/15 text-emerald-800 dark:text-emerald-200 border-emerald-500/30",
  A: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20",
  "B+": "bg-sky-500/15 text-sky-800 dark:text-sky-200 border-sky-500/30",
  B: "bg-sky-500/10 text-sky-700 dark:text-sky-300 border-sky-500/20",
  C: "bg-amber-500/15 text-amber-900 dark:text-amber-200 border-amber-500/30",
  F: "bg-rose-500/15 text-rose-800 dark:text-rose-200 border-rose-500/30",
  [GRADE_ABSENT]: "bg-muted text-muted-foreground border-border",
  [GRADE_EXCUSED]:
    "bg-sky-500/10 text-sky-800 dark:text-sky-200 border-sky-500/30 border-dashed",
};

export function gradeTone(grade: string) {
  return GRADE_TONES[grade] ?? "bg-muted text-muted-foreground border-border";
}

// "82.5%", or an em dash when there is nothing to show
export function formatPct(value: number | null | undefined) {
  return value === null || value === undefined ? "—" : `${value}%`;
}

// Marks without trailing zeros: 46, 12.5
export function formatMarks(value: number) {
  return Number.isInteger(value)
    ? String(value)
    : value.toFixed(2).replace(/0$/, "");
}

export function formatDate(iso: string) {
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(y, m - 1, d).toLocaleDateString("en-US", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

// "Rank 2 / 30", "Rank 2 (tied) / 30", or why there is none
export function rankLabel(card: {
  class_rank: number;
  rank_tied: boolean;
  rank_withheld: boolean;
  total_cohort: number;
}) {
  if (card.rank_withheld) return "Unranked · most assessments excused";
  if (card.class_rank <= 0) return "Unranked";
  return `Rank ${card.class_rank}${card.rank_tied ? " (tied)" : ""} / ${card.total_cohort}`;
}

// The 403 refusing a subject teacher a view that spans every course (the
// backend's ErrClassTeacherOnly), as opposed to a student they do not teach
export function isClassTeacherOnly(err: unknown) {
  const message = err instanceof Error ? err.message : "";
  return (
    message.startsWith("API Error 403") && message.includes("class teacher")
  );
}

// The 400 refusing a parent a child who is not theirs (a stale ?student_id=),
// as opposed to an error that switching children would not cure
export function isNotYourChild(err: unknown) {
  const message = err instanceof Error ? err.message : "";
  return (
    message.startsWith("API Error 400") &&
    message.includes("not one of your children")
  );
}

// The school report's query key, shared with the page's print button
export function institutionalReportKey(
  institution: number | undefined,
  termId: number | undefined,
) {
  return ["gradebook", "institutional-overview", institution, termId];
}

export function rosterQueryKey(
  institution: number | undefined,
  assessmentId: number,
) {
  return ["gradebook", "roster", institution, assessmentId];
}

/**
 * The query keys of one student's results. The scope is part of each, so an
 * account that both grades and has wards keeps its own results (scope "self")
 * apart from its faculty look-ups, and panels reading the same results share
 * one cache entry.
 */
export const learnerKeys = {
  reportCard: (
    institutionId: number | undefined,
    termId: number | undefined,
    studentId: number | undefined,
    scope?: GradebookScope,
  ) =>
    [
      "gradebook",
      "report-card",
      institutionId,
      termId,
      studentId,
      scope ?? "any",
    ] as const,
  testFeed: (
    institutionId: number | undefined,
    termId: number | undefined,
    studentId: number | undefined,
    courseId: number | undefined,
    scope?: GradebookScope,
  ) =>
    [
      "gradebook",
      "test-feed",
      institutionId,
      termId,
      studentId,
      courseId,
      scope ?? "any",
    ] as const,
  performance: (
    institutionId: number | undefined,
    termId: number | undefined,
    studentId: number | undefined,
    scope?: GradebookScope,
  ) =>
    [
      "gradebook",
      "performance",
      institutionId,
      termId,
      studentId,
      scope ?? "any",
    ] as const,
};

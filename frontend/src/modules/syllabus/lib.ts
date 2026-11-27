import type {
  CurriculumCoverage,
  SyllabusProgress,
  TopicProgress,
  UnitProgress,
} from "@/lib/api";

// Mirrors the API's bounds (backend/internal/syllabus/handler.go)
export const LIMITS = {
  unitTitle: 150,
  topicTitle: 200,
  description: 2000,
  minPeriods: 1,
  maxPeriods: 50,
};

/** Which topics a checklist shows. */
export type TopicFilter = "all" | "completed" | "remaining";

export const TOPIC_FILTERS: { value: TopicFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "completed", label: "Completed" },
  { value: "remaining", label: "Remaining" },
];

/**
 * The chapters with only the topics a filter keeps. Filtered, a chapter left
 * with no topics is dropped; unfiltered, every chapter stays, empty or not.
 * Progress figures are untouched: they are always the whole chapter's.
 */
export function filterUnits(
  units: UnitProgress[],
  filter: TopicFilter,
): UnitProgress[] {
  if (filter === "all") return units;
  const keep = (t: TopicProgress) =>
    filter === "completed" ? t.is_completed : !t.is_completed;
  return units
    .map((u) => ({ ...u, topics: u.topics.filter(keep) }))
    .filter((u) => u.topics.length > 0);
}

/** How many topics each filter would show, for the pills. */
export function filterCounts(units: UnitProgress[]) {
  let completed = 0;
  let total = 0;
  for (const u of units) {
    total += u.topics.length;
    completed += u.topics.filter((t) => t.is_completed).length;
  }
  return { all: total, completed, remaining: total - completed };
}

export type ChapterStatus =
  | "empty"
  | "not-started"
  | "in-progress"
  | "complete";

export function chapterStatus(p: SyllabusProgress): ChapterStatus {
  if (p.total_topics === 0) return "empty";
  if (p.completed_topics === p.total_topics) return "complete";
  if (p.completed_topics === 0) return "not-started";
  return "in-progress";
}

/** "66.7%", as the server computed it (never recomputed here). */
export function formatPercent(value: number) {
  return `${value}%`;
}

export function periodsLabel(n: number) {
  return n === 1 ? "1 period" : `${n} periods`;
}

/** "4 of 7 topics", with the periods when topics are weighted unevenly. */
export function progressLabel(p: SyllabusProgress) {
  const topics = `${p.completed_topics} of ${p.total_topics} topics`;
  return p.total_periods === p.total_topics
    ? topics
    : `${topics} · ${p.completed_periods} of ${periodsLabel(p.total_periods)}`;
}

/** Today's date as YYYY-MM-DD, in local time. */
export function todayISO(now = new Date()) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/** A topic still to cover whose target date has passed. */
export function isOverdue(topic: TopicProgress, today: string) {
  return (
    !topic.is_completed &&
    topic.target_date !== null &&
    topic.target_date < today
  );
}

/** "4 Dec 2026" from "YYYY-MM-DD" (a calendar day) or an ISO timestamp. */
export function formatDay(value: string) {
  const date = /^\d{4}-\d{2}-\d{2}$/.test(value)
    ? (() => {
        const [y, m, d] = value.split("-").map(Number);
        return new Date(y, m - 1, d);
      })()
    : new Date(value);
  return date.toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

/** The list with the item at index moved one place up (-1) or down (+1). */
export function moveItem<T>(items: readonly T[], index: number, delta: -1 | 1) {
  const to = index + delta;
  if (index < 0 || index >= items.length || to < 0 || to >= items.length)
    return [...items];
  const next = [...items];
  [next[index], next[to]] = [next[to], next[index]];
  return next;
}

/** Whether a term's blueprint for a grade and course has chapters. */
export function hasBlueprint(
  coverage: CurriculumCoverage[] | undefined,
  gradeId: number | undefined,
  courseId: number | undefined,
) {
  return (
    coverage?.some((c) => c.grade_id === gradeId && c.course_id === courseId) ??
    false
  );
}

// Query keys. Everything under "syllabus" is refreshed after a change.
export const syllabusKeys = {
  all: ["syllabus"] as const,
  curriculum: (
    institution: number | undefined,
    termId: number | undefined,
    gradeId: number | undefined,
    courseId: number | undefined,
  ) => ["syllabus", "curriculum", institution, termId, gradeId, courseId],
  oversight: (
    institution: number | undefined,
    termId: number | undefined,
    gradeId: number | undefined,
    courseId: number | undefined,
  ) => ["syllabus", "oversight", institution, termId, gradeId, courseId],
  teaching: (institution: number | undefined, termId: number | undefined) => [
    "syllabus",
    "teaching",
    institution,
    termId,
  ],
  section: (
    institution: number | undefined,
    sectionId: number,
    courseId: number,
  ) => ["syllabus", "section", institution, sectionId, courseId],
  learner: (institution: number | undefined, studentId: number | undefined) => [
    "syllabus",
    "learner",
    institution,
    studentId,
  ],
};

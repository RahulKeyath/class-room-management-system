import type { DayTimetableResponse, StudentReportCard } from "@/lib/api";
import { hasCapability, type PermissionSet } from "@/lib/permissions";

/** The dashboard summary's query key prefix; every account's summary sits under it. */
export const DASHBOARD_SUMMARY_KEY = ["dashboard", "summary"] as const;

/**
 * Today's date on the local calendar, "YYYY-MM-DD". Not
 * toISOString().slice(0, 10), which is the UTC date and runs a day ahead or
 * behind late at night.
 */
export function localIsoDate(d = new Date()): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

/** The local wall-clock time, "HH:MM", comparable with timetable times. */
export function localTime(d = new Date()): string {
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

/**
 * Where a ranked student stands in their cohort, 0–100 (the top of the class
 * is 100, the bottom 0), or null when there is no rank to measure: withheld,
 * unranked (class_rank 0) or an empty cohort. A cohort of one is the top.
 */
export function classPercentile(
  card:
    | Pick<StudentReportCard, "class_rank" | "total_cohort" | "rank_withheld">
    | undefined,
): number | null {
  if (!card || card.rank_withheld) return null;
  const { class_rank: rank, total_cohort: cohort } = card;
  if (rank <= 0 || cohort <= 0 || rank > cohort) return null;
  if (cohort === 1) return 100;
  return Math.round(((cohort - rank) / (cohort - 1)) * 100);
}

/** 1st, 2nd, 3rd, 4th … 11th, 12th, 13th … 21st. */
export function ordinal(n: number): string {
  const mod100 = n % 100;
  if (mod100 >= 11 && mod100 <= 13) return `${n}th`;
  switch (n % 10) {
    case 1:
      return `${n}st`;
    case 2:
      return `${n}nd`;
    case 3:
      return `${n}rd`;
    default:
      return `${n}th`;
  }
}

export type Tone = "success" | "warning" | "destructive" | "neutral";

/** Attendance against the school's thresholds: 90%+ healthy, 75–89% watch, below 75% at risk. */
export function attendanceTone(rate: number | null | undefined): Tone {
  if (rate === null || rate === undefined) return "neutral";
  if (rate >= 90) return "success";
  if (rate >= 75) return "warning";
  return "destructive";
}

/**
 * A learner's academic average for display: the analytics' average when they
 * measured a subject, else the report card's when it has a graded subject,
 * else "—". A real 0% (an unexcused absence scores zero) shows as "0%"; only a
 * learner with no graded result has no average.
 */
export function learnerAverage(
  perf: { overall_average: number; subject_insights: unknown[] } | undefined,
  card: { percentage: number; graded_subject_count: number } | undefined,
): string {
  const hasAnalytics = perf !== undefined && perf.subject_insights.length > 0;
  const hasReportCard = card !== undefined && card.graded_subject_count > 0;
  if (hasAnalytics) return `${perf.overall_average}%`;
  if (hasReportCard) return `${card.percentage}%`;
  return "—";
}

/** The mean, rounded to one decimal, or null for no values. */
export function mean(values: number[]): number | null {
  if (values.length === 0) return null;
  const sum = values.reduce((a, v) => a + v, 0);
  return Math.round((sum / values.length) * 10) / 10;
}

/** "Welcome back, Emily": the first name, without an honorific. */
export function firstName(name: string): string {
  return (
    name
      .replace(/^(Dr|Mr|Mrs|Ms|Prof)\.?\s+/i, "")
      .trim()
      .split(/\s+/)[0] ?? ""
  );
}

/** A count with its noun: "1 section", "3 sections". */
export function plural(n: number, one: string, many = `${one}s`) {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

/** A day's slots in bell order. */
export function orderedSlots(day: DayTimetableResponse) {
  return [...day.slots].sort((a, b) => a.period_number - b.period_number);
}

/** Why a day has no classes: the weekend, no term, or simply none booked. */
export function noClassesMessage(day: DayTimetableResponse, whose: string) {
  if (day.day_of_week >= 6)
    return `It's ${day.day_name} — no classes are scheduled.`;
  if (!day.term) return "No academic term covers today.";
  return `No classes on ${whose} timetable for ${day.day_name}.`;
}

/**
 * Which parts of the dashboard an account's grants bring, as the API decides
 * (dashboard.Summary): the school's figures with any school permission, its
 * own teaching with teaching delivery (when it also oversees the school, only
 * once it teaches, which the server alone knows), and its own learning with
 * self-service. Shown while the summary loads; the summary's answer wins.
 */
export function expectedSections(perms: PermissionSet) {
  const oversees =
    hasCapability(perms, "attendanceOversight") ||
    hasCapability(perms, "gradebookOversight");
  return {
    school:
      oversees ||
      hasCapability(perms, "viewStudents") ||
      hasCapability(perms, "viewStaff"),
    teacher: hasCapability(perms, "teaching") && !oversees,
    // Not academics.timetable_self, which teaching roles hold for their own week
    learner:
      hasCapability(perms, "attendanceSelf") ||
      hasCapability(perms, "gradebookSelf") ||
      hasCapability(perms, "syllabusSelf"),
  };
}

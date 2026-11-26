import type { AssessmentType } from "@/lib/api";

// The student's own scores in the accent; peaks, the mastery boundary and other
// formats in a neutral gray (see styles.css). There is no class series.
export const SELF = "var(--series-self)";
export const REFERENCE = "var(--series-reference)";
export const SURFACE = "var(--card)";
// Marks draw without an entrance animation, so a chart is never left half-drawn

export const axis = {
  stroke: "var(--border)",
  tick: { fill: "var(--muted-foreground)", fontSize: 12 },
};
export const tooltipStyle = {
  contentStyle: {
    borderRadius: 8,
    border: "1px solid var(--border)",
    background: "var(--popover)",
    color: "var(--popover-foreground)",
    fontSize: 12,
  },
  labelStyle: { color: "var(--popover-foreground)", fontWeight: 600 },
  formatter: (value: unknown) => `${value}%`,
};
export const legendStyle = { fontSize: 12 };
// Legend text stays in the text colour; the swatch beside it carries the series
export const legendText = (value: string) => (
  <span style={{ color: "var(--muted-foreground)" }}>{value}</span>
);

// Names short enough for an axis, and for a sentence; typeLabel is used elsewhere
export const FORMATS: Record<
  AssessmentType,
  { short: string; plural: string }
> = {
  exam: { short: "Exam", plural: "exams" },
  midterm: { short: "Midterm", plural: "midterms" },
  final: { short: "Final", plural: "finals" },
  quiz: { short: "Quiz", plural: "quizzes" },
  assignment: { short: "Assignment", plural: "assignments" },
  project: { short: "Project", plural: "projects" },
};

// "Finals", "Quizzes": a format as a heading
export function formatTitle(type: AssessmentType) {
  const plural = FORMATS[type]?.plural ?? type;
  return plural[0].toUpperCase() + plural.slice(1);
}

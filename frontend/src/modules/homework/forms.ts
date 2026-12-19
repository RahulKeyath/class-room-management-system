import type {
  GradeInput,
  HomeworkAudience,
  HomeworkTarget,
  SubmissionMode,
} from "@/lib/api";
import { MAX_MARKS, isWebUrl, type DraftAttachment } from "./lib";

/*
 * What the homework forms check before sending (the API checks it all
 * again): each returns the first problem, worded for the person, or null.
 */

/** A select's "none chosen" value. */
export const NONE = "none";

/** Where a resource's content comes from. */
export type Source = "file" | "link";

// At most two decimal places, as the API stores marks (within float error)
function twoDecimals(m: number): boolean {
  return Math.abs(Math.round(m * 100) - m * 100) < 1e-6;
}

/** Why the work may not be handed in as it stands, or null. */
export function handInProblem(
  mode: SubmissionMode,
  text: string,
  drafts: readonly DraftAttachment[],
): string | null {
  if (drafts.some((d) => d.kind === "uploading"))
    return "Wait for the uploads to finish.";
  const files = drafts.filter((d) => d.kind === "file").length;
  const hasText = text.trim() !== "";
  switch (mode) {
    case "file_only":
      if (drafts.some((d) => d.kind === "link"))
        return "Remove links: this assignment accepts uploaded files only.";
      return files > 0 ? null : "Upload at least one file to hand in.";
    case "text_only":
      return hasText ? null : "Write your answer to hand it in.";
    case "file_or_text":
      return hasText || drafts.length > 0
        ? null
        : "Write an answer or add a file to hand in.";
    default:
      return "Nothing is handed in for this assignment.";
  }
}

/**
 * What is wrong with the form, field by field (the API checks again). A due
 * date that has passed is refused for a new assignment, and for a draft
 * being published (publishing); any other edit may keep it.
 */
export function assignmentProblem(v: {
  title: string;
  courseId: string;
  targets: readonly HomeworkTarget[];
  dueAt: string | undefined;
  isNew: boolean;
  publishing?: boolean;
  allowLate: boolean;
  cutoffAt: string | undefined | null;
  mode: SubmissionMode;
  maxMarks: string;
  uploading: boolean;
  now?: Date;
}): string | null {
  if (!v.title.trim()) return "Give it a title.";
  if (v.courseId === NONE) return "Choose the course it is for.";
  if (v.targets.length === 0) return "Choose who it is for.";
  if (!v.dueAt) return "Give a due date and time that exists.";
  const due = Date.parse(v.dueAt);
  if ((v.isNew || v.publishing) && due <= (v.now ?? new Date()).getTime())
    return "The due date has already passed.";
  if (v.mode !== "no_submission" && v.allowLate && v.cutoffAt !== null) {
    if (v.cutoffAt === undefined)
      return "Give a late cut-off that exists, or none.";
    if (Date.parse(v.cutoffAt) <= due)
      return "The late cut-off must be after the due date.";
  }
  if (v.mode !== "no_submission" && v.maxMarks.trim() !== "") {
    const m = Number(v.maxMarks);
    if (!Number.isFinite(m) || m <= 0 || m > MAX_MARKS)
      return `Marks must be more than 0 and at most ${MAX_MARKS}.`;
    if (!twoDecimals(m)) return "Marks have at most two decimal places.";
  }
  if (v.uploading) return "Wait for the uploads to finish.";
  return null;
}

/** What is wrong with the form (the API checks again), or null. */
export function resourceProblem(v: {
  title: string;
  audience: HomeworkAudience;
  targets: readonly HomeworkTarget[];
  source: Source;
  file: readonly DraftAttachment[];
  url: string;
}): string | null {
  if (!v.title.trim()) return "Give it a title.";
  if (v.audience !== "school" && v.targets.length === 0)
    return "Choose who it is for.";
  if (v.source === "file") {
    if (v.file.some((d) => d.kind === "uploading"))
      return "Wait for the upload to finish.";
    if (!v.file.some((d) => d.kind === "file")) return "Upload the file.";
  } else if (!isWebUrl(v.url)) {
    return "Enter a full http:// or https:// address.";
  }
  return null;
}

/** Why a grade (or a return) may not be sent as it stands, or null. */
export function gradeProblem(
  action: GradeInput["action"],
  marks: string,
  feedback: string,
  maxMarks: number | null,
): string | null {
  if (action === "return")
    return feedback.trim()
      ? null
      : "Say what to change: returning work needs feedback.";
  if (maxMarks !== null) {
    if (marks.trim() === "") return `Give marks out of ${maxMarks}.`;
    const m = Number(marks);
    if (!Number.isFinite(m) || m < 0 || m > maxMarks)
      return `Marks must be between 0 and ${maxMarks}.`;
    if (!twoDecimals(m)) return "Marks have at most two decimal places.";
  }
  return null;
}

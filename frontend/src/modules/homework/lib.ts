import type {
  AssignmentItem,
  AssignmentStatus,
  AssignmentType,
  AttachmentInput,
  HomeworkAttachment,
  HomeworkAudience,
  HomeworkTarget,
  LearnerState,
  ResourceStatus,
  ResourceType,
  RosterState,
  SubmissionMode,
  SubmissionStatus,
} from "@/lib/api";
import { formatClock, formatDay } from "@/modules/scheduling/lib";

/**
 * Every homework query starts with this key, so one invalidation after a
 * change refreshes the figures, lists, rosters and details. List keys hold
 * the institution at index 2 (see sameInstitutionPlaceholder).
 */
export const HOMEWORK_KEY = ["homework"] as const;

export const homeworkKeys = {
  all: HOMEWORK_KEY,
  summary: (institutionId: number | undefined, wardId: number | undefined) =>
    [...HOMEWORK_KEY, "summary", institutionId, wardId] as const,
  my: (institutionId: number | undefined, filters: unknown) =>
    [...HOMEWORK_KEY, "my", institutionId, filters] as const,
  board: (institutionId: number | undefined, filters: unknown) =>
    [...HOMEWORK_KEY, "board", institutionId, filters] as const,
  detail: (
    institutionId: number | undefined,
    id: number,
    wardId: number | undefined,
  ) => [...HOMEWORK_KEY, "detail", institutionId, id, wardId] as const,
  roster: (institutionId: number | undefined, id: number, filters: unknown) =>
    [...HOMEWORK_KEY, "roster", institutionId, id, filters] as const,
  submission: (
    institutionId: number | undefined,
    assignmentId: number,
    submissionId: number,
  ) =>
    [
      ...HOMEWORK_KEY,
      "submission",
      institutionId,
      assignmentId,
      submissionId,
    ] as const,
  resources: (
    institutionId: number | undefined,
    scope: "my" | "library",
    filters: unknown,
  ) => [...HOMEWORK_KEY, "resources", institutionId, scope, filters] as const,
  resource: (
    institutionId: number | undefined,
    id: number,
    wardId: number | undefined,
  ) => [...HOMEWORK_KEY, "resource", institutionId, id, wardId] as const,
  options: (institutionId: number | undefined, q: string) =>
    [...HOMEWORK_KEY, "options", institutionId, q] as const,
};

/**
 * Keeps an assignment's roster on screen while its filters or search
 * change, as sameInstitutionPlaceholder does for lists, but never across
 * assignments: roster keys hold the institution at index 2 and the
 * assignment at index 3, and both must match.
 */
export function sameRosterPlaceholder<TData>(
  institutionId: number | undefined,
  assignmentId: number,
) {
  return (
    previousData: TData | undefined,
    previousQuery: { queryKey: readonly unknown[] } | undefined,
  ): TData | undefined =>
    previousQuery?.queryKey[2] === institutionId &&
    previousQuery?.queryKey[3] === assignmentId
      ? previousData
      : undefined;
}

// ── What the API accepts for a file (backend/internal/storage) ──────────

/** One file's limit, unless the API says otherwise (options). */
export const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;
/** Files and links on one assignment or submission. */
export const MAX_ATTACHMENTS = 5;
/** Every extension an upload may have (storage.AllowedExtensions). */
export const ALLOWED_EXTENSIONS = [
  ".csv",
  ".doc",
  ".docx",
  ".jpeg",
  ".jpg",
  ".pdf",
  ".png",
  ".ppt",
  ".pptx",
  ".txt",
  ".webp",
  ".xls",
  ".xlsx",
  ".zip",
] as const;

export const MAX_TITLE = 160;
export const MAX_INSTRUCTIONS = 20_000;
export const MAX_DESCRIPTION = 5_000;
export const MAX_TEXT_RESPONSE = 50_000;
export const MAX_FEEDBACK = 5_000;
export const MAX_LABEL = 160;
export const MAX_URL = 500;
export const MAX_MARKS = 1000;

/** "1.2 MB", "340 KB", "12 B". */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  const mb = bytes / (1024 * 1024);
  return `${mb < 10 ? mb.toFixed(1) : Math.round(mb)} MB`;
}

/** A name's extension, lower-cased with its dot (".pdf"), or "". */
export function fileExtension(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot).toLowerCase() : "";
}

/**
 * Why a file may not be uploaded (too big, empty, a type the API refuses),
 * or null. The API checks again, by content: this only spares a doomed
 * upload.
 */
export function fileProblem(
  file: Pick<File, "name" | "size">,
  maxBytes: number = MAX_UPLOAD_BYTES,
  allowed: readonly string[] = ALLOWED_EXTENSIONS,
): string | null {
  if (file.size <= 0) return `${file.name} is empty.`;
  if (file.size > maxBytes)
    return `${file.name} is larger than ${formatBytes(maxBytes)}.`;
  const ext = fileExtension(file.name);
  if (!ext || !allowed.includes(ext))
    return `${file.name}: ${ext || "files without an extension"} cannot be uploaded. Allowed: ${allowed.join(" ")}.`;
  return null;
}

/**
 * A link as the API takes it: http or https, a host, no credentials, no
 * spaces. Anything else (javascript:, data:, a bare word) is refused.
 */
export function isWebUrl(raw: string): boolean {
  const value = raw.trim();
  if (!value || value.length > MAX_URL || /\s/.test(value)) return false;
  try {
    const url = new URL(value);
    return (
      (url.protocol === "https:" || url.protocol === "http:") &&
      url.hostname !== "" &&
      url.username === "" &&
      url.password === ""
    );
  } catch {
    return false;
  }
}

// ── Attachments being written ───────────────────────────────────────────

/** An attachment on a form: uploaded (or kept), on its way up, or a link. */
export type DraftAttachment =
  | {
      key: string;
      kind: "file";
      fileId: number;
      name: string;
      size: number;
      label: string;
    }
  | { key: string; kind: "uploading"; name: string; size: number }
  | { key: string; kind: "link"; url: string; label: string };

/** A saved item's attachments, as a form starts with them. */
export function draftsFrom(
  attachments: readonly HomeworkAttachment[],
): DraftAttachment[] {
  return attachments.map((a) =>
    a.attachment_type === "file" && a.file_object_id
      ? {
          key: `f${a.file_object_id}`,
          kind: "file",
          fileId: a.file_object_id,
          name: a.file_name,
          size: a.byte_size,
          label: a.label,
        }
      : {
          key: `l${a.id}`,
          kind: "link",
          url: a.external_url,
          label: a.label,
        },
  );
}

/** A form's attachments as the API takes them (uploads still going: none). */
export function attachmentInputs(
  drafts: readonly DraftAttachment[],
): AttachmentInput[] {
  const out: AttachmentInput[] = [];
  for (const d of drafts) {
    if (d.kind === "file")
      out.push({
        file_object_id: d.fileId,
        ...(d.label ? { label: d.label } : {}),
      });
    else if (d.kind === "link")
      out.push({
        external_url: d.url,
        ...(d.label ? { label: d.label } : {}),
      });
  }
  return out;
}

// ── Labels ──────────────────────────────────────────────────────────────

export const TYPE_LABELS: Record<AssignmentType, string> = {
  homework: "Homework",
  assignment: "Assignment",
  project: "Project",
  worksheet: "Worksheet",
};

export const TYPE_CLASSES: Record<AssignmentType, string> = {
  homework: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  assignment:
    "bg-indigo-500/10 text-indigo-700 border-indigo-500/25 dark:text-indigo-300",
  project:
    "bg-violet-500/10 text-violet-700 border-violet-500/25 dark:text-violet-300",
  worksheet:
    "bg-teal-500/10 text-teal-700 border-teal-500/25 dark:text-teal-300",
};

export const MODE_LABELS: Record<SubmissionMode, string> = {
  file_or_text: "Files or a written answer",
  file_only: "Files only",
  text_only: "Written answer only",
  no_submission: "Nothing to hand in",
};

export const STATUS_LABELS: Record<AssignmentStatus, string> = {
  draft: "Draft",
  published: "Published",
  closed: "Closed",
  archived: "Archived",
};

export const STATUS_CLASSES: Record<AssignmentStatus, string> = {
  draft: "bg-muted text-muted-foreground border-border",
  published:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  closed:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  archived: "bg-muted text-muted-foreground border-border",
};

/** The statuses an assignment may move to from each (the API's). */
export const STATUS_MOVES: Record<AssignmentStatus, AssignmentStatus[]> = {
  draft: ["published"],
  published: ["closed", "archived"],
  closed: ["published", "archived"],
  archived: ["published", "closed"],
};

export const STATUS_ACTIONS: Record<AssignmentStatus, string> = {
  draft: "Back to draft",
  published: "Publish",
  closed: "Close to submissions",
  archived: "Archive",
};

export const LEARNER_STATE_LABELS: Record<LearnerState, string> = {
  pending: "To do",
  overdue: "Overdue",
  submitted: "Handed in",
  returned: "Returned for revision",
  graded: "Graded",
  info: "For information",
};

export const LEARNER_STATE_CLASSES: Record<LearnerState, string> = {
  pending: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  overdue: "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  submitted:
    "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  returned:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  graded:
    "bg-violet-500/10 text-violet-700 border-violet-500/25 dark:text-violet-300",
  info: "bg-muted text-muted-foreground border-border",
};

export const SUBMISSION_STATUS_LABELS: Record<SubmissionStatus, string> = {
  draft: "Draft saved",
  submitted: "Handed in",
  resubmitted: "Handed in again",
  returned: "Returned for revision",
  graded: "Graded",
};

export const ROSTER_STATE_LABELS: Record<RosterState, string> = {
  missing: "Not handed in",
  submitted: "To grade",
  late: "Late",
  returned: "Returned",
  graded: "Graded",
};

export const ROSTER_STATE_CLASSES: Record<
  Exclude<RosterState, "late">,
  string
> = {
  missing: "bg-muted text-muted-foreground border-border",
  submitted: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  returned:
    "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  graded:
    "bg-violet-500/10 text-violet-700 border-violet-500/25 dark:text-violet-300",
};

export const RESOURCE_TYPE_LABELS: Record<ResourceType, string> = {
  notes: "Notes",
  slides: "Slides",
  worksheet: "Worksheet",
  reading: "Reading",
  video_link: "Video",
  reference_link: "Reference link",
  past_paper: "Past paper",
  other: "Other",
};

export const RESOURCE_STATUS_LABELS: Record<ResourceStatus, string> = {
  draft: "Draft",
  published: "Published",
  archived: "Archived",
};

export const AUDIENCE_LABELS: Record<HomeworkAudience, string> = {
  school: "Whole school",
  grades: "Grades",
  sections: "Sections",
  individuals: "Students",
};

/** Who an item is for: "Grade 10-A, Grade 10-B +2", "Whole school". */
export function targetSummary(item: {
  audience_type: HomeworkAudience;
  targets: readonly HomeworkTarget[];
}): string {
  if (item.audience_type === "school") return "Whole school";
  const names = item.targets
    .slice(0, 3)
    .map((t) => t.label || `#${t.id}`)
    .join(", ");
  const more = item.targets.length > 3 ? ` +${item.targets.length - 3}` : "";
  return names ? `${names}${more}` : "No one yet";
}

/** "Mon, 7 Dec 2026 · 17:00", in the viewer's zone. */
export function formatDue(iso: string): string {
  return `${formatDay(iso)} · ${formatClock(iso)}`;
}

/** "18 / 20", "18", or "" when not marked. */
export function marksLabel(
  marks: number | null | undefined,
  max: number | null | undefined,
): string {
  if (marks === null || marks === undefined) return "";
  return max === null || max === undefined ? `${marks}` : `${marks} / ${max}`;
}

// ── How soon ────────────────────────────────────────────────────────────

export type UrgencyTone = "overdue" | "soon" | "later" | "done" | "muted";

export const URGENCY_CLASSES: Record<UrgencyTone, string> = {
  overdue: "bg-rose-500/10 text-rose-700 border-rose-500/25 dark:text-rose-300",
  soon: "bg-amber-500/10 text-amber-800 border-amber-500/30 dark:text-amber-300",
  later: "bg-sky-500/10 text-sky-700 border-sky-500/25 dark:text-sky-300",
  done: "bg-emerald-500/10 text-emerald-700 border-emerald-500/25 dark:text-emerald-300",
  muted: "bg-muted text-muted-foreground border-border",
};

/**
 * How soon an assignment is due, in the viewer's days: "Overdue",
 * "Due today", "Due tomorrow", "Due in 3 days", "Due 12 Jan". Work handed
 * in (a learner's state) and assignments no longer open say so instead.
 */
export function dueUrgency(
  item: Pick<AssignmentItem, "due_at" | "status" | "learner_state">,
  now: Date = new Date(),
): { label: string; tone: UrgencyTone } {
  const state = item.learner_state;
  if (state === "submitted" || state === "graded")
    return { label: LEARNER_STATE_LABELS[state], tone: "done" };
  if (state === "returned") return { label: "Returned", tone: "soon" };
  if (item.status === "draft") return { label: "Draft", tone: "muted" };
  if (item.status === "archived") return { label: "Archived", tone: "muted" };
  const due = new Date(item.due_at);
  if (due.getTime() <= now.getTime())
    return state === "info" || item.status === "closed"
      ? { label: "Past due date", tone: "muted" }
      : { label: "Overdue", tone: "overdue" };
  if (item.status === "closed") return { label: "Closed", tone: "muted" };
  const day = (d: Date) =>
    Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86_400_000;
  const days = day(due) - day(now);
  if (days <= 0) return { label: "Due today", tone: "soon" };
  if (days === 1) return { label: "Due tomorrow", tone: "soon" };
  if (days < 7) return { label: `Due in ${days} days`, tone: "later" };
  return {
    label: `Due ${due.toLocaleDateString(undefined, { day: "numeric", month: "short" })}`,
    tone: "later",
  };
}

/** Now and seven days on, as the board's "due next 7 days" figure counts. */
export function nextSevenDays(now: Date = new Date()): {
  due_from: string;
  due_to: string;
} {
  const end = new Date(now.getTime() + 7 * 86_400_000);
  return { due_from: now.toISOString(), due_to: end.toISOString() };
}

/** A tab of the page, as ?tab= names it. */
export const HOMEWORK_TABS = ["my", "board", "resources"] as const;
export type HomeworkTab = (typeof HOMEWORK_TABS)[number];

export function isHomeworkTab(v: unknown): v is HomeworkTab {
  return (HOMEWORK_TABS as readonly unknown[]).includes(v);
}

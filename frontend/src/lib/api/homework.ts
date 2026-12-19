import {
  fetchAPI,
  fetchFile,
  queryString,
  uploadFile,
  type DownloadedFile,
} from "./client";

/*
 * ── Homework, submissions and learning resources (backend/internal/homework) ──
 *
 * An assignment is set for sections, grades or students; a learner's work
 * on it is written only when the learner saves or hands it in. Files are
 * uploaded first (pending, the uploader's alone) and attached by id; they
 * are downloaded through the API as the signed-in account, never by URL.
 */

export const ASSIGNMENT_TYPES = [
  "homework",
  "assignment",
  "project",
  "worksheet",
] as const;
export type AssignmentType = (typeof ASSIGNMENT_TYPES)[number];

export const SUBMISSION_MODES = [
  "file_or_text",
  "file_only",
  "text_only",
  "no_submission",
] as const;
export type SubmissionMode = (typeof SUBMISSION_MODES)[number];

export const ASSIGNMENT_STATUSES = [
  "draft",
  "published",
  "closed",
  "archived",
] as const;
export type AssignmentStatus = (typeof ASSIGNMENT_STATUSES)[number];

export type SubmissionStatus =
  | "draft"
  | "submitted"
  | "resubmitted"
  | "returned"
  | "graded";

/** Where a learner stands with an assignment. */
export const LEARNER_STATES = [
  "pending",
  "overdue",
  "submitted",
  "returned",
  "graded",
  "info",
] as const;
export type LearnerState = (typeof LEARNER_STATES)[number];

/** Where one learner of a roster stands; "late" is a filter only. */
export const ROSTER_STATES = [
  "missing",
  "submitted",
  "late",
  "returned",
  "graded",
] as const;
export type RosterState = (typeof ROSTER_STATES)[number];

export const RESOURCE_TYPES = [
  "notes",
  "slides",
  "worksheet",
  "reading",
  "video_link",
  "reference_link",
  "past_paper",
  "other",
] as const;
export type ResourceType = (typeof RESOURCE_TYPES)[number];

export const RESOURCE_STATUSES = ["draft", "published", "archived"] as const;
export type ResourceStatus = (typeof RESOURCE_STATUSES)[number];

/** Who an item is for: homework is never school-wide. */
export type HomeworkAudience = "school" | "grades" | "sections" | "individuals";
export type HomeworkTargetType = "grade" | "section" | "student";

export interface HomeworkTarget {
  type: HomeworkTargetType;
  id: number;
  /** Filled in on reads */
  label?: string;
}

/** An attachment as written: a file (an upload's id) or an http(s) link. */
export interface AttachmentInput {
  file_object_id?: number;
  external_url?: string;
  label?: string;
}

/** An attachment as read: a file (downloaded by its id) or a link. */
export interface HomeworkAttachment {
  id: number;
  attachment_type: "file" | "link";
  label: string;
  external_url: string;
  file_object_id: number | null;
  file_name: string;
  mime_type: string;
  byte_size: number;
}

export interface SubmissionCounts {
  handed_in: number;
  to_grade: number;
  late: number;
  returned: number;
  graded: number;
}

export interface MySubmissionSummary {
  id: number;
  status: SubmissionStatus;
  submitted_at: string | null;
  is_late: boolean;
  marks_awarded: number | null;
  has_feedback: boolean;
  attempt_count: number;
}

export interface AssignmentItem {
  id: number;
  title: string;
  instructions: string;
  assignment_type: AssignmentType;
  audience_type: HomeworkAudience;
  course_id: number;
  course_name: string;
  course_code: string;
  academic_term_id: number | null;
  due_at: string;
  /** The author's UTC offset, in minutes east, that alerts word the due time in */
  utc_offset_minutes: number;
  allow_late_submissions: boolean;
  late_cutoff_at: string | null;
  submission_mode: SubmissionMode;
  max_marks: number | null;
  status: AssignmentStatus;
  published_at: string | null;
  created_by_user_id: number | null;
  created_by_name: string;
  created_at: string;
  updated_at: string;
  /** Empty for learners and guardians */
  targets: HomeworkTarget[];
  attachments: HomeworkAttachment[];
  /** The board's */
  counts?: SubmissionCounts;
  /** A learner's feed */
  learner_state?: LearnerState;
  my_submission?: MySubmissionSummary;
  can_edit: boolean;
  can_grade: boolean;
  can_delete: boolean;
}

export interface Page<T> {
  items: T[];
  next_cursor: string;
  has_more: boolean;
}

export interface LearnerRef {
  student_id: number;
  full_name: string;
  class_name: string;
  /** The account's own record, not a ward's */
  is_self: boolean;
}

export interface WardItem {
  student_id: number;
  full_name: string;
  class_name: string;
}

export interface MyAssignmentPage extends Page<AssignmentItem> {
  learner: LearnerRef | null;
  wards: WardItem[];
  ward_id: number | null;
}

export interface SubmissionItem {
  id: number;
  assignment_id: number;
  student_id: number;
  student_name: string;
  admission_number: string;
  status: SubmissionStatus;
  text_response: string;
  submitted_at: string | null;
  is_late: boolean;
  marks_awarded: number | null;
  teacher_feedback: string;
  graded_by_user_id: number | null;
  graded_by_name: string;
  graded_at: string | null;
  attempt_count: number;
  created_at: string;
  updated_at: string;
  attachments: HomeworkAttachment[];
}

export interface AssignmentDetail {
  assignment: AssignmentItem;
  learner: LearnerRef | null;
  wards: WardItem[];
  submission: SubmissionItem | null;
  /** The account is the learner, and work may be handed in now */
  can_submit: boolean;
  submit_blocked_reason: string;
  /** Work handed in now would be late */
  late_now: boolean;
  /** What an upload may be, as configured (absent from older APIs) */
  allowed_extensions?: string[];
  max_upload_bytes?: number;
  max_attachments?: number;
}

export interface RosterEntry {
  student_id: number;
  full_name: string;
  admission_number: string;
  class_name: string;
  submission_id: number | null;
  submission_status: SubmissionStatus | "";
  state: Exclude<RosterState, "late">;
  is_late: boolean;
  submitted_at: string | null;
  marks_awarded: number | null;
  graded_at: string | null;
  attempt_count: number;
}

export interface RosterSummary {
  expected: number;
  submitted: number;
  late: number;
  missing: number;
  returned: number;
  graded: number;
}

export interface RosterPage extends Page<RosterEntry> {
  summary: RosterSummary;
}

export interface FileRef {
  id: number;
  name: string;
  mime_type: string;
  byte_size: number;
}

export interface ResourceItem {
  id: number;
  title: string;
  description: string;
  resource_type: ResourceType;
  audience_type: HomeworkAudience;
  course_id: number | null;
  course_name: string;
  academic_term_id: number | null;
  file: FileRef | null;
  external_url: string;
  pinned: boolean;
  status: ResourceStatus;
  created_by_user_id: number | null;
  created_by_name: string;
  created_at: string;
  updated_at: string;
  targets: HomeworkTarget[];
  can_edit: boolean;
}

export interface ResourcePage extends Page<ResourceItem> {
  learner?: LearnerRef | null;
  wards?: WardItem[];
  ward_id?: number | null;
}

export interface HomeworkSummary {
  role_scope: "board" | "self";
  pending_count: number;
  overdue_count: number;
  submitted_count: number;
  graded_count: number;
  resources_count: number;
  active_assignments: number;
  due_next_7_days: number;
  needs_grading: number;
  published_resources: number;
  draft_assignments: number;
  learner: LearnerRef | null;
  wards: WardItem[];
  ward_id: number | null;
}

export interface FileUpload {
  id: number;
  name: string;
  mime_type: string;
  byte_size: number;
  sha256: string;
  status: "pending" | "attached";
  expires_at: string;
  created_at: string;
}

export interface HomeworkOption {
  type: string;
  id: number;
  label: string;
  detail: string;
}

export interface HomeworkOptions {
  scope: "institution" | "teaching";
  can_target_grades: boolean;
  can_share_school: boolean;
  courses: HomeworkOption[];
  grades: HomeworkOption[];
  sections: HomeworkOption[];
  students: HomeworkOption[];
  allowed_extensions: string[];
  max_upload_bytes: number;
  max_attachments: number;
}

export interface AssignmentInput {
  title: string;
  instructions: string;
  assignment_type: AssignmentType;
  course_id: number;
  academic_term_id?: number | null;
  audience_type: Exclude<HomeworkAudience, "school">;
  targets: HomeworkTarget[];
  /** RFC 3339 with the author's own UTC offset */
  due_at: string;
  allow_late_submissions?: boolean;
  late_cutoff_at?: string | null;
  submission_mode: SubmissionMode;
  max_marks?: number | null;
  status?: "draft" | "published";
  attachments: AttachmentInput[];
  notify_recipients?: boolean;
}

export interface SubmissionInput {
  action: "draft" | "submit";
  text_response: string;
  attachments: AttachmentInput[];
}

export interface GradeInput {
  action: "grade" | "return";
  marks_awarded?: number | null;
  teacher_feedback: string;
}

export interface ResourceInput {
  title: string;
  description: string;
  resource_type: ResourceType;
  course_id?: number | null;
  academic_term_id?: number | null;
  audience_type: HomeworkAudience;
  targets: HomeworkTarget[];
  file_object_id?: number | null;
  external_url: string;
  pinned: boolean;
  status?: ResourceStatus;
  notify_recipients?: boolean;
}

export interface HomeworkBoardParams {
  status?: AssignmentStatus;
  course_id?: number;
  section_id?: number;
  mine?: boolean;
  needs_grading?: boolean;
  due_from?: string;
  due_to?: string;
  q?: string;
  cursor?: string;
  limit?: number;
}

export interface MyHomeworkParams {
  ward_id?: number;
  /** One state, or several comma-separated */
  state?: string;
  order?: "asc" | "desc";
  course_id?: number;
  q?: string;
  cursor?: string;
  limit?: number;
}

export interface RosterParams {
  state?: RosterState;
  q?: string;
  cursor?: string;
  limit?: number;
}

export interface ResourceParams {
  ward_id?: number;
  status?: ResourceStatus;
  course_id?: number;
  resource_type?: ResourceType;
  pinned?: boolean;
  mine?: boolean;
  q?: string;
  cursor?: string;
  limit?: number;
}

const BASE = "/api/v1/homework";

const withQuery = (path: string, params: object) => {
  const flat: Record<string, string | number | undefined> = {};
  for (const [k, v] of Object.entries(params)) {
    if (typeof v === "boolean") flat[k] = v ? "true" : undefined;
    else flat[k] = v as string | number | undefined;
  }
  const qs = queryString(flat);
  return qs ? `${path}?${qs}` : path;
};

const json = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
});

export const homeworkApi = {
  getHomeworkSummary: (wardId?: number) =>
    fetchAPI<HomeworkSummary>(
      withQuery(`${BASE}/summary`, { ward_id: wardId }),
    ),
  getMyHomework: (p: MyHomeworkParams = {}) =>
    fetchAPI<MyAssignmentPage>(withQuery(`${BASE}/my`, p)),
  getHomeworkBoard: (p: HomeworkBoardParams = {}) =>
    fetchAPI<Page<AssignmentItem>>(withQuery(BASE, p)),
  getAssignment: (id: number, wardId?: number) =>
    fetchAPI<AssignmentDetail>(withQuery(`${BASE}/${id}`, { ward_id: wardId })),
  getHomeworkOptions: (q = "") =>
    fetchAPI<HomeworkOptions>(withQuery(`${BASE}/options`, { q })),
  createAssignment: (input: AssignmentInput) =>
    fetchAPI<AssignmentItem>(BASE, json("POST", input)),
  updateAssignment: (id: number, input: AssignmentInput) =>
    fetchAPI<AssignmentItem>(`${BASE}/${id}`, json("PUT", input)),
  setAssignmentStatus: (id: number, status: AssignmentStatus) =>
    fetchAPI<AssignmentItem>(`${BASE}/${id}/status`, json("PATCH", { status })),
  /** Deletes it for good (204): refused once work has been handed in */
  deleteAssignment: (id: number) =>
    fetchAPI<void>(`${BASE}/${id}`, json("DELETE")),
  /** The account's own work: saved as a draft, or handed in */
  saveSubmission: (assignmentId: number, input: SubmissionInput) =>
    fetchAPI<AssignmentDetail>(
      `${BASE}/${assignmentId}/submission`,
      json("PUT", input),
    ),
  getRoster: (assignmentId: number, p: RosterParams = {}) =>
    fetchAPI<RosterPage>(withQuery(`${BASE}/${assignmentId}/submissions`, p)),
  getSubmission: (assignmentId: number, submissionId: number) =>
    fetchAPI<SubmissionItem>(
      `${BASE}/${assignmentId}/submissions/${submissionId}`,
    ),
  gradeSubmission: (
    assignmentId: number,
    submissionId: number,
    input: GradeInput,
  ) =>
    fetchAPI<SubmissionItem>(
      `${BASE}/${assignmentId}/submissions/${submissionId}/grade`,
      json("POST", input),
    ),

  getResources: (p: ResourceParams = {}) =>
    fetchAPI<ResourcePage>(withQuery(`${BASE}/resources`, p)),
  getMyResources: (p: ResourceParams = {}) =>
    fetchAPI<ResourcePage>(withQuery(`${BASE}/resources/my`, p)),
  getResource: (id: number, wardId?: number) =>
    fetchAPI<ResourceItem>(
      withQuery(`${BASE}/resources/${id}`, { ward_id: wardId }),
    ),
  createResource: (input: ResourceInput) =>
    fetchAPI<ResourceItem>(`${BASE}/resources`, json("POST", input)),
  updateResource: (id: number, input: ResourceInput) =>
    fetchAPI<ResourceItem>(`${BASE}/resources/${id}`, json("PUT", input)),
  setResourceStatus: (
    id: number,
    change: { status?: ResourceStatus; pinned?: boolean },
  ) =>
    fetchAPI<ResourceItem>(
      `${BASE}/resources/${id}/status`,
      json("PATCH", change),
    ),
  deleteResource: (id: number) =>
    fetchAPI<void>(`${BASE}/resources/${id}`, json("DELETE")),

  /** Uploads one file, pending until something attaches it by its id */
  uploadHomeworkFile: (file: File, signal?: AbortSignal) => {
    const form = new FormData();
    form.append("file", file, file.name);
    return uploadFile<FileUpload>(`${BASE}/files`, form, { signal });
  },
  /** Downloads a file as the signed-in account (never by URL) */
  downloadHomeworkFile: (
    id: number,
    fallbackName: string,
  ): Promise<DownloadedFile> =>
    fetchFile(`${BASE}/files/${id}/download`, fallbackName),
};

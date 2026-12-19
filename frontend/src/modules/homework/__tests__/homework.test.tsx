// @vitest-environment jsdom
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type {
  AssignmentDetail,
  AssignmentItem,
  HomeworkAttachment,
  HomeworkOptions,
  HomeworkSummary,
  RosterPage,
  SubmissionItem,
} from "@/lib/api";
import type { PermissionSet } from "@/lib/permissions";
import { grantsOf, type DefaultRole } from "@/lib/__tests__/role-grants";
import { HomeworkCenter } from "../components/homework-center";
import {
  assignmentProblem,
  gradeProblem,
  handInProblem,
  resourceProblem,
} from "../forms";
import {
  attachmentInputs,
  draftsFrom,
  dueUrgency,
  fileProblem,
  formatBytes,
  isWebUrl,
  type DraftAttachment,
} from "../lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "student", role_id: 3 },
  permissions: new Set<string>() as PermissionSet,
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getHomeworkSummary: vi.fn(),
  getMyHomework: vi.fn(),
  getHomeworkBoard: vi.fn(),
  getAssignment: vi.fn(),
  getHomeworkOptions: vi.fn(),
  createAssignment: vi.fn(),
  updateAssignment: vi.fn(),
  setAssignmentStatus: vi.fn(),
  deleteAssignment: vi.fn(),
  saveSubmission: vi.fn(),
  getRoster: vi.fn(),
  getSubmission: vi.fn(),
  gradeSubmission: vi.fn(),
  getResources: vi.fn(),
  getMyResources: vi.fn(),
  getResource: vi.fn(),
  createResource: vi.fn(),
  updateResource: vi.fn(),
  setResourceStatus: vi.fn(),
  deleteResource: vi.fn(),
  uploadHomeworkFile: vi.fn(),
  downloadHomeworkFile: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

const saveFile = vi.hoisted(() => vi.fn());
vi.mock("@/modules/audit/lib", async () => {
  const actual = await vi.importActual<typeof import("@/modules/audit/lib")>(
    "@/modules/audit/lib",
  );
  return { ...actual, saveFile };
});

const toast = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
}));
vi.mock("sonner", () => ({ toast }));

function inDays(days: number, hour = 17): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  d.setHours(hour, 0, 0, 0);
  return d.toISOString();
}

const fileAttachment = (
  over: Partial<HomeworkAttachment> = {},
): HomeworkAttachment => ({
  id: 1,
  attachment_type: "file",
  label: "",
  external_url: "",
  file_object_id: 77,
  file_name: "worksheet.pdf",
  mime_type: "application/pdf",
  byte_size: 2048,
  ...over,
});

function assignment(
  id: number,
  over: Partial<AssignmentItem> = {},
): AssignmentItem {
  return {
    id,
    title: `Homework ${id}`,
    instructions: "Do exercises 1 to 10.",
    assignment_type: "homework",
    audience_type: "sections",
    course_id: 5,
    course_name: "Mathematics",
    course_code: "MATH",
    academic_term_id: 1,
    due_at: inDays(3),
    utc_offset_minutes: 330,
    allow_late_submissions: false,
    late_cutoff_at: null,
    submission_mode: "file_or_text",
    max_marks: 20,
    status: "published",
    published_at: "2026-12-01T00:00:00.000Z",
    created_by_user_id: 9,
    created_by_name: "Asha Teacher",
    created_at: "2026-12-01T00:00:00.000Z",
    updated_at: "2026-12-01T00:00:00.000Z",
    targets: [],
    attachments: [],
    can_edit: false,
    can_grade: false,
    can_delete: false,
    ...over,
  };
}

const SELF = {
  student_id: 11,
  full_name: "Ravi Kumar",
  class_name: "Grade 10-A",
  is_self: true,
};
const WARD = { ...SELF, is_self: false };

function detail(over: Partial<AssignmentDetail> = {}): AssignmentDetail {
  return {
    assignment: assignment(1, { learner_state: "pending" }),
    learner: SELF,
    wards: [],
    submission: null,
    can_submit: true,
    submit_blocked_reason: "",
    late_now: false,
    ...over,
  };
}

function submission(over: Partial<SubmissionItem> = {}): SubmissionItem {
  return {
    id: 900,
    assignment_id: 1,
    student_id: 11,
    student_name: "Ravi Kumar",
    admission_number: "A-11",
    status: "submitted",
    text_response: "My answers are attached.",
    submitted_at: "2026-12-10T10:00:00.000Z",
    is_late: false,
    marks_awarded: null,
    teacher_feedback: "",
    graded_by_user_id: null,
    graded_by_name: "",
    graded_at: null,
    attempt_count: 1,
    created_at: "2026-12-10T10:00:00.000Z",
    updated_at: "2026-12-10T10:00:00.000Z",
    attachments: [
      fileAttachment({ id: 5, file_object_id: 88, file_name: "answers.pdf" }),
    ],
    ...over,
  };
}

const SELF_SUMMARY: HomeworkSummary = {
  role_scope: "self",
  pending_count: 3,
  overdue_count: 1,
  submitted_count: 2,
  graded_count: 4,
  resources_count: 5,
  active_assignments: 0,
  due_next_7_days: 0,
  needs_grading: 0,
  published_resources: 0,
  draft_assignments: 0,
  learner: SELF,
  wards: [],
  ward_id: null,
};

const BOARD_SUMMARY: HomeworkSummary = {
  ...SELF_SUMMARY,
  role_scope: "board",
  active_assignments: 12,
  due_next_7_days: 4,
  needs_grading: 9,
  published_resources: 6,
  draft_assignments: 2,
  learner: null,
};

const OPTIONS: HomeworkOptions = {
  scope: "teaching",
  can_target_grades: false,
  can_share_school: false,
  courses: [{ type: "course", id: 5, label: "Mathematics", detail: "MATH" }],
  grades: [],
  sections: [
    { type: "section", id: 41, label: "Grade 10-A", detail: "Grade 10 · 2026" },
  ],
  students: [],
  allowed_extensions: [".pdf", ".docx", ".png"],
  max_upload_bytes: 20 * 1024 * 1024,
  max_attachments: 5,
};

const emptyPage = { items: [], next_cursor: "", has_more: false };

beforeAll(() => {
  // Radix measures and captures pointers, which jsdom does not do
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.releasePointerCapture ??= () => {};
  Element.prototype.scrollIntoView ??= () => {};
});

beforeEach(() => {
  Object.values(api).forEach((fn) => fn.mockReset());
  Object.values(toast).forEach((fn) => fn.mockReset());
  saveFile.mockReset();
  api.getHomeworkSummary.mockImplementation(async () =>
    auth.permissions.has("homework.view") ||
    auth.permissions.has("homework.teach") ||
    auth.permissions.has("homework.manage")
      ? BOARD_SUMMARY
      : SELF_SUMMARY,
  );
  api.getMyHomework.mockResolvedValue({
    ...emptyPage,
    items: [assignment(1, { learner_state: "pending" })],
    learner: SELF,
    wards: [],
    ward_id: null,
  });
  api.getHomeworkBoard.mockResolvedValue({
    ...emptyPage,
    items: [
      assignment(1, {
        targets: [{ type: "section", id: 41, label: "Grade 10-A" }],
        counts: { handed_in: 3, to_grade: 2, late: 1, returned: 0, graded: 1 },
        can_edit: true,
        can_grade: true,
        can_delete: true,
      }),
    ],
  });
  api.getAssignment.mockResolvedValue(detail());
  api.getHomeworkOptions.mockResolvedValue(OPTIONS);
  api.getResources.mockResolvedValue(emptyPage);
  api.getMyResources.mockResolvedValue({
    ...emptyPage,
    learner: SELF,
    wards: [],
    ward_id: null,
  });
});

afterEach(cleanup);

function renderAs(
  role: DefaultRole,
  props: {
    wardId?: number;
    openAssignmentId?: number;
    openResourceId?: number;
  } = {},
) {
  auth.permissions = grantsOf(role);
  const onWardChange = vi.fn();
  const onTabChange = vi.fn();
  const onLinkHandled = vi.fn();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <HomeworkCenter
        wardId={props.wardId}
        onWardChange={onWardChange}
        onTabChange={onTabChange}
        openAssignmentId={props.openAssignmentId}
        openResourceId={props.openResourceId}
        onLinkHandled={onLinkHandled}
      />
    </QueryClientProvider>,
  );
  return { onWardChange, onTabChange, onLinkHandled };
}

// ── Pure helpers ─────────────────────────────────────────────────────────

describe("file checks", () => {
  const file = (name: string, size: number) => ({ name, size });

  it("refuses empty, oversized and unlisted files before uploading", () => {
    expect(fileProblem(file("notes.pdf", 1024))).toBeNull();
    expect(fileProblem(file("Photo.JPG", 1024))).toBeNull();
    expect(fileProblem(file("empty.pdf", 0))).toMatch(/empty/);
    expect(fileProblem(file("big.pdf", 20 * 1024 * 1024 + 1))).toMatch(
      /larger than 20 MB/,
    );
    for (const bad of [
      "virus.exe",
      "page.html",
      "image.svg",
      "script.js",
      "README",
      ".pdf",
      "archive.pdf.exe",
    ])
      expect(fileProblem(file(bad, 10)), bad).not.toBeNull();
    // The API's own limits, when it gives them, are what count
    expect(fileProblem(file("a.zip", 10), 1024, [".pdf"])).not.toBeNull();
    expect(fileProblem(file("a.pdf", 2048), 1024, [".pdf"])).toMatch(/larger/);
  });

  it("formats sizes", () => {
    expect(formatBytes(12)).toBe("12 B");
    expect(formatBytes(2048)).toBe("2 KB");
    expect(formatBytes(1.5 * 1024 * 1024)).toBe("1.5 MB");
    expect(formatBytes(20 * 1024 * 1024)).toBe("20 MB");
  });

  it("accepts only http(s) links with a host and no credentials", () => {
    expect(isWebUrl("https://example.org/notes")).toBe(true);
    expect(isWebUrl("http://example.org")).toBe(true);
    for (const bad of [
      "",
      "javascript:alert(1)",
      "data:text/html,<b>x</b>",
      "ftp://example.org",
      "https://user:pass@example.org",
      "https://exa mple.org",
      "example.org",
      `https://example.org/${"a".repeat(500)}`,
    ])
      expect(isWebUrl(bad), bad).toBe(false);
  });
});

describe("attachments as sent", () => {
  it("keep uploaded files and links, never uploads still going", () => {
    const drafts: DraftAttachment[] = [
      ...draftsFrom([
        fileAttachment(),
        fileAttachment({
          id: 2,
          attachment_type: "link",
          file_object_id: null,
          external_url: "https://example.org",
          label: "Reading",
        }),
      ]),
      { key: "u1", kind: "uploading", name: "late.pdf", size: 10 },
    ];
    expect(attachmentInputs(drafts)).toEqual([
      { file_object_id: 77 },
      { external_url: "https://example.org", label: "Reading" },
    ]);
  });
});

describe("form checks", () => {
  const file: DraftAttachment = {
    key: "f1",
    kind: "file",
    fileId: 1,
    name: "a.pdf",
    size: 10,
    label: "",
  };
  const link: DraftAttachment = {
    key: "l1",
    kind: "link",
    url: "https://example.org",
    label: "",
  };

  it("hands in only what the assignment takes", () => {
    expect(handInProblem("file_only", "", [file])).toBeNull();
    expect(handInProblem("file_only", "text", [link])).toMatch(/file/);
    // A files-only assignment takes no links, alone or beside a file
    const linkOnly: DraftAttachment[] = [
      { key: "l1", kind: "link", url: "https://example.com", label: "" },
    ];
    expect(handInProblem("file_only", "", linkOnly)).toBe(
      "Remove links: this assignment accepts uploaded files only.",
    );
    expect(handInProblem("file_only", "", [file, link])).toMatch(
      /Remove links/,
    );
    expect(handInProblem("text_only", "  ", [])).toMatch(/answer/);
    expect(handInProblem("text_only", "done", [])).toBeNull();
    expect(handInProblem("file_or_text", "", [])).toMatch(/answer or add/);
    expect(handInProblem("file_or_text", "", [link])).toBeNull();
    expect(handInProblem("no_submission", "x", [file])).not.toBeNull();
    expect(
      handInProblem("file_or_text", "x", [
        { key: "u", kind: "uploading", name: "a", size: 1 },
      ]),
    ).toMatch(/uploads/);
  });

  it("grades within the assignment's marks, and returns with feedback", () => {
    expect(gradeProblem("return", "", "", 20)).toMatch(/feedback/);
    expect(gradeProblem("return", "", "Redo question 3", 20)).toBeNull();
    expect(gradeProblem("grade", "", "", 20)).toMatch(/out of 20/);
    expect(gradeProblem("grade", "21", "", 20)).toMatch(/between 0 and 20/);
    expect(gradeProblem("grade", "-1", "", 20)).toMatch(/between/);
    expect(gradeProblem("grade", "18.255", "", 20)).toMatch(/two decimal/);
    // Not refused for float error (0.29 * 100 is 28.999…)
    expect(gradeProblem("grade", "0.29", "", 20)).toBeNull();
    expect(gradeProblem("grade", "", "", null)).toBeNull();
  });

  it("checks an assignment's dates, audience and marks", () => {
    const base = {
      title: "Essay",
      courseId: "5",
      targets: [{ type: "section" as const, id: 41 }],
      dueAt: inDays(2),
      isNew: true,
      allowLate: false,
      cutoffAt: null,
      mode: "file_or_text" as const,
      maxMarks: "",
      uploading: false,
    };
    expect(assignmentProblem(base)).toBeNull();
    expect(assignmentProblem({ ...base, title: " " })).toMatch(/title/);
    expect(assignmentProblem({ ...base, courseId: "none" })).toMatch(/course/);
    expect(assignmentProblem({ ...base, targets: [] })).toMatch(/who/);
    expect(assignmentProblem({ ...base, dueAt: undefined })).toMatch(/due/);
    expect(assignmentProblem({ ...base, dueAt: inDays(-1) })).toMatch(/passed/);
    // An edit may keep a due date that has passed
    expect(
      assignmentProblem({ ...base, dueAt: inDays(-1), isNew: false }),
    ).toBeNull();
    // but a draft is not published with one
    expect(
      assignmentProblem({
        ...base,
        dueAt: inDays(-1),
        isNew: false,
        publishing: true,
      }),
    ).toBe("The due date has already passed.");
    expect(
      assignmentProblem({ ...base, isNew: false, publishing: true }),
    ).toBeNull();
    expect(
      assignmentProblem({ ...base, allowLate: true, cutoffAt: inDays(1) }),
    ).toMatch(/after the due date/);
    expect(
      assignmentProblem({ ...base, allowLate: true, cutoffAt: inDays(4) }),
    ).toBeNull();
    expect(assignmentProblem({ ...base, maxMarks: "1001" })).toMatch(/1000/);
    expect(assignmentProblem({ ...base, maxMarks: "0" })).toMatch(/more than/);
    expect(assignmentProblem({ ...base, uploading: true })).toMatch(/uploads/);
  });

  it("needs a resource's file or a web link", () => {
    const base = {
      title: "Notes",
      audience: "school" as const,
      targets: [],
      source: "link" as const,
      file: [],
      url: "https://example.org",
    };
    expect(resourceProblem(base)).toBeNull();
    expect(resourceProblem({ ...base, url: "javascript:alert(1)" })).toMatch(
      /http/,
    );
    expect(resourceProblem({ ...base, audience: "sections" })).toMatch(/who/);
    expect(resourceProblem({ ...base, source: "file" })).toMatch(/Upload/);
    expect(
      resourceProblem({ ...base, source: "file", file: [file] }),
    ).toBeNull();
  });
});

describe("dueUrgency", () => {
  const now = new Date(2026, 11, 16, 12, 0);
  const at = (days: number, hour = 17) =>
    new Date(2026, 11, 16 + days, hour, 0).toISOString();
  const item = (due_at: string, over: Partial<AssignmentItem> = {}) =>
    assignment(1, { due_at, ...over });

  it("counts down in the viewer's days", () => {
    expect(dueUrgency(item(at(0)), now)).toEqual({
      label: "Due today",
      tone: "soon",
    });
    expect(dueUrgency(item(at(1)), now).label).toBe("Due tomorrow");
    expect(dueUrgency(item(at(3)), now)).toEqual({
      label: "Due in 3 days",
      tone: "later",
    });
    expect(dueUrgency(item(at(0, 9)), now)).toEqual({
      label: "Overdue",
      tone: "overdue",
    });
    expect(dueUrgency(item(at(20)), now).label).toMatch(/^Due /);
  });

  it("says where the learner stands once work is handed in", () => {
    expect(
      dueUrgency(item(at(-2), { learner_state: "submitted" }), now),
    ).toEqual({ label: "Handed in", tone: "done" });
    expect(
      dueUrgency(item(at(-2), { learner_state: "graded" }), now).tone,
    ).toBe("done");
    expect(dueUrgency(item(at(-2), { learner_state: "info" }), now).tone).toBe(
      "muted",
    );
    expect(dueUrgency(item(at(2), { status: "draft" }), now).label).toBe(
      "Draft",
    );
  });
});

// ── The page, by role ────────────────────────────────────────────────────

describe("HomeworkCenter", () => {
  it("gives a student their own homework and resources, and nothing to set", async () => {
    renderAs("student");
    expect(
      await screen.findByRole("heading", { name: "My Homework" }),
    ).toBeTruthy();
    expect(screen.getByRole("tab", { name: /My Homework/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Class Resources/ })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: /Assignments Board/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Set homework/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Share resource/ })).toBeNull();
    // The learner's own figures
    expect((await screen.findByTestId("figure-todo")).textContent).toContain(
      "3",
    );
    expect(screen.getByTestId("figure-handed-in").textContent).toContain("6");
    expect(await screen.findByText("Homework 1")).toBeTruthy();
    expect(api.getHomeworkBoard).not.toHaveBeenCalled();
    expect(api.getResources).not.toHaveBeenCalled();
  });

  it("filters a learner's list from its figures", async () => {
    const user = userEvent.setup();
    const { onTabChange } = renderAs("student");
    await user.click(await screen.findByTestId("figure-overdue"));
    await waitFor(() =>
      expect(api.getMyHomework).toHaveBeenLastCalledWith(
        expect.objectContaining({ state: "overdue" }),
      ),
    );
    expect(onTabChange).toHaveBeenCalledWith("my");
    expect(
      screen.getByTestId("figure-overdue").getAttribute("aria-pressed"),
    ).toBe("true");
    await user.click(screen.getByTestId("figure-todo"));
    await waitFor(() =>
      expect(api.getMyHomework).toHaveBeenLastCalledWith(
        expect.objectContaining({ state: "pending,returned" }),
      ),
    );
  });

  it("gives a teacher the board, with setting, sharing and reviewing", async () => {
    const user = userEvent.setup();
    renderAs("teacher");
    expect(
      await screen.findByRole("heading", { name: "Homework & Resources" }),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: /Set homework/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Share resource/ })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: /My Homework/ })).toBeNull();
    const card = await screen.findByTestId("assignment-card");
    expect(card.textContent).toContain("3 handed in");
    expect(card.textContent).toContain("2 to grade");
    expect(card.textContent).toContain("Grade 10-A");
    // Needs grading, from its figure
    await user.click(await screen.findByTestId("figure-grading"));
    await waitFor(() =>
      expect(api.getHomeworkBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ needs_grading: true }),
      ),
    );
    expect(api.getMyHomework).not.toHaveBeenCalled();
  });

  it("lets an account that only views browse the board without setting anything", async () => {
    renderAs("exam_coordinator");
    expect(await screen.findByTestId("assignment-card")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Set homework/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Share resource/ })).toBeNull();
  });

  it("opens a deep-linked assignment, then clears the link", async () => {
    const { onLinkHandled } = renderAs("student", { openAssignmentId: 42 });
    await waitFor(() =>
      expect(api.getAssignment).toHaveBeenCalledWith(42, undefined),
    );
    expect(onLinkHandled).toHaveBeenCalled();
    expect(await screen.findByTestId("submission-panel")).toBeTruthy();
  });

  it("says so when a linked assignment cannot be opened", async () => {
    api.getAssignment.mockRejectedValue(
      new Error('API Error 404: {"error":"assignment not found"}'),
    );
    renderAs("student", { openAssignmentId: 404 });
    expect(await screen.findByText("assignment not found")).toBeTruthy();
    expect(screen.queryByTestId("submission-panel")).toBeNull();
  });
});

describe("handing in work", () => {
  async function openAsStudent(d: AssignmentDetail = detail()) {
    api.getAssignment.mockResolvedValue(d);
    renderAs("student", { openAssignmentId: d.assignment.id });
    return screen.findByTestId("submission-panel");
  }

  it("saves a draft and hands in a written answer", async () => {
    const user = userEvent.setup();
    api.saveSubmission.mockResolvedValue(
      detail({ submission: submission({ status: "draft" }) }),
    );
    const panel = await openAsStudent();
    await user.type(within(panel).getByLabelText("Your answer"), "x = 4");
    await user.click(within(panel).getByRole("button", { name: /Save draft/ }));
    await waitFor(() =>
      expect(api.saveSubmission).toHaveBeenCalledWith(1, {
        action: "draft",
        text_response: "x = 4",
        attachments: [],
      }),
    );
  });

  it("refuses to hand in nothing, without asking the API", async () => {
    const user = userEvent.setup();
    const panel = await openAsStudent();
    await user.click(within(panel).getByRole("button", { name: /^Hand in$/ }));
    expect((await within(panel).findByRole("alert")).textContent).toMatch(
      /answer or add a file/,
    );
    expect(api.saveSubmission).not.toHaveBeenCalled();
  });

  it("uploads files as chosen, checking each, at most five", async () => {
    const user = userEvent.setup();
    let next = 500;
    api.uploadHomeworkFile.mockImplementation(async (f: File) => ({
      id: ++next,
      name: f.name,
      mime_type: "application/pdf",
      byte_size: f.size,
      sha256: "",
      status: "pending",
      expires_at: "",
      created_at: "",
    }));
    api.saveSubmission.mockResolvedValue(detail({ submission: submission() }));
    const panel = await openAsStudent();
    const input = within(panel).getByTestId(
      "attachment-input",
    ) as HTMLInputElement;
    const big = new File(["x"], "huge.pdf", { type: "application/pdf" });
    Object.defineProperty(big, "size", { value: 21 * 1024 * 1024 });
    fireEvent.change(input, {
      target: {
        files: [
          new File(["%PDF"], "essay.pdf", { type: "application/pdf" }),
          new File(["MZ"], "virus.exe"),
          big,
        ],
      },
    });
    await waitFor(() =>
      expect(api.uploadHomeworkFile).toHaveBeenCalledTimes(1),
    );
    expect(api.uploadHomeworkFile.mock.calls[0][0].name).toBe("essay.pdf");
    expect(toast.error).toHaveBeenCalledTimes(2);
    expect(await within(panel).findByText("essay.pdf")).toBeTruthy();

    // Six more: only four fit beside the one already added
    toast.error.mockReset();
    fireEvent.change(input, {
      target: {
        files: Array.from(
          { length: 6 },
          (_, i) => new File(["%PDF"], `page${i}.pdf`),
        ),
      },
    });
    await waitFor(() =>
      expect(api.uploadHomeworkFile).toHaveBeenCalledTimes(5),
    );
    expect(toast.error).toHaveBeenCalledWith(
      "At most 5 attachments",
      expect.anything(),
    );
    await waitFor(() =>
      expect(
        within(panel).getByRole("button", { name: /Upload files/ }),
      ).toHaveProperty("disabled", true),
    );

    await user.click(within(panel).getByRole("button", { name: /^Hand in$/ }));
    await waitFor(() => expect(api.saveSubmission).toHaveBeenCalled());
    const [, input2] = api.saveSubmission.mock.calls[0];
    expect(input2.action).toBe("submit");
    expect(input2.attachments).toEqual([
      { file_object_id: 501 },
      { file_object_id: 502 },
      { file_object_id: 503 },
      { file_object_id: 504 },
      { file_object_id: 505 },
    ]);
  });

  it("takes only files on a files-only assignment: no answer, no links", async () => {
    const user = userEvent.setup();
    // A link saved before the assignment took files alone must go first
    const panel = await openAsStudent(
      detail({
        assignment: assignment(1, {
          learner_state: "pending",
          submission_mode: "file_only",
        }),
        submission: submission({
          status: "draft",
          text_response: "",
          attachments: [
            fileAttachment({
              id: 6,
              attachment_type: "link",
              file_object_id: null,
              external_url: "https://example.com/old",
            }),
          ],
        }),
      }),
    );
    expect(
      within(panel).getByRole("button", { name: /Upload files/ }),
    ).toBeTruthy();
    expect(within(panel).queryByLabelText("Link address")).toBeNull();
    expect(within(panel).queryByRole("button", { name: /^Link$/ })).toBeNull();
    expect(within(panel).queryByLabelText("Your answer")).toBeNull();
    await user.click(within(panel).getByRole("button", { name: /^Hand in$/ }));
    expect((await within(panel).findByRole("alert")).textContent).toMatch(
      /Remove links/,
    );
    expect(api.saveSubmission).not.toHaveBeenCalled();
  });

  it("checks files against the limits the API sets, not its own", async () => {
    let next = 600;
    api.uploadHomeworkFile.mockImplementation(async (f: File) => ({
      id: ++next,
      name: f.name,
      mime_type: "application/pdf",
      byte_size: f.size,
      sha256: "",
      status: "pending",
      expires_at: "",
      created_at: "",
    }));
    const panel = await openAsStudent(
      detail({
        max_upload_bytes: 5 * 1024 * 1024,
        max_attachments: 2,
        allowed_extensions: [".pdf"],
      }),
    );
    expect(panel.textContent).toContain("Up to 2 items, 5.0 MB a file: PDF.");
    expect(within(panel).getByText("0 / 2")).toBeTruthy();
    const input = within(panel).getByTestId(
      "attachment-input",
    ) as HTMLInputElement;
    expect(input.accept).toBe(".pdf");

    // Within the page's own 20 MB and its types, but not the API's
    const big = new File(["x"], "scan.pdf", { type: "application/pdf" });
    Object.defineProperty(big, "size", { value: 6 * 1024 * 1024 });
    fireEvent.change(input, {
      target: { files: [big, new File(["PK"], "essay.docx")] },
    });
    await waitFor(() => expect(toast.error).toHaveBeenCalledTimes(2));
    expect(toast.error).toHaveBeenCalledWith("That file cannot be added", {
      description: "scan.pdf is larger than 5.0 MB.",
    });
    expect(api.uploadHomeworkFile).not.toHaveBeenCalled();

    // Three chosen, two fit
    toast.error.mockReset();
    fireEvent.change(input, {
      target: {
        files: ["a", "b", "c"].map((n) => new File(["%PDF"], `${n}.pdf`)),
      },
    });
    await waitFor(() =>
      expect(api.uploadHomeworkFile).toHaveBeenCalledTimes(2),
    );
    expect(toast.error).toHaveBeenCalledWith(
      "At most 2 attachments",
      expect.anything(),
    );
    expect(await within(panel).findByText("2 / 2")).toBeTruthy();
    await waitFor(() =>
      expect(
        within(panel).getByRole("button", { name: /Upload files/ }),
      ).toHaveProperty("disabled", true),
    );
  });

  it("warns that work handed in now is late", async () => {
    await openAsStudent(detail({ late_now: true }));
    expect(screen.getByText(/marked late/)).toBeTruthy();
  });

  it("shows graded work and feedback, with nothing more to hand in", async () => {
    await openAsStudent(
      detail({
        assignment: assignment(1, { learner_state: "graded" }),
        submission: submission({
          status: "graded",
          marks_awarded: 18,
          teacher_feedback: "Well reasoned.",
          graded_by_name: "Asha Teacher",
          graded_at: "2026-12-12T10:00:00.000Z",
        }),
        can_submit: false,
        submit_blocked_reason: "This work has been graded.",
      }),
    );
    const feedback = screen.getByTestId("feedback");
    expect(feedback.textContent).toContain("18 / 20");
    expect(feedback.textContent).toContain("Well reasoned.");
    expect(screen.getByText("This work has been graded.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Hand in/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Save draft/ })).toBeNull();
  });
});

describe("a guardian", () => {
  const wardDetail = (over: Partial<AssignmentDetail> = {}) =>
    detail({
      learner: WARD,
      submission: submission(),
      can_submit: false,
      submit_blocked_reason:
        "Guardians can follow a ward's homework but not hand it in.",
      ...over,
    });

  it("follows a ward's work without a single control to change it", async () => {
    api.getAssignment.mockResolvedValue(wardDetail());
    renderAs("parent", { openAssignmentId: 1 });
    const panel = await screen.findByTestId("submission-panel");
    expect(panel.textContent).toContain("Ravi Kumar's work");
    expect(panel.textContent).toContain("My answers are attached.");
    expect(
      within(panel).getByRole("button", { name: "Download answers.pdf" }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Upload/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Save draft/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Hand in/ })).toBeNull();
    expect(screen.queryByLabelText("Your answer")).toBeNull();
    expect(document.querySelector('input[type="file"]')).toBeNull();
    expect(panel.textContent).toContain("Guardians can follow");
  });

  it("gets no controls even were the API to allow handing in", async () => {
    // The page narrows what the API offers, never widens it
    api.getAssignment.mockResolvedValue(
      wardDetail({ can_submit: true, submission: null }),
    );
    renderAs("parent", { openAssignmentId: 1 });
    await screen.findByTestId("submission-panel");
    expect(screen.queryByRole("button", { name: /Upload/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Save draft/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Hand in/ })).toBeNull();
  });

  it("switches between wards only when there is more than one", async () => {
    const wards = [
      { student_id: 11, full_name: "Ravi Kumar", class_name: "Grade 10-A" },
      { student_id: 12, full_name: "Meera Kumar", class_name: "Grade 7-B" },
    ];
    api.getMyHomework.mockResolvedValue({
      ...emptyPage,
      items: [assignment(1, { learner_state: "pending" })],
      learner: WARD,
      wards,
      ward_id: 11,
    });
    renderAs("parent", { wardId: 11 });
    expect(await screen.findByRole("combobox", { name: "Child" })).toBeTruthy();
    expect(api.getMyHomework).toHaveBeenCalledWith(
      expect.objectContaining({ ward_id: 11 }),
    );
    expect(api.getHomeworkSummary).toHaveBeenCalledWith(11);
    cleanup();

    api.getMyHomework.mockResolvedValue({
      ...emptyPage,
      items: [],
      learner: WARD,
      wards: wards.slice(0, 1),
      ward_id: 11,
    });
    renderAs("parent");
    await screen.findByText("No homework yet");
    expect(screen.queryByRole("combobox", { name: "Child" })).toBeNull();
  });
});

describe("files and links", () => {
  it("downloads a file as the signed-in account, with a spinner meanwhile", async () => {
    const user = userEvent.setup();
    let finish!: () => void;
    api.downloadHomeworkFile.mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = () =>
            resolve({
              blob: new Blob(["%PDF"]),
              filename: "worksheet.pdf",
              headers: new Headers(),
            });
        }),
    );
    api.getAssignment.mockResolvedValue(
      detail({
        assignment: assignment(1, { attachments: [fileAttachment()] }),
      }),
    );
    renderAs("student", { openAssignmentId: 1 });
    const button = await screen.findByRole("button", {
      name: "Download worksheet.pdf",
    });
    await user.click(button);
    expect(api.downloadHomeworkFile).toHaveBeenCalledWith(77, "worksheet.pdf");
    expect(button.getAttribute("aria-busy")).toBe("true");
    expect(screen.getByLabelText("Downloading")).toBeTruthy();
    finish();
    await waitFor(() =>
      expect(saveFile).toHaveBeenCalledWith(expect.any(Blob), "worksheet.pdf"),
    );
    await waitFor(() => expect(button.getAttribute("aria-busy")).toBeNull());
  });

  it("says so when a download is refused", async () => {
    const user = userEvent.setup();
    api.downloadHomeworkFile.mockRejectedValue(
      new Error('API Error 404: {"error":"file not found"}'),
    );
    api.getAssignment.mockResolvedValue(
      detail({
        assignment: assignment(1, { attachments: [fileAttachment()] }),
      }),
    );
    renderAs("student", { openAssignmentId: 1 });
    await user.click(
      await screen.findByRole("button", { name: "Download worksheet.pdf" }),
    );
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        "The file could not be downloaded",
        { description: "file not found" },
      ),
    );
    expect(saveFile).not.toHaveBeenCalled();
  });

  it("opens web links in a new tab that cannot reach back, and never follows others", async () => {
    api.getAssignment.mockResolvedValue(
      detail({
        assignment: assignment(1, {
          attachments: [
            fileAttachment({
              id: 2,
              attachment_type: "link",
              file_object_id: null,
              external_url: "https://example.org/reading",
              label: "Reading",
            }),
            fileAttachment({
              id: 3,
              attachment_type: "link",
              file_object_id: null,
              external_url: "javascript:alert(1)",
              label: "Trap",
            }),
          ],
        }),
      }),
    );
    renderAs("student", { openAssignmentId: 1 });
    const link = await screen.findByRole("link", { name: /Reading/ });
    expect(link.getAttribute("href")).toBe("https://example.org/reading");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(screen.queryByRole("link", { name: /Trap/ })).toBeNull();
    expect(screen.getByText("Trap")).toBeTruthy();
  });
});

describe("setting and grading homework", () => {
  it("checks a new assignment before sending it, then publishes it", async () => {
    const user = userEvent.setup();
    api.createAssignment.mockImplementation(async (input) =>
      assignment(2, { title: input.title, status: "published" }),
    );
    renderAs("teacher");
    await user.click(
      await screen.findByRole("button", { name: /Set homework/ }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Publish" }));
    expect(within(dialog).getByRole("alert").textContent).toMatch(/title/);
    expect(api.createAssignment).not.toHaveBeenCalled();

    await user.type(within(dialog).getByLabelText("Title"), "Fractions");
    await user.click(within(dialog).getByRole("combobox", { name: "Course" }));
    await user.click(
      await screen.findByRole("option", { name: /Mathematics/ }),
    );
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );
    await user.click(within(dialog).getByRole("button", { name: "Publish" }));
    await waitFor(() => expect(api.createAssignment).toHaveBeenCalled());
    const input = api.createAssignment.mock.calls[0][0];
    expect(input).toMatchObject({
      title: "Fractions",
      course_id: 5,
      audience_type: "sections",
      targets: [{ type: "section", id: 41 }],
      submission_mode: "file_or_text",
      status: "published",
      notify_recipients: true,
      attachments: [],
    });
    // Due in the author's own time, with its offset
    expect(input.due_at).toMatch(/T17:00:00[+-]\d{2}:\d{2}$/);
  });

  it("never shows one assignment's roster under another's while it loads", async () => {
    const user = userEvent.setup();
    const reviewable = { can_edit: true, can_grade: true, can_delete: true };
    api.getHomeworkBoard.mockResolvedValue({
      ...emptyPage,
      items: [assignment(1, reviewable), assignment(2, reviewable)],
    });
    const first: RosterPage = {
      items: [
        {
          student_id: 11,
          full_name: "Ravi Kumar",
          admission_number: "A-11",
          class_name: "Grade 10-A",
          submission_id: 900,
          submission_status: "submitted",
          state: "submitted",
          is_late: false,
          submitted_at: "2026-12-10T10:00:00.000Z",
          marks_awarded: null,
          graded_at: null,
          attempt_count: 1,
        },
      ],
      next_cursor: "",
      has_more: false,
      summary: {
        expected: 7,
        submitted: 6,
        late: 5,
        missing: 4,
        returned: 3,
        graded: 2,
      },
    };
    // The second assignment's roster is still on its way
    api.getRoster.mockImplementation((id: number) =>
      id === 1 ? Promise.resolve(first) : new Promise(() => {}),
    );
    renderAs("teacher");
    await user.click(
      await screen.findByRole("button", {
        name: "Review submissions for Homework 1",
      }),
    );
    let sheet = await screen.findByRole("dialog");
    expect(await within(sheet).findByText("Ravi Kumar")).toBeTruthy();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    await user.click(
      screen.getByRole("button", { name: "Review submissions for Homework 2" }),
    );
    sheet = await screen.findByRole("dialog");
    await waitFor(() =>
      expect(api.getRoster).toHaveBeenLastCalledWith(2, expect.anything()),
    );
    expect(within(sheet).getByText("Homework 2")).toBeTruthy();
    expect(within(sheet).queryByText("Ravi Kumar")).toBeNull();
    expect(within(sheet).queryByRole("list", { name: "Roster" })).toBeNull();
    const breakdown = within(sheet).getByRole("group", { name: "Breakdown" });
    expect(breakdown.textContent).not.toMatch(/\d/);
  });

  it("reviews a roster, returns work only with feedback, and grades it", async () => {
    const user = userEvent.setup();
    const roster: RosterPage = {
      items: [
        {
          student_id: 11,
          full_name: "Ravi Kumar",
          admission_number: "A-11",
          class_name: "Grade 10-A",
          submission_id: 900,
          submission_status: "submitted",
          state: "submitted",
          is_late: true,
          submitted_at: "2026-12-10T10:00:00.000Z",
          marks_awarded: null,
          graded_at: null,
          attempt_count: 1,
        },
        {
          student_id: 12,
          full_name: "Meera Iyer",
          admission_number: "A-12",
          class_name: "Grade 10-A",
          submission_id: null,
          submission_status: "",
          state: "missing",
          is_late: false,
          submitted_at: null,
          marks_awarded: null,
          graded_at: null,
          attempt_count: 0,
        },
      ],
      next_cursor: "",
      has_more: false,
      summary: {
        expected: 2,
        submitted: 1,
        late: 1,
        missing: 1,
        returned: 0,
        graded: 0,
      },
    };
    api.getRoster.mockResolvedValue(roster);
    api.getSubmission.mockResolvedValue(submission({ is_late: true }));
    api.gradeSubmission.mockImplementation(async (_a, _s, input) =>
      submission({
        status: "graded",
        marks_awarded: input.marks_awarded,
        updated_at: "2026-12-11T00:00:00.000Z",
      }),
    );
    renderAs("teacher");
    await user.click(
      await screen.findByRole("button", {
        name: "Review submissions for Homework 1",
      }),
    );
    const sheet = await screen.findByRole("dialog");
    expect(await within(sheet).findByText("Meera Iyer")).toBeTruthy();
    // No work, nothing to open
    expect(
      within(sheet).queryByRole("button", { name: /Meera Iyer/ }),
    ).toBeNull();
    // The breakdown filters the roster
    await user.click(within(sheet).getByRole("button", { name: /Late/ }));
    await waitFor(() =>
      expect(api.getRoster).toHaveBeenLastCalledWith(
        1,
        expect.objectContaining({ state: "late" }),
      ),
    );

    await user.click(
      within(sheet).getByRole("button", { name: "Open Ravi Kumar's work" }),
    );
    expect(
      await within(sheet).findByText("My answers are attached."),
    ).toBeTruthy();
    await user.click(
      within(sheet).getByRole("button", { name: /Return for revision/ }),
    );
    expect(within(sheet).getByRole("alert").textContent).toMatch(/feedback/);
    await user.click(within(sheet).getByRole("button", { name: "Grade" }));
    expect(within(sheet).getByRole("alert").textContent).toMatch(/out of 20/);
    expect(api.gradeSubmission).not.toHaveBeenCalled();

    await user.type(within(sheet).getByLabelText("Marks out of 20"), "18");
    await user.click(within(sheet).getByRole("button", { name: "Grade" }));
    await waitFor(() =>
      expect(api.gradeSubmission).toHaveBeenCalledWith(1, 900, {
        action: "grade",
        marks_awarded: 18,
        teacher_feedback: "",
      }),
    );
  });
});

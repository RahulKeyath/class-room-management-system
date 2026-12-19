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
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type {
  ConflictReport,
  ExamSummary,
  ScheduleOptionsResponse,
  ScheduledEventItem,
  Venue,
} from "@/lib/api";
import type { PermissionSet } from "@/lib/permissions";
import { grantsOf, type DefaultRole } from "@/lib/__tests__/role-grants";
import { ExamsCenter } from "../components/exams-center";
import { presetWindow } from "../lib";
import {
  countdown,
  formatClock,
  formatDuration,
  localHm,
} from "@/modules/scheduling/lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "teacher", role_id: 2 },
  permissions: new Set<string>() as PermissionSet,
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getMyExams: vi.fn(),
  getExamBoard: vi.fn(),
  getExam: vi.fn(),
  getExamOptions: vi.fn(),
  checkExamConflicts: vi.fn(),
  createExam: vi.fn(),
  updateExam: vi.fn(),
  setExamStatus: vi.fn(),
  cancelExam: vi.fn(),
  deleteExam: vi.fn(),
  getExamVenues: vi.fn(),
  getExamVenueAvailability: vi.fn(),
  getExamSummary: vi.fn(),
  // The events module's: never called from the exams page
  getScheduleBoard: vi.fn(),
  getMySchedule: vi.fn(),
  createScheduledEvent: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

const toast = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
}));
vi.mock("sonner", () => ({ toast }));

const HALL: Venue = {
  id: 1,
  name: "Exam Hall A",
  code: "HALL A",
  venue_type: "exam_hall",
  building: "Block B",
  floor: "1",
  capacity: 40,
  notes: "",
  status: "active",
  created_at: "2026-11-01T00:00:00.000Z",
  updated_at: "2026-11-01T00:00:00.000Z",
};

// Two days ahead, at 09:00 and 11:30 local, so every countdown is in days
function localAt(days: number, hour: number, minute = 0): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  d.setHours(hour, minute, 0, 0);
  return d.toISOString();
}

function exam(
  id: number,
  over: Partial<ScheduledEventItem> = {},
): ScheduledEventItem {
  return {
    id,
    event_type: "exam",
    title: `Exam ${id}`,
    description: "",
    status: "scheduled",
    starts_at: localAt(2, 9),
    ends_at: localAt(2, 11, 30),
    utc_offset_minutes: 330,
    venue: {
      id: HALL.id,
      name: HALL.name,
      code: HALL.code,
      venue_type: HALL.venue_type,
      building: HALL.building,
      floor: HALL.floor,
      capacity: HALL.capacity,
      status: "active",
    },
    audience_type: "sections",
    recipient_group: "students_and_parents",
    targets: [
      { type: "section", id: 41, label: "Grade 10-A" },
      { type: "section", id: 42, label: "Grade 10-B" },
    ],
    academic_term_id: 1,
    course_id: 5,
    course_name: "Mathematics",
    assessment_id: null,
    assessment_title: "",
    supervisor_user_id: 9,
    supervisor_name: "Prof. Sharma",
    created_by_user_id: 7,
    created_by_name: "Asha Teacher",
    cancelled_at: null,
    cancellation_reason: "",
    created_at: "2026-12-01T00:00:00.000Z",
    updated_at: "2026-12-01T00:00:00.000Z",
    can_edit: false,
    can_delete: false,
    ...over,
  };
}

const BOARD: ExamSummary = {
  role_scope: "board",
  upcoming_count: 12,
  today_count: 3,
  this_week_count: 5,
  draft_count: 2,
  completed_count: 40,
  halls_booked_today: 2,
};

const OPTIONS: ScheduleOptionsResponse = {
  scope: "institution",
  grades: [{ type: "grade", id: 10, label: "Grade 10", detail: "G10" }],
  sections: [
    { type: "section", id: 41, label: "Grade 10-A", detail: "Grade 10" },
  ],
  roles: [],
  students: [],
  users: [],
  courses: [{ type: "course", id: 5, label: "Mathematics", detail: "MATH" }],
  assessments: [
    {
      type: "assessment",
      id: 77,
      label: "Mid-term Mathematics",
      detail: "Grade 10-A · exam · 2026-12-20",
    },
  ],
  supervisors: [{ type: "user", id: 9, label: "Prof. Sharma", detail: "" }],
};

const CLEAR: ConflictReport = {
  blocking_conflicts: [],
  advisories: [],
  expected_headcount: 30,
  venue_capacity: 40,
};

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
  api.getMyExams.mockResolvedValue({
    items: [],
    has_more: false,
    wards: [],
    ward_id: null,
  });
  api.getExamBoard.mockResolvedValue({ items: [], has_more: false });
  api.getExamVenues.mockResolvedValue({ venues: [HALL] });
  api.getExamOptions.mockResolvedValue(OPTIONS);
  api.checkExamConflicts.mockResolvedValue(CLEAR);
  api.getExamSummary.mockResolvedValue(BOARD);
  api.getExamVenueAvailability.mockResolvedValue({
    from: "2026-12-07T00:00:00.000Z",
    to: "2026-12-08T00:00:00.000Z",
    venues: [
      {
        venue: HALL,
        bookings: [
          {
            id: 5,
            event_type: "event",
            title: "Reserved (Campus Event)",
            status: "scheduled",
            starts_at: "2026-12-07T03:30:00.000Z",
            ends_at: "2026-12-07T05:30:00.000Z",
            redacted: true,
          },
        ],
      },
    ],
    truncated: false,
  });
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function renderAs(
  role: DefaultRole,
  props: { wardId?: number; openEventId?: number } = {},
) {
  auth.permissions = grantsOf(role);
  const onWardChange = vi.fn();
  const onEventOpened = vi.fn();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <ExamsCenter
        wardId={props.wardId}
        onWardChange={onWardChange}
        openEventId={props.openEventId}
        onEventOpened={onEventOpened}
      />
    </QueryClientProvider>,
  );
  return { onWardChange, onEventOpened };
}

// The page's tabs, not the date sheet's segmented filters
const PAGE_TABS = ["Exam Board", "My Duty & Schedule", "Hall Availability"];
const pageTabs = () =>
  screen
    .queryAllByRole("tab")
    .map((t) => t.textContent?.trim() ?? "")
    .filter((n) => PAGE_TABS.includes(n));

describe("lib", () => {
  it("names a booking's length and how soon it is", () => {
    expect(formatDuration(localAt(1, 9), localAt(1, 11, 30))).toBe("2h 30m");
    expect(formatDuration(localAt(1, 9), localAt(1, 9, 45))).toBe("45m");
    expect(formatDuration(localAt(1, 9), localAt(2, 12))).toBe("1d 3h");
    const now = new Date();
    expect(
      countdown(
        exam(1, { starts_at: localAt(0, 0), ends_at: localAt(1, 0) }),
        now,
      ).label,
    ).toBe("Live now");
    expect(
      countdown(
        exam(1, { starts_at: localAt(1, 9), ends_at: localAt(1, 10) }),
        now,
      ).label,
    ).toBe("Tomorrow");
    expect(
      countdown(
        exam(1, { starts_at: localAt(3, 9), ends_at: localAt(3, 10) }),
        now,
      ).label,
    ).toBe("In 3 days");
    expect(
      countdown(
        exam(1, { starts_at: localAt(-2, 9), ends_at: localAt(-2, 10) }),
        now,
      ).label,
    ).toBe("Ended");
    expect(countdown(exam(1, { status: "draft" }), now)).toEqual({
      label: "Draft",
      tone: "muted",
    });
  });

  it("turns a window of days into the board's from and to", () => {
    expect(presetWindow("all")).toEqual({});
    const upcoming = presetWindow("upcoming");
    expect(upcoming.to).toBeUndefined();
    expect(new Date(upcoming.from!).getHours()).toBe(0);
    const week = presetWindow("week");
    expect(
      Date.parse(week.to!) - Date.parse(week.from!),
    ).toBeGreaterThanOrEqual(7 * 86_400_000 - 3_600_000);
    const past = presetWindow("past");
    expect(past.to).toBe(upcoming.from);
    // Today: the viewer's whole day, as the summary's "today"
    const today = presetWindow("today");
    expect(today.from).toBe(upcoming.from);
    expect(today.from).toBe(week.from);
    const end = new Date(today.to!);
    expect([end.getHours(), end.getMinutes()]).toEqual([0, 0]);
    expect(end.getDate()).not.toBe(new Date(today.from!).getDate());
    expect(Date.parse(today.to!)).toBeLessThan(Date.parse(week.to!));
  });
});

describe("ExamsCenter for learners and guardians", () => {
  it.each(["student", "parent"] as const)(
    "gives a %s their own date sheet and figures, and nothing to change",
    async (role) => {
      const user = userEvent.setup();
      api.getExamSummary.mockResolvedValue({
        role_scope: "self",
        upcoming_count: 2,
        today_count: 0,
        this_week_count: 1,
        draft_count: 0,
        completed_count: 6,
        halls_booked_today: 0,
        next_exam: exam(1, { title: "Algebra paper" }),
      } satisfies ExamSummary);
      // Even were the API to say otherwise, nothing here edits: it says no
      api.getMyExams.mockResolvedValue({
        items: [
          exam(1, { title: "Algebra paper" }),
          exam(2, { title: "Physics test", event_type: "test" }),
        ],
        has_more: false,
        wards: [],
        ward_id: null,
      });
      renderAs(role);
      expect(
        screen.getByRole("heading", { name: "Exams & Assessment Schedule" }),
      ).toBeTruthy();
      const next = await screen.findByTestId("next-exam");
      expect(next.textContent).toContain("Algebra paper");
      expect(next.textContent).toContain("Exam Hall A");
      expect(screen.getByTestId("figure-completed").textContent).toContain("6");
      const sessions = await screen.findAllByTestId("exam-session");
      expect(sessions).toHaveLength(2);
      expect(sessions[0].textContent).toContain("Examination");
      expect(sessions[1].textContent).toContain("Unit Test");
      expect(sessions[0].textContent).toContain("Prof. Sharma");
      expect(sessions[0].textContent).toContain("Cap. 40");
      // Grouped under their day, counted
      expect(screen.getByText("· 2 sessions")).toBeTruthy();

      // No board, halls, scheduling, editing or deleting anywhere
      expect(pageTabs()).toEqual([]);
      for (const name of [
        /Schedule exam/,
        /Schedule test/,
        /^Edit/,
        /^Delete/,
        /Exam Board/,
        /Hall Availability/,
      ])
        expect(screen.queryByRole("button", { name })).toBeNull();
      expect(api.getExamBoard).not.toHaveBeenCalled();
      expect(api.getExamVenues).not.toHaveBeenCalled();
      expect(api.getExamVenueAvailability).not.toHaveBeenCalled();
      expect(api.getScheduleBoard).not.toHaveBeenCalled();

      await user.click(
        within(sessions[0]).getByRole("button", { name: "Algebra paper" }),
      );
      const sheet = await screen.findByRole("dialog");
      for (const name of [
        /Edit/,
        /Cancel exam/,
        /Delete permanently/,
        /Publish/,
      ])
        expect(within(sheet).queryByRole("button", { name })).toBeNull();
      expect(within(sheet).getByText("Invigilator")).toBeTruthy();
    },
  );

  it("offers a guardian of several children a choice of child, figures included", async () => {
    api.getExamSummary.mockResolvedValue({ ...BOARD, role_scope: "self" });
    api.getMyExams.mockResolvedValue({
      items: [],
      has_more: false,
      wards: [
        { student_id: 10, full_name: "Rohan", class_name: "Grade 6-A" },
        { student_id: 13, full_name: "Tara", class_name: "Grade 6-A" },
      ],
      ward_id: 13,
    });
    renderAs("parent", { wardId: 13 });
    expect(await screen.findByRole("combobox", { name: "Child" })).toBeTruthy();
    expect(api.getMyExams).toHaveBeenCalledWith(
      expect.objectContaining({ ward_id: 13 }),
    );
    expect(api.getExamSummary).toHaveBeenCalledWith(expect.any(Number), 13);
    // No next exam, and an empty date sheet
    expect(await screen.findAllByText("No exams ahead")).toHaveLength(2);
  });
});

describe("ExamsCenter for staff", () => {
  it.each([
    ["teacher", "Schedule test"],
    ["exam_coordinator", "Schedule exam"],
    ["admin", "Schedule exam"],
  ] as const)(
    "gives a %s the board, their duties and halls (%s)",
    async (role, cta) => {
      renderAs(role);
      expect(
        screen.getByRole("heading", { name: "Examinations & Tests" }),
      ).toBeTruthy();
      expect(pageTabs()).toEqual([
        "Exam Board",
        "My Duty & Schedule",
        "Hall Availability",
      ]);
      expect(
        screen.getByRole("button", { name: new RegExp(cta) }),
      ).toBeTruthy();
      // The board's figures, in the viewer's own day
      expect(
        (await screen.findByTestId("figure-upcoming")).textContent,
      ).toContain("12");
      expect(screen.getByTestId("figure-halls").textContent).toContain("2");
      expect(api.getExamSummary).toHaveBeenCalledWith(
        -new Date().getTimezoneOffset(),
        undefined,
      );
      await waitFor(() =>
        expect(api.getExamBoard).toHaveBeenCalledWith(
          expect.objectContaining({ from: expect.any(String) }),
        ),
      );
    },
  );

  it("shows the drafts pending in one click", async () => {
    const user = userEvent.setup();
    renderAs("exam_coordinator");
    await user.click(await screen.findByTestId("figure-drafts"));
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ status: "draft" }),
      ),
    );
    // Drafts of any day, not only upcoming ones
    expect(api.getExamBoard.mock.calls.at(-1)![0].from).toBeUndefined();
  });

  it("keeps the board's sessions in place while a search loads", async () => {
    const user = userEvent.setup();
    api.getExamBoard.mockResolvedValueOnce({
      items: [exam(1, { title: "Algebra paper" })],
      has_more: false,
    });
    let settle: (v: unknown) => void = () => {};
    api.getExamBoard.mockImplementationOnce(
      () => new Promise((resolve) => (settle = resolve)),
    );
    renderAs("teacher");
    expect(await screen.findByText("Algebra paper")).toBeTruthy();
    await user.type(
      screen.getByRole("textbox", { name: "Search titles and halls" }),
      "physics",
    );
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ q: "physics" }),
      ),
    );
    // No skeleton, no empty state: the last sessions stay, dimmed
    expect(screen.getByText("Algebra paper")).toBeTruthy();
    expect(
      screen
        .getByRole("region", { name: "Date sheet" })
        .getAttribute("aria-busy"),
    ).toBe("true");
    expect(screen.queryByText("No exams match")).toBeNull();
    settle({ items: [], has_more: false });
    expect(await screen.findByText("No exams match")).toBeTruthy();
    expect(screen.queryByText("Algebra paper")).toBeNull();
  });

  it("edits and deletes from the session card, as the API allows", async () => {
    const user = userEvent.setup();
    const own = exam(4, {
      title: "Algebra unit test",
      event_type: "test",
      can_edit: true,
      can_delete: true,
    });
    const others = exam(5, { title: "Physics paper" });
    api.getExamBoard.mockResolvedValue({
      items: [own, others],
      has_more: false,
    });
    api.deleteExam.mockResolvedValue(null);
    renderAs("teacher");
    const [mine, theirs] = await screen.findAllByTestId("exam-session");
    expect(within(theirs).queryByRole("button", { name: /^Edit/ })).toBeNull();
    expect(
      within(theirs).queryByRole("button", { name: /^Delete/ }),
    ).toBeNull();

    // Edit opens the composer with the exam in it
    await user.click(
      within(mine).getByRole("button", { name: "Edit Algebra unit test" }),
    );
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByRole("heading", { name: "Edit unit test" }),
    ).toBeTruthy();
    expect(
      (within(dialog).getByLabelText("Title") as HTMLInputElement).value,
    ).toBe("Algebra unit test");
    expect(
      within(within(dialog).getByRole("radiogroup", { name: "Type" }))
        .getByRole("radio", { name: "Unit Test" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // Delete asks first, then removes it for good
    await user.click(
      within(mine).getByRole("button", { name: "Delete Algebra unit test" }),
    );
    const confirm = await screen.findByRole("alertdialog");
    expect(confirm.textContent).toContain("Permanently delete this test?");
    expect(confirm.textContent).toContain("retracted immediately");
    expect(api.deleteExam).not.toHaveBeenCalled();
    await user.click(
      within(confirm).getByRole("button", { name: "Delete permanently" }),
    );
    await waitFor(() => expect(api.deleteExam).toHaveBeenCalledWith(4));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(toast.success).toHaveBeenCalledWith("Unit Test deleted", {
      description: "Published notifications for it have been retracted.",
    });
  });

  it("schedules an exam or a test, never an event, with quick lengths and the assessment's name", async () => {
    const user = userEvent.setup();
    api.createExam.mockResolvedValue(exam(9, { status: "draft" }));
    renderAs("admin");
    await user.click(screen.getByRole("button", { name: /Schedule exam/ }));
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByRole("heading", {
        name: "Schedule a test or examination",
      }),
    ).toBeTruthy();
    expect(
      within(within(dialog).getByRole("radiogroup", { name: "Type" }))
        .getAllByRole("radio")
        .map((r) => r.textContent),
    ).toEqual(["Examination", "Unit Test"]);
    expect(within(dialog).queryByText("Campus Event")).toBeNull();

    // 09:00 for 2h 30m? 2h: the end follows
    await user.click(within(dialog).getByRole("button", { name: "2h" }));
    expect(
      (within(dialog).getByLabelText("End time") as HTMLInputElement).value,
    ).toBe("11:00");
    expect(
      within(dialog)
        .getByRole("button", { name: "2h" })
        .getAttribute("aria-pressed"),
    ).toBe("true");

    // The hall, the class, the course and its assessment, whose name titles it
    await user.click(within(dialog).getByRole("combobox", { name: "Venue" }));
    await user.click(
      await screen.findByRole("option", { name: /Exam Hall A/ }),
    );
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );
    await user.click(within(dialog).getByRole("combobox", { name: "Course" }));
    await user.click(
      await screen.findByRole("option", { name: "Mathematics" }),
    );
    await user.click(
      await within(dialog).findByRole("combobox", { name: "Assessment" }),
    );
    await user.click(
      await screen.findByRole("option", { name: /Mid-term Mathematics/ }),
    );
    expect(
      (within(dialog).getByLabelText("Title") as HTMLInputElement).value,
    ).toBe("Mid-term Mathematics");

    // Previewed on the exams module, and all clear
    expect(
      await within(dialog).findByText(/All clear/, undefined, {
        timeout: 3000,
      }),
    ).toBeTruthy();
    const preview = api.checkExamConflicts.mock.calls.at(-1)![0];
    expect(preview).toMatchObject({
      event_type: "exam",
      venue_id: HALL.id,
      course_id: 5,
      assessment_id: 77,
      targets: [{ type: "section", id: 41 }],
    });
    expect(api.getExamOptions).toHaveBeenCalled();
    expect(api.createScheduledEvent).not.toHaveBeenCalled();
    expect(within(dialog).getByTestId("seat-estimate").textContent).toContain(
      "~30 candidates",
    );

    await user.click(
      within(dialog).getByRole("button", { name: "Save as draft" }),
    );
    await waitFor(() =>
      expect(api.createExam).toHaveBeenCalledWith(
        expect.objectContaining({
          event_type: "exam",
          title: "Mid-term Mathematics",
          status: "draft",
          notify_recipients: false,
        }),
      ),
    );
  });

  it("holds a double booking back and warns of an over-full hall", async () => {
    const user = userEvent.setup();
    api.checkExamConflicts.mockResolvedValue({
      blocking_conflicts: [
        {
          conflict_kind: "venue",
          blocking: true,
          message: "Exam Hall A is already booked for a campus event",
          event_id: 5,
          title: "Reserved (Campus Event)",
          redacted: true,
          starts_at: localAt(2, 9),
          ends_at: localAt(2, 10),
        },
      ],
      advisories: [
        {
          conflict_kind: "capacity",
          blocking: false,
          message: "About 54 people are expected, but Exam Hall A holds 40",
        },
      ],
      expected_headcount: 54,
      venue_capacity: 40,
    });
    renderAs("exam_coordinator");
    await user.click(screen.getByRole("tab", { name: /Hall Availability/ }));
    const [hall] = await screen.findAllByTestId("venue-availability");
    expect(hall.querySelector("[data-redacted]")?.textContent).toContain(
      "Reserved (Campus Event)",
    );
    await user.click(
      within(hall).getByRole("button", { name: "Schedule in Exam Hall A" }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Title"), "Science paper");
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );
    const blocking = await within(dialog).findByTestId(
      "blocking-conflicts",
      undefined,
      {
        timeout: 3000,
      },
    );
    expect(blocking.textContent).toContain("a campus event");
    expect(within(dialog).getByTestId("advisories").textContent).toContain(
      "holds 40",
    );
    expect(within(dialog).getByTestId("seat-estimate").textContent).toContain(
      "~54 candidates",
    );
    await waitFor(() =>
      expect(
        (
          within(dialog).getByRole("button", {
            name: "Publish & notify",
          }) as HTMLButtonElement
        ).disabled,
      ).toBe(true),
    );
  });

  it("opens the exam a link names, once", async () => {
    api.getExam.mockResolvedValue(exam(21, { title: "Linked paper" }));
    const { onEventOpened } = renderAs("student", { openEventId: 21 });
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByText("Linked paper")).toBeTruthy();
    expect(api.getExam).toHaveBeenCalledWith(21);
    expect(onEventOpened).toHaveBeenCalledTimes(1);
  });

  it("opens a linked exam again when its alert is opened again", async () => {
    const user = userEvent.setup();
    api.getExam.mockResolvedValue(exam(21, { title: "Linked paper" }));
    auth.permissions = grantsOf("student");
    const onEventOpened = vi.fn();
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const page = (openEventId?: number) => (
      <QueryClientProvider client={client}>
        <ExamsCenter
          wardId={undefined}
          onWardChange={vi.fn()}
          openEventId={openEventId}
          onEventOpened={onEventOpened}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(page(21));
    expect(
      within(await screen.findByRole("dialog")).getByText("Linked paper"),
    ).toBeTruthy();
    // The page clears the link once shown, and the sheet is closed
    rerender(page(undefined));
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // The same alert, opened again
    rerender(page(21));
    expect(
      within(await screen.findByRole("dialog")).getByText("Linked paper"),
    ).toBeTruthy();
    expect(onEventOpened).toHaveBeenCalledTimes(2);
  });

  it("says so when the exam a link names is not the account's", async () => {
    api.getExam.mockRejectedValue(
      new Error('API Error 404: {"error":"not found"}'),
    );
    const { onEventOpened } = renderAs("student", { openEventId: 22 });
    await waitFor(() => expect(onEventOpened).toHaveBeenCalledTimes(1));
    expect(toast.error).toHaveBeenCalledWith(
      "That exam could not be opened",
      expect.anything(),
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

// The rail's clock is the viewer's own
it("shows a session's local times and length on its rail", async () => {
  auth.permissions = grantsOf("student");
  const item = exam(3);
  api.getExamSummary.mockResolvedValue({ ...BOARD, role_scope: "self" });
  api.getMyExams.mockResolvedValue({
    items: [item],
    has_more: false,
    wards: [],
    ward_id: null,
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ExamsCenter wardId={undefined} onWardChange={vi.fn()} />
    </QueryClientProvider>,
  );
  const [session] = await screen.findAllByTestId("exam-session");
  expect(session.textContent).toContain(formatClock(item.starts_at));
  expect(session.textContent).toContain(formatClock(item.ends_at));
  expect(session.textContent).toContain("2h 30m");
  expect(localHm(new Date(item.starts_at))).toBe("09:00");
  expect(within(session).getByTestId("exam-countdown").textContent).toBe(
    "In 2 days",
  );
});

describe("ExamsCenter, state that outlives what it was for", () => {
  it("shows a reopened exam as it now is, never as the sheet last held it", async () => {
    const user = userEvent.setup();
    const v1 = exam(30, {
      title: "Draft paper",
      status: "draft",
      can_edit: true,
      updated_at: "2026-12-01T00:00:00.000Z",
    });
    const v2 = {
      ...v1,
      status: "scheduled" as const,
      updated_at: "2026-12-02T00:00:00.000Z",
    };
    const v3 = {
      ...v2,
      title: "Final paper",
      updated_at: "2026-12-03T00:00:00.000Z",
    };
    api.getExamBoard.mockResolvedValue({ items: [v1], has_more: false });
    api.setExamStatus.mockImplementation(async () => {
      api.getExamBoard.mockResolvedValue({ items: [v2], has_more: false });
      return v2;
    });
    api.updateExam.mockImplementation(async () => {
      api.getExamBoard.mockResolvedValue({ items: [v3], has_more: false });
      return v3;
    });
    renderAs("teacher");

    // Published from its sheet, which shows the result at once
    await user.click(
      await screen.findByRole("button", { name: "Draft paper" }),
    );
    const sheet = await screen.findByRole("dialog");
    await user.click(
      within(sheet).getByRole("button", { name: /Publish & notify/ }),
    );
    await waitFor(() =>
      expect(within(sheet).getByTestId("event-status").textContent).toBe(
        "Scheduled",
      ),
    );

    // Then edited: the sheet makes way for the composer
    await user.click(within(sheet).getByRole("button", { name: /Edit/ }));
    const composer = (
      await screen.findByRole("heading", { name: "Edit examination" })
    ).closest("[role=dialog]") as HTMLElement;
    const title = within(composer).getByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Final paper");
    await within(composer).findByText(/All clear/, undefined, {
      timeout: 3000,
    });
    await user.click(
      within(composer).getByRole("button", { name: "Save changes" }),
    );
    await waitFor(() =>
      expect(api.updateExam).toHaveBeenCalledWith(
        30,
        expect.objectContaining({ title: "Final paper" }),
      ),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // Reopened: the edit, not the publish result the sheet once held
    await user.click(
      await screen.findByRole("button", { name: "Final paper" }),
    );
    const reopened = await screen.findByRole("dialog");
    expect(
      within(reopened).getByRole("heading", { name: "Final paper" }),
    ).toBeTruthy();
    expect(within(reopened).queryByText("Draft paper")).toBeNull();
  });

  it("starts every cancellation afresh, worded for the date sheet", async () => {
    const user = userEvent.setup();
    api.getExamBoard.mockResolvedValue({
      items: [
        exam(31, { title: "Chemistry paper", can_edit: true }),
        exam(32, { title: "Biology paper", can_edit: true }),
      ],
      has_more: false,
    });
    renderAs("exam_coordinator");

    await user.click(
      await screen.findByRole("button", { name: "Chemistry paper" }),
    );
    let sheet = await screen.findByRole("dialog");
    await user.click(
      within(sheet).getByRole("button", { name: /Cancel exam/ }),
    );
    let confirm = await screen.findByRole("alertdialog");
    expect(confirm.textContent).toContain(
      "Exam Hall A is freed at once. It stays on the date sheet, marked cancelled.",
    );
    await user.type(within(confirm).getByLabelText(/Reason/), "Hall flooded");
    await user.click(
      within(confirm).getByRole("checkbox", { name: "Notify recipients" }),
    );
    // Kept after all, and the sheet closed
    await user.click(within(confirm).getByRole("button", { name: "Keep it" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // Another exam's cancellation has none of it
    await user.click(screen.getByRole("button", { name: "Biology paper" }));
    sheet = await screen.findByRole("dialog");
    await user.click(
      within(sheet).getByRole("button", { name: /Cancel exam/ }),
    );
    confirm = await screen.findByRole("alertdialog");
    expect(
      (within(confirm).getByLabelText(/Reason/) as HTMLTextAreaElement).value,
    ).toBe("");
    expect(
      within(confirm)
        .getByRole("checkbox", { name: "Notify recipients" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    expect(api.cancelExam).not.toHaveBeenCalled();
  });
});

describe("ExamsCenter figures and filters", () => {
  const lastBoardCall = () =>
    api.getExamBoard.mock.calls.at(-1)![0] as Record<string, unknown>;

  it("offers today's window, and its figure shows it", async () => {
    const user = userEvent.setup();
    renderAs("exam_coordinator");
    await user.click(await screen.findByTestId("figure-today"));
    const today = presetWindow("today");
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ from: today.from, to: today.to }),
      ),
    );
    expect(lastBoardCall().status).toBeUndefined();
    expect(
      within(screen.getByRole("tablist", { name: "When" }))
        .getByRole("tab", { name: "Today" })
        .getAttribute("aria-selected"),
    ).toBe("true");

    // Upcoming: the confirmed sessions still ahead
    await user.click(screen.getByTestId("figure-upcoming"));
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ status: "scheduled" }),
      ),
    );
    expect(lastBoardCall().from).toBe(presetWindow("upcoming").from);
    expect(lastBoardCall().to).toBeUndefined();
  });

  it("shows every draft from its figure, whatever the board was narrowed to", async () => {
    const user = userEvent.setup();
    api.getExamVenues.mockResolvedValue({
      venues: [HALL, { ...HALL, id: 2, name: "Room 101" }],
    });
    renderAs("exam_coordinator");
    const type = await screen.findByRole("tablist", { name: "Type" });
    await user.click(within(type).getByRole("tab", { name: "Tests" }));
    await user.click(screen.getByRole("combobox", { name: "Hall" }));
    await user.click(await screen.findByRole("option", { name: "Room 101" }));
    const search = screen.getByRole("textbox", {
      name: "Search titles and halls",
    });
    await user.type(search, "physics");
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({
          q: "physics",
          event_type: "test",
          venue_id: 2,
        }),
      ),
    );

    await user.click(screen.getByTestId("figure-drafts"));
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ status: "draft" }),
      ),
    );
    // Nothing set before hides a draft: no type, hall, search or window
    const params = lastBoardCall();
    for (const k of ["event_type", "venue_id", "q", "from", "to"])
      expect(params[k], k).toBeUndefined();
    // Never asked with the old search or type alongside the drafts
    expect(
      api.getExamBoard.mock.calls.some(
        ([p]) => p.status === "draft" && (p.q || p.event_type || p.venue_id),
      ),
    ).toBe(false);
    // And the controls say so
    expect((search as HTMLInputElement).value).toBe("");
    expect(
      within(type)
        .getByRole("tab", { name: "All" })
        .getAttribute("aria-selected"),
    ).toBe("true");
    expect(
      screen.getByRole("combobox", { name: "Hall" }).textContent,
    ).toContain("Every hall and room");
  });
});

describe("ExamComposer, the assessment first", () => {
  const LINKED: ScheduleOptionsResponse = {
    ...OPTIONS,
    assessments: [
      {
        type: "assessment",
        id: 77,
        label: "Mid-term Mathematics",
        detail: "Mathematics · Grade 10-A · midterm · 2026-12-20",
        course_id: 5,
        grade_id: 10,
        section_id: 41,
      },
      {
        type: "assessment",
        id: 78,
        label: "Grade 10 Final",
        detail: "Mathematics · Grade 10 · final · 2026-12-22",
        course_id: 5,
        grade_id: 10,
      },
    ],
  };

  async function openComposer() {
    const user = userEvent.setup();
    renderAs("admin");
    await user.click(screen.getByRole("button", { name: /Schedule exam/ }));
    const dialog = await screen.findByRole("dialog");
    return { user, dialog };
  }

  it("fills in the course, title and section of an assessment picked before a course", async () => {
    api.getExamOptions.mockResolvedValue(LINKED);
    const { user, dialog } = await openComposer();
    expect(
      within(dialog).getByRole("combobox", { name: "Course" }).textContent,
    ).toContain("No course");
    await user.click(within(dialog).getByRole("combobox", { name: "Venue" }));
    await user.click(
      await screen.findByRole("option", { name: /Exam Hall A/ }),
    );
    // Offered before any course is chosen
    await user.click(
      await within(dialog).findByRole("combobox", { name: "Assessment" }),
    );
    expect(api.getExamOptions).toHaveBeenCalledWith("", undefined);
    await user.click(
      await screen.findByRole("option", { name: /Mid-term Mathematics/ }),
    );

    expect(
      within(dialog).getByRole("combobox", { name: "Course" }).textContent,
    ).toContain("Mathematics");
    expect(
      (within(dialog).getByLabelText("Title") as HTMLInputElement).value,
    ).toBe("Mid-term Mathematics");
    expect(
      within(dialog)
        .getByRole("checkbox", { name: "Grade 10-A" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    await waitFor(
      () =>
        expect(api.checkExamConflicts).toHaveBeenLastCalledWith(
          expect.objectContaining({
            course_id: 5,
            assessment_id: 77,
            audience_type: "sections",
            targets: [{ type: "section", id: 41 }],
          }),
        ),
      { timeout: 3000 },
    );
  });

  it("gives a manager a grade-wide assessment's grade, and keeps an audience already chosen", async () => {
    api.getExamOptions.mockResolvedValue(LINKED);
    const { user, dialog } = await openComposer();
    await user.click(
      await within(dialog).findByRole("combobox", { name: "Assessment" }),
    );
    await user.click(
      await screen.findByRole("option", { name: /Grade 10 Final/ }),
    );
    expect(
      within(dialog)
        .getByRole("checkbox", { name: "Grade 10" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    expect(
      within(dialog)
        .getByRole("radio", { name: "Grades" })
        .getAttribute("aria-checked"),
    ).toBe("true");

    // Another pick changes the title only if it is empty, and the audience
    // chosen stays
    await user.click(
      within(dialog).getByRole("combobox", { name: "Assessment" }),
    );
    await user.click(
      await screen.findByRole("option", { name: /Mid-term Mathematics/ }),
    );
    expect(
      (within(dialog).getByLabelText("Title") as HTMLInputElement).value,
    ).toBe("Grade 10 Final");
    expect(
      within(dialog)
        .getByRole("checkbox", { name: "Grade 10" })
        .getAttribute("aria-checked"),
    ).toBe("true");
  });

  it("says which assessments it offers, and offers every course's again without one", async () => {
    // A course's assessments with it, every course's without
    api.getExamOptions.mockImplementation(
      async (_q: string, course?: number) =>
        course === 5
          ? { ...LINKED, assessments: [LINKED.assessments[0]] }
          : LINKED,
    );
    const { user, dialog } = await openComposer();
    await user.click(
      await within(dialog).findByRole("combobox", { name: "Assessment" }),
    );
    await user.click(
      await screen.findByRole("option", { name: /Mid-term Mathematics/ }),
    );
    // Its course chosen, the picker holds that course's alone, and says so
    const assessment = within(dialog).getByRole("combobox", {
      name: "Assessment",
    });
    const hint = within(dialog).getByText(
      /Showing this course's assessments; choose "No course" above/,
    );
    expect(assessment.getAttribute("aria-describedby")).toBe(hint.id);
    await waitFor(() =>
      expect(api.getExamOptions).toHaveBeenLastCalledWith("", 5),
    );

    // No course again: the assessment goes, the title and audience stay
    await user.click(within(dialog).getByRole("combobox", { name: "Course" }));
    await user.click(await screen.findByRole("option", { name: "No course" }));
    expect(assessment.textContent).toContain("None");
    expect(
      (within(dialog).getByLabelText("Title") as HTMLInputElement).value,
    ).toBe("Mid-term Mathematics");
    expect(
      within(dialog)
        .getByRole("checkbox", { name: "Grade 10-A" })
        .getAttribute("aria-checked"),
    ).toBe("true");
    expect(within(dialog).queryByText(/Showing this course's/)).toBeNull();
    expect(api.getExamOptions).toHaveBeenCalledWith("", undefined);
    await user.click(assessment);
    expect(
      (await screen.findAllByRole("option")).map((o) => o.textContent),
    ).toEqual([
      "None",
      expect.stringContaining("Mid-term Mathematics"),
      expect.stringContaining("Grade 10 Final"),
    ]);
  });

  it("says when every course's assessments are more than it lists", async () => {
    api.getExamOptions.mockResolvedValue({
      ...LINKED,
      assessments: Array.from({ length: 50 }, (_, i) => ({
        ...LINKED.assessments[0],
        id: 100 + i,
        label: `Assessment ${i + 1}`,
      })),
    });
    const { dialog } = await openComposer();
    expect(
      await within(dialog).findByText(
        "Showing the 50 most recent active-term assessments; select a course to narrow.",
      ),
    ).toBeTruthy();
  });
});

describe("ExamsCenter, a learner's figures", () => {
  const lastMyCall = () =>
    api.getMyExams.mock.calls.at(-1)![0] as Record<string, unknown>;

  it.each(["student", "parent"] as const)(
    "takes a %s from each figure to the sessions it counts, never to drafts",
    async (role) => {
      const user = userEvent.setup();
      api.getExamSummary.mockResolvedValue({ ...BOARD, role_scope: "self" });
      renderAs(role);
      const when = await screen.findByRole("tablist", { name: "When" });
      expect(
        within(when)
          .getAllByRole("tab")
          .map((t) => t.textContent),
      ).toEqual(["Upcoming", "Today", "This week", "Past 30 days", "All"]);

      // The coming week: what is confirmed in it
      await user.click(await screen.findByTestId("figure-week"));
      const week = presetWindow("week");
      await waitFor(() =>
        expect(api.getMyExams).toHaveBeenLastCalledWith(
          expect.objectContaining({
            status: "scheduled",
            from: week.from,
            to: week.to,
          }),
        ),
      );
      expect(
        within(when)
          .getByRole("tab", { name: "This week" })
          .getAttribute("aria-selected"),
      ).toBe("true");

      // Completed: of any day, and the status shown, to clear
      await user.click(screen.getByTestId("figure-completed"));
      await waitFor(() =>
        expect(api.getMyExams).toHaveBeenLastCalledWith(
          expect.objectContaining({ status: "completed" }),
        ),
      );
      expect(lastMyCall().from).toBeUndefined();
      expect(lastMyCall().to).toBeUndefined();
      const status = screen.getByRole("combobox", { name: "Status" });
      expect(status.textContent).toContain("Completed");
      await user.click(status);
      // Never a draft to ask for
      expect(
        (await screen.findAllByRole("option")).map((o) => o.textContent),
      ).toEqual(["Every status", "Scheduled", "Cancelled", "Completed"]);
      await user.click(screen.getByRole("option", { name: "Every status" }));
      await waitFor(() => expect(lastMyCall().status).toBeUndefined());
      expect(lastMyCall().from).toBeUndefined();

      // Upcoming: what is confirmed from today on
      await user.click(screen.getByTestId("figure-upcoming"));
      const upcoming = presetWindow("upcoming");
      await waitFor(() =>
        expect(api.getMyExams).toHaveBeenLastCalledWith(
          expect.objectContaining({ status: "scheduled", from: upcoming.from }),
        ),
      );
      expect(lastMyCall().to).toBeUndefined();
      expect(
        api.getMyExams.mock.calls.some(([p]) => p.status === "draft"),
      ).toBe(false);
      expect(api.getExamBoard).not.toHaveBeenCalled();
    },
  );

  it("keeps a browsing account's figures on the board", async () => {
    const user = userEvent.setup();
    renderAs("teacher");
    await user.click(await screen.findByTestId("figure-upcoming"));
    await waitFor(() =>
      expect(api.getExamBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ status: "scheduled" }),
      ),
    );
    expect(
      screen
        .getByRole("tab", { name: /Exam Board/ })
        .getAttribute("aria-selected"),
    ).toBe("true");
    expect(screen.getByTestId("figure-upcoming").textContent).toContain(
      "5 in the 7 days from today",
    );
  });
});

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
  ScheduleOptionsResponse,
  ScheduledEventItem,
  Venue,
} from "@/lib/api";
import type { PermissionSet } from "@/lib/permissions";
import { grantsOf, type DefaultRole } from "@/lib/__tests__/role-grants";
import { SchedulingCenter } from "../components/scheduling-center";
import {
  conflictsFromError,
  formatClock,
  formatRange,
  localOffsetISO,
  localYmd,
} from "../lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "teacher", role_id: 2 },
  permissions: new Set<string>() as PermissionSet,
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", async () => {
  const actual = await vi.importActual<typeof import("@tanstack/react-router")>(
    "@tanstack/react-router",
  );
  return { ...actual, useNavigate: () => navigate };
});

const api = vi.hoisted(() => ({
  getMySchedule: vi.fn(),
  getScheduleBoard: vi.fn(),
  getScheduledEvent: vi.fn(),
  getScheduleOptions: vi.fn(),
  checkScheduleConflicts: vi.fn(),
  createScheduledEvent: vi.fn(),
  updateScheduledEvent: vi.fn(),
  setScheduledEventStatus: vi.fn(),
  cancelScheduledEvent: vi.fn(),
  deleteScheduledEvent: vi.fn(),
  getVenues: vi.fn(),
  getVenueAvailability: vi.fn(),
  createVenue: vi.fn(),
  updateVenue: vi.fn(),
  setVenueStatus: vi.fn(),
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
  name: "Exam Hall",
  code: "EXAM HALL",
  venue_type: "exam_hall",
  building: "Main Block",
  floor: "1",
  capacity: 120,
  notes: "",
  status: "active",
  created_at: "2026-11-01T00:00:00.000Z",
  updated_at: "2026-11-01T00:00:00.000Z",
};

function booking(
  id: number,
  over: Partial<ScheduledEventItem> = {},
): ScheduledEventItem {
  return {
    id,
    event_type: "exam",
    title: `Exam ${id}`,
    description: "",
    status: "scheduled",
    starts_at: "2026-12-07T03:30:00.000Z",
    ends_at: "2026-12-07T05:30:00.000Z",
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
    targets: [{ type: "section", id: 41, label: "Grade 10-A" }],
    academic_term_id: 1,
    course_id: 5,
    course_name: "Mathematics",
    assessment_id: null,
    assessment_title: "",
    supervisor_user_id: 9,
    supervisor_name: "Ben Teacher",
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

const ROOM: Venue = {
  ...HALL,
  id: 2,
  name: "Room 101",
  code: "101",
  venue_type: "classroom",
  capacity: 40,
};

const OPTIONS: ScheduleOptionsResponse = {
  scope: "teaching",
  grades: [],
  sections: [
    { type: "section", id: 41, label: "Grade 10-A", detail: "Grade 10" },
  ],
  roles: [],
  students: [],
  users: [],
  courses: [{ type: "course", id: 5, label: "Mathematics", detail: "MATH" }],
  assessments: [],
  supervisors: [{ type: "user", id: 7, label: "Asha Teacher", detail: "You" }],
};

const CLEAR: ConflictReport = {
  blocking_conflicts: [],
  advisories: [],
  expected_headcount: 30,
  venue_capacity: 120,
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
  navigate.mockReset();
  Object.values(toast).forEach((fn) => fn.mockReset());
  api.getMySchedule.mockResolvedValue({
    items: [],
    has_more: false,
    wards: [],
    ward_id: null,
  });
  api.getScheduleBoard.mockResolvedValue({ items: [], has_more: false });
  api.getVenues.mockResolvedValue({ venues: [HALL, ROOM] });
  api.getScheduleOptions.mockResolvedValue(OPTIONS);
  api.checkScheduleConflicts.mockResolvedValue(CLEAR);
  api.getVenueAvailability.mockResolvedValue({
    from: "2026-12-07T00:00:00.000Z",
    to: "2026-12-08T00:00:00.000Z",
    venues: [
      {
        venue: HALL,
        bookings: [
          {
            id: 5,
            event_type: "exam",
            title: "Physics paper",
            status: "scheduled",
            starts_at: "2026-12-07T03:30:00.000Z",
            ends_at: "2026-12-07T05:30:00.000Z",
          },
        ],
      },
      {
        venue: ROOM,
        bookings: [],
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

function renderAs(role: DefaultRole, wardId?: number) {
  auth.permissions = grantsOf(role);
  const onWardChange = vi.fn();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <SchedulingCenter wardId={wardId} onWardChange={onWardChange} />
    </QueryClientProvider>,
  );
  return { onWardChange };
}

const tabNames = () =>
  screen
    .queryAllByRole("tab")
    .map((t) => t.textContent?.trim())
    .filter((n) => n && !["Upcoming", "All", "Day", "Week"].includes(n));

describe("lib", () => {
  it("writes a local day and time with the viewer's own offset", () => {
    const iso = localOffsetISO("2026-12-07", "09:30");
    expect(iso).toMatch(/^2026-12-07T09:30:00[+-]\d{2}:\d{2}$/);
    // The same instant as the local time it names
    expect(new Date(iso!).getHours()).toBe(9);
    expect(new Date(iso!).getMinutes()).toBe(30);
    expect(localOffsetISO("2026-02-30", "09:00")).toBeUndefined();
    expect(localOffsetISO("2026-12-07", "25:00")).toBeUndefined();
    expect(localOffsetISO("2026-12-07", "")).toBeUndefined();
  });

  it("reads a 409's conflicts, and nothing else", () => {
    const err = new Error(
      'API Error 409: {"error":"the venue is already booked at that time","conflicts":[{"conflict_kind":"venue","blocking":true,"message":"Exam Hall is already booked","event_id":5}]}',
    );
    expect(conflictsFromError(err)).toEqual([
      expect.objectContaining({ conflict_kind: "venue", event_id: 5 }),
    ]);
    expect(
      conflictsFromError(new Error('API Error 403: {"error":"no"}')),
    ).toBeNull();
    expect(
      conflictsFromError(new Error('API Error 409: {"error":"cancelled"}')),
    ).toBeNull();
  });

  it("formats a one-day booking as its day and both times", () => {
    const range = formatRange(
      "2026-12-07T03:30:00.000Z",
      "2026-12-07T05:30:00.000Z",
    );
    expect(range).toContain(formatClock("2026-12-07T03:30:00.000Z"));
    expect(range).toContain(formatClock("2026-12-07T05:30:00.000Z"));
  });
});

describe("SchedulingCenter", () => {
  it.each([
    ["student", [], false],
    ["parent", [], false],
    ["teacher", ["My Events", "Event Calendar", "Venue Availability"], true],
    [
      "exam_coordinator",
      ["My Events", "Event Calendar", "Venue Availability", "Manage Venues"],
      true,
    ],
    [
      "admin",
      ["My Events", "Event Calendar", "Venue Availability", "Manage Venues"],
      true,
    ],
  ] as const)(
    "gives %s the tabs %j (booking: %s)",
    async (role, tabs, books) => {
      renderAs(role);
      expect(
        screen.getByRole("heading", { name: "Campus Events & Venues" }),
      ).toBeTruthy();
      expect(tabNames()).toEqual(tabs);
      expect(screen.queryByRole("button", { name: /New event/ }) !== null).toBe(
        books,
      );
      if (books) {
        // Those who browse land on the board, everyone else on their own
        // schedule
        await waitFor(() => expect(api.getScheduleBoard).toHaveBeenCalled());
      } else {
        await waitFor(() => expect(api.getMySchedule).toHaveBeenCalled());
        expect(api.getScheduleBoard).not.toHaveBeenCalled();
      }
    },
  );

  it("lands an account that only views the calendar on it", async () => {
    auth.permissions = new Set([
      "scheduling.view",
      "scheduling.self",
    ]) as PermissionSet;
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <SchedulingCenter wardId={undefined} onWardChange={vi.fn()} />
      </QueryClientProvider>,
    );
    expect(tabNames()).toEqual([
      "My Events",
      "Event Calendar",
      "Venue Availability",
    ]);
    expect(
      screen
        .getByRole("tab", { name: /Event Calendar/ })
        .getAttribute("aria-selected"),
    ).toBe("true");
    expect(screen.queryByRole("button", { name: /New event/ })).toBeNull();
    await waitFor(() => expect(api.getScheduleBoard).toHaveBeenCalled());
  });

  it("shows a learner each booking's exact day, times, venue and status", async () => {
    const user = userEvent.setup();
    const exam = booking(1);
    const called = booking(2, {
      title: "Called off",
      status: "cancelled",
      cancelled_at: "2026-12-02T10:00:00.000Z",
      cancellation_reason: "Holiday",
      starts_at: "2026-12-08T03:30:00.000Z",
      ends_at: "2026-12-08T04:30:00.000Z",
    });
    api.getMySchedule.mockResolvedValue({
      items: [exam, called],
      has_more: false,
      wards: [],
      ward_id: null,
    });
    renderAs("student");
    const rows = await screen.findAllByTestId("event-row");
    expect(rows).toHaveLength(2);
    const first = rows[0];
    expect(
      first.querySelector(`time[datetime="${exam.starts_at}"]`),
    ).not.toBeNull();
    expect(first.textContent).toContain(formatClock(exam.starts_at));
    expect(first.textContent).toContain(formatClock(exam.ends_at));
    expect(first.textContent).toContain("Exam Hall");
    expect(first.textContent).toContain("Main Block · Floor 1");
    expect(first.textContent).toContain("Mathematics");
    expect(first.textContent).toContain("Ben Teacher");
    expect(rows[1].textContent).toContain("Cancelled");
    // From today on, in the viewer's own day
    expect(api.getMySchedule).toHaveBeenCalledWith(
      expect.objectContaining({ from: expect.any(String) }),
    );

    await user.click(first);
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByTestId("event-when").textContent).toBe(
      formatRange(exam.starts_at, exam.ends_at),
    );
    // A learner changes nothing
    expect(within(sheet).queryByRole("button", { name: /Edit/ })).toBeNull();
    expect(
      within(sheet).queryByRole("button", { name: /Cancel event/ }),
    ).toBeNull();
  });

  it("offers a guardian of several children a choice of child", async () => {
    api.getMySchedule.mockResolvedValue({
      items: [],
      has_more: false,
      wards: [
        { student_id: 10, full_name: "Rohan", class_name: "Grade 6-A" },
        { student_id: 13, full_name: "Tara", class_name: "Grade 6-A" },
      ],
      ward_id: 13,
    });
    renderAs("parent", 13);
    expect(await screen.findByRole("combobox", { name: "Child" })).toBeTruthy();
    await waitFor(() =>
      expect(api.getMySchedule).toHaveBeenCalledWith(
        expect.objectContaining({ ward_id: 13 }),
      ),
    );
  });

  it("keeps the board's results in place while a search loads", async () => {
    const user = userEvent.setup();
    api.getScheduleBoard.mockResolvedValueOnce({
      items: [booking(1, { title: "Algebra test" })],
      has_more: false,
    });
    let settle: (v: unknown) => void = () => {};
    api.getScheduleBoard.mockImplementationOnce(
      () => new Promise((resolve) => (settle = resolve)),
    );
    renderAs("teacher");
    expect(await screen.findByText("Algebra test")).toBeTruthy();
    await user.type(
      screen.getByRole("textbox", { name: "Search titles and venues" }),
      "physics",
    );
    await waitFor(() =>
      expect(api.getScheduleBoard).toHaveBeenLastCalledWith(
        expect.objectContaining({ q: "physics" }),
      ),
    );
    // No skeleton, no empty state: the last results stay, dimmed
    expect(screen.getByText("Algebra test")).toBeTruthy();
    expect(
      screen.getByRole("list", { name: "Bookings" }).getAttribute("aria-busy"),
    ).toBe("true");
    expect(screen.queryByText("Nothing matches")).toBeNull();
    settle({ items: [], has_more: false });
    expect(await screen.findByText("Nothing matches")).toBeTruthy();
    expect(screen.queryByText("Algebra test")).toBeNull();
  });

  it("books a free venue from availability, and holds a double booking back", async () => {
    const user = userEvent.setup();
    api.checkScheduleConflicts.mockResolvedValue({
      ...CLEAR,
      blocking_conflicts: [
        {
          conflict_kind: "venue",
          blocking: true,
          message: "Exam Hall is already booked for “Physics paper”",
          event_id: 5,
          starts_at: "2026-12-07T03:30:00.000Z",
          ends_at: "2026-12-07T05:30:00.000Z",
        },
      ],
      advisories: [
        {
          conflict_kind: "timetable",
          blocking: false,
          message: "Grade 10-A has Mathematics (Period 1, 09:00–09:45)",
        },
      ],
    });
    renderAs("teacher");
    await user.click(screen.getByRole("tab", { name: /Venue Availability/ }));
    const venues = await screen.findAllByTestId("venue-availability");
    expect(venues).toHaveLength(2);
    expect(venues[0].textContent).toContain("Physics paper");
    expect(venues[1].textContent).toContain("Free all day");

    await user.click(screen.getByRole("button", { name: "Book Exam Hall" }));
    const dialog = await screen.findByRole("dialog");
    // The events page books events only: no exam or test to choose
    expect(
      within(dialog).queryByRole("radiogroup", { name: "Type" }),
    ).toBeNull();
    // A teacher books for their own sections and students only
    expect(
      within(within(dialog).getByRole("radiogroup", { name: "Audience" }))
        .getAllByRole("radio")
        .map((r) => r.textContent),
    ).toEqual(["My sections", "My students"]);
    await user.type(within(dialog).getByLabelText("Title"), "Algebra test");
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );

    expect(
      await within(dialog).findByTestId("blocking-conflicts", undefined, {
        timeout: 3000,
      }),
    ).toBeTruthy();
    expect(within(dialog).getByTestId("advisories").textContent).toContain(
      "Period 1",
    );
    const preview = api.checkScheduleConflicts.mock.calls.at(-1)![0];
    expect(preview).toMatchObject({
      venue_id: HALL.id,
      audience_type: "sections",
      targets: [{ type: "section", id: 41 }],
    });
    // The viewer's local time, with its offset, never converted to UTC
    expect(preview.starts_at).toMatch(/T09:00:00[+-]\d{2}:\d{2}$/);
    expect(preview.starts_at.slice(0, 10)).toBe(localYmd(new Date()));
    await waitFor(() =>
      expect(
        (
          within(dialog).getByRole("button", {
            name: "Schedule now",
          }) as HTMLButtonElement
        ).disabled,
      ).toBe(true),
    );
    // A draft holds no room, so it may still be saved
    api.createScheduledEvent.mockResolvedValue(booking(9, { status: "draft" }));
    await user.click(
      within(dialog).getByRole("button", { name: "Save draft" }),
    );
    await waitFor(() =>
      expect(api.createScheduledEvent).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Algebra test",
          status: "draft",
          notify_recipients: false,
        }),
      ),
    );
  });

  it("shows a booking a colleague made first inside the dialog", async () => {
    const user = userEvent.setup();
    api.createScheduledEvent.mockRejectedValue(
      new Error(
        'API Error 409: {"error":"the venue is already booked at that time","conflicts":[{"conflict_kind":"venue","blocking":true,"message":"Exam Hall is already booked for “Chemistry paper”","event_id":8}]}',
      ),
    );
    renderAs("teacher");
    await user.click(screen.getByRole("tab", { name: /Venue Availability/ }));
    await user.click(
      await screen.findByRole("button", { name: "Book Room 101" }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Title"), "Quiz");
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );
    await within(dialog).findByText("No clashes found.", undefined, {
      timeout: 3000,
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Schedule now" }),
    );
    const raced = await within(dialog).findByTestId("race-conflict");
    expect(raced.textContent).toContain("Chemistry paper");
    expect(api.createScheduledEvent).toHaveBeenCalledWith(
      expect.objectContaining({
        venue_id: 2,
        status: "scheduled",
        notify_recipients: true,
      }),
    );
    // Still open, to pick another time or room
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("lets a manager add a venue and take one out of use", async () => {
    const user = userEvent.setup();
    api.createVenue.mockResolvedValue({ ...HALL, id: 3, name: "Science Lab" });
    api.setVenueStatus.mockRejectedValueOnce(
      new Error(
        'API Error 409: {"error":"venue is in use: Exam Hall has 2 upcoming booking(s); move or cancel them first"}',
      ),
    );
    renderAs("admin");
    await user.click(screen.getByRole("tab", { name: /Manage Venues/ }));
    expect(await screen.findAllByTestId("venue-row")).toHaveLength(2);
    expect(api.getVenues).toHaveBeenCalledWith({ status: "all" });

    await user.click(screen.getByRole("button", { name: /Add venue/ }));
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Name"), "Science Lab");
    await user.clear(within(dialog).getByLabelText("Seats"));
    await user.type(within(dialog).getByLabelText("Seats"), "24");
    await user.click(within(dialog).getByRole("button", { name: "Add venue" }));
    await waitFor(() =>
      expect(api.createVenue).toHaveBeenCalledWith({
        name: "Science Lab",
        code: "",
        venue_type: "classroom",
        building: "",
        floor: "",
        capacity: 24,
        notes: "",
      }),
    );

    await user.click(screen.getByRole("switch", { name: "Exam Hall in use" }));
    await waitFor(() =>
      expect(api.setVenueStatus).toHaveBeenCalledWith(1, "inactive"),
    );
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Could not change it", {
        description: expect.stringContaining("upcoming booking"),
      }),
    );
  });

  it("cancels an own booking with a reason, telling its recipients", async () => {
    const user = userEvent.setup();
    const own = booking(4, { title: "Algebra test", can_edit: true });
    api.getScheduleBoard.mockResolvedValue({ items: [own], has_more: false });
    api.cancelScheduledEvent.mockResolvedValue({
      ...own,
      status: "cancelled",
      cancellation_reason: "Exam postponed",
      cancelled_at: "2026-12-02T10:00:00.000Z",
      can_edit: false,
    });
    renderAs("teacher");
    await user.click(await screen.findByText("Algebra test"));
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByRole("button", { name: /Edit/ })).toBeTruthy();
    await user.click(
      within(sheet).getByRole("button", { name: /Cancel event/ }),
    );
    const confirm = await screen.findByRole("alertdialog");
    expect(confirm.textContent).toContain(
      "Exam Hall is freed at once. It stays on schedules, marked cancelled.",
    );
    await user.type(within(confirm).getByLabelText(/Reason/), "Exam postponed");
    await user.click(
      within(confirm).getByRole("button", { name: "Cancel event" }),
    );
    await waitFor(() =>
      expect(api.cancelScheduledEvent).toHaveBeenCalledWith(
        4,
        "Exam postponed",
        true,
      ),
    );
    expect((await screen.findByTestId("event-status")).textContent).toBe(
      "Cancelled",
    );
  });

  it("points to the exams page, worded for what the account can do there", async () => {
    const user = userEvent.setup();
    renderAs("teacher");
    const callout = screen.getByTestId("exams-callout");
    expect(callout.textContent).toContain(
      "Looking to schedule a test or examination?",
    );
    await user.click(
      within(callout).getByRole("button", { name: /Open Examinations/ }),
    );
    expect(navigate).toHaveBeenCalledWith({ to: "/exams" });
    cleanup();
    renderAs("student");
    expect(screen.getByTestId("exams-callout").textContent).toContain(
      "Tests and examinations have their own page.",
    );
    cleanup();
    // An account with no exams at all is not pointed there
    auth.permissions = new Set(["scheduling.self"]) as PermissionSet;
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SchedulingCenter wardId={undefined} onWardChange={vi.fn()} />
      </QueryClientProvider>,
    );
    expect(screen.queryByTestId("exams-callout")).toBeNull();
  });

  it("deletes an own event for good, once confirmed", async () => {
    const user = userEvent.setup();
    const own = booking(6, {
      event_type: "event",
      title: "Science fair",
      can_edit: true,
      can_delete: true,
    });
    api.getScheduleBoard.mockResolvedValue({ items: [own], has_more: false });
    api.deleteScheduledEvent.mockResolvedValue(null);
    renderAs("teacher");
    await user.click(await screen.findByText("Science fair"));
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByTestId("event-duration").textContent).toBe("2h");
    await user.click(
      within(sheet).getByRole("button", { name: /Delete permanently/ }),
    );
    const confirm = await screen.findByRole("alertdialog");
    expect(confirm.textContent).toContain("retracted");
    await user.click(
      within(confirm).getByRole("button", { name: "Delete permanently" }),
    );
    await waitFor(() =>
      expect(api.deleteScheduledEvent).toHaveBeenCalledWith(6),
    );
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(toast.success).toHaveBeenCalledWith("Event deleted", {
      description: "Its notification has been retracted.",
    });
  });

  it("offers no deletion where the API does not", async () => {
    const user = userEvent.setup();
    api.getScheduleBoard.mockResolvedValue({
      items: [booking(7, { event_type: "event", title: "Book fair" })],
      has_more: false,
    });
    renderAs("teacher");
    await user.click(await screen.findByText("Book fair"));
    const sheet = await screen.findByRole("dialog");
    expect(
      within(sheet).queryByRole("button", { name: /Delete permanently/ }),
    ).toBeNull();
    expect(within(sheet).queryByRole("button", { name: /Edit/ })).toBeNull();
  });

  it("shows a slot the other module holds as reserved, without its details", async () => {
    const user = userEvent.setup();
    api.getVenueAvailability.mockResolvedValue({
      from: "2026-12-07T00:00:00.000Z",
      to: "2026-12-08T00:00:00.000Z",
      venues: [
        {
          venue: HALL,
          bookings: [
            {
              id: 5,
              event_type: "exam",
              title: "Reserved (Examination)",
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
    renderAs("teacher");
    await user.click(screen.getByRole("tab", { name: /Venue Availability/ }));
    const [hall] = await screen.findAllByTestId("venue-availability");
    const slot = hall.querySelector("[data-redacted]");
    expect(slot?.textContent).toContain("Reserved (Examination)");
    // Not labelled as an exam of the board: the type is withheld with it
    expect(slot?.textContent).not.toContain("· Exam");
  });
});

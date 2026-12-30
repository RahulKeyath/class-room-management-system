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
import type { ReactNode } from "react";

import type {
  AnnouncementItem,
  NotificationItem,
  NotificationPage,
  TargetCatalogResponse,
} from "@/lib/api";
import {
  isDateRangeInvalid,
  localDayEndISO,
  localDayStartISO,
} from "@/lib/date-range";
import {
  NO_PERMISSIONS,
  PERMISSIONS as P,
  type PermissionSet,
} from "@/lib/permissions";
import { grantsOf } from "@/lib/__tests__/role-grants";
import { AnnouncementsCenter } from "../components/announcements-center";
import { NotificationBell } from "../components/notification-bell";
import { NotificationDetailSheet } from "../components/notification-detail-sheet";
import {
  badgeLabel,
  deepLink,
  latestPublishAt,
  localTime,
  markAllUpTo,
  relativeTime,
  sameInstitutionPlaceholder,
} from "../lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "student", role_id: 1 },
  permissions: new Set<string>() as PermissionSet,
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getUnreadNotificationCount: vi.fn(),
  getNotifications: vi.fn(),
  markNotificationRead: vi.fn(),
  markNotificationUnread: vi.fn(),
  markAllNotificationsRead: vi.fn(),
  getBroadcasts: vi.fn(),
  getBroadcast: vi.fn(),
  getAnnouncementTargets: vi.fn(),
  createBroadcast: vi.fn(),
  updateBroadcast: vi.fn(),
  archiveBroadcast: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", async () => {
  const actual = await vi.importActual<typeof import("@tanstack/react-router")>(
    "@tanstack/react-router",
  );
  return { ...actual, useNavigate: () => navigate };
});

const toast = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
}));
vi.mock("sonner", () => ({ toast }));

function note(
  id: number,
  over: Partial<NotificationItem> = {},
): NotificationItem {
  return {
    id,
    kind: "announcement",
    category: "general",
    priority: "normal",
    title: `Notice ${id}`,
    body: `Body of notice ${id}`,
    audience_type: "school",
    recipient_group: "all",
    pinned: false,
    publish_at: `2026-12-01T09:0${id}:00.123Z`,
    expires_at: null,
    link_path: "",
    author_name: "Ada Admin",
    is_read: false,
    read_at: null,
    ...over,
  };
}

function broadcast(
  id: number,
  over: Partial<AnnouncementItem> = {},
): AnnouncementItem {
  return {
    id,
    kind: "announcement",
    category: "event",
    priority: "normal",
    title: `Broadcast ${id}`,
    body: "Sports day is on Friday.",
    audience_type: "school",
    recipient_group: "all",
    targets: [],
    pinned: false,
    status: "published",
    state: "published",
    publish_at: "2026-12-01T08:00:00.000Z",
    expires_at: null,
    archived_at: null,
    created_at: "2026-12-01T08:00:00.000Z",
    updated_at: "2026-12-01T08:00:00.000Z",
    author_user_id: 7,
    author_name: "Ada Admin",
    can_edit: true,
    ...over,
  };
}

const TARGETS: TargetCatalogResponse = {
  scope: "institution",
  grades: [{ type: "grade", id: 10, label: "Grade 10", detail: "G10" }],
  sections: [
    { type: "section", id: 41, label: "Grade 10-A", detail: "Grade 10" },
  ],
  roles: [{ type: "role", id: 5, label: "Faculty", detail: "teacher" }],
  students: [],
  users: [],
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
  api.getUnreadNotificationCount.mockResolvedValue({ count: 0, capped: false });
  api.getNotifications.mockResolvedValue({ items: [], has_more: false });
  api.markNotificationRead.mockResolvedValue(null);
  api.markNotificationUnread.mockResolvedValue(null);
  api.markAllNotificationsRead.mockResolvedValue({
    read_all_before: "2026-12-01T09:03:00.123Z",
  });
  api.getBroadcasts.mockResolvedValue({ items: [], has_more: false });
  api.getAnnouncementTargets.mockResolvedValue(TARGETS);
  api.createBroadcast.mockImplementation(async (input) =>
    broadcast(99, { ...input, targets: [], state: "published" }),
  );
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

/** The <time> elements for an instant, as rendered. */
function timesAt(iso: string): HTMLTimeElement[] {
  return Array.from(
    document.querySelectorAll<HTMLTimeElement>(`time[datetime="${iso}"]`),
  );
}

function renderWith(node: ReactNode, perms: PermissionSet) {
  auth.permissions = perms;
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>{node}</QueryClientProvider>,
  );
}

describe("lib", () => {
  it("labels the badge, capping it at 99+", () => {
    expect(badgeLabel(0, false)).toBeNull();
    expect(badgeLabel(1, false)).toBe("1");
    expect(badgeLabel(99, false)).toBe("99");
    expect(badgeLabel(100, true)).toBe("99+");
    expect(badgeLabel(150, false)).toBe("99+");
  });

  it("marks read up to the newest loaded item, its time exactly as sent", () => {
    expect(
      latestPublishAt([
        note(1),
        note(3, { publish_at: "2026-12-01T09:03:00.123Z" }),
        note(2),
      ]),
    ).toBe("2026-12-01T09:03:00.123Z");
    expect(latestPublishAt([])).toBeUndefined();
  });

  it("marks read up to the newest of the loaded items and the newest unread", () => {
    const items = [
      note(1),
      note(3, { publish_at: "2026-12-01T09:03:00.123Z" }),
    ];
    // Unread items the view has not loaded are newer: up to them
    expect(markAllUpTo(items, "2026-12-01T10:30:00.456Z")).toBe(
      "2026-12-01T10:30:00.456Z",
    );
    // Already loaded, or none unread: up to the newest loaded
    expect(markAllUpTo(items, "2026-12-01T09:02:00.123Z")).toBe(
      "2026-12-01T09:03:00.123Z",
    );
    expect(markAllUpTo(items, undefined)).toBe("2026-12-01T09:03:00.123Z");
    expect(markAllUpTo([], "2026-12-01T10:30:00.456Z")).toBe(
      "2026-12-01T10:30:00.456Z",
    );
    expect(markAllUpTo([], undefined)).toBeUndefined();
  });

  it("keeps the last results while loading, only the same institution's", () => {
    const previous = { items: [note(1)], has_more: false };
    const keep = sameInstitutionPlaceholder<typeof previous>(3);
    expect(
      keep(previous, { queryKey: ["notifications", "feed", 3, { q: "x" }] }),
    ).toBe(previous);
    expect(
      keep(previous, { queryKey: ["notifications", "feed", 4, {}] }),
    ).toBeUndefined();
    expect(keep(undefined, undefined)).toBeUndefined();
  });

  it("refuses a range of days that ends before it starts", () => {
    expect(isDateRangeInvalid("2026-11-20", "2026-11-10")).toBe(true);
    expect(isDateRangeInvalid("2026-11-10", "2026-11-10")).toBe(false);
    expect(isDateRangeInvalid("2026-11-10", "")).toBe(false);
    expect(isDateRangeInvalid("", "2026-11-10")).toBe(false);
  });

  it("links only to the portal's own pages", () => {
    expect(deepLink({ link_path: "/results" })).toEqual({
      to: "/results",
      label: "Open Results",
    });
    expect(deepLink({ link_path: "/attendance" })?.label).toBe(
      "Open Attendance",
    );
    // Exam alerts (scheduled, rescheduled, cancelled) open the exams page;
    // campus events' open the events page
    expect(deepLink({ link_path: "/exams" })).toEqual({
      to: "/exams",
      label: "Open Exams",
    });
    expect(deepLink({ link_path: "/schedules" })).toEqual({
      to: "/schedules",
      label: "Open Events",
    });
    // An exam's alert opens that exam: exactly one positive id, nothing else
    expect(deepLink({ link_path: "/exams?event=42" })).toEqual({
      to: "/exams",
      search: { event: 42 },
      label: "Open Exams",
    });
    expect(
      deepLink({ link_path: "/exams?event=9007199254740991" })?.search,
    ).toEqual({ event: 9007199254740991 });
    for (const bad of [
      "",
      "javascript:alert(1)",
      "https://evil.test",
      "//evil.test/exams?event=1",
      "/roles",
      "constructor",
      "__proto__",
      "/exams?event=abc",
      "/exams?event=0",
      "/exams?event=-1",
      "/exams?event=01",
      "/exams?event=1.5",
      "/exams?event=1e3",
      "/exams?event=",
      "/exams?event=42&ward_id=1",
      "/exams?event=42#x",
      "/exams?event=42\n",
      " /exams?event=42",
      "/exams?foo=1",
      "/exams/?event=1",
      "/results?event=1",
      "/schedules?event=1",
      // Past what a number holds exactly
      "/exams?event=9007199254740993",
      "/exams?event=12345678901234567",
    ])
      expect(deepLink({ link_path: bad }), bad).toBeNull();
  });

  it("opens homework alerts on the assignment or resource, exactly", () => {
    expect(deepLink({ link_path: "/homework" })).toEqual({
      to: "/homework",
      label: "Open Homework",
    });
    expect(deepLink({ link_path: "/homework?assignment=42" })).toEqual({
      to: "/homework",
      search: { assignment: 42 },
      label: "Open Homework",
    });
    expect(deepLink({ link_path: "/homework?resource=7" })).toEqual({
      to: "/homework",
      search: { resource: 7 },
      label: "Open Homework",
    });
    for (const bad of [
      "/homework?assignment=0",
      "/homework?assignment=-3",
      "/homework?assignment=01",
      "/homework?assignment=abc",
      "/homework?assignment=",
      "/homework?assignment=4&resource=5",
      "/homework?assignment=42#frag",
      "/homework?resource=1.5",
      "/homework?event=42",
      "/homework?tab=resources",
      "/homework/?assignment=42",
      "//evil.test/homework?assignment=42",
      "/exams?assignment=42",
      "/homework?assignment=9007199254740993",
    ])
      expect(deepLink({ link_path: bad }), bad).toBeNull();
  });

  it("opens staff attendance alerts on the leave request or tab, exactly", () => {
    expect(deepLink({ link_path: "/staff-attendance" })).toEqual({
      to: "/staff-attendance",
      label: "Open Staff Attendance",
    });
    // A leave request's alert (submitted, decided, cancelled) opens it
    expect(deepLink({ link_path: "/staff-attendance?leave=42" })).toEqual({
      to: "/staff-attendance",
      search: { leave: 42 },
      label: "Open Staff Attendance",
    });
    // A substitute's alert opens the cover duties
    expect(deepLink({ link_path: "/staff-attendance?tab=coverages" })).toEqual({
      to: "/staff-attendance",
      search: { tab: "coverages" },
      label: "Open Staff Attendance",
    });
    for (const tab of ["self", "register", "leaves", "settings"])
      expect(
        deepLink({ link_path: `/staff-attendance?tab=${tab}` })?.search,
      ).toEqual({ tab });
    for (const bad of [
      "/staff-attendance?leave=0",
      "/staff-attendance?leave=-1",
      "/staff-attendance?leave=01",
      "/staff-attendance?leave=abc",
      "/staff-attendance?leave=",
      "/staff-attendance?leave=4&tab=leaves",
      "/staff-attendance?leave=42#frag",
      "/staff-attendance?leave=9007199254740993",
      "/staff-attendance?tab=",
      "/staff-attendance?tab=Coverages",
      "/staff-attendance?tab=payroll",
      "/staff-attendance?tab=constructor",
      "/staff-attendance?tab=__proto__",
      "/staff-attendance?tab=coverages&leave=1",
      "/staff-attendance?institution_id=2",
      "/staff-attendance?date=2026-03-04",
      "/staff-attendance/?leave=42",
      "//evil.test/staff-attendance?leave=42",
      "/attendance?leave=42",
      "/homework?tab=coverages",
    ])
      expect(deepLink({ link_path: bad }), bad).toBeNull();
  });
});

describe("NotificationBell", () => {
  it("is not there for an account that receives no notifications", () => {
    const { container } = renderWith(<NotificationBell />, NO_PERMISSIONS);
    expect(container.innerHTML).toBe("");
    expect(api.getUnreadNotificationCount).not.toHaveBeenCalled();
  });

  it("shows the unread count, and 99+ when capped", async () => {
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 7,
      capped: false,
    });
    renderWith(<NotificationBell />, grantsOf("student"));
    expect((await screen.findByTestId("bell-badge")).textContent).toContain(
      "7",
    );
    expect(
      screen.getByRole("button", { name: "Notifications, 7 unread" }),
    ).toBeTruthy();
    cleanup();

    api.getUnreadNotificationCount.mockResolvedValue({
      count: 100,
      capped: true,
    });
    renderWith(<NotificationBell />, grantsOf("parent"));
    expect((await screen.findByTestId("bell-badge")).textContent).toContain(
      "99+",
    );
    cleanup();

    api.getUnreadNotificationCount.mockResolvedValue({
      count: 0,
      capped: false,
    });
    renderWith(<NotificationBell />, grantsOf("teacher"));
    await waitFor(() =>
      expect(api.getUnreadNotificationCount).toHaveBeenCalled(),
    );
    expect(screen.queryByTestId("bell-badge")).toBeNull();
  });

  it("opens an item, marking it read, and shows its text as text", async () => {
    const user = userEvent.setup();
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 2,
      capped: false,
    });
    api.getNotifications.mockResolvedValue({
      items: [
        note(1, {
          title: "Results released: Unit test 1",
          kind: "result_release",
          body: "<img src=x onerror=alert(1)> Open Results.",
          link_path: "/results",
        }),
        note(2, { is_read: true }),
      ],
      has_more: false,
    });
    renderWith(<NotificationBell />, grantsOf("student"));
    await user.click(
      await screen.findByRole("button", { name: /Notifications, 2 unread/ }),
    );
    await user.click(await screen.findByText("Results released: Unit test 1"));
    await waitFor(() =>
      expect(api.markNotificationRead).toHaveBeenCalledWith(1),
    );
    const body = await screen.findByTestId("notification-body");
    expect(body.textContent).toContain(
      "<img src=x onerror=alert(1)> Open Results.",
    );
    expect(body.querySelector("img")).toBeNull();
    // Nothing can be dismissed
    expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull();
    // The deep link goes to the page the alert is about
    await user.click(screen.getByRole("button", { name: /Open Results/ }));
    expect(navigate).toHaveBeenCalledWith({ to: "/results" });
  });

  it("marks everything read up to the newest item it shows", async () => {
    const user = userEvent.setup();
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 3,
      capped: false,
    });
    api.getNotifications.mockResolvedValue({
      items: [
        note(1, { pinned: true, publish_at: "2026-11-20T10:00:00.000Z" }),
        note(3, { publish_at: "2026-12-01T09:03:00.123Z" }),
        note(2),
      ],
      has_more: false,
    });
    renderWith(<NotificationBell />, grantsOf("parent"));
    await user.click(
      await screen.findByRole("button", { name: /Notifications, 3 unread/ }),
    );
    await screen.findByText("Notice 3");
    await user.click(screen.getByRole("button", { name: /Mark all read/ }));
    await waitFor(() =>
      expect(api.markAllNotificationsRead).toHaveBeenCalledWith(
        "2026-12-01T09:03:00.123Z",
      ),
    );
    await user.click(screen.getByRole("button", { name: "View all" }));
    expect(navigate).toHaveBeenCalledWith({ to: "/announcements" });
  });

  it("lists newest first, and marks read up to the newest unread it has not loaded", async () => {
    const user = userEvent.setup();
    // Eight standing pinned notices fill the list; two newer unread items do not fit
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 10,
      capped: false,
      latest_unread_at: "2026-12-01T10:30:00.456Z",
    });
    api.getNotifications.mockResolvedValue({
      items: [1, 2, 3, 4, 5, 6, 7, 8].map((id) => note(id, { pinned: true })),
      has_more: true,
    });
    renderWith(<NotificationBell />, grantsOf("parent"));
    await user.click(
      await screen.findByRole("button", { name: /Notifications, 10 unread/ }),
    );
    await screen.findByText("Notice 8");
    expect(api.getNotifications).toHaveBeenCalledWith({
      limit: 8,
      sort: "recent",
    });
    await user.click(screen.getByRole("button", { name: /Mark all read/ }));
    await waitFor(() =>
      expect(api.markAllNotificationsRead).toHaveBeenCalledWith(
        "2026-12-01T10:30:00.456Z",
      ),
    );
  });
});

describe("NotificationBell, exact times and marking unread", () => {
  it("shows each item's exact time, and marks an opened one unread from its sheet", async () => {
    const user = userEvent.setup();
    const at = "2026-01-15T09:01:00.123Z";
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 1,
      capped: false,
    });
    api.getNotifications.mockResolvedValue({
      items: [note(1, { publish_at: at, title: "Fees due" })],
      has_more: false,
    });
    renderWith(<NotificationBell />, grantsOf("parent"));
    await user.click(
      await screen.findByRole("button", { name: /Notifications, 1 unread/ }),
    );
    await screen.findByText("Fees due");
    // Compact: the exact time alone
    const [time] = timesAt(at);
    expect(time.textContent).toBe(localTime(at));
    expect(time.parentElement?.textContent).toBe(localTime(at));

    await user.click(screen.getByText("Fees due"));
    await waitFor(() =>
      expect(api.markNotificationRead).toHaveBeenCalledWith(1),
    );
    // Opened, so it can be marked unread again at once
    await user.click(
      await screen.findByRole("button", { name: /Mark as unread/ }),
    );
    await waitFor(() =>
      expect(api.markNotificationUnread).toHaveBeenCalledWith(1),
    );
    expect(toast.success).toHaveBeenCalledWith("Marked as unread");
    await waitFor(() =>
      expect(screen.queryByTestId("notification-body")).toBeNull(),
    );
  });
});

describe("NotificationDetailSheet", () => {
  const released = note(4, {
    kind: "result_release",
    title: "Results released: Unit test 4",
    link_path: "/results",
  });
  const sheet = (perms: PermissionSet) =>
    renderWith(
      <NotificationDetailSheet item={released} onOpenChange={() => {}} />,
      perms,
    );

  it("offers the deep link only to an account that may open the page", async () => {
    sheet(new Set([P.AnnouncementsRead]));
    expect(await screen.findByTestId("notification-body")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Open Results/ })).toBeNull();
    // Nor a way to dismiss it, whatever the account
    expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull();
    cleanup();

    sheet(new Set([P.AnnouncementsRead, P.GradebookSelf]));
    expect(
      await screen.findByRole("button", { name: /Open Results/ }),
    ).toBeTruthy();
  });

  it("opens the one exam an exam's alert is about", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    renderWith(
      <NotificationDetailSheet
        item={note(5, {
          kind: "system",
          category: "exam",
          title: "Exam scheduled: Final physics",
          link_path: "/exams?event=42",
        })}
        onOpenChange={onOpenChange}
      />,
      new Set([P.AnnouncementsRead, P.ExamsSelf]),
    );
    await user.click(await screen.findByRole("button", { name: /Open Exams/ }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(navigate).toHaveBeenCalledWith({
      to: "/exams",
      search: { event: 42 },
    });
    cleanup();
    navigate.mockReset();

    // A page link goes to the page alone
    renderWith(
      <NotificationDetailSheet item={released} onOpenChange={() => {}} />,
      new Set([P.AnnouncementsRead, P.GradebookSelf]),
    );
    await user.click(
      await screen.findByRole("button", { name: /Open Results/ }),
    );
    expect(navigate).toHaveBeenCalledWith({ to: "/results" });
  });

  it("says exactly when it was published, and offers unread only once read", async () => {
    const onMarkUnread = vi.fn();
    const at = released.publish_at;
    renderWith(
      <NotificationDetailSheet
        item={released}
        onOpenChange={() => {}}
        onMarkUnread={onMarkUnread}
      />,
      new Set([P.AnnouncementsRead]),
    );
    await screen.findByTestId("notification-body");
    const published = screen.getByText("Published").parentElement!;
    expect(published.querySelector(`time[datetime="${at}"]`)?.textContent).toBe(
      localTime(at),
    );
    // Not read yet: nothing to mark unread
    expect(screen.queryByRole("button", { name: /Mark as unread/ })).toBeNull();
    cleanup();

    const user = userEvent.setup();
    renderWith(
      <NotificationDetailSheet
        item={{ ...released, is_read: true }}
        onOpenChange={() => {}}
        onMarkUnread={onMarkUnread}
      />,
      new Set([P.AnnouncementsRead]),
    );
    await user.click(
      await screen.findByRole("button", { name: /Mark as unread/ }),
    );
    expect(onMarkUnread).toHaveBeenCalledWith(
      expect.objectContaining({ id: released.id }),
    );
  });
});

describe("AnnouncementsCenter", () => {
  it("gives an account that only reads its inbox, and no studio", async () => {
    api.getNotifications.mockResolvedValue({
      items: [note(1, { pinned: true, title: "Exams timetable" }), note(2)],
      has_more: false,
    });
    for (const role of ["student", "parent"] as const) {
      renderWith(<AnnouncementsCenter />, grantsOf(role));
      expect(await screen.findByText("Exams timetable")).toBeTruthy();
      expect(screen.getByRole("region", { name: "Pinned" })).toBeTruthy();
      expect(
        screen.queryByRole("tab", { name: /Broadcast Studio/ }),
      ).toBeNull();
      expect(
        screen.queryByRole("button", { name: /New announcement/ }),
      ).toBeNull();
      cleanup();
    }
    expect(api.getBroadcasts).not.toHaveBeenCalled();
  });

  it("filters the inbox, and offers no way to dismiss anything", async () => {
    const user = userEvent.setup();
    api.getNotifications.mockResolvedValue({
      items: [note(1), note(2)],
      has_more: false,
    });
    renderWith(<AnnouncementsCenter />, grantsOf("student"));
    await screen.findByText("Notice 1");
    await user.click(screen.getByRole("tab", { name: "Alerts" }));
    await waitFor(() =>
      expect(api.getNotifications).toHaveBeenLastCalledWith(
        expect.objectContaining({ kind: "alerts", limit: 20 }),
      ),
    );
    await user.click(screen.getByRole("tab", { name: /Unread/ }));
    await waitFor(() =>
      expect(api.getNotifications).toHaveBeenLastCalledWith(
        expect.objectContaining({ unread: true }),
      ),
    );
    await user.click(await screen.findByText("Notice 2"));
    expect(await screen.findByTestId("notification-body")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull();
    expect("dismissNotification" in api).toBe(false);
  });

  it("shows each item's exact time and how long ago", async () => {
    const at = "2026-01-15T09:01:00.123Z";
    api.getNotifications.mockResolvedValue({
      items: [note(1, { publish_at: at })],
      has_more: false,
    });
    renderWith(<AnnouncementsCenter />, grantsOf("student"));
    await screen.findByText("Notice 1");
    const [time] = timesAt(at);
    expect(time.textContent).toBe(localTime(at));
    expect(time.parentElement?.textContent).toBe(
      `${localTime(at)} · ${relativeTime(at)}`,
    );
  });

  it("marks a read item unread, from its row or its sheet", async () => {
    const user = userEvent.setup();
    api.getNotifications.mockResolvedValue({
      items: [note(1), note(2, { is_read: true })],
      has_more: false,
    });
    renderWith(<AnnouncementsCenter />, grantsOf("parent"));
    await screen.findByText("Notice 1");
    // Only a read item has the button, beside its row
    expect(
      screen.queryByRole("button", { name: "Mark Notice 1 as unread" }),
    ).toBeNull();
    await user.click(
      screen.getByRole("button", { name: "Mark Notice 2 as unread" }),
    );
    await waitFor(() =>
      expect(api.markNotificationUnread).toHaveBeenCalledWith(2),
    );
    expect(toast.success).toHaveBeenCalledWith("Marked as unread");

    // Opening an unread item reads it; its sheet can then mark it unread
    await user.click(screen.getByText("Notice 1"));
    await waitFor(() =>
      expect(api.markNotificationRead).toHaveBeenCalledWith(1),
    );
    await user.click(
      await screen.findByRole("button", { name: /^Mark as unread$/ }),
    );
    await waitFor(() =>
      expect(api.markNotificationUnread).toHaveBeenCalledWith(1),
    );
    await waitFor(() =>
      expect(screen.queryByTestId("notification-body")).toBeNull(),
    );
  });

  it("narrows the inbox to a range of days, in the viewer's time zone", async () => {
    const user = userEvent.setup();
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 2,
      capped: false,
      latest_unread_at: "2026-12-01T09:02:00.123Z",
    });
    api.getNotifications.mockResolvedValue({
      items: [note(1), note(2)],
      has_more: false,
    });
    renderWith(<AnnouncementsCenter />, grantsOf("parent"));
    await screen.findByText("Notice 1");
    const markAll = () =>
      screen.getByRole("button", {
        name: /Mark all as read/,
      }) as HTMLButtonElement;
    await waitFor(() => expect(markAll().disabled).toBe(false));

    fireEvent.change(screen.getByLabelText("From date"), {
      target: { value: "2026-11-10" },
    });
    fireEvent.change(screen.getByLabelText("To date"), {
      target: { value: "2026-11-12" },
    });
    await waitFor(() =>
      expect(api.getNotifications).toHaveBeenLastCalledWith(
        expect.objectContaining({
          from: localDayStartISO("2026-11-10"),
          to: localDayEndISO("2026-11-12"),
        }),
      ),
    );
    // Everything is marked read only from a view of everything: not from
    // this range, even once its results are in
    await waitFor(() => expect(screen.queryByLabelText("Updating")).toBeNull());
    expect(screen.getByText("Notice 1")).toBeTruthy();
    expect(markAll().disabled).toBe(true);

    // An inverted range is said so, and never asked for
    api.getNotifications.mockClear();
    fireEvent.change(screen.getByLabelText("From date"), {
      target: { value: "2026-11-20" },
    });
    expect(
      await screen.findByText("End date must be on or after start date."),
    ).toBeTruthy();
    await new Promise((r) => setTimeout(r, 50));
    expect(api.getNotifications).not.toHaveBeenCalled();
    expect(markAll().disabled).toBe(true);

    // Cleared, the whole feed again
    await user.click(screen.getByRole("button", { name: /Clear dates/ }));
    expect((screen.getByLabelText("From date") as HTMLInputElement).value).toBe(
      "",
    );
    expect((screen.getByLabelText("To date") as HTMLInputElement).value).toBe(
      "",
    );
    expect(screen.queryByRole("button", { name: /Clear dates/ })).toBeNull();
    await waitFor(() => expect(markAll().disabled).toBe(false));
  });

  it("keeps the empty inbox in place while a search loads", async () => {
    const user = userEvent.setup();
    renderWith(<AnnouncementsCenter />, grantsOf("student"));
    expect(await screen.findByText("No notifications yet")).toBeTruthy();

    let resolve: (page: NotificationPage) => void = () => {};
    api.getNotifications.mockImplementation(
      () =>
        new Promise<NotificationPage>((r) => {
          resolve = r;
        }),
    );
    await user.type(screen.getByLabelText("Search notifications"), "fees");
    await waitFor(() =>
      expect(api.getNotifications).toHaveBeenLastCalledWith(
        expect.objectContaining({ q: "fees" }),
      ),
    );
    // Still the empty inbox: no skeleton in its place, a spinner in the box
    expect(screen.getByText("No notifications yet")).toBeTruthy();
    expect(document.querySelectorAll(".animate-pulse")).toHaveLength(0);
    expect(screen.getByLabelText("Updating")).toBeTruthy();

    resolve({ items: [], has_more: false });
    expect(await screen.findByText("Nothing matches")).toBeTruthy();
    expect(document.querySelectorAll(".animate-pulse")).toHaveLength(0);
    expect(screen.queryByLabelText("Updating")).toBeNull();
    // Idle and filled, the box clears
    await user.click(screen.getByRole("button", { name: "Clear search" }));
    expect(
      (screen.getByLabelText("Search notifications") as HTMLInputElement).value,
    ).toBe("");
  });

  it("marks all read only from a view of every item", async () => {
    const user = userEvent.setup();
    api.getUnreadNotificationCount.mockResolvedValue({
      count: 3,
      capped: false,
      latest_unread_at: "2026-12-01T10:30:00.456Z",
    });
    api.getNotifications.mockResolvedValue({
      items: [note(1, { pinned: true }), note(2)],
      has_more: true,
    });
    renderWith(<AnnouncementsCenter />, grantsOf("parent"));
    await screen.findByText("Notice 1");
    const markAll = () =>
      screen.getByRole("button", {
        name: /Mark all as read/,
      }) as HTMLButtonElement;
    await waitFor(() => expect(markAll().disabled).toBe(false));

    for (const tab of ["Alerts", "Announcements"]) {
      await user.click(screen.getByRole("tab", { name: tab }));
      await waitFor(() => expect(markAll().disabled).toBe(true));
    }
    await user.click(screen.getByRole("tab", { name: /Unread/ }));
    await waitFor(() => expect(markAll().disabled).toBe(false));
    await user.type(screen.getByLabelText("Search notifications"), "fees");
    await waitFor(() => expect(markAll().disabled).toBe(true));
    await user.clear(screen.getByLabelText("Search notifications"));
    await waitFor(() => expect(markAll().disabled).toBe(false));

    // Up to the newest unread item, though only older ones are loaded
    await user.click(markAll());
    await waitFor(() =>
      expect(api.markAllNotificationsRead).toHaveBeenCalledWith(
        "2026-12-01T10:30:00.456Z",
      ),
    );
  });

  it("holds a sender to the sections and students they teach, unpinned", async () => {
    const user = userEvent.setup();
    api.getAnnouncementTargets.mockResolvedValue({
      ...TARGETS,
      scope: "teaching",
      grades: [],
      roles: [],
    });
    renderWith(<AnnouncementsCenter />, grantsOf("teacher"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    await user.click(
      await screen.findByRole("button", { name: /New announcement/ }),
    );
    const dialog = await screen.findByRole("dialog");
    const audience = within(dialog).getByRole("radiogroup", {
      name: "Audience",
    });
    expect(
      within(audience)
        .getAllByRole("radio")
        .map((r) => r.textContent),
    ).toEqual(["My sections", "My students"]);
    for (const closed of [/Whole school/, /Grades/, /Roles/])
      expect(within(dialog).queryByRole("radio", { name: closed })).toBeNull();
    expect(within(dialog).queryByLabelText(/Pin to the top/)).toBeNull();
    expect(within(dialog).queryByLabelText(/Publish at/)).toBeNull();
    // Families, not every account
    const groups = within(dialog).getByRole("radiogroup", {
      name: "Recipient group",
    });
    expect(
      within(groups).queryByRole("radio", { name: "Everyone" }),
    ).toBeNull();

    await user.type(within(dialog).getByLabelText("Title"), "Science fair");
    await user.type(
      within(dialog).getByLabelText("Message"),
      "Bring your projects.",
    );
    await user.click(
      within(groups).getByRole("radio", { name: "Parents only" }),
    );
    await user.click(
      await within(dialog).findByRole("checkbox", { name: "Grade 10-A" }),
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Publish now" }),
    );
    await waitFor(() =>
      expect(api.createBroadcast).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Science fair",
          body: "Bring your projects.",
          audience_type: "sections",
          recipient_group: "parents",
          targets: [{ type: "section", id: 41 }],
          pinned: false,
          status: "published",
          publish_at: undefined,
        }),
      ),
    );
    expect(toast.success).toHaveBeenCalledWith("Announcement published");
  });

  it("refuses to send without a recipient", async () => {
    const user = userEvent.setup();
    renderWith(<AnnouncementsCenter />, grantsOf("teacher"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    await user.click(
      await screen.findByRole("button", { name: /New announcement/ }),
    );
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Title"), "Hello");
    await user.type(within(dialog).getByLabelText("Message"), "Class news.");
    await user.click(
      within(dialog).getByRole("button", { name: "Publish now" }),
    );
    expect(
      await within(dialog).findByText("Choose who it is for."),
    ).toBeTruthy();
    expect(api.createBroadcast).not.toHaveBeenCalled();
  });

  it("gives a manager every audience, pinning and scheduling", async () => {
    const user = userEvent.setup();
    renderWith(<AnnouncementsCenter />, grantsOf("admin"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    await user.click(
      await screen.findByRole("button", { name: /New announcement/ }),
    );
    const dialog = await screen.findByRole("dialog");
    const audience = within(dialog).getByRole("radiogroup", {
      name: "Audience",
    });
    expect(
      within(audience)
        .getAllByRole("radio")
        .map((r) => r.textContent),
    ).toEqual([
      "Whole school",
      "Grades",
      "Sections",
      "Roles",
      "Specific people",
    ]);
    expect(within(dialog).getByLabelText(/Publish at/)).toBeTruthy();
    expect(within(dialog).getByLabelText(/Expires at/)).toBeTruthy();

    await user.type(within(dialog).getByLabelText("Title"), "Holiday");
    await user.type(
      within(dialog).getByLabelText("Message"),
      "School is closed.",
    );
    await user.click(within(dialog).getByRole("radio", { name: "Everyone" }));
    await user.click(within(dialog).getByLabelText(/Pin to the top/));
    await user.click(
      within(dialog).getByRole("button", { name: "Publish now" }),
    );
    await waitFor(() =>
      expect(api.createBroadcast).toHaveBeenCalledWith(
        expect.objectContaining({
          audience_type: "school",
          recipient_group: "all",
          targets: [],
          pinned: true,
        }),
      ),
    );
  });

  it("files expired broadcasts under their own tab", async () => {
    const user = userEvent.setup();
    renderWith(<AnnouncementsCenter />, grantsOf("admin"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    const states = await screen.findByRole("tablist", { name: "Status" });
    expect(
      within(states)
        .getAllByRole("tab")
        .map((t) => t.textContent),
    ).toEqual([
      "All",
      "Published",
      "Scheduled",
      "Drafts",
      "Expired",
      "Archived",
    ]);
    await user.click(within(states).getByRole("tab", { name: "Expired" }));
    await waitFor(() =>
      expect(api.getBroadcasts).toHaveBeenLastCalledWith(
        expect.objectContaining({ state: "expired" }),
      ),
    );
  });

  it("gives every broadcast its exact time, as its state has it", async () => {
    const user = userEvent.setup();
    api.getBroadcasts.mockResolvedValue({
      items: [
        broadcast(1, {
          title: "Live one",
          publish_at: "2026-11-20T08:00:00.000Z",
        }),
        broadcast(2, {
          title: "A draft",
          status: "draft",
          state: "draft",
          updated_at: "2026-11-25T10:30:00.000Z",
        }),
        broadcast(3, {
          title: "Later",
          state: "scheduled",
          publish_at: "2026-12-24T07:00:00.000Z",
        }),
      ],
      has_more: false,
    });
    api.getBroadcast.mockImplementation(async (id: number) =>
      broadcast(id, {
        title: "Live one",
        publish_at: "2026-11-20T08:00:00.000Z",
        read_count: 3,
      }),
    );
    renderWith(<AnnouncementsCenter />, grantsOf("admin"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    const rows = await screen.findAllByTestId("broadcast-row");
    const line = (i: number, iso: string) => {
      const time = rows[i].querySelector(`time[datetime="${iso}"]`);
      expect(time?.textContent).toBe(localTime(iso));
      return rows[i].textContent ?? "";
    };
    line(0, "2026-11-20T08:00:00.000Z");
    expect(line(1, "2026-11-25T10:30:00.000Z")).toContain(
      `edited ${localTime("2026-11-25T10:30:00.000Z")}`,
    );
    expect(line(2, "2026-12-24T07:00:00.000Z")).toContain(
      `goes live ${localTime("2026-12-24T07:00:00.000Z")}`,
    );

    await user.click(within(rows[0]).getByRole("button", { name: /View/ }));
    const sheet = await screen.findByRole("dialog");
    const published = within(sheet).getByText("Published").parentElement!;
    expect(
      published.querySelector('time[datetime="2026-11-20T08:00:00.000Z"]')
        ?.textContent,
    ).toBe(localTime("2026-11-20T08:00:00.000Z"));
  });

  it("narrows the studio to a range of publish days", async () => {
    const user = userEvent.setup();
    renderWith(<AnnouncementsCenter />, grantsOf("admin"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    await screen.findByRole("tablist", { name: "Status" });
    fireEvent.change(screen.getByLabelText("From date"), {
      target: { value: "2026-11-01" },
    });
    fireEvent.change(screen.getByLabelText("To date"), {
      target: { value: "2026-11-30" },
    });
    await waitFor(() =>
      expect(api.getBroadcasts).toHaveBeenLastCalledWith(
        expect.objectContaining({
          from: localDayStartISO("2026-11-01"),
          to: localDayEndISO("2026-11-30"),
        }),
      ),
    );
    expect(await screen.findByText("Nothing matches")).toBeTruthy();
  });

  it("asks before archiving a live broadcast", async () => {
    const user = userEvent.setup();
    api.getBroadcasts.mockResolvedValue({
      items: [broadcast(12, { title: "Sports day" })],
      has_more: false,
    });
    api.archiveBroadcast.mockResolvedValue(
      broadcast(12, {
        title: "Sports day",
        state: "archived",
        can_edit: false,
      }),
    );
    renderWith(<AnnouncementsCenter />, grantsOf("staff"));
    await user.click(screen.getByRole("tab", { name: /Broadcast Studio/ }));
    await user.click(
      await screen.findByRole("button", { name: "Archive Sports day" }),
    );
    const confirm = await screen.findByRole("alertdialog");
    expect(confirm.textContent).toMatch(/is live/);
    expect(api.archiveBroadcast).not.toHaveBeenCalled();
    await user.click(within(confirm).getByRole("button", { name: "Archive" }));
    await waitFor(() => expect(api.archiveBroadcast).toHaveBeenCalledWith(12));
  });
});

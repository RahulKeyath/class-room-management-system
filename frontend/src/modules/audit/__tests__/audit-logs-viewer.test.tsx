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

import type { AuditLogItem, AuditLogPage, AuditStats } from "@/lib/api";
import { AuditLogsManager } from "../components/audit-logs-manager";
import {
  EMPTY_FILTERS,
  isCustomRangeInvalid,
  localDayEndISO,
  localDayStartISO,
  parseYmd,
  toParams,
} from "../lib";

const auth = vi.hoisted(() => ({
  user: { id: "7", institution_id: 3, role: "admin", role_id: 1 },
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getAuditStats: vi.fn(),
  getAuditLogs: vi.fn(),
  exportAuditLogsCsv: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

const toast = vi.hoisted(() => ({
  success: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
}));
vi.mock("sonner", () => ({ toast }));

function event(id: number, over: Partial<AuditLogItem> = {}): AuditLogItem {
  return {
    id,
    created_at: new Date(Date.now() - id * 60_000).toISOString(),
    category: "access",
    action: "role.updated",
    outcome: "success",
    severity: "warning",
    actor_user_id: 7,
    actor_role_id: 1,
    actor_role_slug: "admin",
    actor_identifier: "",
    actor_name: "Ada Admin",
    actor_email: "ada@school.test",
    resource_type: "role",
    resource_id: "12",
    resource_label: "Exam Coordinator",
    summary: `Event ${id}`,
    changes: {},
    metadata: {},
    request_id: `req-${id}`,
    ip_address: "203.0.113.7",
    user_agent: "Firefox",
    ...over,
  };
}

const WINDOW = {
  from: "2026-11-24T00:00:00Z",
  to: "2026-12-01T00:00:00Z",
};

function page(items: AuditLogItem[], next?: string): AuditLogPage {
  return { items, has_more: Boolean(next), next_cursor: next, window: WINDOW };
}

const STATS: AuditStats = {
  days: 7,
  total_events: 1234,
  last_24h: 56,
  failed_logins_24h: 7,
  denied_requests_24h: 3,
  access_changes_7d: 9,
  critical_events_7d: 2,
};

const lastCall = () => api.getAuditLogs.mock.calls.at(-1)?.[0] ?? {};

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
  api.getAuditStats.mockReset().mockResolvedValue(STATS);
  api.getAuditLogs.mockReset().mockResolvedValue(page([event(1), event(2)]));
  api.exportAuditLogsCsv.mockReset();
  Object.values(toast).forEach((fn) => fn.mockReset());
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function renderConsole() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AuditLogsManager />
    </QueryClientProvider>,
  );
}

describe("AuditLogsManager", () => {
  it("shows the headline figures and the newest events", async () => {
    renderConsole();
    expect(await screen.findByText("1,234")).toBeTruthy();
    expect(screen.getByTestId("metric-Failed sign-ins (24h)").textContent).toBe(
      "7",
    );
    expect(screen.getByTestId("metric-Access denials (24h)").textContent).toBe(
      "3",
    );
    expect(
      screen.getByTestId("metric-Role & privilege edits (7d)").textContent,
    ).toBe("9");
    expect(screen.getByText("2 critical")).toBeTruthy();
    expect(api.getAuditStats).toHaveBeenCalledWith(7);

    const rows = await screen.findAllByTestId("audit-row");
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getAllByText("role.updated")).toBeTruthy();
    expect(within(rows[0]).getByText("Ada Admin")).toBeTruthy();
    // The opening view is the last week, a page at a time
    expect(lastCall()).toMatchObject({ limit: 50 });
    const from = new Date(lastCall().from).getTime();
    expect(Date.now() - from).toBeGreaterThan(6.9 * 86_400_000);
    expect(Date.now() - from).toBeLessThan(7.1 * 86_400_000);
  });

  it("loads older events from the cursor, over the first page's window", async () => {
    api.getAuditLogs
      .mockResolvedValueOnce(page([event(1), event(2)], "cursor-1"))
      .mockResolvedValueOnce(page([event(3)]));
    renderConsole();
    const user = userEvent.setup();
    expect(await screen.findAllByTestId("audit-row")).toHaveLength(2);
    expect(screen.getByText(/older events available/)).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Load older events" }));
    await waitFor(() =>
      expect(screen.getAllByTestId("audit-row")).toHaveLength(3),
    );
    expect(lastCall()).toMatchObject({
      cursor: "cursor-1",
      from: WINDOW.from,
      to: WINDOW.to,
      limit: 50,
    });
    expect(
      screen.queryByRole("button", { name: "Load older events" }),
    ).toBeNull();
    expect(screen.getByText("3 events loaded")).toBeTruthy();
  });

  it("filters by search, outcome and window", async () => {
    renderConsole();
    const user = userEvent.setup();
    await screen.findAllByTestId("audit-row");

    await user.type(
      screen.getByRole("textbox", { name: "Search events" }),
      "exam",
    );
    await waitFor(() => expect(lastCall()).toMatchObject({ q: "exam" }));

    await user.click(screen.getByRole("combobox", { name: "Outcome" }));
    await user.click(await screen.findByRole("option", { name: "Denied" }));
    await waitFor(() =>
      expect(lastCall()).toMatchObject({ q: "exam", outcome: "denied" }),
    );

    await user.click(screen.getByRole("combobox", { name: "Time window" }));
    await user.click(
      await screen.findByRole("option", { name: "Last 24 hours" }),
    );
    await waitFor(() => {
      const from = new Date(lastCall().from).getTime();
      expect(Date.now() - from).toBeLessThan(25 * 3_600_000);
    });

    await user.click(screen.getByRole("button", { name: "Reset filters" }));
    await waitFor(() => {
      expect(lastCall().q).toBeUndefined();
      expect(lastCall().outcome).toBeUndefined();
    });
  });

  it("opens an event with its changes, details and request", async () => {
    api.getAuditLogs.mockResolvedValue(
      page([
        event(1, {
          summary:
            "Updated role Exam Coordinator: 1 permissions granted, 1 revoked",
          changes: {
            permissions: { added: ["system.audit"], removed: ["staff.view"] },
            status: { from: "active", to: "inactive" },
            contact_details: { changed: true },
          },
          metadata: { slug: "exam_coordinator", system_role: false },
        }),
      ]),
    );
    renderConsole();
    const user = userEvent.setup();
    await user.click((await screen.findAllByTestId("audit-row"))[0]);

    const sheet = await screen.findByRole("dialog");
    expect(
      within(sheet).getByText(
        "Updated role Exam Coordinator: 1 permissions granted, 1 revoked",
      ),
    ).toBeTruthy();
    const permissions = sheet.querySelector('[data-field="permissions"]')!;
    expect(
      within(permissions as HTMLElement).getByText("system.audit"),
    ).toBeTruthy();
    expect(
      within(permissions as HTMLElement).getByText("staff.view"),
    ).toBeTruthy();
    const status = sheet.querySelector('[data-field="status"]') as HTMLElement;
    expect(within(status).getByText("active")).toBeTruthy();
    expect(within(status).getByText("inactive")).toBeTruthy();
    expect(within(sheet).getByText(/values are not kept/)).toBeTruthy();
    expect(within(sheet).getByText("exam_coordinator")).toBeTruthy();
    expect(within(sheet).getByText("req-1")).toBeTruthy();
    expect(within(sheet).getByText("203.0.113.7")).toBeTruthy();

    // From an event to everything its actor did
    await user.click(
      within(sheet).getByRole("button", { name: "This actor's events" }),
    );
    await waitFor(() => expect(lastCall()).toMatchObject({ actor_user_id: 7 }));
    expect(screen.getByText("Actor: Ada Admin")).toBeTruthy();
    await user.click(
      screen.getByRole("button", { name: "Remove filter Actor: Ada Admin" }),
    );
    await waitFor(() => expect(lastCall().actor_user_id).toBeUndefined());
  });

  it("exports what the filters select, and says when the export was cut", async () => {
    const createObjectURL = vi.fn(() => "blob:audit");
    URL.createObjectURL = createObjectURL;
    URL.revokeObjectURL = vi.fn();
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    api.exportAuditLogsCsv
      .mockResolvedValueOnce({
        blob: new Blob(["id\n"]),
        filename: "audit-log-20261201.csv",
        count: 42,
        truncated: false,
      })
      .mockResolvedValueOnce({
        blob: new Blob(["id\n"]),
        filename: "audit-log-20261201.csv",
        count: 10000,
        truncated: true,
      })
      .mockRejectedValueOnce(new Error('API Error 403: {"error":"no"}'));
    renderConsole();
    const user = userEvent.setup();
    await screen.findAllByTestId("audit-row");
    await user.type(
      screen.getByRole("textbox", { name: "Search events" }),
      "x",
    );
    await waitFor(() => expect(lastCall()).toMatchObject({ q: "x" }));

    const exportButton = screen.getByRole("button", { name: "Export CSV" });
    await user.click(exportButton);
    await waitFor(() =>
      expect(toast.success).toHaveBeenCalledWith("Exported 42 events"),
    );
    expect(api.exportAuditLogsCsv.mock.calls[0][0]).toMatchObject({ q: "x" });
    expect(createObjectURL).toHaveBeenCalled();
    expect(click).toHaveBeenCalled();

    await user.click(exportButton);
    await waitFor(() => expect(toast.warning).toHaveBeenCalled());
    expect(toast.warning.mock.calls[0][0]).toMatch(/newest 10,000/);

    await user.click(exportButton);
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("Export failed", {
        description: "no",
      }),
    );
  });

  it("shows a failed read with a way to retry", async () => {
    api.getAuditLogs.mockRejectedValue(
      new Error('API Error 400: {"error":"from must not be after to"}'),
    );
    renderConsole();
    expect(
      await screen.findByText("Could not load the audit trail"),
    ).toBeTruthy();
    expect(screen.getByText("from must not be after to")).toBeTruthy();
  });
});

// The local time an ISO instant falls at, field by field
const localParts = (iso: string) => {
  const d = new Date(iso);
  return [
    d.getFullYear(),
    d.getMonth() + 1,
    d.getDate(),
    d.getHours(),
    d.getMinutes(),
    d.getSeconds(),
    d.getMilliseconds(),
  ];
};

describe("a custom range", () => {
  it("is sent as whole days in the viewer's time zone", () => {
    const params = toParams({
      ...EMPTY_FILTERS,
      window: "custom",
      from: "2026-11-10",
      to: "2026-11-12",
    });
    expect(localParts(params.from!)).toEqual([2026, 11, 10, 0, 0, 0, 0]);
    expect(localParts(params.to!)).toEqual([2026, 11, 12, 23, 59, 59, 999]);
    // As instants, so the API never reads them as UTC days
    expect(params.from).toBe(new Date(2026, 10, 10).toISOString());
    expect(params.to).toMatch(/Z$/);

    // An open end is left to the API
    const open = toParams({ ...EMPTY_FILTERS, window: "custom", from: "" });
    expect(open.from).toBeUndefined();
    expect(open.to).toBeUndefined();
  });

  it("refuses dates that do not exist, and inverted ranges", () => {
    expect(parseYmd("2026-11-10")).toEqual([2026, 11, 10]);
    expect(parseYmd("2026-1-5")).toBeNull();
    expect(localDayStartISO("2026-02-30")).toBeUndefined();
    expect(localDayEndISO("2026-13-01")).toBeUndefined();
    const range = (from: string, to: string) => ({
      ...EMPTY_FILTERS,
      window: "custom" as const,
      from,
      to,
    });
    expect(isCustomRangeInvalid(range("2026-11-20", "2026-11-10"))).toBe(true);
    expect(isCustomRangeInvalid(range("2026-11-10", "2026-11-10"))).toBe(false);
    expect(isCustomRangeInvalid(range("2026-11-20", ""))).toBe(false);
    expect(
      isCustomRangeInvalid({
        ...range("2026-11-20", "2026-11-10"),
        window: "7d",
      }),
    ).toBe(false);
  });

  it("keeps Reset in reach, and never sends or exports an inverted range", async () => {
    renderConsole();
    const user = userEvent.setup();
    await screen.findAllByTestId("audit-row");

    await user.click(screen.getByRole("combobox", { name: "Time window" }));
    await user.click(
      await screen.findByRole("option", { name: "Custom range" }),
    );
    const reset = screen.getByRole("button", { name: "Reset filters" });
    expect((reset as HTMLButtonElement).disabled).toBe(false);

    fireEvent.change(screen.getByLabelText("From"), {
      target: { value: "2026-11-10" },
    });
    fireEvent.change(screen.getByLabelText("To"), {
      target: { value: "2026-11-12" },
    });
    await waitFor(() =>
      expect(lastCall()).toMatchObject({
        from: localDayStartISO("2026-11-10"),
        to: localDayEndISO("2026-11-12"),
      }),
    );

    // Inverted: explained, and neither read nor exported
    const reads = api.getAuditLogs.mock.calls.length;
    fireEvent.change(screen.getByLabelText("From"), {
      target: { value: "2026-11-20" },
    });
    expect((await screen.findByRole("alert")).textContent).toMatch(
      /End date must be on or after start date/,
    );
    await new Promise((r) => setTimeout(r, 400));
    expect(api.getAuditLogs.mock.calls.length).toBe(reads);
    const exportButton = screen.getByRole("button", { name: "Export CSV" });
    expect((exportButton as HTMLButtonElement).disabled).toBe(true);
    await user.click(exportButton);
    expect(api.exportAuditLogsCsv).not.toHaveBeenCalled();

    // Reset brings back the last 7 days
    await user.click(screen.getByRole("button", { name: "Reset filters" }));
    await waitFor(() => {
      const from = new Date(lastCall().from).getTime();
      expect(Date.now() - from).toBeGreaterThan(6.9 * 86_400_000);
      expect(lastCall().to).toBeUndefined();
    });
    expect(
      screen.getByRole("combobox", { name: "Time window" }).textContent,
    ).toBe("Last 7 days");
    expect(screen.queryByLabelText("From")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

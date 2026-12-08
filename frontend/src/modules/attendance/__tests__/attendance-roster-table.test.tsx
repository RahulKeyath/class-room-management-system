// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type { AttendanceRoster } from "@/lib/api";
import {
  PERMISSIONS as P,
  satisfiesGate,
  type PermissionGate,
  type PermissionId,
  type PermissionSet,
} from "@/lib/permissions";
import { customRole } from "@/lib/__tests__/role-grants";
import { AttendanceRosterTable } from "../components/attendance-roster-table";

const account = vi.hoisted(() => ({
  permissions: new Set<string>() as PermissionSet,
}));

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: { institution_id: 1 },
    can: (gate: PermissionGate | PermissionId) =>
      satisfiesGate(account.permissions, gate),
  }),
}));

const roster: AttendanceRoster = {
  section: {
    id: 9,
    class_name: "Grade 5",
    section_name: "A",
    grade_name: "Grade 5",
    room_number: "101",
    term_id: 1,
    term_name: "Year",
  },
  date: "2026-11-27",
  period_id: null,
  is_marked: true,
  summary: {
    total: 2,
    present: 1,
    absent: 1,
    late: 0,
    excused: 0,
    unmarked: 0,
    attendance_rate: 50,
  },
  students: [
    {
      student_id: 1,
      admission_number: "A-1",
      roll_number: "1",
      full_name: "Asha Rao",
      email: "asha@school.test",
      attendance_id: 11,
      status: "present",
      remarks: "",
      marked_by_name: "Ms Teacher",
      marked_at: null,
    },
    {
      student_id: 2,
      admission_number: "A-2",
      roll_number: "2",
      full_name: "Ben Lee",
      email: "ben@school.test",
      attendance_id: 12,
      status: "absent",
      remarks: "Doctor's note",
      marked_by_name: "Ms Teacher",
      marked_at: null,
    },
  ],
};

const save = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", async () => {
  const client =
    await vi.importActual<typeof import("@/lib/api/client")>(
      "@/lib/api/client",
    );
  return {
    api: {
      getAttendanceRoster: () => Promise.resolve(roster),
      saveAttendanceBatch: save,
    },
    apiErrorMessage: client.apiErrorMessage,
  };
});

function renderRoster(permissions: PermissionSet) {
  account.permissions = permissions;
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AttendanceRosterTable sectionId={9} date="2026-11-27" periodId={null} />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  save.mockReset();
});

describe("AttendanceRosterTable for a register the account may only view", () => {
  it("shows the marks without offering to change them", async () => {
    renderRoster(customRole(P.AttendanceView));
    const asha = await screen.findByRole("radiogroup", {
      name: "Attendance for Asha Rao",
    });
    const user = userEvent.setup();

    // Every status button is disabled, and clicking one changes nothing
    const buttons = within(asha).getAllByRole("radio");
    expect(buttons.length).toBe(4);
    for (const b of buttons)
      expect((b as HTMLButtonElement).disabled).toBe(true);
    const present = within(asha).getByRole("radio", { name: /present/i });
    expect(present.getAttribute("aria-checked")).toBe("true");
    await user.click(within(asha).getByRole("radio", { name: /absent/i }));
    expect(present.getAttribute("aria-checked")).toBe("true");

    // No bulk marking, and saving is off
    expect(
      screen.queryByRole("button", { name: /mark all present/i }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", { name: /mark all absent/i }),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: /^clear$/i })).toBeNull();
    const saveButton = screen.getByRole("button", { name: /save attendance/i });
    expect((saveButton as HTMLButtonElement).disabled).toBe(true);
    expect(
      screen.getByText(/can view this register but not record it/i),
    ).toBeTruthy();

    // Empty remarks offer nothing; existing ones can be read, not edited
    const none = screen.getByRole("button", {
      name: "No remarks for Asha Rao",
    });
    expect((none as HTMLButtonElement).disabled).toBe(true);
    await user.click(
      screen.getByRole("button", { name: "Read remarks for Ben Lee" }),
    );
    const note = (await screen.findByDisplayValue(
      "Doctor's note",
    )) as HTMLTextAreaElement;
    expect(note.readOnly).toBe(true);
    await user.type(note, " edited");
    expect(note.value).toBe("Doctor's note");
    expect(screen.getByText("Read-only")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(save).not.toHaveBeenCalled();
  });
});

describe("AttendanceRosterTable for an account that marks", () => {
  it("offers every control", async () => {
    renderRoster(customRole(P.AttendanceView, P.AttendanceMark));
    const asha = await screen.findByRole("radiogroup", {
      name: "Attendance for Asha Rao",
    });
    for (const b of within(asha).getAllByRole("radio"))
      expect((b as HTMLButtonElement).disabled).toBe(false);
    expect(
      screen.getByRole("button", { name: /mark all present/i }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Add remarks for Asha Rao" }),
    ).toBeTruthy();

    // A change enables saving
    const user = userEvent.setup();
    await user.click(within(asha).getByRole("radio", { name: /late/i }));
    const saveButton = screen.getByRole("button", {
      name: /save attendance \(1\)/i,
    });
    expect((saveButton as HTMLButtonElement).disabled).toBe(false);
  });
});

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
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import type { DbInstitutionalRole } from "@/lib/api";
import type { RoleFormData, UserRoleItem } from "../types";
import { RolesManager } from "../components/roles-manager";

// Editing the signed-in account's own role changes its access in this
// session, so the portal reloads its profile; editing another role does not.

const auth = vi.hoisted(() => ({
  // The account holds role 5, "dean"
  user: { id: "7", institution_id: 1, role: "dean", role_id: 5 },
  refreshProfile: vi.fn(),
}));
vi.mock("@/lib/auth-context", () => ({ useAuth: () => auth }));

const api = vi.hoisted(() => ({
  getDepartments: vi.fn(),
  getPermissions: vi.fn(),
  getInstitutionalRoles: vi.fn(),
  updateInstitutionalRole: vi.fn(),
}));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

// The editor saves what it was opened with; the inspector offers to edit the
// role it shows (the first, until another is picked)
vi.mock("../components/role-dialog", () => ({
  RoleDialog: ({
    open,
    roleToEdit,
    onSave,
  }: {
    open: boolean;
    roleToEdit?: UserRoleItem | null;
    onSave: (data: RoleFormData) => void;
  }) =>
    open && roleToEdit ? (
      <button
        onClick={() =>
          onSave({
            name: roleToEdit.name,
            slug: roleToEdit.slug,
            department: roleToEdit.department,
            description: roleToEdit.description,
            color: roleToEdit.color,
            status: roleToEdit.status,
            iconName: roleToEdit.iconName,
            permissions: [...roleToEdit.permissions, "syllabus.view"],
          })
        }
      >
        Save {roleToEdit.name}
      </button>
    ) : null,
}));
vi.mock("../components/role-details-panel", () => ({
  RoleDetailsPanel: ({
    role,
    onEdit,
  }: {
    role: UserRoleItem;
    onEdit: (role: UserRoleItem) => void;
  }) => <button onClick={() => onEdit(role)}>Edit {role.name}</button>,
}));
vi.mock("../components/role-delete-dialog", () => ({
  RoleDeleteDialog: () => null,
}));
vi.mock("../components/department-manager-dialog", () => ({
  DepartmentManagerDialog: () => null,
}));

function dbRole(
  id: number,
  name: string,
  slug: string,
  over: Partial<DbInstitutionalRole> = {},
): DbInstitutionalRole {
  return {
    id,
    name,
    slug,
    department: "Academics",
    description: `${name} role`,
    color: "#6366f1",
    iconName: "ShieldCheck",
    institutionId: 1,
    status: "active",
    isSystem: false,
    permissions: ["academics.view"],
    createdAt: "2026-11-01",
    updatedAt: "2026-11-01",
    ...over,
  };
}

const DEAN = dbRole(5, "Dean", "dean");
const LIBRARIAN = dbRole(9, "Librarian", "librarian");

beforeAll(() => {
  // Radix measures elements jsdom does not lay out
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
});

beforeEach(() => {
  auth.refreshProfile.mockReset().mockResolvedValue(undefined);
  api.getDepartments.mockResolvedValue([{ id: 1, name: "Academics" }]);
  api.getPermissions.mockResolvedValue([]);
  api.updateInstitutionalRole.mockImplementation(
    (id: string, payload: Partial<DbInstitutionalRole>) =>
      Promise.resolve(
        dbRole(Number(id), payload.name ?? "", payload.slug ?? "", payload),
      ),
  );
  // The logs of a failure are not this test's
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

// The roles, the first of them inspected
async function renderWith(...roles: DbInstitutionalRole[]) {
  api.getInstitutionalRoles.mockResolvedValue(roles);
  render(<RolesManager />);
  await screen.findByRole("button", { name: `Edit ${roles[0].name}` });
}

describe("RolesManager", () => {
  it("reloads the profile after saving the account's own role", async () => {
    await renderWith(DEAN, LIBRARIAN);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Edit Dean" }));
    await user.click(screen.getByRole("button", { name: "Save Dean" }));
    await waitFor(() => expect(auth.refreshProfile).toHaveBeenCalledTimes(1));
    expect(api.updateInstitutionalRole).toHaveBeenCalledWith(
      "5",
      expect.objectContaining({
        permissions: ["academics.view", "syllabus.view"],
      }),
    );
  });

  it("reloads the profile after switching the account's own role off", async () => {
    await renderWith(DEAN, LIBRARIAN);
    await userEvent
      .setup()
      .click(screen.getByRole("switch", { name: "Toggle status for Dean" }));
    await waitFor(() => expect(auth.refreshProfile).toHaveBeenCalledTimes(1));
    expect(api.updateInstitutionalRole).toHaveBeenCalledWith(
      "5",
      expect.objectContaining({ status: "inactive" }),
    );
  });

  it("leaves the profile alone after editing another role", async () => {
    await renderWith(LIBRARIAN, DEAN);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Edit Librarian" }));
    await user.click(screen.getByRole("button", { name: "Save Librarian" }));
    await waitFor(() =>
      expect(api.updateInstitutionalRole).toHaveBeenCalledWith(
        "9",
        expect.anything(),
      ),
    );
    await user.click(
      screen.getByRole("switch", { name: "Toggle status for Librarian" }),
    );
    await waitFor(() =>
      expect(api.updateInstitutionalRole).toHaveBeenCalledTimes(2),
    );
    expect(auth.refreshProfile).not.toHaveBeenCalled();
  });
});

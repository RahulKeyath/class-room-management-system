// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";

import {
  PERMISSIONS as P,
  satisfiesGate,
  type PermissionGate,
  type PermissionId,
  type PermissionSet,
} from "@/lib/permissions";
import { customRole, grantsOf } from "@/lib/__tests__/role-grants";
import { Can } from "../can";
import { roleLabel } from "@/lib/role-label";
import { PermissionGuard } from "../route-guard";

// The account under test: a role key for display, and what it grants
const account = vi.hoisted(() => ({
  role: "",
  permissions: new Set<string>() as PermissionSet,
}));

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: { role: account.role },
    permissions: account.permissions,
    can: (gate: PermissionGate | PermissionId) =>
      satisfiesGate(account.permissions, gate),
  }),
}));

function signIn(role: string, permissions: PermissionSet) {
  account.role = role;
  account.permissions = permissions;
}

afterEach(cleanup);

describe("PermissionGuard", () => {
  it("opens a page to a custom role whose grants admit it", () => {
    signIn(
      "academic_dean",
      customRole(P.AcademicsGrades, P.GradebookOversight, P.StudentsView),
    );
    render(
      <PermissionGuard path="/results">
        <p>gradebook</p>
      </PermissionGuard>,
    );
    expect(screen.getByText("gradebook")).toBeTruthy();
  });

  it("turns the same role away from pages its grants do not open, naming no other role", () => {
    signIn(
      "academic_dean",
      customRole(P.AcademicsGrades, P.GradebookOversight, P.StudentsView),
    );
    render(
      <PermissionGuard path="/roles">
        <p>role editor</p>
      </PermissionGuard>,
    );
    expect(screen.queryByText("role editor")).toBeNull();
    expect(screen.getByText("Roles & access control unavailable")).toBeTruthy();
    const notice = screen.getByRole("alert").textContent ?? "";
    expect(notice).toContain("Academic Dean");
    expect(notice).not.toMatch(/administrators|teachers|students and/i);
  });

  it("follows grants, never the role's key", () => {
    // Called "admin" but granting nothing: refused
    signIn("admin", customRole());
    render(
      <PermissionGuard path="/students">
        <p>directory</p>
      </PermissionGuard>,
    );
    expect(screen.queryByText("directory")).toBeNull();
    cleanup();
    // A learner's grants open the learner pages and nothing else
    signIn("student", grantsOf("student"));
    render(
      <>
        <PermissionGuard path="/attendance">
          <p>my attendance</p>
        </PermissionGuard>
        <PermissionGuard path="/staff">
          <p>staff</p>
        </PermissionGuard>
      </>,
    );
    expect(screen.getByText("my attendance")).toBeTruthy();
    expect(screen.queryByText("staff")).toBeNull();
  });
});

describe("Can", () => {
  it("renders an action only for the grants it needs", () => {
    signIn("registrar", customRole(P.StudentsView));
    render(
      <>
        <Can gate={P.StudentsView}>
          <button>View</button>
        </Can>
        <Can gate={P.StudentsEdit} fallback={<span>read-only</span>}>
          <button>Enroll</button>
        </Can>
        <Can gate={{ any: [P.StudentsEdit, P.StudentsGuardians] }}>
          <button>Link guardian</button>
        </Can>
      </>,
    );
    expect(screen.getByRole("button", { name: "View" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Enroll" })).toBeNull();
    expect(screen.getByText("read-only")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Link guardian" })).toBeNull();
  });
});

describe("roleLabel", () => {
  it("names any role key", () => {
    expect(roleLabel("exam_coordinator")).toBe("Exam Coordinator");
    expect(roleLabel("admin")).toBe("Admin");
    expect(roleLabel("")).toBe("");
  });
});

import { fetchAPI } from "./client";

/* ── Role Types (Matching backend Go models) ────────────── */
export interface DbDepartment {
  id: number;
  name: string;
}

export interface DbPermission {
  id: string;
  name: string;
  description: string;
  category: string;
}

/** What the sign-in screen may know of a role: no status, no permissions. */
export interface PublicRole {
  id: number;
  name: string;
  slug: string;
  department: string;
  description: string;
  color: string;
  iconName: string;
  institutionId: number;
}

export interface DbInstitutionalRole extends PublicRole {
  status: "active" | "inactive";
  isSystem: boolean;
  permissions: string[];
  createdAt: string;
  updatedAt: string;
}

/** The institution is always the signed-in one, so it is never sent. */
export interface CreateRolePayload {
  name: string;
  slug: string;
  department?: string;
  description?: string;
  status?: "active" | "inactive";
  color?: string;
  iconName?: string;
  permissions: string[];
}

/** System roles keep their slug and stay active; the server refuses (409) otherwise. */
export type UpdateRolePayload = CreateRolePayload;

export const rolesApi = {
  // Departments of the signed-in institution; changes are administrators' alone
  getDepartments: () => fetchAPI<DbDepartment[]>("/api/v1/departments"),
  createDepartment: (name: string) =>
    fetchAPI<DbDepartment>("/api/v1/departments", {
      method: "POST",
      body: JSON.stringify({ name }),
    }),
  // An in-place rename: the department's roles follow it
  renameDepartment: (oldName: string, newName: string) =>
    fetchAPI<DbDepartment>(
      `/api/v1/departments/${encodeURIComponent(oldName)}`,
      { method: "PUT", body: JSON.stringify({ name: newName }) },
    ),
  // Its roles move to reassignTo when given, and are left without a department otherwise
  deleteDepartment: (name: string, reassignTo?: string) =>
    fetchAPI<void>(
      `/api/v1/departments/${encodeURIComponent(name)}${
        reassignTo ? `?reassign_to=${encodeURIComponent(reassignTo)}` : ""
      }`,
      { method: "DELETE" },
    ),

  // The platform-wide permission catalog
  getPermissions: () => fetchAPI<DbPermission[]>("/api/v1/permissions"),

  // The sign-in screen's role picker (no sign-in needed): active roles only
  getPublicInstitutionalRoles: (institutionId: number) =>
    fetchAPI<PublicRole[]>(
      `/api/v1/institutions/${encodeURIComponent(institutionId)}/public-roles`,
    ),

  // Every role of the signed-in institution, inactive ones included
  getInstitutionalRoles: () =>
    fetchAPI<DbInstitutionalRole[]>("/api/v1/institutional-roles"),
  createInstitutionalRole: (payload: CreateRolePayload) =>
    fetchAPI<DbInstitutionalRole>("/api/v1/institutional-roles", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateInstitutionalRole: (id: number | string, payload: UpdateRolePayload) =>
    fetchAPI<DbInstitutionalRole>(`/api/v1/institutional-roles/${id}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    }),
  deleteInstitutionalRole: (id: number | string) =>
    fetchAPI<void>(`/api/v1/institutional-roles/${id}`, {
      method: "DELETE",
    }),
};

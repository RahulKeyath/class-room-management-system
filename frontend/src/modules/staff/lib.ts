import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  api,
  type EmploymentType,
  type StaffRole,
  type StaffStatus,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  LEARNER_ROLE_SLUGS,
  hasCapability,
  mayAssignRole,
  type PermissionSet,
} from "@/lib/permissions";

export { formatDate, useDebouncedValue } from "@/modules/students/lib";

export const STATUS_LABELS: Record<StaffStatus, string> = {
  active: "Active",
  on_leave: "On Leave",
  resigned: "Resigned",
  retired: "Retired",
};

export const STATUS_BADGE_CLASSES: Record<StaffStatus, string> = {
  active: "bg-success/15 text-success border-success/30",
  on_leave: "bg-warning/15 text-warning-foreground border-warning/40",
  resigned: "bg-muted text-muted-foreground border-border",
  retired: "bg-primary/10 text-primary border-primary/30",
};

export const EMPLOYMENT_LABELS: Record<EmploymentType, string> = {
  full_time: "Full-Time",
  part_time: "Part-Time",
  contract: "Contract",
  visiting: "Visiting",
};

// Whether the API lets the account onboard and edit staff (staff.edit)
export function canManageStaff(perms: PermissionSet) {
  return hasCapability(perms, "manageStaff");
}

// Whether the API lets the account manage the course catalog and teaching
// assignments (academics.courses)
export function canAssignCourses(perms: PermissionSet) {
  return hasCapability(perms, "manageCourses");
}

/** A role a staff member may be given, as the role picker lists it. */
export interface RoleOption {
  slug: StaffRole;
  name: string;
  description: string;
  /** Whether the signed-in account may hand it out (or take it away) */
  assignable: boolean;
}

/**
 * The institution's roles a staff member could hold: every active role but
 * the learner ones, each marked with whether the signed-in account may hand it
 * out. A role administering access (system.*) takes system.roles to assign,
 * as the API checks (rbac.MayAssign).
 */
export function useRoleOptions(enabled = true) {
  const { user, permissions } = useAuth();
  const roles = useQuery({
    queryKey: ["institutional-roles", user.institution_id],
    queryFn: api.getInstitutionalRoles,
    enabled,
    staleTime: 60_000,
  });
  const options = useMemo<RoleOption[]>(
    () =>
      (roles.data ?? [])
        .filter(
          (r) => r.status === "active" && !LEARNER_ROLE_SLUGS.includes(r.slug),
        )
        .map((r) => ({
          slug: r.slug,
          name: r.name,
          description: r.description,
          assignable: mayAssignRole(permissions, r.permissions, r.slug),
        })),
    [roles.data, permissions],
  );
  return { options, isLoading: roles.isLoading, isError: roles.isError };
}

// "Class Teacher: G1-A • 3 Subjects", or whichever part applies
export function workloadLabel(homerooms: string[], courses: number) {
  const parts: string[] = [];
  if (homerooms.length > 0)
    parts.push(`Class Teacher: ${homerooms.join(", ")}`);
  if (courses > 0) parts.push(`${courses} Subject${courses === 1 ? "" : "s"}`);
  return parts.length > 0 ? parts.join(" • ") : null;
}

// Departments are shared by every institution
export function useDepartments() {
  const { data } = useQuery({
    queryKey: ["departments"],
    queryFn: api.getDepartments,
  });
  return data ?? [];
}

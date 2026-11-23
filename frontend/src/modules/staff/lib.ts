import { useQuery } from "@tanstack/react-query";

import {
  api,
  type EmploymentType,
  type StaffRole,
  type StaffStatus,
} from "@/lib/api";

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

export const ROLE_LABELS: Record<StaffRole, string> = {
  teacher: "Teacher",
  staff: "Staff",
};

// Roles the API lets view, onboard and edit staff
export function canManageStaff(role: string) {
  return role === "admin" || role === "staff";
}

// Roles the API lets manage the course catalog and teaching assignments
export function canAssignCourses(role: string) {
  return role === "admin";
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

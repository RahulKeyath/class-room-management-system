import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  api,
  type EnrollmentStatus,
  type Gender,
  type GuardianRelationship,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability, type PermissionSet } from "@/lib/permissions";

export const STATUS_LABELS: Record<EnrollmentStatus, string> = {
  active: "Active",
  inactive: "Inactive",
  graduated: "Graduated",
  transferred: "Transferred",
};

export const STATUS_BADGE_CLASSES: Record<EnrollmentStatus, string> = {
  active: "bg-success/15 text-success border-success/30",
  inactive: "bg-muted text-muted-foreground border-border",
  graduated: "bg-primary/10 text-primary border-primary/30",
  transferred: "bg-warning/15 text-warning-foreground border-warning/40",
};

export const GENDER_LABELS: Record<Gender, string> = {
  male: "Male",
  female: "Female",
  other: "Other",
  unspecified: "Prefer not to say",
};

export const RELATIONSHIP_LABELS: Record<GuardianRelationship, string> = {
  father: "Father",
  mother: "Mother",
  guardian: "Guardian",
  grandparent: "Grandparent",
  sibling: "Sibling",
  other: "Other",
};

export const BLOOD_GROUPS = ["A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"];

// Whether the API lets the account enrol and edit students (students.edit)
export function canManageStudents(perms: PermissionSet) {
  return hasCapability(perms, "manageStudents");
}

// Calendar dates must not shift with the viewer's timezone
export function formatDate(date: string) {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

export function ageFrom(date: string) {
  const dob = new Date(`${date}T00:00:00Z`);
  const now = new Date();
  let age = now.getUTCFullYear() - dob.getUTCFullYear();
  const beforeBirthday =
    now.getUTCMonth() < dob.getUTCMonth() ||
    (now.getUTCMonth() === dob.getUTCMonth() &&
      now.getUTCDate() < dob.getUTCDate());
  if (beforeBirthday) age -= 1;
  return age;
}

// "Grade 10 • Section A", or whichever part is known
export function placementLabel(
  gradeName: string | null,
  sectionName: string | null,
) {
  if (!gradeName) return null;
  return sectionName ? `${gradeName} • Section ${sectionName}` : gradeName;
}

export function useDebouncedValue<T>(value: T, delay = 300) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

// Grades and the current term's sections, shared by the filters and the forms
export function useAcademicOptions() {
  const { user } = useAuth();
  const institution = user.institution_id;

  const grades = useQuery({
    queryKey: ["academics", "grades", institution],
    queryFn: api.getGrades,
  });
  const terms = useQuery({
    queryKey: ["academics", "terms", institution],
    queryFn: api.getAcademicTerms,
  });
  const currentTerm = terms.data?.find((t) => t.is_current) ?? null;
  const sections = useQuery({
    queryKey: ["academics", "sections", institution, currentTerm?.id],
    queryFn: () => api.getSections(currentTerm?.id),
    enabled: Boolean(currentTerm),
  });

  return {
    grades: grades.data ?? [],
    currentTerm,
    sections: sections.data ?? [],
  };
}

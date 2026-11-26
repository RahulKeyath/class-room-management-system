import { useCallback, useEffect } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";

import { useAuth } from "@/lib/auth-context";

export type StudentSearch = { student_id?: number };

/**
 * Reads ?student_id= for the routes that show one student's results. Without
 * one the key is left out altogether: retainSearchParams carries the current
 * student over only to a destination that has no student_id key of its own.
 */
export function validateStudentSearch(
  search: Record<string, unknown>,
): StudentSearch {
  const id = Number(search.student_id);
  return Number.isInteger(id) && id > 0 ? { student_id: id } : {};
}

// The last student chosen in this tab, for when the URL names none (arriving
// from a page that does not carry the parameter). Storage may be unavailable.
const storageKey = (userId: string) => `gradebook.student.${userId}`;

function remembered(userId: string) {
  try {
    const id = Number(sessionStorage.getItem(storageKey(userId)));
    return Number.isInteger(id) && id > 0 ? id : undefined;
  } catch {
    return undefined;
  }
}

function remember(userId: string, id: number | undefined) {
  try {
    if (id === undefined) sessionStorage.removeItem(storageKey(userId));
    else sessionStorage.setItem(storageKey(userId), String(id));
  } catch {
    // Only a convenience
  }
}

/**
 * The student whose results are shown (a parent's child, or the student
 * faculty picked), kept in the URL so it carries between /results and
 * /performance, which retain the parameter, and survives a reload. Arriving
 * without one, the last student chosen in this tab is shown, except to
 * administrators and staff, who arrive at the school-wide overview instead.
 */
export function useStudentParam() {
  const { user } = useAuth();
  const { student_id } = useSearch({ strict: false }) as StudentSearch;
  const navigate = useNavigate();
  // One arriving in the URL is remembered too, as if chosen
  useEffect(() => {
    if (student_id !== undefined) remember(user.id, student_id);
  }, [student_id, user.id]);
  const setStudentId = useCallback(
    (id: number | undefined) => {
      remember(user.id, id);
      return navigate({
        to: ".",
        search: (prev: StudentSearch) => ({ ...prev, student_id: id }),
        replace: true,
      });
    },
    [navigate, user.id],
  );
  const seesSchool = user.role === "admin" || user.role === "staff";
  return [
    student_id ?? (seesSchool ? undefined : remembered(user.id)),
    setStudentId,
  ] as const;
}

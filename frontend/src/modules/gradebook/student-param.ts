import { useCallback, useEffect } from "react";
import { useNavigate, useSearch } from "@tanstack/react-router";

import { useViewChoice } from "@/hooks/use-view-choice";
import { useAuth } from "@/lib/auth-context";

/**
 * The learner a page shows, in its URL. Two choices are kept apart because
 * one account may make both: `ward_id` is a guardian's chosen child,
 * `student_id` the student faculty looked up, and `scope=self` opens the
 * account's own (or its ward's) view on a page that also has a faculty one.
 */
export type StudentSearch = {
  student_id?: number;
  ward_id?: number;
  scope?: "self";
};

function parsePositiveInt(v: unknown): number | undefined {
  const id = Number(v);
  return Number.isInteger(id) && id > 0 ? id : undefined;
}

/**
 * Reads ?student_id=, ?ward_id= and ?scope=. A key without a valid value is
 * left out altogether: retainSearchParams carries the current one over only
 * to a destination that has no such key of its own.
 */
export function validateStudentSearch(
  search: Record<string, unknown>,
): StudentSearch {
  const student_id = parsePositiveInt(search.student_id);
  const ward_id = parsePositiveInt(search.ward_id);
  const scope = search.scope === "self" ? "self" : undefined;
  return {
    ...(student_id !== undefined ? { student_id } : {}),
    ...(ward_id !== undefined ? { ward_id } : {}),
    ...(scope !== undefined ? { scope } : {}),
  };
}

/**
 * For the pages whose only learner is a ward (the dashboard, /attendance,
 * /syllabus, /timetable): an older link's ?student_id= reads as the ward, and
 * is masked, so it is never carried on to /results or /performance, where
 * student_id is a faculty look-up.
 */
export function validateWardSearch(
  search: Record<string, unknown>,
): StudentSearch {
  const { student_id, ward_id, scope } = validateStudentSearch(search);
  const ward = ward_id ?? student_id;
  return {
    ...(ward !== undefined ? { ward_id: ward } : {}),
    ...(scope !== undefined ? { scope } : {}),
    // The router keeps a raw key it is not given a value for
    ...("student_id" in search ? { student_id: undefined } : {}),
  };
}

// The router passes raw keys on alongside validated ones, so each is read
// again rather than trusted
function readSearch(search: Record<string, unknown>) {
  return {
    student_id: parsePositiveInt(search.student_id),
    ward_id: parsePositiveInt(search.ward_id),
    scope: search.scope === "self" ? ("self" as const) : undefined,
  };
}

// The last choice made in this tab, for when the URL names none (arriving
// from a page that does not carry the parameter). Wards and faculty look-ups
// are kept apart, and each under the institution and account, so one never
// stands in for the other. Storage may be unavailable.
type Remembered = "ward" | "faculty";

function useStorageKey(kind: Remembered): string | undefined {
  const { user } = useAuth();
  // Signed out (or not yet loaded): nothing to remember it for
  if (!user.id) return undefined;
  const tenant = user.institution_id ?? "none";
  return kind === "ward"
    ? `gradebook.ward.${tenant}.${user.id}`
    : `gradebook.faculty.student.${tenant}.${user.id}`;
}

function remembered(key: string | undefined) {
  if (!key) return undefined;
  try {
    return parsePositiveInt(sessionStorage.getItem(key));
  } catch {
    return undefined;
  }
}

function remember(key: string | undefined, id: number | undefined) {
  if (!key) return;
  try {
    if (id === undefined) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, String(id));
  } catch {
    // Only a convenience
  }
}

/**
 * A guardian's chosen ward, kept in ?ward_id= so it carries between the
 * pages that show a ward and survives a reload. Arriving without one, the
 * last ward chosen in this tab is shown. The server ignores it for a
 * student, who always sees their own.
 *
 * With `allowLegacyStudentParam`, for a page where ?student_id= can only be
 * an older link's ward (a learner with no faculty view), it is read as one,
 * and gives way to ?ward_id= once another ward is chosen.
 */
export function useWardParam(options?: { allowLegacyStudentParam?: boolean }) {
  const legacy = options?.allowLegacyStudentParam ?? false;
  const key = useStorageKey("ward");
  const search = readSearch(useSearch({ strict: false }));
  const fromUrl = search.ward_id ?? (legacy ? search.student_id : undefined);
  const navigate = useNavigate();
  // One arriving in the URL is remembered too, as if chosen
  useEffect(() => {
    if (fromUrl !== undefined) remember(key, fromUrl);
  }, [fromUrl, key]);
  const setWardId = useCallback(
    (id: number | undefined) => {
      remember(key, id);
      return navigate({
        to: ".",
        // Set, never deleted, even when cleared: a key left out would be
        // carried back from the current URL by retainSearchParams
        search: (prev: StudentSearch) => ({
          ...prev,
          ward_id: id,
          ...(legacy ? { student_id: undefined } : {}),
        }),
        replace: true,
      });
    },
    [navigate, key, legacy],
  );
  return [fromUrl ?? remembered(key), setWardId] as const;
}

/**
 * The student faculty looked up, kept in ?student_id= so it carries between
 * /results and /performance and survives a reload. Arriving without one, the
 * last student looked up in this tab is shown, except to an account with
 * gradebook oversight, which arrives at the school-wide overview instead.
 * Never a ward: see useWardParam.
 */
export function useStudentParam() {
  const { can } = useAuth();
  const key = useStorageKey("faculty");
  const { student_id } = readSearch(useSearch({ strict: false }));
  const navigate = useNavigate();
  useEffect(() => {
    if (student_id !== undefined) remember(key, student_id);
  }, [student_id, key]);
  const setStudentId = useCallback(
    (id: number | undefined) => {
      remember(key, id);
      return navigate({
        to: ".",
        search: (prev: StudentSearch) => ({ ...prev, student_id: id }),
        replace: true,
      });
    },
    [navigate, key],
  );
  const seesSchool = can("gradebook.oversight");
  return [
    student_id ?? (seesSchool ? undefined : remembered(key)),
    setStudentId,
  ] as const;
}

/**
 * Whether the page opens on the account's own (or its ward's) view, kept in
 * ?scope=self so a reload, or a link from the learner dashboard, lands there.
 * Each page keeps its own: no route carries it on.
 */
export function useScopeParam() {
  const { scope } = readSearch(useSearch({ strict: false }));
  const navigate = useNavigate();
  const setScope = useCallback(
    (next: "self" | undefined) => {
      if (next === scope) return Promise.resolve();
      return navigate({
        to: ".",
        search: (prev: StudentSearch) => {
          const updated = { ...prev };
          if (next === "self") updated.scope = "self";
          else delete updated.scope;
          return updated;
        },
        replace: true,
      });
    },
    [navigate, scope],
  );
  return [scope, setScope] as const;
}

/**
 * useViewChoice for a page whose own (or ward's) view, `selfView`, sits
 * beside faculty ones: ?scope=self decides whether it is shown, and the
 * choice among the others is kept as useViewChoice keeps it. An account
 * whose only view is its own sees it without the parameter.
 */
export function useScopedViewChoice<K extends string>(
  available: readonly K[],
  selfView: K,
) {
  const [scope, setScope] = useScopeParam();
  const hasSelf = available.includes(selfView);
  const [other, setOther] = useViewChoice(
    available.filter((v) => v !== selfView),
  );
  const active: K | undefined =
    hasSelf && (scope === "self" || other === undefined) ? selfView : other;
  const choose = useCallback(
    (next: K) => {
      if (next !== selfView) setOther(next);
      void setScope(next === selfView ? "self" : undefined);
    },
    [selfView, setOther, setScope],
  );
  return [active, choose] as const;
}

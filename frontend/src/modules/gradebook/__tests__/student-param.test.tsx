// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook } from "@testing-library/react";

import {
  useScopeParam,
  useStudentParam,
  useWardParam,
  validateStudentSearch,
  validateWardSearch,
} from "../student-param";

type Search = Record<string, unknown>;

const state = vi.hoisted(() => ({
  search: {} as Record<string, unknown>,
  user: { id: "7", institution_id: 1 as number | undefined },
  oversight: false,
}));

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: state.user,
    can: (p: string) => p === "gradebook.oversight" && state.oversight,
  }),
}));

// Navigating to "." applies the update to the search the hooks read; a
// rerender then reads it, as the router's would
vi.mock("@tanstack/react-router", () => ({
  useSearch: () => state.search,
  useNavigate:
    () =>
    ({ search }: { search: (prev: Search) => Search }) => {
      state.search = search(state.search);
      return Promise.resolve();
    },
}));

function setUp(search: Search = {}) {
  state.search = search;
  state.user = { id: "7", institution_id: 1 };
  state.oversight = false;
}

afterEach(() => {
  cleanup();
  sessionStorage.clear();
});

describe("validateStudentSearch", () => {
  it("keeps positive whole ids and scope=self, and leaves out the rest", () => {
    expect(
      validateStudentSearch({ student_id: "12", ward_id: 5, scope: "self" }),
    ).toEqual({ student_id: 12, ward_id: 5, scope: "self" });
    expect(
      validateStudentSearch({ student_id: "abc", ward_id: -1, scope: "all" }),
    ).toEqual({});
    expect(validateStudentSearch({ ward_id: 1.5 })).toEqual({});
  });
});

describe("validateWardSearch", () => {
  it("reads an older link's student_id as the ward, and masks it", () => {
    const search = validateWardSearch({ student_id: "12" });
    expect(search).toEqual({ ward_id: 12, student_id: undefined });
    // Masked by a key of its own, so the router drops the raw value
    expect("student_id" in search).toBe(true);
  });

  it("prefers ward_id to an older student_id", () => {
    expect(validateWardSearch({ student_id: 12, ward_id: 5 })).toMatchObject({
      ward_id: 5,
    });
  });

  it("leaves out keys the URL does not have", () => {
    expect(validateWardSearch({ scope: "self" })).toEqual({ scope: "self" });
    expect(validateWardSearch({})).toEqual({});
  });
});

describe("useWardParam", () => {
  it("falls back to the ward remembered for this institution and account", () => {
    setUp();
    sessionStorage.setItem("gradebook.ward.1.7", "55");
    // Another institution's, or a faculty look-up, never stands in
    sessionStorage.setItem("gradebook.ward.2.7", "66");
    sessionStorage.setItem("gradebook.faculty.student.1.7", "99");
    const { result } = renderHook(() => useWardParam());
    expect(result.current[0]).toBe(55);
  });

  it("ignores student_id unless told it can only be a ward", () => {
    setUp({ student_id: 99 });
    expect(renderHook(() => useWardParam()).result.current[0]).toBeUndefined();
    expect(
      renderHook(() => useWardParam({ allowLegacyStudentParam: true })).result
        .current[0],
    ).toBe(99);
  });

  it("keeps a chosen ward in ward_id, leaving the faculty look-up alone", async () => {
    setUp({ student_id: 99, scope: "self" });
    const { result, rerender } = renderHook(() => useWardParam());
    await act(() => result.current[1](55));
    rerender();
    expect(result.current[0]).toBe(55);
    expect(state.search).toEqual({
      student_id: 99,
      ward_id: 55,
      scope: "self",
    });
    expect(sessionStorage.getItem("gradebook.ward.1.7")).toBe("55");
    expect(sessionStorage.getItem("gradebook.faculty.student.1.7")).toBeNull();
  });

  it("clears a ward by setting the key, which retainSearchParams honours", async () => {
    setUp({ ward_id: 55 });
    const { result } = renderHook(() => useWardParam());
    await act(() => result.current[1](undefined));
    expect("ward_id" in state.search).toBe(true);
    expect(state.search.ward_id).toBeUndefined();
    expect(sessionStorage.getItem("gradebook.ward.1.7")).toBeNull();
  });

  it("lets ward_id replace an older link's student_id", async () => {
    setUp({ student_id: 12 });
    const { result } = renderHook(() =>
      useWardParam({ allowLegacyStudentParam: true }),
    );
    await act(() => result.current[1](55));
    expect(state.search).toEqual({ student_id: undefined, ward_id: 55 });
  });

  it("remembers nothing for a signed-out account", () => {
    setUp({ ward_id: 55 });
    state.user = { id: "", institution_id: undefined };
    renderHook(() => useWardParam());
    expect(sessionStorage.length).toBe(0);
  });
});

describe("useStudentParam", () => {
  it("never reads a ward", () => {
    setUp({ ward_id: 55 });
    sessionStorage.setItem("gradebook.ward.1.7", "55");
    expect(
      renderHook(() => useStudentParam()).result.current[0],
    ).toBeUndefined();
  });

  it("falls back to the last look-up, except for gradebook oversight", () => {
    setUp();
    sessionStorage.setItem("gradebook.faculty.student.1.7", "99");
    expect(renderHook(() => useStudentParam()).result.current[0]).toBe(99);
    state.oversight = true;
    expect(
      renderHook(() => useStudentParam()).result.current[0],
    ).toBeUndefined();
  });

  it("keeps a look-up in student_id, leaving the ward alone", async () => {
    setUp({ ward_id: 55 });
    const { result } = renderHook(() => useStudentParam());
    await act(() => result.current[1](99));
    expect(state.search).toEqual({ ward_id: 55, student_id: 99 });
    expect(sessionStorage.getItem("gradebook.faculty.student.1.7")).toBe("99");
    expect(sessionStorage.getItem("gradebook.ward.1.7")).toBeNull();
  });
});

describe("useScopeParam", () => {
  it("sets and removes scope=self, leaving the rest", async () => {
    setUp({ ward_id: 55 });
    const { result, rerender } = renderHook(() => useScopeParam());
    expect(result.current[0]).toBeUndefined();
    await act(() => result.current[1]("self"));
    rerender();
    expect(state.search).toEqual({ ward_id: 55, scope: "self" });
    expect(result.current[0]).toBe("self");
    await act(() => result.current[1](undefined));
    expect(state.search).toEqual({ ward_id: 55 });
  });

  it("reads only scope=self", () => {
    setUp({ scope: "everyone" });
    expect(renderHook(() => useScopeParam()).result.current[0]).toBeUndefined();
  });
});

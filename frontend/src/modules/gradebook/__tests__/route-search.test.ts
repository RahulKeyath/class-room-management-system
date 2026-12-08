import { describe, expect, it } from "vitest";
import { QueryClient } from "@tanstack/react-query";
import { createMemoryHistory, createRouter } from "@tanstack/react-router";

import { routeTree } from "@/routeTree.gen";

// The real route tree's search validation and retention: a guardian's ward
// and a faculty look-up travel between pages apart, and ?scope=self stays
// with the page it was set on.

function at(href: string) {
  return createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: [href] }),
    context: { queryClient: new QueryClient() },
  });
}

// Where a link to `to` (with `search`, if any) leads from `from`
function link(
  from: string,
  to: string,
  search?:
    | Record<string, unknown>
    | ((prev: Record<string, unknown>) => Record<string, unknown>),
) {
  const router = at(from);
  // A loose link, as the app's typed ones resolve to
  return router.buildLocation({ to, search } as never).href;
}

describe("ward and faculty look-up in the URL", () => {
  it("carries the ward between the pages that show one", () => {
    expect(link("/attendance?ward_id=55", "/syllabus")).toBe(
      "/syllabus?ward_id=55",
    );
    expect(link("/syllabus?ward_id=55", "/timetable")).toBe(
      "/timetable?ward_id=55",
    );
    expect(link("/timetable?ward_id=55", "/results")).toBe(
      "/results?ward_id=55",
    );
  });

  it("carries the faculty look-up and the ward between /results and /performance, apart", () => {
    expect(link("/results?student_id=99&ward_id=55", "/performance")).toBe(
      "/performance?student_id=99&ward_id=55",
    );
  });

  it("never carries a faculty look-up to a page that shows only a ward", () => {
    expect(link("/results?student_id=99&ward_id=55", "/attendance")).toBe(
      "/attendance?ward_id=55",
    );
  });

  it("reads an older link's student_id as the ward, never as a faculty look-up", () => {
    expect(link("/attendance?student_id=12", "/results")).toBe(
      "/results?ward_id=12",
    );
    expect(link("/?student_id=12", "/performance")).toBe(
      "/performance?ward_id=12",
    );
  });

  it("keeps ?scope=self with its page", () => {
    expect(link("/results?scope=self&ward_id=55", "/performance")).toBe(
      "/performance?ward_id=55",
    );
    // Unless the link asks for it, as the learner dashboard's do
    expect(link("/?ward_id=55", "/results", { scope: "self" })).toBe(
      "/results?scope=self&ward_id=55",
    );
  });

  it("clears a ward, which retainSearchParams would otherwise carry back", () => {
    expect(
      link("/attendance?ward_id=55", ".", (prev) => ({
        ...prev,
        ward_id: undefined,
      })),
    ).toBe("/attendance");
    expect(
      link("/results?student_id=99&ward_id=55", ".", (prev) => ({
        ...prev,
        student_id: undefined,
      })),
    ).toBe("/results?ward_id=55");
  });
});

import { describe, expect, it } from "vitest";

import {
  ROUTE_ACCESS,
  featuresFor,
  searchFeatures,
  type Feature,
  type FeaturePath,
} from "../feature-catalog";
import { STANDARD_ROLES, type StandardRole } from "../lib";

const everything = (role: string): Feature[] => {
  const f = featuresFor(role);
  return [...f.modules, ...f.workflows];
};

describe("ROUTE_ACCESS", () => {
  it("is the portal's access policy, page by page", () => {
    // A change here changes who reaches a page; it must be deliberate
    expect(ROUTE_ACCESS).toEqual({
      "/students": ["admin", "staff", "teacher"],
      "/staff": ["admin", "staff"],
      "/attendance": ["admin", "staff", "teacher", "student", "parent"],
      "/roles": ["admin"],
      "/academics": ["admin", "staff"],
      "/timetable": ["admin", "staff", "teacher", "student", "parent"],
      "/results": ["admin", "staff", "teacher", "student", "parent"],
      "/performance": ["admin", "staff", "teacher", "student", "parent"],
      "/syllabus": ["admin", "staff", "teacher", "student", "parent"],
    });
  });
});

describe("featuresFor", () => {
  it.each(STANDARD_ROLES)(
    "offers %s only pages its route admits",
    (role: StandardRole) => {
      const features = everything(role);
      expect(features.length).toBeGreaterThan(0);
      for (const f of features) expect(ROUTE_ACCESS[f.to]).toContain(role);
      // Every page the role may reach has a tile
      const tiles = new Set(featuresFor(role).modules.map((f) => f.to));
      for (const [path, roles] of Object.entries(ROUTE_ACCESS))
        expect(tiles.has(path as FeaturePath)).toBe(roles.includes(role));
    },
  );

  it.each([
    ["/roles", ["admin"]],
    ["/staff", ["admin", "staff"]],
    ["/academics", ["admin", "staff"]],
    ["/students", ["admin", "staff", "teacher"]],
    ["/syllabus", ["admin", "staff", "teacher", "student", "parent"]],
  ] as const)("never offers %s beyond %j", (path, allowed) => {
    for (const role of STANDARD_ROLES) {
      const offered = everything(role).some((f) => f.to === path);
      expect(offered, `${role} offered ${path}`).toBe(
        (allowed as readonly string[]).includes(role),
      );
    }
  });

  it.each(["librarian", "", "Admin", "ADMIN", "teacher ", "superuser"])(
    "gives the custom role %j nothing",
    (role) => {
      expect(featuresFor(role)).toEqual({ modules: [], workflows: [] });
    },
  );

  it.each([
    ["admin", "Curriculum & Syllabus"],
    ["staff", "Curriculum & Syllabus"],
    ["teacher", "Syllabus"],
    ["student", "My Syllabus"],
    ["parent", "Ward Syllabus"],
  ] as const)("gives %s the syllabus tile %j", (role, title) => {
    const tile = featuresFor(role).modules.find((f) => f.to === "/syllabus");
    expect(tile?.title).toBe(title);
    // Its search task comes along
    expect(featuresFor(role).workflows.some((f) => f.to === "/syllabus")).toBe(
      true,
    );
  });

  it.each(["librarian", "registrar", "Parent"])(
    "never offers /syllabus to the custom role %j",
    (role) => {
      const f = featuresFor(role);
      expect(
        [...f.modules, ...f.workflows].some((x) => x.to === "/syllabus"),
      ).toBe(false);
    },
  );

  it("names pages for the role: a teacher's students are their own", () => {
    const tile = (role: string) =>
      featuresFor(role).modules.find((f) => f.to === "/students")?.title;
    expect(tile("teacher")).toBe("My Students");
    expect(tile("admin")).toBe("Students");
  });
});

describe("searchFeatures", () => {
  const admin = everything("admin");
  const titles = (q: string, features = admin) =>
    searchFeatures(features, q).map((f) => f.title);

  it("finds nothing for an empty or blank query", () => {
    expect(searchFeatures(admin, "")).toEqual([]);
    expect(searchFeatures(admin, "   ")).toEqual([]);
    expect(searchFeatures(admin, "—")).toEqual([]);
  });

  it("puts a title starting with the query first, the page before its tasks", () => {
    const results = searchFeatures(admin, "attendance");
    expect(results[0]).toMatchObject({ title: "Attendance", kind: "module" });
    expect(results.slice(1).every((f) => f.to === "/attendance")).toBe(true);
  });

  it("ranks a title match above a keyword or description match", () => {
    // "Timetable" has it in its title; others only mention schedules
    expect(titles("timetable")[0]).toBe("Timetable");
  });

  it("needs every word of the query to match somewhere", () => {
    expect(titles("attendance syllabus")).toEqual([]);
    expect(titles("roles permissions")).toContain("Roles & Permissions");
  });

  it("ignores case, diacritics and punctuation", () => {
    expect(titles("ATTENDANCE")[0]).toBe("Attendance");
    expect(titles("Atténdânce")[0]).toBe("Attendance");
    expect(titles("  attendance!! ")[0]).toBe("Attendance");
    expect(titles("time-table")).toContain("Timetable");
    // "&" reads as "and"
    expect(titles("roles & permissions")[0]).toBe("Roles & Permissions");
    expect(titles("roles and permissions")[0]).toBe("Roles & Permissions");
  });

  it("only searches what the role was offered", () => {
    expect(titles("roles", everything("teacher"))).not.toContain(
      "Roles & Permissions",
    );
    expect(searchFeatures(everything("librarian"), "attendance")).toEqual([]);
  });
});

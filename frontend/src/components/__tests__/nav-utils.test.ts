import { describe, expect, it } from "vitest";

import { isNavItemActive } from "@/components/nav-utils";

describe("isNavItemActive", () => {
  it.each([
    // A page is active on itself and on the pages beneath it...
    ["/staff", "/staff", true],
    ["/staff", "/staff/123", true],
    ["/staff", "/staff/123/edit", true],
    ["/staff-attendance", "/staff-attendance", true],
    // ...never on a page whose name merely starts the same
    ["/staff", "/staff-attendance", false],
    ["/staff", "/staffroom", false],
    ["/staff-attendance", "/staff", false],
    ["/attendance", "/staff-attendance", false],
    // The dashboard is active on itself alone
    ["/", "/", true],
    ["/", "/staff-attendance", false],
    ["/", "/staff", false],
    // A trailing slash is the same page
    ["/staff", "/staff/", true],
    ["/staff-attendance", "/staff-attendance/", true],
    ["/staff", "/staff-attendance/", false],
  ])("isNavItemActive(%j, %j) is %j", (url, path, want) => {
    expect(isNavItemActive(url, path)).toBe(want);
  });
});

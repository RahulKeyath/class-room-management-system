import { describe, expect, it } from "vitest";

import { NO_PERMISSIONS, PERMISSIONS as P } from "@/lib/permissions";
import { customRole, grantsOf } from "@/lib/__tests__/role-grants";
import {
  classPercentile,
  expectedSections,
  learnerAverage,
  localIsoDate,
  mean,
  ordinal,
} from "../lib";

const card = (
  class_rank: number,
  total_cohort: number,
  rank_withheld = false,
) => ({
  class_rank,
  total_cohort,
  rank_withheld,
});

describe("classPercentile", () => {
  it("puts a cohort of one at the top", () => {
    expect(classPercentile(card(1, 1))).toBe(100);
  });

  it("spreads ranks from the top (100) to the bottom (0)", () => {
    expect(classPercentile(card(1, 30))).toBe(100);
    expect(classPercentile(card(30, 30))).toBe(0);
    expect(classPercentile(card(2, 3))).toBe(50);
    expect(classPercentile(card(15, 30))).toBe(52);
  });

  it("has no percentile without a real rank", () => {
    expect(classPercentile(undefined)).toBeNull();
    expect(classPercentile(card(3, 30, true))).toBeNull(); // withheld
    expect(classPercentile(card(0, 30))).toBeNull(); // unranked
    expect(classPercentile(card(1, 0))).toBeNull(); // empty cohort
    expect(classPercentile(card(31, 30))).toBeNull(); // past the cohort
  });
});

describe("ordinal", () => {
  it.each([
    [1, "1st"],
    [2, "2nd"],
    [3, "3rd"],
    [4, "4th"],
    [11, "11th"],
    [12, "12th"],
    [13, "13th"],
    [21, "21st"],
    [22, "22nd"],
    [23, "23rd"],
    [100, "100th"],
    [101, "101st"],
    [111, "111th"],
  ])("%i is %s", (n, want) => {
    expect(ordinal(n)).toBe(want);
  });
});

describe("localIsoDate", () => {
  it("is the local calendar day, zero-padded", () => {
    expect(localIsoDate(new Date(2026, 0, 5))).toBe("2026-01-05");
    expect(localIsoDate(new Date(2026, 10, 27))).toBe("2026-11-27");
  });

  it("does not drift to the UTC day late at night", () => {
    // 23:30 local is still the same local day whatever the time zone
    expect(localIsoDate(new Date(2026, 11, 31, 23, 30))).toBe("2026-12-31");
    expect(localIsoDate(new Date(2027, 0, 1, 0, 15))).toBe("2027-01-01");
  });
});

describe("mean", () => {
  it("rounds to one decimal", () => {
    expect(mean([70, 80, 85])).toBe(78.3);
    expect(mean([0, 0])).toBe(0);
  });

  it("is null for no values", () => {
    expect(mean([])).toBeNull();
  });
});

describe("learnerAverage", () => {
  const perf = (overall_average: number, subjects: number) => ({
    overall_average,
    subject_insights: Array.from({ length: subjects }, () => ({})),
  });
  const report = (percentage: number, graded_subject_count: number) => ({
    percentage,
    graded_subject_count,
  });

  it("shows a real 0% (unexcused absences score zero)", () => {
    expect(learnerAverage(perf(0, 2), report(0, 2))).toBe("0%");
    // The report card alone, when the analytics did not load
    expect(learnerAverage(undefined, report(0, 1))).toBe("0%");
  });

  it("shows nothing before any graded result", () => {
    expect(learnerAverage(perf(0, 0), report(0, 0))).toBe("—");
    expect(learnerAverage(undefined, undefined)).toBe("—");
    expect(learnerAverage(perf(0, 0), undefined)).toBe("—");
  });

  it("prefers the analytics' average, else the report card's", () => {
    expect(learnerAverage(perf(78.5, 3), report(77, 3))).toBe("78.5%");
    expect(learnerAverage(perf(0, 0), report(64.2, 2))).toBe("64.2%");
  });
});

describe("expectedSections", () => {
  it("brings the parts of the dashboard each role's grants open", () => {
    expect(expectedSections(grantsOf("admin"))).toEqual({
      school: true,
      // An overseer's own teaching waits on the server, which knows if they teach
      teacher: false,
      learner: false,
    });
    expect(expectedSections(grantsOf("staff"))).toEqual({
      school: true,
      teacher: false,
      learner: false,
    });
    // students.view brings the school's student figures to teachers too
    expect(expectedSections(grantsOf("teacher"))).toEqual({
      school: true,
      teacher: true,
      learner: false,
    });
    for (const learner of [grantsOf("student"), grantsOf("parent")])
      expect(expectedSections(learner)).toEqual({
        school: false,
        teacher: false,
        learner: true,
      });
  });

  it("works for any role, by its grants alone", () => {
    expect(expectedSections(customRole(P.AttendanceMark))).toEqual({
      school: false,
      teacher: true,
      learner: false,
    });
    expect(expectedSections(customRole(P.GradebookOversight))).toEqual({
      school: true,
      teacher: false,
      learner: false,
    });
    expect(expectedSections(NO_PERMISSIONS)).toEqual({
      school: false,
      teacher: false,
      learner: false,
    });
  });
});

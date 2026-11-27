import { describe, expect, it } from "vitest";

import type { SyllabusProgress, TopicProgress, UnitProgress } from "@/lib/api";
import {
  chapterStatus,
  filterCounts,
  filterUnits,
  formatDay,
  hasBlueprint,
  isOverdue,
  moveItem,
  progressLabel,
  syllabusKeys,
  todayISO,
} from "../lib";

const progress = (
  total: number,
  done: number,
  periods = total,
  donePeriods = done,
): SyllabusProgress => ({
  total_topics: total,
  completed_topics: done,
  total_periods: periods,
  completed_periods: donePeriods,
  completion_percentage: periods
    ? Math.round((donePeriods * 1000) / periods) / 10
    : 0,
});

const topic = (
  id: number,
  done: boolean,
  target: string | null = null,
): TopicProgress => ({
  id,
  unit_id: 1,
  title: `Topic ${id}`,
  description: "",
  sort_order: id,
  estimated_periods: 1,
  target_date: target,
  is_completed: done,
  completed_at: done ? "2026-11-02T09:00:00Z" : null,
  completed_by_name: done ? "J. Carter" : null,
  remarks: "",
  updated_at: null,
});

const unit = (id: number, topics: TopicProgress[]): UnitProgress => ({
  id,
  title: `Chapter ${id}`,
  description: "",
  sort_order: id,
  progress: progress(
    topics.length,
    topics.filter((t) => t.is_completed).length,
  ),
  topics,
});

const units = [
  unit(1, [topic(1, true), topic(2, true)]),
  unit(2, [topic(3, true), topic(4, false), topic(5, false)]),
  unit(3, [topic(6, false)]),
  unit(4, []),
];

describe("filterUnits", () => {
  it("keeps every chapter, empty ones included, when unfiltered", () => {
    expect(filterUnits(units, "all")).toBe(units);
  });

  it("keeps only covered topics, dropping chapters left empty", () => {
    const shown = filterUnits(units, "completed");
    expect(shown.map((u) => u.id)).toEqual([1, 2]);
    expect(shown[1].topics.map((t) => t.id)).toEqual([3]);
  });

  it("keeps only topics still to cover", () => {
    const shown = filterUnits(units, "remaining");
    expect(shown.map((u) => u.id)).toEqual([2, 3]);
    expect(shown[0].topics.map((t) => t.id)).toEqual([4, 5]);
  });

  it("never changes a chapter's own progress figures", () => {
    const shown = filterUnits(units, "remaining");
    expect(shown[0].progress).toEqual(units[1].progress);
  });

  it("counts what each filter shows", () => {
    expect(filterCounts(units)).toEqual({ all: 6, completed: 3, remaining: 3 });
  });
});

describe("chapterStatus", () => {
  it.each([
    [progress(0, 0), "empty"],
    [progress(3, 0), "not-started"],
    [progress(3, 2), "in-progress"],
    [progress(3, 3), "complete"],
  ] as const)("reads %j as %s", (p, status) => {
    expect(chapterStatus(p)).toBe(status);
  });
});

describe("progressLabel", () => {
  it("counts topics when every topic is one period", () => {
    expect(progressLabel(progress(7, 4))).toBe("4 of 7 topics");
  });

  it("adds the periods when topics are weighted", () => {
    expect(progressLabel(progress(3, 1, 6, 3))).toBe(
      "1 of 3 topics · 3 of 6 periods",
    );
  });
});

describe("isOverdue", () => {
  it("flags a topic still to cover past its target", () => {
    expect(isOverdue(topic(1, false, "2026-11-20"), "2026-11-27")).toBe(true);
  });

  it("does not flag a covered topic, one due later or one without a target", () => {
    expect(isOverdue(topic(1, true, "2026-11-20"), "2026-11-27")).toBe(false);
    expect(isOverdue(topic(1, false, "2026-11-27"), "2026-11-27")).toBe(false);
    expect(isOverdue(topic(1, false, null), "2026-11-27")).toBe(false);
  });
});

describe("moveItem", () => {
  it("swaps an item with its neighbour", () => {
    expect(moveItem([1, 2, 3], 0, 1)).toEqual([2, 1, 3]);
    expect(moveItem([1, 2, 3], 2, -1)).toEqual([1, 3, 2]);
  });

  it("leaves the ends alone, and the input untouched", () => {
    const ids = [1, 2, 3];
    expect(moveItem(ids, 0, -1)).toEqual([1, 2, 3]);
    expect(moveItem(ids, 2, 1)).toEqual([1, 2, 3]);
    expect(moveItem(ids, 5, 1)).toEqual([1, 2, 3]);
    expect(ids).toEqual([1, 2, 3]);
  });
});

describe("dates", () => {
  it("reads a calendar day as that day wherever the browser is", () => {
    expect(formatDay("2026-12-04")).toBe("4 Dec 2026");
  });

  it("formats today in local time", () => {
    expect(todayISO(new Date(2026, 0, 5, 23, 30))).toBe("2026-01-05");
  });
});

describe("hasBlueprint", () => {
  const coverage = [
    {
      grade_id: 10,
      grade_name: "Grade 10",
      course_id: 3,
      course_name: "Mathematics",
      course_code: "MATH",
      unit_count: 6,
      topic_count: 20,
      total_periods: 42,
    },
  ];
  it("finds the grade and course", () => {
    expect(hasBlueprint(coverage, 10, 3)).toBe(true);
    expect(hasBlueprint(coverage, 10, 4)).toBe(false);
    expect(hasBlueprint(undefined, 10, 3)).toBe(false);
  });
});

describe("syllabusKeys", () => {
  it("files every query under one prefix, scoped by institution", () => {
    const keys = [
      syllabusKeys.curriculum(1, 2, 3, 4),
      syllabusKeys.oversight(1, 2, 3, 4),
      syllabusKeys.teaching(1, 2),
      syllabusKeys.section(1, 9, 4),
      syllabusKeys.learner(1, 7),
    ];
    for (const key of keys) {
      expect(key[0]).toBe(syllabusKeys.all[0]);
      expect(key[2]).toBe(1);
    }
    expect(new Set(keys.map((k) => k[1])).size).toBe(keys.length);
  });
});

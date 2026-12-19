import type { EventType, ScheduleBoardParams, ScheduleStatus } from "@/lib/api";
import {
  dayStartISO,
  localYmd,
  type CountdownTone,
} from "@/modules/scheduling/lib";

/** A countdown chip's look, by how soon the exam is. */
export const COUNTDOWN_CLASSES: Record<CountdownTone, string> = {
  live: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  soon: "border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200",
  later: "border-primary/20 bg-primary/5 text-primary",
  past: "border-border bg-muted text-muted-foreground",
  muted: "border-border bg-muted text-muted-foreground",
};

/** The board's windows of time. */
export const BOARD_PRESETS = [
  { value: "upcoming", label: "Upcoming" },
  { value: "today", label: "Today" },
  { value: "week", label: "This week" },
  { value: "month", label: "This month" },
  { value: "past", label: "Past 30 days" },
  { value: "all", label: "All" },
] as const;
export type BoardPreset = (typeof BOARD_PRESETS)[number]["value"];

/**
 * The board's filters, all of them held by the page, so a figure that leads
 * to the board (upcoming, today, drafts) sets every one and no filter left
 * from before hides what it promised.
 */
export interface BoardFilters {
  status: ScheduleStatus | "all";
  preset: BoardPreset;
  type: EventType | "all";
  /** A venue's id, or "all" */
  venueId: string;
  /** As typed (the board trims and debounces it) */
  search: string;
}

export const DEFAULT_BOARD_FILTERS: BoardFilters = {
  status: "all",
  preset: "upcoming",
  type: "all",
  venueId: "all",
  search: "",
};

/** A learner's or guardian's windows of time. */
export const SELF_PRESETS = [
  { value: "upcoming", label: "Upcoming" },
  { value: "today", label: "Today" },
  { value: "week", label: "This week" },
  { value: "past", label: "Past 30 days" },
  { value: "all", label: "All" },
] as const satisfies readonly { value: BoardPreset; label: string }[];

/**
 * A preset as the list's window, in the viewer's days: from the start of
 * today (so what is under way still shows) to the end of today, the week
 * (seven days, as the summary's "next 7 days") or month, or the 30 days
 * before today.
 */
export function presetWindow(
  preset: BoardPreset,
  now: Date = new Date(),
): Pick<ScheduleBoardParams, "from" | "to"> {
  const today = localYmd(now);
  switch (preset) {
    case "upcoming":
      return { from: dayStartISO(today) };
    case "today":
      return { from: dayStartISO(today), to: dayStartISO(today, 1) };
    case "week":
      return { from: dayStartISO(today), to: dayStartISO(today, 7) };
    case "month": {
      // To the first day of next month
      const next = new Date(now.getFullYear(), now.getMonth() + 1, 1);
      return { from: dayStartISO(today), to: dayStartISO(localYmd(next)) };
    }
    case "past":
      return { from: dayStartISO(today, -30), to: dayStartISO(today) };
    case "all":
      return {};
  }
}

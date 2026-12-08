import { useEffect, useState } from "react";
import { Coffee, UtensilsCrossed } from "lucide-react";

import type { DayOfWeek } from "@/lib/api";
import { hasCapability, type PermissionSet } from "@/lib/permissions";

export const DAY_LABELS: Record<DayOfWeek, string> = {
  1: "Monday",
  2: "Tuesday",
  3: "Wednesday",
  4: "Thursday",
  5: "Friday",
  6: "Saturday",
  7: "Sunday",
};

export const WEEKDAYS: DayOfWeek[] = [1, 2, 3, 4, 5];
export const ALL_DAYS: DayOfWeek[] = [1, 2, 3, 4, 5, 6, 7];

// Today as 1 = Monday … 7 = Sunday, matching day_of_week
export function todayDayOfWeek(): DayOfWeek {
  const d = new Date().getDay();
  return (d === 0 ? 7 : d) as DayOfWeek;
}

// Whether the API lets the account view any section's or teacher's timetable
export function canBrowseTimetables(perms: PermissionSet) {
  return hasCapability(perms, "browseTimetables");
}

// Whether the API lets the account schedule, reschedule and remove classes
// and change the bell schedule
export function canManageTimetable(perms: PermissionSet) {
  return hasCapability(perms, "manageTimetable");
}

// The bell schedule is managed with the timetable (academics.timetable_manage)
export const canManageBellSchedule = canManageTimetable;

// "08:00 – 08:45"
export function timeRange(start: string, end: string) {
  return `${start} – ${end}`;
}

// Minutes since midnight of an "HH:MM" time
export function toMinutes(clock: string) {
  const [h, m] = clock.split(":").map(Number);
  return h * 60 + m;
}

// "45 min", "1 h", "1 h 15 min"
export function formatMinutes(total: number) {
  const h = Math.floor(total / 60);
  const m = total % 60;
  if (h === 0) return `${m} min`;
  return m === 0 ? `${h} h` : `${h} h ${m} min`;
}

// Lunch gets cutlery, every other break a cup
export function breakIcon(name: string) {
  return /lunch/i.test(name) ? UtensilsCrossed : Coffee;
}

// A calendar day as "YYYY-MM-DD" in the viewer's own time zone
export function toISODate(date: Date) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, "0");
  const d = String(date.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

// Midnight local time of a "YYYY-MM-DD" day; Date parses bare dates as UTC
export function fromISODate(iso: string) {
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(y, m - 1, d);
}

export function shiftISODate(iso: string, days: number) {
  const date = fromISODate(iso);
  date.setDate(date.getDate() + days);
  return toISODate(date);
}

interface SubjectTone {
  card: string; // background, border and text of the slot card
  accent: string; // the strip down the card's left edge
  chip: string; // the subject code badge
}

// Literal class strings so Tailwind keeps them
const TONES = {
  blue: {
    card: "bg-blue-500/10 border-blue-500/25 text-blue-950 dark:text-blue-100",
    accent: "bg-blue-500",
    chip: "bg-blue-500/15 text-blue-700 dark:text-blue-300",
  },
  violet: {
    card: "bg-violet-500/10 border-violet-500/25 text-violet-950 dark:text-violet-100",
    accent: "bg-violet-500",
    chip: "bg-violet-500/15 text-violet-700 dark:text-violet-300",
  },
  emerald: {
    card: "bg-emerald-500/10 border-emerald-500/25 text-emerald-950 dark:text-emerald-100",
    accent: "bg-emerald-500",
    chip: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300",
  },
  amber: {
    card: "bg-amber-500/10 border-amber-500/30 text-amber-950 dark:text-amber-100",
    accent: "bg-amber-500",
    chip: "bg-amber-500/20 text-amber-800 dark:text-amber-300",
  },
  sky: {
    card: "bg-sky-500/10 border-sky-500/25 text-sky-950 dark:text-sky-100",
    accent: "bg-sky-500",
    chip: "bg-sky-500/15 text-sky-700 dark:text-sky-300",
  },
  rose: {
    card: "bg-rose-500/10 border-rose-500/25 text-rose-950 dark:text-rose-100",
    accent: "bg-rose-500",
    chip: "bg-rose-500/15 text-rose-700 dark:text-rose-300",
  },
  lime: {
    card: "bg-lime-500/10 border-lime-500/30 text-lime-950 dark:text-lime-100",
    accent: "bg-lime-500",
    chip: "bg-lime-500/20 text-lime-800 dark:text-lime-300",
  },
  orange: {
    card: "bg-orange-500/10 border-orange-500/25 text-orange-950 dark:text-orange-100",
    accent: "bg-orange-500",
    chip: "bg-orange-500/15 text-orange-700 dark:text-orange-300",
  },
  teal: {
    card: "bg-teal-500/10 border-teal-500/25 text-teal-950 dark:text-teal-100",
    accent: "bg-teal-500",
    chip: "bg-teal-500/15 text-teal-700 dark:text-teal-300",
  },
  fuchsia: {
    card: "bg-fuchsia-500/10 border-fuchsia-500/25 text-fuchsia-950 dark:text-fuchsia-100",
    accent: "bg-fuchsia-500",
    chip: "bg-fuchsia-500/15 text-fuchsia-700 dark:text-fuchsia-300",
  },
} satisfies Record<string, SubjectTone>;

// Core subjects keep a fixed colour wherever they appear
const SUBJECT_TONES: [RegExp, SubjectTone][] = [
  [/^math|mathematics/i, TONES.blue],
  [/^phy|physics/i, TONES.violet],
  [/^chem|chemistry/i, TONES.emerald],
  [/^eng|english/i, TONES.amber],
  [/^cs$|computer/i, TONES.sky],
  [/^bio|biology/i, TONES.lime],
  [/^hist|history/i, TONES.rose],
];

const FALLBACK_TONES = [
  TONES.orange,
  TONES.teal,
  TONES.fuchsia,
  TONES.rose,
  TONES.lime,
  TONES.sky,
];

// Any other subject gets a stable colour from its code
export function subjectTone(code: string, name: string): SubjectTone {
  for (const [pattern, tone] of SUBJECT_TONES) {
    if (pattern.test(code) || pattern.test(name)) return tone;
  }
  let hash = 0;
  for (const c of code) hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
  return FALLBACK_TONES[hash % FALLBACK_TONES.length];
}

const TICK_MS = 30_000;

// The viewer's clock, ticking often enough for minute-level progress
export function useNow() {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), TICK_MS);
    return () => window.clearInterval(id);
  }, []);
  return now;
}

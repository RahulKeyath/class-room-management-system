import {
  CircleCheck,
  CircleX,
  Clock,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react";

import type { AttendanceStatus } from "@/lib/api";

export const STATUSES: AttendanceStatus[] = [
  "present",
  "absent",
  "late",
  "excused",
];

interface StatusMeta {
  label: string;
  short: string; // the segmented button's letter
  icon: LucideIcon;
  active: string; // a chosen segmented button
  soft: string; // calendar cells and badges
  dot: string; // legends and meters
  text: string;
}

// Literal class strings so Tailwind keeps them
export const STATUS_META: Record<AttendanceStatus, StatusMeta> = {
  present: {
    label: "Present",
    short: "P",
    icon: CircleCheck,
    active: "bg-emerald-600 text-white border-emerald-600 shadow-sm",
    soft: "bg-emerald-500/15 text-emerald-800 dark:text-emerald-200",
    dot: "bg-emerald-500",
    text: "text-emerald-700 dark:text-emerald-300",
  },
  absent: {
    label: "Absent",
    short: "A",
    icon: CircleX,
    active: "bg-rose-600 text-white border-rose-600 shadow-sm",
    soft: "bg-rose-500/15 text-rose-800 dark:text-rose-200",
    dot: "bg-rose-500",
    text: "text-rose-700 dark:text-rose-300",
  },
  late: {
    label: "Late",
    short: "L",
    icon: Clock,
    active: "bg-amber-500 text-white border-amber-500 shadow-sm",
    soft: "bg-amber-500/20 text-amber-900 dark:text-amber-200",
    dot: "bg-amber-500",
    text: "text-amber-700 dark:text-amber-300",
  },
  excused: {
    label: "Excused",
    short: "E",
    icon: ShieldCheck,
    active: "bg-sky-600 text-white border-sky-600 shadow-sm",
    soft: "bg-sky-500/15 text-sky-800 dark:text-sky-200",
    dot: "bg-sky-500",
    text: "text-sky-700 dark:text-sky-300",
  },
};

// Radix Select reserves the empty string, so the homeroom needs its own value
export const HOMEROOM = "homeroom";

// The period a select value names, or null for the homeroom
export function periodFromValue(value: string): number | null {
  return value === HOMEROOM ? null : Number(value);
}

// "Grade 10 - Section A" already names its section; bare class names get it appended
export function sectionLabel(className: string, sectionName: string) {
  return className.includes(sectionName)
    ? className
    : `${className} · ${sectionName}`;
}

// "92.5%", or an em dash before anything is marked
export function formatRate(rate: number | null | undefined) {
  return rate === null || rate === undefined ? "—" : `${rate}%`;
}

// Text tone for an attendance rate: healthy, watch, or at risk
export function rateTone(rate: number | null | undefined) {
  if (rate === null || rate === undefined) return "text-muted-foreground";
  if (rate >= 90) return STATUS_META.present.text;
  if (rate >= 75) return STATUS_META.late.text;
  return STATUS_META.absent.text;
}

import {
  CheckCircle2,
  ChevronRight,
  CircleDashed,
  UserRound,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { SectionAttendanceStats } from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  STATUSES,
  STATUS_META,
  formatRate,
  rateTone,
  sectionLabel,
} from "../lib";

/** One bar split by status, with the unmarked remainder left empty. */
export function StatusBar({ counts }: { counts: SectionAttendanceStats }) {
  if (counts.total === 0) return <div className="h-2 rounded-full bg-muted" />;
  return (
    <div className="flex h-2 overflow-hidden rounded-full bg-muted">
      {STATUSES.map((status) =>
        counts[status] > 0 ? (
          <div
            key={status}
            className={STATUS_META[status].dot}
            style={{ width: `${(counts[status] / counts.total) * 100}%` }}
          />
        ) : null,
      )}
    </div>
  );
}

/** Every section's attendance for the chosen date, grouped by grade. */
export function SectionOverviewGrid({
  sections,
  onSelect,
}: {
  sections: SectionAttendanceStats[];
  onSelect: (section: SectionAttendanceStats) => void;
}) {
  const grades: { name: string; sections: SectionAttendanceStats[] }[] = [];
  for (const s of sections) {
    const last = grades.at(-1);
    if (last?.name === s.grade_name) last.sections.push(s);
    else grades.push({ name: s.grade_name, sections: [s] });
  }

  return (
    <div className="space-y-6">
      {grades.map((grade) => (
        <div key={grade.name} className="space-y-3">
          <h3 className="text-sm font-semibold text-muted-foreground">
            {grade.name}
          </h3>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {grade.sections.map((s) => (
              <button
                key={s.section_id}
                type="button"
                onClick={() => onSelect(s)}
                className="group flex flex-col gap-3 rounded-xl border border-border/80 bg-card p-4 text-left shadow-xs transition-all hover:-translate-y-0.5 hover:border-primary/40 hover:shadow-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <p className="truncate font-medium">
                      {sectionLabel(s.class_name, s.section_name)}
                    </p>
                    <p className="flex items-center gap-1 truncate text-xs text-muted-foreground">
                      <UserRound className="h-3 w-3" />
                      {s.class_teacher_name || "No class teacher"}
                      {s.room_number && <> · Room {s.room_number}</>}
                    </p>
                  </div>
                  {s.is_marked ? (
                    <Badge variant="secondary" className="shrink-0 gap-1">
                      <CheckCircle2 className="h-3 w-3 text-emerald-600" />
                      Taken
                    </Badge>
                  ) : (
                    <Badge
                      variant="outline"
                      className="shrink-0 gap-1 text-muted-foreground"
                    >
                      <CircleDashed className="h-3 w-3" />
                      Pending
                    </Badge>
                  )}
                </div>
                <StatusBar counts={s} />
                <div className="flex items-center justify-between text-xs">
                  <span className="text-muted-foreground">
                    <span
                      className={cn("font-semibold", STATUS_META.present.text)}
                    >
                      {s.present}
                    </span>{" "}
                    present
                    {" · "}
                    <span
                      className={cn("font-semibold", STATUS_META.absent.text)}
                    >
                      {s.absent}
                    </span>{" "}
                    absent
                    {" · "}
                    {s.total} enrolled
                  </span>
                  <span
                    className={cn(
                      "flex items-center font-semibold tabular-nums",
                      rateTone(s.attendance_rate),
                    )}
                  >
                    {formatRate(s.attendance_rate)}
                    <ChevronRight className="ml-0.5 h-4 w-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </span>
                </div>
              </button>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

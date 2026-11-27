import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  CheckCircle2,
  ChevronRight,
  CircleDashed,
  Gauge,
  Layers,
} from "lucide-react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, apiErrorMessage, type SectionCourseProgress } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sectionLabel } from "@/modules/attendance/lib";
import { KpiCard } from "@/modules/gradebook/components/charts";
import { formatDay, formatPercent, syllabusKeys } from "../lib";
import { SectionChecklistPanel } from "./section-checklist-panel";

// How far below or above the average a section must be to be flagged
const PACE_GAP = 15;

function PaceBadge({
  item,
  average,
}: {
  item: SectionCourseProgress;
  average: number;
}) {
  if (item.progress.total_topics === 0) return null;
  const pct = item.progress.completion_percentage;
  if (pct <= average - PACE_GAP)
    return (
      <Badge
        variant="outline"
        className="border-warning/50 font-normal text-warning-foreground dark:text-warning"
      >
        Behind
      </Badge>
    );
  if (pct >= average + PACE_GAP)
    return (
      <Badge
        variant="outline"
        className="border-success/50 font-normal text-success"
      >
        Ahead
      </Badge>
    );
  return null;
}

/**
 * Every section of a grade side by side in a course: how far each has got,
 * who teaches it, and a drilldown into its checklist.
 */
export function SectionOversight({
  termId,
  gradeId,
  courseId,
}: {
  termId: number | undefined;
  gradeId: number;
  courseId: number;
}) {
  const { user } = useAuth();
  const [open, setOpen] = useState<SectionCourseProgress | null>(null);
  const query = useQuery({
    queryKey: syllabusKeys.oversight(
      user.institution_id,
      termId,
      gradeId,
      courseId,
    ),
    queryFn: () =>
      api.getSyllabusOversight({
        term_id: termId,
        grade_id: gradeId,
        course_id: courseId,
      }),
    placeholderData: keepPreviousData,
  });

  if (query.error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{apiErrorMessage(query.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!query.data) {
    return (
      <div className="space-y-3">
        <Skeleton className="h-24 w-full rounded-xl" />
        <Skeleton className="h-64 w-full rounded-xl" />
      </div>
    );
  }

  const { summary, items, term } = query.data;
  const withBlueprint = summary.pairs - summary.no_curriculum;
  const average = summary.progress.completion_percentage;

  if (items.length === 0) {
    return (
      <Card className="border-dashed">
        <CardContent className="py-12 text-center text-sm text-muted-foreground">
          No active section of this grade has the course: assign a teacher to it
          in a section, or publish its curriculum.
        </CardContent>
      </Card>
    );
  }

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiCard
          icon={Gauge}
          label="Grade completion"
          value={withBlueprint ? formatPercent(average) : "—"}
          sub="Period-weighted across sections"
          accent="text-primary"
        />
        <KpiCard
          icon={Layers}
          label="Sections"
          value={String(summary.pairs)}
          sub={
            summary.no_curriculum
              ? `${summary.no_curriculum} without a curriculum`
              : "All following the curriculum"
          }
          accent="text-sky-600 dark:text-sky-400"
        />
        <KpiCard
          icon={CheckCircle2}
          label="Completed"
          value={String(summary.completed)}
          sub="Every topic covered"
          accent="text-success"
        />
        <KpiCard
          icon={CircleDashed}
          label="Not started"
          value={String(summary.not_started)}
          sub="No topic covered yet"
          accent="text-warning"
        />
      </div>

      <Card className="border-border/60">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Section</TableHead>
              <TableHead className="hidden md:table-cell">Teacher</TableHead>
              <TableHead className="min-w-[180px]">Completion</TableHead>
              <TableHead className="hidden sm:table-cell">Topics</TableHead>
              <TableHead className="hidden lg:table-cell">Chapters</TableHead>
              <TableHead className="hidden lg:table-cell">
                Last covered
              </TableHead>
              <TableHead className="w-10">
                <span className="sr-only">Open</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((it) => {
              const pct = it.progress.completion_percentage;
              const label = sectionLabel(it.class_name, it.section_name);
              return (
                <TableRow
                  key={`${it.section_id}:${it.course_id}`}
                  className="cursor-pointer"
                  onClick={() => setOpen(it)}
                >
                  <TableCell>
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{label}</span>
                      <PaceBadge item={it} average={average} />
                    </div>
                    <p className="text-xs text-muted-foreground md:hidden">
                      {it.teacher_names.join(", ") || "No teacher assigned"}
                    </p>
                  </TableCell>
                  <TableCell className="hidden md:table-cell">
                    {it.teacher_names.length ? (
                      it.teacher_names.join(", ")
                    ) : (
                      <span className="text-muted-foreground">
                        No teacher assigned
                      </span>
                    )}
                  </TableCell>
                  <TableCell>
                    {it.progress.total_topics === 0 ? (
                      <span className="text-sm text-muted-foreground">
                        No curriculum
                      </span>
                    ) : (
                      <div className="flex items-center gap-2">
                        <Progress
                          value={pct}
                          className="h-1.5"
                          aria-label={`${label}: ${formatPercent(pct)} complete`}
                        />
                        <span className="w-12 shrink-0 text-right text-sm font-semibold tabular-nums">
                          {formatPercent(pct)}
                        </span>
                      </div>
                    )}
                  </TableCell>
                  <TableCell className="hidden tabular-nums sm:table-cell">
                    {it.progress.completed_topics} / {it.progress.total_topics}
                  </TableCell>
                  <TableCell className="hidden tabular-nums lg:table-cell">
                    {it.completed_units} / {it.total_units}
                  </TableCell>
                  <TableCell className="hidden text-muted-foreground lg:table-cell">
                    {it.last_completed_at
                      ? formatDay(it.last_completed_at)
                      : "—"}
                  </TableCell>
                  <TableCell>
                    <Button
                      variant="ghost"
                      size="icon"
                      className="h-8 w-8"
                      aria-label={`Open ${label}'s checklist`}
                      onClick={(e) => {
                        e.stopPropagation();
                        setOpen(it);
                      }}
                    >
                      <ChevronRight className="h-4 w-4" />
                    </Button>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </Card>

      <Sheet open={open !== null} onOpenChange={(o) => !o && setOpen(null)}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-2xl">
          <SheetHeader className="mb-4">
            <SheetTitle>Section checklist</SheetTitle>
            <SheetDescription>
              {open
                ? `${sectionLabel(open.class_name, open.section_name)} · ${open.course_name}`
                : ""}
            </SheetDescription>
          </SheetHeader>
          {open && (
            <SectionChecklistPanel
              key={`${open.section_id}:${open.course_id}`}
              sectionId={open.section_id}
              courseId={open.course_id}
              termId={term.id}
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  );
}

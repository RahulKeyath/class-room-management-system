import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { BookOpen, Clock, Layers } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Card, CardContent } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { api, apiErrorMessage, type SectionCourseProgress } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { sectionLabel } from "@/modules/attendance/lib";
import { TermSelect } from "@/modules/gradebook/components/pickers";
import { formatPercent, periodsLabel, syllabusKeys } from "../lib";
import { SectionChecklistPanel } from "./section-checklist-panel";

const pairKey = (c: Pick<SectionCourseProgress, "section_id" | "course_id">) =>
  `${c.section_id}:${c.course_id}`;

/** A class the teacher teaches, as a card to pick. */
function ClassCard({
  item,
  active,
  onSelect,
}: {
  item: SectionCourseProgress;
  active: boolean;
  onSelect: () => void;
}) {
  const pct = item.progress.completion_percentage;
  const hasBlueprint = item.progress.total_topics > 0;
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={active}
      className={cn(
        "w-full rounded-xl border p-4 text-left transition-colors",
        active
          ? "border-primary bg-primary/5 ring-1 ring-primary"
          : "border-border/60 bg-card hover:bg-muted/50",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold">
            {sectionLabel(item.class_name, item.section_name)}
          </p>
          <p className="truncate text-sm text-muted-foreground">
            {item.course_name} · {item.course_code}
          </p>
        </div>
        <span className="shrink-0 text-lg font-semibold tabular-nums">
          {hasBlueprint ? formatPercent(pct) : "—"}
        </span>
      </div>
      <Progress
        value={pct}
        className="mt-3 h-1.5"
        aria-label={`${item.course_name}: ${formatPercent(pct)} complete`}
      />
      <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
        {hasBlueprint ? (
          <span className="inline-flex items-center gap-1">
            <Layers className="h-3 w-3" />
            {item.completed_units} of {item.total_units} chapters
          </span>
        ) : (
          <span>No curriculum published yet</span>
        )}
        {item.periods_per_week > 0 && (
          <span className="inline-flex items-center gap-1">
            <Clock className="h-3 w-3" />
            {periodsLabel(item.periods_per_week)} / week
          </span>
        )}
      </div>
    </button>
  );
}

/** The classes a teacher teaches, and the checklist of the one chosen. */
export function TeacherSyllabusView() {
  const { user } = useAuth();
  const [termId, setTermId] = useState<number | undefined>();
  const [chosen, setChosen] = useState<string | undefined>();

  const classes = useQuery({
    queryKey: syllabusKeys.teaching(user.institution_id, termId),
    queryFn: () => api.getTeachingClasses(termId),
    placeholderData: keepPreviousData,
  });
  const items = classes.data?.classes;

  // Open on the first class, and again when the term changes it away
  useEffect(() => {
    if (!items) return;
    if (!items.some((c) => pairKey(c) === chosen))
      setChosen(items[0] ? pairKey(items[0]) : undefined);
  }, [items, chosen]);
  const selected = items?.find((c) => pairKey(c) === chosen);

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 className="text-2xl font-semibold">Syllabus</h1>
          <p className="text-sm text-muted-foreground">
            Tick off topics as your classes cover them; students and parents see
            each section's progress as you go.
          </p>
        </div>
        <TermSelect value={termId} onChange={setTermId} />
      </div>

      {classes.error ? (
        <Alert>
          <AlertTitle>Your classes could not be loaded</AlertTitle>
          <AlertDescription>{apiErrorMessage(classes.error)}</AlertDescription>
        </Alert>
      ) : !items ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-32 rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <Card className="border-dashed">
          <CardContent className="flex flex-col items-center gap-2 py-12 text-center">
            <BookOpen className="h-8 w-8 text-muted-foreground" />
            <p className="font-medium">No classes this term</p>
            <p className="max-w-md text-sm text-muted-foreground">
              Classes appear here once you are assigned a course in a section or
              have periods on its timetable.
            </p>
          </CardContent>
        </Card>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((c) => (
              <ClassCard
                key={pairKey(c)}
                item={c}
                active={pairKey(c) === chosen}
                onSelect={() => setChosen(pairKey(c))}
              />
            ))}
          </div>
          {selected && (
            <SectionChecklistPanel
              key={pairKey(selected)}
              sectionId={selected.section_id}
              courseId={selected.course_id}
              termId={classes.data?.term.id}
            />
          )}
        </>
      )}
    </div>
  );
}

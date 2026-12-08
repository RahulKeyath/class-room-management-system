import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  BookOpen,
  CheckCircle2,
  GraduationCap,
  Layers,
  ListChecks,
  Target,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { api, apiErrorMessage, type LearnerSubject } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { KpiCard } from "@/modules/gradebook/components/charts";
import { WardSelect } from "@/modules/gradebook/components/pickers";
import { isNotYourChild } from "@/modules/gradebook/lib";
import { useWardParam } from "@/modules/gradebook/student-param";
import {
  filterCounts,
  formatPercent,
  periodsLabel,
  progressLabel,
  syllabusKeys,
  type TopicFilter,
} from "../lib";
import { ChapterChecklist } from "./chapter-checklist";
import { FilterPills } from "./filter-pills";

function SubjectButton({
  subject,
  active,
  onSelect,
}: {
  subject: LearnerSubject;
  active: boolean;
  onSelect: () => void;
}) {
  const pct = subject.progress.completion_percentage;
  const published = subject.units.length > 0;
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={active}
      className={cn(
        "w-full rounded-md px-3 py-2.5 text-left transition-colors",
        active ? "bg-primary text-primary-foreground" : "hover:bg-muted",
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate text-sm font-medium">
          {subject.course_name}
        </span>
        <span
          className={cn(
            "shrink-0 text-xs tabular-nums",
            active ? "opacity-90" : "text-muted-foreground",
          )}
        >
          {published ? formatPercent(pct) : "—"}
        </span>
      </div>
      <p
        className={cn(
          "truncate text-xs",
          active ? "opacity-80" : "text-muted-foreground",
        )}
      >
        {subject.course_code}
        {subject.teacher_names.length > 0 &&
          ` · ${subject.teacher_names.join(", ")}`}
      </p>
      <div
        className={cn(
          "mt-1.5 h-1 overflow-hidden rounded-full",
          active ? "bg-primary-foreground/20" : "bg-muted",
        )}
        aria-hidden
      >
        <div
          className={cn(
            "h-full",
            active ? "bg-primary-foreground" : "bg-primary",
          )}
          style={{ width: `${pct}%` }}
        />
      </div>
    </button>
  );
}

function SubjectDetail({
  subject,
  termName,
}: {
  subject: LearnerSubject;
  termName: string;
}) {
  const [filter, setFilter] = useState<TopicFilter>("all");
  const pct = subject.progress.completion_percentage;
  return (
    <div className="space-y-4">
      <Card
        className="overflow-hidden border-border/60"
        style={{ background: "var(--gradient-primary)" }}
      >
        <CardContent className="p-6 text-white">
          <div className="flex items-start gap-4">
            <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg bg-white/15">
              <BookOpen className="h-6 w-6" />
            </div>
            <div className="min-w-0 flex-1">
              <h2 className="text-xl font-semibold">{subject.course_name}</h2>
              <p className="mt-0.5 text-sm opacity-85">
                {subject.units.length} chapters · {termName}
                {subject.teacher_names.length > 0 &&
                  ` · ${subject.teacher_names.join(", ")}`}
              </p>
              {subject.units.length > 0 && (
                <>
                  <div className="mt-4 flex items-center gap-3">
                    <Progress
                      value={pct}
                      className="h-2 bg-white/20 [&>div]:bg-white"
                      aria-label={`${subject.course_name}: ${formatPercent(pct)} complete`}
                    />
                    <span className="whitespace-nowrap text-sm font-semibold tabular-nums">
                      {formatPercent(pct)} complete
                    </span>
                  </div>
                  <p className="mt-1 text-xs opacity-80">
                    {progressLabel(subject.progress)}
                  </p>
                </>
              )}
            </div>
          </div>
        </CardContent>
      </Card>
      {subject.units.length > 0 && (
        <FilterPills
          value={filter}
          onChange={setFilter}
          counts={filterCounts(subject.units)}
        />
      )}
      <ChapterChecklist units={subject.units} filter={filter} />
    </div>
  );
}

/** A learner's own syllabus, or a guardian's ward's: their section's progress through every subject. */
export function LearnerSyllabusView() {
  const { user } = useAuth();
  // A guardian's chosen ward, carried in ?ward_id= as on the other ward
  // pages; the server ignores it for a student, who always sees their own
  const [wardId, setWardId] = useWardParam();
  const [courseId, setCourseId] = useState<number | undefined>();

  const query = useQuery({
    queryKey: syllabusKeys.learner(user.institution_id, wardId),
    queryFn: () => api.getLearnerSyllabus(wardId),
    placeholderData: keepPreviousData,
  });

  // A child who is not theirs (a stale link) falls back to the first
  useEffect(() => {
    if (wardId !== undefined && isNotYourChild(query.error))
      setWardId(undefined);
  }, [wardId, query.error, setWardId]);

  const data = query.data;
  // A guardian is an account with wards, whatever its role is called
  const isParent = (data?.wards?.length ?? 0) > 0;
  const subjects = data?.subjects;
  // Open on the first subject with chapters, and again when the child changes
  useEffect(() => {
    if (!subjects) return;
    if (!subjects.some((s) => s.course_id === courseId)) {
      setCourseId(
        (subjects.find((s) => s.units.length > 0) ?? subjects[0])?.course_id,
      );
    }
  }, [subjects, courseId]);
  const active = subjects?.find((s) => s.course_id === courseId);

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-2xl font-semibold">
            {isParent ? "Ward Syllabus" : "My Syllabus"}
          </h1>
          <p className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
            {data ? (
              <>
                <span className="inline-flex items-center gap-1">
                  <GraduationCap className="h-3.5 w-3.5" />
                  {data.student.full_name}
                </span>
                {data.section && (
                  <>
                    <span>·</span>
                    <span>{data.section.class_name}</span>
                  </>
                )}
                {data.term && (
                  <>
                    <span>·</span>
                    <span>{data.term.name}</span>
                  </>
                )}
              </>
            ) : (
              <span>
                Chapters covered and still to come, subject by subject
              </span>
            )}
          </p>
        </div>
        {isParent && data && (
          <WardSelect
            wards={data.wards}
            value={data.student.id}
            onChange={(id) => {
              setWardId(id);
              setCourseId(undefined);
            }}
          />
        )}
      </div>

      {query.error && !data ? (
        <Alert>
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>No syllabus to show</AlertTitle>
          <AlertDescription>{apiErrorMessage(query.error)}</AlertDescription>
        </Alert>
      ) : !data ? (
        <div className="space-y-4">
          <Skeleton className="h-24 w-full rounded-xl" />
          <Skeleton className="h-96 w-full rounded-xl" />
        </div>
      ) : !data.section ? (
        <Alert>
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Not placed in a section yet</AlertTitle>
          <AlertDescription>
            {isParent ? `${data.student.full_name} is` : "You are"} not in a
            class section yet, so there is no syllabus to follow. It appears
            here once the school places {isParent ? "them" : "you"} in one.
          </AlertDescription>
        </Alert>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <KpiCard
              icon={Target}
              label="Overall completion"
              value={formatPercent(data.summary.progress.completion_percentage)}
              sub={`${data.summary.progress.completed_periods} of ${periodsLabel(data.summary.progress.total_periods)}`}
              accent="text-primary"
            />
            <KpiCard
              icon={Layers}
              label="Chapters completed"
              value={`${data.summary.completed_units} / ${data.summary.total_units}`}
              sub="Every topic covered"
              accent="text-success"
            />
            <KpiCard
              icon={ListChecks}
              label="Topics completed"
              value={`${data.summary.progress.completed_topics} / ${data.summary.progress.total_topics}`}
              sub="Across all subjects"
              accent="text-sky-600 dark:text-sky-400"
            />
            <KpiCard
              icon={CheckCircle2}
              label="Active subjects"
              value={String(data.summary.active_subjects)}
              sub={data.section.class_name}
              accent="text-violet-600 dark:text-violet-400"
            />
          </div>

          {data.subjects.length === 0 ? (
            <Card className="border-dashed">
              <CardContent className="flex flex-col items-center gap-2 py-12 text-center">
                <BookOpen className="h-8 w-8 text-muted-foreground" />
                <p className="font-medium">No syllabus published yet</p>
                <p className="max-w-md text-sm text-muted-foreground">
                  Subjects appear here once the school publishes the curriculum
                  for {data.section.grade_name} or assigns teachers to the
                  section.
                </p>
              </CardContent>
            </Card>
          ) : (
            <div className="grid grid-cols-1 gap-6 lg:grid-cols-[280px_1fr]">
              <Card className="h-fit border-border/60">
                <CardHeader className="pb-3">
                  <CardTitle className="text-base">Subjects</CardTitle>
                </CardHeader>
                <CardContent className="space-y-1 p-2">
                  {data.subjects.map((s) => (
                    <SubjectButton
                      key={s.course_id}
                      subject={s}
                      active={s.course_id === active?.course_id}
                      onSelect={() => setCourseId(s.course_id)}
                    />
                  ))}
                </CardContent>
              </Card>
              {active && (
                <SubjectDetail
                  key={`${data.student.id}:${active.course_id}`}
                  subject={active}
                  termName={data.term?.name ?? ""}
                />
              )}
            </div>
          )}
        </>
      )}
    </div>
  );
}

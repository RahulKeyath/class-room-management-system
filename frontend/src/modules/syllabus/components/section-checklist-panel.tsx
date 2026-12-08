import { useCallback, useMemo, useState } from "react";
import {
  useMutation,
  useQuery,
  useQueryClient,
  type Query,
} from "@tanstack/react-query";
import { toast } from "sonner";
import { Clock, Lock, Users } from "lucide-react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type SectionSyllabus,
  type TopicProgress,
  type UnitProgress,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sectionLabel } from "@/modules/attendance/lib";
import {
  filterCounts,
  periodsLabel,
  syllabusKeys,
  type TopicFilter,
} from "../lib";
import { ChapterChecklist, type ChecklistActions } from "./chapter-checklist";
import { FilterPills } from "./filter-pills";
import { ProgressMeter } from "./progress-bits";

// A checked topic shows as checked at once; the figures follow from the server
function withTopic(
  data: SectionSyllabus,
  topicId: number,
  done: boolean,
): SectionSyllabus {
  return {
    ...data,
    units: data.units.map((u) => ({
      ...u,
      topics: u.topics.map((t) =>
        t.id === topicId ? { ...t, is_completed: done } : t,
      ),
    })),
  };
}

function useBusySet() {
  const [ids, setIds] = useState<ReadonlySet<number>>(new Set());
  const add = useCallback(
    (id: number) => setIds((s) => new Set(s).add(id)),
    [],
  );
  const remove = useCallback(
    (id: number) =>
      setIds((s) => {
        const next = new Set(s);
        next.delete(id);
        return next;
      }),
    [],
  );
  return [ids, add, remove] as const;
}

/**
 * One section's checklist for one course. Those who may (an administrator, or
 * a teacher of the course there) tick topics off, add notes or complete a
 * chapter; everyone else reads it.
 */
export function SectionChecklistPanel({
  sectionId,
  courseId,
  termId,
}: {
  sectionId: number;
  courseId: number;
  termId?: number;
}) {
  const { user } = useAuth();
  const qc = useQueryClient();
  const key = useMemo(
    () => syllabusKeys.section(user.institution_id, sectionId, courseId),
    [user.institution_id, sectionId, courseId],
  );
  const [filter, setFilter] = useState<TopicFilter>("all");
  const [busyTopics, addTopic, removeTopic] = useBusySet();
  const [busyUnits, addUnit, removeUnit] = useBusySet();

  const query = useQuery({
    queryKey: key,
    queryFn: () => api.getSectionSyllabus(sectionId, courseId, termId),
  });

  // The class lists, oversight, learner views and blueprint counts show these
  // figures too
  const settle = useCallback(
    (data: SectionSyllabus) => {
      qc.setQueryData(key, data);
      void qc.invalidateQueries({
        predicate: (q: Query) =>
          q.queryKey[0] === "syllabus" &&
          JSON.stringify(q.queryKey) !== JSON.stringify(key),
      });
    },
    [qc, key],
  );

  const toggle = useMutation({
    mutationFn: ({ topic, done }: { topic: TopicProgress; done: boolean }) =>
      api.setTopicProgress(sectionId, topic.id, { is_completed: done }),
    onMutate: async ({ topic, done }) => {
      addTopic(topic.id);
      await qc.cancelQueries({ queryKey: key });
      const previous = qc.getQueryData<SectionSyllabus>(key);
      if (previous) qc.setQueryData(key, withTopic(previous, topic.id, done));
      return { previous };
    },
    onError: (err, _vars, ctx) => {
      if (ctx?.previous) qc.setQueryData(key, ctx.previous);
      toast.error("Could not update the topic", {
        description: apiErrorMessage(err),
      });
    },
    onSuccess: settle,
    onSettled: (_data, _err, { topic }) => removeTopic(topic.id),
  });

  const remark = useMutation({
    mutationFn: ({
      topic,
      remarks,
    }: {
      topic: TopicProgress;
      remarks: string;
    }) =>
      api.setTopicProgress(sectionId, topic.id, {
        is_completed: topic.is_completed,
        remarks,
      }),
    onMutate: ({ topic }) => addTopic(topic.id),
    onSuccess: (data, { remarks }) => {
      settle(data);
      toast.success(remarks ? "Note saved" : "Note removed");
    },
    onError: (err) =>
      toast.error("Could not save the note", {
        description: apiErrorMessage(err),
      }),
    onSettled: (_data, _err, { topic }) => removeTopic(topic.id),
  });

  const chapter = useMutation({
    mutationFn: ({ unit, done }: { unit: UnitProgress; done: boolean }) =>
      api.setUnitProgress(sectionId, unit.id, done),
    onMutate: ({ unit }) => addUnit(unit.id),
    onSuccess: (data, { unit, done }) => {
      settle(data);
      toast.success(
        done ? `“${unit.title}” marked complete` : `“${unit.title}” reopened`,
      );
    },
    onError: (err) =>
      toast.error("Could not update the chapter", {
        description: apiErrorMessage(err),
      }),
    onSettled: (_data, _err, { unit }) => removeUnit(unit.id),
  });

  const data = query.data;
  const actions: ChecklistActions | undefined = data?.can_edit
    ? {
        onToggleTopic: (topic, done) => toggle.mutate({ topic, done }),
        onSaveRemark: (topic, remarks) =>
          remark.mutateAsync({ topic, remarks }),
        onToggleUnit: (unit, done) => chapter.mutateAsync({ unit, done }),
        busyTopics,
        busyUnits,
      }
    : undefined;

  if (query.error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{apiErrorMessage(query.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!data) {
    return (
      <div className="space-y-3">
        <Skeleton className="h-28 w-full rounded-xl" />
        <Skeleton className="h-56 w-full rounded-xl" />
      </div>
    );
  }

  const section = sectionLabel(
    data.section.class_name,
    data.section.section_name,
  );
  const readOnlyReason =
    data.section.status === "archived"
      ? "This section is archived, so its progress is read-only."
      : data.term.status === "archived"
        ? "This term is archived, so its progress is read-only."
        : "Read-only: recording progress needs syllabus delivery for a course you teach here, or curriculum authoring.";

  return (
    <div className="space-y-4">
      <div className="rounded-xl border border-border/60 bg-muted/30 p-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h3 className="text-lg font-semibold">
              {data.course.name}{" "}
              <span className="text-sm font-normal text-muted-foreground">
                {data.course.code}
              </span>
            </h3>
            <p className="text-sm text-muted-foreground">
              {section} · {data.term.name}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <Badge variant="outline" className="gap-1 font-normal">
              <Users className="h-3 w-3" />
              {data.teacher_names.length
                ? data.teacher_names.join(", ")
                : "No teacher assigned"}
            </Badge>
            {data.periods_per_week > 0 && (
              <Badge variant="outline" className="gap-1 font-normal">
                <Clock className="h-3 w-3" />
                {periodsLabel(data.periods_per_week)} / week
              </Badge>
            )}
          </div>
        </div>
        <ProgressMeter
          progress={data.progress}
          label={data.course.name}
          className="mt-3"
        />
      </div>

      {!data.can_edit && readOnlyReason && (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <Lock className="h-4 w-4" />
          {readOnlyReason}
        </p>
      )}

      {data.units.length > 0 && (
        <FilterPills
          value={filter}
          onChange={setFilter}
          counts={filterCounts(data.units)}
        />
      )}
      <ChapterChecklist
        units={data.units}
        filter={filter}
        actions={actions}
        sectionName={section}
      />
    </div>
  );
}

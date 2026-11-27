import { useState, type ReactNode } from "react";
import {
  useMutation,
  useQueryClient,
  type Query,
  type QueryKey,
} from "@tanstack/react-query";
import { toast } from "sonner";
import {
  ArrowDown,
  ArrowUp,
  BookOpen,
  CalendarClock,
  Copy,
  Lock,
  Pencil,
  Plus,
  Trash2,
  Users,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  api,
  apiErrorMessage,
  type AcademicTerm,
  type BlueprintTopic,
  type BlueprintUnit,
  type CurriculumResponse,
} from "@/lib/api";
import { formatDay, moveItem, periodsLabel } from "../lib";
import {
  CopyCurriculumDialog,
  TopicDialog,
  UnitDialog,
} from "./curriculum-dialogs";
import { ConfirmDialog } from "./progress-bits";

/**
 * A blueprint change: the response is the course's new blueprint, shown at
 * once, and every other syllabus view is refreshed, as percentages may move.
 */
function useBlueprintChange<V>(
  queryKey: QueryKey,
  mutationFn: (vars: V) => Promise<CurriculumResponse>,
  messages: { success?: string; error: string },
) {
  const qc = useQueryClient();
  const own = JSON.stringify(queryKey);
  return useMutation({
    mutationFn,
    onSuccess: (data) => {
      qc.setQueryData(queryKey, data);
      void qc.invalidateQueries({
        predicate: (q: Query) =>
          q.queryKey[0] === "syllabus" && JSON.stringify(q.queryKey) !== own,
      });
      if (messages.success) toast.success(messages.success);
    },
    onError: (err) =>
      toast.error(messages.error, { description: apiErrorMessage(err) }),
  });
}

function IconButton({
  label,
  onClick,
  disabled,
  destructive,
  children,
}: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  destructive?: boolean;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className={
            destructive
              ? "h-8 w-8 text-destructive hover:text-destructive"
              : "h-8 w-8"
          }
          onClick={onClick}
          disabled={disabled}
          aria-label={label}
        >
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

type OpenDialog =
  | { kind: "add-unit" }
  | { kind: "edit-unit"; unit: BlueprintUnit }
  | { kind: "delete-unit"; unit: BlueprintUnit }
  | { kind: "add-topic"; unit: BlueprintUnit }
  | { kind: "edit-topic"; unit: BlueprintUnit; topic: BlueprintTopic }
  | { kind: "delete-topic"; topic: BlueprintTopic }
  | { kind: "copy" };

/**
 * A course's blueprint for a grade in a term: its chapters and their topics,
 * which administrators add, edit, reorder and delete, and staff read.
 */
export function CurriculumEditor({
  data,
  queryKey,
  canEdit,
  terms,
}: {
  /** A curriculum response with its grade and course chosen. */
  data: CurriculumResponse;
  queryKey: QueryKey;
  canEdit: boolean;
  terms: AcademicTerm[];
}) {
  const [dialog, setDialog] = useState<OpenDialog | null>(null);
  const close = () => setDialog(null);
  const grade = data.grade!;
  const course = data.course!;
  const archived = data.term.status === "archived";
  const editable = canEdit && !archived;
  const context = `${course.name} · ${grade.name}`;
  const scope = {
    academic_term_id: data.term.id,
    grade_id: grade.id,
    course_id: course.id,
  };

  const createUnit = useBlueprintChange(
    queryKey,
    (v: { title: string; description: string }) =>
      api.createSyllabusUnit({ ...scope, ...v }),
    { success: "Chapter added", error: "Could not add the chapter" },
  );
  const updateUnit = useBlueprintChange(
    queryKey,
    (v: { id: number; title: string; description: string }) =>
      api.updateSyllabusUnit(v.id, {
        title: v.title,
        description: v.description,
      }),
    { success: "Chapter saved", error: "Could not save the chapter" },
  );
  const deleteUnit = useBlueprintChange(
    queryKey,
    (id: number) => api.deleteSyllabusUnit(id),
    {
      success: "Chapter deleted",
      error: "Could not delete the chapter",
    },
  );
  const reorderUnits = useBlueprintChange(
    queryKey,
    (ids: number[]) => api.reorderSyllabusUnits({ ...scope, unit_ids: ids }),
    { error: "Could not move the chapter" },
  );
  const createTopic = useBlueprintChange(
    queryKey,
    (v: Parameters<typeof api.createSyllabusTopic>[0]) =>
      api.createSyllabusTopic(v),
    { success: "Topic added", error: "Could not add the topic" },
  );
  const updateTopic = useBlueprintChange(
    queryKey,
    (v: { id: number } & Parameters<typeof api.updateSyllabusTopic>[1]) => {
      const { id, ...payload } = v;
      return api.updateSyllabusTopic(id, payload);
    },
    { success: "Topic saved", error: "Could not save the topic" },
  );
  const deleteTopic = useBlueprintChange(
    queryKey,
    (id: number) => api.deleteSyllabusTopic(id),
    {
      success: "Topic deleted",
      error: "Could not delete the topic",
    },
  );
  const reorderTopics = useBlueprintChange(
    queryKey,
    (v: { unitId: number; ids: number[] }) =>
      api.reorderSyllabusTopics({ unit_id: v.unitId, topic_ids: v.ids }),
    { error: "Could not move the topic" },
  );
  const moving = reorderUnits.isPending || reorderTopics.isPending;

  const sections = data.section_count;
  const sectionsWord = sections === 1 ? "section" : "sections";

  return (
    <div className="space-y-4">
      <Card className="border-border/60">
        <CardContent className="flex flex-col gap-4 p-5 lg:flex-row lg:items-center lg:justify-between">
          <div className="min-w-0">
            <h2 className="text-lg font-semibold">{context}</h2>
            <p className="text-sm text-muted-foreground">{data.term.name}</p>
            <div className="mt-2 flex flex-wrap gap-2">
              <Badge variant="secondary" className="font-normal">
                {data.units.length} chapters
              </Badge>
              <Badge variant="secondary" className="font-normal">
                {data.topic_count} topics
              </Badge>
              <Badge variant="secondary" className="font-normal">
                {periodsLabel(data.total_periods)}
              </Badge>
              <Badge variant="outline" className="gap-1 font-normal">
                <Users className="h-3 w-3" />
                Shared by {sections} {sectionsWord}
              </Badge>
            </div>
          </div>
          {editable && (
            <div className="flex flex-wrap gap-2">
              <Button
                variant="outline"
                className="gap-1.5"
                onClick={() => setDialog({ kind: "copy" })}
              >
                <Copy className="h-4 w-4" />
                Copy from term
              </Button>
              <Button
                className="gap-1.5"
                onClick={() => setDialog({ kind: "add-unit" })}
              >
                <Plus className="h-4 w-4" />
                Add chapter
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      {canEdit && archived && (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <Lock className="h-4 w-4" />
          {data.term.name} is archived, so its curriculum is read-only. Copy it
          into a newer term to reuse it.
        </p>
      )}

      {data.units.length === 0 ? (
        <Card className="border-dashed">
          <CardContent className="flex flex-col items-center gap-3 py-12 text-center">
            <BookOpen className="h-8 w-8 text-muted-foreground" />
            <div>
              <p className="font-medium">No chapters yet</p>
              <p className="max-w-md text-sm text-muted-foreground">
                {editable
                  ? `Add ${course.name}'s chapters for ${grade.name}, or copy last term's plan. Every section of the grade shares them.`
                  : `The curriculum for ${context} has not been published yet.`}
              </p>
            </div>
            {editable && (
              <div className="flex flex-wrap justify-center gap-2">
                <Button
                  className="gap-1.5"
                  onClick={() => setDialog({ kind: "add-unit" })}
                >
                  <Plus className="h-4 w-4" />
                  Add the first chapter
                </Button>
                <Button
                  variant="outline"
                  className="gap-1.5"
                  onClick={() => setDialog({ kind: "copy" })}
                >
                  <Copy className="h-4 w-4" />
                  Copy from another term
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
          {data.units.map((unit, index) => (
            <Card key={unit.id} className="border-border/60">
              <CardHeader className="pb-3">
                <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                  <div className="min-w-0">
                    <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
                      Chapter {index + 1} · {unit.topic_count} topics ·{" "}
                      {periodsLabel(unit.total_periods)}
                    </p>
                    <CardTitle className="text-base">{unit.title}</CardTitle>
                    {unit.description && (
                      <CardDescription className="mt-0.5">
                        {unit.description}
                      </CardDescription>
                    )}
                  </div>
                  {editable && (
                    <div className="flex shrink-0 items-center">
                      <IconButton
                        label="Move chapter up"
                        disabled={index === 0 || moving}
                        onClick={() =>
                          reorderUnits.mutate(
                            moveItem(
                              data.units.map((u) => u.id),
                              index,
                              -1,
                            ),
                          )
                        }
                      >
                        <ArrowUp className="h-4 w-4" />
                      </IconButton>
                      <IconButton
                        label="Move chapter down"
                        disabled={index === data.units.length - 1 || moving}
                        onClick={() =>
                          reorderUnits.mutate(
                            moveItem(
                              data.units.map((u) => u.id),
                              index,
                              1,
                            ),
                          )
                        }
                      >
                        <ArrowDown className="h-4 w-4" />
                      </IconButton>
                      <IconButton
                        label="Edit chapter"
                        onClick={() => setDialog({ kind: "edit-unit", unit })}
                      >
                        <Pencil className="h-4 w-4" />
                      </IconButton>
                      <IconButton
                        label="Delete chapter"
                        destructive
                        onClick={() => setDialog({ kind: "delete-unit", unit })}
                      >
                        <Trash2 className="h-4 w-4" />
                      </IconButton>
                    </div>
                  )}
                </div>
              </CardHeader>
              <CardContent className="space-y-2 pt-0">
                {unit.topics.length === 0 ? (
                  <p className="rounded-lg border border-dashed border-border px-3 py-3 text-sm text-muted-foreground">
                    No topics yet. A chapter counts toward progress once it has
                    topics.
                  </p>
                ) : (
                  <ol className="divide-y divide-border/60 rounded-lg border border-border/60">
                    {unit.topics.map((topic, ti) => (
                      <li
                        key={topic.id}
                        className="flex items-start gap-3 px-3 py-2.5"
                      >
                        <span className="w-5 shrink-0 pt-0.5 text-right text-xs tabular-nums text-muted-foreground">
                          {ti + 1}
                        </span>
                        <div className="min-w-0 flex-1 space-y-1">
                          <p className="text-sm font-medium">{topic.title}</p>
                          {topic.description && (
                            <p className="text-xs text-muted-foreground">
                              {topic.description}
                            </p>
                          )}
                          <div className="flex flex-wrap gap-1.5 text-xs">
                            <Badge
                              variant="outline"
                              className="font-normal tabular-nums"
                            >
                              {periodsLabel(topic.estimated_periods)}
                            </Badge>
                            {topic.target_date && (
                              <Badge
                                variant="outline"
                                className="gap-1 font-normal"
                              >
                                <CalendarClock className="h-3 w-3" />
                                {formatDay(topic.target_date)}
                              </Badge>
                            )}
                            {sections > 0 && (
                              <Badge
                                variant={
                                  topic.completed_sections > 0
                                    ? "secondary"
                                    : "outline"
                                }
                                className="font-normal tabular-nums"
                              >
                                Covered in {topic.completed_sections} of{" "}
                                {sections} {sectionsWord}
                              </Badge>
                            )}
                          </div>
                        </div>
                        {editable && (
                          <div className="flex shrink-0 items-center">
                            <IconButton
                              label="Move topic up"
                              disabled={ti === 0 || moving}
                              onClick={() =>
                                reorderTopics.mutate({
                                  unitId: unit.id,
                                  ids: moveItem(
                                    unit.topics.map((t) => t.id),
                                    ti,
                                    -1,
                                  ),
                                })
                              }
                            >
                              <ArrowUp className="h-3.5 w-3.5" />
                            </IconButton>
                            <IconButton
                              label="Move topic down"
                              disabled={ti === unit.topics.length - 1 || moving}
                              onClick={() =>
                                reorderTopics.mutate({
                                  unitId: unit.id,
                                  ids: moveItem(
                                    unit.topics.map((t) => t.id),
                                    ti,
                                    1,
                                  ),
                                })
                              }
                            >
                              <ArrowDown className="h-3.5 w-3.5" />
                            </IconButton>
                            <IconButton
                              label="Edit topic"
                              onClick={() =>
                                setDialog({ kind: "edit-topic", unit, topic })
                              }
                            >
                              <Pencil className="h-3.5 w-3.5" />
                            </IconButton>
                            <IconButton
                              label="Delete topic"
                              destructive
                              onClick={() =>
                                setDialog({ kind: "delete-topic", topic })
                              }
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </IconButton>
                          </div>
                        )}
                      </li>
                    ))}
                  </ol>
                )}
                {editable && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="gap-1.5"
                    onClick={() => setDialog({ kind: "add-topic", unit })}
                  >
                    <Plus className="h-3.5 w-3.5" />
                    Add topic
                  </Button>
                )}
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      {editable && (
        <>
          <UnitDialog
            open={dialog?.kind === "add-unit" || dialog?.kind === "edit-unit"}
            onOpenChange={(o) => !o && close()}
            unit={dialog?.kind === "edit-unit" ? dialog.unit : undefined}
            context={context}
            isPending={createUnit.isPending || updateUnit.isPending}
            onSubmit={(v) => {
              const done = { onSuccess: close };
              if (dialog?.kind === "edit-unit")
                updateUnit.mutate({ id: dialog.unit.id, ...v }, done);
              else createUnit.mutate(v, done);
            }}
          />
          <TopicDialog
            open={dialog?.kind === "add-topic" || dialog?.kind === "edit-topic"}
            onOpenChange={(o) => !o && close()}
            topic={dialog?.kind === "edit-topic" ? dialog.topic : undefined}
            unitTitle={
              dialog?.kind === "add-topic" || dialog?.kind === "edit-topic"
                ? dialog.unit.title
                : ""
            }
            term={data.term}
            isPending={createTopic.isPending || updateTopic.isPending}
            onSubmit={(v) => {
              const done = { onSuccess: close };
              if (dialog?.kind === "edit-topic")
                updateTopic.mutate({ id: dialog.topic.id, ...v }, done);
              else if (dialog?.kind === "add-topic")
                createTopic.mutate({ unit_id: dialog.unit.id, ...v }, done);
            }}
          />
          <ConfirmDialog
            open={dialog?.kind === "delete-unit"}
            onOpenChange={(o) => !o && close()}
            destructive
            title={
              dialog?.kind === "delete-unit"
                ? `Delete “${dialog.unit.title}”?`
                : "Delete chapter?"
            }
            description={
              dialog?.kind === "delete-unit" && (
                <>
                  <p>
                    Its {dialog.unit.topic_count} topics are deleted with it,
                    from every section of {grade.name}.
                  </p>
                  {dialog.unit.topics.some((t) => t.completed_sections > 0) && (
                    <p className="font-medium text-foreground">
                      Sections have already covered some of these topics; that
                      progress is removed and every percentage is recalculated.
                    </p>
                  )}
                </>
              )
            }
            confirmLabel="Delete chapter"
            isPending={deleteUnit.isPending}
            onConfirm={() => {
              if (dialog?.kind === "delete-unit")
                deleteUnit.mutate(dialog.unit.id, { onSuccess: close });
            }}
          />
          <ConfirmDialog
            open={dialog?.kind === "delete-topic"}
            onOpenChange={(o) => !o && close()}
            destructive
            title={
              dialog?.kind === "delete-topic"
                ? `Delete “${dialog.topic.title}”?`
                : "Delete topic?"
            }
            description={
              dialog?.kind === "delete-topic" &&
              (dialog.topic.completed_sections > 0 ? (
                <p className="font-medium text-foreground">
                  {dialog.topic.completed_sections} of {sections} {sectionsWord}{" "}
                  have covered it; that progress is removed and their
                  percentages recalculated.
                </p>
              ) : (
                <p>No section has covered it yet.</p>
              ))
            }
            confirmLabel="Delete topic"
            isPending={deleteTopic.isPending}
            onConfirm={() => {
              if (dialog?.kind === "delete-topic")
                deleteTopic.mutate(dialog.topic.id, { onSuccess: close });
            }}
          />
          <CopyCurriculumDialog
            open={dialog?.kind === "copy"}
            onOpenChange={(o) => !o && close()}
            target={data.term}
            targetCoverage={data.coverage}
            terms={terms}
            grade={grade}
            course={course}
          />
        </>
      )}
    </div>
  );
}

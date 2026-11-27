import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type AcademicTerm,
  type BlueprintTopic,
  type BlueprintUnit,
  type CurriculumCoverage,
  type SyllabusTerm,
  type TopicDetailsPayload,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { LIMITS, syllabusKeys } from "../lib";

function Field({
  id,
  label,
  hint,
  children,
}: {
  id: string;
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <div className="min-w-0 space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
}

function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  submitLabel,
  isPending,
  canSubmit,
  onSubmit,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  submitLabel: string;
  isPending: boolean;
  canSubmit: boolean;
  onSubmit: () => void;
  children: ReactNode;
}) {
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit && !isPending) onSubmit();
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={submit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {children}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={isPending || !canSubmit}>
              {isPending ? "Saving…" : submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Adds a chapter to a course's blueprint, or renames one. */
export function UnitDialog({
  open,
  onOpenChange,
  unit,
  context,
  isPending,
  onSubmit,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The chapter being edited; none to add one. */
  unit?: BlueprintUnit;
  /** "Mathematics · Grade 10" */
  context: string;
  isPending: boolean;
  onSubmit: (values: { title: string; description: string }) => void;
}) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  useEffect(() => {
    if (!open) return;
    setTitle(unit?.title ?? "");
    setDescription(unit?.description ?? "");
  }, [open, unit]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={unit ? "Edit chapter" : "Add chapter"}
      description={
        unit
          ? `Changes reach every section of ${context} at once.`
          : `The chapter goes last in ${context}; every section of the grade follows it.`
      }
      submitLabel={unit ? "Save chapter" : "Add chapter"}
      isPending={isPending}
      canSubmit={title.trim() !== ""}
      onSubmit={() =>
        onSubmit({ title: title.trim(), description: description.trim() })
      }
    >
      <Field id="unit-title" label="Title">
        <Input
          id="unit-title"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          maxLength={LIMITS.unitTitle}
          placeholder="e.g. Quadratic Equations"
          autoFocus
          required
        />
      </Field>
      <Field id="unit-description" label="Description (optional)">
        <Textarea
          id="unit-description"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          maxLength={LIMITS.description}
          rows={3}
          placeholder="What the chapter covers"
        />
      </Field>
    </FormDialog>
  );
}

/** Adds a topic to a chapter, or edits one. */
export function TopicDialog({
  open,
  onOpenChange,
  topic,
  unitTitle,
  term,
  isPending,
  onSubmit,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  topic?: BlueprintTopic;
  unitTitle: string;
  /** Target dates must fall inside it. */
  term: SyllabusTerm;
  isPending: boolean;
  onSubmit: (values: TopicDetailsPayload) => void;
}) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [periods, setPeriods] = useState("1");
  const [targetDate, setTargetDate] = useState("");
  useEffect(() => {
    if (!open) return;
    setTitle(topic?.title ?? "");
    setDescription(topic?.description ?? "");
    setPeriods(String(topic?.estimated_periods ?? 1));
    setTargetDate(topic?.target_date ?? "");
  }, [open, topic]);

  const n = Number(periods);
  const periodsOk =
    Number.isInteger(n) && n >= LIMITS.minPeriods && n <= LIMITS.maxPeriods;
  const dateOk =
    targetDate === "" ||
    (targetDate >= term.start_date && targetDate <= term.end_date);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={topic ? "Edit topic" : "Add topic"}
      description={`${topic ? "In" : "Goes last in"} “${unitTitle}”.`}
      submitLabel={topic ? "Save topic" : "Add topic"}
      isPending={isPending}
      canSubmit={title.trim() !== "" && periodsOk && dateOk}
      onSubmit={() =>
        onSubmit({
          title: title.trim(),
          description: description.trim(),
          estimated_periods: n,
          target_date: targetDate || null,
        })
      }
    >
      <Field id="topic-title" label="Title">
        <Input
          id="topic-title"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          maxLength={LIMITS.topicTitle}
          placeholder="e.g. Nature of Roots and the Discriminant"
          autoFocus
          required
        />
      </Field>
      <Field id="topic-description" label="Description (optional)">
        <Textarea
          id="topic-description"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          maxLength={LIMITS.description}
          rows={2}
        />
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          id="topic-periods"
          label="Estimated periods"
          hint={
            periodsOk
              ? "Weights the topic in every completion percentage."
              : `A whole number from ${LIMITS.minPeriods} to ${LIMITS.maxPeriods}.`
          }
        >
          <Input
            id="topic-periods"
            type="number"
            inputMode="numeric"
            min={LIMITS.minPeriods}
            max={LIMITS.maxPeriods}
            step={1}
            value={periods}
            onChange={(e) => setPeriods(e.target.value)}
            aria-invalid={!periodsOk}
          />
        </Field>
        <Field
          id="topic-target"
          label="Target date (optional)"
          hint={dateOk ? undefined : `Must fall within ${term.name}.`}
        >
          <div className="flex gap-2">
            <Input
              id="topic-target"
              type="date"
              min={term.start_date}
              max={term.end_date}
              value={targetDate}
              onChange={(e) => setTargetDate(e.target.value)}
              aria-invalid={!dateOk}
            />
            {targetDate && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setTargetDate("")}
              >
                Clear
              </Button>
            )}
          </div>
        </Field>
      </div>
    </FormDialog>
  );
}

type CopyScope = "term" | "grade" | "course";

/**
 * Copies another term's blueprints into this one. Courses this term already
 * has chapters for are skipped, so nothing here is ever overwritten.
 */
export function CopyCurriculumDialog({
  open,
  onOpenChange,
  target,
  targetCoverage,
  terms,
  grade,
  course,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  target: SyllabusTerm;
  targetCoverage: CurriculumCoverage[];
  terms: AcademicTerm[];
  grade?: { id: number; name: string };
  course?: { id: number; name: string };
}) {
  const { user } = useAuth();
  const qc = useQueryClient();
  const sources = terms.filter((t) => t.id !== target.id);
  const [sourceId, setSourceId] = useState<number | undefined>();
  const [scope, setScope] = useState<CopyScope>("course");
  // On opening: the latest term before this one (terms come newest first), as
  // the likeliest source, and the narrowest scope the page is showing
  const defaultSource = (
    sources.find((t) => t.start_date < target.start_date) ?? sources[0]
  )?.id;
  const defaultScope: CopyScope = course ? "course" : grade ? "grade" : "term";
  useEffect(() => {
    if (!open) return;
    setSourceId(defaultSource);
    setScope(defaultScope);
  }, [open, defaultSource, defaultScope]);

  const source = useQuery({
    queryKey: syllabusKeys.curriculum(
      user.institution_id,
      sourceId,
      undefined,
      undefined,
    ),
    queryFn: () => api.getCurriculum({ term_id: sourceId }),
    enabled: open && sourceId !== undefined,
  });
  const inScope = (c: CurriculumCoverage) =>
    scope === "term" ||
    (c.grade_id === grade?.id &&
      (scope === "grade" || c.course_id === course?.id));
  const present = new Set(
    targetCoverage.map((c) => `${c.grade_id}:${c.course_id}`),
  );
  const preview = (source.data?.coverage ?? []).filter(inScope);
  const copying = preview.filter(
    (c) => !present.has(`${c.grade_id}:${c.course_id}`),
  );

  const copy = useMutation({
    mutationFn: () =>
      api.copyCurriculum({
        source_term_id: sourceId!,
        target_term_id: target.id,
        grade_id: scope === "term" ? null : grade?.id,
        course_id: scope === "course" ? course?.id : null,
      }),
    onSuccess: async (res) => {
      await qc.invalidateQueries({ queryKey: syllabusKeys.all });
      const skipped = res.skipped_courses.length
        ? ` · ${res.skipped_courses.length} skipped (already had chapters)`
        : "";
      toast.success(
        res.copied_units
          ? `Copied ${res.copied_units} chapters and ${res.copied_topics} topics${skipped}`
          : `Nothing to copy${skipped}`,
      );
      onOpenChange(false);
    },
    onError: (err) =>
      toast.error("Could not copy the curriculum", {
        description: apiErrorMessage(err),
      }),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Copy from another term</DialogTitle>
          <DialogDescription>
            Reuse a previous plan in {target.name}. Courses that already have
            chapters here are skipped, never merged or overwritten; target dates
            move with the term.
          </DialogDescription>
        </DialogHeader>

        {sources.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            There is no other term to copy from yet.
          </p>
        ) : (
          <div className="space-y-4">
            <Field id="copy-source" label="Copy from">
              <Select
                value={sourceId !== undefined ? String(sourceId) : undefined}
                onValueChange={(v) => setSourceId(Number(v))}
              >
                <SelectTrigger id="copy-source">
                  <SelectValue placeholder="Choose a term" />
                </SelectTrigger>
                <SelectContent>
                  {sources.map((t) => (
                    <SelectItem key={t.id} value={String(t.id)}>
                      {t.name}
                      {t.status === "archived" ? " · archived" : ""}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <div className="space-y-2">
              <Label>What to copy</Label>
              <RadioGroup
                value={scope}
                onValueChange={(v) => setScope(v as CopyScope)}
              >
                {course && grade && (
                  <ScopeOption
                    value="course"
                    label={`${course.name} for ${grade.name}`}
                  />
                )}
                {grade && (
                  <ScopeOption
                    value="grade"
                    label={`Every course of ${grade.name}`}
                  />
                )}
                <ScopeOption value="term" label="Every grade and course" />
              </RadioGroup>
            </div>
            <div className="rounded-lg border border-border/60">
              <p className="border-b border-border/60 px-3 py-2 text-xs font-medium text-muted-foreground">
                {source.isLoading
                  ? "Checking the source term…"
                  : `${copying.length} of ${preview.length} blueprints will be copied`}
              </p>
              <ul className="max-h-56 divide-y divide-border/60 overflow-y-auto">
                {source.isLoading ? (
                  <li className="p-3">
                    <Skeleton className="h-5 w-2/3" />
                  </li>
                ) : preview.length === 0 ? (
                  <li className="px-3 py-4 text-sm text-muted-foreground">
                    The source term has no chapters here.
                  </li>
                ) : (
                  preview.map((c) => {
                    const skipped = present.has(`${c.grade_id}:${c.course_id}`);
                    return (
                      <li
                        key={`${c.grade_id}:${c.course_id}`}
                        className="flex items-center justify-between gap-3 px-3 py-2 text-sm"
                      >
                        <span className="min-w-0">
                          <span className="font-medium">{c.grade_name}</span> ·{" "}
                          {c.course_name}
                          <span className="block text-xs text-muted-foreground">
                            {c.unit_count} chapters · {c.topic_count} topics
                          </span>
                        </span>
                        <Badge
                          variant={skipped ? "outline" : "secondary"}
                          className="shrink-0 font-normal"
                        >
                          {skipped ? "Skipped: has chapters" : "Will be copied"}
                        </Badge>
                      </li>
                    );
                  })
                )}
              </ul>
            </div>
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            disabled={
              sourceId === undefined || copy.isPending || copying.length === 0
            }
            onClick={() => copy.mutate()}
          >
            {copy.isPending ? "Copying…" : "Copy curriculum"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ScopeOption({ value, label }: { value: CopyScope; label: string }) {
  const id = `copy-scope-${value}`;
  return (
    <div className="flex items-center gap-2">
      <RadioGroupItem value={value} id={id} />
      <Label htmlFor={id} className="font-normal">
        {label}
      </Label>
    </div>
  );
}

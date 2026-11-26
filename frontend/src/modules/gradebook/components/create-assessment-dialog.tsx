import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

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
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  api,
  apiErrorMessage,
  type AssessmentType,
  type GradebookClass,
  type GradebookClassesResponse,
  type GradebookRoster,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { toISODate } from "@/modules/timetable/lib";
import { ASSESSMENT_TYPES, rosterQueryKey, sectionLabel } from "../lib";

// A stable empty list, so hooks depending on it do not rerun every render
const NO_SECTIONS: GradebookClass[] = [];

// A target is one section ("s:12") or every section of a grade ("g:3")
function parseTarget(value: string) {
  const [kind, id] = value.split(":");
  return { kind, id: Number(id) };
}

interface Form {
  target: string;
  courseId: string;
  title: string;
  type: AssessmentType;
  date: string;
  total: string;
  passing: string;
  weight: string;
}

function blankForm(target = ""): Form {
  return {
    target,
    courseId: "",
    title: "",
    type: "exam",
    date: toISODate(new Date()),
    total: "100",
    passing: "40",
    weight: "100",
  };
}

/** Sets a new assessment, then hands its empty gradebook back to open for marking. */
export function CreateAssessmentDialog({
  open,
  onOpenChange,
  classes,
  defaultSectionId,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  classes: GradebookClassesResponse | undefined;
  defaultSectionId?: number;
  onCreated: (assessmentId: number) => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [form, setForm] = useState<Form>(blankForm());
  const set = (patch: Partial<Form>) => setForm((f) => ({ ...f, ...patch }));

  const sections = classes?.sections ?? NO_SECTIONS;
  const grades = useMemo(() => {
    const seen = new Map<number, string>();
    for (const s of sections) seen.set(s.grade_id, s.grade_name);
    return [...seen].map(([id, name]) => ({ id, name }));
  }, [sections]);

  // Start afresh each time the dialog opens, and only then, so a refetch never wipes the form
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) {
      const first = defaultSectionId ?? sections[0]?.section_id;
      setForm(blankForm(first !== undefined ? `s:${first}` : ""));
    }
  }

  // The courses on offer: the section's, or any section's of the grade
  const target = useMemo(
    () => (form.target ? parseTarget(form.target) : null),
    [form.target],
  );
  const courses = useMemo(() => {
    if (!target) return [];
    const pool =
      target.kind === "s"
        ? sections.filter((s) => s.section_id === target.id)
        : sections.filter((s) => s.grade_id === target.id);
    const seen = new Map<number, { id: number; name: string; code: string }>();
    for (const s of pool) for (const c of s.courses) seen.set(c.id, c);
    return [...seen.values()].sort((a, b) => a.name.localeCompare(b.name));
  }, [target, sections]);

  // Keep the course one the chosen class offers
  useEffect(() => {
    if (!courses.some((c) => String(c.id) === form.courseId)) {
      setForm((f) => ({
        ...f,
        courseId: courses[0] ? String(courses[0].id) : "",
      }));
    }
  }, [courses, form.courseId]);

  const total = Number(form.total);
  const passing = Number(form.passing);
  const weight = Number(form.weight);
  const problem = !classes
    ? "Loading classes…"
    : !target
      ? "Choose a class"
      : !form.courseId
        ? "Choose a course"
        : !form.title.trim()
          ? "Give the assessment a title"
          : !(total > 0 && total <= 999.99)
            ? "Total marks must be between 0 and 999.99"
            : !(passing >= 0 && passing <= total)
              ? "Passing marks must be between 0 and the total"
              : !(weight > 0 && weight <= 100)
                ? "Weight must be between 0 and 100%"
                : !form.date
                  ? "Choose a date"
                  : null;

  const create = useMutation({
    mutationFn: () => {
      const t = parseTarget(form.target);
      const section =
        t.kind === "s"
          ? sections.find((s) => s.section_id === t.id)
          : undefined;
      return api.createAssessment({
        academic_term_id: classes!.term.id,
        grade_id: section ? section.grade_id : t.id,
        section_id: section ? section.section_id : null,
        course_id: Number(form.courseId),
        title: form.title.trim(),
        assessment_type: form.type,
        total_marks: total,
        passing_marks: passing,
        weight_percentage: weight,
        assessment_date: form.date,
      });
    },
    onSuccess: async (roster: GradebookRoster) => {
      queryClient.setQueryData(
        rosterQueryKey(user.institution_id, roster.assessment.id),
        roster,
      );
      toast.success("Assessment created", {
        description: `${roster.assessment.title} is ready for marks.`,
      });
      await queryClient.invalidateQueries({
        queryKey: ["gradebook", "assessments"],
      });
      onOpenChange(false);
      onCreated(roster.assessment.id);
    },
    onError: (err) => {
      toast.error("Could not create assessment", {
        description: apiErrorMessage(err),
      });
    },
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!problem) create.mutate();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <form onSubmit={submit} className="space-y-5">
          <DialogHeader>
            <DialogTitle>New assessment</DialogTitle>
            <DialogDescription>
              {classes ? `${classes.term.name} · ` : ""}Set an exam, test or
              project, then enter its marks in the gradebook.
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>Class</Label>
              <Select
                value={form.target}
                onValueChange={(v) => set({ target: v })}
              >
                <SelectTrigger>
                  <SelectValue
                    placeholder={
                      sections.length
                        ? "Choose a class"
                        : "No classes to assess"
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectLabel>Sections</SelectLabel>
                    {sections.map((s) => (
                      <SelectItem
                        key={s.section_id}
                        value={`s:${s.section_id}`}
                      >
                        {sectionLabel(s.class_name, s.section_name)}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                  <SelectGroup>
                    <SelectLabel>Whole grade</SelectLabel>
                    {grades.map((g) => (
                      <SelectItem key={g.id} value={`g:${g.id}`}>
                        {g.name} · all sections
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label>Course</Label>
              <Select
                value={form.courseId}
                onValueChange={(v) => set({ courseId: v })}
                disabled={courses.length === 0}
              >
                <SelectTrigger>
                  <SelectValue placeholder="No courses" />
                </SelectTrigger>
                <SelectContent>
                  {courses.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name} · {c.code}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="assessment-title">Title</Label>
              <Input
                id="assessment-title"
                value={form.title}
                maxLength={150}
                onChange={(e) => set({ title: e.target.value })}
                placeholder="e.g. Unit Test 3 — Quadratic Equations"
              />
            </div>
            <div className="space-y-1.5">
              <Label>Type</Label>
              <Select
                value={form.type}
                onValueChange={(v) => set({ type: v as AssessmentType })}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ASSESSMENT_TYPES.map((t) => (
                    <SelectItem key={t.value} value={t.value}>
                      {t.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="assessment-date">Date</Label>
              <Input
                id="assessment-date"
                type="date"
                value={form.date}
                onChange={(e) => set({ date: e.target.value })}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="assessment-total">Total marks</Label>
              <Input
                id="assessment-total"
                inputMode="decimal"
                value={form.total}
                onChange={(e) => set({ total: e.target.value })}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="assessment-passing">Passing marks</Label>
              <Input
                id="assessment-passing"
                inputMode="decimal"
                value={form.passing}
                onChange={(e) => set({ passing: e.target.value })}
              />
            </div>
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="assessment-weight">
                Weight in the subject's result (%)
              </Label>
              <Input
                id="assessment-weight"
                inputMode="decimal"
                value={form.weight}
                onChange={(e) => set({ weight: e.target.value })}
              />
              <p className="text-xs text-muted-foreground">
                A subject's percentage weighs each assessment by this; a unit
                test might count 15% and a final 40%.
              </p>
            </div>
          </div>

          <DialogFooter className="gap-2 sm:items-center sm:justify-between">
            <p className="text-xs text-muted-foreground">{problem ?? ""}</p>
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={!!problem || create.isPending}>
                {create.isPending ? "Creating…" : "Create & enter marks"}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

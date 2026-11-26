import { useState, type FormEvent } from "react";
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
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  api,
  apiErrorMessage,
  type Assessment,
  type AssessmentType,
  type GradebookRoster,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  ASSESSMENT_TYPES,
  formatMarks,
  rosterQueryKey,
  sectionLabel,
} from "../lib";

interface Form {
  title: string;
  type: AssessmentType;
  date: string;
  total: string;
  passing: string;
  weight: string;
}

function formOf(a: Assessment): Form {
  return {
    title: a.title,
    type: a.assessment_type,
    date: a.assessment_date,
    total: formatMarks(a.total_marks),
    passing: formatMarks(a.passing_marks),
    weight: formatMarks(a.weight_percentage),
  };
}

/**
 * Changes an assessment's title, type, date, marks and weight. Its class and
 * course stay fixed, as its results belong to them.
 */
export function EditAssessmentDialog({
  assessment,
  onOpenChange,
}: {
  assessment: Assessment | null;
  onOpenChange: (open: boolean) => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const open = assessment !== null;
  const [current, setCurrent] = useState(assessment);
  const [form, setForm] = useState(assessment && formOf(assessment));
  const set = (patch: Partial<Form>) =>
    setForm((f) => (f ? { ...f, ...patch } : f));

  // Start afresh each time the dialog opens, and only then, so a refetch never
  // wipes the form; what was open stays shown while the dialog closes
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (assessment) {
      setCurrent(assessment);
      setForm(formOf(assessment));
    }
  }

  const total = Number(form?.total);
  const passing = Number(form?.passing);
  const weight = Number(form?.weight);
  const problem = !form
    ? null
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

  const update = useMutation({
    mutationFn: () =>
      api.updateAssessment(current!.id, {
        title: form!.title.trim(),
        assessment_type: form!.type,
        total_marks: total,
        passing_marks: passing,
        weight_percentage: weight,
        assessment_date: form!.date,
      }),
    onSuccess: async (roster: GradebookRoster) => {
      queryClient.setQueryData(
        rosterQueryKey(user.institution_id, roster.assessment.id),
        roster,
      );
      toast.success("Assessment updated", {
        description: `${roster.assessment.title} has been saved.`,
      });
      onOpenChange(false);
      // A new total or weight changes grades, report cards and analytics
      await queryClient.invalidateQueries({
        queryKey: ["gradebook"],
        predicate: (q) => q.queryKey[1] !== "roster",
      });
    },
    onError: (err) => {
      toast.error("Could not update assessment", {
        description: apiErrorMessage(err),
      });
    },
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!problem) update.mutate();
  };

  const a = current;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        {a && form && (
          <form onSubmit={submit} className="space-y-5">
            <DialogHeader>
              <DialogTitle>Edit assessment</DialogTitle>
              <DialogDescription>
                {a.course_name} ·{" "}
                {a.section_id
                  ? sectionLabel(a.class_name, a.section_name)
                  : `${a.grade_name} (all sections)`}
                {a.graded_count > 0
                  ? " · The total cannot go below marks already entered; grades follow a new total."
                  : ""}
              </DialogDescription>
            </DialogHeader>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor="edit-assessment-title">Title</Label>
                <Input
                  id="edit-assessment-title"
                  value={form.title}
                  maxLength={150}
                  onChange={(e) => set({ title: e.target.value })}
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
                <Label htmlFor="edit-assessment-date">Date</Label>
                <Input
                  id="edit-assessment-date"
                  type="date"
                  value={form.date}
                  onChange={(e) => set({ date: e.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="edit-assessment-total">Total marks</Label>
                <Input
                  id="edit-assessment-total"
                  inputMode="decimal"
                  value={form.total}
                  onChange={(e) => set({ total: e.target.value })}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="edit-assessment-passing">Passing marks</Label>
                <Input
                  id="edit-assessment-passing"
                  inputMode="decimal"
                  value={form.passing}
                  onChange={(e) => set({ passing: e.target.value })}
                />
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor="edit-assessment-weight">
                  Weight in the subject's result (%)
                </Label>
                <Input
                  id="edit-assessment-weight"
                  inputMode="decimal"
                  value={form.weight}
                  onChange={(e) => set({ weight: e.target.value })}
                />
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
                <Button type="submit" disabled={!!problem || update.isPending}>
                  {update.isPending ? "Saving…" : "Save changes"}
                </Button>
              </div>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

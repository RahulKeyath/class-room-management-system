import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  CheckCircle2,
  EyeOff,
  Hourglass,
  RotateCcw,
  Save,
  Search,
  Send,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type Assessment,
  type GradebookRoster,
  type GradebookRosterStudent,
  type MarkEntryItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  EXCUSED_HINT,
  GRADE_ABSENT,
  GRADE_EXCUSED,
  deriveGrade,
  formatDate,
  formatMarks,
  formatPct,
  rosterQueryKey,
  sectionLabel,
  typeLabel,
} from "../lib";
import { GradePill } from "./report-card";

const MAX_REMARKS = 255;

// One row as typed: marks stay text so a half-typed "12." is not lost
interface Draft {
  marks: string;
  absent: boolean;
  excused: boolean; // only when absent
  remarks: string;
}

function savedDraft(s: GradebookRosterStudent): Draft {
  return {
    marks: s.marks_obtained === null ? "" : formatMarks(s.marks_obtained),
    absent: s.is_absent,
    excused: s.is_excused,
    remarks: s.remarks,
  };
}

function sameDraft(a: Draft, b: Draft) {
  return (
    a.absent === b.absent &&
    a.excused === b.excused &&
    a.remarks.trim() === b.remarks.trim() &&
    (a.marks.trim() === b.marks.trim() ||
      (a.marks.trim() !== "" && Number(a.marks) === Number(b.marks)))
  );
}

// The problem with a row's marks, if any
function marksError(d: Draft, total: number) {
  if (d.absent || d.marks.trim() === "") return null;
  const v = Number(d.marks);
  if (!Number.isFinite(v)) return "Not a number";
  if (v < 0) return "Cannot be negative";
  if (v > total) return `Out of ${formatMarks(total)}`;
  return null;
}

/**
 * Where an assessment's results stand with students and parents: hidden as a
 * draft, withheld while being graded, or published.
 */
function ReleaseStatus({
  assessment,
  missing,
}: {
  assessment: Assessment;
  missing: number;
}) {
  const [Icon, tone, text] =
    assessment.status === "completed"
      ? [
          CheckCircle2,
          "border-emerald-500/30 bg-emerald-500/10 text-emerald-900 dark:text-emerald-200",
          "Results published · students and parents see their marks, and changes you save reach them straight away.",
        ]
      : assessment.status === "draft"
        ? [
            EyeOff,
            "border-border bg-muted/50 text-muted-foreground",
            "Draft · hidden from students and parents. Publish the results once every student is graded.",
          ]
        : missing > 0
          ? [
              Hourglass,
              "border-amber-500/30 bg-amber-500/10 text-amber-900 dark:text-amber-200",
              `Grading in progress · students see “results pending” until you publish. ${missing} student${missing === 1 ? " still needs" : "s still need"} marks or an absence.`,
            ]
          : [
              Send,
              "border-primary/30 bg-primary/5 text-foreground",
              "Every student has a result · publish to release the marks to students and parents.",
            ];
  return (
    <p
      className={cn(
        "flex items-start gap-2 rounded-lg border px-3 py-2 text-sm",
        tone,
      )}
    >
      <Icon className="mt-0.5 h-4 w-4 shrink-0" />
      {text}
    </p>
  );
}

function Metric({
  label,
  value,
  tone,
}: {
  label: string;
  value: string;
  tone?: string;
}) {
  return (
    <div className="rounded-lg border border-border/70 bg-muted/30 px-3 py-2">
      <p className="text-[11px] text-muted-foreground">{label}</p>
      <p className={cn("text-base font-semibold tabular-nums", tone)}>
        {value}
      </p>
    </div>
  );
}

/**
 * The spreadsheet a teacher enters an assessment's marks in. Grades and class
 * metrics update as marks are typed; Enter or the arrow keys move between rows,
 * and only rows that changed are saved.
 */
export function MarksEntryDialog({
  assessmentId,
  open,
  onOpenChange,
}: {
  assessmentId: number | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [drafts, setDrafts] = useState<Record<number, Draft>>({});
  const [filter, setFilter] = useState("");
  const [confirmingPublish, setConfirmingPublish] = useState(false);
  // Marks inputs by student, so a search filter never points a key at the wrong row
  const inputs = useRef(new Map<number, HTMLInputElement>());

  const queryKey = rosterQueryKey(user.institution_id, assessmentId ?? 0);
  const roster = useQuery({
    queryKey,
    queryFn: () => api.getGradebookRoster(assessmentId!),
    enabled: open && assessmentId !== null,
  });

  // Start from what is saved whenever a roster arrives or is reopened
  useEffect(() => {
    if (!roster.data) return;
    setDrafts(
      Object.fromEntries(
        roster.data.students.map((s) => [s.student_id, savedDraft(s)]),
      ),
    );
  }, [roster.data]);
  useEffect(() => {
    if (open) setFilter("");
  }, [open]);

  const data = roster.data;
  const total = data?.assessment.total_marks ?? 0;
  const passing = data?.assessment.passing_marks ?? 0;

  const changed = useMemo(
    () =>
      data?.students.filter(
        (s) =>
          drafts[s.student_id] &&
          !sameDraft(drafts[s.student_id], savedDraft(s)),
      ) ?? [],
    [data, drafts],
  );
  const invalid = data?.students.some((s) => {
    const d = drafts[s.student_id];
    return d && (marksError(d, total) || d.remarks.trim().length > MAX_REMARKS);
  });

  // Metrics as the sheet now stands, saved or not
  const live = useMemo(() => {
    let graded = 0,
      absent = 0,
      excused = 0,
      passed = 0,
      sum = 0;
    let hi = -Infinity,
      lo = Infinity;
    for (const s of data?.students ?? []) {
      const d = drafts[s.student_id];
      if (!d) continue;
      if (d.absent) {
        absent++;
        if (d.excused) excused++;
        continue;
      }
      if (d.marks.trim() === "" || marksError(d, total)) continue;
      const v = Number(d.marks);
      const pct = (v / total) * 100;
      graded++;
      sum += pct;
      hi = Math.max(hi, pct);
      lo = Math.min(lo, pct);
      if (v >= passing) passed++;
    }
    const r = (x: number) => Math.round(x * 10) / 10;
    return {
      graded,
      absent,
      excused,
      pending: (data?.students.length ?? 0) - graded - absent,
      average: graded ? r(sum / graded) : null,
      highest: graded ? r(hi) : null,
      lowest: graded ? r(lo) : null,
      passRate: graded ? r((passed / graded) * 100) : null,
    };
  }, [data, drafts, total, passing]);

  const save = useMutation({
    mutationFn: () => {
      const marks: MarkEntryItem[] = changed.map((s) => {
        const d = drafts[s.student_id];
        return {
          student_id: s.student_id,
          is_absent: d.absent,
          is_excused: d.absent && d.excused,
          marks_obtained:
            d.absent || d.marks.trim() === "" ? null : Number(d.marks),
          remarks: d.remarks.trim(),
        };
      });
      return api.saveAssessmentMarks({ assessment_id: assessmentId!, marks });
    },
    onSuccess: async (resp) => {
      queryClient.setQueryData<GradebookRoster>(queryKey, resp.roster);
      toast.success("Marks saved", {
        description: `${resp.saved} result${resp.saved === 1 ? "" : "s"} recorded for ${resp.roster.assessment.title}.`,
      });
      // Lists, report cards and analytics all read the same results
      await queryClient.invalidateQueries({
        queryKey: ["gradebook"],
        predicate: (q) => q.queryKey[1] !== "roster",
      });
    },
    onError: (err) => {
      toast.error("Could not save marks", {
        description: apiErrorMessage(err),
      });
    },
  });

  const publish = useMutation({
    mutationFn: () => api.publishAssessmentResults(assessmentId!),
    onSuccess: async (roster) => {
      queryClient.setQueryData<GradebookRoster>(queryKey, roster);
      toast.success("Results published", {
        description: `Students and parents can now see their results for ${roster.assessment.title}.`,
      });
      await queryClient.invalidateQueries({
        queryKey: ["gradebook"],
        predicate: (q) => q.queryKey[1] !== "roster",
      });
    },
    onError: (err) => {
      toast.error("Could not publish the results", {
        description: apiErrorMessage(err),
      });
    },
  });

  const update = (id: number, patch: Partial<Draft>) =>
    setDrafts((prev) => ({ ...prev, [id]: { ...prev[id], ...patch } }));

  const close = (next: boolean) => {
    if (!next && changed.length > 0 && !save.isPending) {
      if (!window.confirm("Discard unsaved marks?")) return;
    }
    onOpenChange(next);
  };

  const q = filter.trim().toLowerCase();
  const rows =
    data?.students.filter(
      (s) =>
        !q ||
        s.full_name.toLowerCase().includes(q) ||
        s.roll_number.toLowerCase() === q ||
        s.admission_number.toLowerCase().includes(q),
    ) ?? [];

  // Moves to the next (or previous) student shown whose marks can be typed,
  // stepping over absent students, whose inputs are disabled
  const move = (e: KeyboardEvent<HTMLInputElement>, studentId: number) => {
    const step =
      e.key === "ArrowUp"
        ? -1
        : e.key === "ArrowDown" || e.key === "Enter"
          ? 1
          : 0;
    if (!step) return;
    e.preventDefault();
    const from = rows.findIndex((s) => s.student_id === studentId);
    for (let i = from + step; i >= 0 && i < rows.length; i += step) {
      const s = rows[i];
      if ((drafts[s.student_id] ?? savedDraft(s)).absent) continue;
      const next = inputs.current.get(s.student_id);
      if (!next) continue;
      next.focus();
      next.select();
      return;
    }
  };

  const a = data?.assessment;
  // Release goes by what is saved, so unsaved marks must be saved first
  const missing = data?.metrics.pending ?? 0;
  const publishBlocker = !data
    ? "Loading…"
    : a?.status === "completed"
      ? "The results are already published"
      : data.students.length === 0
        ? "No students are on this assessment"
        : changed.length > 0
          ? "Save your changes first"
          : missing > 0
            ? `${missing} student${missing === 1 ? " still needs" : "s still need"} marks or an absence`
            : null;

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="flex max-h-[92vh] flex-col gap-4 sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>{a ? a.title : "Gradebook"}</DialogTitle>
          <DialogDescription>
            {a
              ? `${a.course_name} · ${a.section_id ? sectionLabel(a.class_name, a.section_name) : `${a.grade_name} (all sections)`} · ${typeLabel(a.assessment_type)} · ${formatDate(a.assessment_date)} · out of ${formatMarks(a.total_marks)}, pass ${formatMarks(a.passing_marks)}`
              : "Loading the class list…"}
          </DialogDescription>
        </DialogHeader>

        {roster.error ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>Gradebook unavailable</AlertTitle>
            <AlertDescription>{apiErrorMessage(roster.error)}</AlertDescription>
          </Alert>
        ) : !data ? (
          <div className="space-y-2">
            <Skeleton className="h-16 w-full" />
            <Skeleton className="h-72 w-full" />
          </div>
        ) : (
          <>
            <ReleaseStatus assessment={data.assessment} missing={missing} />
            <div className="grid grid-cols-3 gap-2 sm:grid-cols-6">
              <Metric label="Average" value={formatPct(live.average)} />
              <Metric label="Highest" value={formatPct(live.highest)} />
              <Metric label="Lowest" value={formatPct(live.lowest)} />
              <Metric label="Passing rate" value={formatPct(live.passRate)} />
              <Metric
                label="Graded"
                value={`${live.graded + live.absent} / ${data.students.length}`}
              />
              <Metric
                label="Absent"
                value={
                  live.excused
                    ? `${live.absent} (${live.excused} excused)`
                    : String(live.absent)
                }
              />
            </div>

            <div className="flex items-center gap-2">
              <div className="relative flex-1">
                <Search className="absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder="Find a student by name, roll or admission number"
                  className="pl-8"
                />
              </div>
              {changed.length > 0 && (
                <Badge variant="secondary" className="shrink-0">
                  {changed.length} unsaved
                </Badge>
              )}
            </div>

            <div className="min-h-0 flex-1 overflow-auto rounded-lg border border-border">
              {data.students.length === 0 ? (
                <p className="py-12 text-center text-sm text-muted-foreground">
                  No active students are on this assessment's roster.
                </p>
              ) : (
                <table className="w-full text-sm">
                  <thead className="sticky top-0 z-10 bg-muted/90 text-xs text-muted-foreground backdrop-blur">
                    <tr className="text-left">
                      <th className="w-14 px-3 py-2 font-medium">Roll</th>
                      <th className="px-3 py-2 font-medium">Student</th>
                      <th className="w-32 px-3 py-2 font-medium">
                        Marks / {formatMarks(total)}
                      </th>
                      <th className="w-16 px-2 py-2 text-center font-medium">
                        Absent
                      </th>
                      <th
                        className="w-16 px-2 py-2 text-center font-medium"
                        title={EXCUSED_HINT}
                      >
                        Excused
                      </th>
                      <th className="w-16 px-3 py-2 font-medium">Grade</th>
                      <th className="px-3 py-2 font-medium">Remarks</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((s) => {
                      const d = drafts[s.student_id] ?? savedDraft(s);
                      const err = marksError(d, total);
                      const grade = d.absent
                        ? d.excused
                          ? GRADE_EXCUSED
                          : GRADE_ABSENT
                        : d.marks.trim() === "" || err
                          ? ""
                          : deriveGrade(Number(d.marks), total);
                      const dirty = !sameDraft(d, savedDraft(s));
                      return (
                        <tr
                          key={s.student_id}
                          className={cn(
                            "border-t border-border/60",
                            dirty && "bg-primary/5",
                          )}
                        >
                          <td className="px-3 py-1.5 font-mono text-xs text-muted-foreground">
                            {s.roll_number || "—"}
                          </td>
                          <td className="px-3 py-1.5">
                            <p className="font-medium leading-tight">
                              {s.full_name}
                            </p>
                            <p className="text-xs text-muted-foreground">
                              {s.admission_number}
                              {data.assessment.section_id === null &&
                              s.class_name
                                ? ` · ${s.class_name}`
                                : ""}
                            </p>
                          </td>
                          <td className="px-3 py-1.5">
                            <Input
                              ref={(el) => {
                                if (el) inputs.current.set(s.student_id, el);
                                else inputs.current.delete(s.student_id);
                              }}
                              inputMode="decimal"
                              value={d.absent ? "" : d.marks}
                              disabled={d.absent}
                              placeholder={d.absent ? "AB" : "—"}
                              onChange={(e) =>
                                update(s.student_id, { marks: e.target.value })
                              }
                              onKeyDown={(e) => move(e, s.student_id)}
                              onFocus={(e) => e.target.select()}
                              aria-label={`Marks for ${s.full_name}`}
                              aria-invalid={!!err}
                              title={err ?? undefined}
                              className={cn(
                                "h-8 text-right tabular-nums",
                                err &&
                                  "border-destructive focus-visible:ring-destructive/30",
                              )}
                            />
                            {err && (
                              <p className="mt-0.5 text-[11px] text-destructive">
                                {err}
                              </p>
                            )}
                          </td>
                          <td className="px-2 py-1.5 text-center">
                            <Checkbox
                              checked={d.absent}
                              onCheckedChange={(v) =>
                                update(s.student_id, {
                                  absent: v === true,
                                  excused: v === true && d.excused,
                                  marks: v === true ? "" : d.marks,
                                })
                              }
                              aria-label={`${s.full_name} was absent`}
                            />
                          </td>
                          <td className="px-2 py-1.5 text-center">
                            <Checkbox
                              checked={d.absent && d.excused}
                              disabled={!d.absent}
                              onCheckedChange={(v) =>
                                update(s.student_id, { excused: v === true })
                              }
                              aria-label={`${s.full_name}'s absence is excused`}
                              title={
                                d.absent
                                  ? EXCUSED_HINT
                                  : "Mark the student absent first"
                              }
                            />
                          </td>
                          <td className="px-3 py-1.5">
                            <GradePill grade={grade} />
                          </td>
                          <td className="px-3 py-1.5">
                            <Input
                              value={d.remarks}
                              maxLength={MAX_REMARKS}
                              onChange={(e) =>
                                update(s.student_id, {
                                  remarks: e.target.value,
                                })
                              }
                              placeholder="Optional"
                              aria-label={`Remarks for ${s.full_name}`}
                              className="h-8"
                            />
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
            </div>
          </>
        )}

        <DialogFooter className="gap-2 sm:justify-between">
          <p className="text-xs text-muted-foreground">
            Press Enter or ↑ ↓ to move between students. Grades follow the
            standard scale; absent students score zero on report cards unless
            excused, and clearing a mark removes the result.
          </p>
          <div className="flex shrink-0 flex-wrap justify-end gap-2">
            <Button
              variant="outline"
              disabled={changed.length === 0 || save.isPending}
              onClick={() =>
                data &&
                setDrafts(
                  Object.fromEntries(
                    data.students.map((s) => [s.student_id, savedDraft(s)]),
                  ),
                )
              }
            >
              <RotateCcw className="mr-2 h-4 w-4" />
              Reset
            </Button>
            <Button
              disabled={changed.length === 0 || !!invalid || save.isPending}
              onClick={() => save.mutate()}
            >
              <Save className="mr-2 h-4 w-4" />
              {save.isPending
                ? "Saving…"
                : changed.length
                  ? `Save ${changed.length} result${changed.length === 1 ? "" : "s"}`
                  : "Save"}
            </Button>
            {a?.status !== "completed" && (
              // The wrapper carries the reason, as a disabled button gets no hover
              <span title={publishBlocker ?? undefined}>
                <Button
                  variant={publishBlocker ? "outline" : "default"}
                  disabled={!!publishBlocker || publish.isPending}
                  onClick={() => setConfirmingPublish(true)}
                >
                  <Send className="mr-2 h-4 w-4" />
                  {publish.isPending ? "Publishing…" : "Publish results"}
                </Button>
              </span>
            )}
          </div>
        </DialogFooter>
      </DialogContent>
      <AlertDialog open={confirmingPublish} onOpenChange={setConfirmingPublish}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Publish results to students & parents?
            </AlertDialogTitle>
            <AlertDialogDescription>
              {a && data
                ? `${data.students.length} student${data.students.length === 1 ? "" : "s"} will see their marks, grade and remarks for ${a.title}, and the results will count on report cards, class ranks and analytics. You can still correct marks afterwards; saved changes reach students straight away.`
                : ""}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Not yet</AlertDialogCancel>
            <AlertDialogAction onClick={() => publish.mutate()}>
              <Send className="mr-2 h-4 w-4" />
              Publish results
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Dialog>
  );
}

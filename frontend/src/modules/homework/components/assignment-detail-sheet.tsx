import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ClipboardCheck,
  Loader2,
  Pencil,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";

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
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type AssignmentDetail,
  type AssignmentItem,
  type AssignmentStatus,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { NOTIFICATIONS_KEY } from "@/modules/announcements/lib";
import {
  HOMEWORK_KEY,
  LEARNER_STATE_CLASSES,
  LEARNER_STATE_LABELS,
  MODE_LABELS,
  STATUS_ACTIONS,
  STATUS_CLASSES,
  STATUS_LABELS,
  STATUS_MOVES,
  TYPE_CLASSES,
  TYPE_LABELS,
  URGENCY_CLASSES,
  dueUrgency,
  formatDue,
  homeworkKeys,
  targetSummary,
} from "../lib";
import { AttachmentList } from "./attachments";
import { StudentSubmissionPanel } from "./student-submission-panel";

function Row({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex justify-between gap-4">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-right">{children}</dd>
    </div>
  );
}

function latePolicy(a: AssignmentItem): string {
  if (a.submission_mode === "no_submission") return "—";
  if (!a.allow_late_submissions) return "Not accepted after the due date";
  return a.late_cutoff_at
    ? `Accepted until ${formatDue(a.late_cutoff_at)}, marked late`
    : "Accepted, marked late";
}

/**
 * One assignment in full: when it is due and how soon, what to hand in and
 * how it is marked, its instructions and files. To a learner (or guardian)
 * it adds where they stand and the work itself (StudentSubmissionPanel); to
 * an account that may change it, reviewing submissions, editing, moving it
 * between draft, published, closed and archived, and deleting it while no
 * work has been handed in. Each is offered only where the API says
 * (can_edit, can_grade, can_delete).
 */
export function AssignmentDetailSheet({
  assignmentId,
  wardId,
  onClose,
  onEdit,
  onReview,
}: {
  assignmentId: number | null;
  wardId?: number;
  onClose: () => void;
  onEdit: (item: AssignmentItem) => void;
  onReview: (item: AssignmentItem) => void;
}) {
  const { user } = useAuth();
  const client = useQueryClient();
  const inst = user.institution_id;
  const [deleting, setDeleting] = useState(false);
  const key = homeworkKeys.detail(inst, assignmentId ?? 0, wardId);
  const detail = useQuery({
    queryKey: key,
    queryFn: () => api.getAssignment(assignmentId!, wardId),
    enabled: assignmentId !== null,
    retry: false,
    staleTime: 10_000,
  });
  const d = detail.data;
  const a = d?.assignment;

  const refresh = () => {
    void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
    void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
  };
  const status = useMutation({
    mutationFn: (next: AssignmentStatus) =>
      api.setAssignmentStatus(assignmentId!, next),
    onSuccess: (item) => {
      toast.success(`Assignment ${STATUS_LABELS[item.status].toLowerCase()}`);
      refresh();
    },
    onError: (err) =>
      toast.error("The status could not be changed", {
        description: apiErrorMessage(err),
      }),
  });
  const remove = useMutation({
    mutationFn: () => api.deleteAssignment(assignmentId!),
    onSuccess: () => {
      toast.success("Assignment deleted", {
        description: "Its notifications have been withdrawn.",
      });
      setDeleting(false);
      onClose();
      refresh();
    },
    onError: (err) =>
      toast.error("It could not be deleted", {
        description: apiErrorMessage(err),
      }),
  });

  const due = a ? dueUrgency(a) : null;
  const handedIn = a?.counts?.handed_in ?? 0;

  return (
    <Sheet
      open={assignmentId !== null}
      onOpenChange={(o) => {
        if (!o) {
          setDeleting(false);
          onClose();
        }
      }}
    >
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        {detail.isError ? (
          <div className="space-y-4 pt-6">
            <SheetHeader>
              <SheetTitle>Assignment</SheetTitle>
              <SheetDescription className="sr-only">
                The assignment could not be opened.
              </SheetDescription>
            </SheetHeader>
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertTitle>This assignment could not be opened</AlertTitle>
              <AlertDescription>
                {apiErrorMessage(detail.error)}
              </AlertDescription>
            </Alert>
          </div>
        ) : !a || !d ? (
          <div className="space-y-4 pt-6" aria-busy="true">
            <SheetHeader>
              <SheetTitle className="sr-only">
                Loading the assignment
              </SheetTitle>
              <SheetDescription className="sr-only">
                Its details are on their way.
              </SheetDescription>
            </SheetHeader>
            <Skeleton className="h-6 w-2/3" />
            <Skeleton className="h-24 w-full rounded-xl" />
            <Skeleton className="h-40 w-full rounded-xl" />
          </div>
        ) : (
          <div className="space-y-5">
            <SheetHeader className="space-y-2 pr-6 text-left">
              <div className="flex flex-wrap items-center gap-1.5">
                <span
                  className={cn(
                    "rounded-full border px-2 py-0.5 text-[11px] font-medium",
                    TYPE_CLASSES[a.assignment_type],
                  )}
                >
                  {TYPE_LABELS[a.assignment_type]}
                </span>
                {(a.can_edit || !d.learner) && (
                  <span
                    className={cn(
                      "rounded-full border px-2 py-0.5 text-[11px] font-medium",
                      STATUS_CLASSES[a.status],
                    )}
                  >
                    {STATUS_LABELS[a.status]}
                  </span>
                )}
                {a.learner_state && (
                  <span
                    className={cn(
                      "rounded-full border px-2 py-0.5 text-[11px] font-medium",
                      LEARNER_STATE_CLASSES[a.learner_state],
                    )}
                  >
                    {LEARNER_STATE_LABELS[a.learner_state]}
                  </span>
                )}
                {due && (
                  <span
                    className={cn(
                      "rounded-full border px-2 py-0.5 text-[11px] font-semibold",
                      URGENCY_CLASSES[due.tone],
                    )}
                  >
                    {due.label}
                  </span>
                )}
              </div>
              <SheetTitle className="break-words text-xl">{a.title}</SheetTitle>
              <SheetDescription>
                {a.course_name}
                {a.course_code && ` (${a.course_code})`}
                {a.created_by_name && ` · set by ${a.created_by_name}`}
              </SheetDescription>
            </SheetHeader>

            <dl className="space-y-2 rounded-2xl border p-4 text-sm">
              <Row label="Due">
                <time dateTime={a.due_at} className="tabular-nums">
                  {formatDue(a.due_at)}
                </time>
              </Row>
              <Row label="Hand in">{MODE_LABELS[a.submission_mode]}</Row>
              <Row label="Late work">{latePolicy(a)}</Row>
              <Row label="Marks">
                {a.max_marks !== null ? `Out of ${a.max_marks}` : "Not marked"}
              </Row>
              {a.targets.length > 0 && (
                <Row label="For">{targetSummary(a)}</Row>
              )}
              {a.counts && a.submission_mode !== "no_submission" && (
                <Row label="Handed in">
                  <span className="tabular-nums">
                    {a.counts.handed_in} · {a.counts.to_grade} to grade ·{" "}
                    {a.counts.late} late · {a.counts.graded} graded
                  </span>
                </Row>
              )}
            </dl>

            {a.instructions && (
              <section aria-label="Instructions" className="space-y-1.5">
                <h3 className="text-sm font-semibold">Instructions</h3>
                <p className="whitespace-pre-wrap break-words text-sm leading-relaxed">
                  {a.instructions}
                </p>
              </section>
            )}

            {a.attachments.length > 0 && (
              <section aria-label="Materials" className="space-y-1.5">
                <h3 className="text-sm font-semibold">Materials</h3>
                <AttachmentList attachments={a.attachments} />
              </section>
            )}

            {d.learner && (
              <StudentSubmissionPanel
                // Forgets anything half-written once the work it was for changes
                key={`${a.id}:${d.learner.student_id}:${d.submission?.updated_at ?? "none"}`}
                detail={d}
                onSaved={(next: AssignmentDetail) =>
                  client.setQueryData(key, next)
                }
              />
            )}

            {(a.can_grade || a.can_edit || a.can_delete) && (
              <div className="space-y-3 border-t pt-4">
                <div className="flex flex-wrap gap-2">
                  {a.can_grade &&
                    a.submission_mode !== "no_submission" &&
                    a.status !== "draft" && (
                      <Button
                        size="sm"
                        className="gap-1.5"
                        onClick={() => onReview(a)}
                      >
                        <ClipboardCheck className="h-4 w-4" /> Review
                        submissions
                      </Button>
                    )}
                  {a.can_edit && (
                    <Button
                      size="sm"
                      variant="outline"
                      className="gap-1.5"
                      onClick={() => onEdit(a)}
                    >
                      <Pencil className="h-4 w-4" /> Edit
                    </Button>
                  )}
                  {a.can_edit &&
                    STATUS_MOVES[a.status].map((next) => (
                      <Button
                        key={next}
                        size="sm"
                        variant="outline"
                        disabled={status.isPending}
                        onClick={() => status.mutate(next)}
                      >
                        {status.isPending && status.variables === next && (
                          <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
                        )}
                        {a.status === "closed" && next === "published"
                          ? "Reopen"
                          : a.status === "archived" && next === "published"
                            ? "Restore"
                            : STATUS_ACTIONS[next]}
                      </Button>
                    ))}
                  {a.can_delete && (
                    <Button
                      size="sm"
                      variant="ghost"
                      className="gap-1.5 text-destructive hover:text-destructive"
                      onClick={() => setDeleting(true)}
                    >
                      <Trash2 className="h-4 w-4" /> Delete
                    </Button>
                  )}
                </div>
                {a.can_delete && handedIn > 0 && (
                  <p className="text-xs text-muted-foreground">
                    Work has been handed in for it: archive it instead of
                    deleting.
                  </p>
                )}
              </div>
            )}
          </div>
        )}
      </SheetContent>

      <AlertDialog
        open={deleting}
        onOpenChange={(o) => !o && !remove.isPending && setDeleting(false)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this assignment?</AlertDialogTitle>
            <AlertDialogDescription>
              {a?.title} and its files are removed for good, and its
              notifications are withdrawn. An assignment with work handed in
              cannot be deleted: archive it instead.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={remove.isPending}>
              Keep it
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault();
                remove.mutate();
              }}
              disabled={remove.isPending}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {remove.isPending && (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              )}
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Sheet>
  );
}

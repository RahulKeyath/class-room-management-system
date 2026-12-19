import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  CheckCircle2,
  Info,
  Loader2,
  MessageSquareText,
  Pencil,
  Save,
  Send,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type AssignmentDetail,
  type SubmissionInput,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { cn } from "@/lib/utils";
import { localTime } from "@/modules/announcements/lib";
import {
  HOMEWORK_KEY,
  MAX_ATTACHMENTS,
  MAX_TEXT_RESPONSE,
  MAX_UPLOAD_BYTES,
  SUBMISSION_STATUS_LABELS,
  attachmentInputs,
  draftsFrom,
  marksLabel,
  type DraftAttachment,
} from "../lib";
import { handInProblem } from "../forms";
import { AttachmentEditor, AttachmentList } from "./attachments";

/**
 * Where the learner stands with an assignment, and (for the learner alone,
 * while the API allows: can_submit) the work itself: a written answer
 * and/or files and links, saved as a draft until handed in, and handed in
 * again after it is returned. A guardian, or anyone else the API does not
 * let hand in, sees the work and feedback only: no upload, draft or hand-in
 * control is rendered for them at all.
 */
export function StudentSubmissionPanel({
  detail,
  onSaved,
}: {
  detail: AssignmentDetail;
  onSaved: (next: AssignmentDetail) => void;
}) {
  const { permissions } = useAuth();
  const client = useQueryClient();
  const a = detail.assignment;
  const sub = detail.submission;
  const learner = detail.learner;
  const mode = a.submission_mode;
  // The API decides (can_submit); the grants and is_self only ever narrow it
  const mayHandIn =
    detail.can_submit &&
    learner?.is_self === true &&
    hasCapability(permissions, "submitHomework") &&
    mode !== "no_submission";
  const handedIn =
    sub !== null &&
    (sub.status === "submitted" ||
      sub.status === "resubmitted" ||
      sub.status === "returned");
  // Work already handed in is shown as it is until the learner chooses to
  // change it; a draft (or nothing yet) opens straight into the editor
  const [editing, setEditing] = useState(!handedIn);
  const [text, setText] = useState(sub?.text_response ?? "");
  const [drafts, setDrafts] = useState<DraftAttachment[]>(() =>
    draftsFrom(sub?.attachments ?? []),
  );
  const [error, setError] = useState<string | null>(null);

  const save = useMutation({
    mutationFn: (action: SubmissionInput["action"]) =>
      api.saveSubmission(a.id, {
        action,
        text_response: mode === "file_only" ? "" : text,
        attachments: mode === "text_only" ? [] : attachmentInputs(drafts),
      }),
    onSuccess: (next, action) => {
      setError(null);
      toast.success(action === "draft" ? "Draft saved" : "Handed in", {
        description:
          action === "draft"
            ? "Only you can see it until you hand it in."
            : next.submission?.is_late
              ? "It was handed in after the due date, and is marked late."
              : "Your teacher can now see it.",
      });
      onSaved(next);
      void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });

  const submit = (action: SubmissionInput["action"]) => {
    if (action === "submit") {
      const problem = handInProblem(mode, text, drafts);
      if (problem) {
        setError(problem);
        return;
      }
    } else if (drafts.some((d) => d.kind === "uploading")) {
      setError("Wait for the uploads to finish.");
      return;
    }
    setError(null);
    save.mutate(action);
  };

  const feedback =
    sub &&
    (sub.status === "returned" || sub.status === "graded") &&
    (sub.teacher_feedback || sub.marks_awarded !== null);
  const marks = marksLabel(sub?.marks_awarded, a.max_marks);
  const uploading = drafts.some((d) => d.kind === "uploading");

  return (
    <section
      aria-label={learner?.is_self ? "Your work" : "Submission"}
      className="space-y-4 rounded-2xl border bg-muted/20 p-4"
      data-testid="submission-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">
          {learner?.is_self
            ? "Your work"
            : learner
              ? `${learner.full_name}'s work`
              : "Submission"}
        </h3>
        {sub && (
          <span
            className={cn(
              "rounded-full border px-2 py-0.5 text-[11px] font-medium",
              sub.status === "graded"
                ? "border-violet-500/25 bg-violet-500/10 text-violet-700 dark:text-violet-300"
                : sub.status === "returned"
                  ? "border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-300"
                  : sub.status === "draft"
                    ? "border-border bg-muted text-muted-foreground"
                    : "border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
            )}
          >
            {SUBMISSION_STATUS_LABELS[sub.status]}
          </span>
        )}
      </div>

      {sub?.submitted_at && sub.status !== "draft" && (
        <p className="text-xs text-muted-foreground">
          Handed in {localTime(sub.submitted_at)}
          {sub.attempt_count > 1 && ` · attempt ${sub.attempt_count}`}
          {sub.is_late && (
            <span className="font-medium text-rose-600"> · late</span>
          )}
        </p>
      )}

      {feedback && (
        <div
          className="space-y-1.5 rounded-xl border border-violet-500/20 bg-violet-500/5 p-3"
          data-testid="feedback"
        >
          <p className="flex items-center gap-1.5 text-sm font-medium">
            <MessageSquareText className="h-4 w-4" aria-hidden />
            {sub.status === "returned"
              ? "Returned for revision"
              : "Teacher's feedback"}
            {marks && (
              <span className="ml-auto tabular-nums">Marks {marks}</span>
            )}
          </p>
          {sub.teacher_feedback && (
            <p className="whitespace-pre-wrap break-words text-sm">
              {sub.teacher_feedback}
            </p>
          )}
          {sub.graded_by_name && sub.graded_at && (
            <p className="text-[11px] text-muted-foreground">
              {sub.graded_by_name} · {localTime(sub.graded_at)}
            </p>
          )}
        </div>
      )}

      {mode === "no_submission" ? (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <Info className="h-4 w-4 shrink-0" aria-hidden /> Nothing is handed in
          for this one: it is for information or classwork.
        </p>
      ) : mayHandIn && editing ? (
        <div className="space-y-4">
          {detail.late_now && (
            <p className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-900 dark:text-amber-200">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              The due date has passed: work handed in now is marked late.
            </p>
          )}
          {mode !== "file_only" && (
            <div className="space-y-1.5">
              <Label htmlFor="hw-answer">Your answer</Label>
              <Textarea
                id="hw-answer"
                value={text}
                onChange={(e) => setText(e.target.value)}
                maxLength={MAX_TEXT_RESPONSE}
                rows={6}
                placeholder="Write your answer here"
                disabled={save.isPending}
              />
            </div>
          )}
          {mode !== "text_only" && (
            <AttachmentEditor
              value={drafts}
              onChange={setDrafts}
              allowLinks={mode !== "file_only"}
              max={detail.max_attachments ?? MAX_ATTACHMENTS}
              maxBytes={detail.max_upload_bytes ?? MAX_UPLOAD_BYTES}
              allowed={detail.allowed_extensions}
              disabled={save.isPending}
              label={mode === "file_only" ? "Files" : "Files and links"}
            />
          )}
          {error && (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          )}
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            {handedIn && (
              <Button
                variant="ghost"
                size="sm"
                disabled={save.isPending}
                onClick={() => {
                  setText(sub?.text_response ?? "");
                  setDrafts(draftsFrom(sub?.attachments ?? []));
                  setError(null);
                  setEditing(false);
                }}
              >
                Cancel
              </Button>
            )}
            {!handedIn && (
              <Button
                variant="outline"
                size="sm"
                className="gap-1.5"
                disabled={save.isPending || uploading}
                onClick={() => submit("draft")}
              >
                {save.isPending && save.variables === "draft" ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Save className="h-4 w-4" />
                )}
                Save draft
              </Button>
            )}
            <Button
              size="sm"
              className="gap-1.5"
              disabled={save.isPending || uploading}
              onClick={() => submit("submit")}
            >
              {save.isPending && save.variables === "submit" ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Send className="h-4 w-4" />
              )}
              {handedIn ? "Hand in again" : "Hand in"}
            </Button>
          </div>
        </div>
      ) : (
        <div className="space-y-3">
          {sub && sub.status !== "draft" ? (
            <>
              {sub.text_response && (
                <p className="whitespace-pre-wrap break-words rounded-xl border bg-card p-3 text-sm">
                  {sub.text_response}
                </p>
              )}
              <AttachmentList attachments={sub.attachments} />
            </>
          ) : (
            <p className="text-sm text-muted-foreground">
              {learner?.is_self
                ? "Nothing handed in yet."
                : "Nothing has been handed in yet."}
            </p>
          )}
          {mayHandIn && handedIn ? (
            <div className="flex justify-end">
              <Button
                variant="outline"
                size="sm"
                className="gap-1.5"
                onClick={() => setEditing(true)}
              >
                <Pencil className="h-4 w-4" /> Change and hand in again
              </Button>
            </div>
          ) : (
            !mayHandIn &&
            detail.submit_blocked_reason && (
              <p className="flex items-start gap-2 text-xs text-muted-foreground">
                {sub?.status === "graded" ? (
                  <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                ) : (
                  <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                )}
                {detail.submit_blocked_reason}
              </p>
            )
          )}
        </div>
      )}
    </section>
  );
}

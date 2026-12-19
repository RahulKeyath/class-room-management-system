import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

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
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import {
  ASSIGNMENT_TYPES,
  SUBMISSION_MODES,
  api,
  apiErrorMessage,
  type AssignmentInput,
  type AssignmentItem,
  type AssignmentType,
  type HomeworkAudience,
  type HomeworkTarget,
  type SubmissionMode,
} from "@/lib/api";
import { NOTIFICATIONS_KEY } from "@/modules/announcements/lib";
import { localHm, localOffsetISO, localYmd } from "@/modules/scheduling/lib";
import {
  HOMEWORK_KEY,
  MAX_ATTACHMENTS,
  MAX_INSTRUCTIONS,
  MAX_MARKS,
  MAX_TITLE,
  MAX_UPLOAD_BYTES,
  MODE_LABELS,
  TYPE_LABELS,
  attachmentInputs,
  draftsFrom,
  type DraftAttachment,
} from "../lib";
import { NONE, assignmentProblem } from "../forms";
import { AttachmentEditor } from "./attachments";
import { audiencesFor, useHomeworkOptions } from "../options";
import { TargetPicker } from "./target-picker";

function inDays(days: number): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return localYmd(d);
}

/**
 * Sets or edits an assignment: what it is and for which course, who it is
 * for (grades with homework.manage, the sections the teacher teaches, or
 * students by name), when it is due in the author's own time, whether late
 * work is accepted (and until when), what is handed in and how it is
 * marked, its instructions and materials. Published at once (with an alert
 * to students and parents, unless asked not to) or kept as a draft.
 */
export function AssignmentComposer({
  editing,
  onClose,
  onSaved,
}: {
  editing: AssignmentItem | null;
  onClose: () => void;
  onSaved?: (item: AssignmentItem) => void;
}) {
  const client = useQueryClient();
  const options = useHomeworkOptions();
  const audiences = audiencesFor(options.data, false);
  const due = editing ? new Date(editing.due_at) : null;
  const cutoff = editing?.late_cutoff_at
    ? new Date(editing.late_cutoff_at)
    : null;

  const [title, setTitle] = useState(editing?.title ?? "");
  const [type, setType] = useState<AssignmentType>(
    editing?.assignment_type ?? "homework",
  );
  const [courseId, setCourseId] = useState(
    editing ? String(editing.course_id) : NONE,
  );
  const [audience, setAudience] = useState<HomeworkAudience>(
    editing?.audience_type ?? "sections",
  );
  const [targets, setTargets] = useState<HomeworkTarget[]>(
    editing?.targets.map((t) => ({ ...t })) ?? [],
  );
  const [dueDate, setDueDate] = useState(due ? localYmd(due) : inDays(7));
  const [dueTime, setDueTime] = useState(due ? localHm(due) : "17:00");
  const [allowLate, setAllowLate] = useState(
    editing?.allow_late_submissions ?? false,
  );
  const [cutoffDate, setCutoffDate] = useState(cutoff ? localYmd(cutoff) : "");
  const [cutoffTime, setCutoffTime] = useState(
    cutoff ? localHm(cutoff) : "23:59",
  );
  const [mode, setMode] = useState<SubmissionMode>(
    editing?.submission_mode ?? "file_or_text",
  );
  const [maxMarks, setMaxMarks] = useState(
    editing?.max_marks != null ? String(editing.max_marks) : "",
  );
  const [instructions, setInstructions] = useState(editing?.instructions ?? "");
  const [drafts, setDrafts] = useState<DraftAttachment[]>(() =>
    draftsFrom(editing?.attachments ?? []),
  );
  // A new assignment is published at once unless kept as a draft; a draft
  // being edited may be published with the same save
  const [publish, setPublish] = useState(!editing);
  const [notify, setNotify] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const isDraft = !editing || editing.status === "draft";
  const willPublish = isDraft ? publish : editing.status === "published";
  const dueAt = localOffsetISO(dueDate, dueTime);
  const cutoffAt = cutoffDate ? localOffsetISO(cutoffDate, cutoffTime) : null;
  const uploading = drafts.some((d) => d.kind === "uploading");

  const save = useMutation({
    mutationFn: (input: AssignmentInput) =>
      editing
        ? api.updateAssignment(editing.id, input)
        : api.createAssignment(input),
    onSuccess: (item) => {
      toast.success(
        editing
          ? "Assignment updated"
          : item.status === "published"
            ? "Assignment published"
            : "Draft saved",
        item.status === "published" && notify
          ? { description: "Students and their parents have been notified." }
          : undefined,
      );
      void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
      onSaved?.(item);
      onClose();
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });

  const submit = () => {
    const problem = assignmentProblem({
      title,
      courseId,
      targets,
      dueAt,
      isNew: !editing,
      publishing: isDraft && publish,
      allowLate,
      cutoffAt,
      mode,
      maxMarks,
      uploading,
    });
    if (problem) {
      setError(problem);
      return;
    }
    setError(null);
    const marking = mode !== "no_submission";
    save.mutate({
      title: title.trim(),
      instructions,
      assignment_type: type,
      course_id: Number(courseId),
      academic_term_id: editing?.academic_term_id ?? null,
      audience_type: audience as AssignmentInput["audience_type"],
      targets: targets.map((t) => ({ type: t.type, id: t.id })),
      due_at: dueAt!,
      allow_late_submissions: marking && allowLate,
      late_cutoff_at: marking && allowLate ? cutoffAt : null,
      submission_mode: mode,
      max_marks: marking && maxMarks.trim() !== "" ? Number(maxMarks) : null,
      // An edit leaves a published, closed or archived status as it is
      ...(isDraft ? { status: publish ? "published" : "draft" } : {}),
      attachments: attachmentInputs(drafts),
      notify_recipients: willPublish && notify,
    });
  };

  const courses = options.data?.courses ?? [];

  return (
    <Dialog open onOpenChange={(o) => !o && !save.isPending && onClose()}>
      <DialogContent className="max-h-[92vh] w-[calc(100vw-2rem)] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {editing ? "Edit assignment" : "Set homework"}
          </DialogTitle>
          <DialogDescription>
            {editing
              ? "Changes reach everyone it is set for. Moving the due date tells them again."
              : "Set work for your classes, with materials and a due date in your own time."}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-5">
          <div className="grid gap-4 sm:grid-cols-[1fr_11rem]">
            <div className="space-y-1.5">
              <Label htmlFor="hw-title">Title</Label>
              <Input
                id="hw-title"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                maxLength={MAX_TITLE}
                placeholder="Chapter 4 exercises"
                autoFocus
              />
            </div>
            <div className="space-y-1.5">
              <Label>Type</Label>
              <Select
                value={type}
                onValueChange={(v) => setType(v as AssignmentType)}
              >
                <SelectTrigger aria-label="Type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ASSIGNMENT_TYPES.map((t) => (
                    <SelectItem key={t} value={t}>
                      {TYPE_LABELS[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label>Course</Label>
            <Select value={courseId} onValueChange={setCourseId}>
              <SelectTrigger aria-label="Course">
                <SelectValue placeholder="Choose a course" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE} disabled>
                  Choose a course
                </SelectItem>
                {courses.map((c) => (
                  <SelectItem key={c.id} value={String(c.id)}>
                    {c.label}
                    {c.detail && (
                      <span className="ml-1 text-xs text-muted-foreground">
                        · {c.detail}
                      </span>
                    )}
                  </SelectItem>
                ))}
                {editing &&
                  !courses.some((c) => c.id === editing.course_id) && (
                    <SelectItem value={String(editing.course_id)}>
                      {editing.course_name}
                    </SelectItem>
                  )}
              </SelectContent>
            </Select>
          </div>

          <TargetPicker
            audiences={audiences}
            audience={audience}
            onAudienceChange={setAudience}
            selected={targets}
            onChange={setTargets}
            disabled={save.isPending}
          />

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="hw-due-date">Due date</Label>
              <Input
                id="hw-due-date"
                type="date"
                value={dueDate}
                onChange={(e) => setDueDate(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="hw-due-time">Due time</Label>
              <Input
                id="hw-due-time"
                type="time"
                value={dueTime}
                onChange={(e) => setDueTime(e.target.value)}
              />
            </div>
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>What is handed in</Label>
              <Select
                value={mode}
                onValueChange={(v) => setMode(v as SubmissionMode)}
              >
                <SelectTrigger aria-label="What is handed in">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {SUBMISSION_MODES.map((m) => (
                    <SelectItem key={m} value={m}>
                      {MODE_LABELS[m]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {mode !== "no_submission" && (
              <div className="space-y-1.5">
                <Label htmlFor="hw-marks">Out of (optional)</Label>
                <Input
                  id="hw-marks"
                  type="number"
                  inputMode="decimal"
                  min={0}
                  max={MAX_MARKS}
                  step="0.5"
                  value={maxMarks}
                  onChange={(e) => setMaxMarks(e.target.value)}
                  placeholder="Not marked"
                />
              </div>
            )}
          </div>

          {mode !== "no_submission" && (
            <div className="space-y-3 rounded-xl border p-3">
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={allowLate}
                  onCheckedChange={(v) => setAllowLate(v === true)}
                />
                Accept late work (marked late)
              </label>
              {allowLate && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="hw-cutoff-date">
                      Late cut-off date (optional)
                    </Label>
                    <Input
                      id="hw-cutoff-date"
                      type="date"
                      value={cutoffDate}
                      onChange={(e) => setCutoffDate(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="hw-cutoff-time">Cut-off time</Label>
                    <Input
                      id="hw-cutoff-time"
                      type="time"
                      value={cutoffTime}
                      onChange={(e) => setCutoffTime(e.target.value)}
                      disabled={!cutoffDate}
                    />
                  </div>
                </div>
              )}
            </div>
          )}

          <div className="space-y-1.5">
            <Label htmlFor="hw-instructions">Instructions</Label>
            <Textarea
              id="hw-instructions"
              value={instructions}
              onChange={(e) => setInstructions(e.target.value)}
              maxLength={MAX_INSTRUCTIONS}
              rows={5}
              placeholder="What to do, and how it will be marked"
            />
          </div>

          <AttachmentEditor
            value={drafts}
            onChange={setDrafts}
            max={options.data?.max_attachments ?? MAX_ATTACHMENTS}
            maxBytes={options.data?.max_upload_bytes ?? MAX_UPLOAD_BYTES}
            allowed={options.data?.allowed_extensions}
            disabled={save.isPending}
            label="Materials"
          />

          <div className="space-y-2 rounded-xl border bg-muted/30 p-3">
            {isDraft && (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={publish}
                  onCheckedChange={(v) => setPublish(v === true)}
                />
                Publish now (otherwise kept as a draft only you can see)
              </label>
            )}
            {willPublish && (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={notify}
                  onCheckedChange={(v) => setNotify(v === true)}
                />
                Notify students and their parents
              </label>
            )}
          </div>

          {error && (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="outline" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={save.isPending || uploading}>
            {save.isPending && (
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
            )}
            {editing
              ? isDraft && publish
                ? "Save and publish"
                : "Save changes"
              : publish
                ? "Publish"
                : "Save draft"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

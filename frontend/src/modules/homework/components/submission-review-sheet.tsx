import { useMemo, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowLeft,
  CheckCircle2,
  Loader2,
  RotateCcw,
  Users,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type AssignmentItem,
  type GradeInput,
  type RosterEntry,
  type RosterParams,
  type RosterState,
  type SubmissionItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { NOTIFICATIONS_KEY, localTime } from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  HOMEWORK_KEY,
  MAX_FEEDBACK,
  ROSTER_STATE_CLASSES,
  ROSTER_STATE_LABELS,
  SUBMISSION_STATUS_LABELS,
  formatDue,
  homeworkKeys,
  marksLabel,
  sameRosterPlaceholder,
} from "../lib";
import { gradeProblem } from "../forms";
import { AttachmentList } from "./attachments";

const PAGE_SIZE = 50;

type Filter = RosterState | "all";

/** One learner's work, and the grade or return for it. */
function SubmissionPane({
  assignment,
  submissionId,
  onBack,
}: {
  assignment: AssignmentItem;
  submissionId: number;
  onBack: () => void;
}) {
  const { user } = useAuth();
  const client = useQueryClient();
  const key = homeworkKeys.submission(
    user.institution_id,
    assignment.id,
    submissionId,
  );
  const sub = useQuery({
    queryKey: key,
    queryFn: () => api.getSubmission(assignment.id, submissionId),
    retry: false,
  });
  const s = sub.data;
  return (
    <div className="space-y-4">
      <Button
        variant="ghost"
        size="sm"
        className="-ml-2 gap-1"
        onClick={onBack}
      >
        <ArrowLeft className="h-4 w-4" /> All students
      </Button>
      {sub.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>This work could not be opened</AlertTitle>
          <AlertDescription>{apiErrorMessage(sub.error)}</AlertDescription>
        </Alert>
      ) : !s ? (
        <div className="space-y-3" aria-busy="true">
          <Skeleton className="h-6 w-1/2" />
          <Skeleton className="h-32 w-full rounded-xl" />
        </div>
      ) : (
        <GradeForm
          // A newer copy of the work starts the form afresh
          key={`${s.id}:${s.updated_at}`}
          assignment={assignment}
          submission={s}
          onSaved={(next) => {
            client.setQueryData(key, next);
            void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
            void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
          }}
        />
      )}
    </div>
  );
}

function GradeForm({
  assignment,
  submission: s,
  onSaved,
}: {
  assignment: AssignmentItem;
  submission: SubmissionItem;
  onSaved: (next: SubmissionItem) => void;
}) {
  const [marks, setMarks] = useState(
    s.marks_awarded !== null ? String(s.marks_awarded) : "",
  );
  const [feedback, setFeedback] = useState(s.teacher_feedback);
  const [error, setError] = useState<string | null>(null);
  const grade = useMutation({
    mutationFn: (action: GradeInput["action"]) =>
      api.gradeSubmission(assignment.id, s.id, {
        action,
        marks_awarded:
          action === "grade" && marks.trim() !== "" ? Number(marks) : null,
        teacher_feedback: feedback,
      }),
    onSuccess: (next, action) => {
      setError(null);
      toast.success(action === "grade" ? "Graded" : "Returned for revision", {
        description: `${s.student_name} has been notified.`,
      });
      onSaved(next);
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });
  const send = (action: GradeInput["action"]) => {
    const problem = gradeProblem(action, marks, feedback, assignment.max_marks);
    if (problem) {
      setError(problem);
      return;
    }
    setError(null);
    grade.mutate(action);
  };
  const shown = marksLabel(s.marks_awarded, assignment.max_marks);

  return (
    <div className="space-y-4">
      <div>
        <p className="font-semibold">{s.student_name}</p>
        <p className="text-xs text-muted-foreground">
          {s.admission_number && `${s.admission_number} · `}
          {SUBMISSION_STATUS_LABELS[s.status]}
          {s.submitted_at && ` · handed in ${localTime(s.submitted_at)}`}
          {s.attempt_count > 1 && ` · attempt ${s.attempt_count}`}
          {s.is_late && (
            <span className="font-medium text-rose-600"> · late</span>
          )}
        </p>
      </div>
      {s.text_response ? (
        <p className="whitespace-pre-wrap break-words rounded-xl border bg-card p-3 text-sm">
          {s.text_response}
        </p>
      ) : null}
      <AttachmentList
        attachments={s.attachments}
        emptyText={s.text_response ? undefined : "Nothing was attached."}
      />
      {s.status === "graded" && (
        <p className="flex items-center gap-1.5 text-sm">
          <CheckCircle2 className="h-4 w-4 text-violet-600" />
          Graded{shown && ` · ${shown}`}
          {s.graded_by_name && ` by ${s.graded_by_name}`}
        </p>
      )}
      <div className="space-y-3 rounded-xl border p-3">
        {assignment.max_marks !== null && (
          <div className="space-y-1.5">
            <Label htmlFor="hw-grade-marks">
              Marks out of {assignment.max_marks}
            </Label>
            <Input
              id="hw-grade-marks"
              type="number"
              inputMode="decimal"
              min={0}
              max={assignment.max_marks}
              step="0.5"
              value={marks}
              onChange={(e) => setMarks(e.target.value)}
              className="w-32"
            />
          </div>
        )}
        <div className="space-y-1.5">
          <Label htmlFor="hw-feedback">Feedback</Label>
          <Textarea
            id="hw-feedback"
            value={feedback}
            onChange={(e) => setFeedback(e.target.value)}
            maxLength={MAX_FEEDBACK}
            rows={4}
            placeholder="What went well, and what to improve"
          />
        </div>
        {error && (
          <p className="text-sm text-destructive" role="alert">
            {error}
          </p>
        )}
        <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <Button
            variant="outline"
            size="sm"
            className="gap-1.5"
            disabled={grade.isPending || s.status === "returned"}
            onClick={() => send("return")}
          >
            {grade.isPending && grade.variables === "return" ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <RotateCcw className="h-4 w-4" />
            )}
            Return for revision
          </Button>
          <Button
            size="sm"
            className="gap-1.5"
            disabled={grade.isPending}
            onClick={() => send("grade")}
          >
            {grade.isPending && grade.variables === "grade" ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <CheckCircle2 className="h-4 w-4" />
            )}
            {s.status === "graded" ? "Update grade" : "Grade"}
          </Button>
        </div>
      </div>
    </div>
  );
}

const FILTERS: { value: Filter; label: string }[] = [
  { value: "all", label: "Everyone" },
  { value: "submitted", label: "To grade" },
  { value: "late", label: "Late" },
  { value: "missing", label: "Not handed in" },
  { value: "returned", label: "Returned" },
  { value: "graded", label: "Graded" },
];

function RosterRow({
  entry,
  maxMarks,
  onOpen,
}: {
  entry: RosterEntry;
  maxMarks: number | null;
  onOpen: (id: number) => void;
}) {
  const marks = marksLabel(entry.marks_awarded, maxMarks);
  const body = (
    <>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium">
          {entry.full_name}
        </span>
        <span className="block truncate text-[11px] text-muted-foreground">
          {[entry.admission_number, entry.class_name]
            .filter(Boolean)
            .join(" · ")}
          {entry.submitted_at && ` · ${localTime(entry.submitted_at)}`}
        </span>
      </span>
      {entry.is_late && (
        <span className="shrink-0 rounded-full border border-rose-500/25 bg-rose-500/10 px-2 py-0.5 text-[10px] font-semibold text-rose-700 dark:text-rose-300">
          Late
        </span>
      )}
      {marks && (
        <span className="shrink-0 text-xs font-medium tabular-nums">
          {marks}
        </span>
      )}
      <span
        className={cn(
          "shrink-0 rounded-full border px-2 py-0.5 text-[10px] font-medium",
          ROSTER_STATE_CLASSES[entry.state],
        )}
      >
        {ROSTER_STATE_LABELS[entry.state]}
      </span>
    </>
  );
  return (
    <li>
      {entry.submission_id ? (
        <button
          type="button"
          onClick={() => onOpen(entry.submission_id!)}
          className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          aria-label={`Open ${entry.full_name}'s work`}
        >
          {body}
        </button>
      ) : (
        <div className="flex items-center gap-3 px-3 py-2 opacity-80">
          {body}
        </div>
      )}
    </li>
  );
}

/**
 * Who an assignment is for and where each stands (handed in, late, not
 * handed in, returned, graded), as a breakdown that filters the roster
 * below it; opening a learner's work grades it or returns it with feedback.
 * Only for an account the API lets grade it (can_grade).
 */
export function SubmissionReviewSheet({
  assignment,
  onClose,
}: {
  assignment: AssignmentItem | null;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const [filter, setFilter] = useState<Filter>("all");
  const [search, setSearch] = useState("");
  const [open, setOpen] = useState<number | null>(null);
  // Forget the last assignment's filters and open work when given another
  const [tracked, setTracked] = useState(assignment?.id);
  if (tracked !== assignment?.id) {
    setTracked(assignment?.id);
    setFilter("all");
    setSearch("");
    setOpen(null);
  }
  const debounced = useDebouncedValue(search.trim(), 300);
  const q = search.trim() ? debounced : "";
  const params: RosterParams = {
    state: filter === "all" ? undefined : filter,
    q: q || undefined,
  };
  const roster = useInfiniteQuery({
    queryKey: homeworkKeys.roster(
      user.institution_id,
      assignment?.id ?? 0,
      params,
    ),
    queryFn: ({ pageParam }) =>
      api.getRoster(assignment!.id, {
        ...params,
        cursor: pageParam,
        limit: PAGE_SIZE,
      }),
    enabled: assignment !== null,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    // the same assignment's roster stays while its filters change; another
    // assignment's never stands in for this one's
    placeholderData: sameRosterPlaceholder(
      user.institution_id,
      assignment?.id ?? 0,
    ),
    retry: false,
  });
  const entries = useMemo(
    () => roster.data?.pages.flatMap((p) => p.items) ?? [],
    [roster.data],
  );
  const summary = roster.data?.pages[0]?.summary;
  const stale = roster.isPlaceholderData;
  const counts: Record<Filter, number | undefined> = {
    all: summary?.expected,
    submitted: summary?.submitted,
    late: summary?.late,
    missing: summary?.missing,
    returned: summary?.returned,
    graded: summary?.graded,
  };

  return (
    <Sheet open={assignment !== null} onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        {assignment && (
          <div className="space-y-5">
            <SheetHeader className="pr-6 text-left">
              <SheetTitle className="break-words">
                {assignment.title}
              </SheetTitle>
              <SheetDescription>
                {assignment.course_name} · due{" "}
                <time dateTime={assignment.due_at}>
                  {formatDue(assignment.due_at)}
                </time>
              </SheetDescription>
            </SheetHeader>

            {open !== null ? (
              <SubmissionPane
                assignment={assignment}
                submissionId={open}
                onBack={() => setOpen(null)}
              />
            ) : (
              <>
                <div
                  className="grid grid-cols-3 gap-2"
                  role="group"
                  aria-label="Breakdown"
                >
                  {FILTERS.map((f) => (
                    <button
                      key={f.value}
                      type="button"
                      aria-pressed={filter === f.value}
                      onClick={() => setFilter(f.value)}
                      className={cn(
                        "h-16 rounded-xl border px-3 py-2 text-left transition-colors hover:bg-muted/60",
                        filter === f.value &&
                          "border-primary/50 bg-primary/5 ring-1 ring-primary/30",
                      )}
                    >
                      <span className="block text-[11px] text-muted-foreground">
                        {f.label}
                      </span>
                      <span className="block text-lg font-semibold tabular-nums">
                        {counts[f.value] ?? "–"}
                      </span>
                    </button>
                  ))}
                </div>
                <SearchField
                  value={search}
                  onChange={setSearch}
                  label="Search students"
                  busy={stale && roster.isFetching}
                />
                <div className="relative min-h-[12rem]">
                  {roster.isError ? (
                    <Alert variant="destructive">
                      <AlertCircle className="h-4 w-4" />
                      <AlertTitle>The roster could not be loaded</AlertTitle>
                      <AlertDescription>
                        {apiErrorMessage(roster.error)}
                      </AlertDescription>
                    </Alert>
                  ) : roster.isPending && !stale ? (
                    <div className="space-y-2" aria-busy="true">
                      {[0, 1, 2, 3].map((i) => (
                        <Skeleton key={i} className="h-12 w-full rounded-lg" />
                      ))}
                    </div>
                  ) : entries.length === 0 ? (
                    <div className="flex flex-col items-center justify-center rounded-xl border border-dashed py-10 text-center text-sm text-muted-foreground">
                      <Users className="mb-2 h-7 w-7 opacity-60" />
                      {filter === "all" && !q
                        ? "No students are in its audience."
                        : "No one matches."}
                    </div>
                  ) : (
                    <ul
                      className={cn(
                        "divide-y rounded-xl border transition-opacity",
                        stale && "opacity-60",
                      )}
                      aria-label="Roster"
                    >
                      {entries.map((e) => (
                        <RosterRow
                          key={e.student_id}
                          entry={e}
                          maxMarks={assignment.max_marks}
                          onOpen={setOpen}
                        />
                      ))}
                    </ul>
                  )}
                </div>
                {roster.hasNextPage && (
                  <div className="flex justify-center">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => void roster.fetchNextPage()}
                      disabled={roster.isFetchingNextPage}
                    >
                      {roster.isFetchingNextPage && (
                        <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
                      )}
                      Load more
                    </Button>
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

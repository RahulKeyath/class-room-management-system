import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Loader2, UserPlus } from "lucide-react";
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
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type CoveragePeriod,
  type SubstituteCandidate,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import {
  COVERAGE_STATUS_LABELS,
  MAX_REMARKS_LENGTH,
  STAFF_ATTENDANCE_KEY,
  addDays,
  formatTimeOfDay,
  formatYmd,
  staffAttendanceKeys,
} from "./lib";
import { EmptyNote, LoadError, StatusBadge } from "./parts";

const MATCH_LABELS: Record<SubstituteCandidate["match"], string> = {
  subject: "Teaches this subject",
  department: "Same department",
  none: "",
};

/** The day's periods by the teacher who is away, in period order. */
function byTeacher(items: readonly CoveragePeriod[]) {
  const groups = new Map<number, CoveragePeriod[]>();
  for (const p of items) {
    const list = groups.get(p.absent_staff_id) ?? [];
    list.push(p);
    groups.set(p.absent_staff_id, list);
  }
  return [...groups.values()];
}

/**
 * Substitute cover (view, mark or manage): one day's timetabled classes
 * whose teacher is away (absent, on leave, or half a day off in that
 * session), each covered or not. Markers assign a free colleague (the API
 * refuses one already teaching, away or covering that period) and close a
 * cover once it is taught, or cancel it; the substitute is told.
 */
export function SubstituteCoveragePanel({
  date,
  today,
  onDateChange,
}: {
  date: string;
  today: string;
  onDateChange: (date: string) => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [assigning, setAssigning] = useState<CoveragePeriod | null>(null);

  const day = useQuery({
    queryKey: staffAttendanceKeys.coverageDay(user.institution_id, date),
    queryFn: () => api.getCoverageDay(date),
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const status = useMutation({
    mutationFn: ({
      id,
      next,
    }: {
      id: number;
      next: "completed" | "cancelled";
    }) => api.setCoverageStatus(id, next),
    onSuccess: (res) => {
      toast.success(
        res.status === "completed"
          ? "Cover marked as taught."
          : "Cover cancelled; the substitute is told.",
      );
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  const groups = useMemo(() => byTeacher(day.data?.items ?? []), [day.data]);
  const d = day.data;

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Previous day"
            onClick={() => onDateChange(addDays(date, -1))}
          >
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <Input
            type="date"
            aria-label="Cover date"
            className="h-9 w-40"
            value={date}
            onChange={(e) => e.target.value && onDateChange(e.target.value)}
          />
          <Button
            variant="outline"
            size="icon"
            aria-label="Next day"
            onClick={() => onDateChange(addDays(date, 1))}
          >
            <ChevronRight className="h-4 w-4" />
          </Button>
          {date !== today && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => onDateChange(today)}
            >
              Today
            </Button>
          )}
        </div>
        {d && (
          <p
            className="text-sm text-muted-foreground"
            data-testid="cover-counts"
          >
            {formatYmd(d.date)} · {d.uncovered} to cover · {d.covered} covered
          </p>
        )}
      </div>

      {day.isError && !d ? (
        <LoadError
          title="Cover could not be loaded"
          error={day.error}
          onRetry={() => void day.refetch()}
        />
      ) : !d ? (
        <Skeleton className="h-48 w-full rounded-2xl" />
      ) : d.items.length === 0 ? (
        <EmptyNote>
          No timetabled class needs cover on {formatYmd(d.date)}.
        </EmptyNote>
      ) : (
        <div className="space-y-4">
          {d.truncated && (
            <p className="text-xs text-muted-foreground">
              Only the first periods are shown; cover them, then reload.
            </p>
          )}
          {groups.map((periods) => (
            <section
              key={periods[0].absent_staff_id}
              aria-label={periods[0].teacher_name}
              className="rounded-2xl border"
            >
              <header className="flex flex-wrap items-center gap-2 border-b px-4 py-3">
                <h3 className="font-semibold">{periods[0].teacher_name}</h3>
                <StatusBadge status={periods[0].day_status} />
                {periods[0].leave_session && (
                  <span className="text-xs text-muted-foreground">
                    {periods[0].leave_session} off
                  </span>
                )}
              </header>
              <ul className="divide-y">
                {periods.map((p) => (
                  <li
                    key={p.slot_id}
                    className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
                    data-testid={`period-${p.slot_id}`}
                  >
                    <div className="min-w-0">
                      <p className="font-medium">
                        {p.period_name} · {formatTimeOfDay(p.start_time)}–
                        {formatTimeOfDay(p.end_time)}
                      </p>
                      <p className="text-sm text-muted-foreground">
                        {p.course_name} · {p.section_name}
                        {p.room_number && ` · Room ${p.room_number}`}
                      </p>
                    </div>
                    <div className="flex shrink-0 flex-wrap items-center gap-2">
                      {p.coverage && p.coverage.status !== "cancelled" ? (
                        <>
                          <Badge variant="secondary">
                            {p.coverage.substitute_name} ·{" "}
                            {COVERAGE_STATUS_LABELS[p.coverage.status]}
                          </Badge>
                          {d.can_assign && p.coverage.status === "assigned" && (
                            <>
                              <Button
                                size="sm"
                                variant="outline"
                                disabled={status.isPending}
                                onClick={() =>
                                  status.mutate({
                                    id: p.coverage!.id,
                                    next: "completed",
                                  })
                                }
                              >
                                Taught
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                onClick={() => setAssigning(p)}
                              >
                                Change
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={status.isPending}
                                onClick={() =>
                                  status.mutate({
                                    id: p.coverage!.id,
                                    next: "cancelled",
                                  })
                                }
                              >
                                Cancel
                              </Button>
                            </>
                          )}
                        </>
                      ) : (
                        <>
                          <Badge
                            variant="outline"
                            className="border-amber-500/30 text-amber-800 dark:text-amber-300"
                          >
                            Not covered
                          </Badge>
                          {d.can_assign && (
                            <Button
                              size="sm"
                              className="gap-1"
                              onClick={() => setAssigning(p)}
                            >
                              <UserPlus className="h-4 w-4" /> Assign
                            </Button>
                          )}
                        </>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}

      {assigning && (
        <AssignDialog
          date={date}
          period={assigning}
          onClose={() => setAssigning(null)}
        />
      )}
    </div>
  );
}

function AssignDialog({
  date,
  period,
  onClose,
}: {
  date: string;
  period: CoveragePeriod;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  // A reassignment picks someone new: the current substitute, covering
  // this period, is not among the free colleagues listed
  const [chosen, setChosen] = useState("");
  const [note, setNote] = useState(period.coverage?.note ?? "");
  const candidates = useQuery({
    queryKey: staffAttendanceKeys.candidates(
      user.institution_id,
      date,
      period.slot_id,
    ),
    queryFn: () => api.getSubstituteCandidates(date, period.slot_id),
    retry: false,
  });
  const assign = useMutation({
    mutationFn: () =>
      api.assignSubstitute({
        coverage_date: date,
        timetable_slot_id: period.slot_id,
        substitute_staff_id: Number(chosen),
        note: note.trim(),
      }),
    onSuccess: (res) => {
      toast.success(
        `${res.substitute_name ?? "The substitute"} covers ${period.period_name}; they are told.`,
      );
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
      onClose();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Cover {period.period_name}</DialogTitle>
          <DialogDescription>
            {period.course_name} · {period.section_name} · {formatYmd(date)},{" "}
            {formatTimeOfDay(period.start_time)}–
            {formatTimeOfDay(period.end_time)}, for {period.teacher_name}. Only
            colleagues free that period are listed.
          </DialogDescription>
        </DialogHeader>
        {candidates.isError ? (
          <LoadError
            title="Substitutes could not be listed"
            error={candidates.error}
          />
        ) : !candidates.data ? (
          <Skeleton className="h-40 w-full" />
        ) : candidates.data.items.length === 0 ? (
          <EmptyNote>Nobody is free that period.</EmptyNote>
        ) : (
          <RadioGroup
            value={chosen}
            onValueChange={setChosen}
            aria-label="Substitute"
            className="max-h-72 space-y-1 overflow-y-auto"
          >
            {candidates.data.items.map((c) => (
              <Label
                key={c.staff_id}
                htmlFor={`sub-${c.staff_id}`}
                className="flex cursor-pointer items-start gap-3 rounded-xl border p-3 font-normal has-[[data-state=checked]]:border-primary"
              >
                <RadioGroupItem
                  id={`sub-${c.staff_id}`}
                  value={String(c.staff_id)}
                  className="mt-0.5"
                />
                <span className="min-w-0">
                  <span className="block font-medium">{c.full_name}</span>
                  <span className="block text-xs text-muted-foreground">
                    {[
                      MATCH_LABELS[c.match],
                      c.department_name,
                      `${c.periods_that_day} period${c.periods_that_day === 1 ? "" : "s"} that day`,
                      `${c.month_duties} cover${c.month_duties === 1 ? "" : "s"} this month`,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </span>
                </span>
              </Label>
            ))}
          </RadioGroup>
        )}
        <div className="space-y-1.5">
          <Label htmlFor="cover-note">Note for the substitute (optional)</Label>
          <Input
            id="cover-note"
            maxLength={MAX_REMARKS_LENGTH}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={!chosen || assign.isPending}
            onClick={() => assign.mutate()}
          >
            {assign.isPending && (
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
            )}
            Assign
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowLeft,
  CalendarDays,
  CheckCheck,
  MessageSquareText,
  RotateCcw,
  Save,
  Search,
  UserX,
  Users,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type AttendanceRoster,
  type AttendanceRosterStudent,
  type AttendanceStatus,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn, initials } from "@/lib/utils";
import { fromISODate, toISODate, useNow } from "@/modules/timetable/lib";
import { STATUSES, STATUS_META, sectionLabel } from "../lib";

const MAX_REMARKS = 255;

interface Mark {
  status: AttendanceStatus | "";
  remarks: string;
}

function rosterQueryKey(
  institution: number | undefined,
  sectionId: number,
  date: string,
  periodId: number | null,
) {
  return ["attendance", "roster", institution, sectionId, date, periodId];
}

function savedMark(s: AttendanceRosterStudent): Mark {
  return { status: s.status, remarks: s.remarks };
}

function sameMark(a: Mark, b: Mark) {
  return a.status === b.status && a.remarks.trim() === b.remarks.trim();
}

/** P / A / L / E, one of which is chosen; shown, not changed, when disabled. */
function StatusSegments({
  value,
  onChange,
  name,
  disabled = false,
}: {
  value: AttendanceStatus | "";
  onChange: (status: AttendanceStatus) => void;
  name: string;
  disabled?: boolean;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={`Attendance for ${name}`}
      aria-disabled={disabled || undefined}
      className="inline-flex rounded-lg border border-border/80 bg-background p-0.5 shadow-xs"
    >
      {STATUSES.map((status) => {
        const meta = STATUS_META[status];
        const chosen = value === status;
        return (
          <button
            key={status}
            type="button"
            role="radio"
            aria-checked={chosen}
            aria-label={meta.label}
            aria-disabled={disabled || undefined}
            disabled={disabled}
            title={meta.label}
            onClick={() => onChange(status)}
            className={cn(
              "h-8 w-9 rounded-md border border-transparent text-xs font-semibold transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              chosen
                ? meta.active
                : disabled
                  ? "cursor-default text-muted-foreground opacity-85"
                  : "text-muted-foreground hover:bg-muted hover:text-foreground",
            )}
          >
            {meta.short}
          </button>
        );
      })}
    </div>
  );
}

/**
 * A student's remarks: edited in place, or, read-only, shown when there are
 * some (and not offered at all when there are none).
 */
function RemarksPopover({
  name,
  mark,
  onChange,
  readOnly = false,
}: {
  name: string;
  mark: Mark;
  onChange: (remarks: string) => void;
  readOnly?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const has = mark.remarks.trim() !== "";
  if (readOnly && !has) {
    return (
      <Button
        variant="ghost"
        size="icon"
        disabled
        className="h-8 w-8 shrink-0 text-muted-foreground"
        aria-label={`No remarks for ${name}`}
        title="Read-only register"
      >
        <MessageSquareText className="h-4 w-4" />
      </Button>
    );
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className={cn(
            "h-8 w-8 shrink-0",
            has ? "text-primary" : "text-muted-foreground",
          )}
          aria-label={
            readOnly
              ? `Read remarks for ${name}`
              : has
                ? `Edit remarks for ${name}`
                : `Add remarks for ${name}`
          }
          title={has ? mark.remarks : "Add remarks"}
        >
          <MessageSquareText className="h-4 w-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 space-y-2">
        <p className="text-sm font-medium">Remarks for {name}</p>
        <Textarea
          value={mark.remarks}
          maxLength={MAX_REMARKS}
          rows={3}
          readOnly={readOnly}
          aria-readonly={readOnly || undefined}
          placeholder="e.g. Doctor's appointment, note from parent"
          onChange={readOnly ? undefined : (e) => onChange(e.target.value)}
        />
        <div className="flex items-center justify-between text-xs text-muted-foreground">
          <span>
            {readOnly
              ? "Read-only"
              : mark.status === ""
                ? "Choose a status to save remarks"
                : `${mark.remarks.length}/${MAX_REMARKS}`}
          </span>
          <Button size="sm" variant="secondary" onClick={() => setOpen(false)}>
            {readOnly ? "Close" : "Done"}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

function RosterSkeleton() {
  return (
    <div className="space-y-2">
      {Array.from({ length: 6 }, (_, i) => (
        <Skeleton key={i} className="h-14 w-full rounded-xl" />
      ))}
    </div>
  );
}

function CounterPill({
  status,
  count,
}: {
  status: AttendanceStatus;
  count: number;
}) {
  const meta = STATUS_META[status];
  return (
    <span className="inline-flex items-center gap-1.5 text-xs font-medium">
      <span className={cn("h-2 w-2 rounded-full", meta.dot)} />
      <span className="text-muted-foreground">{meta.label}</span>
      <span className="tabular-nums">{count}</span>
    </span>
  );
}

function rosterTitle(roster: AttendanceRoster | undefined) {
  if (!roster) return "Class roster";
  return sectionLabel(roster.section.class_name, roster.section.section_name);
}

/**
 * A section's roster for a date and period (or the day's homeroom), marked
 * with one tap per student and saved as a single batch.
 */
export function AttendanceRosterTable({
  sectionId,
  date,
  periodId,
  onBack,
}: {
  sectionId: number;
  date: string;
  periodId: number | null;
  onBack?: () => void;
}) {
  const { user, can } = useAuth();
  const queryClient = useQueryClient();
  const today = toISODate(useNow());
  const isFuture = date > today;
  // Viewing a register needs attendance.view; recording it .mark or .edit
  const canMark = can({ any: ["attendance.mark", "attendance.edit"] });
  const queryKey = rosterQueryKey(
    user.institution_id,
    sectionId,
    date,
    periodId,
  );

  const roster = useQuery({
    queryKey,
    queryFn: () => api.getAttendanceRoster(sectionId, date, periodId),
    // A refetch must not look like it discarded what is being marked
    refetchOnWindowFocus: false,
  });

  // Unsaved marks, by student, on top of what is recorded
  const [edits, setEdits] = useState<Record<number, Mark>>({});
  const [search, setSearch] = useState("");
  useEffect(() => {
    setEdits({});
    setSearch("");
  }, [sectionId, date, periodId]);

  const students = useMemo(() => roster.data?.students ?? [], [roster.data]);
  const markOf = (s: AttendanceRosterStudent) =>
    edits[s.student_id] ?? savedMark(s);

  const changed = useMemo(
    () =>
      students.filter((s) => {
        const edit = edits[s.student_id];
        return edit && edit.status !== "" && !sameMark(edit, savedMark(s));
      }),
    [students, edits],
  );

  const counts = useMemo(() => {
    const c = { present: 0, absent: 0, late: 0, excused: 0, unmarked: 0 };
    for (const s of students) {
      const status = (edits[s.student_id] ?? savedMark(s)).status;
      if (status === "") c.unmarked++;
      else c[status]++;
    }
    return c;
  }, [students, edits]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return students;
    return students.filter(
      (s) =>
        s.full_name.toLowerCase().includes(q) ||
        s.admission_number.toLowerCase().includes(q) ||
        s.roll_number.toLowerCase() === q,
    );
  }, [students, search]);

  // A register the account may only view is never edited, whatever is clicked
  const setMark = (s: AttendanceRosterStudent, patch: Partial<Mark>) => {
    if (!canMark) return;
    setEdits((prev) => ({
      ...prev,
      [s.student_id]: { ...(prev[s.student_id] ?? savedMark(s)), ...patch },
    }));
  };

  const markAll = (status: AttendanceStatus) => {
    if (!canMark) return;
    setEdits((prev) => {
      const next = { ...prev };
      for (const s of students) {
        next[s.student_id] = {
          ...(prev[s.student_id] ?? savedMark(s)),
          status,
        };
      }
      return next;
    });
  };

  const save = useMutation({
    mutationFn: () =>
      api.saveAttendanceBatch({
        section_id: sectionId,
        date,
        period_id: periodId,
        records: changed.map((s) => {
          const mark = edits[s.student_id];
          return {
            student_id: s.student_id,
            status: mark.status as AttendanceStatus,
            remarks: mark.remarks.trim(),
          };
        }),
      }),
    onSuccess: async (resp) => {
      queryClient.setQueryData(queryKey, resp.roster);
      setEdits({});
      toast.success("Attendance saved", {
        description: `${resp.saved} student${resp.saved === 1 ? "" : "s"} updated for ${rosterTitle(resp.roster)}.`,
      });
      // Totals, section cards and histories all read the same records
      await queryClient.invalidateQueries({
        queryKey: ["attendance"],
        predicate: (q) => q.queryKey[1] !== "roster",
      });
    },
    onError: (err) => {
      toast.error("Could not save attendance", {
        description: apiErrorMessage(err),
      });
    },
  });

  const data = roster.data;
  const sessionLabel = data
    ? (data.period_name ?? "Homeroom")
    : periodId === null
      ? "Homeroom"
      : "Period";
  const dateLabel = fromISODate(date).toLocaleDateString("en-US", {
    weekday: "long",
    month: "long",
    day: "numeric",
  });

  let body;
  if (roster.error) {
    body = (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>Roster unavailable</AlertTitle>
        <AlertDescription>{apiErrorMessage(roster.error)}</AlertDescription>
      </Alert>
    );
  } else if (roster.isLoading || !data) {
    body = <RosterSkeleton />;
  } else if (students.length === 0) {
    body = (
      <div className="flex flex-col items-center gap-2 py-16 text-center">
        <Users className="h-8 w-8 text-muted-foreground" />
        <p className="text-sm font-medium">
          No active students in this section
        </p>
        <p className="max-w-sm text-sm text-muted-foreground">
          Students appear here once they are enrolled and placed in{" "}
          {rosterTitle(data)}.
        </p>
      </div>
    );
  } else {
    body = (
      <ul className="divide-y divide-border/70 overflow-hidden rounded-xl border border-border/80">
        {filtered.map((s) => {
          const mark = markOf(s);
          const dirty = changed.includes(s);
          return (
            <li
              key={s.student_id}
              className={cn(
                "flex flex-col gap-3 px-3 py-3 transition-colors sm:flex-row sm:items-center sm:gap-4 sm:px-4",
                dirty && "bg-primary/5",
              )}
            >
              <div className="flex min-w-0 flex-1 items-center gap-3">
                <span className="w-7 shrink-0 text-center text-xs font-medium tabular-nums text-muted-foreground">
                  {s.roll_number || "—"}
                </span>
                <Avatar className="h-9 w-9 shrink-0">
                  <AvatarFallback className="text-xs">
                    {initials(s.full_name)}
                  </AvatarFallback>
                </Avatar>
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">
                    {s.full_name}
                    {dirty && (
                      <span className="ml-2 align-middle text-[10px] font-semibold uppercase tracking-wide text-primary">
                        Unsaved
                      </span>
                    )}
                  </p>
                  <p className="truncate text-xs text-muted-foreground">
                    {s.admission_number}
                    {s.marked_by_name && !dirty && (
                      <> · marked by {s.marked_by_name}</>
                    )}
                    {mark.remarks.trim() && <> · “{mark.remarks.trim()}”</>}
                  </p>
                </div>
              </div>
              <div className="flex items-center justify-end gap-1 pl-10 sm:pl-0">
                <StatusSegments
                  name={s.full_name}
                  value={mark.status}
                  onChange={(status) => setMark(s, { status })}
                  disabled={!canMark}
                />
                <RemarksPopover
                  name={s.full_name}
                  mark={mark}
                  onChange={(remarks) => setMark(s, { remarks })}
                  readOnly={!canMark}
                />
              </div>
            </li>
          );
        })}
        {filtered.length === 0 && (
          <li className="py-10 text-center text-sm text-muted-foreground">
            No students match “{search}”.
          </li>
        )}
      </ul>
    );
  }

  const ready = !!data && students.length > 0;

  return (
    <section className="rounded-2xl border border-border/80 bg-card shadow-xs">
      <header className="flex flex-col gap-4 border-b border-border/70 p-4 sm:p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 items-start gap-2">
            {onBack && (
              <Button
                variant="ghost"
                size="icon"
                className="-ml-2 h-9 w-9 shrink-0"
                aria-label="Back to sections"
                onClick={onBack}
              >
                <ArrowLeft className="h-4 w-4" />
              </Button>
            )}
            <div className="min-w-0">
              <h2 className="truncate text-lg font-semibold">
                {rosterTitle(data)}
              </h2>
              <p className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
                <span className="inline-flex items-center gap-1">
                  <CalendarDays className="h-3.5 w-3.5" />
                  {dateLabel}
                </span>
                <span>·</span>
                <span>{sessionLabel}</span>
                {data?.section.room_number && (
                  <>
                    <span>·</span>
                    <span>Room {data.section.room_number}</span>
                  </>
                )}
              </p>
            </div>
          </div>
          {data && (
            <Badge variant={data.is_marked ? "secondary" : "outline"}>
              {data.is_marked
                ? `Recorded · ${data.summary.total - data.summary.unmarked}/${data.summary.total}`
                : "Not yet taken"}
            </Badge>
          )}
        </div>

        {ready && (
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div className="relative sm:w-64">
              <Search className="absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search name, admission or roll no."
                className="h-9 pl-8"
              />
            </div>
            {canMark && (
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => markAll("present")}
                >
                  <CheckCheck className="mr-1.5 h-4 w-4 text-emerald-600" />
                  Mark All Present
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => markAll("absent")}
                >
                  <UserX className="mr-1.5 h-4 w-4 text-rose-600" />
                  Mark All Absent
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={Object.keys(edits).length === 0}
                  onClick={() => setEdits({})}
                  title="Discard unsaved changes"
                >
                  <RotateCcw className="mr-1.5 h-4 w-4" />
                  Clear
                </Button>
              </div>
            )}
          </div>
        )}
      </header>

      <div className="p-4 sm:p-5">{body}</div>

      {ready && (
        <footer className="sticky bottom-0 z-10 flex flex-col gap-3 rounded-b-2xl border-t border-border/70 bg-card/95 px-4 py-3 backdrop-blur supports-[backdrop-filter]:bg-card/80 sm:flex-row sm:items-center sm:justify-between sm:px-5">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            {STATUSES.map((status) => (
              <CounterPill
                key={status}
                status={status}
                count={counts[status]}
              />
            ))}
            <span className="text-xs text-muted-foreground">
              Unmarked <span className="tabular-nums">{counts.unmarked}</span>
            </span>
          </div>
          <div className="flex items-center gap-3">
            {isFuture && (
              <span className="text-xs text-muted-foreground">
                Future dates cannot be recorded
              </span>
            )}
            {!canMark && (
              <span className="text-xs text-muted-foreground">
                Your role can view this register but not record it
              </span>
            )}
            <Button
              onClick={() => save.mutate()}
              disabled={
                changed.length === 0 || isFuture || !canMark || save.isPending
              }
            >
              <Save className="mr-1.5 h-4 w-4" />
              {save.isPending
                ? "Saving…"
                : changed.length > 0
                  ? `Save Attendance (${changed.length})`
                  : "Save Attendance"}
            </Button>
          </div>
        </footer>
      )}
    </section>
  );
}

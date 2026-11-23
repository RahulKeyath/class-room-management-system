import { Fragment, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  AlertTriangle,
  BellRing,
  BookOpen,
  CalendarClock,
  Loader2,
  Pencil,
  Plus,
  Trash2,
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
import { Button, buttonVariants } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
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
import { Switch } from "@/components/ui/switch";
import { api, apiErrorMessage, type TimetablePeriod } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { breakIcon, formatMinutes, timeRange, toMinutes } from "../lib";

const DEFAULT_START = "08:00";
const PERIOD_MINUTES = 45;
const BREAK_MINUTES = 15;

// Common intervals, offered as one-click starting points for a new break
const BREAK_PRESETS = ["Recess", "Lunch Break", "Passing Time"];

interface PeriodForm {
  name: string;
  periodNumber: string;
  start: string; // "HH:MM"
  end: string; // "HH:MM"
  isBreak: boolean;
}

// What the editor is open on: a new period, or an existing one
type Editing = { period?: TimetablePeriod };

function addMinutes(clock: string, minutes: number) {
  const total = Math.min(toMinutes(clock) + minutes, 23 * 60 + 59);
  return `${String(Math.floor(total / 60)).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
}

function classCount(n: number) {
  return `${n} class${n === 1 ? "" : "es"}`;
}

// A new period follows the last one, numbered and named after it
function newPeriodForm(
  periods: TimetablePeriod[],
  isBreak = false,
): PeriodForm {
  const last = periods[periods.length - 1];
  const start = last?.end_time ?? DEFAULT_START;
  const number = Math.max(0, ...periods.map((p) => p.period_number)) + 1;
  const teaching = periods.filter((p) => !p.is_break).length;
  return {
    name: isBreak ? "" : `Period ${teaching + 1}`,
    periodNumber: String(number),
    start,
    end: addMinutes(start, isBreak ? BREAK_MINUTES : PERIOD_MINUTES),
    isBreak,
  };
}

function formFor(period: TimetablePeriod): PeriodForm {
  return {
    name: period.name,
    periodNumber: String(period.period_number),
    start: period.start_time,
    end: period.end_time,
    isBreak: period.is_break,
  };
}

/**
 * Everything wrong with the form, checked against the rest of the bell schedule
 * as the server will: times in order, no shared time, a free period number,
 * and no classes left stranded in a break.
 */
function validate(
  form: PeriodForm,
  others: TimetablePeriod[],
  editing?: TimetablePeriod,
) {
  const problems: string[] = [];
  const number = Number(form.periodNumber);
  if (!form.name.trim()) problems.push("Give the period a name.");
  if (!Number.isInteger(number) || number < 1 || number > 50) {
    problems.push("Period number must be between 1 and 50.");
  } else {
    const taken = others.find((p) => p.period_number === number);
    if (taken)
      problems.push(
        `Period number ${number} is already used by ${taken.name}.`,
      );
  }

  let minutes = 0;
  if (!form.start || !form.end) {
    problems.push("Set both a start and an end time.");
  } else {
    minutes = toMinutes(form.end) - toMinutes(form.start);
    if (minutes <= 0) {
      problems.push("End time must be after the start time.");
    } else {
      // Touching ends are fine: 09:15–10:00 and 10:00–10:45 do not overlap
      for (const p of others) {
        if (form.start < p.end_time && form.end > p.start_time) {
          problems.push(
            `Overlaps ${p.name} (${timeRange(p.start_time, p.end_time)}).`,
          );
        }
      }
    }
  }

  const booked = editing?.scheduled_classes ?? 0;
  if (form.isBreak && editing && !editing.is_break && booked > 0) {
    problems.push(
      `${classCount(booked)} ${booked === 1 ? "is" : "are"} booked into ${editing.name}. Move or remove them before making it a break.`,
    );
  }
  return { problems, minutes };
}

/**
 * The institution's bell schedule as a timeline, where administrators add,
 * retime, reclassify and remove periods and breaks. Classes follow their
 * period, so retiming one moves every class booked into it.
 */
export function PeriodManagerDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { user } = useAuth();
  const [editing, setEditing] = useState<Editing | null>(null);
  const [deleting, setDeleting] = useState<TimetablePeriod | null>(null);

  const periods = useQuery({
    queryKey: ["timetable-periods", user.institution_id],
    queryFn: api.getTimetablePeriods,
    enabled: open,
  });
  const sorted = [...(periods.data ?? [])].sort((a, b) =>
    a.start_time.localeCompare(b.start_time),
  );
  const teaching = sorted.filter((p) => !p.is_break).length;
  const first = sorted[0];
  const last = sorted[sorted.length - 1];

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next) setEditing(null);
        onOpenChange(next);
      }}
    >
      <SheetContent className="flex w-full flex-col gap-0 p-0 sm:max-w-xl">
        <SheetHeader className="border-b border-border/80 px-6 pb-4 pt-6 text-left">
          <SheetTitle className="flex items-center gap-2">
            <BellRing className="h-5 w-5 text-primary" />
            Bell Schedule
          </SheetTitle>
          <SheetDescription>
            Periods and breaks for every day of the week. Retiming a period
            moves all classes booked into it.
          </SheetDescription>
          {first && last && (
            <div className="flex flex-wrap gap-2 pt-1">
              <Badge variant="secondary" className="gap-1 font-medium">
                <BookOpen className="h-3 w-3" />
                {teaching} period{teaching === 1 ? "" : "s"}
              </Badge>
              <Badge variant="secondary" className="font-medium">
                {sorted.length - teaching} break
                {sorted.length - teaching === 1 ? "" : "s"}
              </Badge>
              <Badge variant="secondary" className="gap-1 font-medium">
                <CalendarClock className="h-3 w-3" />
                {timeRange(first.start_time, last.end_time)} ·{" "}
                {formatMinutes(
                  toMinutes(last.end_time) - toMinutes(first.start_time),
                )}
              </Badge>
            </div>
          )}
        </SheetHeader>

        <div className="flex-1 overflow-y-auto px-6 py-5">
          {periods.error ? (
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertTitle>Bell schedule unavailable</AlertTitle>
              <AlertDescription>
                {apiErrorMessage(periods.error)}
              </AlertDescription>
            </Alert>
          ) : periods.isLoading ? (
            <div className="space-y-2">
              {Array.from({ length: 6 }, (_, i) => (
                <Skeleton key={i} className="h-16 w-full rounded-xl" />
              ))}
            </div>
          ) : (
            <div className="space-y-4">
              {editing && !editing.period ? (
                <PeriodEditor
                  key="new"
                  periods={sorted}
                  onDone={() => setEditing(null)}
                />
              ) : (
                <Button
                  variant="outline"
                  className="w-full border-dashed"
                  onClick={() => setEditing({})}
                >
                  <Plus className="h-4 w-4" />
                  Add period or break
                </Button>
              )}

              {sorted.length === 0 && !editing && (
                <p className="py-8 text-center text-sm text-muted-foreground">
                  No periods yet. Add the first period of the school day to
                  start scheduling classes.
                </p>
              )}

              <ol className="space-y-1.5">
                {sorted.map((period, i) => {
                  const prev = sorted[i - 1];
                  const gap = prev
                    ? toMinutes(period.start_time) - toMinutes(prev.end_time)
                    : 0;
                  return (
                    <Fragment key={period.id}>
                      {gap > 0 && (
                        <li
                          aria-hidden
                          className="flex items-center gap-2 pl-[19px] text-[11px] text-muted-foreground"
                        >
                          <span className="h-4 border-l border-dashed border-border" />
                          {formatMinutes(gap)} between periods
                        </li>
                      )}
                      <li>
                        {editing?.period?.id === period.id ? (
                          <PeriodEditor
                            key={period.id}
                            periods={sorted}
                            period={period}
                            onDone={() => setEditing(null)}
                          />
                        ) : (
                          <PeriodRow
                            period={period}
                            onEdit={() => setEditing({ period })}
                            onDelete={() => setDeleting(period)}
                          />
                        )}
                      </li>
                    </Fragment>
                  );
                })}
              </ol>
            </div>
          )}
        </div>
      </SheetContent>

      <DeletePeriodDialog
        period={deleting}
        onOpenChange={(next) => !next && setDeleting(null)}
      />
    </Sheet>
  );
}

function PeriodRow({
  period,
  onEdit,
  onDelete,
}: {
  period: TimetablePeriod;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const Icon = period.is_break ? breakIcon(period.name) : BookOpen;
  const minutes = toMinutes(period.end_time) - toMinutes(period.start_time);
  const booked = period.scheduled_classes ?? 0;
  return (
    <div
      className={cn(
        "group flex items-center gap-3 rounded-xl border px-3 py-2.5 transition-colors",
        period.is_break
          ? "border-dashed border-amber-500/30 bg-amber-500/[0.04]"
          : "border-border/80 bg-card hover:border-blue-500/30",
      )}
    >
      <span
        className={cn(
          "flex h-9 w-9 shrink-0 items-center justify-center rounded-lg",
          period.is_break
            ? "bg-amber-500/10 text-amber-700 dark:text-amber-300"
            : "bg-blue-500/10 text-blue-600 dark:text-blue-300",
        )}
      >
        <Icon className="h-4 w-4" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <p className="truncate text-sm font-semibold">{period.name}</p>
          <span
            className={cn(
              "rounded-md px-1.5 py-0.5 text-[10px] font-semibold",
              period.is_break
                ? "bg-amber-500/15 text-amber-800 dark:text-amber-300"
                : "bg-blue-500/10 text-blue-700 dark:text-blue-300",
            )}
          >
            {formatMinutes(minutes)}
            {period.is_break ? " break" : ""}
          </span>
        </div>
        <p className="mt-0.5 text-xs text-muted-foreground">
          <span className="font-mono tabular-nums">
            {timeRange(period.start_time, period.end_time)}
          </span>
          {" · "}#{period.period_number}
          {!period.is_break && (
            <>
              {" · "}
              <span className={cn(booked > 0 && "font-medium text-foreground")}>
                {classCount(booked)} / week
              </span>
            </>
          )}
        </p>
      </div>
      <div className="flex shrink-0 gap-0.5 sm:opacity-60 sm:transition-opacity sm:group-hover:opacity-100 sm:group-focus-within:opacity-100">
        <Button
          size="icon"
          variant="ghost"
          className="h-8 w-8"
          aria-label={`Edit ${period.name}`}
          onClick={onEdit}
        >
          <Pencil className="h-3.5 w-3.5" />
        </Button>
        <Button
          size="icon"
          variant="ghost"
          className="h-8 w-8 hover:bg-destructive/10 hover:text-destructive"
          aria-label={`Delete ${period.name}`}
          onClick={onDelete}
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      </div>
    </div>
  );
}

function PeriodEditor({
  periods,
  period,
  onDone,
}: {
  periods: TimetablePeriod[];
  period?: TimetablePeriod;
  onDone: () => void;
}) {
  const queryClient = useQueryClient();
  const [form, setForm] = useState<PeriodForm>(() =>
    period ? formFor(period) : newPeriodForm(periods),
  );
  const [touched, setTouched] = useState(false);
  const others = periods.filter((p) => p.id !== period?.id);
  const { problems, minutes } = validate(form, others, period);
  const set = (patch: Partial<PeriodForm>) => {
    setTouched(true);
    setForm((f) => ({ ...f, ...patch }));
  };

  const mutation = useMutation({
    mutationFn: () => {
      const payload = {
        name: form.name.trim(),
        period_number: Number(form.periodNumber),
        start_time: form.start,
        end_time: form.end,
        is_break: form.isBreak,
      };
      return period
        ? api.updateTimetablePeriod(period.id, {
            ...payload,
            sort_order: period.sort_order,
          })
        : api.createTimetablePeriod(payload);
    },
    onSuccess: async (saved) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["timetable-periods"] }),
        queryClient.invalidateQueries({ queryKey: ["timetable"] }),
      ]);
      const moved =
        period &&
        (period.start_time !== saved.start_time ||
          period.end_time !== saved.end_time);
      const booked = period?.scheduled_classes ?? 0;
      toast.success(period ? `${saved.name} updated` : `${saved.name} added`, {
        description:
          moved && booked > 0
            ? `${classCount(booked)} now run ${timeRange(saved.start_time, saved.end_time)}.`
            : undefined,
      });
      onDone();
    },
    onError: (err) => {
      toast.error(period ? "Could not update period" : "Could not add period", {
        description: apiErrorMessage(err),
      });
    },
  });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (problems.length === 0) mutation.mutate();
  };

  const Icon = form.isBreak ? breakIcon(form.name) : BookOpen;
  const idPrefix = `period-${period?.id ?? "new"}`;

  return (
    <form
      onSubmit={submit}
      className={cn(
        "space-y-4 rounded-xl border-2 p-4 shadow-sm",
        form.isBreak
          ? "border-amber-500/40 bg-amber-500/[0.03]"
          : "border-primary/40 bg-card",
      )}
    >
      <div className="flex items-center gap-2">
        <Icon
          className={cn(
            "h-4 w-4",
            form.isBreak
              ? "text-amber-600 dark:text-amber-300"
              : "text-blue-600 dark:text-blue-300",
          )}
        />
        <p className="text-sm font-semibold">
          {period
            ? `Edit ${period.name}`
            : form.isBreak
              ? "New break"
              : "New period"}
        </p>
      </div>

      {!period && form.isBreak && (
        <div className="flex flex-wrap gap-1.5">
          {BREAK_PRESETS.map((preset) => (
            <button
              key={preset}
              type="button"
              onClick={() => set({ name: preset })}
              className={cn(
                "rounded-full border px-2.5 py-0.5 text-xs font-medium transition-colors",
                form.name === preset
                  ? "border-amber-500/50 bg-amber-500/15 text-amber-800 dark:text-amber-200"
                  : "border-border text-muted-foreground hover:border-amber-500/40 hover:text-foreground",
              )}
            >
              {preset}
            </button>
          ))}
        </div>
      )}

      <div className="grid gap-3 sm:grid-cols-[1fr_96px]">
        <div className="space-y-1.5">
          <Label htmlFor={`${idPrefix}-name`}>Name</Label>
          <Input
            id={`${idPrefix}-name`}
            value={form.name}
            maxLength={50}
            placeholder={form.isBreak ? "Lunch Break" : "Period 1"}
            onChange={(e) => set({ name: e.target.value })}
            autoFocus
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${idPrefix}-number`}>Number</Label>
          <Input
            id={`${idPrefix}-number`}
            type="number"
            min={1}
            max={50}
            value={form.periodNumber}
            onChange={(e) => set({ periodNumber: e.target.value })}
          />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3">
        <div className="space-y-1.5">
          <Label htmlFor={`${idPrefix}-start`}>Starts</Label>
          <Input
            id={`${idPrefix}-start`}
            type="time"
            value={form.start}
            onChange={(e) => set({ start: e.target.value })}
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${idPrefix}-end`}>Ends</Label>
          <Input
            id={`${idPrefix}-end`}
            type="time"
            value={form.end}
            onChange={(e) => set({ end: e.target.value })}
          />
        </div>
      </div>

      <div className="flex items-center justify-between gap-3 rounded-lg border border-border/80 bg-background px-3 py-2.5">
        <div>
          <Label htmlFor={`${idPrefix}-break`} className="text-sm">
            Break / interval
          </Label>
          <p className="text-xs text-muted-foreground">
            Recess, lunch or passing time. No classes can be booked into it.
          </p>
        </div>
        <Switch
          id={`${idPrefix}-break`}
          checked={form.isBreak}
          onCheckedChange={(isBreak) => {
            // A new period switched to a break starts from a break's usual length
            if (!period && !touched) {
              setForm({ ...newPeriodForm(periods, isBreak), isBreak });
              return;
            }
            set({ isBreak });
          }}
        />
      </div>

      <div className="flex flex-wrap items-center gap-2 text-xs">
        {minutes > 0 && (
          <span
            className={cn(
              "rounded-md px-2 py-0.5 font-semibold",
              form.isBreak
                ? "bg-amber-500/15 text-amber-800 dark:text-amber-300"
                : "bg-blue-500/10 text-blue-700 dark:text-blue-300",
            )}
          >
            {formatMinutes(minutes)}
            {form.isBreak ? " break" : ""}
          </span>
        )}
        {period && (period.scheduled_classes ?? 0) > 0 && !form.isBreak && (
          <span className="text-muted-foreground">
            {classCount(period.scheduled_classes ?? 0)} per week follow this
            period's times.
          </span>
        )}
      </div>

      {problems.length > 0 && (touched || period) && (
        <ul className="space-y-1 rounded-lg bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {problems.map((p) => (
            <li key={p} className="flex items-start gap-1.5">
              <AlertTriangle className="mt-0.5 h-3 w-3 shrink-0" />
              {p}
            </li>
          ))}
        </ul>
      )}

      <div className="flex justify-end gap-2">
        <Button
          type="button"
          variant="ghost"
          onClick={onDone}
          disabled={mutation.isPending}
        >
          Cancel
        </Button>
        <Button
          type="submit"
          disabled={mutation.isPending || problems.length > 0}
        >
          {mutation.isPending && <Loader2 className="h-4 w-4 animate-spin" />}
          {period ? "Save changes" : form.isBreak ? "Add break" : "Add period"}
        </Button>
      </div>
    </form>
  );
}

function DeletePeriodDialog({
  period,
  onOpenChange,
}: {
  period: TimetablePeriod | null;
  onOpenChange: (open: boolean) => void;
}) {
  const queryClient = useQueryClient();
  const [confirmed, setConfirmed] = useState(false);
  const booked = period?.scheduled_classes ?? 0;

  const mutation = useMutation({
    mutationFn: (p: TimetablePeriod) =>
      api.deleteTimetablePeriod(p.id, (p.scheduled_classes ?? 0) > 0),
    onSuccess: async (_, p) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["timetable-periods"] }),
        queryClient.invalidateQueries({ queryKey: ["timetable"] }),
      ]);
      toast.success(`${p.name} deleted`, {
        description:
          (p.scheduled_classes ?? 0) > 0
            ? `${classCount(p.scheduled_classes ?? 0)} removed from the timetable.`
            : undefined,
      });
      close();
    },
    onError: (err) => {
      toast.error("Could not delete period", {
        description: apiErrorMessage(err),
      });
    },
  });

  const close = () => {
    setConfirmed(false);
    onOpenChange(false);
  };

  return (
    <AlertDialog
      open={period !== null}
      onOpenChange={(next) => !next && close()}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete {period?.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {period &&
              `${period.name} (${timeRange(period.start_time, period.end_time)}) will be removed from the bell schedule for every day of the week.`}
          </AlertDialogDescription>
        </AlertDialogHeader>

        {booked > 0 && (
          <div className="space-y-3 rounded-lg border border-destructive/30 bg-destructive/5 p-3">
            <p className="flex items-start gap-2 text-sm text-destructive">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>
                {classCount(booked)} {booked === 1 ? "is" : "are"} booked into
                this period across all terms and will be deleted with it.
              </span>
            </p>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={confirmed}
                onCheckedChange={(v) => setConfirmed(v === true)}
              />
              Also delete the {classCount(booked)}
            </label>
          </div>
        )}

        <AlertDialogFooter>
          <AlertDialogCancel disabled={mutation.isPending}>
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            className={buttonVariants({ variant: "destructive" })}
            disabled={mutation.isPending || (booked > 0 && !confirmed)}
            onClick={(e) => {
              // Stay open until the request settles; success closes it
              e.preventDefault();
              if (period) mutation.mutate(period);
            }}
          >
            {mutation.isPending
              ? "Deleting…"
              : booked > 0
                ? `Delete period and ${classCount(booked)}`
                : "Delete period"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

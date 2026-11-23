import { useState, type ReactNode } from "react";
import { format } from "date-fns";
import {
  BookOpen,
  CalendarDays,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  DoorOpen,
  Pencil,
  Plus,
  Sunrise,
  Sunset,
  Trash2,
  Users,
} from "lucide-react";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Progress } from "@/components/ui/progress";
import type {
  DayOfWeek,
  DayTimetableResponse,
  TimetablePeriod,
  TimetableSlot,
} from "@/lib/api";
import { cn, initials } from "@/lib/utils";
import {
  breakIcon,
  formatMinutes,
  fromISODate,
  shiftISODate,
  subjectTone,
  timeRange,
  toISODate,
  toMinutes,
  useNow,
} from "../lib";

// How a date sits relative to today, for the navigator's subtitle
function relativeLabel(iso: string, today: string) {
  if (iso === today) return "Today";
  if (iso === shiftISODate(today, -1)) return "Yesterday";
  if (iso === shiftISODate(today, 1)) return "Tomorrow";
  const days = Math.round(
    (fromISODate(iso).getTime() - fromISODate(today).getTime()) / 86_400_000,
  );
  return days > 0 ? `In ${days} days` : `${-days} days ago`;
}

/** Previous day, a calendar to jump anywhere, Today, and next day. */
export function DateNavigator({
  date,
  onChange,
}: {
  date: string;
  onChange: (date: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const today = toISODate(useNow());
  const selected = fromISODate(date);

  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="flex items-center rounded-lg border border-border/80 bg-background shadow-xs">
        <Button
          variant="ghost"
          size="icon"
          className="h-9 w-9 rounded-r-none"
          aria-label="Previous day"
          onClick={() => onChange(shiftISODate(date, -1))}
        >
          <ChevronLeft className="h-4 w-4" />
        </Button>
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <button
              type="button"
              className="flex h-9 min-w-[210px] items-center gap-2 border-x border-border/80 px-3 text-left text-sm transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-label="Pick a date"
            >
              <CalendarDays className="h-4 w-4 shrink-0 text-muted-foreground" />
              <span className="min-w-0 leading-tight">
                <span className="block font-semibold">
                  {format(selected, "EEEE, MMM d, yyyy")}
                </span>
                <span className="block text-[11px] text-muted-foreground">
                  {relativeLabel(date, today)}
                </span>
              </span>
            </button>
          </PopoverTrigger>
          <PopoverContent className="w-auto p-0" align="start">
            <Calendar
              mode="single"
              selected={selected}
              defaultMonth={selected}
              weekStartsOn={1}
              onSelect={(d) => {
                if (!d) return;
                onChange(toISODate(d));
                setOpen(false);
              }}
            />
          </PopoverContent>
        </Popover>
        <Button
          variant="ghost"
          size="icon"
          className="h-9 w-9 rounded-l-none"
          aria-label="Next day"
          onClick={() => onChange(shiftISODate(date, 1))}
        >
          <ChevronRight className="h-4 w-4" />
        </Button>
      </div>
      <Button
        variant="outline"
        size="sm"
        className="h-9"
        disabled={date === today}
        onClick={() => onChange(today)}
      >
        Today
      </Button>
    </div>
  );
}

type Phase = "past" | "now" | "next" | "later";

interface DayAgendaProps {
  day: DayTimetableResponse;
  canManage: boolean;
  notice?: ReactNode; // shown above the day, e.g. when the section is of another term
  onAdd: (day: DayOfWeek, period: TimetablePeriod) => void;
  onEdit: (slot: TimetableSlot) => void;
  onDelete: (slot: TimetableSlot) => void;
}

/**
 * One date as a timeline of its periods and breaks. Viewed today, the period
 * under way is marked live with its progress, finished ones are dimmed and the
 * next one counts down. "Today" is the viewer's own, by their clock.
 */
export function DayAgenda({
  day,
  canManage,
  notice,
  onAdd,
  onEdit,
  onDelete,
}: DayAgendaProps) {
  const now = useNow();
  const isToday = day.date === toISODate(now);
  const nowMinutes =
    now.getHours() * 60 + now.getMinutes() + now.getSeconds() / 60;
  const slotAt = new Map(day.slots.map((s) => [s.period_id, s]));

  const phaseOf = (p: TimetablePeriod): Phase | undefined => {
    if (!isToday) return undefined;
    if (nowMinutes >= toMinutes(p.end_time)) return "past";
    if (nowMinutes >= toMinutes(p.start_time)) return "now";
    return undefined;
  };
  // The first period still to start today, which counts down
  const upcoming = isToday
    ? day.periods.find((p) => toMinutes(p.start_time) > nowMinutes)
    : undefined;
  const first = day.periods[0];
  const last = day.periods[day.periods.length - 1];
  const teaching = day.periods.filter((p) => !p.is_break).length;

  if (!day.term) {
    return (
      <EmptyDay
        title="No academic term on this date"
        detail={`${format(fromISODate(day.date), "EEEE, MMMM d, yyyy")} falls outside every academic term, so no classes are scheduled.`}
      />
    );
  }

  return (
    <div className="space-y-4">
      {notice}
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <Chip icon={CalendarDays}>
          {day.term.name}
          {!day.term.is_current && (
            <span className="text-muted-foreground/80"> · not current</span>
          )}
        </Chip>
        <Chip icon={BookOpen}>
          {day.slots.length} of {teaching} period{teaching === 1 ? "" : "s"}{" "}
          booked
        </Chip>
        {first && last && (
          <Chip icon={Clock}>{timeRange(first.start_time, last.end_time)}</Chip>
        )}
      </div>

      {isToday && first && last && nowMinutes < toMinutes(first.start_time) && (
        <DayEdge icon={Sunrise}>
          The school day starts at {first.start_time}, in{" "}
          {formatMinutes(Math.ceil(toMinutes(first.start_time) - nowMinutes))}.
        </DayEdge>
      )}

      {day.slots.length === 0 && (
        <p className="rounded-xl border border-dashed border-border/80 px-4 py-3 text-center text-sm text-muted-foreground">
          No classes are scheduled on {day.day_name}s
          {day.perspective === "teacher"
            ? " for this teacher"
            : " for this section"}
          .
        </p>
      )}

      <ol className="relative space-y-2">
        {day.periods.map((period) => {
          const phase =
            period === upcoming ? "next" : (phaseOf(period) ?? "later");
          return (
            <AgendaRow
              key={period.id}
              period={period}
              slot={slotAt.get(period.id)}
              phase={phase}
              live={isToday}
              nowMinutes={nowMinutes}
              perspective={day.perspective}
              canManage={canManage}
              onAdd={() => onAdd(day.day_of_week, period)}
              onEdit={onEdit}
              onDelete={onDelete}
            />
          );
        })}
      </ol>

      {isToday && last && nowMinutes >= toMinutes(last.end_time) && (
        <DayEdge icon={Sunset}>
          The school day ended at {last.end_time}.
        </DayEdge>
      )}
    </div>
  );
}

function AgendaRow({
  period,
  slot,
  phase,
  live,
  nowMinutes,
  perspective,
  canManage,
  onAdd,
  onEdit,
  onDelete,
}: {
  period: TimetablePeriod;
  slot?: TimetableSlot;
  phase: Phase;
  live: boolean;
  nowMinutes: number;
  perspective: DayTimetableResponse["perspective"];
  canManage: boolean;
  onAdd: () => void;
  onEdit: (slot: TimetableSlot) => void;
  onDelete: (slot: TimetableSlot) => void;
}) {
  const start = toMinutes(period.start_time);
  const length = toMinutes(period.end_time) - start;
  const elapsed = Math.max(0, Math.min(length, nowMinutes - start));

  let body: ReactNode;
  if (period.is_break) {
    const Icon = breakIcon(period.name);
    body = (
      <div className="flex items-center gap-2.5 rounded-xl border border-dashed border-amber-500/30 bg-amber-500/[0.05] px-3.5 py-2.5 text-sm">
        <Icon className="h-4 w-4 text-amber-700 dark:text-amber-300" />
        <span className="font-medium">{period.name}</span>
        <span className="rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-800 dark:text-amber-300">
          {formatMinutes(length)} break
        </span>
      </div>
    );
  } else if (slot) {
    const tone = subjectTone(slot.course_code, slot.course_name);
    body = (
      <div
        className={cn(
          "group relative overflow-hidden rounded-xl border py-3 pl-4 pr-3",
          tone.card,
        )}
      >
        <span className={cn("absolute inset-y-0 left-0 w-1", tone.accent)} />
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <p className="font-semibold leading-tight">{slot.course_name}</p>
              <span
                className={cn(
                  "rounded-md px-1.5 py-0.5 text-[10px] font-bold tracking-wide",
                  tone.chip,
                )}
              >
                {slot.course_code}
              </span>
            </div>
            <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs opacity-85">
              {perspective === "section" ? (
                <span className="inline-flex items-center gap-1.5">
                  <Avatar className="h-5 w-5">
                    <AvatarFallback className="bg-background/70 text-[9px] font-semibold">
                      {initials(slot.teacher_name)}
                    </AvatarFallback>
                  </Avatar>
                  {slot.teacher_name}
                </span>
              ) : (
                <span className="inline-flex items-center gap-1.5">
                  <Users className="h-3.5 w-3.5" />
                  {slot.class_name}
                </span>
              )}
              <span className="inline-flex items-center gap-1.5">
                <DoorOpen className="h-3.5 w-3.5" />
                {slot.room_number ? `Room ${slot.room_number}` : "No room set"}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <Clock className="h-3.5 w-3.5" />
                {period.name} · {formatMinutes(length)}
              </span>
            </div>
          </div>
          {canManage && (
            <div className="flex shrink-0 gap-0.5 sm:opacity-0 sm:transition-opacity sm:group-hover:opacity-100 sm:group-focus-within:opacity-100">
              <Button
                size="icon"
                variant="ghost"
                className="h-7 w-7 hover:bg-background/70"
                aria-label={`Edit ${slot.course_name}`}
                onClick={() => onEdit(slot)}
              >
                <Pencil className="h-3.5 w-3.5" />
              </Button>
              <Button
                size="icon"
                variant="ghost"
                className="h-7 w-7 hover:bg-destructive/15 hover:text-destructive"
                aria-label={`Delete ${slot.course_name}`}
                onClick={() => onDelete(slot)}
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </div>
          )}
        </div>
      </div>
    );
  } else {
    body = (
      <div className="flex items-center justify-between gap-2 rounded-xl border border-dashed border-border/70 px-3.5 py-2.5 text-sm text-muted-foreground">
        <span>
          <span className="font-medium text-foreground/70">{period.name}</span>
          {" · "}Free period
        </span>
        {canManage && (
          <Button
            variant="ghost"
            size="sm"
            className="h-7 gap-1 text-xs"
            onClick={onAdd}
          >
            <Plus className="h-3.5 w-3.5" />
            Add class
          </Button>
        )}
      </div>
    );
  }

  return (
    <li
      className={cn(
        "grid grid-cols-[56px_1fr] gap-3 sm:grid-cols-[72px_1fr]",
        phase === "past" && "opacity-55",
      )}
      aria-current={phase === "now" ? "time" : undefined}
    >
      <div className="pt-2 text-right font-mono text-xs tabular-nums">
        <p className={cn("font-semibold", phase === "now" && "text-primary")}>
          {period.start_time}
        </p>
        <p className="text-muted-foreground">{period.end_time}</p>
      </div>
      <div
        className={cn(
          "min-w-0 space-y-2",
          phase === "now" &&
            "rounded-2xl bg-primary/[0.04] p-2 ring-2 ring-primary/40 -m-2",
        )}
      >
        {phase === "now" && (
          <div className="flex flex-wrap items-center justify-between gap-2 px-1">
            <span className="inline-flex items-center gap-2 text-xs font-semibold text-primary">
              <span className="relative flex h-2.5 w-2.5">
                <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-primary opacity-60" />
                <span className="relative inline-flex h-2.5 w-2.5 rounded-full bg-primary" />
              </span>
              Happening Now
            </span>
            <span className="text-[11px] tabular-nums text-muted-foreground">
              {Math.floor(elapsed)} of {length} min ·{" "}
              {formatMinutes(Math.max(1, Math.ceil(length - elapsed)))} left
            </span>
          </div>
        )}
        {body}
        {phase === "now" && (
          <Progress
            value={(elapsed / length) * 100}
            className="h-1.5"
            aria-label={`${period.name} progress`}
          />
        )}
        {phase === "next" && live && (
          <p className="px-1 text-[11px] font-medium text-muted-foreground">
            Up next · starts in{" "}
            {formatMinutes(Math.max(1, Math.ceil(start - nowMinutes)))}
          </p>
        )}
        {phase === "past" && slot && (
          <p className="inline-flex items-center gap-1 px-1 text-[11px] text-muted-foreground">
            <CheckCircle2 className="h-3 w-3" />
            Finished
          </p>
        )}
      </div>
    </li>
  );
}

function Chip({
  icon: Icon,
  children,
}: {
  icon: typeof Clock;
  children: ReactNode;
}) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-card px-3 py-1 font-medium text-muted-foreground">
      <Icon className="h-3.5 w-3.5" />
      {children}
    </span>
  );
}

function DayEdge({
  icon: Icon,
  children,
}: {
  icon: typeof Clock;
  children: ReactNode;
}) {
  return (
    <p className="flex items-center gap-2 rounded-xl bg-muted/50 px-3.5 py-2.5 text-sm text-muted-foreground">
      <Icon className="h-4 w-4 shrink-0" />
      {children}
    </p>
  );
}

function EmptyDay({ title, detail }: { title: string; detail: string }) {
  return (
    <div className="py-14 text-center">
      <CalendarDays className="mx-auto h-8 w-8 text-muted-foreground/50" />
      <p className="mt-3 text-sm font-medium">{title}</p>
      <p className="mx-auto mt-1 max-w-sm text-sm text-muted-foreground">
        {detail}
      </p>
    </div>
  );
}

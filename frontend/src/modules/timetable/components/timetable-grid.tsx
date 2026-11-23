import { Fragment, type ReactNode } from "react";
import {
  Clock,
  DoorOpen,
  Mail,
  Pencil,
  Plus,
  Trash2,
  Users,
} from "lucide-react";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import {
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
} from "@/components/ui/hover-card";
import type {
  DayOfWeek,
  TimetableGrid as Grid,
  TimetablePeriod,
  TimetableSlot,
} from "@/lib/api";
import { cn, initials } from "@/lib/utils";
import {
  ALL_DAYS,
  DAY_LABELS,
  WEEKDAYS,
  breakIcon,
  subjectTone,
  timeRange,
  todayDayOfWeek,
} from "../lib";

interface TimetableGridProps {
  grid: Grid;
  canManage: boolean;
  onAdd: (day: DayOfWeek, period: TimetablePeriod) => void;
  onEdit: (slot: TimetableSlot) => void;
  onDelete: (slot: TimetableSlot) => void;
}

/**
 * The week laid out on the institution's bell schedule: a column per day and a
 * row per period, with breaks as banners across the week. Weekends only appear
 * when something is scheduled on them.
 */
export function TimetableGrid({
  grid,
  canManage,
  onAdd,
  onEdit,
  onDelete,
}: TimetableGridProps) {
  const today = todayDayOfWeek();
  const days = ALL_DAYS.filter(
    (d) => WEEKDAYS.includes(d) || grid.slots.some((s) => s.day_of_week === d),
  );
  const slotAt = new Map(
    grid.slots.map((s) => [`${s.day_of_week}:${s.period_id}`, s]),
  );

  return (
    <div className="overflow-x-auto -mx-1 px-1 pb-1">
      <div
        className="grid gap-2 min-w-[860px]"
        style={{
          gridTemplateColumns: `128px repeat(${days.length}, minmax(140px, 1fr))`,
        }}
      >
        <div />
        {days.map((day) => (
          <div
            key={day}
            className={cn(
              "rounded-xl px-3 py-2.5 text-center",
              day === today
                ? "bg-primary text-primary-foreground shadow-sm"
                : "bg-muted/70 text-muted-foreground",
            )}
          >
            <p className="text-sm font-semibold">{DAY_LABELS[day]}</p>
            {day === today && (
              <p className="text-[10px] font-medium uppercase tracking-wider opacity-80">
                Today
              </p>
            )}
          </div>
        ))}

        {grid.periods.map((period) =>
          period.is_break ? (
            <BreakRow key={period.id} period={period} span={days.length} />
          ) : (
            <Fragment key={period.id}>
              <PeriodLabel period={period} />
              {days.map((day) => {
                const slot = slotAt.get(`${day}:${period.id}`);
                return (
                  <div
                    key={day}
                    className={cn(
                      "min-h-[92px] rounded-xl",
                      day === today && "bg-primary/[0.03]",
                    )}
                  >
                    {slot ? (
                      <SlotCard
                        slot={slot}
                        perspective={grid.perspective}
                        canManage={canManage}
                        onEdit={() => onEdit(slot)}
                        onDelete={() => onDelete(slot)}
                      />
                    ) : (
                      <EmptyCell
                        canManage={canManage}
                        label={`${DAY_LABELS[day]}, ${period.name}`}
                        onAdd={() => onAdd(day, period)}
                      />
                    )}
                  </div>
                );
              })}
            </Fragment>
          ),
        )}
      </div>
    </div>
  );
}

function PeriodLabel({ period }: { period: TimetablePeriod }) {
  return (
    <div className="flex flex-col justify-center pr-2 text-right">
      <p className="text-sm font-semibold text-foreground leading-tight">
        {period.name}
      </p>
      <p className="text-[11px] font-mono text-muted-foreground tabular-nums mt-0.5">
        {timeRange(period.start_time, period.end_time)}
      </p>
    </div>
  );
}

function BreakRow({ period, span }: { period: TimetablePeriod; span: number }) {
  const Icon = breakIcon(period.name);
  return (
    <>
      <div className="flex flex-col justify-center pr-2 text-right">
        <p className="text-[11px] font-mono text-muted-foreground tabular-nums">
          {timeRange(period.start_time, period.end_time)}
        </p>
      </div>
      <div
        className="flex items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-muted/30 py-2 text-xs font-medium text-muted-foreground"
        style={{ gridColumn: `span ${span} / span ${span}` }}
      >
        <Icon className="h-3.5 w-3.5" />
        <span className="uppercase tracking-[0.18em]">{period.name}</span>
      </div>
    </>
  );
}

function EmptyCell({
  canManage,
  label,
  onAdd,
}: {
  canManage: boolean;
  label: string;
  onAdd: () => void;
}) {
  if (!canManage) {
    return (
      <div className="h-full rounded-xl border border-dashed border-border/60 flex items-center justify-center text-[11px] text-muted-foreground/60">
        Free
      </div>
    );
  }
  return (
    <button
      type="button"
      onClick={onAdd}
      aria-label={`Add a class on ${label}`}
      className="group h-full w-full rounded-xl border border-dashed border-border/70 flex items-center justify-center gap-1 text-xs font-medium text-muted-foreground/60 transition-colors hover:border-primary/50 hover:bg-primary/5 hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <Plus className="h-3.5 w-3.5" />
      <span className="opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100 transition-opacity">
        Add
      </span>
    </button>
  );
}

function SlotCard({
  slot,
  perspective,
  canManage,
  onEdit,
  onDelete,
}: {
  slot: TimetableSlot;
  perspective: Grid["perspective"];
  canManage: boolean;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const tone = subjectTone(slot.course_code, slot.course_name);
  return (
    <HoverCard openDelay={300} closeDelay={80}>
      <HoverCardTrigger asChild>
        <div
          tabIndex={0}
          className={cn(
            "group relative h-full overflow-hidden rounded-xl border py-2 pl-3.5 pr-2 text-xs transition-shadow hover:shadow-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
            tone.card,
          )}
        >
          <span className={cn("absolute inset-y-0 left-0 w-1", tone.accent)} />
          <div className="flex items-start justify-between gap-1.5">
            <p className="font-semibold leading-tight line-clamp-2">
              {slot.course_name}
            </p>
            <span
              className={cn(
                "shrink-0 rounded-md px-1.5 py-0.5 text-[10px] font-bold tracking-wide",
                tone.chip,
              )}
            >
              {slot.course_code}
            </span>
          </div>

          {perspective === "section" ? (
            <div className="mt-2 flex items-center gap-1.5 min-w-0">
              <Avatar className="h-5 w-5">
                <AvatarFallback className="text-[9px] font-semibold bg-background/70">
                  {initials(slot.teacher_name)}
                </AvatarFallback>
              </Avatar>
              <span className="truncate opacity-80">{slot.teacher_name}</span>
            </div>
          ) : (
            <div className="mt-2 flex items-center gap-1.5 min-w-0 opacity-80">
              <Users className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">{slot.class_name}</span>
            </div>
          )}

          <div className="mt-1.5 flex items-center justify-between gap-1">
            {slot.room_number ? (
              <span className="inline-flex items-center gap-1 rounded-md bg-background/60 px-1.5 py-0.5 text-[10px] font-medium">
                <DoorOpen className="h-3 w-3" />
                Room {slot.room_number}
              </span>
            ) : (
              <span />
            )}
            {canManage && (
              <div className="flex gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100">
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="h-6 w-6 hover:bg-background/70"
                  aria-label={`Edit ${slot.course_name}`}
                  onClick={onEdit}
                >
                  <Pencil className="h-3 w-3" />
                </Button>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="h-6 w-6 hover:bg-destructive/15 hover:text-destructive"
                  aria-label={`Delete ${slot.course_name}`}
                  onClick={onDelete}
                >
                  <Trash2 className="h-3 w-3" />
                </Button>
              </div>
            )}
          </div>
        </div>
      </HoverCardTrigger>
      <HoverCardContent className="w-72" side="top">
        <div className="flex items-start gap-3">
          <span className={cn("mt-1 h-8 w-1 rounded-full", tone.accent)} />
          <div className="min-w-0 space-y-2">
            <div>
              <p className="font-semibold leading-tight">{slot.course_name}</p>
              <p className="text-xs text-muted-foreground">
                {slot.course_code} · {DAY_LABELS[slot.day_of_week]},{" "}
                {slot.period_name}
              </p>
            </div>
            <div className="space-y-1 text-xs">
              <Detail icon={Clock}>
                {timeRange(slot.start_time, slot.end_time)}
              </Detail>
              <Detail icon={Users}>{slot.class_name}</Detail>
              <Detail icon={DoorOpen}>
                {slot.room_number ? `Room ${slot.room_number}` : "No room set"}
              </Detail>
              <Detail icon={Mail}>
                <span className="font-medium">{slot.teacher_name}</span>
                <span className="block text-muted-foreground truncate">
                  {slot.teacher_email}
                </span>
              </Detail>
            </div>
          </div>
        </div>
      </HoverCardContent>
    </HoverCard>
  );
}

function Detail({
  icon: Icon,
  children,
}: {
  icon: typeof Clock;
  children: ReactNode;
}) {
  return (
    <div className="flex items-start gap-2">
      <Icon className="h-3.5 w-3.5 mt-0.5 shrink-0 text-muted-foreground" />
      <div className="min-w-0">{children}</div>
    </div>
  );
}

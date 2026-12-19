import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  CalendarClock,
  CalendarDays,
  CheckCircle2,
  DoorOpen,
  FilePen,
  FileCheck2,
  MapPin,
  type LucideIcon,
} from "lucide-react";

import { Skeleton } from "@/components/ui/skeleton";
import { api, type ExamSummary, type ScheduledEventItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  countdown,
  formatRange,
  scheduleKeys,
  viewerOffsetMinutes,
} from "@/modules/scheduling/lib";
import { COUNTDOWN_CLASSES } from "../lib";

// Every card is this tall, loading or not, so nothing below moves
const CARD = "h-[6.5rem] rounded-2xl border bg-card p-4 shadow-xs";

function Figure({
  label,
  value,
  icon: Icon,
  hint,
  onClick,
  testId,
}: {
  label: string;
  value: number;
  icon: LucideIcon;
  hint?: string;
  onClick?: () => void;
  testId: string;
}) {
  const body = (
    <>
      <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
        <span>{label}</span>
        <Icon className="h-4 w-4 text-muted-foreground/70" aria-hidden />
      </div>
      <p className="mt-2 text-3xl font-semibold tracking-tight tabular-nums">
        {value}
      </p>
      {hint && (
        <p className="truncate text-[11px] text-muted-foreground">{hint}</p>
      )}
    </>
  );
  return onClick ? (
    <button
      type="button"
      onClick={onClick}
      data-testid={testId}
      className={cn(
        CARD,
        "text-left transition-colors hover:border-primary/40 hover:bg-primary/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
      )}
    >
      {body}
    </button>
  ) : (
    <div className={CARD} data-testid={testId}>
      {body}
    </div>
  );
}

/** A learner's next exam, the strip's first card. */
function NextExam({
  exam,
  onOpen,
}: {
  exam: ScheduledEventItem | null | undefined;
  onOpen: (item: ScheduledEventItem) => void;
}) {
  if (!exam)
    return (
      <div
        className={cn(
          CARD,
          "col-span-2 flex flex-col justify-center lg:col-span-1",
        )}
        data-testid="next-exam"
      >
        <p className="text-xs font-medium text-muted-foreground">
          Next examination
        </p>
        <p className="mt-2 font-medium">No exams ahead</p>
      </div>
    );
  const due = countdown(exam);
  return (
    <button
      type="button"
      onClick={() => onOpen(exam)}
      data-testid="next-exam"
      className={cn(
        CARD,
        "col-span-2 border-violet-500/25 bg-gradient-to-br from-violet-500/10 via-card to-primary/5 text-left transition-colors hover:border-violet-500/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring lg:col-span-1",
      )}
    >
      <div className="flex items-center justify-between gap-2 text-xs font-medium text-violet-700 dark:text-violet-300">
        <span>Next examination</span>
        <span
          className={cn(
            "rounded-full border px-2 py-0.5 text-[10px] font-semibold",
            COUNTDOWN_CLASSES[due.tone],
          )}
        >
          {due.label}
        </span>
      </div>
      <p className="mt-1.5 truncate font-semibold">{exam.title}</p>
      <p className="truncate text-[11px] tabular-nums text-muted-foreground">
        <time dateTime={exam.starts_at}>
          {formatRange(exam.starts_at, exam.ends_at)}
        </time>
      </p>
      <p className="flex items-center gap-1 truncate text-[11px] text-muted-foreground">
        <MapPin className="h-3 w-3 shrink-0" aria-hidden />
        {exam.venue.name}
      </p>
    </button>
  );
}

/**
 * The figures heading the exams page, from one request, in the viewer's own
 * day: the board's (upcoming, today's sessions, halls in use today, drafts
 * pending) for those who browse it; a learner's or guardian's own (their
 * next exam, upcoming, the coming week, completed) otherwise. A figure the
 * page gives a handler is a click from the sessions it counts. Fixed-height
 * cards, clickable or not, so loading never moves the page.
 */
export function ExamSummaryStrip({
  scope,
  wardId,
  onOpen,
  onShowUpcoming,
  onShowToday,
  onShowDrafts,
  onShowWeek,
  onShowCompleted,
}: {
  /** The layout expected (from the account's grants), kept while loading */
  scope: ExamSummary["role_scope"];
  wardId?: number;
  onOpen: (item: ScheduledEventItem) => void;
  /** Shows the upcoming sessions (the card is a button with it) */
  onShowUpcoming?: () => void;
  /** Shows the board's sessions today (the card is a button with it) */
  onShowToday?: () => void;
  /** Shows the board's drafts (the drafts card is a button with it) */
  onShowDrafts?: () => void;
  /** Shows one's own sessions of the coming week (a learner's figure) */
  onShowWeek?: () => void;
  /** Shows one's own completed sessions (a learner's figure) */
  onShowCompleted?: () => void;
}) {
  const { user } = useAuth();
  const offset = viewerOffsetMinutes();
  const summary = useQuery({
    queryKey: scheduleKeys.summary(user.institution_id, offset, wardId),
    queryFn: () => api.getExamSummary(offset, wardId),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
  const s: ExamSummary | undefined = summary.data;

  return (
    <section
      aria-label="Examination figures"
      aria-busy={summary.isFetching || undefined}
      className="grid grid-cols-2 gap-3 lg:grid-cols-4"
    >
      {!s ? (
        summary.isError ? (
          <p className="col-span-2 flex h-[6.5rem] items-center rounded-2xl border border-dashed px-4 text-sm text-muted-foreground lg:col-span-4">
            The figures could not be loaded; the schedule below is unaffected.
          </p>
        ) : (
          [0, 1, 2, 3].map((i) => (
            <Skeleton
              key={i}
              className={cn(
                "h-[6.5rem] w-full rounded-2xl",
                scope === "self" && i === 0 && "col-span-2 lg:col-span-1",
              )}
            />
          ))
        )
      ) : s.role_scope === "board" ? (
        <>
          <Figure
            testId="figure-upcoming"
            label="Upcoming exams"
            value={s.upcoming_count}
            icon={FileCheck2}
            // Today and the six days after: the board's "This week"
            hint={`${s.this_week_count} in the 7 days from today`}
            onClick={onShowUpcoming}
          />
          <Figure
            testId="figure-today"
            label="Today's sessions"
            value={s.today_count}
            icon={CalendarClock}
            onClick={onShowToday}
          />
          <Figure
            testId="figure-halls"
            label="Halls booked today"
            value={s.halls_booked_today}
            icon={DoorOpen}
          />
          <Figure
            testId="figure-drafts"
            label="Drafts pending"
            value={s.draft_count}
            icon={FilePen}
            hint={s.draft_count > 0 ? "Not yet published" : "All published"}
            onClick={onShowDrafts}
          />
        </>
      ) : (
        <>
          <NextExam exam={s.next_exam} onOpen={onOpen} />
          <Figure
            testId="figure-upcoming"
            label="Upcoming"
            value={s.upcoming_count}
            icon={FileCheck2}
            onClick={onShowUpcoming}
          />
          <Figure
            testId="figure-week"
            label="Next 7 days"
            value={s.this_week_count}
            icon={CalendarDays}
            onClick={onShowWeek}
          />
          <Figure
            testId="figure-completed"
            label="Completed"
            value={s.completed_count}
            icon={CheckCircle2}
            onClick={onShowCompleted}
          />
        </>
      )}
    </section>
  );
}

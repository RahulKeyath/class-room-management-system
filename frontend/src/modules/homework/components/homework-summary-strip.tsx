import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  AlarmClock,
  BookOpenCheck,
  CalendarClock,
  CheckCircle2,
  ClipboardCheck,
  Hourglass,
  Library,
  ListTodo,
  type LucideIcon,
} from "lucide-react";

import { Skeleton } from "@/components/ui/skeleton";
import { api, type HomeworkSummary } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { homeworkKeys } from "../lib";

// Every card is this tall, loading or not, so nothing below moves
const CARD = "h-[6.5rem] rounded-2xl border bg-card p-4 shadow-xs";

const TONES = {
  default: "",
  sky: "border-sky-500/25 bg-gradient-to-br from-sky-500/10 via-card to-card",
  rose: "border-rose-500/25 bg-gradient-to-br from-rose-500/10 via-card to-card",
  amber:
    "border-amber-500/25 bg-gradient-to-br from-amber-500/10 via-card to-card",
} as const;

function Figure({
  label,
  value,
  icon: Icon,
  hint,
  tone = "default",
  active,
  onClick,
  testId,
}: {
  label: string;
  value: number;
  icon: LucideIcon;
  hint?: string;
  tone?: keyof typeof TONES;
  active?: boolean;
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
  // Only a figure worth acting on is tinted
  const toned = value > 0 ? TONES[tone] : "";
  return onClick ? (
    <button
      type="button"
      onClick={onClick}
      data-testid={testId}
      aria-pressed={active}
      className={cn(
        CARD,
        toned,
        "text-left transition-colors hover:border-primary/40 hover:bg-primary/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        active && "border-primary/50 ring-1 ring-primary/30",
      )}
    >
      {body}
    </button>
  ) : (
    <div className={cn(CARD, toned)} data-testid={testId}>
      {body}
    </div>
  );
}

/** A quick filter the strip's figures apply. */
export type SummaryFilter =
  | "todo"
  | "overdue"
  | "handed_in"
  | "resources"
  | "active"
  | "week"
  | "grading"
  | "library";

/**
 * The figures heading the homework page, from one request: the board's
 * (active assignments, due in the next seven days, work to grade,
 * resources published) for those who browse it, scoped to their own
 * assignments without homework.view; a learner's or guardian's own (to do,
 * overdue, handed in or graded, resources shared) otherwise. Each figure is
 * a click from what it counts; the one applied is shown pressed.
 * Fixed-height cards, so loading never moves the page.
 */
export function HomeworkSummaryStrip({
  scope,
  wardId,
  active,
  onFilter,
}: {
  /** The layout expected (from the account's grants), kept while loading */
  scope: HomeworkSummary["role_scope"];
  wardId?: number;
  /** The quick filter applied, if any */
  active?: SummaryFilter;
  onFilter: (filter: SummaryFilter) => void;
}) {
  const { user } = useAuth();
  const summary = useQuery({
    queryKey: homeworkKeys.summary(user.institution_id, wardId),
    queryFn: () => api.getHomeworkSummary(wardId),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: false,
  });
  const s = summary.data;

  return (
    <section
      aria-label="Homework figures"
      aria-busy={summary.isFetching || undefined}
      className="grid grid-cols-2 gap-3 lg:grid-cols-4"
    >
      {!s ? (
        summary.isError ? (
          <p className="col-span-2 flex h-[6.5rem] items-center rounded-2xl border border-dashed px-4 text-sm text-muted-foreground lg:col-span-4">
            The figures could not be loaded; the lists below are unaffected.
          </p>
        ) : (
          [0, 1, 2, 3].map((i) => (
            <Skeleton
              key={i}
              className="h-[6.5rem] w-full rounded-2xl"
              data-testid={`figure-skeleton-${scope}`}
            />
          ))
        )
      ) : s.role_scope === "board" ? (
        <>
          <Figure
            testId="figure-active"
            label="Active assignments"
            value={s.active_assignments}
            icon={BookOpenCheck}
            hint={
              s.draft_assignments > 0
                ? `${s.draft_assignments} draft${s.draft_assignments === 1 ? "" : "s"} not yet published`
                : "Published and open"
            }
            active={active === "active"}
            onClick={() => onFilter("active")}
          />
          <Figure
            testId="figure-week"
            label="Due next 7 days"
            value={s.due_next_7_days}
            icon={CalendarClock}
            tone="sky"
            active={active === "week"}
            onClick={() => onFilter("week")}
          />
          <Figure
            testId="figure-grading"
            label="Needs grading"
            value={s.needs_grading}
            icon={ClipboardCheck}
            tone="amber"
            hint="Handed in, awaiting a grade"
            active={active === "grading"}
            onClick={() => onFilter("grading")}
          />
          <Figure
            testId="figure-library"
            label="Published resources"
            value={s.published_resources}
            icon={Library}
            active={active === "library"}
            onClick={() => onFilter("library")}
          />
        </>
      ) : (
        <>
          <Figure
            testId="figure-todo"
            label="Pending due"
            value={s.pending_count}
            icon={ListTodo}
            tone="sky"
            hint="To do, or returned to you"
            active={active === "todo"}
            onClick={() => onFilter("todo")}
          />
          <Figure
            testId="figure-overdue"
            label="Overdue"
            value={s.overdue_count}
            icon={AlarmClock}
            tone="rose"
            hint={s.overdue_count > 0 ? "Past the due date" : "Nothing late"}
            active={active === "overdue"}
            onClick={() => onFilter("overdue")}
          />
          <Figure
            testId="figure-handed-in"
            label="Submitted / Graded"
            value={s.submitted_count + s.graded_count}
            icon={s.submitted_count > 0 ? Hourglass : CheckCircle2}
            hint={`${s.submitted_count} awaiting a grade · ${s.graded_count} graded`}
            active={active === "handed_in"}
            onClick={() => onFilter("handed_in")}
          />
          <Figure
            testId="figure-resources"
            label="Shared resources"
            value={s.resources_count}
            icon={Library}
            active={active === "resources"}
            onClick={() => onFilter("resources")}
          />
        </>
      )}
    </section>
  );
}

import type { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import {
  AlertCircle,
  ArrowRight,
  ArrowUpRight,
  CheckCircle2,
  Clock,
  Inbox,
  MapPin,
  type LucideIcon,
} from "lucide-react";

import { Skeleton } from "@/components/ui/skeleton";
import type { SectionAttendanceStats } from "@/lib/api";
import { cn } from "@/lib/utils";
import { sectionLabel } from "@/modules/attendance/lib";
import type { StudentSearch } from "@/modules/gradebook/student-param";
import type { FeaturePath } from "../feature-catalog";
import type { Tone } from "../lib";
import type { CardQuery } from "../use-dashboard-data";

/* ── Tones ─────────────────────────────────────────────────────────────────
 * Literal class strings so Tailwind keeps them. Text sits a step darker (or,
 * in dark mode, lighter) than its tint so it stays legible; status is always
 * printed as a word as well, never carried by colour alone. */

export type PillTone = Tone | "info" | "violet" | "live";

const PILL_TONES: Record<PillTone, string> = {
  success:
    "border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  warning:
    "border-amber-500/30 bg-amber-500/15 text-amber-800 dark:text-amber-200",
  destructive:
    "border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300",
  neutral: "border-border bg-muted text-muted-foreground",
  info: "border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300",
  violet:
    "border-violet-500/25 bg-violet-500/10 text-violet-700 dark:text-violet-300",
  live: "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
};

const METER_TONES: Record<Tone | "series", string> = {
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  neutral: "bg-muted-foreground/40",
  series: "bg-[var(--series-self)]",
};

const ICON_TONES: Record<Tone | "info" | "violet", string> = {
  success: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  warning: "bg-amber-500/15 text-amber-800 dark:text-amber-200",
  destructive: "bg-rose-500/10 text-rose-700 dark:text-rose-300",
  neutral: "bg-muted text-muted-foreground",
  info: "bg-sky-500/10 text-sky-700 dark:text-sky-300",
  violet: "bg-violet-500/10 text-violet-700 dark:text-violet-300",
};

/** A short status label: "Marked", "Pending", "Live". */
export function StatusPill({
  tone,
  icon: Icon,
  pulse,
  children,
  className,
}: {
  tone: PillTone;
  icon?: LucideIcon;
  pulse?: boolean;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-semibold leading-4",
        PILL_TONES[tone],
        className,
      )}
    >
      {pulse && <LiveDot />}
      {Icon && <Icon className="h-3 w-3" aria-hidden />}
      <span className="truncate">{children}</span>
    </span>
  );
}

/** A pulsing dot for something under way right now. */
export function LiveDot({ className }: { className?: string }) {
  return (
    <span className={cn("relative flex h-2 w-2", className)} aria-hidden>
      <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-500 opacity-60 motion-reduce:animate-none" />
      <span className="relative inline-flex h-2 w-2 rounded-full bg-emerald-500" />
    </span>
  );
}

/** A thin bar, filled to value out of 100. */
export function Meter({
  value,
  tone = "series",
  label,
  className,
}: {
  value: number;
  tone?: Tone | "series";
  label: string;
  className?: string;
}) {
  const pct = Math.max(0, Math.min(100, value));
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(pct)}
      className={cn(
        "h-1.5 w-full overflow-hidden rounded-full bg-muted",
        className,
      )}
    >
      <div
        className={cn(
          "h-full rounded-full transition-[width] duration-500",
          METER_TONES[tone],
        )}
        style={{ width: `${pct}%` }}
      />
    </div>
  );
}

/* ── Cards ─────────────────────────────────────────────────────────────── */

const SURFACE =
  "rounded-2xl border border-border/60 bg-card text-card-foreground shadow-[var(--shadow-soft)]";

/** A bento card: a titled panel with an optional link to the page behind it. */
export function BentoCard({
  icon: Icon,
  title,
  description,
  to,
  search,
  linkLabel = "Open",
  action,
  className,
  bodyClassName,
  dimmed,
  children,
}: {
  icon: LucideIcon;
  title: string;
  description?: ReactNode;
  to?: FeaturePath;
  /** The view to open there: `{ scope: "self" }`, the account's own. */
  search?: StudentSearch;
  linkLabel?: string;
  action?: ReactNode;
  className?: string;
  bodyClassName?: string;
  /** Last figures shown while the next arrive (a parent switching child). */
  dimmed?: boolean;
  children: ReactNode;
}) {
  return (
    <section
      className={cn(
        SURFACE,
        "flex min-w-0 flex-col transition-shadow duration-300 hover:shadow-[var(--shadow-elegant)]",
        className,
      )}
      aria-label={title}
    >
      <header className="flex items-start justify-between gap-3 p-5 pb-3 sm:p-6 sm:pb-3">
        <div className="flex min-w-0 items-start gap-3">
          <span className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-muted text-foreground/80">
            <Icon className="h-4 w-4" aria-hidden />
          </span>
          <div className="min-w-0">
            <h2 className="text-[15px] font-semibold leading-tight tracking-tight">
              {title}
            </h2>
            {description && (
              <p className="mt-1 text-xs text-muted-foreground">
                {description}
              </p>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {action}
          {to && (
            <Link
              to={to}
              search={search}
              className="group/link inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {linkLabel}
              <ArrowRight className="h-3.5 w-3.5 transition-transform group-hover/link:translate-x-0.5" />
            </Link>
          )}
        </div>
      </header>
      <div
        className={cn(
          "flex-1 px-5 pb-5 sm:px-6 sm:pb-6",
          dimmed && "opacity-60 transition-opacity",
          bodyClassName,
        )}
        aria-busy={dimmed || undefined}
      >
        {children}
      </div>
    </section>
  );
}

/**
 * A headline figure linking to its page. Loading shows a skeleton and a
 * failure a short notice, in this card only.
 */
export function KpiCard({
  to,
  search,
  icon: Icon,
  tone = "info",
  label,
  value,
  unit,
  sub,
  pill,
  visual,
  highlight,
  loading,
  error,
  dimmed,
}: {
  to: FeaturePath;
  /** The view to open there: `{ scope: "self" }`, the account's own. */
  search?: StudentSearch;
  icon: LucideIcon;
  tone?: Tone | "info" | "violet";
  label: string;
  value?: ReactNode;
  /** A word after the figure: "Percentile", "classes". */
  unit?: string;
  sub?: ReactNode;
  pill?: ReactNode;
  /** A meter or ring under the figure. */
  visual?: ReactNode;
  highlight?: boolean;
  loading?: boolean;
  error?: boolean;
  dimmed?: boolean;
}) {
  return (
    <Link
      to={to}
      search={search}
      className={cn(
        SURFACE,
        "group relative flex min-w-0 flex-col p-4 transition-all duration-300 hover:-translate-y-0.5 hover:shadow-[var(--shadow-elegant)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:p-5",
        highlight && "border-violet-500/40 ring-1 ring-violet-500/30",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <span
          className={cn(
            "flex h-9 w-9 shrink-0 items-center justify-center rounded-xl",
            ICON_TONES[tone],
          )}
        >
          <Icon className="h-[18px] w-[18px]" aria-hidden />
        </span>
        <div className="flex min-w-0 items-center gap-1.5">
          {!loading && !error && pill && (
            // A pill may shrink and truncate on a narrow card, never push it wider
            <span className="flex min-w-0 [&>*]:min-w-0 [&>*]:shrink">
              {pill}
            </span>
          )}
          <ArrowUpRight
            className="hidden h-4 w-4 shrink-0 text-muted-foreground/50 transition-all group-hover:-translate-y-0.5 group-hover:translate-x-0.5 group-hover:text-foreground sm:block"
            aria-hidden
          />
        </div>
      </div>
      <p className="mt-4 text-xs font-medium uppercase tracking-wider text-muted-foreground">
        {label}
      </p>
      {loading ? (
        <div className="mt-2 space-y-2" aria-label={`Loading ${label}`}>
          <Skeleton className="h-8 w-24" />
          <Skeleton className="h-3 w-full max-w-[12rem]" />
        </div>
      ) : error ? (
        <p className="mt-2 flex items-center gap-1.5 text-sm text-muted-foreground">
          <AlertCircle className="h-4 w-4 shrink-0" aria-hidden />
          Couldn't load this figure
        </p>
      ) : (
        <div className={cn(dimmed && "opacity-60 transition-opacity")}>
          <p className="mt-1 flex min-w-0 items-baseline gap-1.5">
            <span className="truncate text-2xl font-semibold tracking-tight tabular-nums sm:text-[28px]">
              {value ?? "—"}
            </span>
            {unit && (
              <span className="truncate text-xs font-medium text-muted-foreground">
                {unit}
              </span>
            )}
          </p>
          {visual && <div className="mt-2.5">{visual}</div>}
          {sub && (
            <div className="mt-2 text-xs leading-relaxed text-muted-foreground tabular-nums">
              {sub}
            </div>
          )}
        </div>
      )}
    </Link>
  );
}

/* ── Rows ──────────────────────────────────────────────────────────────── */

/** One class in a day's timeline: its time, course and where. */
export function TimelineRow({
  start,
  end,
  title,
  subtitle,
  room,
  period,
  active,
  past,
}: {
  start: string;
  end: string;
  title: string;
  subtitle?: string;
  room?: string;
  period?: string;
  active?: boolean;
  past?: boolean;
}) {
  return (
    <li
      className={cn(
        "relative flex gap-3 rounded-xl border p-3 transition-colors",
        active
          ? "border-emerald-500/40 bg-emerald-500/[0.06]"
          : "border-transparent hover:bg-muted/50",
        past && !active && "opacity-60",
      )}
      aria-current={active ? "time" : undefined}
    >
      <div className="w-[4.5rem] shrink-0 pt-0.5 text-right font-mono text-xs leading-5 text-muted-foreground tabular-nums">
        <div className={cn(active && "font-semibold text-foreground")}>
          {start}
        </div>
        <div>{end}</div>
      </div>
      <span
        className={cn(
          "w-0.5 shrink-0 self-stretch rounded-full",
          active ? "bg-emerald-500" : "bg-border",
        )}
        aria-hidden
      />
      <div className="min-w-0 flex-1">
        <div className="flex items-start justify-between gap-2">
          <p className="truncate text-sm font-medium">{title}</p>
          {active && (
            <StatusPill tone="live" pulse>
              Now
            </StatusPill>
          )}
        </div>
        {subtitle && (
          <p className="truncate text-xs text-muted-foreground">{subtitle}</p>
        )}
        {(room || period) && (
          <p className="mt-1 flex items-center gap-2 text-[11px] text-muted-foreground">
            {period && <span>{period}</span>}
            {room && (
              <span className="inline-flex items-center gap-0.5">
                <MapPin className="h-3 w-3" aria-hidden />
                {room}
              </span>
            )}
          </p>
        )}
      </div>
    </li>
  );
}

/** A person's initials in a soft disc. */
export function Initials({ name }: { name: string }) {
  const initials = name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase())
    .join("");
  return (
    <span
      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-semibold text-foreground/80"
      aria-hidden
    >
      {initials}
    </span>
  );
}

/**
 * Each section's register today: unmarked ones first, as they need doing,
 * then by name. Marked ones show their rate; every row says which it is.
 */
export function SectionAttendanceList({
  sections,
  className,
}: {
  sections: SectionAttendanceStats[];
  className?: string;
}) {
  const ordered = [...sections].sort(
    (a, b) =>
      Number(a.is_marked) - Number(b.is_marked) ||
      a.class_name.localeCompare(b.class_name, undefined, { numeric: true }),
  );
  return (
    <ul className={cn("divide-y divide-border/60", className)}>
      {ordered.map((s) => (
        <li
          key={s.section_id}
          className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0"
        >
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium">
              {sectionLabel(s.class_name, s.section_name)}
            </p>
            <p className="truncate text-xs text-muted-foreground">
              {s.class_teacher_name || s.grade_name}
              {s.is_marked && s.absent > 0 ? ` · ${s.absent} absent` : ""}
            </p>
          </div>
          <span
            className={cn(
              "w-14 shrink-0 text-right text-sm font-semibold tabular-nums",
              !s.is_marked && "font-normal text-muted-foreground",
            )}
          >
            {s.is_marked && s.attendance_rate !== null
              ? `${s.attendance_rate}%`
              : "—"}
          </span>
          {s.is_marked ? (
            <StatusPill tone="success" icon={CheckCircle2}>
              Marked
            </StatusPill>
          ) : (
            <StatusPill tone="warning" icon={Clock}>
              Pending
            </StatusPill>
          )}
        </li>
      ))}
    </ul>
  );
}

/* ── States ────────────────────────────────────────────────────────────── */

/** Placeholder rows while a list loads. */
export function ListSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-3" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex items-center gap-3">
          <Skeleton className="h-9 w-9 shrink-0 rounded-lg" />
          <div className="flex-1 space-y-1.5">
            <Skeleton className="h-3.5 w-2/3" />
            <Skeleton className="h-3 w-1/3" />
          </div>
          <Skeleton className="h-5 w-14 rounded-full" />
        </div>
      ))}
    </div>
  );
}

/** Placeholder for a chart while it loads. */
export function ChartSkeleton({ height = 260 }: { height?: number }) {
  return (
    <div
      className="flex flex-col justify-end gap-3"
      style={{ height }}
      aria-label="Loading chart"
    >
      <div className="flex flex-1 items-end gap-2">
        {[40, 55, 48, 66, 58, 72, 64, 80].map((h, i) => (
          <Skeleton
            key={i}
            className="flex-1 rounded-t-md"
            style={{ height: `${h}%` }}
          />
        ))}
      </div>
      <Skeleton className="h-3 w-full" />
    </div>
  );
}

/** A calm frame for "nothing here yet". */
export function EmptyFrame({
  icon: Icon = Inbox,
  children,
  action,
  className,
}: {
  icon?: LucideIcon;
  children: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-border px-6 py-8 text-center",
        className,
      )}
    >
      <span className="flex h-10 w-10 items-center justify-center rounded-full bg-muted">
        <Icon className="h-5 w-5 text-muted-foreground" aria-hidden />
      </span>
      <p className="max-w-xs text-sm text-muted-foreground">{children}</p>
      {action}
    </div>
  );
}

/** A widget's own failure: the rest of the dashboard carries on. */
export function ErrorFrame({
  what,
  className,
}: {
  what: string;
  className?: string;
}) {
  return (
    <EmptyFrame icon={AlertCircle} className={className}>
      Couldn't load {what}. The rest of the dashboard is unaffected; try again
      shortly.
    </EmptyFrame>
  );
}

/**
 * Renders a card's data once it has some, a skeleton while it loads, and an
 * inline failure when it fails, so each widget stands or falls alone.
 */
export function QueryView<T>({
  query,
  what,
  skeleton = <ListSkeleton />,
  children,
}: {
  query: Pick<CardQuery<T>, "data" | "isError">;
  what: string;
  skeleton?: ReactNode;
  children: (data: T) => ReactNode;
}) {
  if (query.data !== undefined) return <>{children(query.data)}</>;
  if (query.isError) return <ErrorFrame what={what} />;
  return <>{skeleton}</>;
}

import type { ReactNode } from "react";
import { AlertCircle, type LucideIcon } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  apiErrorMessage,
  type LeaveStatus,
  type StaffAttendanceStatus,
} from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  LEAVE_STATUS_CLASSES,
  LEAVE_STATUS_LABELS,
  STATUS_CLASSES,
  STATUS_LABELS,
} from "./lib";

/** A day's status; "Unmarked" for a day nobody marked. */
export function StatusBadge({
  status,
}: {
  status: StaffAttendanceStatus | "";
}) {
  return (
    <Badge
      variant="outline"
      className={cn("whitespace-nowrap font-medium", STATUS_CLASSES[status])}
    >
      {status ? STATUS_LABELS[status] : "Unmarked"}
    </Badge>
  );
}

export function LeaveStatusBadge({ status }: { status: LeaveStatus }) {
  return (
    <Badge
      variant="outline"
      className={cn("whitespace-nowrap", LEAVE_STATUS_CLASSES[status])}
    >
      {LEAVE_STATUS_LABELS[status]}
    </Badge>
  );
}

const TONES = {
  default: "text-foreground",
  emerald: "text-emerald-700 dark:text-emerald-300",
  amber: "text-amber-700 dark:text-amber-300",
  rose: "text-rose-700 dark:text-rose-300",
  sky: "text-sky-700 dark:text-sky-300",
} as const;

/** One figure of a strip: a label, a number and a hint. */
export function Figure({
  label,
  value,
  hint,
  icon: Icon,
  tone = "default",
  testId,
}: {
  label: string;
  value: ReactNode;
  hint?: string;
  icon: LucideIcon;
  tone?: keyof typeof TONES;
  testId?: string;
}) {
  return (
    <div
      className="flex h-[6.5rem] flex-col justify-between rounded-2xl border bg-card p-4"
      data-testid={testId}
    >
      <div className="flex items-center justify-between text-xs font-medium text-muted-foreground">
        <span>{label}</span>
        <Icon className="h-4 w-4 text-muted-foreground/70" aria-hidden />
      </div>
      <p
        className={cn(
          "text-3xl font-semibold tracking-tight tabular-nums",
          TONES[tone],
        )}
      >
        {value}
      </p>
      {hint ? (
        <p className="truncate text-[11px] text-muted-foreground">{hint}</p>
      ) : (
        <span className="h-[14px]" />
      )}
    </div>
  );
}

/** A failed load, with what the API said and a retry. */
export function LoadError({
  title,
  error,
  onRetry,
}: {
  title: string;
  error: unknown;
  onRetry?: () => void;
}) {
  return (
    <Alert variant="destructive">
      <AlertCircle className="h-4 w-4" />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center gap-3">
        <span>{apiErrorMessage(error)}</span>
        {onRetry && (
          <Button size="sm" variant="outline" onClick={onRetry}>
            Try again
          </Button>
        )}
      </AlertDescription>
    </Alert>
  );
}

/** A quiet note where a list has nothing to show. */
export function EmptyNote({ children }: { children: ReactNode }) {
  return (
    <p className="rounded-2xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
      {children}
    </p>
  );
}

/** A row of buttons acting as a single choice. */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: readonly { value: T; label: string }[];
  onChange: (v: T) => void;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={label}
      className="inline-flex flex-wrap gap-1 rounded-xl bg-muted p-1"
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          onClick={() => onChange(o.value)}
          className={cn(
            "rounded-lg px-3 py-1.5 text-sm font-medium transition-colors",
            o.value === value
              ? "bg-background text-foreground shadow-sm"
              : "text-muted-foreground hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

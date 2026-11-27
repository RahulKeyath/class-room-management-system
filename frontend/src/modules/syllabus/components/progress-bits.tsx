import type { ReactNode } from "react";
import { CheckCircle2 } from "lucide-react";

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
import { buttonVariants } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import type { SyllabusProgress } from "@/lib/api";
import { cn } from "@/lib/utils";
import { chapterStatus, formatPercent, progressLabel } from "../lib";

/** A chapter's or course's state in words, never colour alone. */
export function CompletionBadge({
  progress,
  className,
}: {
  progress: SyllabusProgress;
  className?: string;
}) {
  switch (chapterStatus(progress)) {
    case "complete":
      return (
        <Badge
          className={cn(
            "gap-1 bg-success text-success-foreground hover:bg-success/90",
            className,
          )}
        >
          <CheckCircle2 className="h-3 w-3" />
          Completed
        </Badge>
      );
    case "not-started":
      return (
        <Badge
          variant="outline"
          className={cn("text-muted-foreground", className)}
        >
          Not started
        </Badge>
      );
    case "empty":
      return (
        <Badge
          variant="outline"
          className={cn("text-muted-foreground", className)}
        >
          No topics yet
        </Badge>
      );
    default:
      return (
        <Badge variant="secondary" className={className}>
          In progress
        </Badge>
      );
  }
}

/** A progress bar with its percentage and, optionally, the counts behind it. */
export function ProgressMeter({
  progress,
  label,
  showCounts = true,
  className,
}: {
  progress: SyllabusProgress;
  /** What the bar measures, for screen readers: "Mathematics". */
  label: string;
  showCounts?: boolean;
  className?: string;
}) {
  const pct = progress.completion_percentage;
  return (
    <div className={cn("space-y-1.5", className)}>
      <div className="flex items-center gap-3">
        <Progress
          value={pct}
          className="h-2"
          aria-label={`${label}: ${formatPercent(pct)} complete`}
        />
        <span className="w-14 shrink-0 text-right text-sm font-semibold tabular-nums">
          {formatPercent(pct)}
        </span>
      </div>
      {showCounts && (
        <p className="text-xs text-muted-foreground">
          {progressLabel(progress)}
        </p>
      )}
    </div>
  );
}

/** Asks before a change that is easy to make by mistake. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  destructive = false,
  isPending = false,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: ReactNode;
  confirmLabel: string;
  destructive?: boolean;
  isPending?: boolean;
  onConfirm: () => void;
}) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription asChild>
            <div className="space-y-2 text-sm text-muted-foreground">
              {description}
            </div>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={isPending}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            className={
              destructive
                ? buttonVariants({ variant: "destructive" })
                : undefined
            }
            disabled={isPending}
            onClick={(e) => {
              // Closed by the caller once the change succeeds
              e.preventDefault();
              onConfirm();
            }}
          >
            {isPending ? "Working…" : confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

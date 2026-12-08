import {
  CalendarX,
  Info,
  Megaphone,
  Pin,
  Trophy,
  type LucideIcon,
} from "lucide-react";

import type { AnnouncementKind, NotificationItem } from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  PRIORITY_CLASSES,
  PRIORITY_LABELS,
  localTime,
  relativeTime,
} from "../lib";

const KIND_ICONS: Record<AnnouncementKind, LucideIcon> = {
  announcement: Megaphone,
  result_release: Trophy,
  attendance_alert: CalendarX,
  system: Info,
};

const KIND_TONES: Record<AnnouncementKind, string> = {
  announcement: "bg-rose-500/10 text-rose-600 dark:text-rose-300",
  result_release: "bg-violet-500/10 text-violet-600 dark:text-violet-300",
  attendance_alert: "bg-amber-500/10 text-amber-700 dark:text-amber-300",
  system: "bg-sky-500/10 text-sky-600 dark:text-sky-300",
};

/**
 * One notification as a list shows it: what kind, its title, the start of its
 * text and exactly when (and, in full lists, how long ago). Unread items are
 * marked. Text is rendered as text.
 */
export function NotificationRow({
  item,
  onOpen,
  compact,
}: {
  item: NotificationItem;
  onOpen: (item: NotificationItem) => void;
  compact?: boolean;
}) {
  const Icon = KIND_ICONS[item.kind];
  return (
    <button
      type="button"
      onClick={() => onOpen(item)}
      data-testid="notification-row"
      data-unread={!item.is_read}
      className={cn(
        "group flex w-full min-w-0 items-start gap-3 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
        !item.is_read && "bg-primary/[0.04]",
      )}
    >
      <span
        className={cn(
          "mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg",
          KIND_TONES[item.kind],
        )}
      >
        <Icon className="h-4 w-4" />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          {item.pinned && (
            <Pin
              className="h-3 w-3 shrink-0 text-muted-foreground"
              aria-label="Pinned"
            />
          )}
          <span
            className={cn(
              "truncate text-sm",
              item.is_read
                ? "text-foreground/80"
                : "font-semibold text-foreground",
            )}
          >
            {item.title}
          </span>
        </span>
        <span
          className={cn(
            "mt-0.5 block text-xs text-muted-foreground break-words",
            compact ? "line-clamp-1" : "line-clamp-2",
          )}
        >
          {item.body}
        </span>
        <span className="mt-1 flex items-center gap-2 text-[11px] text-muted-foreground">
          <span>
            <time dateTime={item.publish_at} className="tabular-nums">
              {localTime(item.publish_at)}
            </time>
            {!compact && ` · ${relativeTime(item.publish_at)}`}
          </span>
          {item.priority !== "normal" && (
            <span
              className={cn(
                "rounded border px-1 py-px text-[10px] font-medium",
                PRIORITY_CLASSES[item.priority],
              )}
            >
              {PRIORITY_LABELS[item.priority]}
            </span>
          )}
        </span>
      </span>
      {!item.is_read && (
        <span
          className="mt-2 h-2 w-2 shrink-0 rounded-full bg-primary"
          aria-label="Unread"
        />
      )}
    </button>
  );
}

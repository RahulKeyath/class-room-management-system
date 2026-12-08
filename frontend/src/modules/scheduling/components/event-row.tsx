import { BookOpen, ChevronRight, MapPin, UserCheck, Users } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import type { ScheduledEventItem } from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  EVENT_TYPE_CLASSES,
  EVENT_TYPE_LABELS,
  STATUS_CLASSES,
  STATUS_LABELS,
  formatClock,
  formatDay,
  localYmd,
  targetSummary,
  venuePlace,
} from "../lib";

/**
 * One booking in a list: its type, exact day and times (in the viewer's
 * zone), venue, course, supervisor and who it is for. Cancelled and
 * completed bookings say so.
 */
export function EventRow({
  item,
  onOpen,
  showAudience = true,
}: {
  item: ScheduledEventItem;
  onOpen: (item: ScheduledEventItem) => void;
  showAudience?: boolean;
}) {
  const sameDay =
    localYmd(new Date(item.starts_at)) === localYmd(new Date(item.ends_at));
  const place = venuePlace(item.venue);
  return (
    <button
      type="button"
      onClick={() => onOpen(item)}
      data-testid="event-row"
      className={cn(
        "group flex w-full items-start gap-4 rounded-2xl border bg-card p-4 text-left shadow-xs transition-colors hover:bg-muted/40",
        item.status === "cancelled" && "opacity-75",
      )}
    >
      <div className="flex w-16 shrink-0 flex-col items-center rounded-xl border bg-muted/30 py-2 text-center">
        <time
          dateTime={item.starts_at}
          className="text-[11px] font-medium uppercase text-muted-foreground"
        >
          {new Date(item.starts_at).toLocaleDateString(undefined, {
            month: "short",
          })}
        </time>
        <span className="text-xl font-semibold tabular-nums leading-tight">
          {new Date(item.starts_at).getDate()}
        </span>
        <span className="text-[11px] text-muted-foreground">
          {new Date(item.starts_at).toLocaleDateString(undefined, {
            weekday: "short",
          })}
        </span>
      </div>
      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge
            variant="outline"
            className={EVENT_TYPE_CLASSES[item.event_type]}
          >
            {EVENT_TYPE_LABELS[item.event_type]}
          </Badge>
          {item.status !== "scheduled" && (
            <Badge variant="outline" className={STATUS_CLASSES[item.status]}>
              {STATUS_LABELS[item.status]}
            </Badge>
          )}
          <span className="text-sm tabular-nums text-muted-foreground">
            <time dateTime={item.starts_at}>{formatClock(item.starts_at)}</time>
            –
            <time dateTime={item.ends_at}>
              {sameDay
                ? formatClock(item.ends_at)
                : `${formatDay(item.ends_at)} ${formatClock(item.ends_at)}`}
            </time>
          </span>
        </div>
        <p
          className={cn(
            "break-words font-semibold text-foreground",
            item.status === "cancelled" && "line-through",
          )}
        >
          {item.title}
        </p>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <MapPin className="h-3.5 w-3.5" />
            {item.venue.name}
            {place && <span className="opacity-80">· {place}</span>}
          </span>
          {item.course_name && (
            <span className="inline-flex items-center gap-1">
              <BookOpen className="h-3.5 w-3.5" />
              {item.course_name}
            </span>
          )}
          {item.supervisor_name && (
            <span className="inline-flex items-center gap-1">
              <UserCheck className="h-3.5 w-3.5" />
              {item.supervisor_name}
            </span>
          )}
          {showAudience && (
            <span className="inline-flex items-center gap-1">
              <Users className="h-3.5 w-3.5" />
              {targetSummary(item)}
            </span>
          )}
        </div>
      </div>
      <ChevronRight className="mt-1 h-4 w-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
    </button>
  );
}

import { useMemo, useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { AlertCircle, CalendarRange, Loader2 } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  EVENT_TYPES,
  api,
  apiErrorMessage,
  type EventType,
  type MyScheduleParams,
  type ScheduledEventItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import {
  EVENT_TYPE_LABELS,
  dayStartISO,
  formatDay,
  localYmd,
  scheduleKeys,
} from "../lib";
import { EventRow } from "./event-row";

const PAGE_SIZE = 25;
const ALL_WARDS = "all";

/**
 * The account's own tests, exams and events, in time order and grouped by
 * day: its classes', its wards' (one at a time, or all of them) and the
 * duties assigned to it. Upcoming by default; cancelled and completed ones
 * stay, marked as such.
 */
export function MySchedule({
  wardId,
  onWardChange,
  onOpen,
}: {
  /** A guardian's chosen ward (?ward_id=), undefined for all of them */
  wardId: number | undefined;
  onWardChange: (id: number | undefined) => void;
  onOpen: (item: ScheduledEventItem) => void;
}) {
  const { user } = useAuth();
  const [upcoming, setUpcoming] = useState(true);
  const [type, setType] = useState<EventType | "all">("all");
  // From the start of today, so what is under way still shows
  const today = localYmd(new Date());
  const params: MyScheduleParams = {
    from: upcoming ? dayStartISO(today) : undefined,
    event_type: type === "all" ? undefined : type,
    ward_id: wardId,
  };
  const list = useInfiniteQuery({
    queryKey: scheduleKeys.my(user.institution_id, params),
    queryFn: ({ pageParam }) =>
      api.getMySchedule({ ...params, limit: PAGE_SIZE, cursor: pageParam }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    staleTime: 30_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });
  const items = useMemo(
    () => list.data?.pages.flatMap((p) => p.items) ?? [],
    [list.data],
  );
  const wards = list.data?.pages[0]?.wards ?? [];
  const stale = list.isPlaceholderData;

  // Grouped by the viewer's local day, in order
  const days = useMemo(() => {
    const out: { day: string; label: string; items: ScheduledEventItem[] }[] =
      [];
    for (const it of items) {
      const day = localYmd(new Date(it.starts_at));
      if (out.at(-1)?.day !== day)
        out.push({ day, label: formatDay(it.starts_at), items: [] });
      out.at(-1)!.items.push(it);
    }
    return out;
  }, [items]);

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <div
            role="tablist"
            aria-label="When"
            className="inline-flex gap-1 rounded-xl bg-muted p-1"
          >
            {[
              { value: true, label: "Upcoming" },
              { value: false, label: "All" },
            ].map((f) => (
              <button
                key={f.label}
                type="button"
                role="tab"
                aria-selected={upcoming === f.value}
                onClick={() => setUpcoming(f.value)}
                className={cn(
                  "rounded-lg px-3 py-1.5 text-sm font-medium transition-colors",
                  upcoming === f.value
                    ? "bg-card text-foreground shadow-sm"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {f.label}
              </button>
            ))}
          </div>
          <Select
            value={type}
            onValueChange={(v) => setType(v as EventType | "all")}
          >
            <SelectTrigger aria-label="Type" className="h-9 w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">Every type</SelectItem>
              {EVENT_TYPES.map((t) => (
                <SelectItem key={t} value={t}>
                  {EVENT_TYPE_LABELS[t]}s
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {/* One child needs no choosing; their schedule is the account's */}
        {wards.length > 1 && (
          <Select
            value={wardId === undefined ? ALL_WARDS : String(wardId)}
            onValueChange={(v) =>
              onWardChange(v === ALL_WARDS ? undefined : Number(v))
            }
          >
            <SelectTrigger aria-label="Child" className="h-9 sm:w-56">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_WARDS}>All my children</SelectItem>
              {wards.map((w) => (
                <SelectItem key={w.student_id} value={String(w.student_id)}>
                  {w.full_name}
                  {w.class_name && (
                    <span className="ml-1 text-xs text-muted-foreground">
                      · {w.class_name}
                    </span>
                  )}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>

      {list.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Your schedule could not be loaded</AlertTitle>
          <AlertDescription>
            {apiErrorMessage(list.error)}
            {wardId !== undefined && (
              <Button
                variant="link"
                className="h-auto px-1"
                onClick={() => onWardChange(undefined)}
              >
                Show all children
              </Button>
            )}
          </AlertDescription>
        </Alert>
      ) : list.isPending && !stale ? (
        <div className="space-y-2" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-24 w-full rounded-2xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
          <CalendarRange className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">
            {upcoming ? "Nothing coming up" : "Nothing scheduled"}
          </p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Tests, exams and events for{" "}
            {wards.length > 0 ? "your children" : "you"} will be listed here,
            with where and when.
          </p>
        </div>
      ) : (
        <div
          className={cn("space-y-5", stale && "opacity-70 transition-opacity")}
          aria-busy={stale || undefined}
        >
          {days.map((d) => (
            <section key={d.day} aria-label={d.label} className="space-y-2">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                <time dateTime={d.day}>{d.label}</time>
                {d.day === today && (
                  <span className="ml-2 rounded-full bg-primary/10 px-2 py-0.5 normal-case text-primary">
                    Today
                  </span>
                )}
              </h3>
              <ul className="space-y-2" aria-label={`Bookings on ${d.label}`}>
                {d.items.map((it) => (
                  <li key={it.id}>
                    <EventRow item={it} onOpen={onOpen} showAudience={false} />
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}
      {list.hasNextPage && !stale && (
        <div className="flex justify-center">
          <Button
            variant="outline"
            onClick={() => list.fetchNextPage()}
            disabled={list.isFetchingNextPage}
          >
            {list.isFetchingNextPage && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            Show more
          </Button>
        </div>
      )}
    </div>
  );
}

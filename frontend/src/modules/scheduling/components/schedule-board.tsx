import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { AlertCircle, CalendarRange, Loader2 } from "lucide-react";

import { DateRangeFilter } from "@/components/date-range-filter";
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
  SCHEDULE_STATUSES,
  apiErrorMessage,
  type EventType,
  type ScheduleBoardParams,
  type ScheduleStatus,
  type ScheduledEventItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  isDateRangeInvalid,
  localDayEndISO,
  localDayStartISO,
} from "@/lib/date-range";
import { cn } from "@/lib/utils";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import { useSchedulingDomain } from "../domain";
import {
  EVENT_TYPE_LABELS,
  STATUS_LABELS,
  dayStartISO,
  localYmd,
  scheduleKeys,
} from "../lib";
import { EventRow } from "./event-row";

const PAGE_SIZE = 25;
const ALL = "all";

/**
 * The module's bookings in time order (an account that only books sees its
 * own): from today on unless a range of days is chosen, narrowed by search,
 * type (where the module books more than one), status and venue. A change of
 * filter keeps the last results on screen until the new ones arrive.
 */
export function ScheduleBoard({
  onOpen,
}: {
  onOpen: (item: ScheduledEventItem) => void;
}) {
  const { user } = useAuth();
  const domain = useSchedulingDomain();
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim(), 300);
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [type, setType] = useState<EventType | typeof ALL>(ALL);
  const [status, setStatus] = useState<ScheduleStatus | typeof ALL>(ALL);
  const [venueId, setVenueId] = useState(ALL);

  const venues = useQuery({
    queryKey: scheduleKeys.venues(user.institution_id, domain.key, "all"),
    queryFn: () => domain.client.venues({ status: "all" }),
    staleTime: 60_000,
  });

  const rangeInvalid = isDateRangeInvalid(fromDate, toDate);
  const filtered = Boolean(
    q ||
    fromDate ||
    toDate ||
    type !== ALL ||
    status !== ALL ||
    venueId !== ALL,
  );
  const params: ScheduleBoardParams = {
    q: q || undefined,
    // Upcoming (from the start of today) unless a range is chosen
    from: fromDate
      ? localDayStartISO(fromDate)
      : toDate
        ? undefined
        : dayStartISO(localYmd(new Date())),
    to: toDate ? localDayEndISO(toDate) : undefined,
    event_type: type === ALL ? undefined : type,
    status: status === ALL ? undefined : status,
    venue_id: venueId === ALL ? undefined : Number(venueId),
  };
  const list = useInfiniteQuery({
    queryKey: scheduleKeys.board(user.institution_id, domain.key, params),
    queryFn: async ({ pageParam }) => ({
      ...(await domain.client.board({
        ...params,
        limit: PAGE_SIZE,
        cursor: pageParam,
      })),
      // What the results were asked with, for the empty state
      filtered,
    }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    enabled: !rangeInvalid,
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const stale = list.isPlaceholderData;
  const shownFiltered = list.data?.pages[0]?.filtered ?? filtered;

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <SearchField
          value={search}
          onChange={setSearch}
          label="Search titles and venues"
          busy={stale && list.isFetching}
          className="lg:w-72"
        />
        <div className="flex flex-wrap gap-2">
          {domain.types.length > 1 && (
            <Select value={type} onValueChange={(v) => setType(v as EventType)}>
              <SelectTrigger aria-label="Type" className="h-9 w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>Every type</SelectItem>
                {domain.types.map((t) => (
                  <SelectItem key={t} value={t}>
                    {EVENT_TYPE_LABELS[t]}s
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          <Select
            value={status}
            onValueChange={(v) => setStatus(v as ScheduleStatus)}
          >
            <SelectTrigger aria-label="Status" className="h-9 w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Every status</SelectItem>
              {SCHEDULE_STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {STATUS_LABELS[s]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={venueId} onValueChange={setVenueId}>
            <SelectTrigger aria-label="Venue" className="h-9 w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Every venue</SelectItem>
              {(venues.data?.venues ?? []).map((v) => (
                <SelectItem key={v.id} value={String(v.id)}>
                  {v.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      <DateRangeFilter
        from={fromDate}
        to={toDate}
        onFromChange={setFromDate}
        onToChange={setToDate}
        onClear={() => {
          setFromDate("");
          setToDate("");
        }}
        invalid={rangeInvalid}
      />

      {list.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>The schedule could not be loaded</AlertTitle>
          <AlertDescription>{apiErrorMessage(list.error)}</AlertDescription>
        </Alert>
      ) : list.isPending && !stale && !rangeInvalid ? (
        // The first load only: later ones keep the last results on screen
        <div className="min-h-[12rem] space-y-2" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-24 w-full rounded-2xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
          <CalendarRange className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">
            {shownFiltered ? "Nothing matches" : "Nothing scheduled from today"}
          </p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            {shownFiltered
              ? "Try another search, range of days, type or venue."
              : `Booked ${domain.copy.plural} will be listed here.`}
          </p>
        </div>
      ) : (
        <ul
          className={cn("space-y-2", stale && "opacity-70 transition-opacity")}
          aria-label="Bookings"
          aria-busy={stale || undefined}
        >
          {items.map((it) => (
            <li key={it.id}>
              <EventRow item={it} onOpen={onOpen} />
            </li>
          ))}
        </ul>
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
            Load later
          </Button>
        </div>
      )}
    </div>
  );
}

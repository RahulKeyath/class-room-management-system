import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { AlertCircle, CalendarPlus, Lock, MapPin, Users } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage, type VenueBooking } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { useSchedulingDomain } from "../domain";
import {
  EVENT_TYPE_LABELS,
  VENUE_TYPE_LABELS,
  dayStartISO,
  formatClock,
  formatRange,
  localYmd,
  scheduleKeys,
  venuePlace,
} from "../lib";
import type { ComposerPreset } from "./schedule-composer";

// The school day a timeline spans, in local hours
const DAY_START = 7;
const DAY_END = 19;

const SPANS = [
  { days: 1, label: "Day" },
  { days: 7, label: "Week" },
] as const;

const BLOCK_CLASSES: Record<VenueBooking["event_type"], string> = {
  test: "bg-sky-500/70",
  exam: "bg-violet-500/70",
  event: "bg-emerald-500/70",
};
// A slot the other module holds, its details withheld
const RESERVED_BLOCK =
  "bg-[repeating-linear-gradient(135deg,var(--color-muted-foreground)_0_4px,transparent_4px_8px)] opacity-40";

/** Where in the school day an instant falls, as a percentage of its width. */
function position(iso: string, dayStart: number): number {
  const hours = (Date.parse(iso) - dayStart) / 3_600_000;
  const pct = ((hours - DAY_START) / (DAY_END - DAY_START)) * 100;
  return Math.min(100, Math.max(0, pct));
}

/**
 * Every active classroom, hall, lab and area with what is booked in it over
 * a day or a week, laid out on the school day: exams and events alike, as
 * rooms are shared, a booking of the module the account does not browse
 * shown only as reserved. An account that books may start a booking of any
 * venue from here.
 */
export function VenueAvailability({
  canBook,
  onBook,
}: {
  canBook: boolean;
  onBook: (preset: ComposerPreset) => void;
}) {
  const { user } = useAuth();
  const domain = useSchedulingDomain();
  const [day, setDay] = useState(localYmd(new Date()));
  const [span, setSpan] = useState<1 | 7>(1);
  const from = dayStartISO(day);
  const to = dayStartISO(day, span);
  const availability = useQuery({
    queryKey: scheduleKeys.availability(
      user.institution_id,
      domain.key,
      from ?? "",
      to ?? "",
    ),
    queryFn: () => domain.client.availability(from!, to!),
    enabled: Boolean(from && to),
    placeholderData: keepPreviousData,
    staleTime: 15_000,
  });
  const dayStart = from ? Date.parse(from) : 0;
  const stale = availability.isPlaceholderData;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
          {span === 1 ? "Day" : "Week from"}
          <Input
            type="date"
            aria-label="Availability date"
            value={day}
            onChange={(e) => e.target.value && setDay(e.target.value)}
            className="h-9 w-[10rem] text-sm"
          />
        </label>
        <div
          role="tablist"
          aria-label="Span"
          className="inline-flex gap-1 rounded-xl bg-muted p-1"
        >
          {SPANS.map((s) => (
            <button
              key={s.days}
              type="button"
              role="tab"
              aria-selected={span === s.days}
              onClick={() => setSpan(s.days)}
              className={cn(
                "rounded-lg px-3 py-1 text-sm font-medium transition-colors",
                span === s.days
                  ? "bg-card text-foreground shadow-sm"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {s.label}
            </button>
          ))}
        </div>
      </div>

      {availability.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Availability could not be loaded</AlertTitle>
          <AlertDescription>
            {apiErrorMessage(availability.error)}
          </AlertDescription>
        </Alert>
      ) : !availability.data ? (
        <div className="grid gap-3 md:grid-cols-2" aria-busy="true">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-36 w-full rounded-2xl" />
          ))}
        </div>
      ) : availability.data.venues.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
          <MapPin className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">No active venues</p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Classrooms, exam halls and campus areas will be listed here once
            they are added.
          </p>
        </div>
      ) : (
        <ul
          className={cn(
            "grid gap-3 md:grid-cols-2",
            stale && "opacity-70 transition-opacity",
          )}
          aria-label="Venues"
          aria-busy={stale || undefined}
        >
          {availability.data.venues.map(({ venue, bookings }) => (
            <li
              key={venue.id}
              data-testid="venue-availability"
              className="flex flex-col rounded-2xl border bg-card p-4 shadow-xs"
            >
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <p className="truncate font-semibold">{venue.name}</p>
                  <p className="truncate text-xs text-muted-foreground">
                    {[VENUE_TYPE_LABELS[venue.venue_type], venuePlace(venue)]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <Badge variant="outline" className="gap-1 font-normal">
                    <Users className="h-3 w-3" />
                    {venue.capacity}
                  </Badge>
                  <Badge
                    variant="outline"
                    className={
                      bookings.length === 0
                        ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                        : ""
                    }
                  >
                    {bookings.length === 0
                      ? span === 1
                        ? "Free all day"
                        : "Free all week"
                      : `${bookings.length} booked`}
                  </Badge>
                </div>
              </div>

              {span === 1 && (
                <div className="mt-3" aria-hidden="true">
                  <div className="relative h-5 overflow-hidden rounded-md bg-muted">
                    {bookings.map((b) => {
                      const left = position(b.starts_at, dayStart);
                      const right = position(b.ends_at, dayStart);
                      return (
                        <div
                          key={b.id}
                          className={cn(
                            "absolute inset-y-0 rounded-sm",
                            b.redacted
                              ? RESERVED_BLOCK
                              : BLOCK_CLASSES[b.event_type],
                          )}
                          style={{
                            left: `${left}%`,
                            width: `${Math.max(right - left, 1)}%`,
                          }}
                          title={`${b.title} · ${formatClock(b.starts_at)}–${formatClock(b.ends_at)}`}
                        />
                      );
                    })}
                  </div>
                  <div className="mt-1 flex justify-between text-[10px] tabular-nums text-muted-foreground">
                    <span>{String(DAY_START).padStart(2, "0")}:00</span>
                    <span>13:00</span>
                    <span>{DAY_END}:00</span>
                  </div>
                </div>
              )}

              {bookings.length > 0 && (
                <ul
                  className="mt-3 space-y-1 text-sm"
                  aria-label={`Booked in ${venue.name}`}
                >
                  {bookings.map((b) => (
                    <li
                      key={b.id}
                      className="flex items-baseline gap-2"
                      data-redacted={b.redacted || undefined}
                    >
                      <time
                        dateTime={b.starts_at}
                        className="shrink-0 tabular-nums text-xs text-muted-foreground"
                      >
                        {span === 1
                          ? `${formatClock(b.starts_at)}–${formatClock(b.ends_at)}`
                          : formatRange(b.starts_at, b.ends_at)}
                      </time>
                      {b.redacted ? (
                        <span className="inline-flex min-w-0 items-center gap-1 truncate italic text-muted-foreground">
                          <Lock className="h-3 w-3 shrink-0" aria-hidden />
                          {b.title}
                        </span>
                      ) : (
                        <span className="min-w-0 truncate">
                          {b.title}
                          <span className="ml-1 text-xs text-muted-foreground">
                            · {EVENT_TYPE_LABELS[b.event_type]}
                          </span>
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              )}

              {canBook && (
                <div className="mt-auto pt-3">
                  <Button
                    variant="outline"
                    size="sm"
                    className="gap-1.5"
                    onClick={() => onBook({ venueId: venue.id, date: day })}
                    aria-label={`${domain.copy.bookVenue} ${venue.name}`}
                  >
                    <CalendarPlus className="h-4 w-4" />{" "}
                    {domain.copy.bookThisVenue}
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {availability.data?.truncated && (
        <p className="text-xs text-muted-foreground">
          Showing the first 5,000 bookings of this window; pick a shorter one to
          see every booking.
        </p>
      )}
    </div>
  );
}

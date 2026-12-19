import { useMemo, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertCircle,
  BookOpen,
  ClipboardCheck,
  FileCheck2,
  Loader2,
  MapPin,
  Pencil,
  Trash2,
  UserCheck,
  Users,
} from "lucide-react";
import { toast } from "sonner";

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
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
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
  type MySchedulePage,
  type ScheduleBoardParams,
  type ScheduledEventItem,
  type ScheduledEventPage,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  NOTIFICATIONS_KEY,
  sameInstitutionPlaceholder,
} from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useSchedulingDomain } from "@/modules/scheduling/domain";
import {
  EVENT_TYPE_CLASSES,
  EVENT_TYPE_TITLES,
  SCHEDULES_KEY,
  STATUS_CLASSES,
  STATUS_LABELS,
  countdown,
  formatClock,
  formatDay,
  formatDuration,
  groupByDay,
  localYmd,
  scheduleKeys,
  venuePlace,
} from "@/modules/scheduling/lib";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  BOARD_PRESETS,
  COUNTDOWN_CLASSES,
  DEFAULT_BOARD_FILTERS,
  SELF_PRESETS,
  presetWindow,
  type BoardFilters,
} from "../lib";

const PAGE_SIZE = 25;
const ALL = "all";

function Segmented<T extends string>({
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
      role="tablist"
      aria-label={label}
      className="inline-flex flex-wrap gap-1 rounded-xl bg-muted p-1"
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="tab"
          aria-selected={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            "rounded-lg px-3 py-1 text-sm font-medium transition-colors",
            value === o.value
              ? "bg-card text-foreground shadow-sm"
              : "text-muted-foreground hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

// What a schedule of one's own may be narrowed to: drafts are never on one
// (the API refuses to be asked for them)
const SELF_STATUSES = SCHEDULE_STATUSES.filter((st) => st !== "draft");

const TYPE_FILTERS = [
  { value: ALL, label: "All" },
  { value: "exam", label: "Exams" },
  { value: "test", label: "Tests" },
] as const;

/**
 * One session of the date sheet: a time rail (its times, length and how
 * soon), then what it is, where, who invigilates and who sits it. The whole
 * card opens the exam; editing and deleting sit beside it, offered only
 * where the API says the account may (can_edit, can_delete), so learners
 * and guardians never see them.
 */
function SessionCard({
  item,
  showAudience,
  onOpen,
  onEdit,
  onDelete,
}: {
  item: ScheduledEventItem;
  showAudience: boolean;
  onOpen: (item: ScheduledEventItem) => void;
  onEdit: (item: ScheduledEventItem) => void;
  onDelete: (item: ScheduledEventItem) => void;
}) {
  const due = countdown(item);
  const sameDay =
    localYmd(new Date(item.starts_at)) === localYmd(new Date(item.ends_at));
  const place = venuePlace(item.venue);
  const editable = item.can_edit;
  const cancelled = item.status === "cancelled";
  const targets =
    item.audience_type === "school"
      ? ["School-wide"]
      : item.targets.map((t) => t.label || `#${t.id}`);

  return (
    <article
      data-testid="exam-session"
      className={cn(
        "group relative flex flex-col gap-3 rounded-2xl border bg-card p-4 shadow-xs transition-colors hover:border-primary/30 hover:bg-muted/30 sm:flex-row sm:gap-5",
        cancelled && "opacity-75",
      )}
    >
      <div className="flex shrink-0 items-center gap-3 sm:w-36 sm:flex-col sm:items-start sm:gap-1.5 sm:border-r sm:pr-4">
        <p className="text-base font-semibold tabular-nums leading-tight">
          <time dateTime={item.starts_at}>{formatClock(item.starts_at)}</time>
          <span className="text-muted-foreground"> – </span>
          <time dateTime={item.ends_at}>
            {sameDay
              ? formatClock(item.ends_at)
              : `${formatDay(item.ends_at)} ${formatClock(item.ends_at)}`}
          </time>
        </p>
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="rounded-md bg-muted px-1.5 py-0.5 text-[11px] font-medium tabular-nums text-muted-foreground">
            {formatDuration(item.starts_at, item.ends_at)}
          </span>
          <span
            data-testid="exam-countdown"
            className={cn(
              "rounded-full border px-2 py-0.5 text-[11px] font-semibold",
              item.status === "scheduled"
                ? COUNTDOWN_CLASSES[due.tone]
                : STATUS_CLASSES[item.status],
            )}
          >
            {due.tone === "live" && (
              <span className="mr-1 inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-current align-middle" />
            )}
            {due.label}
          </span>
        </div>
      </div>

      <div className="min-w-0 flex-1 space-y-1.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge
            variant="outline"
            className={EVENT_TYPE_CLASSES[item.event_type]}
          >
            {EVENT_TYPE_TITLES[item.event_type]}
          </Badge>
          {item.course_name && (
            <Badge variant="secondary" className="gap-1 font-normal">
              <BookOpen className="h-3 w-3" aria-hidden />
              {item.course_name}
            </Badge>
          )}
          {item.assessment_title && (
            <Badge variant="outline" className="gap-1 font-normal">
              <ClipboardCheck className="h-3 w-3" aria-hidden />
              {item.assessment_title}
            </Badge>
          )}
        </div>
        <h4
          className={cn(
            "break-words font-semibold leading-snug text-foreground",
            cancelled && "line-through",
          )}
        >
          {/* The card's one link: stretched over it, below the actions */}
          <button
            type="button"
            onClick={() => onOpen(item)}
            className="text-left after:absolute after:inset-0 after:rounded-2xl after:content-[''] focus-visible:outline-none focus-visible:after:ring-2 focus-visible:after:ring-ring"
          >
            {item.title}
          </button>
        </h4>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          {/* Wraps whole parts onto the next line, never a column of words */}
          <span className="inline-flex flex-wrap items-center gap-x-1 gap-y-0.5">
            <MapPin className="h-3.5 w-3.5 shrink-0" aria-hidden />
            <span className="whitespace-nowrap">{item.venue.name}</span>
            {place && <span className="opacity-80">· {place}</span>}
            <span className="ml-1 whitespace-nowrap rounded border px-1 text-[10px] tabular-nums">
              Cap. {item.venue.capacity}
            </span>
          </span>
          {item.supervisor_name && (
            <span className="inline-flex items-center gap-1">
              <UserCheck className="h-3.5 w-3.5" aria-hidden />
              {item.supervisor_name}
            </span>
          )}
        </div>
        {showAudience && (
          <div className="flex flex-wrap items-center gap-1">
            <Users
              className="h-3.5 w-3.5 text-muted-foreground"
              aria-label="For"
            />
            {targets.slice(0, 4).map((t, i) => (
              <span
                key={`${t}-${i}`}
                className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground"
              >
                {t}
              </span>
            ))}
            {targets.length > 4 && (
              <span className="text-[11px] text-muted-foreground">
                +{targets.length - 4}
              </span>
            )}
          </div>
        )}
      </div>

      {(editable || item.can_delete) && (
        <div className="relative z-10 flex shrink-0 gap-1 self-start sm:flex-col">
          {editable && (
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              aria-label={`Edit ${item.title}`}
              title="Edit"
              onClick={(e) => {
                e.stopPropagation();
                onEdit(item);
              }}
            >
              <Pencil className="h-4 w-4" />
            </Button>
          )}
          {item.can_delete && (
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 text-destructive hover:bg-destructive/10 hover:text-destructive"
              aria-label={`Delete ${item.title}`}
              title="Delete permanently"
              onClick={(e) => {
                e.stopPropagation();
                onDelete(item);
              }}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          )}
        </div>
      )}
    </article>
  );
}

/**
 * The examination date sheet: sessions grouped by day, in time order.
 *
 * - "board": the institution's tests and exams (a booker's own, without
 *   exams.view), filtered by type, status, venue, a window of days and a
 *   search, every one of them the page's to set (see BoardFilters).
 * - "self": the account's own (its classes', its wards', its invigilation
 *   duties), by type, status (never draft) and window, with a guardian's
 *   choice of child; the page may set them (its figures do).
 *
 * A change of filter keeps the last sessions on screen, dimmed under a thin
 * progress bar, until the new ones arrive: no blank screen, no jump.
 */
export function ExamDateSheet({
  mode,
  filters,
  onFiltersChange,
  wardId,
  onWardChange,
  onOpen,
  onEdit,
}: {
  mode: "board" | "self";
  filters?: BoardFilters;
  onFiltersChange?: (next: BoardFilters) => void;
  wardId?: number;
  onWardChange?: (id: number | undefined) => void;
  onOpen: (item: ScheduledEventItem) => void;
  onEdit: (item: ScheduledEventItem) => void;
}) {
  const { user } = useAuth();
  const client = useQueryClient();
  const domain = useSchedulingDomain();
  const board = mode === "board";
  // The page's filters when it holds them (the board), else the sheet's own
  const [ownFilters, setOwnFilters] = useState(DEFAULT_BOARD_FILTERS);
  const f = filters ?? ownFilters;
  const setFilters = onFiltersChange ?? setOwnFilters;
  const debounced = useDebouncedValue(f.search.trim(), 300);
  // Cleared at once (a figure resetting the board never waits on it)
  const q = f.search.trim() ? debounced : "";
  const [deleting, setDeleting] = useState<ScheduledEventItem | null>(null);

  const venues = useQuery({
    queryKey: scheduleKeys.venues(user.institution_id, domain.key, "all"),
    queryFn: () => domain.client.venues({ status: "all" }),
    staleTime: 60_000,
    enabled: board,
  });

  const windowParams = presetWindow(f.preset);
  // Never "draft" on one's own schedule, whatever the filters hold
  const selfStatus =
    f.status !== ALL && f.status !== "draft" ? f.status : undefined;
  const params: ScheduleBoardParams & { ward_id?: number } = board
    ? {
        ...windowParams,
        q: q || undefined,
        event_type: f.type === ALL ? undefined : f.type,
        status: f.status === ALL ? undefined : f.status,
        venue_id: f.venueId === ALL ? undefined : Number(f.venueId),
      }
    : {
        ...windowParams,
        event_type: f.type === ALL ? undefined : f.type,
        status: selfStatus,
        ward_id: wardId,
      };
  const filtered = board
    ? Boolean(q || f.type !== ALL || f.status !== ALL || f.venueId !== ALL) ||
      f.preset !== "upcoming"
    : f.type !== ALL || Boolean(selfStatus) || f.preset !== "upcoming";
  const key = board
    ? scheduleKeys.board(user.institution_id, domain.key, params)
    : scheduleKeys.my(user.institution_id, domain.key, params);

  const list = useInfiniteQuery({
    queryKey: key,
    queryFn: async ({
      pageParam,
    }): Promise<
      (ScheduledEventPage & Partial<MySchedulePage>) & { filtered: boolean }
    > => {
      const page = { ...params, limit: PAGE_SIZE, cursor: pageParam };
      return {
        ...(board
          ? await domain.client.board(page)
          : await domain.client.my(page)),
        // What the results were asked with, for the empty state
        filtered,
      };
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });
  const items = useMemo(
    () => list.data?.pages.flatMap((p) => p.items) ?? [],
    [list.data],
  );
  const days = useMemo(() => groupByDay(items), [items]);
  const wards = list.data?.pages[0]?.wards ?? [];
  const stale = list.isPlaceholderData;
  const shownFiltered = list.data?.pages[0]?.filtered ?? filtered;
  const today = localYmd(new Date());

  const remove = useMutation({
    mutationFn: (item: ScheduledEventItem) => domain.client.remove(item.id),
    onSuccess: (_, item) => {
      toast.success(`${EVENT_TYPE_TITLES[item.event_type]} deleted`, {
        description: "Published notifications for it have been retracted.",
      });
      setDeleting(null);
      void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
    },
    onError: (err) =>
      toast.error("Could not delete it", {
        description: apiErrorMessage(err),
      }),
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              label="When"
              value={f.preset}
              options={board ? BOARD_PRESETS : SELF_PRESETS}
              onChange={(preset) => setFilters({ ...f, preset })}
            />
            <Segmented
              label="Type"
              value={f.type}
              options={TYPE_FILTERS}
              onChange={(type) => setFilters({ ...f, type })}
            />
            {!board && (
              <Select
                value={selfStatus ?? ALL}
                onValueChange={(v) =>
                  setFilters({ ...f, status: v as BoardFilters["status"] })
                }
              >
                <SelectTrigger aria-label="Status" className="h-9 w-40">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>Every status</SelectItem>
                  {SELF_STATUSES.map((st) => (
                    <SelectItem key={st} value={st}>
                      {STATUS_LABELS[st]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </div>
          {board ? (
            <SearchField
              value={f.search}
              onChange={(search) => setFilters({ ...f, search })}
              label="Search titles and halls"
              busy={stale && list.isFetching}
              className="lg:w-64"
            />
          ) : (
            wards.length > 1 &&
            onWardChange && (
              <Select
                value={wardId === undefined ? ALL : String(wardId)}
                onValueChange={(v) =>
                  onWardChange(v === ALL ? undefined : Number(v))
                }
              >
                <SelectTrigger aria-label="Child" className="h-9 sm:w-56">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All my children</SelectItem>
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
            )
          )}
        </div>
        {board && (
          <div className="flex flex-wrap gap-2">
            <Select
              value={f.status}
              onValueChange={(v) =>
                setFilters({ ...f, status: v as BoardFilters["status"] })
              }
            >
              <SelectTrigger aria-label="Status" className="h-9 w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>Every status</SelectItem>
                {SCHEDULE_STATUSES.map((st) => (
                  <SelectItem key={st} value={st}>
                    {STATUS_LABELS[st]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select
              value={f.venueId}
              onValueChange={(venueId) => setFilters({ ...f, venueId })}
            >
              <SelectTrigger aria-label="Hall" className="h-9 w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>Every hall and room</SelectItem>
                {(venues.data?.venues ?? []).map((v) => (
                  <SelectItem key={v.id} value={String(v.id)}>
                    {v.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
      </div>

      <div className="relative min-h-[16rem]">
        {/* A thin bar while new results load over the last ones */}
        <div
          aria-hidden
          className={cn(
            "absolute inset-x-0 -top-2 h-0.5 overflow-hidden rounded-full transition-opacity",
            stale && list.isFetching ? "opacity-100" : "opacity-0",
          )}
        >
          <div className="h-full w-1/3 animate-pulse rounded-full bg-primary" />
        </div>

        {list.isError ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>The date sheet could not be loaded</AlertTitle>
            <AlertDescription>
              {apiErrorMessage(list.error)}
              {!board && wardId !== undefined && onWardChange && (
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
          // The first load only: later ones keep the last sessions on screen
          <div className="space-y-2" aria-busy="true">
            {[0, 1, 2].map((i) => (
              <Skeleton key={i} className="h-28 w-full rounded-2xl" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
            <FileCheck2 className="mb-3 h-9 w-9 text-muted-foreground/60" />
            <p className="font-medium">
              {shownFiltered ? "No exams match" : "No exams ahead"}
            </p>
            <p className="mt-1 max-w-sm text-sm text-muted-foreground">
              {shownFiltered
                ? board
                  ? "Try another window of days, type, status or search."
                  : "Try another window of days, type or status."
                : board
                  ? "Scheduled tests and examinations will appear here, day by day."
                  : `Tests and exams for ${wards.length > 0 ? "your children" : "you"} will appear here, with exactly where and when.`}
            </p>
          </div>
        ) : (
          <div
            className={cn(
              "space-y-6 transition-opacity",
              stale && "opacity-60",
            )}
            aria-busy={stale || undefined}
            aria-label="Date sheet"
            role="region"
          >
            {days.map((d) => (
              <section key={d.day} aria-label={d.label} className="space-y-2">
                <h3 className="flex flex-wrap items-baseline gap-2 text-sm">
                  <time
                    dateTime={d.day}
                    className="font-semibold text-foreground"
                  >
                    {new Date(d.items[0].starts_at).toLocaleDateString(
                      undefined,
                      {
                        weekday: "long",
                        day: "numeric",
                        month: "long",
                        year: "numeric",
                      },
                    )}
                  </time>
                  <span className="text-xs text-muted-foreground tabular-nums">
                    · {d.items.length}{" "}
                    {d.items.length === 1 ? "session" : "sessions"}
                  </span>
                  {d.day === today && (
                    <span className="rounded-full bg-primary/10 px-2 py-0.5 text-xs font-medium text-primary">
                      Today
                    </span>
                  )}
                </h3>
                <ul className="space-y-2" aria-label={`Sessions on ${d.label}`}>
                  {d.items.map((it) => (
                    <li key={it.id}>
                      <SessionCard
                        item={it}
                        showAudience={board}
                        onOpen={onOpen}
                        onEdit={onEdit}
                        onDelete={setDeleting}
                      />
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </div>
        )}
      </div>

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
            Show later sessions
          </Button>
        </div>
      )}

      <AlertDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && !remove.isPending && setDeleting(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Permanently delete this{" "}
              {deleting?.event_type === "test" ? "test" : "examination"}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              “{deleting?.title}”. Published student and parent notifications
              will be retracted immediately. To tell them it is off instead,
              cancel it.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={remove.isPending}>
              Keep it
            </AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              disabled={remove.isPending}
              onClick={(e) => {
                e.preventDefault();
                if (deleting) remove.mutate(deleting);
              }}
            >
              {remove.isPending && (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              )}
              Delete permanently
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

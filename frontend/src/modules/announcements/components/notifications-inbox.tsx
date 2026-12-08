import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CheckCheck,
  Inbox,
  Loader2,
  Mail,
  Pin,
} from "lucide-react";

import { DateRangeFilter } from "@/components/date-range-filter";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type NotificationItem,
  type NotificationParams,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  isDateRangeInvalid,
  localDayEndISO,
  localDayStartISO,
} from "@/lib/date-range";
import { cn } from "@/lib/utils";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  markAllUpTo,
  notificationKeys,
  sameInstitutionPlaceholder,
} from "../lib";
import { useNotificationActions, useUnreadCount } from "../use-notifications";
import { NotificationDetailSheet } from "./notification-detail-sheet";
import { NotificationRow } from "./notification-row";
import { SearchField } from "./search-field";

const PAGE_SIZE = 20;

/** The inbox's filter tabs, as the API's parameters. */
const FILTERS = [
  { value: "all", label: "All", params: {} },
  { value: "unread", label: "Unread", params: { unread: true } },
  {
    value: "announcements",
    label: "Announcements",
    params: { kind: "announcement" },
  },
  { value: "alerts", label: "Alerts", params: { kind: "alerts" } },
] as const satisfies readonly {
  value: string;
  label: string;
  params: Partial<NotificationParams>;
}[];
type FilterValue = (typeof FILTERS)[number]["value"];

/**
 * The signed-in account's notifications in full: searchable, by kind, read
 * or not, within a range of days. A change of filter keeps the last results
 * on screen until the new ones arrive, so nothing flickers.
 */
export function NotificationsInbox() {
  const { user } = useAuth();
  const [filter, setFilter] = useState<FilterValue>("all");
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim(), 300);
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [selected, setSelected] = useState<NotificationItem | null>(null);
  const { markRead, markUnread, markAllRead } = useNotificationActions();
  const unread = useUnreadCount();

  const hasDateFilter = Boolean(fromDate || toDate);
  const rangeInvalid = isDateRangeInvalid(fromDate, toDate);
  const filtered = Boolean(q || hasDateFilter || filter !== "all");
  const params: NotificationParams = {
    ...FILTERS.find((f) => f.value === filter)?.params,
    q: q || undefined,
    from: fromDate ? localDayStartISO(fromDate) : undefined,
    to: toDate ? localDayEndISO(toDate) : undefined,
  };
  const feed = useInfiniteQuery({
    queryKey: notificationKeys.feed(user.institution_id, params),
    queryFn: async ({ pageParam }) => ({
      ...(await api.getNotifications({
        ...params,
        limit: PAGE_SIZE,
        cursor: pageParam,
      })),
      // What the results were asked with, for the empty state to speak of
      // them (and not of a search still loading)
      filtered,
    }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    // An inverted range is never asked for
    enabled: !rangeInvalid,
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });

  const items = feed.data?.pages.flatMap((p) => p.items) ?? [];
  const pinned = items.filter((i) => i.pinned);
  const rest = items.filter((i) => !i.pinned);
  const stale = feed.isPlaceholderData;
  const shownFiltered = feed.data?.pages[0]?.filtered ?? filtered;
  const unreadCount = unread.data?.count ?? 0;
  // Marking all read reads every item, so only from a view of every item:
  // never from a kind's tab, a search or a range of days, which would read
  // unseen others, nor while the list is still catching up
  const canMarkAll =
    !q && !hasDateFilter && (filter === "all" || filter === "unread");
  const upTo = markAllUpTo(items, unread.data?.latest_unread_at);

  const openItem = (item: NotificationItem) => {
    if (!item.is_read) markRead.mutate(item.id);
    // Read now, so it can be marked unread again from the sheet
    setSelected(item.is_read ? item : { ...item, is_read: true });
  };
  const unreadAgain = (item: NotificationItem) => markUnread.mutate(item.id);

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div
          role="tablist"
          aria-label="Show"
          className="inline-flex w-full flex-wrap gap-1 rounded-xl bg-muted p-1 sm:w-auto"
        >
          {FILTERS.map((f) => (
            <button
              key={f.value}
              type="button"
              role="tab"
              aria-selected={filter === f.value}
              onClick={() => setFilter(f.value)}
              className={cn(
                "flex-1 rounded-lg px-3 py-1.5 text-sm font-medium transition-colors sm:flex-none",
                filter === f.value
                  ? "bg-card text-foreground shadow-sm"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {f.label}
              {f.value === "unread" && unreadCount > 0 && (
                <span className="ml-1.5 rounded-full bg-primary/10 px-1.5 text-xs text-primary tabular-nums">
                  {unread.data?.capped ? "99+" : unreadCount}
                </span>
              )}
            </button>
          ))}
        </div>
        <div className="flex gap-2">
          <SearchField
            value={search}
            onChange={setSearch}
            label="Search notifications"
            busy={stale && feed.isFetching}
            className="flex-1 lg:w-72"
          />
          <Button
            variant="outline"
            className="gap-1.5 shrink-0"
            disabled={
              !canMarkAll ||
              stale ||
              unreadCount === 0 ||
              !upTo ||
              markAllRead.isPending
            }
            title={
              canMarkAll
                ? undefined
                : "Clear filters and search, and show All or Unread, to mark everything read"
            }
            onClick={() => markAllRead.mutate(upTo)}
          >
            {markAllRead.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <CheckCheck className="h-4 w-4" />
            )}
            <span className="hidden sm:inline">Mark all as read</span>
            <span className="sm:hidden">Read all</span>
          </Button>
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

      {feed.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Notifications could not be loaded</AlertTitle>
          <AlertDescription>{apiErrorMessage(feed.error)}</AlertDescription>
        </Alert>
      ) : feed.isPending && !stale && !rangeInvalid ? (
        // The first load only: once anything (even nothing) has arrived,
        // it stays on screen while the next loads
        <div className="min-h-[12rem] space-y-2" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-[4.5rem] w-full rounded-xl" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
          <Inbox className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">
            {shownFiltered ? "Nothing matches" : "No notifications yet"}
          </p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            {shownFiltered
              ? "Try another search, date range or filter."
              : "Announcements from school, results and attendance alerts for you will appear here."}
          </p>
        </div>
      ) : (
        <div
          className={cn("space-y-4", stale && "opacity-70 transition-opacity")}
          aria-busy={stale || undefined}
        >
          {pinned.length > 0 && (
            <section
              aria-label="Pinned"
              className="rounded-2xl border border-amber-500/30 bg-amber-500/[0.04] p-1.5"
            >
              <p className="flex items-center gap-1.5 px-3 pb-1 pt-2 text-xs font-semibold uppercase tracking-wider text-amber-800 dark:text-amber-300">
                <Pin className="h-3 w-3" /> Pinned
              </p>
              {pinned.map((item) => (
                <InboxNotificationRow
                  key={item.id}
                  item={item}
                  onOpen={openItem}
                  onMarkUnread={unreadAgain}
                />
              ))}
            </section>
          )}
          {rest.length > 0 && (
            <section
              aria-label="Notifications"
              className="rounded-2xl border bg-card p-1.5"
            >
              {rest.map((item) => (
                <InboxNotificationRow
                  key={item.id}
                  item={item}
                  onOpen={openItem}
                  onMarkUnread={unreadAgain}
                />
              ))}
            </section>
          )}
          {feed.hasNextPage && !stale && (
            <div className="flex justify-center">
              <Button
                variant="outline"
                onClick={() => feed.fetchNextPage()}
                disabled={feed.isFetchingNextPage}
              >
                {feed.isFetchingNextPage && (
                  <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                )}
                Load older
              </Button>
            </div>
          )}
        </div>
      )}

      <NotificationDetailSheet
        item={selected}
        onOpenChange={(o) => !o && setSelected(null)}
        markingUnread={markUnread.isPending}
        onMarkUnread={(item) =>
          markUnread.mutate(item.id, { onSuccess: () => setSelected(null) })
        }
      />
    </div>
  );
}

/**
 * A row of the inbox, and for a read item a button beside it (never inside:
 * the row is itself a button) to mark it unread again.
 */
function InboxNotificationRow({
  item,
  onOpen,
  onMarkUnread,
}: {
  item: NotificationItem;
  onOpen: (item: NotificationItem) => void;
  onMarkUnread: (item: NotificationItem) => void;
}) {
  return (
    <div className="group relative flex items-start">
      <div className="min-w-0 flex-1">
        <NotificationRow item={item} onOpen={onOpen} />
      </div>
      {item.is_read && (
        <Button
          variant="ghost"
          size="icon"
          className="mr-1 mt-2 h-8 w-8 shrink-0 text-muted-foreground opacity-100 sm:opacity-0 sm:group-hover:opacity-100 sm:focus-visible:opacity-100"
          aria-label={`Mark ${item.title} as unread`}
          title="Mark as unread"
          onClick={() => onMarkUnread(item)}
        >
          <Mail className="h-4 w-4" />
        </Button>
      )}
    </div>
  );
}

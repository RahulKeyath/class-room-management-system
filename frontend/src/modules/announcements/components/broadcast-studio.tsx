import { useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertCircle,
  Archive,
  Eye,
  Loader2,
  Megaphone,
  Pencil,
  Pin,
  Plus,
} from "lucide-react";
import { toast } from "sonner";

import { DateRangeFilter } from "@/components/date-range-filter";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type AnnouncementItem,
  type AnnouncementStateFilter,
  type BroadcastParams,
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
  CATEGORY_LABELS,
  NOTIFICATIONS_KEY,
  PRIORITY_CLASSES,
  PRIORITY_LABELS,
  STATE_CLASSES,
  STATE_LABELS,
  audienceSummary,
  broadcastKeys,
  localTime,
  sameInstitutionPlaceholder,
} from "../lib";
import { AnnouncementComposer } from "./announcement-composer";
import { SearchField } from "./search-field";

const PAGE_SIZE = 20;

const STATE_FILTERS: {
  value: "all" | AnnouncementStateFilter;
  label: string;
}[] = [
  { value: "all", label: "All" },
  { value: "published", label: "Published" },
  { value: "scheduled", label: "Scheduled" },
  { value: "draft", label: "Drafts" },
  { value: "expired", label: "Expired" },
  { value: "archived", label: "Archived" },
];

/**
 * The moment a broadcast's list line and detail give, as its state has it:
 * when it goes live, when its draft was last edited, or when it went live.
 */
function whenOf(item: AnnouncementItem): { label: string; at: string } {
  switch (item.state) {
    case "scheduled":
      return { label: "Scheduled for", at: item.publish_at };
    case "draft":
      return { label: "Last edited", at: item.updated_at };
    default:
      return { label: "Published", at: item.publish_at };
  }
}

const WHEN_PREFIX: Record<AnnouncementItem["state"], string> = {
  scheduled: "goes live ",
  draft: "edited ",
  published: "",
  expired: "",
  archived: "",
};

/**
 * The broadcasts the account may manage: every one of the institution's with
 * announcements.manage, else its own. Write, edit, schedule and archive;
 * find by state, search and a range of publish days. A change of filter
 * keeps the last results on screen until the new ones arrive.
 */
export function BroadcastStudio({ canManage }: { canManage: boolean }) {
  const { user } = useAuth();
  const client = useQueryClient();
  const [state, setState] = useState<"all" | AnnouncementStateFilter>("all");
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim(), 300);
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [composer, setComposer] = useState<{
    editing: AnnouncementItem | null;
  } | null>(null);
  const [archiving, setArchiving] = useState<AnnouncementItem | null>(null);
  const [viewing, setViewing] = useState<AnnouncementItem | null>(null);

  const hasDateFilter = Boolean(fromDate || toDate);
  const rangeInvalid = isDateRangeInvalid(fromDate, toDate);
  const filtered = Boolean(q || hasDateFilter || state !== "all");
  const params: BroadcastParams = {
    state: state === "all" ? undefined : state,
    q: q || undefined,
    from: fromDate ? localDayStartISO(fromDate) : undefined,
    to: toDate ? localDayEndISO(toDate) : undefined,
  };
  const list = useInfiniteQuery({
    queryKey: broadcastKeys.list(user.institution_id, params),
    queryFn: async ({ pageParam }) => ({
      ...(await api.getBroadcasts({
        ...params,
        limit: PAGE_SIZE,
        cursor: pageParam,
      })),
      // What the results were asked with, for the empty state
      filtered,
    }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    // An inverted range is never asked for
    enabled: !rangeInvalid,
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const stale = list.isPlaceholderData;
  const shownFiltered = list.data?.pages[0]?.filtered ?? filtered;

  const archive = useMutation({
    mutationFn: (id: number) => api.archiveBroadcast(id),
    onSuccess: (item) => {
      toast.success("Announcement archived", {
        description: `“${item.title}” has left every feed.`,
      });
      setArchiving(null);
      void client.invalidateQueries({ queryKey: broadcastKeys.all });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
    },
    onError: (err) =>
      toast.error("Could not archive it", {
        description: apiErrorMessage(err),
      }),
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div
          role="tablist"
          aria-label="Status"
          className="inline-flex w-full flex-wrap gap-1 rounded-xl bg-muted p-1 sm:w-auto"
        >
          {STATE_FILTERS.map((f) => (
            <button
              key={f.value}
              type="button"
              role="tab"
              aria-selected={state === f.value}
              onClick={() => setState(f.value)}
              className={cn(
                "flex-1 rounded-lg px-3 py-1.5 text-sm font-medium transition-colors sm:flex-none",
                state === f.value
                  ? "bg-card text-foreground shadow-sm"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {f.label}
            </button>
          ))}
        </div>
        <div className="flex gap-2">
          <SearchField
            value={search}
            onChange={setSearch}
            label="Search broadcasts"
            busy={stale && list.isFetching}
            className="flex-1 lg:w-64"
          />
          <Button
            className="shrink-0 gap-1.5"
            onClick={() => setComposer({ editing: null })}
          >
            <Plus className="h-4 w-4" />
            <span className="hidden sm:inline">New announcement</span>
            <span className="sm:hidden">New</span>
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

      {list.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Broadcasts could not be loaded</AlertTitle>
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
          <Megaphone className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">
            {shownFiltered ? "Nothing matches" : "No broadcasts yet"}
          </p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            {shownFiltered
              ? "Try another search, date range or status."
              : canManage
                ? "Announcements you and your colleagues write will be listed here."
                : "Announcements you write to your classes will be listed here."}
          </p>
        </div>
      ) : (
        <ul
          className={cn("space-y-2", stale && "opacity-70 transition-opacity")}
          aria-label="Broadcasts"
          aria-busy={stale || undefined}
        >
          {items.map((item) => (
            <li
              key={item.id}
              data-testid="broadcast-row"
              className="rounded-2xl border bg-card p-4 shadow-xs"
            >
              <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                <div className="min-w-0 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge
                      variant="outline"
                      className={cn(STATE_CLASSES[item.state])}
                    >
                      {STATE_LABELS[item.state]}
                    </Badge>
                    {item.pinned && (
                      <Badge variant="outline" className="gap-1">
                        <Pin className="h-3 w-3" /> Pinned
                      </Badge>
                    )}
                    {item.priority !== "normal" && (
                      <Badge
                        variant="outline"
                        className={cn(PRIORITY_CLASSES[item.priority])}
                      >
                        {PRIORITY_LABELS[item.priority]}
                      </Badge>
                    )}
                    <span className="text-xs text-muted-foreground">
                      {CATEGORY_LABELS[item.category]}
                    </span>
                  </div>
                  <p className="break-words font-semibold text-foreground">
                    {item.title}
                  </p>
                  <p className="line-clamp-2 break-words text-sm text-muted-foreground">
                    {item.body}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {audienceSummary(item)}
                    {" · "}
                    {WHEN_PREFIX[item.state]}
                    <time dateTime={whenOf(item).at} className="tabular-nums">
                      {localTime(whenOf(item).at)}
                    </time>
                    {canManage && item.author_name
                      ? ` · by ${item.author_name}`
                      : ""}
                  </p>
                </div>
                <div className="flex shrink-0 gap-1.5">
                  <Button
                    variant="ghost"
                    size="sm"
                    className="gap-1.5"
                    onClick={() => setViewing(item)}
                  >
                    <Eye className="h-4 w-4" /> View
                  </Button>
                  {item.can_edit && (
                    <>
                      <Button
                        variant="outline"
                        size="sm"
                        className="gap-1.5"
                        onClick={() => setComposer({ editing: item })}
                      >
                        <Pencil className="h-4 w-4" /> Edit
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        className="gap-1.5 text-destructive hover:text-destructive"
                        onClick={() => setArchiving(item)}
                        aria-label={`Archive ${item.title}`}
                      >
                        <Archive className="h-4 w-4" />
                      </Button>
                    </>
                  )}
                </div>
              </div>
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
            Load older
          </Button>
        </div>
      )}

      {composer && (
        <AnnouncementComposer
          key={composer.editing?.id ?? "new"}
          editing={composer.editing}
          canManage={canManage}
          onClose={() => setComposer(null)}
        />
      )}

      <AlertDialog
        open={archiving !== null}
        onOpenChange={(o) => !o && !archive.isPending && setArchiving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Archive this announcement?</AlertDialogTitle>
            <AlertDialogDescription>
              {archiving?.state === "published"
                ? `“${archiving.title}” is live. Archiving takes it out of every recipient's feed at once, and it can no longer be edited.`
                : `“${archiving?.title ?? ""}” will be archived and can no longer be edited.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={archive.isPending}>
              Keep it
            </AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              disabled={archive.isPending}
              onClick={(e) => {
                e.preventDefault();
                if (archiving) archive.mutate(archiving.id);
              }}
            >
              {archive.isPending && (
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              )}
              Archive
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <BroadcastSheet item={viewing} onClose={() => setViewing(null)} />
    </div>
  );
}

/** One broadcast in full, with how many of its recipients opened it. */
function BroadcastSheet({
  item,
  onClose,
}: {
  item: AnnouncementItem | null;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const detail = useQuery({
    queryKey: broadcastKeys.detail(user.institution_id, item?.id ?? 0),
    queryFn: () => api.getBroadcast(item!.id),
    enabled: item !== null,
  });
  const shown = detail.data ?? item;
  return (
    <Sheet open={item !== null} onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-lg">
        {shown && (
          <>
            <SheetHeader className="space-y-2 text-left">
              <Badge
                variant="outline"
                className={cn("w-fit", STATE_CLASSES[shown.state])}
              >
                {STATE_LABELS[shown.state]}
              </Badge>
              <SheetTitle className="break-words text-xl leading-snug">
                {shown.title}
              </SheetTitle>
              <SheetDescription>
                {shown.author_name ? `${shown.author_name} · ` : ""}
                {localTime(shown.publish_at)}
              </SheetDescription>
            </SheetHeader>
            <div className="mt-6 whitespace-pre-wrap break-words text-sm leading-relaxed">
              {shown.body}
            </div>
            <dl className="mt-6 space-y-2 rounded-xl border bg-muted/30 p-3 text-sm">
              <div className="flex justify-between gap-3">
                <dt className="text-muted-foreground">{whenOf(shown).label}</dt>
                <dd>
                  <time dateTime={whenOf(shown).at} className="tabular-nums">
                    {localTime(whenOf(shown).at)}
                  </time>
                </dd>
              </div>
              <div className="flex justify-between gap-3">
                <dt className="text-muted-foreground">Audience</dt>
                <dd className="text-right">{audienceSummary(shown)}</dd>
              </div>
              {shown.targets.length > 3 && (
                <div className="flex flex-wrap gap-1">
                  {shown.targets.map((t) => (
                    <Badge
                      key={`${t.type}:${t.id}`}
                      variant="secondary"
                      className="font-normal"
                    >
                      {t.label || `#${t.id}`}
                    </Badge>
                  ))}
                </div>
              )}
              {shown.expires_at && (
                <div className="flex justify-between gap-3">
                  <dt className="text-muted-foreground">Expires</dt>
                  <dd>
                    <time dateTime={shown.expires_at} className="tabular-nums">
                      {localTime(shown.expires_at)}
                    </time>
                  </dd>
                </div>
              )}
              <div className="flex justify-between gap-3">
                <dt className="text-muted-foreground">Opened by</dt>
                <dd data-testid="read-count">
                  {detail.isPending
                    ? "…"
                    : `${shown.read_count ?? 0} recipient${shown.read_count === 1 ? "" : "s"}`}
                </dd>
              </div>
            </dl>
            <p className="mt-2 text-[11px] text-muted-foreground">
              Counts people who opened it (and have not marked it unread since);
              marking everything read is not counted.
            </p>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}

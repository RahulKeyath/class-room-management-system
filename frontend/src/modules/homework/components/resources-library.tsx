import { useMemo, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertCircle,
  Archive,
  Library,
  Loader2,
  Pencil,
  Pin,
  PinOff,
  Send,
  Trash2,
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
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  RESOURCE_STATUSES,
  RESOURCE_TYPES,
  api,
  apiErrorMessage,
  type ResourceItem,
  type ResourceParams,
  type ResourceStatus,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  NOTIFICATIONS_KEY,
  relativeTime,
  sameInstitutionPlaceholder,
} from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  HOMEWORK_KEY,
  RESOURCE_STATUS_LABELS,
  RESOURCE_TYPE_LABELS,
  homeworkKeys,
  targetSummary,
} from "../lib";
import { ALL, type ResourceFilters } from "../filters";
import {
  EmptyState,
  ListSkeleton,
  ToggleChip,
  WardSwitcher,
} from "./assignment-lists";
import { FileDownloadButton, SafeLink } from "./attachments";

const PAGE_SIZE = 25;

/** The resource itself: its file to download, or its link to follow. */
function ResourceOpen({ item }: { item: ResourceItem }) {
  if (item.file)
    return (
      <FileDownloadButton
        fileId={item.file.id}
        name={item.file.name}
        size={item.file.byte_size}
      />
    );
  if (item.external_url) return <SafeLink url={item.external_url} />;
  return null;
}

function useResourceActions(onDone?: () => void) {
  const client = useQueryClient();
  const refresh = () => {
    void client.invalidateQueries({ queryKey: HOMEWORK_KEY });
    void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
  };
  const change = useMutation({
    mutationFn: (v: {
      item: ResourceItem;
      status?: ResourceStatus;
      pinned?: boolean;
    }) =>
      api.setResourceStatus(v.item.id, {
        ...(v.status ? { status: v.status } : {}),
        ...(v.pinned !== undefined ? { pinned: v.pinned } : {}),
      }),
    onSuccess: (item, v) => {
      toast.success(
        v.pinned !== undefined
          ? item.pinned
            ? "Pinned to the top"
            : "Unpinned"
          : `Resource ${RESOURCE_STATUS_LABELS[item.status].toLowerCase()}`,
      );
      refresh();
    },
    onError: (err) =>
      toast.error("It could not be changed", {
        description: apiErrorMessage(err),
      }),
  });
  const remove = useMutation({
    mutationFn: (item: ResourceItem) => api.deleteResource(item.id),
    onSuccess: () => {
      toast.success("Resource deleted");
      refresh();
      onDone?.();
    },
    onError: (err) =>
      toast.error("It could not be deleted", {
        description: apiErrorMessage(err),
      }),
  });
  return { change, remove };
}

/**
 * One resource: what it is, for which course and whom, and the file or
 * link itself. Pinning, publishing, archiving, editing and deleting sit
 * beside it, only where the API says the account may (can_edit).
 */
export function ResourceCard({
  item,
  library,
  onEdit,
  onDelete,
  onOpen,
}: {
  item: ResourceItem;
  library: boolean;
  onEdit?: (item: ResourceItem) => void;
  onDelete?: (item: ResourceItem) => void;
  onOpen?: (item: ResourceItem) => void;
}) {
  const { change } = useResourceActions();
  const busy = change.isPending;
  const next: ResourceStatus | null =
    item.status === "published"
      ? "archived"
      : item.status === "draft" || item.status === "archived"
        ? "published"
        : null;
  return (
    <li
      className="flex flex-col gap-3 rounded-2xl border bg-card p-4 shadow-xs"
      data-testid="resource-card"
    >
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="rounded-full border px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
              {RESOURCE_TYPE_LABELS[item.resource_type]}
            </span>
            {item.pinned && (
              <span className="inline-flex items-center gap-1 rounded-full border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:text-amber-300">
                <Pin className="h-3 w-3" aria-hidden /> Pinned
              </span>
            )}
            {library && item.status !== "published" && (
              <span className="rounded-full border bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
                {RESOURCE_STATUS_LABELS[item.status]}
              </span>
            )}
          </div>
          {onOpen ? (
            <button
              type="button"
              className="mt-2 block max-w-full truncate text-left font-semibold hover:underline"
              onClick={() => onOpen(item)}
            >
              {item.title}
            </button>
          ) : (
            <p className="mt-2 truncate font-semibold">{item.title}</p>
          )}
          <p className="truncate text-xs text-muted-foreground">
            {[
              item.course_name,
              library ? targetSummary(item) : "",
              item.created_by_name,
              relativeTime(item.updated_at),
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        {library && item.can_edit && (
          <div className="flex shrink-0 gap-0.5">
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              disabled={busy}
              aria-label={
                item.pinned ? `Unpin ${item.title}` : `Pin ${item.title}`
              }
              onClick={() => change.mutate({ item, pinned: !item.pinned })}
            >
              {item.pinned ? (
                <PinOff className="h-4 w-4" />
              ) : (
                <Pin className="h-4 w-4" />
              )}
            </Button>
            {next && (
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                disabled={busy}
                aria-label={
                  next === "published"
                    ? `Publish ${item.title}`
                    : `Archive ${item.title}`
                }
                onClick={() => change.mutate({ item, status: next })}
              >
                {busy && change.variables?.status === next ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : next === "published" ? (
                  <Send className="h-4 w-4" />
                ) : (
                  <Archive className="h-4 w-4" />
                )}
              </Button>
            )}
            {onEdit && (
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                aria-label={`Edit ${item.title}`}
                onClick={() => onEdit(item)}
              >
                <Pencil className="h-4 w-4" />
              </Button>
            )}
            {onDelete && (
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8 text-destructive hover:text-destructive"
                aria-label={`Delete ${item.title}`}
                onClick={() => onDelete(item)}
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            )}
          </div>
        )}
      </div>
      {item.description && (
        <p className="line-clamp-3 whitespace-pre-wrap break-words text-sm text-muted-foreground">
          {item.description}
        </p>
      )}
      <ResourceOpen item={item} />
    </li>
  );
}

/** One resource on its own (a deep link's), as the API lets the account see it. */
export function ResourceDialog({
  resourceId,
  wardId,
  onClose,
}: {
  resourceId: number | null;
  wardId?: number;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const res = useQuery({
    queryKey: homeworkKeys.resource(
      user.institution_id,
      resourceId ?? 0,
      wardId,
    ),
    queryFn: () => api.getResource(resourceId!, wardId),
    enabled: resourceId !== null,
    retry: false,
  });
  const r = res.data;
  return (
    <Dialog open={resourceId !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[92vh] w-[calc(100vw-2rem)] max-w-lg overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="break-words pr-6">
            {r?.title ?? "Resource"}
          </DialogTitle>
          <DialogDescription>
            {r
              ? [
                  RESOURCE_TYPE_LABELS[r.resource_type],
                  r.course_name,
                  r.created_by_name,
                ]
                  .filter(Boolean)
                  .join(" · ")
              : res.isError
                ? "It could not be opened."
                : "Loading…"}
          </DialogDescription>
        </DialogHeader>
        {res.isError ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>This resource could not be opened</AlertTitle>
            <AlertDescription>{apiErrorMessage(res.error)}</AlertDescription>
          </Alert>
        ) : !r ? (
          <Skeleton className="h-24 w-full rounded-xl" />
        ) : (
          <div className="space-y-4">
            {r.description && (
              <p className="whitespace-pre-wrap break-words text-sm">
                {r.description}
              </p>
            )}
            <ResourceOpen item={r} />
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

/**
 * Learning resources: the library of every class's (homework.view or
 * .manage) or the account's own (teaching alone), with drafts and archived
 * ones to manage; or (mode "my") those shared with the learner the account
 * reads as, pinned first, then newest.
 */
export function ResourcesLibrary({
  mode,
  filters,
  onFiltersChange,
  seesAll,
  wardId,
  onWardChange,
  onEdit,
  onOpen,
}: {
  mode: "library" | "my";
  filters: ResourceFilters;
  onFiltersChange: (next: ResourceFilters) => void;
  /** The library holds other teachers' resources too */
  seesAll?: boolean;
  wardId?: number;
  onWardChange?: (id: number | undefined) => void;
  onEdit?: (item: ResourceItem) => void;
  onOpen?: (item: ResourceItem) => void;
}) {
  const { user } = useAuth();
  const library = mode === "library";
  const f = filters;
  const debounced = useDebouncedValue(f.search.trim(), 300);
  const q = f.search.trim() ? debounced : "";
  const [deleting, setDeleting] = useState<ResourceItem | null>(null);
  const { remove } = useResourceActions(() => setDeleting(null));
  const params: ResourceParams = library
    ? {
        status: f.status === ALL ? undefined : f.status,
        resource_type: f.type === ALL ? undefined : f.type,
        pinned: f.pinned || undefined,
        mine: f.mine || undefined,
        q: q || undefined,
      }
    : {
        ward_id: wardId,
        resource_type: f.type === ALL ? undefined : f.type,
        q: q || undefined,
      };
  const list = useInfiniteQuery({
    queryKey: homeworkKeys.resources(user.institution_id, mode, params),
    queryFn: ({ pageParam }) => {
      const page = { ...params, cursor: pageParam, limit: PAGE_SIZE };
      return library ? api.getResources(page) : api.getMyResources(page);
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => (last.has_more ? last.next_cursor : undefined),
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const items = useMemo(
    () => list.data?.pages.flatMap((p) => p.items) ?? [],
    [list.data],
  );
  const first = list.data?.pages[0];
  const stale = list.isPlaceholderData;
  const filtered = library
    ? f.type !== ALL || f.status !== ALL || f.pinned || f.mine || Boolean(q)
    : f.type !== ALL || Boolean(q);

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          <Select
            value={f.type}
            onValueChange={(v) =>
              onFiltersChange({ ...f, type: v as ResourceFilters["type"] })
            }
          >
            <SelectTrigger aria-label="Resource type" className="h-9 w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Every type</SelectItem>
              {RESOURCE_TYPES.map((t) => (
                <SelectItem key={t} value={t}>
                  {RESOURCE_TYPE_LABELS[t]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {library && (
            <>
              <Select
                value={f.status}
                onValueChange={(v) =>
                  onFiltersChange({
                    ...f,
                    status: v as ResourceFilters["status"],
                  })
                }
              >
                <SelectTrigger aria-label="Status" className="h-9 w-36">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>Every status</SelectItem>
                  {RESOURCE_STATUSES.map((st) => (
                    <SelectItem key={st} value={st}>
                      {RESOURCE_STATUS_LABELS[st]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <ToggleChip
                pressed={f.pinned}
                onClick={() => onFiltersChange({ ...f, pinned: !f.pinned })}
              >
                Pinned
              </ToggleChip>
              {seesAll && (
                <ToggleChip
                  pressed={f.mine}
                  onClick={() => onFiltersChange({ ...f, mine: !f.mine })}
                >
                  Shared by me
                </ToggleChip>
              )}
            </>
          )}
        </div>
        <div className="flex flex-col gap-2 sm:flex-row">
          {!library && onWardChange && (
            <WardSwitcher
              wards={first?.wards ?? []}
              value={first?.ward_id}
              onChange={onWardChange}
            />
          )}
          <SearchField
            value={f.search}
            onChange={(search) => onFiltersChange({ ...f, search })}
            label="Search resources"
            busy={stale && list.isFetching}
            className="sm:w-60"
          />
        </div>
      </div>

      <div className="relative min-h-[16rem]">
        {list.isError ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>Resources could not be loaded</AlertTitle>
            <AlertDescription>
              {apiErrorMessage(list.error)}
              {!library && wardId !== undefined && onWardChange && (
                <Button
                  variant="link"
                  className="h-auto px-1"
                  onClick={() => onWardChange(undefined)}
                >
                  Show my first child
                </Button>
              )}
            </AlertDescription>
          </Alert>
        ) : list.isPending && !stale ? (
          <ListSkeleton />
        ) : items.length === 0 ? (
          <EmptyState
            icon={Library}
            title={filtered ? "No resources match" : "No resources yet"}
          >
            {filtered
              ? "Try another type, status or search."
              : library
                ? "Notes, slides, worksheets and links shared with classes will appear here."
                : "Notes, slides and links your teachers share will appear here."}
          </EmptyState>
        ) : (
          <div className="space-y-3">
            <ul
              className={cn(
                "grid gap-3 transition-opacity md:grid-cols-2",
                stale && "opacity-60",
              )}
              aria-label="Resources"
              aria-busy={(stale && list.isFetching) || undefined}
            >
              {items.map((item) => (
                <ResourceCard
                  key={item.id}
                  item={item}
                  library={library}
                  onEdit={onEdit}
                  onDelete={setDeleting}
                  onOpen={onOpen}
                />
              ))}
            </ul>
            {list.hasNextPage && (
              <div className="flex justify-center">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void list.fetchNextPage()}
                  disabled={list.isFetchingNextPage}
                >
                  {list.isFetchingNextPage && (
                    <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
                  )}
                  Load more
                </Button>
              </div>
            )}
          </div>
        )}
      </div>

      <AlertDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && !remove.isPending && setDeleting(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this resource?</AlertDialogTitle>
            <AlertDialogDescription>
              {deleting?.title} and its file are removed for good, and its
              notification is withdrawn.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={remove.isPending}>
              Keep it
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault();
                if (deleting) remove.mutate(deleting);
              }}
              disabled={remove.isPending}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              {remove.isPending && (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              )}
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

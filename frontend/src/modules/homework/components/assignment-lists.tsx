import { useMemo } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  BookOpenCheck,
  ClipboardCheck,
  Loader2,
  Paperclip,
  Pencil,
  UserRound,
} from "lucide-react";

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
  ASSIGNMENT_STATUSES,
  api,
  apiErrorMessage,
  type AssignmentItem,
  type HomeworkBoardParams,
  type MyHomeworkParams,
  type WardItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  LEARNER_STATE_CLASSES,
  LEARNER_STATE_LABELS,
  STATUS_CLASSES,
  STATUS_LABELS,
  TYPE_CLASSES,
  TYPE_LABELS,
  URGENCY_CLASSES,
  dueUrgency,
  formatDue,
  homeworkKeys,
  marksLabel,
  nextSevenDays,
  targetSummary,
} from "../lib";
import {
  ALL,
  MY_STATES,
  STATE_QUERY,
  type BoardFilters,
  type MyFilters,
} from "../filters";

const PAGE_SIZE = 25;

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

/** A thin bar while new results load over the last ones. */
function LoadingBar({ show }: { show: boolean }) {
  return (
    <div
      aria-hidden
      className={cn(
        "absolute inset-x-0 -top-2 h-0.5 overflow-hidden rounded-full transition-opacity",
        show ? "opacity-100" : "opacity-0",
      )}
    >
      <div className="h-full w-1/3 animate-pulse rounded-full bg-primary" />
    </div>
  );
}

/** The first load's placeholder: fixed-height cards, so nothing jumps. */
export function ListSkeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div className="space-y-2" aria-busy="true" data-testid="list-skeleton">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-28 w-full rounded-2xl" />
      ))}
    </div>
  );
}

export function EmptyState({
  icon: Icon = BookOpenCheck,
  title,
  children,
}: {
  icon?: typeof BookOpenCheck;
  title: string;
  children?: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
      <Icon className="mb-3 h-9 w-9 text-muted-foreground/60" />
      <p className="font-medium">{title}</p>
      {children && (
        <p className="mt-1 max-w-sm text-sm text-muted-foreground">
          {children}
        </p>
      )}
    </div>
  );
}

/** A guardian's choice of ward, shown only with more than one. */
export function WardSwitcher({
  wards,
  value,
  onChange,
}: {
  wards: readonly WardItem[];
  value: number | null | undefined;
  onChange: (id: number | undefined) => void;
}) {
  if (wards.length < 2) return null;
  return (
    <Select
      value={value ? String(value) : String(wards[0].student_id)}
      onValueChange={(v) => onChange(Number(v))}
    >
      <SelectTrigger aria-label="Child" className="h-9 sm:w-56">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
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
  );
}

/**
 * One assignment: what it is, its course, when it is due and how soon, and
 * where the learner (or, on the board, the class) stands with it. The card
 * opens the assignment; reviewing and editing sit beside it, offered only
 * where the API says the account may (can_grade, can_edit).
 */
export function AssignmentCard({
  item,
  board,
  onOpen,
  onReview,
  onEdit,
}: {
  item: AssignmentItem;
  board: boolean;
  onOpen: (item: AssignmentItem) => void;
  onReview?: (item: AssignmentItem) => void;
  onEdit?: (item: AssignmentItem) => void;
}) {
  const due = dueUrgency(item);
  const mine = item.my_submission;
  const marks = marksLabel(mine?.marks_awarded, item.max_marks);
  const counts = item.counts;
  return (
    <li
      className="group relative rounded-2xl border bg-card shadow-xs transition-colors hover:border-primary/30"
      data-testid="assignment-card"
    >
      <button
        type="button"
        onClick={() => onOpen(item)}
        className="block w-full rounded-2xl p-4 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        aria-label={`Open ${item.title}`}
      >
        <div className="flex flex-wrap items-center gap-1.5 pr-24">
          <span
            className={cn(
              "rounded-full border px-2 py-0.5 text-[11px] font-medium",
              TYPE_CLASSES[item.assignment_type],
            )}
          >
            {TYPE_LABELS[item.assignment_type]}
          </span>
          {board
            ? item.status !== "published" && (
                <span
                  className={cn(
                    "rounded-full border px-2 py-0.5 text-[11px] font-medium",
                    STATUS_CLASSES[item.status],
                  )}
                >
                  {STATUS_LABELS[item.status]}
                </span>
              )
            : item.learner_state &&
              item.learner_state !== "pending" &&
              item.learner_state !== "overdue" && (
                <span
                  className={cn(
                    "rounded-full border px-2 py-0.5 text-[11px] font-medium",
                    LEARNER_STATE_CLASSES[item.learner_state],
                  )}
                >
                  {LEARNER_STATE_LABELS[item.learner_state]}
                </span>
              )}
          <span
            className={cn(
              "rounded-full border px-2 py-0.5 text-[11px] font-semibold",
              URGENCY_CLASSES[due.tone],
            )}
            data-testid="urgency"
          >
            {due.label}
          </span>
        </div>
        <p className="mt-2 truncate font-semibold">{item.title}</p>
        <p className="truncate text-xs text-muted-foreground">
          {item.course_name}
          {item.course_code && ` (${item.course_code})`}
          {board && ` · ${targetSummary(item)}`}
          {!board && item.created_by_name && ` · ${item.created_by_name}`}
        </p>
        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <span className="tabular-nums">
            Due <time dateTime={item.due_at}>{formatDue(item.due_at)}</time>
          </span>
          {item.attachments.length > 0 && (
            <span className="inline-flex items-center gap-1">
              <Paperclip className="h-3 w-3" aria-hidden />
              {item.attachments.length}
            </span>
          )}
          {marks && (
            <span className="font-medium text-foreground tabular-nums">
              Marks {marks}
            </span>
          )}
          {mine?.is_late && (
            <span className="text-rose-600">Handed in late</span>
          )}
          {board && counts && item.submission_mode !== "no_submission" && (
            <span className="tabular-nums">
              {counts.handed_in} handed in
              {counts.to_grade > 0 && (
                <span className="font-medium text-amber-700 dark:text-amber-300">
                  {" "}
                  · {counts.to_grade} to grade
                </span>
              )}
              {counts.late > 0 && ` · ${counts.late} late`}
            </span>
          )}
        </div>
      </button>
      {board && (item.can_grade || item.can_edit) && (
        <div className="absolute right-3 top-3 flex gap-1">
          {item.can_grade &&
            item.submission_mode !== "no_submission" &&
            item.status !== "draft" &&
            onReview && (
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                aria-label={`Review submissions for ${item.title}`}
                onClick={() => onReview(item)}
              >
                <ClipboardCheck className="h-4 w-4" />
              </Button>
            )}
          {item.can_edit && onEdit && (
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
        </div>
      )}
    </li>
  );
}

function PagedList({
  items,
  board,
  stale,
  fetching,
  hasMore,
  loadingMore,
  onMore,
  onOpen,
  onReview,
  onEdit,
}: {
  items: AssignmentItem[];
  board: boolean;
  stale: boolean;
  fetching: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  onMore: () => void;
  onOpen: (item: AssignmentItem) => void;
  onReview?: (item: AssignmentItem) => void;
  onEdit?: (item: AssignmentItem) => void;
}) {
  return (
    <div className="space-y-3">
      <ul
        className={cn("space-y-2 transition-opacity", stale && "opacity-60")}
        aria-busy={(stale && fetching) || undefined}
        aria-label={board ? "Assignments" : "My homework"}
      >
        {items.map((item) => (
          <AssignmentCard
            key={item.id}
            item={item}
            board={board}
            onOpen={onOpen}
            onReview={onReview}
            onEdit={onEdit}
          />
        ))}
      </ul>
      {hasMore && (
        <div className="flex justify-center">
          <Button
            variant="outline"
            size="sm"
            onClick={onMore}
            disabled={loadingMore}
          >
            {loadingMore && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
            Load more
          </Button>
        </div>
      )}
    </div>
  );
}

// ── A learner's (or a guardian's ward's) homework ───────────────────────

/**
 * The homework set for the learner the account reads as: itself, or (a
 * guardian) the ward chosen, with a switcher when there is more than one.
 * What is still to do comes first, soonest due; work handed in after.
 */
export function MyHomework({
  filters,
  onFiltersChange,
  wardId,
  onWardChange,
  onOpen,
}: {
  filters: MyFilters;
  onFiltersChange: (next: MyFilters) => void;
  wardId?: number;
  onWardChange: (id: number | undefined) => void;
  onOpen: (item: AssignmentItem) => void;
}) {
  const { user } = useAuth();
  const debounced = useDebouncedValue(filters.search.trim(), 300);
  const q = filters.search.trim() ? debounced : "";
  const params: MyHomeworkParams = {
    ward_id: wardId,
    state: STATE_QUERY[filters.state],
    q: q || undefined,
  };
  const list = useInfiniteQuery({
    queryKey: homeworkKeys.my(user.institution_id, params),
    queryFn: ({ pageParam }) =>
      api.getMyHomework({ ...params, cursor: pageParam, limit: PAGE_SIZE }),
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
  const wards = first?.wards ?? [];
  const learner = first?.learner;
  const stale = list.isPlaceholderData;
  const filtered = filters.state !== ALL || Boolean(q);

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <Segmented
          label="Show"
          value={filters.state}
          options={MY_STATES}
          onChange={(state) => onFiltersChange({ ...filters, state })}
        />
        <div className="flex flex-col gap-2 sm:flex-row">
          <WardSwitcher
            wards={wards}
            value={first?.ward_id}
            onChange={onWardChange}
          />
          <SearchField
            value={filters.search}
            onChange={(search) => onFiltersChange({ ...filters, search })}
            label="Search homework"
            busy={stale && list.isFetching}
            className="sm:w-60"
          />
        </div>
      </div>
      {learner && !learner.is_self && (
        <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
          <UserRound className="h-4 w-4" aria-hidden />
          Showing {learner.full_name}
          {learner.class_name && ` · ${learner.class_name}`}
        </p>
      )}

      <div className="relative min-h-[16rem]">
        <LoadingBar show={stale && list.isFetching} />
        {list.isError ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>Homework could not be loaded</AlertTitle>
            <AlertDescription>
              {apiErrorMessage(list.error)}
              {wardId !== undefined && (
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
          <EmptyState title={filtered ? "Nothing matches" : "No homework yet"}>
            {filtered
              ? "Try another filter or search."
              : learner
                ? "Homework set for your classes will appear here, with when it is due."
                : "There is no student record to show homework for."}
          </EmptyState>
        ) : (
          <PagedList
            items={items}
            board={false}
            stale={stale}
            fetching={list.isFetching}
            hasMore={Boolean(list.hasNextPage)}
            loadingMore={list.isFetchingNextPage}
            onMore={() => void list.fetchNextPage()}
            onOpen={onOpen}
          />
        )}
      </div>
    </div>
  );
}

// ── The board ───────────────────────────────────────────────────────────

const SCOPES = [
  { value: "all", label: "All" },
  { value: "mine", label: "Set by me" },
] as const;

/**
 * The assignments board: every class's (homework.view or .manage) or the
 * account's own (teaching alone), newest due first, with what is handed
 * in and still to grade on each.
 */
export function AssignmentBoard({
  filters,
  onFiltersChange,
  seesAll,
  onOpen,
  onReview,
  onEdit,
}: {
  filters: BoardFilters;
  onFiltersChange: (next: BoardFilters) => void;
  /** The account sees other teachers' assignments too */
  seesAll: boolean;
  onOpen: (item: AssignmentItem) => void;
  onReview: (item: AssignmentItem) => void;
  onEdit: (item: AssignmentItem) => void;
}) {
  const { user } = useAuth();
  const f = filters;
  const debounced = useDebouncedValue(f.search.trim(), 300);
  const q = f.search.trim() ? debounced : "";
  // The week's window is fixed when chosen, so the key is stable
  const week = useMemo(() => (f.week ? nextSevenDays() : undefined), [f.week]);
  const params: HomeworkBoardParams = {
    status: f.status === ALL ? undefined : f.status,
    mine: f.mine || undefined,
    needs_grading: f.needsGrading || undefined,
    ...week,
    q: q || undefined,
  };
  const list = useInfiniteQuery({
    queryKey: homeworkKeys.board(user.institution_id, params),
    queryFn: ({ pageParam }) =>
      api.getHomeworkBoard({ ...params, cursor: pageParam, limit: PAGE_SIZE }),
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
  const stale = list.isPlaceholderData;
  const filtered =
    f.status !== ALL || f.mine || f.needsGrading || f.week || Boolean(q);

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-wrap items-center gap-2">
          {seesAll && (
            <Segmented
              label="Set by"
              value={f.mine ? "mine" : "all"}
              options={SCOPES}
              onChange={(v) => onFiltersChange({ ...f, mine: v === "mine" })}
            />
          )}
          <Select
            value={f.status}
            onValueChange={(v) =>
              onFiltersChange({ ...f, status: v as BoardFilters["status"] })
            }
          >
            <SelectTrigger aria-label="Status" className="h-9 w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Every status</SelectItem>
              {ASSIGNMENT_STATUSES.map((st) => (
                <SelectItem key={st} value={st}>
                  {STATUS_LABELS[st]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <ToggleChip
            pressed={f.week}
            onClick={() => onFiltersChange({ ...f, week: !f.week })}
          >
            Due next 7 days
          </ToggleChip>
          <ToggleChip
            pressed={f.needsGrading}
            onClick={() =>
              onFiltersChange({ ...f, needsGrading: !f.needsGrading })
            }
          >
            Needs grading
          </ToggleChip>
        </div>
        <SearchField
          value={f.search}
          onChange={(search) => onFiltersChange({ ...f, search })}
          label="Search assignments"
          busy={stale && list.isFetching}
          className="lg:w-64"
        />
      </div>

      <div className="relative min-h-[16rem]">
        <LoadingBar show={stale && list.isFetching} />
        {list.isError ? (
          <Alert variant="destructive">
            <AlertCircle className="h-4 w-4" />
            <AlertTitle>The board could not be loaded</AlertTitle>
            <AlertDescription>{apiErrorMessage(list.error)}</AlertDescription>
          </Alert>
        ) : list.isPending && !stale ? (
          <ListSkeleton />
        ) : items.length === 0 ? (
          <EmptyState
            title={filtered ? "No assignments match" : "No assignments yet"}
          >
            {filtered
              ? "Try another status, window or search."
              : "Assignments set for classes will appear here, with what has been handed in."}
          </EmptyState>
        ) : (
          <PagedList
            items={items}
            board
            stale={stale}
            fetching={list.isFetching}
            hasMore={Boolean(list.hasNextPage)}
            loadingMore={list.isFetchingNextPage}
            onMore={() => void list.fetchNextPage()}
            onOpen={onOpen}
            onReview={onReview}
            onEdit={onEdit}
          />
        )}
      </div>
    </div>
  );
}

export function ToggleChip({
  pressed,
  onClick,
  children,
}: {
  pressed: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={cn(
        "h-9 rounded-full border px-3 text-sm transition-colors",
        pressed
          ? "border-primary/50 bg-primary/10 font-medium text-foreground"
          : "text-muted-foreground hover:bg-muted",
      )}
    >
      {children}
    </button>
  );
}

import { useMemo, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { CalendarPlus, Check, Loader2, X } from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription } from "@/components/ui/alert";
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
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  apiErrorStatus,
  type LeaveBalance,
  type LeaveItem,
  type LeaveStatus,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  EMPTY_LEAVE_FORM,
  MAX_REASON_LENGTH,
  MAX_REMARKS_LENGTH,
  STAFF_ATTENDANCE_KEY,
  formatDays,
  isYmd,
  leaveFormError,
  leaveInput,
  leaveSpan,
  staffAttendanceKeys,
  type LeaveForm,
} from "./lib";
import { EmptyNote, LeaveStatusBadge, LoadError, Segmented } from "./parts";

const PAGE_SIZE = 25;

type QueueFilter = LeaveStatus | "all";
const QUEUE_FILTERS: readonly { value: QueueFilter; label: string }[] = [
  { value: "pending", label: "Pending" },
  { value: "approved", label: "Approved" },
  { value: "rejected", label: "Rejected" },
  { value: "cancelled", label: "Cancelled" },
  { value: "all", label: "All" },
];

const MY_LEAVE_FILTERS: readonly { value: QueueFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "pending", label: "Pending" },
  { value: "approved", label: "Approved" },
  { value: "rejected", label: "Rejected" },
  { value: "cancelled", label: "Cancelled" },
];

/** Refreshes everything leave touches: balances, lists, the register, cover. */
function useInvalidate() {
  const queryClient = useQueryClient();
  return () =>
    void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
}

/**
 * Leave (/staff-attendance?tab=leaves). With staff_attendance.self, one's
 * own balances, requests and a form to apply; with view, mark or manage,
 * the institution's requests; with manage, the decisions. Working days are
 * counted by the API, never sent; who may decide or cancel each request is
 * the API's to say (can_decide, can_cancel).
 */
export function LeaveManagementPanel({
  canSelf,
  canBrowse,
  onOpenLeave,
}: {
  canSelf: boolean;
  canBrowse: boolean;
  onOpenLeave: (id: number) => void;
}) {
  const [view, setView] = useState<"mine" | "queue">(
    canSelf ? "mine" : "queue",
  );
  const shown = canSelf && canBrowse ? view : canSelf ? "mine" : "queue";
  return (
    <div className="space-y-4">
      {canSelf && canBrowse && (
        <Segmented
          label="Whose leave"
          value={view}
          onChange={setView}
          options={[
            { value: "mine", label: "My leave" },
            { value: "queue", label: "Staff requests" },
          ]}
        />
      )}
      {shown === "mine" ? (
        <MyLeave onOpenLeave={onOpenLeave} />
      ) : (
        <LeaveQueue onOpenLeave={onOpenLeave} />
      )}
    </div>
  );
}

/* ── One's own ──────────────────────────────────────────────────── */

function MyLeave({ onOpenLeave }: { onOpenLeave: (id: number) => void }) {
  const { user } = useAuth();
  const [applying, setApplying] = useState(false);
  const [status, setStatus] = useState<QueueFilter>("all");
  const balances = useQuery({
    queryKey: staffAttendanceKeys.balances(user.institution_id),
    queryFn: () => api.getLeaveBalances(),
    retry: false,
  });
  const filters = { status: status === "all" ? undefined : status };
  const mine = useInfiniteQuery({
    queryKey: staffAttendanceKeys.myLeave(user.institution_id, filters),
    queryFn: ({ pageParam }) =>
      api.getMyLeave({ ...filters, cursor: pageParam, limit: PAGE_SIZE }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const items = useMemo(
    () => mine.data?.pages.flatMap((p) => p.items) ?? [],
    [mine.data],
  );

  if (balances.data && !balances.data.has_staff_profile)
    return (
      <Alert>
        <AlertDescription>
          Your account has no staff profile here, so it has no leave of its own.
        </AlertDescription>
      </Alert>
    );

  return (
    <div className="space-y-6">
      <section aria-label="Leave balances" className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-lg font-semibold">
            Balances{balances.data ? ` · ${balances.data.year}` : ""}
          </h2>
          <Button className="gap-1.5" onClick={() => setApplying(true)}>
            <CalendarPlus className="h-4 w-4" /> Apply for leave
          </Button>
        </div>
        {balances.isError ? (
          <LoadError
            title="Balances could not be loaded"
            error={balances.error}
          />
        ) : !balances.data ? (
          <Skeleton className="h-24 w-full rounded-2xl" />
        ) : (
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            {balances.data.items
              .filter((b) => b.status === "active" || b.used_days > 0)
              .map((b) => (
                <BalanceCard key={b.leave_type_id} balance={b} />
              ))}
          </div>
        )}
      </section>

      <section aria-label="My requests" className="space-y-3">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <h2 className="text-lg font-semibold">My requests</h2>
          <Segmented
            label="My request status"
            value={status}
            onChange={setStatus}
            options={MY_LEAVE_FILTERS}
          />
        </div>
        {mine.isError && !mine.data ? (
          <LoadError
            title="Your requests could not be loaded"
            error={mine.error}
            onRetry={() => void mine.refetch()}
          />
        ) : !mine.data ? (
          <Skeleton className="h-32 w-full rounded-2xl" />
        ) : items.length === 0 ? (
          <EmptyNote>
            {status === "all"
              ? "You have not applied for leave."
              : `You have no ${status} requests.`}
          </EmptyNote>
        ) : (
          <ul className="divide-y rounded-2xl border">
            {items.map((item) => (
              <LeaveRow key={item.id} item={item} onOpen={onOpenLeave} />
            ))}
          </ul>
        )}
        {mine.hasNextPage && (
          <LoadMore
            busy={mine.isFetchingNextPage}
            onClick={() => void mine.fetchNextPage()}
          />
        )}
      </section>

      {applying && (
        <ApplyLeaveDialog
          balances={balances.data?.items ?? []}
          onClose={() => setApplying(false)}
        />
      )}
    </div>
  );
}

function BalanceCard({ balance: b }: { balance: LeaveBalance }) {
  return (
    <div
      className="rounded-2xl border bg-card p-4"
      data-testid={`balance-${b.code}`}
    >
      <p className="text-xs font-medium text-muted-foreground">
        {b.name}
        {!b.is_paid && " · unpaid"}
      </p>
      <p className="mt-1 text-2xl font-semibold tabular-nums">
        {b.unlimited ? "No limit" : formatDays(b.available_days ?? 0)}
      </p>
      <p className="text-[11px] text-muted-foreground">
        {formatDays(b.used_days)} taken
        {b.pending_days > 0 && ` · ${formatDays(b.pending_days)} pending`}
        {!b.unlimited && ` of ${formatDays(b.annual_quota)}`}
      </p>
    </div>
  );
}

function ApplyLeaveDialog({
  balances,
  onClose,
}: {
  balances: readonly LeaveBalance[];
  onClose: () => void;
}) {
  const { user } = useAuth();
  const invalidate = useInvalidate();
  const [form, setForm] = useState<LeaveForm>(EMPTY_LEAVE_FORM);
  const [touched, setTouched] = useState(false);
  const types = useQuery({
    queryKey: staffAttendanceKeys.leaveTypes(user.institution_id, false),
    queryFn: () => api.getLeaveTypes(false),
    retry: false,
  });
  const active = (types.data?.items ?? []).filter((t) => t.status === "active");
  const problem = leaveFormError(form, active);
  const chosen = active.find((t) => String(t.id) === form.leave_type_id);
  const balance = balances.find(
    (b) => String(b.leave_type_id) === form.leave_type_id,
  );

  const apply = useMutation({
    mutationFn: () => api.applyLeave(leaveInput(form)),
    onSuccess: (item) => {
      toast.success(
        `Leave requested: ${formatDays(item.days_count)} of ${item.leave_type_name}.`,
      );
      invalidate();
      onClose();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });
  const set = (patch: Partial<LeaveForm>) =>
    setForm((f) => ({ ...f, ...patch }));

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Apply for leave</DialogTitle>
          <DialogDescription>
            Working days are counted for you: weekends and days off under the
            attendance policy are not taken from your allowance.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            setTouched(true);
            if (!problem) apply.mutate();
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor="leave-type">Type of leave</Label>
            <Select
              value={form.leave_type_id}
              onValueChange={(v) => set({ leave_type_id: v })}
            >
              <SelectTrigger id="leave-type" aria-label="Type of leave">
                <SelectValue placeholder="Choose…" />
              </SelectTrigger>
              <SelectContent>
                {active.map((t) => (
                  <SelectItem key={t.id} value={String(t.id)}>
                    {t.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {balance && !balance.unlimited && (
              <p className="text-xs text-muted-foreground">
                {formatDays(balance.available_days ?? 0)} available
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Switch
              id="leave-half-day"
              checked={form.is_half_day}
              onCheckedChange={(v) =>
                set({ is_half_day: v, half_day_session: v ? "morning" : "" })
              }
            />
            <Label htmlFor="leave-half-day">Half a day</Label>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="leave-start">
                {form.is_half_day ? "Day" : "First day"}
              </Label>
              <Input
                id="leave-start"
                type="date"
                value={form.start_date}
                onChange={(e) => set({ start_date: e.target.value })}
              />
            </div>
            {form.is_half_day ? (
              <div className="space-y-1.5">
                <Label htmlFor="leave-session">Session</Label>
                <Select
                  value={form.half_day_session}
                  onValueChange={(v) =>
                    set({
                      half_day_session: v as LeaveForm["half_day_session"],
                    })
                  }
                >
                  <SelectTrigger id="leave-session" aria-label="Session">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="morning">Morning</SelectItem>
                    <SelectItem value="afternoon">Afternoon</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor="leave-end">Last day</Label>
                <Input
                  id="leave-end"
                  type="date"
                  min={form.start_date || undefined}
                  value={form.end_date}
                  onChange={(e) => set({ end_date: e.target.value })}
                />
              </div>
            )}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="leave-reason">
              Reason{chosen && !chosen.requires_reason ? " (optional)" : ""}
            </Label>
            <Textarea
              id="leave-reason"
              rows={3}
              maxLength={MAX_REASON_LENGTH}
              value={form.reason}
              onChange={(e) => set({ reason: e.target.value })}
            />
          </div>
          {touched && problem && (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={apply.isPending}>
              {apply.isPending && (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              )}
              Apply
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/* ── The institution's requests ─────────────────────────────────── */

function LeaveQueue({ onOpenLeave }: { onOpenLeave: (id: number) => void }) {
  const { user } = useAuth();
  const [status, setStatus] = useState<QueueFilter>("pending");
  const [search, setSearch] = useState("");
  // Leave overlapping these days; either may be left blank
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const q = useDebouncedValue(search.trim());
  const datesProblem =
    isYmd(from) && isYmd(to) && to < from
      ? "The last day cannot be before the first."
      : null;
  const filters = {
    status: status === "all" ? undefined : status,
    q: q || undefined,
    from: !datesProblem && isYmd(from) ? from : undefined,
    to: !datesProblem && isYmd(to) ? to : undefined,
  };
  const queue = useInfiniteQuery({
    queryKey: staffAttendanceKeys.leaveQueue(user.institution_id, filters),
    queryFn: ({ pageParam }) =>
      api.getLeaveQueue({ ...filters, cursor: pageParam, limit: PAGE_SIZE }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const items = useMemo(
    () => queue.data?.pages.flatMap((p) => p.items) ?? [],
    [queue.data],
  );
  const soleManager = queue.data?.pages[0]?.sole_manager ?? false;

  return (
    <section aria-label="Staff requests" className="space-y-3">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <Segmented
          label="Request status"
          value={status}
          onChange={setStatus}
          options={QUEUE_FILTERS}
        />
        <SearchField
          value={search}
          onChange={setSearch}
          label="Search by name or employee ID"
          busy={queue.isFetching}
          className="w-full sm:w-64"
        />
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1">
          <Label htmlFor="leave-queue-from" className="text-xs">
            Leave from
          </Label>
          <Input
            id="leave-queue-from"
            type="date"
            className="w-40"
            value={from}
            max={to || undefined}
            onChange={(e) => setFrom(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="leave-queue-to" className="text-xs">
            Leave to
          </Label>
          <Input
            id="leave-queue-to"
            type="date"
            className="w-40"
            value={to}
            min={from || undefined}
            onChange={(e) => setTo(e.target.value)}
          />
        </div>
        {(from || to) && (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              setFrom("");
              setTo("");
            }}
          >
            Any dates
          </Button>
        )}
      </div>
      {datesProblem && (
        <p role="alert" className="text-sm text-destructive">
          {datesProblem}
        </p>
      )}
      {soleManager && (
        <p className="text-xs text-muted-foreground">
          You are the only leave manager here, so you decide your own requests
          too; each decision is recorded in the audit trail.
        </p>
      )}
      {queue.isError && !queue.data ? (
        <LoadError
          title="Leave requests could not be loaded"
          error={queue.error}
          onRetry={() => void queue.refetch()}
        />
      ) : !queue.data ? (
        <Skeleton className="h-40 w-full rounded-2xl" />
      ) : items.length === 0 ? (
        <EmptyNote>
          {status === "pending"
            ? "No leave is waiting for a decision."
            : "No requests match."}
        </EmptyNote>
      ) : (
        <ul className="divide-y rounded-2xl border">
          {items.map((item) => (
            <LeaveRow
              key={item.id}
              item={item}
              onOpen={onOpenLeave}
              showStaff
            />
          ))}
        </ul>
      )}
      {queue.hasNextPage && (
        <LoadMore
          busy={queue.isFetchingNextPage}
          onClick={() => void queue.fetchNextPage()}
        />
      )}
    </section>
  );
}

function LoadMore({ busy, onClick }: { busy: boolean; onClick: () => void }) {
  return (
    <div className="flex justify-center">
      <Button variant="outline" onClick={onClick} disabled={busy}>
        {busy && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
        Load more
      </Button>
    </div>
  );
}

function LeaveRow({
  item,
  onOpen,
  showStaff,
}: {
  item: LeaveItem;
  onOpen: (id: number) => void;
  showStaff?: boolean;
}) {
  return (
    <li
      className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
      data-testid={`leave-${item.id}`}
    >
      <button
        type="button"
        className="min-w-0 text-left"
        onClick={() => onOpen(item.id)}
      >
        <p className="font-medium">
          {showStaff ? `${item.staff_name} · ` : ""}
          {item.leave_type_name}
        </p>
        <p className="text-sm text-muted-foreground">
          {leaveSpan(item)} · {formatDays(item.days_count)}
        </p>
        {item.reason && (
          <p className="line-clamp-1 text-xs text-muted-foreground">
            {item.reason}
          </p>
        )}
      </button>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        <LeaveStatusBadge status={item.status} />
        <LeaveActions item={item} compact />
      </div>
    </li>
  );
}

/**
 * The decisions a request offers the account, as the API said: approve or
 * reject (can_decide), cancel (can_cancel).
 */
function LeaveActions({
  item,
  compact,
  onDone,
}: {
  item: LeaveItem;
  compact?: boolean;
  onDone?: () => void;
}) {
  const invalidate = useInvalidate();
  const [deciding, setDeciding] = useState<"approve" | "reject" | null>(null);
  const [cancelling, setCancelling] = useState(false);
  const [note, setNote] = useState("");

  const decide = useMutation({
    mutationFn: (approve: boolean) =>
      approve
        ? api.approveLeave(item.id, note.trim())
        : api.rejectLeave(item.id, note.trim()),
    onSuccess: (res) => {
      toast.success(
        res.status === "approved"
          ? `Approved ${res.staff_name}'s leave.`
          : `Rejected ${res.staff_name}'s leave.`,
      );
      setDeciding(null);
      setNote("");
      invalidate();
      onDone?.();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });
  const cancel = useMutation({
    mutationFn: () => api.cancelLeave(item.id),
    onSuccess: () => {
      toast.success("Leave cancelled.");
      setCancelling(false);
      invalidate();
      onDone?.();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  if (!item.can_decide && !item.can_cancel) return null;
  const size = compact ? "sm" : "default";
  return (
    <>
      {item.can_decide && (
        <>
          <Button
            size={size}
            className="gap-1"
            onClick={() => setDeciding("approve")}
          >
            <Check className="h-4 w-4" /> Approve
          </Button>
          <Button
            size={size}
            variant="outline"
            className="gap-1"
            onClick={() => setDeciding("reject")}
          >
            <X className="h-4 w-4" /> Reject
          </Button>
        </>
      )}
      {item.can_cancel && (
        <Button size={size} variant="ghost" onClick={() => setCancelling(true)}>
          Cancel leave
        </Button>
      )}

      <Dialog
        open={deciding !== null}
        onOpenChange={(open) => !open && setDeciding(null)}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>
              {deciding === "approve" ? "Approve" : "Reject"} {item.staff_name}
              's leave
            </DialogTitle>
            <DialogDescription>
              {item.leave_type_name} · {leaveSpan(item)} ·{" "}
              {formatDays(item.days_count)}.{" "}
              {deciding === "approve"
                ? "The register is marked on leave for these days, and they are told."
                : "They are told, with your note."}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <Label htmlFor={`note-${item.id}`}>Note (optional)</Label>
            <Textarea
              id={`note-${item.id}`}
              rows={2}
              maxLength={MAX_REMARKS_LENGTH}
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeciding(null)}>
              Back
            </Button>
            <Button
              variant={deciding === "reject" ? "destructive" : "default"}
              disabled={decide.isPending}
              onClick={() => decide.mutate(deciding === "approve")}
            >
              {decide.isPending && (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              )}
              {deciding === "approve" ? "Approve leave" : "Reject leave"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog open={cancelling} onOpenChange={setCancelling}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Cancel this leave?</AlertDialogTitle>
            <AlertDialogDescription>
              {item.leave_type_name} · {leaveSpan(item)}.{" "}
              {item.status === "approved"
                ? "Days it marked on leave are cleared, and cover arranged from today on is withdrawn."
                : "The request is withdrawn."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep it</AlertDialogCancel>
            <AlertDialogAction
              disabled={cancel.isPending}
              onClick={(e) => {
                e.preventDefault();
                cancel.mutate();
              }}
            >
              Cancel leave
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}

/**
 * One leave request, opened from a list or a deep link
 * (/staff-attendance?leave=<id>). The API holds it to the account's reach:
 * a request it may not see is "not found", said so here.
 */
export function LeaveDetailDialog({
  leaveId,
  onClose,
}: {
  leaveId: number | null;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const leave = useQuery({
    queryKey: staffAttendanceKeys.leave(user.institution_id, leaveId ?? 0),
    queryFn: () => api.getLeave(leaveId!),
    enabled: leaveId !== null,
    retry: false,
  });
  const item = leave.data;

  return (
    <Dialog open={leaveId !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Leave request</DialogTitle>
          <DialogDescription>
            {item
              ? `${item.staff_name} · ${item.leave_type_name}`
              : "Loading the request…"}
          </DialogDescription>
        </DialogHeader>
        {leave.isError ? (
          <p role="alert" className="text-sm text-muted-foreground">
            {apiErrorStatus(leave.error) === 404
              ? "This leave request does not exist or is not yours to see."
              : apiErrorMessage(leave.error)}
          </p>
        ) : !item ? (
          <Skeleton className="h-32 w-full" />
        ) : (
          <div className="space-y-4" data-testid="leave-detail">
            <dl className="grid grid-cols-[8rem_1fr] gap-x-3 gap-y-2 text-sm">
              <dt className="text-muted-foreground">Status</dt>
              <dd>
                <LeaveStatusBadge status={item.status} />
              </dd>
              <dt className="text-muted-foreground">When</dt>
              <dd>{leaveSpan(item)}</dd>
              <dt className="text-muted-foreground">Working days</dt>
              <dd>
                {formatDays(item.days_count)}
                {!item.is_paid && " · unpaid"}
              </dd>
              <dt className="text-muted-foreground">Staff</dt>
              <dd>
                {item.staff_name}
                {item.department_name && ` · ${item.department_name}`}
              </dd>
              {item.reason && (
                <>
                  <dt className="text-muted-foreground">Reason</dt>
                  <dd className="whitespace-pre-wrap break-words">
                    {item.reason}
                  </dd>
                </>
              )}
              {item.reviewer_name && (
                <>
                  <dt className="text-muted-foreground">Decided by</dt>
                  <dd>
                    {item.reviewer_name}
                    {item.review_note && (
                      <span className="block text-muted-foreground">
                        {item.review_note}
                      </span>
                    )}
                  </dd>
                </>
              )}
            </dl>
            <div className="flex flex-wrap justify-end gap-2">
              <LeaveActions item={item} onDone={onClose} />
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

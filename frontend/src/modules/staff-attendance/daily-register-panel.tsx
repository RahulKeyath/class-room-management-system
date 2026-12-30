import { useMemo, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import {
  CheckCheck,
  ChevronLeft,
  ChevronRight,
  Loader2,
  Lock,
  Save,
  Undo2,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  STAFF_ATTENDANCE_STATUSES,
  api,
  apiErrorMessage,
  type StaffAttendanceStatus,
  type StaffRegisterEntry,
  type StaffRegisterRow,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import { SearchField } from "@/modules/announcements/components/search-field";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  MARKABLE_STATUSES,
  MAX_REMARKS_LENGTH,
  STAFF_ATTENDANCE_KEY,
  STATUS_LABELS,
  addDays,
  formatInstant,
  formatYmd,
  markable,
  registerEntries,
  staffAttendanceKeys,
  type RegisterDraft,
} from "./lib";
import { EmptyNote, LoadError, StatusBadge } from "./parts";

const PAGE_SIZE = 50;
/** The most entries the API takes in one save. */
const BATCH = 200;
const ALL = "all";

type StatusFilter = StaffAttendanceStatus | "unmarked" | typeof ALL;

interface Drafted {
  row: StaffRegisterRow;
  draft: RegisterDraft;
}

/**
 * One day's staff register (view, mark or manage). Every active staff
 * member is listed, marked or not: an unmarked day is shown, never stored.
 * Markers set a status and a remark per row and save the changes together;
 * a day written by approved leave is locked unless the account manages
 * leave. Nothing is written before Save.
 */
export function DailyRegisterPanel({
  date,
  today,
  onDateChange,
}: {
  date: string;
  /** The institution's today, as the API said */
  today: string;
  onDateChange: (date: string) => void;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [department, setDepartment] = useState<string>(ALL);
  const [status, setStatus] = useState<StatusFilter>(ALL);
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim());
  // Each change with the row it was made on, so a change survives a filter
  // that hides its row and is still saved
  const [drafts, setDrafts] = useState<Map<number, Drafted>>(() => new Map());

  const filters = {
    date,
    department_id: department === ALL ? undefined : Number(department),
    status: status === ALL ? undefined : status,
    q: q || undefined,
  };
  const register = useInfiniteQuery({
    queryKey: staffAttendanceKeys.register(user.institution_id, filters),
    queryFn: ({ pageParam }) =>
      api.getStaffRegister({ ...filters, cursor: pageParam, limit: PAGE_SIZE }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const first = register.data?.pages[0];
  const rows = useMemo(
    () => register.data?.pages.flatMap((p) => p.items) ?? [],
    [register.data],
  );
  const canMark = first?.can_mark ?? false;
  const canOverride = first?.can_override ?? false;
  const pending = useMemo(
    () =>
      registerEntries(
        [...drafts.values()].map((d) => d.row),
        new Map([...drafts].map(([id, d]) => [id, d.draft])),
        canOverride,
      ),
    [drafts, canOverride],
  );

  const save = useMutation({
    mutationFn: async (entries: StaffRegisterEntry[]) => {
      let saved = 0;
      const done: number[] = [];
      for (let i = 0; i < entries.length; i += BATCH) {
        const batch = entries.slice(i, i + BATCH);
        try {
          const res = await api.saveStaffRegister(date, batch);
          saved += res.saved;
        } catch (err) {
          if (done.length === 0) throw err;
          // The batches before this one are saved: they leave the changes,
          // which keep only what is still to save, and the register reloads
          setDrafts((prev) => {
            const next = new Map(prev);
            for (const id of done) next.delete(id);
            return next;
          });
          void queryClient.invalidateQueries({
            queryKey: STAFF_ATTENDANCE_KEY,
          });
          throw new Error(
            `Saved ${saved} ${saved === 1 ? "entry" : "entries"} for ${formatYmd(date)}, but the rest were not saved: ${apiErrorMessage(err)}`,
          );
        }
        done.push(...batch.map((e) => e.staff_id));
      }
      return saved;
    },
    onSuccess: (saved) => {
      toast.success(
        `Saved ${saved} ${saved === 1 ? "entry" : "entries"} for ${formatYmd(date)}.`,
      );
      setDrafts(new Map());
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  const editable = (row: StaffRegisterRow) =>
    canMark && markable(row) && (!row.locked || canOverride);
  const draftOf = (row: StaffRegisterRow): RegisterDraft | undefined =>
    drafts.get(row.staff_id)?.draft;
  const setDraft = (row: StaffRegisterRow, patch: Partial<RegisterDraft>) =>
    setDrafts((prev) => {
      const next = new Map(prev);
      const current = prev.get(row.staff_id)?.draft ?? {
        status: (row.attendance_status || "present") as StaffAttendanceStatus,
        remarks: row.remarks,
      };
      next.set(row.staff_id, { row, draft: { ...current, ...patch } });
      return next;
    });
  const markUnmarkedPresent = () => {
    const fresh = rows.filter(
      (row) =>
        !row.attendance_status && editable(row) && !drafts.has(row.staff_id),
    );
    setDrafts((prev) => {
      const next = new Map(prev);
      for (const row of fresh)
        if (!next.has(row.staff_id))
          next.set(row.staff_id, {
            row,
            draft: { status: "present", remarks: "" },
          });
      return next;
    });
    // Only the loaded staff are marked: say so while there are more
    if (register.hasNextPage)
      toast.info(
        `Marked ${fresh.length} loaded ${fresh.length === 1 ? "member" : "members"} of staff present. More staff are not loaded yet: choose Load more staff to mark them too.`,
      );
  };

  const counts = first?.counts;
  const go = (n: number) => onDateChange(addDays(date, n));

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="icon"
            aria-label="Previous day"
            onClick={() => go(-1)}
          >
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <Input
            type="date"
            aria-label="Register date"
            className="h-9 w-40"
            value={date}
            max={today}
            onChange={(e) => e.target.value && onDateChange(e.target.value)}
          />
          <Button
            variant="outline"
            size="icon"
            aria-label="Next day"
            disabled={date >= today}
            onClick={() => go(1)}
          >
            <ChevronRight className="h-4 w-4" />
          </Button>
          {date !== today && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => onDateChange(today)}
            >
              Today
            </Button>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <SearchField
            value={search}
            onChange={setSearch}
            label="Search staff"
            busy={register.isFetching}
            className="w-full sm:w-56"
          />
          <Select value={department} onValueChange={setDepartment}>
            <SelectTrigger aria-label="Department" className="h-9 w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All departments</SelectItem>
              {(first?.departments ?? []).map((d) => (
                <SelectItem key={d.id} value={String(d.id)}>
                  {d.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={status}
            onValueChange={(v) => setStatus(v as StatusFilter)}
          >
            <SelectTrigger aria-label="Status" className="h-9 w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Every status</SelectItem>
              <SelectItem value="unmarked">Unmarked</SelectItem>
              {STAFF_ATTENDANCE_STATUSES.map((s) => (
                <SelectItem key={s} value={s}>
                  {STATUS_LABELS[s]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      {counts && (
        <p
          className="text-sm text-muted-foreground"
          data-testid="register-counts"
        >
          {formatYmd(date)} · {counts.total} staff · {counts.present} present ·{" "}
          {counts.late} late · {counts.absent} absent · {counts.on_leave} on
          leave · {counts.unmarked} unmarked
          {first && !first.is_work_day && " · not a working day"}
        </p>
      )}

      {canMark && (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            className="gap-1.5"
            onClick={markUnmarkedPresent}
            disabled={rows.length === 0}
          >
            <CheckCheck className="h-4 w-4" /> Mark unmarked present
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="gap-1.5"
            onClick={() => setDrafts(new Map())}
            disabled={drafts.size === 0 || save.isPending}
          >
            <Undo2 className="h-4 w-4" /> Discard
          </Button>
          <Button
            size="sm"
            className="ml-auto gap-1.5"
            disabled={pending.length === 0 || save.isPending}
            onClick={() => save.mutate(pending)}
          >
            {save.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            Save {pending.length > 0 ? `(${pending.length})` : ""}
          </Button>
        </div>
      )}

      {register.isError && !register.data ? (
        <LoadError
          title="The register could not be loaded"
          error={register.error}
          onRetry={() => void register.refetch()}
        />
      ) : !register.data ? (
        <Skeleton className="h-64 w-full rounded-2xl" />
      ) : rows.length === 0 ? (
        <EmptyNote>No staff match these filters.</EmptyNote>
      ) : (
        <div className="overflow-x-auto rounded-2xl border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Staff</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>In</TableHead>
                <TableHead>Out</TableHead>
                <TableHead>Remarks</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => {
                const draft = draftOf(row);
                const can = editable(row);
                return (
                  <TableRow
                    key={row.staff_id}
                    data-testid={`register-row-${row.staff_id}`}
                  >
                    <TableCell>
                      <p className="font-medium">{row.full_name}</p>
                      <p className="text-xs text-muted-foreground">
                        {[row.employee_id, row.designation, row.department_name]
                          .filter(Boolean)
                          .join(" · ")}
                      </p>
                    </TableCell>
                    <TableCell>
                      {can ? (
                        <Select
                          value={draft?.status ?? (row.attendance_status || "")}
                          onValueChange={(v) =>
                            setDraft(row, {
                              status: v as StaffAttendanceStatus,
                            })
                          }
                        >
                          <SelectTrigger
                            aria-label={`Status for ${row.full_name}`}
                            className="h-8 w-32"
                          >
                            <SelectValue placeholder="Unmarked" />
                          </SelectTrigger>
                          <SelectContent>
                            {MARKABLE_STATUSES.map((s) => (
                              <SelectItem key={s} value={s}>
                                {STATUS_LABELS[s]}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      ) : (
                        <StatusBadge status={row.attendance_status} />
                      )}
                      {row.locked && (
                        <span className="mt-1 flex items-center gap-1 text-[11px] text-muted-foreground">
                          <Lock className="h-3 w-3" aria-hidden /> Approved
                          leave
                        </span>
                      )}
                    </TableCell>
                    <TableCell>{formatInstant(row.check_in_at)}</TableCell>
                    <TableCell>{formatInstant(row.check_out_at)}</TableCell>
                    <TableCell>
                      {can ? (
                        <Input
                          aria-label={`Remarks for ${row.full_name}`}
                          className="h-8 min-w-40"
                          maxLength={MAX_REMARKS_LENGTH}
                          value={draft?.remarks ?? row.remarks}
                          onChange={(e) =>
                            setDraft(row, { remarks: e.target.value })
                          }
                        />
                      ) : (
                        <span className="text-sm text-muted-foreground">
                          {row.remarks || "—"}
                        </span>
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      {register.hasNextPage && (
        <div className="flex justify-center">
          <Button
            variant="outline"
            onClick={() => void register.fetchNextPage()}
            disabled={register.isFetchingNextPage}
          >
            {register.isFetchingNextPage && (
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
            )}
            Load more staff
          </Button>
        </div>
      )}
    </div>
  );
}

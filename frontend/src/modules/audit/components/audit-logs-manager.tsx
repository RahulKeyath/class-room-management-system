import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  Activity,
  AlertCircle,
  Ban,
  Download,
  KeyRound,
  Loader2,
  RefreshCw,
  Search,
  ShieldAlert,
  UserX,
  X,
  type LucideIcon,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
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
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  AUDIT_CATEGORIES,
  AUDIT_OUTCOMES,
  AUDIT_SEVERITIES,
  api,
  apiErrorMessage,
  type AuditCategory,
  type AuditLogItem,
  type AuditOutcome,
  type AuditSeverity,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { roleLabel } from "@/lib/role-label";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  CATEGORY_LABELS,
  EMPTY_FILTERS,
  OUTCOME_CLASSES,
  OUTCOME_LABELS,
  SEVERITY_CLASSES,
  SEVERITY_LABELS,
  WINDOW_PRESETS,
  hasFilters,
  isCustomRangeInvalid,
  localTime,
  relativeTime,
  resourceLabel,
  saveFile,
  toParams,
  type AuditFilters,
  type WindowPreset,
} from "../lib";
import { AuditEventSheet } from "./audit-event-sheet";

const PAGE_SIZE = 50;
// Radix Select reserves the empty string, so "all" needs its own value
const ALL = "all";

/** Where the next (older) page starts, and the window the first was read over. */
interface PageParam {
  cursor: string;
  from: string;
  to: string;
}

function MetricCard({
  label,
  value,
  hint,
  icon: Icon,
  tone = "primary",
}: {
  label: string;
  value: number | undefined;
  hint: string;
  icon: LucideIcon;
  tone?: "primary" | "warning" | "danger";
}) {
  const toneClass = {
    primary: "bg-primary/10 text-primary",
    warning: "bg-amber-500/10 text-amber-700 dark:text-amber-300",
    danger: "bg-rose-500/10 text-rose-700 dark:text-rose-300",
  }[tone];
  return (
    <div className="p-4 rounded-2xl bg-card border border-border/80 shadow-xs">
      <div className="flex items-start justify-between gap-2 mb-2">
        <span className="text-xs font-semibold text-muted-foreground uppercase tracking-wider leading-tight min-w-0 break-words">
          {label}
        </span>
        <div
          className={`h-8 w-8 rounded-xl flex items-center justify-center shrink-0 ${toneClass}`}
        >
          <Icon className="h-4 w-4" />
        </div>
      </div>
      <div
        className="text-2xl font-bold text-foreground tabular-nums"
        data-testid={`metric-${label}`}
      >
        {value === undefined ? "—" : value.toLocaleString()}
      </div>
      <p className="text-[11px] text-muted-foreground mt-1">{hint}</p>
    </div>
  );
}

function ActorCell({ event }: { event: AuditLogItem }) {
  const name =
    event.actor_name ||
    event.actor_identifier ||
    (event.actor_user_id === null
      ? "Anonymous"
      : `Account #${event.actor_user_id}`);
  return (
    <div className="min-w-0">
      <p className="text-sm text-foreground truncate">{name}</p>
      {event.actor_role_slug && (
        <p className="text-[11px] text-muted-foreground truncate">
          {roleLabel(event.actor_role_slug)}
        </p>
      )}
    </div>
  );
}

function ActiveChip({
  label,
  onClear,
}: {
  label: string;
  onClear: () => void;
}) {
  return (
    <Badge variant="secondary" className="gap-1 pr-1 font-normal">
      {label}
      <button
        type="button"
        className="rounded-sm p-0.5 hover:bg-muted-foreground/20"
        aria-label={`Remove filter ${label}`}
        onClick={onClear}
      >
        <X className="h-3 w-3" />
      </button>
    </Badge>
  );
}

/**
 * The institution's audit trail: headline figures, a filterable stream of
 * events newest first, read a page at a time from a cursor, an inspector for
 * any one of them, and a CSV export of what the filters select.
 */
export function AuditLogsManager() {
  const { user } = useAuth();
  const [filters, setFilters] = useState<AuditFilters>(EMPTY_FILTERS);
  const [selected, setSelected] = useState<AuditLogItem | null>(null);
  const [sheetOpen, setSheetOpen] = useState(false);
  const [exporting, setExporting] = useState(false);

  const q = useDebouncedValue(filters.q.trim());
  const resourceType = useDebouncedValue(filters.resourceType.trim());
  const resourceId = useDebouncedValue(filters.resourceId.trim());
  const effective: AuditFilters = { ...filters, q, resourceType, resourceId };
  // An inverted custom range is never sent: the API would refuse it
  const rangeInvalid = isCustomRangeInvalid(effective);

  const update = (patch: Partial<AuditFilters>) =>
    setFilters((f) => ({ ...f, ...patch }));

  const stats = useQuery({
    queryKey: ["audit", "stats", user.institution_id],
    queryFn: () => api.getAuditStats(7),
  });
  const logs = useInfiniteQuery({
    queryKey: ["audit", "logs", user.institution_id, effective],
    queryFn: ({ pageParam }) =>
      api.getAuditLogs({
        ...toParams(effective),
        // Older pages keep the first page's window, so none shifts under it
        ...(pageParam ?? {}),
        limit: PAGE_SIZE,
      }),
    enabled: !rangeInvalid,
    initialPageParam: null as PageParam | null,
    getNextPageParam: (last): PageParam | null | undefined =>
      last.has_more && last.next_cursor
        ? {
            cursor: last.next_cursor,
            from: last.window.from,
            to: last.window.to,
          }
        : undefined,
  });

  const events = logs.data?.pages.flatMap((p) => p.items) ?? [];
  const s = stats.data;

  const openEvent = (event: AuditLogItem) => {
    setSelected(event);
    setSheetOpen(true);
  };
  const narrowTo = (patch: Partial<AuditFilters>) => {
    update(patch);
    setSheetOpen(false);
  };

  const exportCsv = async () => {
    setExporting(true);
    try {
      const file = await api.exportAuditLogsCsv(toParams(effective));
      saveFile(file.blob, file.filename);
      if (file.truncated) {
        toast.warning(
          `Exported the newest ${file.count.toLocaleString()} events`,
          {
            description:
              "More events match: narrow the dates or filters to export the rest.",
          },
        );
      } else {
        toast.success(`Exported ${file.count.toLocaleString()} events`);
      }
    } catch (err) {
      toast.error("Export failed", { description: apiErrorMessage(err) });
    } finally {
      setExporting(false);
    }
  };

  return (
    <TooltipProvider delayDuration={200}>
      <div className="space-y-6">
        {/* ── Header ───────────────────────────────────────────── */}
        <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-2xl font-bold tracking-tight text-foreground">
              Audit & Activity Logs
            </h1>
            <p className="text-sm text-muted-foreground">
              Sign-ins, refused requests and every change to your institution's
              records, with who made them.
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                void stats.refetch();
                void logs.refetch();
              }}
              disabled={logs.isFetching}
            >
              <RefreshCw
                className={`h-4 w-4 ${logs.isFetching ? "animate-spin" : ""}`}
              />
              Refresh
            </Button>
            <Button
              size="sm"
              onClick={exportCsv}
              disabled={exporting || rangeInvalid}
            >
              {exporting ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Download className="h-4 w-4" />
              )}
              Export CSV
            </Button>
          </div>
        </div>

        {/* ── Headline figures ─────────────────────────────────── */}
        <div className="grid gap-3 grid-cols-2 lg:grid-cols-3 xl:grid-cols-5">
          {stats.isLoading ? (
            [0, 1, 2, 3, 4].map((i) => (
              <Skeleton key={i} className="h-28 rounded-2xl" />
            ))
          ) : (
            <>
              <MetricCard
                label="Events (7 days)"
                value={s?.total_events}
                hint={
                  s && s.critical_events_7d > 0
                    ? `${s.critical_events_7d} critical`
                    : "No critical events"
                }
                icon={Activity}
              />
              <MetricCard
                label="Events (24 hours)"
                value={s?.last_24h}
                hint="Everything recorded today"
                icon={Activity}
              />
              <MetricCard
                label="Failed sign-ins (24h)"
                value={s?.failed_logins_24h}
                hint="Wrong passwords and unknown accounts"
                icon={UserX}
                tone={s && s.failed_logins_24h > 0 ? "warning" : "primary"}
              />
              <MetricCard
                label="Access denials (24h)"
                value={s?.denied_requests_24h}
                hint="Requests refused for lack of a permission"
                icon={Ban}
                tone={s && s.denied_requests_24h > 0 ? "warning" : "primary"}
              />
              <MetricCard
                label="Role & privilege edits (7d)"
                value={s?.access_changes_7d}
                hint="Roles and departments changed"
                icon={KeyRound}
                tone={s && s.critical_events_7d > 0 ? "danger" : "primary"}
              />
            </>
          )}
        </div>

        {/* ── Event stream ─────────────────────────────────────── */}
        <div className="rounded-2xl bg-card border border-border/80 shadow-xs">
          <div className="p-3 sm:p-4 border-b border-border/70 space-y-2">
            <div className="flex flex-col lg:flex-row gap-2">
              <div className="relative flex-1 min-w-0">
                <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                <Input
                  placeholder="Search summaries, actions, people or request IDs…"
                  aria-label="Search events"
                  value={filters.q}
                  maxLength={200}
                  onChange={(e) => update({ q: e.target.value })}
                  className="pl-8 h-9"
                />
              </div>
              <Select
                value={filters.window}
                onValueChange={(v) => update({ window: v as WindowPreset })}
              >
                <SelectTrigger className="h-9 lg:w-44" aria-label="Time window">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {WINDOW_PRESETS.map((p) => (
                    <SelectItem key={p.value} value={p.value}>
                      {p.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-2">
              <Select
                value={filters.category ?? ALL}
                onValueChange={(v) =>
                  update({
                    category: v === ALL ? undefined : (v as AuditCategory),
                  })
                }
              >
                <SelectTrigger className="h-9" aria-label="Category">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All categories</SelectItem>
                  {AUDIT_CATEGORIES.map((c) => (
                    <SelectItem key={c} value={c}>
                      {CATEGORY_LABELS[c]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={filters.outcome ?? ALL}
                onValueChange={(v) =>
                  update({
                    outcome: v === ALL ? undefined : (v as AuditOutcome),
                  })
                }
              >
                <SelectTrigger className="h-9" aria-label="Outcome">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All outcomes</SelectItem>
                  {AUDIT_OUTCOMES.map((o) => (
                    <SelectItem key={o} value={o}>
                      {OUTCOME_LABELS[o]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={filters.severity ?? ALL}
                onValueChange={(v) =>
                  update({
                    severity: v === ALL ? undefined : (v as AuditSeverity),
                  })
                }
              >
                <SelectTrigger className="h-9" aria-label="Severity">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All severities</SelectItem>
                  {AUDIT_SEVERITIES.map((sev) => (
                    <SelectItem key={sev} value={sev}>
                      {SEVERITY_LABELS[sev]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Input
                placeholder="Target type (e.g. role)"
                aria-label="Target type"
                value={filters.resourceType}
                maxLength={50}
                onChange={(e) => update({ resourceType: e.target.value })}
                className="h-9"
              />
              <Input
                placeholder="Target ID"
                aria-label="Target ID"
                value={filters.resourceId}
                maxLength={64}
                onChange={(e) => update({ resourceId: e.target.value })}
                className="h-9"
              />
              <Button
                variant="ghost"
                size="sm"
                className="h-9 justify-start"
                disabled={!hasFilters(filters)}
                onClick={() => setFilters(EMPTY_FILTERS)}
              >
                <X className="h-4 w-4" />
                Reset filters
              </Button>
            </div>
            {filters.window === "custom" && (
              <div className="flex flex-col sm:flex-row sm:items-center gap-2">
                <label className="flex items-center gap-2 text-xs text-muted-foreground">
                  From
                  <Input
                    type="date"
                    aria-label="From"
                    value={filters.from}
                    max={filters.to || undefined}
                    onChange={(e) => update({ from: e.target.value })}
                    className="h-9 w-auto min-w-0"
                  />
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-foreground">
                  To
                  <Input
                    type="date"
                    aria-label="To"
                    value={filters.to}
                    min={filters.from || undefined}
                    onChange={(e) => update({ to: e.target.value })}
                    className="h-9 w-auto min-w-0"
                  />
                </label>
                <p className="text-xs text-muted-foreground">
                  {rangeInvalid ? (
                    <span role="alert" className="text-destructive">
                      End date must be on or after start date.
                    </span>
                  ) : (
                    "Whole days, in your time zone."
                  )}
                </p>
              </div>
            )}
            {(filters.actor || filters.requestId) && (
              <div className="flex flex-wrap gap-1.5">
                {filters.actor && (
                  <ActiveChip
                    label={`Actor: ${filters.actor.label}`}
                    onClear={() => update({ actor: undefined })}
                  />
                )}
                {filters.requestId && (
                  <ActiveChip
                    label={`Request: ${filters.requestId}`}
                    onClear={() => update({ requestId: undefined })}
                  />
                )}
              </div>
            )}
          </div>

          {logs.isError ? (
            <div className="p-4">
              <Alert variant="destructive">
                <AlertCircle className="h-4 w-4" />
                <AlertTitle>Could not load the audit trail</AlertTitle>
                <AlertDescription className="space-y-2">
                  <p>{apiErrorMessage(logs.error)}</p>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => logs.refetch()}
                  >
                    Try again
                  </Button>
                </AlertDescription>
              </Alert>
            </div>
          ) : (
            <>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="pl-4 w-32">Time</TableHead>
                    <TableHead className="w-28">Outcome</TableHead>
                    <TableHead>Action</TableHead>
                    <TableHead className="hidden md:table-cell">
                      Actor
                    </TableHead>
                    <TableHead className="hidden lg:table-cell">
                      Target
                    </TableHead>
                    <TableHead className="hidden xl:table-cell pr-4">
                      Summary
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {logs.isLoading ? (
                    Array.from({ length: 6 }, (_, i) => (
                      <TableRow key={i}>
                        <TableCell colSpan={6} className="px-4">
                          <Skeleton className="h-9 w-full" />
                        </TableCell>
                      </TableRow>
                    ))
                  ) : events.length === 0 ? (
                    <TableRow>
                      <TableCell
                        colSpan={6}
                        className="py-12 text-center text-sm text-muted-foreground"
                      >
                        <ShieldAlert className="mx-auto mb-2 h-6 w-6 opacity-60" />
                        {rangeInvalid
                          ? "Choose an end date on or after the start date."
                          : "No events match these filters in this window."}
                      </TableCell>
                    </TableRow>
                  ) : (
                    events.map((event) => (
                      <TableRow
                        key={event.id}
                        tabIndex={0}
                        data-testid="audit-row"
                        className="cursor-pointer focus-visible:outline-none focus-visible:bg-muted/60"
                        onClick={() => openEvent(event)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            openEvent(event);
                          }
                        }}
                      >
                        <TableCell className="pl-4 whitespace-nowrap">
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <time
                                dateTime={event.created_at}
                                className="text-xs text-foreground"
                              >
                                {relativeTime(event.created_at)}
                              </time>
                            </TooltipTrigger>
                            <TooltipContent>
                              {localTime(event.created_at)}
                            </TooltipContent>
                          </Tooltip>
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-col items-start gap-1">
                            <Badge
                              variant="outline"
                              className={`text-[10px] px-1.5 py-0 ${OUTCOME_CLASSES[event.outcome]}`}
                            >
                              {OUTCOME_LABELS[event.outcome]}
                            </Badge>
                            {event.severity !== "info" && (
                              <Badge
                                variant="outline"
                                className={`text-[10px] px-1.5 py-0 ${SEVERITY_CLASSES[event.severity]}`}
                              >
                                {SEVERITY_LABELS[event.severity]}
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="max-w-[16rem]">
                          <p className="font-mono text-xs text-foreground truncate">
                            {event.action}
                          </p>
                          <p className="text-[11px] text-muted-foreground">
                            {CATEGORY_LABELS[event.category] ?? event.category}
                          </p>
                          <p className="xl:hidden text-xs text-muted-foreground truncate">
                            {event.summary}
                          </p>
                        </TableCell>
                        <TableCell className="hidden md:table-cell max-w-[12rem]">
                          <ActorCell event={event} />
                        </TableCell>
                        <TableCell className="hidden lg:table-cell max-w-[12rem]">
                          {event.resource_type || event.resource_label ? (
                            <div className="min-w-0">
                              <p className="text-[11px] text-muted-foreground">
                                {resourceLabel(event.resource_type)}
                              </p>
                              <p className="text-sm text-foreground truncate">
                                {event.resource_label ||
                                  `#${event.resource_id}`}
                              </p>
                            </div>
                          ) : (
                            <span className="text-xs text-muted-foreground">
                              —
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="hidden xl:table-cell pr-4 max-w-[24rem]">
                          <p className="text-sm text-foreground line-clamp-2">
                            {event.summary}
                          </p>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
              <div className="flex flex-col sm:flex-row items-center justify-between gap-2 border-t border-border/70 p-3 sm:px-4">
                <p className="text-xs text-muted-foreground" aria-live="polite">
                  {logs.isLoading
                    ? "Loading events…"
                    : `${events.length.toLocaleString()} ${events.length === 1 ? "event" : "events"} loaded${logs.hasNextPage ? " · older events available" : ""}`}
                </p>
                {logs.hasNextPage && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => logs.fetchNextPage()}
                    disabled={logs.isFetchingNextPage}
                  >
                    {logs.isFetchingNextPage && (
                      <Loader2 className="h-4 w-4 animate-spin" />
                    )}
                    Load older events
                  </Button>
                )}
              </div>
            </>
          )}
        </div>

        <AuditEventSheet
          event={selected}
          open={sheetOpen}
          onOpenChange={setSheetOpen}
          onFilterActor={(e) =>
            narrowTo({
              actor: {
                id: e.actor_user_id as number,
                label:
                  e.actor_name ||
                  e.actor_identifier ||
                  `#${e.actor_user_id as number}`,
              },
            })
          }
          onFilterResource={(e) =>
            narrowTo({
              resourceType: e.resource_type,
              resourceId: e.resource_id,
            })
          }
          onFilterRequest={(e) => narrowTo({ requestId: e.request_id })}
        />
      </div>
    </TooltipProvider>
  );
}

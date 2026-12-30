import { useEffect, useState, type ReactNode } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import {
  CalendarCheck,
  CalendarClock,
  ClipboardCheck,
  Download,
  Loader2,
  Plane,
  Settings2,
  UserCheck,
  UserRound,
  UserX,
  Users,
} from "lucide-react";
import { toast } from "sonner";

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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  api,
  apiErrorMessage,
  type StaffAttendanceExportParams,
  type StaffAttendanceSummary,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { saveFile } from "@/modules/audit/lib";
import { DailyRegisterPanel } from "./daily-register-panel";
import {
  LeaveDetailDialog,
  LeaveManagementPanel,
} from "./leave-management-panel";
import {
  TAB_LABELS,
  addDays,
  formatYmd,
  isYmd,
  localYmdNow,
  monthOf,
  staffAttendanceKeys,
  tabsFor,
  type StaffAttendanceTab,
} from "./lib";
import { Figure, StatusBadge } from "./parts";
import { PolicySettingsPanel } from "./policy-settings-panel";
import { SelfAttendancePanel } from "./self-attendance-panel";
import { SubstituteCoveragePanel } from "./substitute-coverage-panel";

const TAB_ICONS = {
  self: UserRound,
  register: ClipboardCheck,
  leaves: Plane,
  coverages: Users,
  settings: Settings2,
} as const;

/**
 * The staff attendance page (/staff-attendance): the daily staff register,
 * leave and its approval, substitute cover for absent teachers, and each
 * member of staff's own attendance.
 *
 * - staff_attendance.self: one's own day (check-in where allowed), month,
 *   leave and cover duties.
 * - .view: the register, leave requests and cover, read only; .mark marks
 *   the register and assigns cover; .manage decides leave, overrides
 *   leave-written days and sets the policy and leave types.
 * - .export: CSV reports.
 *
 * What each part offers follows the account's permissions, never its role;
 * the API enforces the same, and says per request what may be decided.
 */
export function StaffAttendanceCenter({
  tab: tabParam,
  onTabChange,
  date: dateParam,
  onDateChange,
  openLeaveId,
  onLinkHandled,
}: {
  /** The tab asked for (?tab=), if any */
  tab?: StaffAttendanceTab;
  onTabChange: (tab: StaffAttendanceTab) => void;
  /** The register's and cover's day (?date=), if any; else today */
  date?: string;
  onDateChange: (date: string) => void;
  /** A leave request to open on arrival (?leave=) */
  openLeaveId?: number;
  /** The linked request was opened: its key may be cleared */
  onLinkHandled: () => void;
}) {
  const { user, permissions } = useAuth();
  const tabs = tabsFor(permissions);
  const canSelf = hasCapability(permissions, "staffAttendanceSelf");
  const canBrowse = hasCapability(permissions, "viewStaffAttendance");
  const canMark = hasCapability(permissions, "markStaffAttendance");
  const canManage = hasCapability(permissions, "manageStaffAttendance");
  const canExport = hasCapability(permissions, "exportStaffAttendance");
  const tab = tabParam && tabs.includes(tabParam) ? tabParam : tabs[0];

  const [viewingLeave, setViewingLeave] = useState<number | null>(null);
  const [exporting, setExporting] = useState(false);

  // A deep link opens its request (the API holds it to the account's reach:
  // the dialog says so if not), then is cleared from the URL
  useEffect(() => {
    if (openLeaveId === undefined) return;
    setViewingLeave(openLeaveId);
    onLinkHandled();
  }, [openLeaveId, onLinkHandled]);

  const summary = useQuery({
    queryKey: staffAttendanceKeys.summary(user.institution_id),
    queryFn: () => api.getStaffAttendanceSummary(),
    staleTime: 30_000,
    retry: false,
  });
  const today = summary.data?.today;
  const date = dateParam ?? today;

  const title = canManage
    ? "Staff Attendance & Leave"
    : canMark
      ? "Staff Register & Cover"
      : canBrowse
        ? "Staff Register"
        : canSelf
          ? "My Attendance & Leave"
          : "Staff Attendance Reports";

  const dayPanel = (render: (date: string, today: string) => ReactNode) =>
    date && today ? (
      render(date, today)
    ) : summary.isError ? (
      <p className="text-sm text-muted-foreground">
        Today's date could not be loaded: {apiErrorMessage(summary.error)}
      </p>
    ) : (
      <Skeleton className="h-64 w-full rounded-2xl" />
    );

  return (
    <div className="mx-auto max-w-6xl space-y-6">
      <header className="flex flex-col gap-4 rounded-2xl border bg-gradient-to-br from-primary/[0.06] via-background to-teal-500/[0.05] p-5 sm:flex-row sm:items-end sm:justify-between sm:p-6">
        <div className="flex min-w-0 items-start gap-3">
          <span className="hidden h-11 w-11 shrink-0 items-center justify-center rounded-xl border border-teal-500/20 bg-teal-500/10 text-teal-700 sm:flex dark:text-teal-300">
            <UserCheck className="h-5 w-5" aria-hidden />
          </span>
          <div className="min-w-0">
            <h1 className="text-2xl font-bold tracking-tight text-foreground">
              {title}
            </h1>
            <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
              {canManage
                ? "Mark the daily staff register, decide leave, arrange cover for absent teachers, and set the attendance policy."
                : canMark
                  ? "Mark the daily staff register and arrange cover for absent teachers' classes."
                  : canBrowse
                    ? "Who is in, late, absent or on leave, and which classes are covered."
                    : canSelf
                      ? "Check in, see your month, apply for leave and see the classes you are to cover."
                      : "Download staff attendance reports."}
            </p>
          </div>
        </div>
        {canExport && (
          <Button
            variant="outline"
            className="shrink-0 gap-1.5"
            onClick={() => setExporting(true)}
          >
            <Download className="h-4 w-4" /> Export CSV
          </Button>
        )}
      </header>

      <SummaryStrip
        summary={summary.data}
        loading={summary.isPending}
        failed={summary.isError}
        browse={canBrowse}
        self={canSelf}
        onOpen={onTabChange}
      />

      {tabs.length === 0 ? (
        <p className="rounded-2xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
          Your access covers reports only: use Export CSV for the register and
          leave over a date range.
        </p>
      ) : (
        <Tabs
          value={tab}
          onValueChange={(v) => onTabChange(v as StaffAttendanceTab)}
          className="space-y-4"
        >
          <TabsList className="flex h-auto w-full flex-wrap justify-start sm:w-auto">
            {tabs.map((t) => {
              const Icon = TAB_ICONS[t];
              return (
                <TabsTrigger key={t} value={t} className="gap-1.5">
                  <Icon className="h-4 w-4" /> {TAB_LABELS[t]}
                </TabsTrigger>
              );
            })}
          </TabsList>
          {tabs.includes("self") && (
            <TabsContent value="self">
              <SelfAttendancePanel />
            </TabsContent>
          )}
          {tabs.includes("register") && (
            <TabsContent value="register">
              {dayPanel((d, t) => (
                <DailyRegisterPanel
                  key={d}
                  date={d}
                  today={t}
                  onDateChange={onDateChange}
                />
              ))}
            </TabsContent>
          )}
          {tabs.includes("leaves") && (
            <TabsContent value="leaves">
              <LeaveManagementPanel
                canSelf={canSelf}
                canBrowse={canBrowse}
                onOpenLeave={setViewingLeave}
              />
            </TabsContent>
          )}
          {tabs.includes("coverages") && (
            <TabsContent value="coverages">
              {dayPanel((d, t) => (
                <SubstituteCoveragePanel
                  date={d}
                  today={t}
                  onDateChange={onDateChange}
                />
              ))}
            </TabsContent>
          )}
          {tabs.includes("settings") && (
            <TabsContent value="settings">
              <PolicySettingsPanel />
            </TabsContent>
          )}
        </Tabs>
      )}

      <LeaveDetailDialog
        leaveId={viewingLeave}
        onClose={() => setViewingLeave(null)}
      />
      {exporting && (
        <ExportDialog today={today} onClose={() => setExporting(false)} />
      )}
    </div>
  );
}

function SummaryStrip({
  summary: s,
  loading,
  failed,
  browse,
  self,
  onOpen,
}: {
  summary?: StaffAttendanceSummary;
  loading: boolean;
  failed: boolean;
  browse: boolean;
  self: boolean;
  onOpen: (tab: StaffAttendanceTab) => void;
}) {
  if (!browse && !self) return null;
  if (!s)
    return failed ? (
      <p className="flex h-[6.5rem] items-center rounded-2xl border border-dashed px-4 text-sm text-muted-foreground">
        Today's figures could not be loaded; the tabs below are unaffected.
      </p>
    ) : (
      <div
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
        aria-busy={loading || undefined}
      >
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} className="h-[6.5rem] w-full rounded-2xl" />
        ))}
      </div>
    );

  if (browse && s.register) {
    const r = s.register;
    return (
      <section
        aria-label="Today's figures"
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
      >
        <Figure
          testId="figure-present"
          label="In today"
          value={r.present + r.late + r.on_duty}
          hint={`${r.late} late · ${r.on_duty} on duty · of ${r.total}`}
          icon={CalendarCheck}
          tone="emerald"
        />
        <Figure
          testId="figure-absent"
          label="Absent"
          value={r.absent}
          hint={`${r.half_day} half day${r.half_day === 1 ? "" : "s"}`}
          icon={UserX}
          tone="rose"
        />
        <Figure
          testId="figure-leave"
          label="On leave"
          value={r.on_leave}
          hint={
            s.pending_leave !== null
              ? `${s.pending_leave} request${s.pending_leave === 1 ? "" : "s"} pending`
              : undefined
          }
          icon={Plane}
          tone="sky"
        />
        <Figure
          testId="figure-unmarked"
          label="Unmarked"
          value={r.unmarked}
          hint={
            s.uncovered_periods !== null
              ? `${s.uncovered_periods} period${s.uncovered_periods === 1 ? "" : "s"} to cover`
              : undefined
          }
          icon={CalendarClock}
          tone="amber"
        />
      </section>
    );
  }

  if (!s.has_staff_profile || !s.self) return null;
  const me = s.self;
  return (
    <section
      aria-label="Your day"
      className="grid grid-cols-1 gap-3 sm:grid-cols-3"
    >
      <button
        type="button"
        className="text-left"
        onClick={() => onOpen("self")}
      >
        <Figure
          testId="figure-today"
          label="Today"
          value={<StatusBadge status={me.today_status} />}
          hint={
            me.open_check_in_date
              ? `Checked in ${formatYmd(me.open_check_in_date)}, not out yet`
              : me.checked_out
                ? "Checked in and out"
                : me.checked_in
                  ? "Checked in"
                  : s.allow_self_checkin
                    ? "Not checked in yet"
                    : "Marked by the office"
          }
          icon={UserRound}
        />
      </button>
      <button
        type="button"
        className="text-left"
        onClick={() => onOpen("leaves")}
      >
        <Figure
          testId="figure-my-pending"
          label="Leave pending"
          value={me.pending_leave}
          icon={Plane}
          tone="sky"
        />
      </button>
      <button
        type="button"
        className="text-left"
        onClick={() => onOpen("self")}
      >
        <Figure
          testId="figure-duties"
          label="Classes to cover"
          value={me.upcoming_duties}
          icon={Users}
          tone="amber"
        />
      </button>
    </section>
  );
}

const EXPORT_KINDS = [
  { value: "summary", label: "Summary: one row per member of staff" },
  { value: "daily", label: "Daily: one row per marked day" },
] as const;

/** A CSV report over at most 93 days (the API cuts it at 5,000 rows). */
function ExportDialog({
  today,
  onClose,
}: {
  today?: string;
  onClose: () => void;
}) {
  // This month up to today: the device's today until the API's is known
  const [params, setParams] = useState<
    Required<Pick<StaffAttendanceExportParams, "kind" | "from" | "to">>
  >(() => {
    const end = today ?? localYmdNow();
    return { kind: "summary", from: `${monthOf(end)}-01`, to: end };
  });
  // Days the user has not chosen follow the API's today once it arrives
  const [edited, setEdited] = useState(false);
  useEffect(() => {
    if (!today || edited) return;
    setParams((p) =>
      p.to === today && p.from === `${monthOf(today)}-01`
        ? p
        : { ...p, from: `${monthOf(today)}-01`, to: today },
    );
  }, [today, edited]);
  const max = today ?? localYmdNow();
  const problem =
    !isYmd(params.from) || !isYmd(params.to)
      ? "Choose the first and last day."
      : params.to < params.from
        ? "The last day cannot be before the first."
        : addDays(params.from, 92) < params.to
          ? "A report covers at most 93 days."
          : null;
  const run = useMutation({
    mutationFn: () => api.exportStaffAttendanceCSV(params),
    onSuccess: (file) => {
      saveFile(file.blob, file.filename);
      if (file.truncated)
        toast.info(
          `Downloaded the first ${file.count} rows: narrow the dates for the rest.`,
        );
      else toast.success(`Downloaded ${file.count} rows.`);
      onClose();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Export staff attendance</DialogTitle>
          <DialogDescription>
            A CSV of the register and leave over the days you choose.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!problem) run.mutate();
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor="export-kind">Report</Label>
            <Select
              value={params.kind}
              onValueChange={(v) =>
                setParams((p) => ({ ...p, kind: v as "summary" | "daily" }))
              }
            >
              <SelectTrigger id="export-kind" aria-label="Report">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {EXPORT_KINDS.map((k) => (
                  <SelectItem key={k.value} value={k.value}>
                    {k.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="export-from">From</Label>
              <Input
                id="export-from"
                type="date"
                value={params.from}
                max={max}
                onChange={(e) => {
                  setEdited(true);
                  setParams((p) => ({ ...p, from: e.target.value }));
                }}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="export-to">To</Label>
              <Input
                id="export-to"
                type="date"
                value={params.to}
                max={max}
                onChange={(e) => {
                  setEdited(true);
                  setParams((p) => ({ ...p, to: e.target.value }));
                }}
              />
            </div>
          </div>
          {problem && (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button
              type="submit"
              className="gap-1.5"
              disabled={problem !== null || run.isPending}
            >
              {run.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Download className="h-4 w-4" />
              )}
              Download
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  CalendarCheck,
  ChevronLeft,
  ChevronRight,
  Clock,
  LogIn,
  LogOut,
  Plane,
  UserX,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, apiErrorMessage, type CoverageItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sameInstitutionPlaceholder } from "@/modules/announcements/lib";
import {
  COVERAGE_STATUS_LABELS,
  STAFF_ATTENDANCE_KEY,
  formatInstant,
  formatMinutes,
  formatMonth,
  formatTimeOfDay,
  formatYmd,
  monthOf,
  shiftMonth,
  staffAttendanceKeys,
} from "./lib";
import { EmptyNote, Figure, LoadError, StatusBadge } from "./parts";

const SOURCE_LABELS = {
  register: "Marked",
  self_checkin: "Checked in",
  leave_approval: "Approved leave",
} as const;

/**
 * The account's own attendance (staff_attendance.self): today's check-in
 * and check-out, where the institution allows them, a month's marked days,
 * and the classes it is to cover. A day nobody marked is not stored: the
 * month lists only the days there is something to say about.
 */
export function SelfAttendancePanel() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [month, setMonth] = useState<string | undefined>(undefined);

  const self = useQuery({
    queryKey: staffAttendanceKeys.self(user.institution_id, month),
    queryFn: () => api.getStaffSelf(month),
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
    retry: false,
  });
  const duties = useQuery({
    queryKey: staffAttendanceKeys.myCoverages(user.institution_id),
    queryFn: () => api.getMyCoverages({ limit: 20 }),
    retry: false,
  });

  const check = useMutation({
    mutationFn: (kind: "in" | "out") =>
      kind === "in" ? api.staffCheckIn() : api.staffCheckOut(),
    onSuccess: (result) => {
      toast.success(result.message);
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });

  if (self.isError && !self.data)
    return (
      <LoadError
        title="Your attendance could not be loaded"
        error={self.error}
        onRetry={() => void self.refetch()}
      />
    );
  const v = self.data;
  if (!v)
    return (
      <div className="space-y-4" data-testid="self-loading">
        <Skeleton className="h-32 w-full rounded-2xl" />
        <Skeleton className="h-64 w-full rounded-2xl" />
      </div>
    );

  if (!v.has_staff_profile)
    return (
      <Alert>
        <UserX className="h-4 w-4" />
        <AlertTitle>No staff profile</AlertTitle>
        <AlertDescription>
          Your account has no staff profile at this institution, so there is no
          attendance or leave of your own to show. An administrator can add one
          from the staff directory.
        </AlertDescription>
      </Alert>
    );

  const record = v.today_record;
  // A shift of an earlier day still open (past midnight): checking out
  // closes it, and checking in waits for that
  const open =
    v.can_check_out && v.open_check_in && v.open_check_in.date !== v.today
      ? v.open_check_in
      : undefined;
  const thisMonth = monthOf(v.today);
  const s = v.month_summary;

  return (
    <div className="space-y-6">
      <section
        aria-label="Today"
        className="flex flex-col gap-4 rounded-2xl border bg-card p-5 sm:flex-row sm:items-center sm:justify-between"
      >
        <div className="space-y-1">
          <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            Today · {formatYmd(v.today)}
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge status={record?.status ?? ""} />
            {record?.check_in_at && (
              <span className="text-sm text-muted-foreground">
                In {formatInstant(record.check_in_at)}
                {record.check_out_at &&
                  ` · Out ${formatInstant(record.check_out_at)} · ${formatMinutes(record.work_minutes)}`}
              </span>
            )}
          </div>
          {open?.check_in_at && (
            <p
              className="text-sm font-medium text-amber-700 dark:text-amber-400"
              data-testid="open-shift"
            >
              {`Open shift from ${formatYmd(open.date)} · In ${formatInstant(open.check_in_at)}`}
            </p>
          )}
          <p className="text-xs text-muted-foreground">
            The day starts at {formatTimeOfDay(v.policy.work_start_time)}, with{" "}
            {v.policy.late_grace_minutes} minutes' grace.
          </p>
        </div>
        {v.policy.allow_self_checkin ? (
          <div className="flex flex-col items-start gap-2 sm:items-end">
            <div className="flex gap-2">
              <Button
                className="gap-1.5"
                disabled={!v.can_check_in || check.isPending}
                onClick={() => check.mutate("in")}
              >
                <LogIn className="h-4 w-4" /> Check in
              </Button>
              <Button
                variant="outline"
                className="gap-1.5"
                disabled={!v.can_check_out || check.isPending}
                onClick={() => check.mutate("out")}
              >
                <LogOut className="h-4 w-4" /> Check out
              </Button>
            </div>
            {!v.can_check_in &&
              (!v.can_check_out || open) &&
              v.check_in_blocked && (
                <p className="text-xs text-muted-foreground">
                  {v.check_in_blocked}
                </p>
              )}
          </div>
        ) : (
          <p className="max-w-xs text-sm text-muted-foreground">
            Attendance is marked by the office; self check-in is turned off.
          </p>
        )}
      </section>

      <section aria-label="Month" className="space-y-4">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-lg font-semibold">{formatMonth(v.month)}</h2>
          <div className="flex gap-1">
            <Button
              variant="outline"
              size="icon"
              aria-label="Previous month"
              onClick={() => setMonth(shiftMonth(v.month, -1))}
            >
              <ChevronLeft className="h-4 w-4" />
            </Button>
            <Button
              variant="outline"
              size="icon"
              aria-label="Next month"
              disabled={v.month >= thisMonth}
              onClick={() => setMonth(shiftMonth(v.month, 1))}
            >
              <ChevronRight className="h-4 w-4" />
            </Button>
          </div>
        </div>
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <Figure
            testId="month-present"
            label="Present"
            value={s.present + s.late + s.on_duty}
            hint={`${s.late} late · ${s.on_duty} on duty`}
            icon={CalendarCheck}
            tone="emerald"
          />
          <Figure
            testId="month-absent"
            label="Absent"
            value={s.absent}
            hint={`${s.half_day} half day${s.half_day === 1 ? "" : "s"}`}
            icon={UserX}
            tone="rose"
          />
          <Figure
            testId="month-leave"
            label="On leave"
            value={s.on_leave}
            hint={`${s.holiday} holiday${s.holiday === 1 ? "" : "s"}`}
            icon={Plane}
            tone="sky"
          />
          <Figure
            testId="month-worked"
            label="Hours checked in"
            value={formatMinutes(s.work_minutes)}
            hint={`${s.working_days} working days · ${s.unmarked} unmarked`}
            icon={Clock}
          />
        </div>
        {v.days.length === 0 ? (
          <EmptyNote>
            No day of {formatMonth(v.month)} has been marked.
          </EmptyNote>
        ) : (
          <div className="overflow-x-auto rounded-2xl border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Day</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>In</TableHead>
                  <TableHead>Out</TableHead>
                  <TableHead>Worked</TableHead>
                  <TableHead>Recorded by</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {v.days.map((d) => (
                  <TableRow key={d.id}>
                    <TableCell className="whitespace-nowrap">
                      {formatYmd(d.date)}
                    </TableCell>
                    <TableCell>
                      <StatusBadge status={d.status} />
                    </TableCell>
                    <TableCell>{formatInstant(d.check_in_at)}</TableCell>
                    <TableCell>{formatInstant(d.check_out_at)}</TableCell>
                    <TableCell>{formatMinutes(d.work_minutes)}</TableCell>
                    <TableCell className="text-muted-foreground">
                      {SOURCE_LABELS[d.source]}
                      {d.marked_by_name && d.source === "register"
                        ? ` · ${d.marked_by_name}`
                        : ""}
                      {d.remarks && (
                        <span className="block text-xs">{d.remarks}</span>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </section>

      <section aria-label="Cover duties" className="space-y-3">
        <h2 className="text-lg font-semibold">Classes to cover</h2>
        {duties.isError ? (
          <LoadError
            title="Your cover duties could not be loaded"
            error={duties.error}
          />
        ) : !duties.data ? (
          <Skeleton className="h-20 w-full rounded-2xl" />
        ) : duties.data.items.length === 0 ? (
          <EmptyNote>You have no classes to cover.</EmptyNote>
        ) : (
          <ul className="divide-y rounded-2xl border">
            {duties.data.items.map((c) => (
              <DutyRow key={c.id} item={c} />
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

function DutyRow({ item }: { item: CoverageItem }) {
  return (
    <li className="flex flex-col gap-1 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <p className="font-medium">
          {item.course_name} · {item.section_name}
        </p>
        <p className="text-sm text-muted-foreground">
          {formatYmd(item.coverage_date)} · {item.period_name} (
          {formatTimeOfDay(item.start_time)}–{formatTimeOfDay(item.end_time)})
          {item.room_number ? ` · Room ${item.room_number}` : ""} · for{" "}
          {item.absent_name}
        </p>
        {item.note && (
          <p className="text-xs text-muted-foreground">{item.note}</p>
        )}
      </div>
      <span className="text-sm text-muted-foreground">
        {COVERAGE_STATUS_LABELS[item.status]}
      </span>
    </li>
  );
}

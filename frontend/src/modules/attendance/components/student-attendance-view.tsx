import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  Flame,
  GraduationCap,
} from "lucide-react";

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
  api,
  apiErrorMessage,
  type AttendanceHistory,
  type AttendanceHistoryDay,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { isNotYourChild } from "@/modules/gradebook/lib";
import { useWardParam } from "@/modules/gradebook/student-param";
import { fromISODate, toISODate, useNow } from "@/modules/timetable/lib";
import { STATUSES, STATUS_META, formatRate, rateTone } from "../lib";

const WEEKDAY_HEADERS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

// "2026-11" of a "YYYY-MM-DD" day
function monthOf(iso: string) {
  return iso.slice(0, 7);
}

function shiftMonth(month: string, by: number) {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y, m - 1 + by, 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
}

/** A ring filled to the attendance rate, coloured by how healthy it is. */
function RateGauge({ rate }: { rate: number | null }) {
  const r = 52;
  const circumference = 2 * Math.PI * r;
  const filled = ((rate ?? 0) / 100) * circumference;
  const tone =
    rate === null
      ? "stroke-muted"
      : rate >= 90
        ? "stroke-emerald-500"
        : rate >= 75
          ? "stroke-amber-500"
          : "stroke-rose-500";
  return (
    <div className="relative h-36 w-36 shrink-0">
      <svg viewBox="0 0 120 120" className="h-full w-full -rotate-90">
        <circle
          cx="60"
          cy="60"
          r={r}
          className="fill-none stroke-muted"
          strokeWidth="10"
        />
        <circle
          cx="60"
          cy="60"
          r={r}
          className={cn("fill-none transition-all duration-700", tone)}
          strokeWidth="10"
          strokeLinecap="round"
          strokeDasharray={`${filled} ${circumference}`}
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span
          className={cn("text-3xl font-semibold tabular-nums", rateTone(rate))}
        >
          {formatRate(rate)}
        </span>
        <span className="text-xs text-muted-foreground">attendance</span>
      </div>
    </div>
  );
}

function SummaryCard({ history }: { history: AttendanceHistory }) {
  const { summary } = history;
  return (
    <div className="flex flex-col items-center gap-6 rounded-2xl border border-border/80 bg-card p-5 shadow-xs sm:flex-row">
      <RateGauge rate={summary.attendance_rate} />
      <div className="w-full flex-1 space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="secondary" className="gap-1">
            <Flame className="h-3.5 w-3.5 text-orange-500" />
            {summary.streak} day{summary.streak === 1 ? "" : "s"} streak
          </Badge>
          <Badge variant="outline">
            {summary.days} day{summary.days === 1 ? "" : "s"} recorded
          </Badge>
          {history.term && <Badge variant="outline">{history.term.name}</Badge>}
        </div>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {STATUSES.map((status) => {
            const meta = STATUS_META[status];
            return (
              <div
                key={status}
                className={cn("rounded-xl px-3 py-2.5", meta.soft)}
              >
                <p className="flex items-center gap-1.5 text-xs font-medium">
                  <meta.icon className="h-3.5 w-3.5" />
                  {meta.label}
                </p>
                <p className="text-2xl font-semibold tabular-nums">
                  {summary[status]}
                </p>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function MonthCalendar({
  days,
  month,
  onMonthChange,
  today,
}: {
  days: AttendanceHistoryDay[];
  month: string;
  onMonthChange: (month: string) => void;
  today: string;
}) {
  const byDate = useMemo(() => new Map(days.map((d) => [d.date, d])), [days]);
  const [y, m] = month.split("-").map(Number);
  const first = new Date(y, m - 1, 1);
  const daysInMonth = new Date(y, m, 0).getDate();
  const leading = (first.getDay() + 6) % 7; // Monday first
  const cells: (string | null)[] = [
    ...Array.from({ length: leading }, () => null),
    ...Array.from({ length: daysInMonth }, (_, i) =>
      toISODate(new Date(y, m - 1, i + 1)),
    ),
  ];
  const monthDays = days.filter((d) => monthOf(d.date) === month);
  const attended = monthDays.filter(
    (d) => d.status === "present" || d.status === "late",
  ).length;

  return (
    <div className="rounded-2xl border border-border/80 bg-card p-4 shadow-xs sm:p-5">
      <div className="mb-4 flex items-center justify-between gap-2">
        <div>
          <h2 className="font-semibold">
            {first.toLocaleDateString("en-US", {
              month: "long",
              year: "numeric",
            })}
          </h2>
          <p className="text-xs text-muted-foreground">
            {monthDays.length === 0
              ? "No attendance recorded this month"
              : `Attended ${attended} of ${monthDays.length} recorded day${monthDays.length === 1 ? "" : "s"}`}
          </p>
        </div>
        <div className="flex items-center gap-1">
          <Button
            variant="outline"
            size="icon"
            className="h-8 w-8"
            aria-label="Previous month"
            onClick={() => onMonthChange(shiftMonth(month, -1))}
          >
            <ChevronLeft className="h-4 w-4" />
          </Button>
          <Button
            variant="outline"
            size="icon"
            className="h-8 w-8"
            aria-label="Next month"
            onClick={() => onMonthChange(shiftMonth(month, 1))}
          >
            <ChevronRight className="h-4 w-4" />
          </Button>
        </div>
      </div>

      <div className="grid grid-cols-7 gap-1 sm:gap-1.5">
        {WEEKDAY_HEADERS.map((d) => (
          <div
            key={d}
            className="pb-1 text-center text-[11px] font-medium text-muted-foreground"
          >
            {d}
          </div>
        ))}
        {cells.map((iso, i) => {
          if (!iso) return <div key={`blank-${i}`} />;
          const day = byDate.get(iso);
          const meta = day ? STATUS_META[day.status] : null;
          const weekend = i % 7 >= 5;
          return (
            <div
              key={iso}
              title={
                day
                  ? `${meta!.label}${day.periods ? ` · ${day.periods} period record${day.periods === 1 ? "" : "s"}` : ""}`
                  : undefined
              }
              className={cn(
                "flex aspect-square flex-col items-center justify-center rounded-lg text-xs",
                meta
                  ? meta.soft
                  : weekend
                    ? "text-muted-foreground/50"
                    : "bg-muted/40 text-muted-foreground",
                iso === today &&
                  "ring-2 ring-primary ring-offset-1 ring-offset-card",
              )}
            >
              <span className="font-semibold tabular-nums">
                {Number(iso.slice(8))}
              </span>
              {meta && (
                <span className="hidden text-[10px] font-medium sm:block">
                  {meta.short}
                </span>
              )}
            </div>
          );
        })}
      </div>

      <div className="mt-4 flex flex-wrap gap-x-4 gap-y-1">
        {STATUSES.map((status) => (
          <span
            key={status}
            className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"
          >
            <span
              className={cn("h-2.5 w-2.5 rounded-sm", STATUS_META[status].dot)}
            />
            {STATUS_META[status].label}
          </span>
        ))}
      </div>
    </div>
  );
}

function RecentRecords({ history }: { history: AttendanceHistory }) {
  const recent = history.records.slice(0, 12);
  return (
    <div className="rounded-2xl border border-border/80 bg-card p-4 shadow-xs sm:p-5">
      <h2 className="mb-3 font-semibold">Recent records</h2>
      {recent.length === 0 ? (
        <p className="py-8 text-center text-sm text-muted-foreground">
          Nothing has been recorded yet.
        </p>
      ) : (
        <ul className="divide-y divide-border/70">
          {recent.map((r) => {
            const meta = STATUS_META[r.status];
            return (
              <li
                key={r.id}
                className="flex items-center justify-between gap-3 py-2.5"
              >
                <div className="min-w-0">
                  <p className="text-sm font-medium">
                    {fromISODate(r.date).toLocaleDateString("en-US", {
                      weekday: "short",
                      month: "short",
                      day: "numeric",
                    })}
                  </p>
                  <p className="truncate text-xs text-muted-foreground">
                    {r.period_id === null
                      ? "Homeroom"
                      : [r.period_name, r.course_name]
                          .filter(Boolean)
                          .join(" · ")}
                    {r.remarks && <> · “{r.remarks}”</>}
                  </p>
                </div>
                <span
                  className={cn(
                    "shrink-0 rounded-full px-2.5 py-0.5 text-xs font-medium",
                    meta.soft,
                  )}
                >
                  {meta.label}
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

/** A student's own attendance, or a parent's child's. */
export function StudentAttendanceView() {
  const { user } = useAuth();
  const today = toISODate(useNow());
  // A guardian's chosen ward, carried in ?ward_id= (and remembered in the
  // tab) as on the dashboard, /results and /performance; the server ignores
  // it for a student, who always sees their own
  const [wardId, setWardId] = useWardParam();
  const [month, setMonth] = useState<string | null>(null);

  const history = useQuery({
    queryKey: ["attendance", "my", user.institution_id, wardId],
    queryFn: () => api.getMyAttendanceHistory(wardId),
  });

  // A child who is not theirs (a stale link) falls back to the first
  useEffect(() => {
    if (wardId !== undefined && isNotYourChild(history.error))
      setWardId(undefined);
  }, [wardId, history.error, setWardId]);

  // Open on the month of the latest record, or this month
  const latest = history.data?.days.at(-1)?.date;
  useEffect(() => {
    if (history.data) setMonth((m) => m ?? monthOf(latest ?? today));
  }, [history.data, latest, today]);

  const data = history.data;
  // A guardian is an account with wards, whatever its role is called
  const isParent = (data?.wards?.length ?? 0) > 0;

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-2xl font-semibold">
            {isParent ? "Attendance" : "My Attendance"}
          </h1>
          <p className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
            {data ? (
              <>
                <span className="inline-flex items-center gap-1">
                  <GraduationCap className="h-3.5 w-3.5" />
                  {data.student.full_name}
                </span>
                {data.student.class_name && (
                  <>
                    <span>·</span>
                    <span>{data.student.class_name}</span>
                  </>
                )}
              </>
            ) : (
              <span>Daily attendance recorded by your teachers</span>
            )}
          </p>
        </div>
        {isParent && data?.wards && data.wards.length > 1 && (
          <Select
            value={String(data.student.id)}
            onValueChange={(v) => {
              setWardId(Number(v));
              setMonth(null);
            }}
          >
            <SelectTrigger className="w-full sm:w-64">
              <SelectValue placeholder="Choose a child" />
            </SelectTrigger>
            <SelectContent>
              {data.wards.map((w) => (
                <SelectItem key={w.student_id} value={String(w.student_id)}>
                  {w.full_name}
                  {w.class_name ? ` · ${w.class_name}` : ""}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>

      {history.error ? (
        <Alert>
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>No attendance to show</AlertTitle>
          <AlertDescription>{apiErrorMessage(history.error)}</AlertDescription>
        </Alert>
      ) : !data || !month ? (
        <div className="space-y-4">
          <Skeleton className="h-44 w-full rounded-2xl" />
          <Skeleton className="h-96 w-full rounded-2xl" />
        </div>
      ) : (
        <>
          <SummaryCard history={data} />
          <div className="grid gap-6 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
            <MonthCalendar
              days={data.days}
              month={month}
              onMonthChange={setMonth}
              today={today}
            />
            <RecentRecords history={data} />
          </div>
          {data.summary.days === 0 && (
            <p className="flex items-center gap-2 text-sm text-muted-foreground">
              <CalendarDays className="h-4 w-4" />
              Attendance appears here as soon as a teacher records it.
            </p>
          )}
        </>
      )}
    </div>
  );
}

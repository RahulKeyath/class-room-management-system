import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CalendarDays,
  CircleDashed,
  Clock,
  GraduationCap,
  LayoutGrid,
  ShieldAlert,
  UserCheck,
  UserX,
  Users,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api, apiErrorMessage, type ActiveAttendanceSession } from "@/lib/api";
import { AccessUnavailableNotice } from "@/components/route-guard";
import { ViewSwitcher, type ViewOption } from "@/components/view-switcher";
import { useAuth } from "@/lib/auth-context";
import { useScopedViewChoice } from "@/modules/gradebook/student-param";
import { DateNavigator } from "@/modules/timetable/components/day-agenda";
import { fromISODate, timeRange, toISODate } from "@/modules/timetable/lib";
import { HOMEROOM, formatRate, periodFromValue, sectionLabel } from "../lib";
import { ActiveSessionBanner } from "./active-session-banner";
import { AtRiskPanel } from "./at-risk-panel";
import { AttendanceRosterTable } from "./attendance-roster-table";
import { QuickStat } from "./quick-stat";
import { SectionOverviewGrid } from "./section-overview-grid";
import { StudentAttendanceView } from "./student-attendance-view";

/** Homeroom (the day) or one teaching period of the bell schedule. */
function SessionPicker({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const { user } = useAuth();
  const periods = useQuery({
    queryKey: ["timetable-options", "periods", user.institution_id],
    queryFn: api.getTimetablePeriods,
  });
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="w-full sm:w-60" aria-label="Attendance session">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={HOMEROOM}>Daily homeroom</SelectItem>
        {periods.data
          ?.filter((p) => !p.is_break)
          .map((p) => (
            <SelectItem key={p.id} value={String(p.id)}>
              {p.name} · {timeRange(p.start_time, p.end_time)}
            </SelectItem>
          ))}
      </SelectContent>
    </Select>
  );
}

function longDate(iso: string) {
  return fromISODate(iso).toLocaleDateString("en-US", { dateStyle: "full" });
}

/**
 * Administrators and staff watch every section's attendance for a date, open
 * any roster to mark or correct it, and follow up on chronic absence.
 */
function AdminAttendance() {
  const { user } = useAuth();
  const institution = user.institution_id;
  const [date, setDate] = useState(() => toISODate(new Date()));
  const [session, setSession] = useState(HOMEROOM);
  const [tab, setTab] = useState("sections");
  const [sectionId, setSectionId] = useState<number | null>(null);
  const periodId = periodFromValue(session);

  const stats = useQuery({
    queryKey: ["attendance", "stats", institution, date, periodId],
    queryFn: () => api.getAttendanceStats(date, periodId),
  });
  const sections = useQuery({
    queryKey: ["attendance", "sections", institution, date, periodId],
    queryFn: () => api.getSectionAttendanceSummary(date, periodId),
  });

  const s = stats.data;
  const taken = sections.data?.sections.filter((x) => x.is_marked).length ?? 0;
  const total = sections.data?.sections.length ?? 0;

  return (
    <div className="space-y-6">
      <div
        className="rounded-xl p-6 text-primary-foreground shadow-[var(--shadow-elegant)] md:p-8"
        style={{ background: "var(--gradient-primary)" }}
      >
        <p className="flex items-center gap-1.5 text-sm opacity-80">
          <CalendarDays className="h-4 w-4" />
          {longDate(date)}
        </p>
        <h1 className="mt-1 text-2xl font-semibold md:text-3xl">Attendance</h1>
        <p className="mt-2 text-sm opacity-80 md:text-base">
          {sections.data
            ? `${sections.data.term.name} · ${taken} of ${total} section${total === 1 ? "" : "s"} taken · ${formatRate(s?.attendance_rate)} attending`
            : "Live attendance across every class section."}
        </p>
        <div className="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
          <QuickStat
            icon={GraduationCap}
            label="Enrolled"
            value={s?.total ?? "—"}
          />
          <QuickStat
            icon={UserCheck}
            label="Present"
            value={s?.present ?? "—"}
          />
          <QuickStat icon={Clock} label="Late" value={s?.late ?? "—"} />
          <QuickStat icon={UserX} label="Absent" value={s?.absent ?? "—"} />
          <QuickStat
            icon={CircleDashed}
            label="Unmarked"
            value={s?.unmarked ?? "—"}
          />
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab} className="space-y-4">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <TabsList className="w-full sm:w-auto">
            <TabsTrigger value="sections" className="gap-1.5">
              <LayoutGrid className="h-4 w-4" />
              Class Sections Overview
            </TabsTrigger>
            <TabsTrigger value="alerts" className="gap-1.5">
              <ShieldAlert className="h-4 w-4" />
              Chronic Absence Alerts
            </TabsTrigger>
          </TabsList>
          {tab === "sections" && (
            <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
              <SessionPicker value={session} onChange={setSession} />
              <DateNavigator date={date} onChange={setDate} />
            </div>
          )}
        </div>

        <TabsContent value="sections" className="mt-0">
          {sectionId !== null ? (
            <AttendanceRosterTable
              sectionId={sectionId}
              date={date}
              periodId={periodId}
              onBack={() => setSectionId(null)}
            />
          ) : sections.error ? (
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertTitle>Sections unavailable</AlertTitle>
              <AlertDescription>
                {apiErrorMessage(sections.error)}
              </AlertDescription>
            </Alert>
          ) : !sections.data ? (
            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
              {Array.from({ length: 6 }, (_, i) => (
                <Skeleton key={i} className="h-32 rounded-xl" />
              ))}
            </div>
          ) : sections.data.sections.length === 0 ? (
            <p className="rounded-2xl border border-dashed border-border py-16 text-center text-sm text-muted-foreground">
              {sections.data.term.name} has no active class sections yet.
            </p>
          ) : (
            <SectionOverviewGrid
              sections={sections.data.sections}
              onSelect={(x) => setSectionId(x.section_id)}
            />
          )}
        </TabsContent>
        <TabsContent value="alerts" className="mt-0">
          <AtRiskPanel />
        </TabsContent>
      </Tabs>
    </div>
  );
}

/**
 * Teachers mark the sections they teach, opening the class under way (or
 * their homeroom) in one click.
 */
function TeacherAttendance() {
  const { user } = useAuth();
  const institution = user.institution_id;
  const [date, setDate] = useState(() => toISODate(new Date()));
  const [session, setSession] = useState(HOMEROOM);
  const [sectionId, setSectionId] = useState<number | null>(null);
  const periodId = periodFromValue(session);

  const active = useQuery({
    queryKey: ["attendance", "active-session", institution],
    queryFn: api.getActiveAttendanceSession,
    // Periods change through the day
    refetchInterval: 60_000,
  });
  const sections = useQuery({
    queryKey: ["attendance", "sections", institution, date, periodId],
    queryFn: () => api.getSectionAttendanceSummary(date, periodId),
  });

  // Open on the class under way or the homeroom, else the first section taught
  useEffect(() => {
    if (sectionId !== null || !active.isFetched || !sections.data) return;
    const first = sections.data.sections[0]?.section_id;
    const chosen = active.data?.section_id ?? first;
    if (chosen !== undefined) setSectionId(chosen);
  }, [sectionId, active.isFetched, active.data, sections.data]);

  const take = (s: ActiveAttendanceSession) => {
    if (!s.section_id) return;
    setSectionId(s.section_id);
    setSession(s.period_id ? String(s.period_id) : HOMEROOM);
    setDate(s.date);
  };
  const isOpen =
    !!active.data &&
    active.data.section_id === sectionId &&
    (active.data.period_id ?? null) === periodId &&
    active.data.date === date;

  const options = sections.data?.sections ?? [];
  // The active section may sit outside the list, e.g. while the list loads
  const known =
    sectionId === null || options.some((x) => x.section_id === sectionId);

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-1">
        <h1 className="text-2xl font-semibold">Attendance</h1>
        <p className="text-sm text-muted-foreground">
          Take homeroom attendance for the day, or attendance for a single
          period.
        </p>
      </div>

      {active.data && (
        <ActiveSessionBanner
          session={active.data}
          isOpen={isOpen}
          onTake={take}
        />
      )}

      <div className="flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
        <Select
          value={sectionId !== null && known ? String(sectionId) : undefined}
          onValueChange={(v) => setSectionId(Number(v))}
          disabled={options.length === 0}
        >
          <SelectTrigger className="w-full lg:w-72" aria-label="Section">
            <SelectValue
              placeholder={
                sections.data ? "No sections assigned" : "Loading sections…"
              }
            />
          </SelectTrigger>
          <SelectContent>
            {options.map((x) => (
              <SelectItem key={x.section_id} value={String(x.section_id)}>
                {sectionLabel(x.class_name, x.section_name)}
                {x.is_marked ? " ✓" : ""}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <SessionPicker value={session} onChange={setSession} />
          <DateNavigator date={date} onChange={setDate} />
        </div>
      </div>

      {sections.error ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Sections unavailable</AlertTitle>
          <AlertDescription>{apiErrorMessage(sections.error)}</AlertDescription>
        </Alert>
      ) : sectionId !== null ? (
        <AttendanceRosterTable
          sectionId={sectionId}
          date={date}
          periodId={periodId}
        />
      ) : sections.data &&
        options.length === 0 &&
        !active.data?.has_active_session ? (
        <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-border py-16 text-center">
          <Users className="h-8 w-8 text-muted-foreground" />
          <p className="text-sm font-medium">
            No sections to take attendance for
          </p>
          <p className="max-w-sm text-sm text-muted-foreground">
            Sections appear here once you are their class teacher or teach them
            on the timetable this term.
          </p>
        </div>
      ) : (
        <Skeleton className="h-96 w-full rounded-2xl" />
      )}
    </div>
  );
}

/**
 * Attendance as the account's role grants it: school-wide oversight
 * (attendance.edit), the registers of the sections it is assigned to
 * (attendance.view or .mark), or its own (or its ward's) record
 * (attendance.self).
 */
export function AttendanceManager() {
  const { can } = useAuth();
  const views: ViewOption<AttendanceView>[] = [];
  if (can("attendance.edit"))
    views.push({
      value: "oversight",
      label: "Registers & Oversight",
      icon: ShieldAlert,
    });
  else if (can({ any: ["attendance.view", "attendance.mark"] }))
    views.push({ value: "registers", label: "My Registers", icon: Users });
  if (can("attendance.self"))
    views.push({
      value: "self",
      label: "My / Ward Attendance",
      icon: GraduationCap,
    });
  // ?scope=self (a learner dashboard's link) opens the account's own record
  const [view, setView] = useScopedViewChoice(
    views.map((v) => v.value),
    "self",
  );

  if (view === undefined) return <AccessUnavailableNotice title="Attendance" />;
  const page =
    view === "oversight" ? (
      <AdminAttendance />
    ) : view === "registers" ? (
      <TeacherAttendance />
    ) : (
      <StudentAttendanceView />
    );
  if (views.length < 2) return page;
  // An account that keeps registers and has its own (or a ward's) record too
  return (
    <div className="space-y-4">
      <ViewSwitcher
        views={views}
        value={view}
        onChange={setView}
        label="Attendance view"
      />
      {page}
    </div>
  );
}

type AttendanceView = "oversight" | "registers" | "self";

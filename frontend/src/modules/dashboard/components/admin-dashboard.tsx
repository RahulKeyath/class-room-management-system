import {
  Activity,
  AlertTriangle,
  CalendarCheck,
  CheckCircle2,
  GraduationCap,
  Landmark,
  Layers,
  LineChart,
  Users,
} from "lucide-react";

import type { InstitutionalAnalytics, MasteryTier } from "@/lib/api";
import { SELF } from "@/modules/gradebook/components/chart-theme";
import { attendanceTone, plural } from "../lib";
import type { SchoolCards } from "../use-dashboard-data";
import { ScoreTrendChart } from "./dashboard-charts";
import {
  BentoCard,
  ChartSkeleton,
  EmptyFrame,
  Initials,
  KpiCard,
  Meter,
  QueryView,
  SectionAttendanceList,
  StatusPill,
} from "./dashboard-primitives";

// Highest band first; each a step lighter of the accent (ordinal, one hue)
const BANDS: { tier: MasteryTier; range: string; mix: number }[] = [
  { tier: "Mastery", range: "90%+", mix: 100 },
  { tier: "Advanced", range: "80–89%", mix: 78 },
  { tier: "Proficient", range: "70–79%", mix: 58 },
  { tier: "Developing", range: "60–69%", mix: 40 },
  { tier: "Foundational", range: "below 60%", mix: 24 },
];
const bandColor = (mix: number) =>
  mix === 100 ? SELF : `color-mix(in oklab, ${SELF} ${mix}%, var(--card))`;

/** Students by mastery band: one bar, segments split by a 2px gap, with a legend of counts. */
function MasteryStrip({
  analytics,
}: {
  analytics: Pick<
    InstitutionalAnalytics,
    "mastery_distribution" | "mastery_percentages"
  >;
}) {
  const total = BANDS.reduce(
    (n, b) => n + (analytics.mastery_distribution[b.tier] ?? 0),
    0,
  );
  if (total === 0) return null;
  return (
    <div className="mt-5 border-t border-border/60 pt-4">
      <div className="mb-2 flex items-baseline justify-between gap-2">
        <p className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          Mastery bands
        </p>
        <p className="text-xs text-muted-foreground tabular-nums">
          {plural(total, "student")} assessed
        </p>
      </div>
      <div
        className="flex h-2.5 gap-[2px] overflow-hidden rounded-full"
        role="img"
        aria-label={BANDS.map(
          (b) => `${b.tier}: ${analytics.mastery_distribution[b.tier] ?? 0}`,
        ).join(", ")}
      >
        {BANDS.map((b) => {
          const count = analytics.mastery_distribution[b.tier] ?? 0;
          return count > 0 ? (
            <span
              key={b.tier}
              className="h-full first:rounded-l-full last:rounded-r-full"
              style={{ flexGrow: count, background: bandColor(b.mix) }}
              title={`${b.tier} · ${count}`}
            />
          ) : null;
        })}
      </div>
      <ul className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-5">
        {BANDS.map((b) => (
          <li key={b.tier} className="flex min-w-0 items-start gap-2">
            <span
              className="mt-1 h-2.5 w-2.5 shrink-0 rounded-sm"
              style={{ background: bandColor(b.mix) }}
              aria-hidden
            />
            <span className="min-w-0">
              <span className="block truncate text-xs font-medium">
                {b.tier}
              </span>
              <span className="block text-[11px] text-muted-foreground tabular-nums">
                {analytics.mastery_distribution[b.tier] ?? 0} ·{" "}
                {analytics.mastery_percentages[b.tier] ?? 0}%
              </span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Which of the school's figures the account's grants open. */
export interface SchoolCardAccess {
  students: boolean;
  staff: boolean;
  attendance: boolean;
  results: boolean;
}

const EVERY_CARD: SchoolCardAccess = {
  students: true,
  staff: true,
  attendance: true,
  results: true,
};

/**
 * The school's day and standing, all live: each card only for an account
 * whose grants open it, as the server only builds those.
 */
export function AdminDashboard({
  q,
  show = EVERY_CARD,
}: {
  q: SchoolCards;
  show?: SchoolCardAccess;
}) {
  const {
    studentStats,
    staffStats,
    attendanceStats,
    sections,
    atRisk,
    report,
    analytics,
  } = q;
  const sectionRows = sections.data?.sections ?? [];
  const markedSections = sectionRows.filter((s) => s.is_marked).length;
  const totalSections = sectionRows.length;
  const unmarked = totalSections - markedSections;

  return (
    <div className="space-y-6">
      {/* Headline figures */}
      <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
        {show.students && (
          <KpiCard
            to="/students"
            icon={GraduationCap}
            tone="info"
            label="Active Students"
            loading={studentStats.isPending}
            error={studentStats.isError}
            value={studentStats.data?.active.toLocaleString()}
            pill={
              studentStats.data && studentStats.data.unplaced > 0 ? (
                <StatusPill tone="warning">
                  {studentStats.data.unplaced} unplaced
                </StatusPill>
              ) : undefined
            }
            sub={
              studentStats.data &&
              `${studentStats.data.total.toLocaleString()} enrolled records`
            }
          />
        )}
        {show.staff && (
          <KpiCard
            to="/staff"
            icon={Users}
            tone="warning"
            label="Faculty & Staff"
            loading={staffStats.isPending}
            error={staffStats.isError}
            value={staffStats.data?.active.toLocaleString()}
            pill={
              staffStats.data && staffStats.data.on_leave > 0 ? (
                <StatusPill tone="neutral">
                  {staffStats.data.on_leave} on leave
                </StatusPill>
              ) : undefined
            }
            sub={
              staffStats.data &&
              `${plural(staffStats.data.active_teachers, "teacher")} · ${staffStats.data.covered_sections}/${staffStats.data.active_sections} sections staffed`
            }
          />
        )}
        {show.attendance && (
          <KpiCard
            to="/attendance"
            icon={CalendarCheck}
            tone="success"
            label="Attendance Today"
            loading={attendanceStats.isPending || sections.isPending}
            error={attendanceStats.isError}
            value={
              attendanceStats.data?.attendance_rate !== null &&
              attendanceStats.data?.attendance_rate !== undefined
                ? `${attendanceStats.data.attendance_rate}%`
                : "—"
            }
            pill={
              totalSections > 0 ? (
                unmarked > 0 ? (
                  <StatusPill tone="warning">{unmarked} unmarked</StatusPill>
                ) : (
                  <StatusPill tone="success" icon={CheckCircle2}>
                    All marked
                  </StatusPill>
                )
              ) : undefined
            }
            visual={
              attendanceStats.data?.attendance_rate !== null &&
              attendanceStats.data?.attendance_rate !== undefined ? (
                <Meter
                  value={attendanceStats.data.attendance_rate}
                  tone={attendanceTone(attendanceStats.data.attendance_rate)}
                  label="Attendance rate today"
                />
              ) : undefined
            }
            sub={
              attendanceStats.data &&
              (sections.isError
                ? `${attendanceStats.data.absent} absent`
                : `${markedSections}/${totalSections} sections marked · ${attendanceStats.data.absent} absent`)
            }
          />
        )}
        {show.results && (
          <KpiCard
            to="/performance"
            icon={Landmark}
            tone="violet"
            label="Institutional Standing"
            loading={report.isPending}
            error={report.isError}
            value={
              report.data && report.data.assessed_students > 0
                ? `${report.data.overall_average}%`
                : "—"
            }
            pill={
              report.data?.term_name ? (
                <StatusPill tone="info" className="max-w-[10rem]">
                  {report.data.term_name}
                </StatusPill>
              ) : undefined
            }
            sub={
              report.data &&
              (report.data.assessed_students > 0
                ? `GPA ${report.data.overall_gpa.toFixed(2)} · ${report.data.passing_rate}% pass rate`
                : "No released results yet this term")
            }
          />
        )}
      </div>

      {/* Trajectory and today's register */}
      {(show.results || show.attendance) && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          {show.results && (
            <BentoCard
              className={show.attendance ? "lg:col-span-7" : "lg:col-span-12"}
              icon={LineChart}
              title="Institutional Score Trajectory"
              description={
                analytics.data
                  ? `${analytics.data.term_name} · the school's average month by month, against the top 10%`
                  : "The school's average month by month"
              }
              to="/performance"
              linkLabel="Analytics"
            >
              <QueryView
                query={analytics}
                what="the school's trajectory"
                skeleton={<ChartSkeleton />}
              >
                {(data) =>
                  data.progression_trend.length === 0 ? (
                    <EmptyFrame icon={LineChart} className="h-[260px]">
                      The trajectory traces here once results are released this
                      term.
                    </EmptyFrame>
                  ) : (
                    <>
                      <ScoreTrendChart
                        data={data.progression_trend.map((p) => ({
                          label: p.label,
                          primary: p.average_score,
                          reference: p.top_decile_score,
                        }))}
                        primaryName="School average"
                        referenceName="Top 10%"
                        caption={`School average and top 10% by month, ${data.term_name}`}
                      />
                      <MasteryStrip analytics={data} />
                    </>
                  )
                }
              </QueryView>
            </BentoCard>
          )}

          {show.attendance && (
            <BentoCard
              className={show.results ? "lg:col-span-5" : "lg:col-span-12"}
              icon={Activity}
              title="Today's Section Attendance"
              description={
                sections.data
                  ? `${sections.data.term.name} · homeroom register`
                  : "Homeroom register"
              }
              to="/attendance"
              linkLabel="Register"
            >
              <QueryView query={sections} what="today's register">
                {(data) =>
                  data.sections.length === 0 ? (
                    <EmptyFrame icon={Layers}>
                      No sections in the current term yet.
                    </EmptyFrame>
                  ) : (
                    <div className="flex h-full flex-col">
                      <div className="mb-4 rounded-xl bg-muted/50 p-3">
                        <div className="mb-2 flex items-baseline justify-between text-sm">
                          <span className="font-medium">
                            <span className="tabular-nums">
                              {markedSections}
                            </span>{" "}
                            of{" "}
                            <span className="tabular-nums">
                              {totalSections}
                            </span>{" "}
                            sections marked
                          </span>
                          <span className="text-xs text-muted-foreground tabular-nums">
                            {Math.round((markedSections / totalSections) * 100)}
                            %
                          </span>
                        </div>
                        <Meter
                          value={(markedSections / totalSections) * 100}
                          tone={unmarked === 0 ? "success" : "series"}
                          label="Sections marked today"
                        />
                      </div>
                      <SectionAttendanceList
                        sections={data.sections}
                        className="max-h-[340px] overflow-y-auto pr-1"
                      />
                    </div>
                  )
                }
              </QueryView>
            </BentoCard>
          )}
        </div>
      )}

      {/* Watchlist and cohorts */}
      {(show.results || show.attendance) && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          {show.attendance && (
            <BentoCard
              className={show.results ? "lg:col-span-6" : "lg:col-span-12"}
              icon={AlertTriangle}
              title="Chronic Absence Watchlist"
              description={
                atRisk.data
                  ? `${atRisk.data.term.name} · ${plural(atRisk.data.total, "student")} below the threshold`
                  : "Students below the attendance threshold"
              }
              to="/attendance"
              linkLabel="All alerts"
            >
              <QueryView query={atRisk} what="the absence watchlist">
                {(data) =>
                  data.students.length === 0 ? (
                    <EmptyFrame icon={CheckCircle2}>
                      No students below threshold — attendance is healthy.
                    </EmptyFrame>
                  ) : (
                    <ul className="divide-y divide-border/60">
                      {data.students.map((s) => (
                        <li
                          key={s.student_id}
                          className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0"
                        >
                          <Initials name={s.full_name} />
                          <div className="min-w-0 flex-1">
                            <p className="truncate text-sm font-medium">
                              {s.full_name}
                            </p>
                            <p className="truncate text-xs text-muted-foreground tabular-nums">
                              {s.class_name} · {s.absent_days} of{" "}
                              {plural(s.total_days, "day")} absent
                            </p>
                          </div>
                          <StatusPill
                            tone={
                              attendanceTone(s.attendance_percentage) ===
                              "destructive"
                                ? "destructive"
                                : "warning"
                            }
                            className="tabular-nums"
                          >
                            {s.attendance_percentage}%
                          </StatusPill>
                        </li>
                      ))}
                    </ul>
                  )
                }
              </QueryView>
            </BentoCard>
          )}

          {show.results && (
            <BentoCard
              className={show.attendance ? "lg:col-span-6" : "lg:col-span-12"}
              icon={Layers}
              title="Grade Cohort Breakdown"
              description={
                report.data
                  ? `${report.data.term_name} · average, GPA and students assessed by grade`
                  : "Average, GPA and students assessed by grade"
              }
              to="/results"
              linkLabel="School report"
            >
              <QueryView query={report} what="the grade cohorts">
                {(data) => {
                  // Grades with students placed in them, lowest level first
                  const grades = data.grades;
                  return grades.length === 0 ? (
                    <EmptyFrame icon={Layers}>
                      Grade cohorts appear once students are placed and results
                      released.
                    </EmptyFrame>
                  ) : (
                    <ul className="space-y-3.5">
                      {grades.map((g) => (
                        <li key={g.grade_id} className="space-y-1.5">
                          <div className="flex items-center justify-between gap-3">
                            <div className="min-w-0">
                              <p className="truncate text-sm font-medium">
                                {g.grade_name}
                              </p>
                              <p className="text-xs text-muted-foreground tabular-nums">
                                {g.assessed_count}/{g.student_count} assessed
                                {g.assessed_count > 0
                                  ? ` · ${g.passing_rate}% passing`
                                  : ""}
                              </p>
                            </div>
                            <div className="flex shrink-0 items-center gap-2">
                              <span className="text-sm font-semibold tabular-nums">
                                {g.assessed_count > 0
                                  ? `${g.average_score}%`
                                  : "—"}
                              </span>
                              {g.assessed_count > 0 && (
                                <span className="rounded-md border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold tabular-nums">
                                  GPA {g.gpa.toFixed(2)}
                                </span>
                              )}
                            </div>
                          </div>
                          <Meter
                            value={g.assessed_count > 0 ? g.average_score : 0}
                            label={`${g.grade_name} average`}
                          />
                        </li>
                      ))}
                    </ul>
                  );
                }}
              </QueryView>
            </BentoCard>
          )}
        </div>
      )}
    </div>
  );
}

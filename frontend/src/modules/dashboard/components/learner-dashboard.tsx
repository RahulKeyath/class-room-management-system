import {
  Award,
  CalendarCheck,
  CalendarDays,
  ClipboardList,
  Coffee,
  LineChart,
  Medal,
  Sparkles,
  Target,
  TrendingDown,
  TrendingUp,
} from "lucide-react";

import type {
  DashboardPerformance,
  DashboardReportCard,
  MasteryTier,
  StudentTestItem,
} from "@/lib/api";
import { SELF } from "@/modules/gradebook/components/chart-theme";
import { GradePill } from "@/modules/gradebook/components/report-card";
import { formatDate, formatMarks } from "@/modules/gradebook/lib";
import {
  attendanceTone,
  classPercentile,
  learnerAverage,
  noClassesMessage,
  ordinal,
  orderedSlots,
  plural,
} from "../lib";
import type { LearnerCards } from "../use-dashboard-data";
import { ScoreTrendChart } from "./dashboard-charts";
import {
  BentoCard,
  ChartSkeleton,
  EmptyFrame,
  ErrorFrame,
  KpiCard,
  ListSkeleton,
  Meter,
  QueryView,
  StatusPill,
  TimelineRow,
  type PillTone,
} from "./dashboard-primitives";

// Each card opens the page on the account's own (or its ward's) view, not
// the faculty one an account that also teaches would open on
const SELF_VIEW = { scope: "self" } as const;

const TIERS: MasteryTier[] = [
  "Foundational",
  "Developing",
  "Proficient",
  "Advanced",
  "Mastery",
];

/** The five mastery bands as a ladder, filled up to the subject's, with its name. */
function TierLadder({ tier }: { tier: MasteryTier }) {
  const reached = TIERS.indexOf(tier);
  return (
    <span className="inline-flex items-center gap-1.5" title={`${tier} band`}>
      <span className="flex gap-0.5" aria-hidden>
        {TIERS.map((t, i) => (
          <span
            key={t}
            className="h-1.5 w-2.5 rounded-full"
            style={{
              background:
                i <= reached
                  ? SELF
                  : `color-mix(in oklab, ${SELF} 18%, transparent)`,
            }}
          />
        ))}
      </span>
      <span className="text-[11px] font-medium text-muted-foreground">
        {tier}
      </span>
    </span>
  );
}

function TestOutcome({ test }: { test: StudentTestItem }) {
  switch (test.evaluation_status) {
    case "graded":
      return (
        <div className="flex shrink-0 items-center gap-2">
          <div className="text-right">
            <p className="text-sm font-semibold tabular-nums">
              {test.percentage !== undefined ? `${test.percentage}%` : "—"}
            </p>
            {test.marks_obtained !== undefined && (
              <p className="text-[11px] text-muted-foreground tabular-nums">
                {formatMarks(test.marks_obtained)}/
                {formatMarks(test.total_marks)}
              </p>
            )}
          </div>
          <GradePill grade={test.grade} />
        </div>
      );
    case "absent":
      return (
        <div className="flex shrink-0 items-center gap-2">
          <StatusPill tone="destructive">Absent</StatusPill>
          <GradePill grade={test.grade} />
        </div>
      );
    case "excused":
      return <StatusPill tone="info">Excused</StatusPill>;
    case "pending":
      return <StatusPill tone="neutral">Pending</StatusPill>;
    case "upcoming":
      return <StatusPill tone="info">Upcoming</StatusPill>;
  }
}

interface MasteryRow {
  id: number;
  name: string;
  score: number;
  tier?: MasteryTier;
  grade: string;
}

/**
 * Subjects by score: the analytics' mastery bands, with the report card's
 * grade letters. Both arrive as the learner's best graded subjects.
 */
function masteryRows(
  analytics: DashboardPerformance | undefined,
  card: DashboardReportCard | undefined,
): MasteryRow[] {
  const grades = new Map(
    card?.subjects.map((s) => [s.course_id, s.grade]) ?? [],
  );
  const rows: MasteryRow[] = analytics?.subject_insights.length
    ? analytics.subject_insights.map((s) => ({
        id: s.course_id,
        name: s.subject,
        score: s.score,
        tier: s.mastery_tier,
        grade: grades.get(s.course_id) ?? "",
      }))
    : (card?.subjects ?? []).map((s) => ({
        id: s.course_id,
        name: s.course_name,
        score: s.percentage,
        grade: s.grade,
      }));
  return rows.sort((a, b) => b.score - a.score).slice(0, 6);
}

/** Students and parents: one learner's attendance, standing, tests and day. */
export function LearnerDashboard({
  q,
  isParent,
}: {
  q: LearnerCards;
  isParent: boolean;
}) {
  const { attendance, reportCard, analytics, testFeed, myDay } = q;
  const att = attendance.data;
  const card = reportCard.data;
  const perf = analytics.data;
  const feed = testFeed.data?.summary;

  // Percentile only from a real rank; otherwise the overall average, never an invented one
  const percentile = classPercentile(card);
  const growth =
    perf && perf.growth_months >= 2
      ? {
          value: perf.growth_velocity,
          tone: (perf.growth_velocity > 0
            ? "success"
            : perf.growth_velocity < 0
              ? "destructive"
              : "neutral") as PillTone,
        }
      : null;
  // "0%" is a real average (an unexcused absence scores zero); "—" is none yet
  const average = learnerAverage(perf, card);

  const day = myDay.data;
  const slots = day ? orderedSlots(day) : [];
  const whose = isParent ? "your ward's" : "your";

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
        <KpiCard
          to="/attendance"
          search={SELF_VIEW}
          icon={CalendarCheck}
          tone="success"
          label={isParent ? "Ward Attendance" : "Attendance Rate"}
          loading={attendance.isPending}
          error={attendance.isError}
          dimmed={attendance.isPlaceholderData}
          value={
            att?.attendance_rate !== null && att?.attendance_rate !== undefined
              ? `${att.attendance_rate}%`
              : "—"
          }
          visual={
            att?.attendance_rate !== null &&
            att?.attendance_rate !== undefined ? (
              <Meter
                value={att.attendance_rate}
                tone={attendanceTone(att.attendance_rate)}
                label="Attendance rate"
              />
            ) : undefined
          }
          sub={
            att &&
            `${att.streak}-day streak · ${att.present} present, ${att.absent} absent`
          }
        />

        <KpiCard
          to="/results"
          search={SELF_VIEW}
          icon={Medal}
          tone="violet"
          label={percentile !== null ? "Class Standing" : "Overall Average"}
          // The report card decides between a percentile and the average
          loading={
            reportCard.isPending || (reportCard.isError && analytics.isPending)
          }
          error={reportCard.isError && analytics.isError}
          dimmed={reportCard.isPlaceholderData}
          value={percentile !== null ? ordinal(percentile) : average}
          unit={percentile !== null ? "Percentile" : undefined}
          sub={
            card
              ? percentile !== null
                ? `Rank #${card.class_rank}${card.rank_tied ? " (tied)" : ""} of ${card.total_cohort} · GPA ${card.gpa.toFixed(2)}`
                : card.rank_withheld
                  ? "Rank withheld · most assessments excused"
                  : `Overall grade ${card.overall_grade || "—"} · unranked`
              : undefined
          }
        />

        <KpiCard
          to="/performance"
          search={SELF_VIEW}
          icon={Target}
          tone="info"
          label="Academic Average"
          loading={
            analytics.isPending || (analytics.isError && reportCard.isPending)
          }
          error={analytics.isError && reportCard.isError}
          dimmed={analytics.isPlaceholderData}
          value={average}
          pill={
            growth ? (
              <StatusPill
                tone={growth.tone}
                icon={growth.value < 0 ? TrendingDown : TrendingUp}
                className="tabular-nums"
              >
                {growth.value > 0 ? "+" : ""}
                {growth.value} pts/mo
              </StatusPill>
            ) : undefined
          }
          sub={
            perf?.target_milestone ||
            (card
              ? `${plural(card.subject_count, "subject")} · ${card.term_name}`
              : undefined)
          }
        />

        <KpiCard
          to="/results"
          search={SELF_VIEW}
          icon={Sparkles}
          tone="violet"
          label="Tests & Results"
          loading={testFeed.isPending}
          error={testFeed.isError}
          dimmed={testFeed.isPlaceholderData}
          highlight={(feed?.new_this_week ?? 0) > 0}
          value={
            feed
              ? feed.new_this_week > 0
                ? `${feed.new_this_week} New`
                : `${feed.graded_tests}/${feed.total_tests}`
              : undefined
          }
          unit={
            feed ? (feed.new_this_week > 0 ? "today" : "graded") : undefined
          }
          sub={
            feed &&
            `${feed.upcoming_tests} upcoming · ${feed.pending_tests} pending`
          }
        />
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <BentoCard
          className="lg:col-span-7"
          icon={LineChart}
          title="Performance Progression"
          description={
            perf
              ? `${perf.term_name} · weighted score month by month, against the best single result`
              : "Weighted score month by month"
          }
          to="/performance"
          search={SELF_VIEW}
          linkLabel="Analytics"
          dimmed={analytics.isPlaceholderData}
        >
          <QueryView
            query={analytics}
            what="the performance trend"
            skeleton={<ChartSkeleton />}
          >
            {(data) =>
              data.progression_trend.length === 0 ? (
                <EmptyFrame icon={LineChart} className="h-[260px]">
                  The trend appears once results are released this term.
                </EmptyFrame>
              ) : (
                <ScoreTrendChart
                  data={data.progression_trend.map((p) => ({
                    label: p.label,
                    primary: p.score,
                    reference: p.peak_score,
                  }))}
                  primaryName={isParent ? "Ward's score" : "Your score"}
                  referenceName="Best single result"
                  caption={`Weighted score and best single result by month, ${data.term_name}`}
                />
              )
            }
          </QueryView>
        </BentoCard>

        <BentoCard
          className="lg:col-span-5"
          icon={CalendarDays}
          title="Today's Timetable"
          description={
            day
              ? `${day.day_name}${day.section ? ` · ${day.section.class_name}` : ""}`
              : "Today's classes"
          }
          to="/timetable"
          search={SELF_VIEW}
          linkLabel="Week"
          dimmed={myDay.isPlaceholderData}
        >
          <QueryView query={myDay} what="today's timetable">
            {(data) =>
              slots.length === 0 ? (
                <EmptyFrame icon={Coffee}>
                  {noClassesMessage(data, whose)}
                </EmptyFrame>
              ) : (
                <ol className="max-h-[360px] space-y-1.5 overflow-y-auto pr-1">
                  {slots.map((s) => (
                    <TimelineRow
                      key={s.id}
                      start={s.start_time}
                      end={s.end_time}
                      title={s.course_name}
                      subtitle={s.teacher_name}
                      room={s.room_number}
                      period={s.period_name}
                      active={
                        data.is_today && s.period_id === data.active_period_id
                      }
                    />
                  ))}
                </ol>
              )
            }
          </QueryView>
        </BentoCard>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <BentoCard
          className="lg:col-span-6"
          icon={ClipboardList}
          title="Recent Published Tests"
          description={
            feed
              ? `${plural(feed.total_tests, "test")} this term · new results first`
              : "New results first, then what's coming up"
          }
          to="/results"
          search={SELF_VIEW}
          linkLabel="All tests"
          dimmed={testFeed.isPlaceholderData}
        >
          <QueryView query={testFeed} what="the test feed">
            {(data) =>
              data.tests.length === 0 ? (
                <EmptyFrame icon={ClipboardList}>
                  No tests set this term yet.
                </EmptyFrame>
              ) : (
                <ul className="divide-y divide-border/60">
                  {data.tests.map((t) => (
                    <li
                      key={t.assessment_id}
                      className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0"
                    >
                      <span className="w-14 shrink-0 truncate rounded-md border border-border bg-muted px-1.5 py-0.5 text-center font-mono text-[11px] font-semibold">
                        {t.course_code}
                      </span>
                      <div className="min-w-0 flex-1">
                        <p className="flex items-center gap-1.5">
                          <span className="truncate text-sm font-medium">
                            {t.title}
                          </span>
                          {t.is_recent && (
                            <StatusPill tone="violet" icon={Sparkles}>
                              New
                            </StatusPill>
                          )}
                        </p>
                        <p className="truncate text-xs text-muted-foreground tabular-nums">
                          {formatDate(t.assessment_date)} · {t.course_name}
                        </p>
                      </div>
                      <TestOutcome test={t} />
                    </li>
                  ))}
                </ul>
              )
            }
          </QueryView>
        </BentoCard>

        <BentoCard
          className="lg:col-span-6"
          icon={Award}
          title="Subject Mastery"
          description={
            card
              ? `${card.term_name} · subjects by weighted score`
              : "Subjects by weighted score"
          }
          to="/performance"
          search={SELF_VIEW}
          linkLabel="Insights"
          dimmed={analytics.isPlaceholderData || reportCard.isPlaceholderData}
        >
          {(() => {
            if (!perf && !card) {
              return analytics.isError && reportCard.isError ? (
                <ErrorFrame what="subject mastery" />
              ) : (
                <ListSkeleton />
              );
            }
            const rows = masteryRows(perf, card);
            return rows.length === 0 ? (
              <EmptyFrame icon={Award}>
                Subject mastery appears once results are released.
              </EmptyFrame>
            ) : (
              <ul className="space-y-3.5">
                {rows.map((r) => (
                  <li key={r.id} className="space-y-1.5">
                    <div className="flex items-center justify-between gap-3">
                      <div className="min-w-0">
                        <p className="truncate text-sm font-medium">{r.name}</p>
                        {r.tier && <TierLadder tier={r.tier} />}
                      </div>
                      <div className="flex shrink-0 items-center gap-2">
                        <span className="text-sm font-semibold tabular-nums">
                          {r.score}%
                        </span>
                        <GradePill grade={r.grade} />
                      </div>
                    </div>
                    <Meter value={r.score} label={`${r.name}: ${r.score}%`} />
                  </li>
                ))}
              </ul>
            );
          })()}
        </BentoCard>
      </div>
    </div>
  );
}

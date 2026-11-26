import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  AlertCircle,
  Award,
  NotebookPen,
  Target,
  Users,
} from "lucide-react";
import {
  Bar,
  BarChart,
  CartesianGrid,
  LabelList,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipProps,
} from "recharts";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type GradeMasterySummary,
  type InstitutionalAnalytics,
  type MasteryTier,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { FORMATS, SELF, axis } from "./chart-theme";
import { Empty, KpiCard, ModalityChart, TrajectoryChart } from "./charts";

const TIERS: { tier: MasteryTier; range: string }[] = [
  { tier: "Foundational", range: "below 60%" },
  { tier: "Developing", range: "60–69%" },
  { tier: "Proficient", range: "70–79%" },
  { tier: "Advanced", range: "80–89%" },
  { tier: "Mastery", range: "90%+" },
];

/** How many students stand in each band, one bar each in band order. */
function MasteryDistribution({ data }: { data: InstitutionalAnalytics }) {
  return (
    <div className="space-y-3">
      {TIERS.map(({ tier, range }) => {
        const n = data.mastery_distribution[tier] ?? 0;
        const share = data.mastery_percentages[tier] ?? 0;
        return (
          <div
            key={tier}
            title={`${tier} (${range}): ${n} students, ${share}%`}
          >
            <div className="flex items-baseline justify-between gap-3 text-sm">
              <span>
                <span className="font-medium">{tier}</span>
                <span className="ml-1.5 text-xs text-muted-foreground">
                  {range}
                </span>
              </span>
              <span className="tabular-nums">
                <span className="font-semibold">{n}</span>
                <span className="ml-1 text-xs text-muted-foreground">
                  ({share}%)
                </span>
              </span>
            </div>
            <div className="mt-1.5 h-2.5 overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full"
                style={{ width: `${share}%`, background: SELF }}
              />
            </div>
          </div>
        );
      })}
    </div>
  );
}

function GradeTooltip({ active, payload }: TooltipProps<number, string>) {
  if (!active || !payload?.length) return null;
  const g = payload[0].payload as GradeMasterySummary;
  return (
    <div className="rounded-lg border border-border bg-popover px-3 py-2 text-xs text-popover-foreground shadow-sm">
      <p className="font-semibold">{g.grade_name}</p>
      <p className="mt-1 tabular-nums">
        Average {g.average_score}% · {g.assessed_count} assessed
      </p>
      <p className="text-muted-foreground tabular-nums">
        {TIERS.map(
          ({ tier }) => `${tier} ${g.mastery_distribution[tier] ?? 0}`,
        ).join(" · ")}
      </p>
    </div>
  );
}

/** Each grade's mean standing, one bar per grade. */
function GradeComparison({ grades }: { grades: GradeMasterySummary[] }) {
  return (
    <ResponsiveContainer width="100%" height={280}>
      <BarChart
        data={grades}
        margin={{ top: 20, right: 8, left: -8, bottom: 0 }}
      >
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="grade_name" {...axis} tickLine={false} interval={0} />
        <YAxis
          {...axis}
          tickLine={false}
          domain={[0, 100]}
          ticks={[0, 20, 40, 60, 80, 100]}
          unit="%"
        />
        <Tooltip
          content={<GradeTooltip />}
          cursor={{ fill: "var(--muted)", opacity: 0.5 }}
        />
        <Bar
          isAnimationActive={false}
          dataKey="average_score"
          name="Average"
          fill={SELF}
          radius={[4, 4, 0, 0]}
          maxBarSize={32}
        >
          <LabelList
            dataKey="average_score"
            position="top"
            formatter={(v: number) => `${v}%`}
            fill="var(--foreground)"
            fontSize={12}
          />
        </Bar>
      </BarChart>
    </ResponsiveContainer>
  );
}

function Dashboard({ data }: { data: InstitutionalAnalytics }) {
  const formats = data.modality_breakdown;
  const top = formats[0];
  const strong =
    Math.round(
      ((data.mastery_percentages.Advanced ?? 0) +
        (data.mastery_percentages.Mastery ?? 0)) *
        10,
    ) / 10;
  const who = data.grade_id === null ? "School" : data.grade_name;
  // Only grades with someone assessed have a standing to compare
  const graded = data.grade_mastery.filter((g) => g.assessed_count > 0);

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <KpiCard
          icon={Target}
          label="Mean standing"
          value={`${data.overall_average}%`}
          sub={`${who} · ${data.term_name}`}
          accent="text-primary"
        />
        <KpiCard
          icon={Users}
          label="Students assessed"
          value={`${data.assessed_students} / ${data.total_students}`}
          sub="With published results"
          accent="text-sky-600 dark:text-sky-400"
        />
        <KpiCard
          icon={Award}
          label="Advanced or above"
          value={`${strong}%`}
          sub="Of assessed students, 80%+ overall"
          accent="text-emerald-600 dark:text-emerald-400"
        />
        <KpiCard
          icon={Activity}
          label="Study consistency"
          value={data.consistency_rating || "Calibrating baseline"}
          sub={
            data.consistency_rating
              ? `±${data.consistency_score} pts typical swing in a subject`
              : "Rated once subjects have 3 results"
          }
          accent="text-violet-600 dark:text-violet-400"
        />
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card className="border-border/60">
          <CardHeader>
            <CardTitle>Mastery Distribution</CardTitle>
            <CardDescription>
              {data.assessed_students} assessed students by the band of their
              overall percentage
            </CardDescription>
          </CardHeader>
          <CardContent>
            <MasteryDistribution data={data} />
          </CardContent>
        </Card>

        <Card className="border-border/60">
          <CardHeader>
            <CardTitle>Grade-Level Comparison</CardTitle>
            <CardDescription>
              Each grade's mean standing; hover a bar for its bands
            </CardDescription>
          </CardHeader>
          <CardContent>
            {graded.length < 2 ? (
              <Empty>
                {data.grade_id !== null
                  ? `Showing ${data.grade_name} alone; choose All grades to compare them.`
                  : "Grades are compared once more than one has published results."}
              </Empty>
            ) : (
              <GradeComparison grades={graded} />
            )}
          </CardContent>
        </Card>
      </div>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>{who} Progression</CardTitle>
          <CardDescription>
            Month by month in {data.term_name}: the mean of each student's score
            that month, and the score the top tenth reached
          </CardDescription>
        </CardHeader>
        <CardContent>
          {data.progression_trend.length === 0 ? (
            <Empty>The trend appears once results are published.</Empty>
          ) : (
            <TrajectoryChart
              trend={data.progression_trend.map((p) => ({
                label: p.label,
                score: p.average_score,
                peak_score: p.top_decile_score,
              }))}
              scoreName={`${who} average`}
              peakName="Top 10% of students"
            />
          )}
        </CardContent>
      </Card>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Assessment Format Breakdown</CardTitle>
          <CardDescription>
            {top && formats.length > 1
              ? `${data.term_name} · students do best in ${FORMATS[top.assessment_type]?.plural ?? top.assessment_type}`
              : `${data.term_name} · how students do in each kind of assessment`}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {formats.length < 2 ? (
            <Empty>
              {formats.length === 1
                ? `So far every published result is from ${FORMATS[formats[0].assessment_type]?.plural ?? formats[0].assessment_type}; formats are compared once there is a second kind.`
                : "Formats are compared once results are published."}
            </Empty>
          ) : (
            <ModalityChart formats={formats} />
          )}
        </CardContent>
      </Card>
    </div>
  );
}

/**
 * The student body (or one grade of it) against the mastery bands, grade by
 * grade, by kind of assessment and month by month. For administrators and
 * staff, before they pick a student.
 */
export function InstitutionalPerformanceDashboard({
  termId,
  gradeId,
}: {
  termId: number | undefined;
  gradeId: number | undefined;
}) {
  const { user } = useAuth();
  const analytics = useQuery({
    queryKey: [
      "gradebook",
      "institutional-analytics",
      user.institution_id,
      termId,
      gradeId,
    ],
    queryFn: () => api.getInstitutionalAnalytics(termId, gradeId),
  });
  if (analytics.error) {
    return (
      <Alert>
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>No school analytics to show</AlertTitle>
        <AlertDescription>{apiErrorMessage(analytics.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!analytics.data) {
    return (
      <div className="space-y-4">
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-80 w-full rounded-xl" />
      </div>
    );
  }
  if (analytics.data.assessed_students === 0) {
    return (
      <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-border py-16 text-center">
        <NotebookPen className="h-8 w-8 text-muted-foreground" />
        <p className="text-sm font-medium">No published results yet</p>
        <p className="max-w-sm text-sm text-muted-foreground">
          School analytics fill in as teachers publish results in{" "}
          {analytics.data.term_name}. Search for a student to see their own.
        </p>
      </div>
    );
  }
  return <Dashboard data={analytics.data} />;
}

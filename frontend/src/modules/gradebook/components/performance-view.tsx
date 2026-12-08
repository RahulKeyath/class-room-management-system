import { useEffect, useState, type ReactNode } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import {
  Activity,
  AlertCircle,
  CheckCircle2,
  GraduationCap,
  Info,
  Layers,
  ListChecks,
  Lock,
  MinusCircle,
  Target,
  TrendingDown,
  TrendingUp,
  Users,
  type LucideIcon,
} from "lucide-react";
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  ComposedChart,
  LabelList,
  Legend,
  Line,
  PolarAngleAxis,
  PolarGrid,
  PolarRadiusAxis,
  Radar,
  RadarChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipProps,
} from "recharts";

import { AccessUnavailableNotice } from "@/components/route-guard";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  api,
  apiErrorMessage,
  type AssessmentType,
  type GradebookScope,
  type MasteryTier,
  type ModalityPerformance,
  type PerformanceAnalytics,
  type PersonalTrendPoint,
  type SubjectSelfInsight,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  isClassTeacherOnly,
  isNotYourChild,
  learnerKeys,
  typeLabel,
} from "../lib";
import { useScopeParam, useStudentParam, useWardParam } from "../student-param";
import {
  AdminStudentFilter,
  SelectedStudentBanner,
} from "./admin-student-filter";
import { InstitutionalPerformanceDashboard } from "./institutional-performance";
import {
  FORMATS,
  REFERENCE,
  SELF,
  SURFACE,
  formatTitle,
  legendStyle,
  legendText,
  tooltipStyle,
} from "./chart-theme";
import { Empty, KpiCard, ModalityChart, TrajectoryChart } from "./charts";
import { StudentPicker, TermSelect, WardSelect } from "./pickers";

const TIERS: MasteryTier[] = [
  "Foundational",
  "Developing",
  "Proficient",
  "Advanced",
  "Mastery",
];
// Where each band above Foundational starts
const BAND_FLOORS = [60, 70, 80, 90];

// "+8.0 pts to Mastery"; at Mastery, the distance to a full 100%
function milestoneText(s: SubjectSelfInsight) {
  if (s.mastery_tier === "Mastery") {
    return s.points_to_next_tier > 0
      ? `+${s.points_to_next_tier.toFixed(1)} pts to 100% Peak Mastery`
      : "Peak Mastery Achieved (100%)";
  }
  return `+${s.points_to_next_tier.toFixed(1)} pts to ${s.target_next_tier}`;
}

/** The five mastery bands as a ladder, filled up to the student's. */
function BandLadder({ tier }: { tier: MasteryTier }) {
  const reached = TIERS.indexOf(tier);
  return (
    <div className="flex items-center gap-2">
      <span className="flex gap-0.5" aria-hidden>
        {TIERS.map((t, i) => (
          <span
            key={t}
            className="h-1.5 w-3 rounded-full"
            style={{
              background:
                i <= reached
                  ? SELF
                  : `color-mix(in oklab, ${SELF} 20%, transparent)`,
            }}
          />
        ))}
      </span>
      <span className="text-sm">{tier}</span>
    </div>
  );
}

// Attendance a student keeps up in a subject, as an icon and a label (never colour alone)
function engagement(rate: number) {
  if (rate >= 90)
    return {
      label: "High engagement",
      icon: CheckCircle2,
      tone: "text-success",
    };
  if (rate >= 75)
    return {
      label: "Steady engagement",
      icon: MinusCircle,
      tone: "text-warning",
    };
  return {
    label: "Low engagement",
    icon: AlertCircle,
    tone: "text-destructive",
  };
}

function EngagementPill({ rate }: { rate: number }) {
  const e = engagement(rate);
  return (
    <span className="inline-flex items-center gap-1 rounded-full border border-border px-2 py-0.5 text-xs">
      <e.icon className={cn("h-3.5 w-3.5", e.tone)} />
      {e.label}
    </span>
  );
}

function AttendanceCell({ insight }: { insight: SubjectSelfInsight }) {
  if (insight.attendance_basis === "daily") {
    // The homeroom rate is given once, above the table
    return <span className="text-muted-foreground">Homeroom rate</span>;
  }
  if (insight.attendance_rate === null) {
    return <span className="text-muted-foreground">No records</span>;
  }
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className="tabular-nums">{insight.attendance_rate}%</span>
      <span aria-hidden className="text-muted-foreground">
        →
      </span>
      <EngagementPill rate={insight.attendance_rate} />
    </div>
  );
}

/**
 * Homeroom attendance, said once: it stands in for every subject without
 * period records, so repeating it in each row would read as separate rates.
 */
function HomeroomNote({ subjects }: { subjects: SubjectSelfInsight[] }) {
  const rate = subjects.find(
    (s) => s.attendance_basis === "daily",
  )?.attendance_rate;
  if (rate === undefined || rate === null) return null;
  const everySubject = subjects.every((s) => s.attendance_basis !== "subject");
  return (
    <div className="mb-4 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg border border-border/60 bg-muted/30 px-3 py-2 text-sm">
      <Info className="h-4 w-4 shrink-0 text-muted-foreground" />
      <span>
        Homeroom attendance{" "}
        <span className="font-medium tabular-nums">{rate}%</span>
      </span>
      <span aria-hidden className="text-muted-foreground">
        →
      </span>
      <EngagementPill rate={rate} />
      <span className="text-xs text-muted-foreground">
        {everySubject
          ? "No period-wise attendance is recorded, so this stands for every subject."
          : "Shown for the subjects without period-wise attendance."}
      </span>
    </div>
  );
}

/** Whether the subject scores are level (an all-rounder) or peak in one (a specialist). */
function balanceProfile(subjects: SubjectSelfInsight[]) {
  const scores = subjects.map((s) => s.score);
  const spread =
    Math.round((Math.max(...scores) - Math.min(...scores)) * 10) / 10;
  if (spread <= 10) {
    return `All-rounder · every subject within ${spread} pts of the others`;
  }
  const best = subjects.reduce((a, b) => (b.score > a.score ? b : a));
  return `Specialist · strongest in ${best.subject}, ${spread} pts between highest and lowest`;
}

function MasteryRadar({ subjects }: { subjects: SubjectSelfInsight[] }) {
  const data = subjects.map((s) => ({
    subject: s.subject,
    score: s.score,
    boundary: 100,
  }));
  return (
    <ResponsiveContainer width="100%" height={320}>
      <RadarChart data={data} outerRadius="72%">
        <PolarGrid stroke="var(--border)" />
        <PolarAngleAxis
          dataKey="subject"
          tick={{ fill: "var(--muted-foreground)", fontSize: 12 }}
        />
        {/* Rings every 20 points; the scale needs no labels beside the named 100% boundary */}
        <PolarRadiusAxis
          domain={[0, 100]}
          tickCount={6}
          tick={false}
          axisLine={false}
        />
        <Tooltip {...tooltipStyle} />
        <Legend wrapperStyle={legendStyle} formatter={legendText} />
        <Radar
          isAnimationActive={false}
          name="Mastery boundary (100%)"
          dataKey="boundary"
          legendType="plainline"
          stroke={REFERENCE}
          strokeWidth={1.5}
          strokeDasharray="4 4"
          fill="none"
        />
        <Radar
          isAnimationActive={false}
          name="Your score"
          dataKey="score"
          stroke={SELF}
          strokeWidth={2}
          fill={SELF}
          fillOpacity={0.15}
          dot={{ r: 4, fill: SELF, stroke: SURFACE, strokeWidth: 2 }}
        />
      </RadarChart>
    </ResponsiveContainer>
  );
}

/**
 * Each subject on a track from 0 to 100%, split at the band floors: the radar's
 * stand-in when there are too few subjects to draw a shape.
 */
function MasteryBullets({ subjects }: { subjects: SubjectSelfInsight[] }) {
  return (
    <div className="space-y-5 py-2">
      {subjects.map((s) => (
        <div key={s.course_id}>
          <div className="flex items-baseline justify-between gap-3 text-sm">
            <span className="font-medium">{s.subject}</span>
            <span>
              <span className="font-semibold tabular-nums">{s.score}%</span>
              <span className="text-muted-foreground"> · {s.mastery_tier}</span>
            </span>
          </div>
          <div
            className="relative mt-2 h-3 overflow-hidden rounded-full bg-muted"
            role="img"
            aria-label={`${s.subject}: ${s.score}%, ${s.mastery_tier} band, ${milestoneText(s)}`}
            title={`${s.subject} · ${s.score}% · ${s.mastery_tier} · ${milestoneText(s)}`}
          >
            <span
              className="absolute inset-y-0 left-0 rounded-full"
              style={{ width: `${Math.min(s.score, 100)}%`, background: SELF }}
            />
            {/* Band floors as gaps of the card's surface, through bar and track alike */}
            {BAND_FLOORS.map((f) => (
              <span
                key={f}
                className="absolute inset-y-0 w-0.5 -translate-x-1/2"
                style={{ left: `${f}%`, background: SURFACE }}
              />
            ))}
          </div>
          <p className="mt-1 text-xs text-muted-foreground tabular-nums">
            {milestoneText(s)}
          </p>
        </div>
      ))}
      <div className="relative h-4 text-[11px] text-muted-foreground tabular-nums">
        {[0, ...BAND_FLOORS, 100].map((v) => (
          <span
            key={v}
            className={cn(
              "absolute",
              v === 0
                ? ""
                : v === 100
                  ? "-translate-x-full"
                  : "-translate-x-1/2",
            )}
            style={{ left: `${v}%` }}
          >
            {v}%
          </span>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        Bands: Foundational below 60 · Developing 60 · Proficient 70 · Advanced
        80 · Mastery 90 · Peak Mastery at 100
      </p>
    </div>
  );
}

function DiagnosticsTable({ subjects }: { subjects: SubjectSelfInsight[] }) {
  // Without any subject's own records, every row would repeat the homeroom rate
  const attendance = subjects.some((s) => s.attendance_basis === "subject");
  return (
    <div className="overflow-x-auto">
      <HomeroomNote subjects={subjects} />
      <table className="w-full min-w-[720px] text-sm">
        <thead>
          <tr className="border-b border-border text-left text-xs text-muted-foreground">
            <th className="py-2 pr-4 font-medium">Subject</th>
            <th className="py-2 pr-4 font-medium">Mastery band</th>
            <th className="py-2 pr-4 text-right font-medium">Score</th>
            <th className="py-2 pr-4 font-medium">Consistency</th>
            {attendance && (
              <th className="py-2 pr-4 font-medium">Attendance</th>
            )}
            <th className="py-2 font-medium">Next milestone</th>
          </tr>
        </thead>
        <tbody>
          {subjects.map((s) => (
            <tr
              key={s.course_id}
              className="border-b border-border/50 align-top last:border-0"
            >
              <td className="py-3 pr-4">
                <p className="font-medium">{s.subject}</p>
                <p className="text-xs text-muted-foreground">{s.code}</p>
              </td>
              <td className="py-3 pr-4">
                <BandLadder tier={s.mastery_tier} />
              </td>
              <td className="py-3 pr-4 text-right font-medium tabular-nums">
                {s.score}%
              </td>
              <td className="py-3 pr-4">
                <p>{s.stability_label}</p>
                <p className="text-xs text-muted-foreground tabular-nums">
                  {s.assessments_count >= 3
                    ? `±${s.score_volatility} pts across ${s.assessments_count} results`
                    : "Rated once there are 3 results"}
                </p>
              </td>
              {attendance && (
                <td className="py-3 pr-4">
                  <AttendanceCell insight={s} />
                </td>
              )}
              <td className="py-3">
                <span
                  className={cn(
                    "tabular-nums",
                    s.points_to_next_tier === 0 && "font-medium",
                  )}
                >
                  {milestoneText(s)}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** A student measured against the mastery bands and their own record, never their classmates'. */
export function PerformanceDashboard({ data }: { data: PerformanceAnalytics }) {
  const subjects = data.subject_insights;
  const formats = data.modality_breakdown;
  const trend = data.progression_trend;
  const hasResults = subjects.length > 0;
  const growing = data.growth_velocity >= 0;
  const topFormat = formats[0];
  // The months the velocity is measured over: "Sep – Nov 2026", or "" without a trend
  const span =
    data.growth_months > 1
      ? trend.slice(-data.growth_months).map((t) => t.label)
      : [];
  const [from, to] = [span[0], span[span.length - 1]];
  const spanLabel =
    !from || !to
      ? ""
      : from.slice(-4) === to.slice(-4)
        ? `${from.slice(0, -5)} – ${to}`
        : `${from} – ${to}`;

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <KpiCard
          icon={Target}
          label="Overall standing"
          value={hasResults ? `${data.overall_average}%` : "—"}
          sub={
            <span className="inline-flex rounded-full border border-border px-2 py-0.5">
              {data.term_name}
            </span>
          }
          accent="text-primary"
        />
        <KpiCard
          icon={
            data.growth_velocity > 0
              ? TrendingUp
              : data.growth_velocity < 0
                ? TrendingDown
                : MinusCircle
          }
          label="Growth velocity"
          value={
            data.growth_months > 1
              ? `${data.growth_velocity > 0 ? "+" : ""}${data.growth_velocity} pts/mo`
              : "—"
          }
          sub={
            spanLabel
              ? `Trend across ${spanLabel}`
              : "Needs results in two months"
          }
          accent={
            data.growth_velocity === 0
              ? "text-muted-foreground"
              : growing
                ? "text-emerald-600 dark:text-emerald-400"
                : "text-rose-600 dark:text-rose-400"
          }
        />
        <KpiCard
          icon={Activity}
          label="Study consistency"
          value={data.consistency_rating || "Calibrating baseline"}
          sub={
            data.consistency_rating
              ? `±${data.consistency_score} pts typical swing`
              : "Rated once a subject has 3 results"
          }
          accent="text-sky-600 dark:text-sky-400"
        />
        <KpiCard
          icon={Layers}
          label="Best performance in"
          value={data.top_modality ? formatTitle(data.top_modality) : "—"}
          sub={
            topFormat
              ? `${data.top_modality_score}% avg · ${topFormat.learning_style}`
              : "No results yet"
          }
          accent="text-violet-600 dark:text-violet-400"
        />
      </div>

      {data.target_milestone && (
        <div className="flex items-center gap-3 rounded-xl border border-border/60 bg-card px-5 py-3">
          <Target className="h-4 w-4 shrink-0 text-primary" />
          <p className="text-sm">
            <span className="text-muted-foreground">Next milestone: </span>
            <span className="font-medium">{data.target_milestone}</span>
          </p>
        </div>
      )}

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Personal Growth Trajectory</CardTitle>
          <CardDescription>
            Your weighted score month by month in {data.term_name}, against your
            own best single result
          </CardDescription>
        </CardHeader>
        <CardContent>
          {trend.length === 0 ? (
            <Empty>The trajectory appears once assessments are graded.</Empty>
          ) : (
            <TrajectoryChart trend={trend} />
          )}
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Card className="border-border/60">
          <CardHeader>
            <CardTitle>Assessment Format Diagnostic</CardTitle>
            <CardDescription>
              {topFormat && formats.length > 1
                ? `${data.term_name} · strongest in ${FORMATS[topFormat.assessment_type]?.plural ?? topFormat.assessment_type}, the mark of a ${topFormat.learning_style}`
                : `${data.term_name} · how you do in each kind of assessment`}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {formats.length < 2 ? (
              <Empty>
                {formats.length === 1
                  ? `So far every result is from ${FORMATS[formats[0].assessment_type]?.plural ?? formats[0].assessment_type}; formats are compared once there is a second kind.`
                  : "Formats are compared once assessments are graded this term."}
              </Empty>
            ) : (
              <ModalityChart formats={formats} />
            )}
          </CardContent>
        </Card>

        <Card className="border-border/60">
          <CardHeader>
            <CardTitle>Subject Mastery Balance</CardTitle>
            <CardDescription>
              {subjects.length >= 3
                ? balanceProfile(subjects)
                : "Each subject against the mastery bands, up to a full 100%"}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {subjects.length === 0 ? (
              <Empty>
                Subjects appear here once their results are published.
              </Empty>
            ) : subjects.length < 3 ? (
              <MasteryBullets subjects={subjects} />
            ) : (
              <MasteryRadar subjects={subjects} />
            )}
          </CardContent>
        </Card>
      </div>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Self-Reflective Diagnostics</CardTitle>
          <CardDescription>
            Where each subject stands, how steady it is, how often you attend,
            and the next band to reach
          </CardDescription>
        </CardHeader>
        <CardContent>
          {!hasResults ? (
            <p className="text-sm text-muted-foreground">
              No graded subjects yet.
            </p>
          ) : (
            <DiagnosticsTable subjects={subjects} />
          )}
        </CardContent>
      </Card>
    </div>
  );
}

/**
 * What a subject teacher sees in place of a student's analytics, which span
 * every course: why, and the way to the results they may see.
 */
function ClassTeacherOnly({
  termId,
  studentId,
}: {
  termId: number | undefined;
  studentId: number | undefined;
}) {
  const { user } = useAuth();
  const navigate = useNavigate();
  // The feed of their own courses, which they may see, names the student
  const feed = useQuery({
    queryKey: learnerKeys.testFeed(
      user.institution_id,
      termId,
      studentId,
      undefined,
    ),
    queryFn: () =>
      api.getStudentTestFeed({ term_id: termId, student_id: studentId }),
  });
  const name = feed.data?.student_name;
  return (
    <Card className="border-border/60">
      <CardContent className="flex flex-col items-center gap-3 px-6 py-14 text-center">
        <div className="flex h-12 w-12 items-center justify-center rounded-full bg-muted">
          <Lock className="h-6 w-6 text-muted-foreground" />
        </div>
        <h2 className="text-lg font-semibold">Class Teacher Access Required</h2>
        <p className="max-w-xl text-sm text-muted-foreground">
          Comprehensive 360° performance analytics, growth velocity and mastery
          balance span every course in the curriculum and are reserved for{" "}
          {name ? `${name}'s` : "the student's"} class teacher and school
          administrators.
        </p>
        <Button
          variant="outline"
          className="mt-2"
          onClick={() =>
            // The faculty look-up, on /results' student results tab
            navigate({
              to: "/results",
              search: { student_id: studentId, scope: undefined },
            })
          }
        >
          <ListChecks className="mr-2 h-4 w-4" />
          View {name ? `${name}'s` : "Student's"} Test Results in Your Courses
        </Button>
      </CardContent>
    </Card>
  );
}

function AnalyticsPanel({
  termId,
  studentId,
  scope,
}: {
  termId: number | undefined;
  studentId: number | undefined;
  /** "self": the account's own (or its ward's), even when it also grades */
  scope?: GradebookScope;
}) {
  const { user } = useAuth();
  const analytics = useQuery({
    queryKey: learnerKeys.performance(
      user.institution_id,
      termId,
      studentId,
      scope,
    ),
    queryFn: () => api.getPerformanceAnalytics(termId, studentId, scope),
    // A refusal stands; retrying it would only delay the explanation
    retry: (failures, err) => !isClassTeacherOnly(err) && failures < 3,
  });
  if (analytics.error && isClassTeacherOnly(analytics.error)) {
    return <ClassTeacherOnly termId={termId} studentId={studentId} />;
  }
  if (analytics.error) {
    return (
      <Alert>
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>No analytics to show</AlertTitle>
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
  return <PerformanceDashboard data={analytics.data} />;
}

/** Performance analytics for whoever is signed in, by what their role grants. */
export function PerformanceManager() {
  const { user, can } = useAuth();
  const [termId, setTermId] = useState<number | undefined>();
  const [gradeId, setGradeId] = useState<number | undefined>();
  // Checked here too, so an account the route would turn away calls nothing,
  // even when this is mounted directly
  const canGrade = can({ any: ["academics.grades", "gradebook.oversight"] });
  const hasSelf = can("gradebook.self");
  // A grader's chosen student, and apart from it a guardian's chosen ward
  // (the server ignores the ward for a student, who always sees their own).
  // Only for an account that does not grade can ?student_id= be a ward: an
  // older link's.
  const [studentId, setStudentId] = useStudentParam();
  const [wardId, setWardId] = useWardParam({
    allowLegacyStudentParam: !canGrade,
  });
  // An account that both grades and has self-service switches between the
  // two, in ?scope=self so a reload or a learner dashboard's link lands on
  // its own; the permissions decide, the choice only picks between what they
  // allow
  const [scopeParam, setScopeParam] = useScopeParam();
  const activeMode =
    canGrade && hasSelf
      ? scopeParam === "self"
        ? "self"
        : "faculty"
      : canGrade
        ? "faculty"
        : "self";
  const isFaculty = canGrade && activeMode === "faculty";
  const isLearner = hasSelf && activeMode === "self";
  const seesSchool = isFaculty && can("gradebook.oversight");
  // Read as a learner's even by an account that also grades
  const scope: GradebookScope | undefined =
    isLearner && canGrade ? "self" : undefined;
  // The ward and the faculty look-up each keep their own parameter, so
  // switching leaves both as they were
  const switchMode = (next: string) =>
    void setScopeParam(next === "self" ? "self" : undefined);

  // For guardians, the response names the wards to switch between
  const own = useQuery({
    queryKey: learnerKeys.performance(
      user.institution_id,
      termId,
      wardId,
      scope,
    ),
    queryFn: () => api.getPerformanceAnalytics(termId, wardId, scope),
    enabled: isLearner,
    // The children stay listed while the next one's analytics load
    placeholderData: keepPreviousData,
  });
  // Shares its cache with the panel below; names the student chosen
  const chosen = useQuery({
    queryKey: learnerKeys.performance(user.institution_id, termId, studentId),
    queryFn: () => api.getPerformanceAnalytics(termId, studentId),
    enabled: seesSchool && studentId !== undefined,
  });
  // Only a child who is not theirs (a stale link) falls back to the first;
  // any other failure leaves the choice alone
  useEffect(() => {
    if (isLearner && wardId !== undefined && isNotYourChild(own.error))
      setWardId(undefined);
  }, [isLearner, wardId, own.error, setWardId]);

  if (!isFaculty && !isLearner)
    return <AccessUnavailableNotice title="Performance" />;
  // A query switched off keeps its last data as a placeholder: only the
  // learner view reads it
  const ownData = isLearner ? own.data : undefined;

  return (
    <div className="space-y-6">
      {canGrade && hasSelf && (
        <Tabs value={activeMode} onValueChange={switchMode}>
          <TabsList className="w-full sm:w-auto">
            <TabsTrigger value="faculty" className="gap-1.5">
              <Users className="h-4 w-4" />
              {can("gradebook.oversight")
                ? "School / Student Analytics"
                : "Student Analytics"}
            </TabsTrigger>
            <TabsTrigger value="self" className="gap-1.5">
              <GraduationCap className="h-4 w-4" />
              My / Ward Analytics
            </TabsTrigger>
          </TabsList>
        </Tabs>
      )}
      {/* Administrators' filters need a row of their own */}
      <div
        className={cn(
          "flex flex-col gap-3",
          !seesSchool && "lg:flex-row lg:items-end lg:justify-between",
        )}
      >
        <div>
          <h1 className="text-2xl font-semibold">Performance Analytics</h1>
          <p className="text-sm text-muted-foreground">
            {ownData
              ? `${ownData.student_name}${ownData.class_name ? ` · ${ownData.class_name}` : ""} · measured against your own record`
              : seesSchool && studentId === undefined
                ? "The school's mastery, grade by grade, by kind of assessment and month by month; find a student to see their own"
                : isFaculty
                  ? "Follow any student's growth, strengths and mastery against their own record"
                  : "Your growth, strengths and mastery, measured against your own record"}
          </p>
        </div>
        <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
          {ownData && ownData.wards && ownData.wards.length > 0 && (
            <WardSelect
              wards={ownData.wards}
              value={wardId ?? ownData.student_id}
              onChange={setWardId}
            />
          )}
          {seesSchool ? (
            <>
              <TermSelect value={termId} onChange={setTermId} />
              <AdminStudentFilter
                termId={termId}
                gradeId={gradeId}
                onGradeChange={setGradeId}
                studentId={studentId}
                studentName={chosen.data?.student_name}
                onStudentChange={setStudentId}
              />
            </>
          ) : (
            <>
              {isFaculty && (
                <StudentPicker
                  termId={termId}
                  studentId={studentId}
                  onStudentChange={setStudentId}
                />
              )}
              <TermSelect value={termId} onChange={setTermId} />
            </>
          )}
        </div>
      </div>
      {isLearner ? (
        <AnalyticsPanel termId={termId} studentId={wardId} scope={scope} />
      ) : seesSchool && studentId === undefined ? (
        <InstitutionalPerformanceDashboard termId={termId} gradeId={gradeId} />
      ) : isFaculty && studentId === undefined ? (
        <p className="rounded-2xl border border-dashed border-border py-16 text-center text-sm text-muted-foreground">
          Choose a section and student to see their analytics.
        </p>
      ) : (
        <>
          {seesSchool && (
            <SelectedStudentBanner
              name={chosen.data?.student_name}
              onClear={() => setStudentId(undefined)}
              clearLabel="View School Analytics"
            />
          )}
          <AnalyticsPanel termId={termId} studentId={studentId} />
        </>
      )}
    </div>
  );
}

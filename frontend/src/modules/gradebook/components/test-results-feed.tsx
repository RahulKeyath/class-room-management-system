import { useState, type ReactNode } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CalendarClock,
  CheckCircle2,
  ClipboardCheck,
  EyeOff,
  FilterX,
  Gauge,
  Hourglass,
  Info,
  NotebookPen,
  Search,
  ShieldCheck,
  Sparkles,
  XCircle,
  type LucideIcon,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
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
  api,
  apiErrorMessage,
  type GradebookScope,
  type StudentTestFeedResponse,
  type StudentTestItem,
  type TestFeedFilter,
  type TestFeedSummary,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  EXCUSED_HINT,
  deriveGrade,
  formatDate,
  formatMarks,
  formatPct,
  learnerKeys,
  typeLabel,
} from "../lib";
import { useSchool } from "../use-school";
import { GradePill } from "./report-card";

type FeedTab = "all" | TestFeedFilter;

const TABS: {
  value: FeedTab;
  label: string;
  icon?: LucideIcon;
  count: (s: TestFeedSummary) => number;
}[] = [
  { value: "all", label: "All tests", count: (s) => s.total_tests },
  {
    value: "recent",
    label: "New results",
    icon: Sparkles,
    count: (s) => s.new_this_week,
  },
  { value: "graded", label: "Graded", count: (s) => s.graded_tests },
  {
    value: "pending",
    label: "Pending evaluation",
    count: (s) => s.pending_tests,
  },
  { value: "absent", label: "Absent", count: (s) => s.absent_tests },
  { value: "excused", label: "Excused", count: (s) => s.excused_tests },
  { value: "upcoming", label: "Upcoming", count: (s) => s.upcoming_tests },
];

function inTab(test: StudentTestItem, tab: FeedTab) {
  if (tab === "all") return true;
  if (tab === "recent") return test.is_recent;
  return test.evaluation_status === tab;
}

// "Nov 22" from an RFC 3339 time
function shortDate(iso: string) {
  return new Date(iso).toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
  });
}

// Whole days from today to a "YYYY-MM-DD" date
function daysUntil(iso: string) {
  const [y, m, d] = iso.split("-").map(Number);
  const now = new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  return Math.round(
    (new Date(y, m - 1, d).getTime() - today.getTime()) / 864e5,
  );
}

function StatTile({
  icon: Icon,
  label,
  value,
  sub,
  highlight,
}: {
  icon: LucideIcon;
  label: string;
  value: ReactNode;
  sub: string;
  highlight?: boolean;
}) {
  return (
    <Card
      className={cn(
        "border-border/60",
        highlight && "border-violet-500/50 ring-2 ring-violet-500/15",
      )}
    >
      <CardContent className="p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="text-sm text-muted-foreground">{label}</p>
            <div className="mt-1 flex items-center gap-2 text-xl font-semibold">
              {value}
            </div>
            <p className="mt-1 text-xs text-muted-foreground">{sub}</p>
          </div>
          <div
            className={cn(
              "flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-muted",
              highlight
                ? "text-violet-600 dark:text-violet-400"
                : "text-primary",
            )}
          >
            <Icon className="h-5 w-5" />
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

function SummaryStrip({
  summary,
  faculty,
}: {
  summary: TestFeedSummary;
  faculty: boolean;
}) {
  const held = summary.total_tests - summary.upcoming_tests;
  const avg = summary.average_score;
  return (
    <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <StatTile
        icon={ClipboardCheck}
        label="Evaluated tests"
        value={`${summary.graded_tests} / ${held}`}
        sub={`${summary.absent_tests} absent · ${summary.excused_tests} excused · ${summary.upcoming_tests} upcoming`}
      />
      <StatTile
        icon={Gauge}
        label="Average score"
        value={
          avg === undefined ? (
            "—"
          ) : (
            <>
              {avg}%
              <GradePill grade={deriveGrade(avg, 100)} />
            </>
          )
        }
        sub="Graded tests, a missed one scoring zero; excused ones left out"
      />
      <StatTile
        icon={Sparkles}
        label="New today"
        value={summary.new_this_week}
        sub="Results published within the last 24 hours"
        highlight={summary.new_this_week > 0}
      />
      <StatTile
        icon={Hourglass}
        label="Pending evaluation"
        value={summary.pending_tests}
        sub={
          faculty
            ? "Tests held, marks not yet entered"
            : "Tests held, results not yet published"
        }
      />
    </div>
  );
}

function NewBadge() {
  return (
    <span className="inline-flex items-center gap-1 rounded-full border border-violet-500/40 bg-violet-500/10 px-2 py-0.5 text-xs font-medium text-violet-700 shadow-[0_0_12px] shadow-violet-500/25 dark:text-violet-300">
      <Sparkles className="h-3.5 w-3.5" />
      New result
    </span>
  );
}

// Faculty see results before they are released; students do not, yet
function UnreleasedBadge() {
  return (
    <span
      className="inline-flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs text-muted-foreground"
      title="Students and parents see this test as grading in progress until the results are published"
    >
      <EyeOff className="h-3.5 w-3.5" />
      Not yet published to the student
    </span>
  );
}

function StatusBlock({ test }: { test: StudentTestItem }) {
  switch (test.evaluation_status) {
    case "graded":
      return (
        <div className="flex flex-wrap items-center gap-2">
          <span className="rounded-lg bg-muted px-2.5 py-1 text-sm font-semibold tabular-nums">
            {formatMarks(test.marks_obtained ?? 0)} /{" "}
            {formatMarks(test.total_marks)}
            <span className="ml-1 font-normal text-muted-foreground">
              ({test.percentage}%)
            </span>
          </span>
          <GradePill grade={test.grade} />
          {test.passed ? (
            <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-xs font-medium text-emerald-800 dark:text-emerald-300">
              <CheckCircle2 className="h-3.5 w-3.5" />
              Passed
            </span>
          ) : (
            <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/10 px-2 py-0.5 text-xs font-medium text-rose-800 dark:text-rose-300">
              <AlertCircle className="h-3.5 w-3.5" />
              Below pass mark ({formatMarks(test.passing_marks)})
            </span>
          )}
        </div>
      );
    case "pending":
      return (
        <p className="inline-flex items-start gap-1.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-sm text-amber-900 dark:text-amber-200">
          <Hourglass className="mt-0.5 h-4 w-4 shrink-0" />
          {test.results_released ? (
            <span>
              <span className="font-medium">Evaluation in progress</span>
              <span className="text-amber-800/80 dark:text-amber-200/80">
                {" "}
                · marks not yet entered by the teacher
              </span>
            </span>
          ) : (
            <span>
              <span className="font-medium">Grading in progress</span>
              <span className="text-amber-800/80 dark:text-amber-200/80">
                {" "}
                · results will appear once published
              </span>
            </span>
          )}
        </p>
      );
    case "excused":
      return (
        <p
          className="inline-flex items-center gap-1.5 rounded-lg border border-dashed border-sky-500/40 bg-sky-500/10 px-2.5 py-1.5 text-sm text-sky-800 dark:text-sky-200"
          title={EXCUSED_HINT}
        >
          <ShieldCheck className="h-4 w-4 shrink-0" />
          <span>
            <span className="font-medium">Excused absence</span>
            <span className="opacity-80"> · not counted against the grade</span>
          </span>
        </p>
      );
    case "absent":
      return (
        <p className="inline-flex items-center gap-1.5 rounded-lg border border-rose-500/20 bg-rose-500/5 px-2.5 py-1.5 text-sm text-rose-800 dark:text-rose-300">
          <XCircle className="h-4 w-4 shrink-0" />
          Marked absent on test day · counts as zero
        </p>
      );
    case "upcoming": {
      const days = daysUntil(test.assessment_date);
      return (
        <p className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-muted/50 px-2.5 py-1.5 text-sm text-muted-foreground">
          <CalendarClock className="h-4 w-4 shrink-0" />
          {/* The server's today and the browser's can differ across a time zone */}
          {days <= 0
            ? "Scheduled for today"
            : days === 1
              ? "Coming up tomorrow"
              : `Coming up in ${days} days`}
        </p>
      );
    }
  }
}

function TestCard({ test }: { test: StudentTestItem }) {
  const recorded =
    test.evaluation_status === "graded" ||
    test.evaluation_status === "absent" ||
    test.evaluation_status === "excused";
  // "Graded by Sarah Jenkins on Nov 22"
  const by = recorded
    ? `${test.evaluation_status === "graded" ? "Graded" : "Recorded"}${
        test.graded_by_name ? ` by ${test.graded_by_name}` : ""
      }${test.graded_at ? ` on ${shortDate(test.graded_at)}` : ""}`
    : "";
  return (
    <article
      className={cn(
        "flex flex-col rounded-xl border border-border/60 bg-card p-4 shadow-sm",
        test.is_recent && "border-violet-500/50 ring-2 ring-violet-500/15",
      )}
    >
      <header className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{test.course_name}</span>
        <span className="rounded border border-border px-1.5 font-mono text-[11px] text-muted-foreground">
          {test.course_code}
        </span>
        <span className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
          {typeLabel(test.assessment_type)}
        </span>
        {test.is_recent && <NewBadge />}
        {!test.results_released &&
          (test.evaluation_status === "graded" ||
            test.evaluation_status === "absent" ||
            test.evaluation_status === "excused") && <UnreleasedBadge />}
      </header>
      <h3 className="mt-2 text-base font-semibold">{test.title}</h3>
      <p className="text-xs text-muted-foreground">
        {test.evaluation_status === "upcoming" ? "Scheduled for" : "Taken on"}{" "}
        {formatDate(test.assessment_date)} · weight {test.weight_percentage}%
      </p>
      <div className="mt-3">
        <StatusBlock test={test} />
      </div>
      {test.remarks ? (
        <figure className="mt-3 rounded-lg border-l-2 border-primary/40 bg-muted/40 px-3 py-2">
          <blockquote className="text-sm italic">“{test.remarks}”</blockquote>
          {by && (
            <figcaption className="mt-1 text-xs text-muted-foreground">
              — {by}
            </figcaption>
          )}
        </figure>
      ) : (
        by && <p className="mt-3 text-xs text-muted-foreground">{by}</p>
      )}
    </article>
  );
}

// One word for a test's standing, for the printed table
function printStatus(t: StudentTestItem) {
  switch (t.evaluation_status) {
    case "graded":
      return `${t.passed ? "Passed" : "Below pass"}${t.results_released ? "" : " (unpublished)"}`;
    case "absent":
      return "Absent";
    case "excused":
      return "Excused absence";
    case "pending":
      return t.results_released ? "Awaiting marks" : "Grading in progress";
    case "upcoming":
      return "Upcoming";
  }
}

// "Pending evaluation", as the status filter reads
const tabLabel = (tab: FeedTab) => TABS.find((t) => t.value === tab)?.label;

/** The printed feed's letterhead: who, which term and which tests. */
function StudentTestPrintHeader({
  feed,
  filters,
}: {
  feed: StudentTestFeedResponse;
  filters: string;
}) {
  const school = useSchool();
  return (
    <header className="hidden border-b border-border pb-3 print:block">
      <p className="text-xs uppercase tracking-wide text-muted-foreground">
        {school ? `${school.name} · ${school.campus}` : "Student results"}
      </p>
      <h1 className="mt-1 text-xl font-semibold">Individual test results</h1>
      <p className="mt-1 text-sm">
        {feed.student_name} · {feed.admission_number}
        {feed.class_name ? ` · ${feed.class_name}` : ""} · {feed.term_name}
      </p>
      <p className="mt-1 text-xs text-muted-foreground">
        {filters} · printed{" "}
        {new Date().toLocaleDateString("en-US", {
          day: "numeric",
          month: "short",
          year: "numeric",
        })}
      </p>
    </header>
  );
}

/** The tests as one compact table, which is all that prints. */
function PrintTable({
  tests,
  summary,
}: {
  tests: StudentTestItem[];
  summary: TestFeedSummary;
}) {
  return (
    <div className="hidden print:block">
      <p className="my-3 text-sm">
        Evaluated {summary.graded_tests} of{" "}
        {summary.total_tests - summary.upcoming_tests} held · average{" "}
        {formatPct(summary.average_score)} · {summary.absent_tests} absent ·{" "}
        {summary.excused_tests} excused · {summary.pending_tests} pending ·{" "}
        {summary.upcoming_tests} upcoming
      </p>
      <table className="w-full border-collapse text-xs">
        <thead>
          <tr className="border-b border-foreground/40 text-left">
            <th className="py-1 pr-2 font-semibold">Date</th>
            <th className="py-1 pr-2 font-semibold">Course</th>
            <th className="py-1 pr-2 font-semibold">Assessment</th>
            <th className="py-1 pr-2 text-right font-semibold">Weight</th>
            <th className="py-1 pr-2 text-right font-semibold">Score</th>
            <th className="py-1 pr-2 font-semibold">Grade</th>
            <th className="py-1 pr-2 font-semibold">Status</th>
            <th className="py-1 font-semibold">Remarks</th>
          </tr>
        </thead>
        <tbody>
          {tests.map((t) => (
            <tr
              key={t.assessment_id}
              className="break-inside-avoid border-b border-border align-top"
            >
              <td className="whitespace-nowrap py-1 pr-2">
                {formatDate(t.assessment_date)}
              </td>
              <td className="py-1 pr-2">
                {t.course_name}{" "}
                <span className="font-mono text-[10px]">{t.course_code}</span>
              </td>
              <td className="py-1 pr-2">
                {t.title}
                <span className="text-muted-foreground">
                  {" "}
                  · {typeLabel(t.assessment_type)}
                </span>
              </td>
              <td className="py-1 pr-2 text-right tabular-nums">
                {t.weight_percentage}%
              </td>
              <td className="whitespace-nowrap py-1 pr-2 text-right tabular-nums">
                {t.marks_obtained !== undefined
                  ? `${formatMarks(t.marks_obtained)} / ${formatMarks(t.total_marks)} (${t.percentage}%)`
                  : "—"}
              </td>
              <td className="py-1 pr-2 font-mono">{t.grade || "—"}</td>
              <td className="py-1 pr-2">{printStatus(t)}</td>
              <td className="py-1 italic">{t.remarks || ""}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function TestGrid({ tests }: { tests: StudentTestItem[] }) {
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      {tests.map((t) => (
        <TestCard key={t.assessment_id} test={t} />
      ))}
    </div>
  );
}

/**
 * A student's tests in a term, newest first: their marks, what is still being
 * evaluated, what they missed and what is coming up. Key it by term and
 * student, so its filters start afresh for each. Printing it prints the tests
 * shown, as a table under a letterhead.
 */
export function TestResultsFeed({
  termId,
  studentId,
  scope,
}: {
  termId: number | undefined;
  studentId: number | undefined;
  /** "self": the account's own (or its ward's), even when it also grades */
  scope?: GradebookScope;
}) {
  const { user, can } = useAuth();
  const [courseId, setCourseId] = useState<number | undefined>();
  const [tab, setTab] = useState<FeedTab>("all");
  const [search, setSearch] = useState("");

  const feedKey = (course: number | undefined) =>
    learnerKeys.testFeed(user.institution_id, termId, studentId, course, scope);
  // Every course's tests: the course choices, and the feed until a course is chosen
  const everyCourse = useQuery({
    queryKey: feedKey(undefined),
    queryFn: () =>
      api.getStudentTestFeed({ term_id: termId, student_id: studentId, scope }),
  });
  const oneCourse = useQuery({
    queryKey: feedKey(courseId),
    queryFn: () =>
      api.getStudentTestFeed({
        term_id: termId,
        student_id: studentId,
        course_id: courseId,
        scope,
      }),
    enabled: courseId !== undefined,
    placeholderData: keepPreviousData,
  });
  const feed = courseId === undefined ? everyCourse : oneCourse;
  // Graders see results as soon as they are recorded; learners (and anyone
  // reading their own, in self scope) once released
  const faculty =
    scope !== "self" &&
    can({ any: ["academics.grades", "gradebook.oversight"] });

  if (feed.error) {
    return (
      <Alert>
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>No test results to show</AlertTitle>
        <AlertDescription>{apiErrorMessage(feed.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!feed.data) {
    return (
      <div className="space-y-4">
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-24 rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-10 w-full rounded-lg" />
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-44 rounded-xl" />
          ))}
        </div>
      </div>
    );
  }

  const { summary, tests, term_name } = feed.data;
  const courses = [
    ...new Map(
      (everyCourse.data?.tests ?? []).map((t) => [
        t.course_id,
        { id: t.course_id, name: t.course_name },
      ]),
    ).values(),
  ].sort((a, b) => a.name.localeCompare(b.name));

  const query = search.trim().toLowerCase();
  const shown = tests.filter(
    (t) =>
      inTab(t, tab) &&
      (!query ||
        `${t.title} ${t.course_name} ${t.course_code}`
          .toLowerCase()
          .includes(query)),
  );
  // Results newest first, then what is coming up, soonest first
  const held = shown.filter((t) => t.evaluation_status !== "upcoming");
  const upcoming = shown
    .filter((t) => t.evaluation_status === "upcoming")
    .reverse();
  const filtered = tab !== "all" || query !== "" || courseId !== undefined;
  const clearFilters = () => {
    setTab("all");
    setSearch("");
    setCourseId(undefined);
  };
  // "All courses · All tests", as printed
  const filterLine = [
    courses.find((c) => c.id === courseId)?.name ?? "All courses",
    tabLabel(tab),
    query && `matching “${search.trim()}”`,
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <div
      className={cn(
        "print-area space-y-6 transition-opacity",
        feed.isPlaceholderData && "opacity-60",
      )}
    >
      <StudentTestPrintHeader feed={feed.data} filters={filterLine} />
      {feed.data.access === "subject" && (
        <p className="no-print flex items-start gap-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
          <Info className="mt-0.5 h-4 w-4 shrink-0" />
          Showing only the courses you teach {feed.data.student_name}; choose
          another term to see their earlier results in them. Their full report
          card and analytics are for their class teacher.
        </p>
      )}
      <div className="print:hidden">
        <SummaryStrip summary={summary} faculty={faculty} />
      </div>

      <div className="no-print space-y-3">
        <div className="flex flex-col gap-2 sm:flex-row">
          <Select
            value={courseId !== undefined ? String(courseId) : "all"}
            onValueChange={(v) =>
              setCourseId(v === "all" ? undefined : Number(v))
            }
          >
            <SelectTrigger className="w-full sm:w-56" aria-label="Course">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All courses</SelectItem>
              {courses.map((c) => (
                <SelectItem key={c.id} value={String(c.id)}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <div className="relative flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search tests or courses"
              aria-label="Search tests or courses"
              className="pl-8"
            />
          </div>
        </div>
        <div
          className="flex flex-wrap gap-2"
          role="group"
          aria-label="Filter by status"
        >
          {TABS.map((t) => (
            <button
              key={t.value}
              type="button"
              aria-pressed={tab === t.value}
              onClick={() => setTab(t.value)}
              className={cn(
                "inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-sm transition-colors",
                tab === t.value
                  ? "border-primary bg-primary text-primary-foreground"
                  : "border-border bg-card text-muted-foreground hover:bg-muted",
              )}
            >
              {t.icon && <t.icon className="h-3.5 w-3.5" />}
              {t.label}
              <span className="tabular-nums opacity-80">
                {t.count(summary)}
              </span>
            </button>
          ))}
        </div>
      </div>

      <PrintTable tests={[...held, ...upcoming]} summary={summary} />
      {shown.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-border py-12 text-center print:hidden">
          <NotebookPen className="h-8 w-8 text-muted-foreground" />
          {filtered ? (
            <>
              <p className="text-sm font-medium">No tests match</p>
              <Button variant="outline" size="sm" onClick={clearFilters}>
                <FilterX className="mr-2 h-4 w-4" />
                Clear filters
              </Button>
            </>
          ) : (
            <>
              <p className="text-sm font-medium">No tests yet</p>
              <p className="max-w-sm text-sm text-muted-foreground">
                Tests appear here as soon as teachers set them in {term_name}.
              </p>
            </>
          )}
        </div>
      ) : (
        <div className="space-y-6 print:hidden">
          {held.length > 0 && <TestGrid tests={held} />}
          {upcoming.length > 0 && (
            <section className="space-y-3">
              {held.length > 0 && (
                <h2 className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                  <CalendarClock className="h-4 w-4" />
                  Coming up
                </h2>
              )}
              <TestGrid tests={upcoming} />
            </section>
          )}
        </div>
      )}
    </div>
  );
}

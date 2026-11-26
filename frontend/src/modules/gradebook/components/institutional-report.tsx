import { Fragment, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  ChevronDown,
  ChevronRight,
  NotebookPen,
  School,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, apiErrorMessage, type InstitutionalReportCard } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { GRADE_SCALE, formatPct, institutionalReportKey } from "../lib";
import { useSchool } from "../use-school";
import { GradePill } from "./report-card";

// The report card's tallies, for the whole school
const BANDS = [
  { label: "Distinction (A+ / A)", grades: ["A+", "A"] },
  { label: "First class (B+ / B)", grades: ["B+", "B"] },
  { label: "Pass (C)", grades: ["C"] },
  { label: "Below pass (F)", grades: ["F"] },
];

function BannerStat({ label, value }: { label: string; value: string }) {
  return (
    <div
      className="rounded-lg px-4 py-3"
      style={{ background: "oklch(1 0 0 / 10%)" }}
    >
      <p className="text-[11px] leading-none opacity-70">{label}</p>
      <p className="mt-1 text-lg font-semibold leading-tight tabular-nums">
        {value}
      </p>
    </div>
  );
}

function ScoreBar({ value }: { value: number }) {
  return (
    <div className="flex items-center gap-2">
      <Progress value={value} className="h-2" />
      <span className="w-12 shrink-0 text-right text-xs tabular-nums text-muted-foreground">
        {value}%
      </span>
    </div>
  );
}

function Sheet({
  report,
  expandGrade,
}: {
  report: InstitutionalReportCard;
  expandGrade: number | undefined;
}) {
  const school = useSchool();
  const [open, setOpen] = useState<Set<number>>(
    () => new Set(expandGrade !== undefined ? [expandGrade] : []),
  );
  const toggle = (id: number) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  const assessed = report.assessed_students;
  // Grades nobody is enrolled in would only be rows of dashes
  const grades = report.grades.filter((g) => g.student_count > 0);
  const emptyGrades = report.grades.length - grades.length;
  const tally = (grades: string[]) =>
    grades.reduce((n, g) => n + (report.grade_distribution[g] ?? 0), 0);

  return (
    <div className="print-area space-y-6">
      <header className="hidden border-b border-border pb-3 print:block">
        <p className="text-xs uppercase tracking-wide text-muted-foreground">
          {school ? `${school.name} · ${school.campus}` : "School report"}
        </p>
        <h1 className="mt-1 text-xl font-semibold">
          School performance report · {report.term_name}
        </h1>
        <p className="mt-1 text-xs text-muted-foreground">
          From published results; each student counts once, by their report card
          · printed{" "}
          {new Date().toLocaleDateString("en-US", {
            day: "numeric",
            month: "short",
            year: "numeric",
          })}
        </p>
      </header>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <div
          className="overflow-hidden rounded-xl p-6 text-primary-foreground shadow-[var(--shadow-elegant)] lg:col-span-2 print:border print:border-border print:text-foreground print:shadow-none"
          style={{ background: "var(--gradient-primary)" }}
        >
          <p className="flex items-center gap-1.5 text-sm opacity-80">
            <School className="h-4 w-4 shrink-0" />
            <span className="truncate">
              {school?.name ?? "School-wide"} · {report.term_name}
            </span>
          </p>
          <p className="mt-2 text-sm opacity-80">Mean student standing</p>
          <p className="mt-1 flex items-center gap-3 text-4xl font-semibold tabular-nums">
            {assessed > 0 ? `${report.overall_average}%` : "—"}
            {report.overall_grade && (
              <GradePill
                grade={report.overall_grade}
                className="bg-white/90 text-sm"
              />
            )}
          </p>
          <p className="mt-1 text-sm opacity-80">
            The average of every assessed student's overall percentage
          </p>
          <div className="mt-5 grid grid-cols-3 gap-3">
            <BannerStat
              label="Mean GPA"
              value={assessed > 0 ? report.overall_gpa.toFixed(2) : "—"}
            />
            <BannerStat
              label="Students assessed"
              value={`${assessed} / ${report.total_students}`}
            />
            <BannerStat
              label="Passing overall"
              value={assessed > 0 ? `${report.passing_rate}%` : "—"}
            />
          </div>
        </div>

        <Card className="border-border/60">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Overall grades</CardTitle>
            <CardDescription>
              Students by the grade of their overall percentage
            </CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="space-y-3 text-sm">
              {BANDS.map((band) => {
                const n = tally(band.grades);
                const share = assessed ? Math.round((n / assessed) * 100) : 0;
                return (
                  <div key={band.label}>
                    <div className="flex justify-between">
                      <dt className="text-muted-foreground">{band.label}</dt>
                      <dd className="font-semibold tabular-nums">
                        {n}
                        <span className="ml-1 text-xs font-normal text-muted-foreground">
                          ({share}%)
                        </span>
                      </dd>
                    </div>
                    <Progress value={share} className="mt-1 h-1.5" />
                  </div>
                );
              })}
            </dl>
          </CardContent>
        </Card>
      </div>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Grade-by-Grade Comparison</CardTitle>
          <CardDescription>
            Students as they are placed now; averages are of those with
            published results. Select a grade to compare its sections.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Grade</TableHead>
                <TableHead className="text-right">Students</TableHead>
                <TableHead className="text-right">Assessed</TableHead>
                <TableHead className="w-[200px]">Average</TableHead>
                <TableHead className="text-right">GPA</TableHead>
                <TableHead className="text-right">Passing</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {grades.map((g) => {
                const expanded = open.has(g.grade_id);
                return (
                  <Fragment key={g.grade_id}>
                    <TableRow
                      className="cursor-pointer"
                      onClick={() => toggle(g.grade_id)}
                      aria-expanded={expanded}
                    >
                      <TableCell className="font-medium">
                        <span className="flex items-center gap-1.5">
                          {expanded ? (
                            <ChevronDown className="no-print h-4 w-4 text-muted-foreground" />
                          ) : (
                            <ChevronRight className="no-print h-4 w-4 text-muted-foreground" />
                          )}
                          {g.grade_name}
                        </span>
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {g.student_count}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {g.assessed_count}
                      </TableCell>
                      <TableCell>
                        {g.assessed_count > 0 ? (
                          <ScoreBar value={g.average_score} />
                        ) : (
                          <span className="text-muted-foreground">—</span>
                        )}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {g.assessed_count > 0 ? g.gpa.toFixed(2) : "—"}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {g.assessed_count > 0 ? formatPct(g.passing_rate) : "—"}
                      </TableCell>
                    </TableRow>
                    {/* Every section prints, open or not */}
                    {g.sections.map((s) => (
                      <TableRow
                        key={`${g.grade_id}-${s.section_id}`}
                        className={cn(
                          "bg-muted/30 text-sm hover:bg-muted/30",
                          !expanded && "hidden print:table-row",
                        )}
                      >
                        <TableCell className="pl-10">
                          {s.class_name || s.section_name}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {s.student_count}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {s.assessed_count}
                        </TableCell>
                        <TableCell>
                          {s.assessed_count > 0 ? (
                            <ScoreBar value={s.average_score} />
                          ) : (
                            <span className="text-muted-foreground">—</span>
                          )}
                        </TableCell>
                        <TableCell />
                        <TableCell />
                      </TableRow>
                    ))}
                  </Fragment>
                );
              })}
            </TableBody>
          </Table>
          {emptyGrades > 0 && (
            <p className="mt-3 text-xs text-muted-foreground">
              {emptyGrades} other grade{emptyGrades === 1 ? " has" : "s have"}{" "}
              no students enrolled.
            </p>
          )}
        </CardContent>
      </Card>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Subject Benchmarks</CardTitle>
          <CardDescription>
            Each subject as its students' report cards have it: their course
            percentage, and whether it reaches the course's weighted pass mark
          </CardDescription>
        </CardHeader>
        <CardContent>
          {report.subjects.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No subject has published results yet.
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Subject</TableHead>
                  <TableHead className="text-right">Credits</TableHead>
                  <TableHead className="text-right">Students</TableHead>
                  <TableHead className="text-right">Assessments</TableHead>
                  <TableHead className="w-[200px]">Average</TableHead>
                  <TableHead className="text-right">Passing</TableHead>
                  <TableHead className="text-right">Range</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {report.subjects.map((s) => (
                  <TableRow key={s.course_id}>
                    <TableCell className="font-medium">
                      {s.course_name}
                      <span className="ml-1.5 font-mono text-xs text-muted-foreground">
                        {s.course_code}
                      </span>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {s.credits || "—"}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {s.student_count}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {s.assessment_count}
                    </TableCell>
                    <TableCell>
                      {s.student_count > 0 ? (
                        <ScoreBar value={s.average_score} />
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {s.student_count > 0 ? formatPct(s.passing_rate) : "—"}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right tabular-nums text-muted-foreground">
                      {s.student_count > 0
                        ? `${s.lowest_score}% – ${s.highest_score}%`
                        : "—"}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          <p className="mt-4 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
            <span className="font-medium">Grading scale</span>
            {GRADE_SCALE.map((g) => (
              <span key={g.grade}>
                <span className="font-mono font-semibold">{g.grade}</span>{" "}
                {g.range}
              </span>
            ))}
          </p>
        </CardContent>
      </Card>
    </div>
  );
}

/**
 * The school's results for a term, summed up from every student's report
 * card: the mean standing, grade by grade and section by section, and subject
 * by subject. For administrators and staff, before they pick a student.
 */
export function InstitutionalReportCard({
  termId,
  gradeId,
}: {
  termId: number | undefined;
  gradeId: number | undefined;
}) {
  const { user } = useAuth();
  const report = useQuery({
    queryKey: institutionalReportKey(user.institution_id, termId),
    queryFn: () => api.getInstitutionalReportCard(termId),
  });
  if (report.error) {
    return (
      <Alert>
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>No school report to show</AlertTitle>
        <AlertDescription>{apiErrorMessage(report.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!report.data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-48 w-full rounded-xl" />
        <Skeleton className="h-72 w-full rounded-xl" />
      </div>
    );
  }
  if (report.data.assessed_students === 0) {
    return (
      <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-border py-16 text-center">
        <NotebookPen className="h-8 w-8 text-muted-foreground" />
        <p className="text-sm font-medium">No published results yet</p>
        <p className="max-w-sm text-sm text-muted-foreground">
          The school report fills in as teachers publish results in{" "}
          {report.data.term_name}. Search for a student to see their own
          records.
        </p>
      </div>
    );
  }
  // Keyed by grade, so choosing one opens it
  return (
    <Sheet key={gradeId ?? "all"} report={report.data} expandGrade={gradeId} />
  );
}

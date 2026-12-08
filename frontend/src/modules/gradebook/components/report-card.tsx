import { Fragment, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  Award,
  ChevronDown,
  ChevronRight,
  Download,
  GraduationCap,
  NotebookPen,
  ShieldCheck,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import {
  api,
  apiErrorMessage,
  type GradebookScope,
  type StudentReportCard,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  EXCUSED_HINT,
  GRADE_SCALE,
  formatDate,
  formatMarks,
  gradeTone,
  learnerKeys,
  rankLabel,
  typeLabel,
} from "../lib";

export function GradePill({
  grade,
  className,
}: {
  grade: string;
  className?: string;
}) {
  if (!grade) return <span className="text-muted-foreground">—</span>;
  return (
    <span
      className={cn(
        "inline-flex min-w-9 justify-center rounded-md border px-1.5 py-0.5 font-mono text-xs font-semibold",
        gradeTone(grade),
        className,
      )}
    >
      {grade}
    </span>
  );
}

/** An excused absence: soft and dashed, never the red of an absence that counts as zero. */
export function ExcusedBadge({
  label = "Excused absence",
}: {
  label?: string;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          tabIndex={0}
          className="inline-flex items-center gap-1 rounded-full border border-dashed border-sky-500/40 bg-sky-500/10 px-2 py-0.5 text-xs font-medium text-sky-800 dark:text-sky-200"
        >
          <ShieldCheck className="h-3.5 w-3.5" />
          {label}
        </span>
      </TooltipTrigger>
      <TooltipContent>{EXCUSED_HINT}</TooltipContent>
    </Tooltip>
  );
}

/** Prints (or saves as PDF) whatever is marked .print-area on the page. */
export function DownloadReportButton({
  disabled,
  label = "Download Report",
}: {
  disabled?: boolean;
  label?: string;
}) {
  return (
    <Button
      variant="outline"
      size="sm"
      className="no-print"
      disabled={disabled}
      onClick={() => window.print()}
    >
      <Download className="mr-2 h-4 w-4" />
      {label}
    </Button>
  );
}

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

/** A student's report card for a term: the headline standing and every subject. */
export function ReportCardSheet({ card }: { card: StudentReportCard }) {
  const [open, setOpen] = useState<Set<number>>(new Set());
  const toggle = (id: number) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  // Subjects excused throughout have no standing to pass or fail
  const standing = card.subjects.filter((s) => !s.excused);
  const passed = standing.filter((s) => s.passed).length;
  const tally = (grades: string[]) =>
    card.subjects.filter((s) => grades.includes(s.grade)).length;

  return (
    <div className="print-area space-y-6">
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <div
          className="overflow-hidden rounded-xl p-6 text-primary-foreground shadow-[var(--shadow-elegant)] lg:col-span-2 print:border print:border-border print:text-foreground print:shadow-none"
          style={{ background: "var(--gradient-primary)" }}
        >
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0">
              <p className="flex items-center gap-1.5 text-sm opacity-80">
                <GraduationCap className="h-4 w-4 shrink-0" />
                <span className="truncate">
                  {card.student_name}
                  {card.class_name ? ` · ${card.class_name}` : ""} ·{" "}
                  {card.admission_number}
                </span>
              </p>
              <p className="mt-2 text-sm opacity-80">
                Overall performance · {card.term_name}
              </p>
              <p className="mt-1 text-4xl font-semibold tabular-nums">
                {card.max_marks > 0 ? `${card.percentage}%` : "—"}
              </p>
              <p className="mt-1 text-sm opacity-80 tabular-nums">
                {formatMarks(card.total_marks)} / {formatMarks(card.max_marks)}{" "}
                marks
              </p>
            </div>
            <div className="flex h-16 w-16 shrink-0 items-center justify-center rounded-full bg-white/15 backdrop-blur">
              <Award className="h-8 w-8" />
            </div>
          </div>
          <div className="mt-5 grid grid-cols-3 gap-3">
            <BannerStat label="Grade" value={card.overall_grade || "—"} />
            <BannerStat
              label="GPA"
              value={card.max_marks > 0 ? card.gpa.toFixed(2) : "—"}
            />
            <BannerStat
              label={card.rank_tied ? "Class rank (tied)" : "Class rank"}
              value={
                card.class_rank > 0
                  ? `${card.class_rank} / ${card.total_cohort}`
                  : card.rank_withheld
                    ? "Unranked"
                    : "—"
              }
            />
          </div>
        </div>

        <Card className="border-border/60">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Subjects</CardTitle>
            <CardDescription>
              {passed} of {standing.length} passed · {rankLabel(card)}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="space-y-2 text-sm">
              {[
                { label: "Distinction (A+ / A)", grades: ["A+", "A"] },
                { label: "First class (B+ / B)", grades: ["B+", "B"] },
                { label: "Pass (C)", grades: ["C"] },
                { label: "Below pass (F)", grades: ["F"] },
              ].map((row) => (
                <div key={row.label} className="flex justify-between">
                  <dt className="text-muted-foreground">{row.label}</dt>
                  <dd className="font-semibold tabular-nums">
                    {tally(row.grades)}
                  </dd>
                </div>
              ))}
            </dl>
          </CardContent>
        </Card>
      </div>

      <Card className="border-border/60">
        <CardHeader>
          <CardTitle>Subject-wise Results</CardTitle>
          <CardDescription>
            Each assessment counts by its weight; an absence counts as zero, and
            an excused absence is left out. Select a subject to see its
            assessments.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {card.subjects.length === 0 ? (
            <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-border py-12 text-center">
              <NotebookPen className="h-8 w-8 text-muted-foreground" />
              <p className="text-sm font-medium">No results yet</p>
              <p className="max-w-sm text-sm text-muted-foreground">
                Results appear here once teachers publish an assessment's
                results in {card.term_name}.
              </p>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Subject</TableHead>
                  <TableHead className="text-right">Credits</TableHead>
                  <TableHead className="text-right">Max</TableHead>
                  <TableHead className="text-right">Obtained</TableHead>
                  <TableHead className="w-[180px]">Score</TableHead>
                  <TableHead>Grade</TableHead>
                  <TableHead>Latest assessment remark</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {card.subjects.map((s) => {
                  const expanded = open.has(s.course_id);
                  return (
                    <Fragment key={s.course_id}>
                      <TableRow
                        className="cursor-pointer"
                        onClick={() => toggle(s.course_id)}
                        aria-expanded={expanded}
                      >
                        <TableCell className="font-medium">
                          <span className="flex items-center gap-1.5">
                            {expanded ? (
                              <ChevronDown className="no-print h-4 w-4 text-muted-foreground" />
                            ) : (
                              <ChevronRight className="no-print h-4 w-4 text-muted-foreground" />
                            )}
                            {s.course_name}
                            <span className="font-mono text-xs text-muted-foreground">
                              {s.course_code}
                            </span>
                          </span>
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {s.credits}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {s.excused ? "—" : formatMarks(s.total_marks)}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {s.excused ? "—" : formatMarks(s.marks_obtained)}
                        </TableCell>
                        <TableCell>
                          {s.excused ? (
                            <ExcusedBadge label="Excused throughout" />
                          ) : (
                            <div className="flex items-center gap-2">
                              <Progress value={s.percentage} className="h-2" />
                              <span className="w-12 shrink-0 text-right text-xs tabular-nums text-muted-foreground">
                                {s.percentage}%
                              </span>
                            </div>
                          )}
                        </TableCell>
                        <TableCell>
                          <GradePill grade={s.grade} />
                        </TableCell>
                        <TableCell className="max-w-[240px] text-muted-foreground">
                          {s.remarks ? (
                            <>
                              <p className="truncate italic" title={s.remarks}>
                                “{s.remarks}”
                              </p>
                              <p className="truncate text-xs">
                                on {s.remarks_assessment}
                              </p>
                            </>
                          ) : (
                            "—"
                          )}
                        </TableCell>
                      </TableRow>
                      {expanded &&
                        s.assessments.map((a) => (
                          <TableRow
                            key={a.assessment_id}
                            className="bg-muted/30 text-sm hover:bg-muted/30"
                          >
                            <TableCell className="pl-10">
                              {a.title}
                              <span className="ml-2 text-xs text-muted-foreground">
                                {typeLabel(a.assessment_type)} ·{" "}
                                {formatDate(a.assessment_date)} · weight{" "}
                                {a.weight_percentage}%
                              </span>
                            </TableCell>
                            <TableCell />
                            <TableCell className="text-right tabular-nums">
                              {formatMarks(a.total_marks)}
                            </TableCell>
                            <TableCell className="text-right tabular-nums">
                              {a.is_excused
                                ? "—"
                                : a.is_absent
                                  ? "Absent"
                                  : formatMarks(a.marks_obtained ?? 0)}
                            </TableCell>
                            <TableCell>
                              {a.is_excused && <ExcusedBadge />}
                            </TableCell>
                            <TableCell>
                              <GradePill grade={a.grade} />
                            </TableCell>
                            <TableCell className="max-w-[220px] truncate text-muted-foreground">
                              {a.remarks || "—"}
                            </TableCell>
                          </TableRow>
                        ))}
                    </Fragment>
                  );
                })}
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

/** Loads and shows a report card, with loading and error states. */
export function ReportCardPanel({
  termId,
  studentId,
  scope,
  enabled = true,
}: {
  termId: number | undefined;
  studentId: number | undefined;
  /** "self": the account's own (or its ward's), even when it also grades */
  scope?: GradebookScope;
  enabled?: boolean;
}) {
  const { user } = useAuth();
  const card = useQuery({
    queryKey: learnerKeys.reportCard(
      user.institution_id,
      termId,
      studentId,
      scope,
    ),
    queryFn: () => api.getStudentReportCard(termId, studentId, scope),
    enabled,
  });
  if (card.error) {
    return (
      <Alert>
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>No report card to show</AlertTitle>
        <AlertDescription>{apiErrorMessage(card.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!card.data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-48 w-full rounded-xl" />
        <Skeleton className="h-80 w-full rounded-xl" />
      </div>
    );
  }
  return <ReportCardSheet card={card.data} />;
}

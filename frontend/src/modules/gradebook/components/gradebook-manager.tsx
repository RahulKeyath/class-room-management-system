import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ClipboardList,
  Eye,
  EyeOff,
  FileSpreadsheet,
  MoreVertical,
  NotebookPen,
  Pencil,
  Plus,
  Send,
  Trash2,
  Undo2,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Progress } from "@/components/ui/progress";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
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
  api,
  apiErrorMessage,
  type Assessment,
  type AssessmentStatus,
  type GradebookClass,
} from "@/lib/api";
import { AccessUnavailableNotice } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  formatDate,
  formatMarks,
  formatPct,
  rosterQueryKey,
  sectionLabel,
  typeLabel,
} from "../lib";
import { CreateAssessmentDialog } from "./create-assessment-dialog";
import { EditAssessmentDialog } from "./edit-assessment-dialog";
import { MarksEntryDialog } from "./marks-entry-dialog";
import { TermSelect } from "./pickers";

// A stable empty list, so hooks depending on it do not rerun every render
const NO_SECTIONS: GradebookClass[] = [];

// Radix Select reserves the empty string, so "all" needs its own value
const ALL = "all";

function classOf(a: Assessment) {
  return a.section_id
    ? sectionLabel(a.class_name, a.section_name)
    : `${a.grade_name} · all sections`;
}

// What students and parents see of an assessment. Literal class strings so Tailwind keeps them.
const STATUS_BADGES: Record<
  AssessmentStatus,
  { label: string; hint: string; tone: string }
> = {
  draft: {
    label: "Draft",
    hint: "Hidden from students and parents",
    tone: "border-border bg-muted text-muted-foreground",
  },
  published: {
    label: "Results pending",
    hint: "On students' calendars; marks are withheld until you publish the results",
    tone: "border-amber-500/30 bg-amber-500/10 text-amber-900 dark:text-amber-200",
  },
  completed: {
    label: "Results published",
    hint: "Students and parents see their marks; they count on report cards",
    tone: "border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200",
  },
};

function StatusBadge({ status }: { status: AssessmentStatus }) {
  const badge = STATUS_BADGES[status];
  return (
    <Badge
      variant="outline"
      title={badge.hint}
      className={cn("px-1.5 py-0 text-[10px] font-medium", badge.tone)}
    >
      {badge.label}
    </Badge>
  );
}

// Every student has marks or an absence, and the results are not yet out
function readyToPublish(a: Assessment) {
  return (
    a.status !== "completed" &&
    a.student_count > 0 &&
    a.graded_count >= a.student_count
  );
}

const STATUS_TOASTS: Record<
  AssessmentStatus,
  (title: string) => [string, string]
> = {
  draft: (t) => ["Moved to draft", `${t} is hidden from students and parents.`],
  published: (t) => [
    "Results withheld",
    `${t} is on students' calendars; its marks are hidden until you publish them.`,
  ],
  completed: (t) => [
    "Results published",
    `Students and parents can now see their results for ${t}.`,
  ],
};

/**
 * Faculty set assessments for the classes they teach and open any of them as a
 * spreadsheet to enter marks. Teachers only see the courses they teach.
 */
export function GradebookManager() {
  const { can } = useAuth();
  // academics.grades manages the assessments of the courses the account
  // teaches; gradebook.oversight manages every section's, superseding it
  // school-wide (the API scopes each the same way). Checked here as well as by
  // the page, so mounting this alone never offers its write controls to an
  // account without either.
  if (!can({ any: ["academics.grades", "gradebook.oversight"] }))
    return <AccessUnavailableNotice title="Gradebook" />;
  return <GradebookWorkspace />;
}

function GradebookWorkspace() {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const institution = user.institution_id;
  const [termId, setTermId] = useState<number | undefined>();
  const [section, setSection] = useState(ALL);
  const [course, setCourse] = useState(ALL);
  const [creating, setCreating] = useState(false);
  const [openId, setOpenId] = useState<number | null>(null);
  const [editing, setEditing] = useState<Assessment | null>(null);
  // Kept after the confirmation closes, so its text stays while it fades out
  const [deleting, setDeleting] = useState<Assessment | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [publishing, setPublishing] = useState<Assessment | null>(null);
  const [confirmingPublish, setConfirmingPublish] = useState(false);

  const sectionId = section === ALL ? undefined : Number(section);
  const courseId = course === ALL ? undefined : Number(course);

  const classes = useQuery({
    queryKey: ["gradebook", "classes", institution, termId],
    queryFn: () => api.getGradebookClasses(termId),
  });
  const assessments = useQuery({
    queryKey: [
      "gradebook",
      "assessments",
      institution,
      termId,
      sectionId,
      courseId,
    ],
    queryFn: () => api.getAssessments(termId, sectionId, courseId),
  });

  const setStatus = useMutation({
    mutationFn: ({ id, status }: { id: number; status: AssessmentStatus }) =>
      api.updateAssessmentStatus(id, status),
    onSuccess: async (roster) => {
      const { id, title, status } = roster.assessment;
      queryClient.setQueryData(rosterQueryKey(institution, id), roster);
      const [message, description] = STATUS_TOASTS[status](title);
      toast.success(message, { description });
      // Feeds, report cards and analytics show only released results
      await queryClient.invalidateQueries({
        queryKey: ["gradebook"],
        predicate: (q) => q.queryKey[1] !== "roster",
      });
    },
    onError: (err) => {
      toast.error("Could not change the status", {
        description: apiErrorMessage(err),
      });
    },
  });

  const remove = useMutation({
    mutationFn: (a: Assessment) => api.deleteAssessment(a.id),
    onSuccess: async (_, a) => {
      queryClient.removeQueries({
        queryKey: rosterQueryKey(institution, a.id),
      });
      toast.success("Assessment deleted", {
        description: `${a.title} has been removed.`,
      });
      await queryClient.invalidateQueries({
        queryKey: ["gradebook", "assessments"],
      });
    },
    onError: (err) => {
      toast.error("Could not delete assessment", {
        description: apiErrorMessage(err),
      });
    },
  });

  // Only sections with a course to assess: a class teacher's own section is
  // listed for looking its students up, and may have none
  const sections = useMemo(
    () =>
      (classes.data?.sections ?? NO_SECTIONS).filter(
        (s) => s.courses.length > 0,
      ),
    [classes.data],
  );
  const assessable = useMemo(
    () => classes.data && { ...classes.data, sections },
    [classes.data, sections],
  );
  const courses = useMemo(() => {
    const pool = sectionId
      ? sections.filter((s) => s.section_id === sectionId)
      : sections;
    const seen = new Map<number, string>();
    for (const s of pool) for (const c of s.courses) seen.set(c.id, c.name);
    return [...seen].sort((a, b) => a[1].localeCompare(b[1]));
  }, [sections, sectionId]);

  const list = assessments.data?.assessments ?? [];
  const pending = list.reduce(
    (n, a) => n + Math.max(a.student_count - a.graded_count, 0),
    0,
  );
  const complete = list.filter(
    (a) => a.student_count > 0 && a.graded_count >= a.student_count,
  ).length;
  const ready = list.filter(readyToPublish).length;
  const confirmPublish = (a: Assessment) => {
    setPublishing(a);
    setConfirmingPublish(true);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
          <TermSelect
            value={termId}
            onChange={(id) => {
              setTermId(id);
              setSection(ALL);
              setCourse(ALL);
            }}
          />
          <Select
            value={section}
            onValueChange={(v) => {
              setSection(v);
              setCourse(ALL);
            }}
          >
            <SelectTrigger className="w-full sm:w-56" aria-label="Section">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All classes</SelectItem>
              {sections.map((s) => (
                <SelectItem key={s.section_id} value={String(s.section_id)}>
                  {sectionLabel(s.class_name, s.section_name)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={course} onValueChange={setCourse}>
            <SelectTrigger className="w-full sm:w-48" aria-label="Course">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All courses</SelectItem>
              {courses.map(([id, name]) => (
                <SelectItem key={id} value={String(id)}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Button
          onClick={() => setCreating(true)}
          disabled={sections.length === 0}
        >
          <Plus className="mr-2 h-4 w-4" />
          New assessment
        </Button>
      </div>

      {assessments.data && (
        <div className="flex flex-wrap gap-2 text-sm">
          <Badge variant="outline" className="gap-1.5">
            <ClipboardList className="h-3.5 w-3.5" />
            {list.length} assessment{list.length === 1 ? "" : "s"}
          </Badge>
          <Badge variant="outline">{complete} fully graded</Badge>
          <Badge variant={pending ? "secondary" : "outline"}>
            {pending} result{pending === 1 ? "" : "s"} to enter
          </Badge>
          {ready > 0 && (
            <Badge
              variant="outline"
              className="gap-1.5 border-primary/40 text-primary"
            >
              <Send className="h-3.5 w-3.5" />
              {ready} ready to publish
            </Badge>
          )}
        </div>
      )}

      {assessments.error ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Assessments unavailable</AlertTitle>
          <AlertDescription>
            {apiErrorMessage(assessments.error)}
          </AlertDescription>
        </Alert>
      ) : !assessments.data ? (
        <Skeleton className="h-80 w-full rounded-xl" />
      ) : list.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-border py-16 text-center">
          <NotebookPen className="h-8 w-8 text-muted-foreground" />
          <p className="text-sm font-medium">No assessments yet</p>
          <p className="max-w-sm text-sm text-muted-foreground">
            {sections.length
              ? "Set an exam, unit test or project to start the gradebook."
              : "Classes appear here once you teach a course in a section this term."}
          </p>
          {sections.length > 0 && (
            <Button
              variant="outline"
              size="sm"
              className="mt-2"
              onClick={() => setCreating(true)}
            >
              <Plus className="mr-2 h-4 w-4" />
              New assessment
            </Button>
          )}
        </div>
      ) : (
        <Card className="border-border/60">
          <CardContent className="p-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="pl-4">Assessment</TableHead>
                  <TableHead>Class</TableHead>
                  <TableHead>Course</TableHead>
                  <TableHead className="text-right">Out of</TableHead>
                  <TableHead className="w-[170px]">Graded</TableHead>
                  <TableHead className="text-right">Average</TableHead>
                  <TableHead className="pr-4" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {list.map((a) => {
                  const done = a.student_count
                    ? (a.graded_count / a.student_count) * 100
                    : 0;
                  return (
                    <TableRow
                      key={a.id}
                      className="cursor-pointer"
                      onClick={() => setOpenId(a.id)}
                    >
                      <TableCell className="pl-4">
                        <div className="flex items-center gap-2">
                          <p className="font-medium">{a.title}</p>
                          <StatusBadge status={a.status} />
                        </div>
                        <p className="text-xs text-muted-foreground">
                          {typeLabel(a.assessment_type)} ·{" "}
                          {formatDate(a.assessment_date)} · weight{" "}
                          {a.weight_percentage}%
                        </p>
                      </TableCell>
                      <TableCell className="text-sm">{classOf(a)}</TableCell>
                      <TableCell className="text-sm">
                        {a.course_name}
                        <span className="ml-1.5 font-mono text-xs text-muted-foreground">
                          {a.course_code}
                        </span>
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {formatMarks(a.total_marks)}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2">
                          <Progress value={done} className="h-2" />
                          <span className="w-12 shrink-0 text-right text-xs tabular-nums text-muted-foreground">
                            {a.graded_count}/{a.student_count}
                          </span>
                        </div>
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {formatPct(a.average_percentage)}
                      </TableCell>
                      <TableCell className="pr-4 text-right">
                        <div className="flex items-center justify-end gap-1">
                          {readyToPublish(a) ? (
                            <Button
                              size="sm"
                              onClick={(e) => {
                                e.stopPropagation();
                                confirmPublish(a);
                              }}
                            >
                              <Send className="mr-1.5 h-4 w-4" />
                              Publish results
                            </Button>
                          ) : (
                            <Button
                              size="sm"
                              variant={done >= 100 ? "outline" : "default"}
                              onClick={(e) => {
                                e.stopPropagation();
                                setOpenId(a.id);
                              }}
                            >
                              <FileSpreadsheet className="mr-1.5 h-4 w-4" />
                              {done >= 100 ? "Review" : "Enter marks"}
                            </Button>
                          )}
                          {/* Not modal, so a dialog opened from it is not left unclickable */}
                          <DropdownMenu modal={false}>
                            <DropdownMenuTrigger
                              asChild
                              onClick={(e) => e.stopPropagation()}
                            >
                              <Button
                                size="icon"
                                variant="ghost"
                                className="h-8 w-8"
                                aria-label={`More actions for ${a.title}`}
                              >
                                <MoreVertical className="h-4 w-4" />
                              </Button>
                            </DropdownMenuTrigger>
                            {/* Clicks inside would otherwise reach the row and open the marks sheet */}
                            <DropdownMenuContent
                              align="end"
                              className="w-56"
                              onClick={(e) => e.stopPropagation()}
                            >
                              <DropdownMenuItem
                                onSelect={() => setOpenId(a.id)}
                              >
                                <FileSpreadsheet className="h-4 w-4" />
                                Open marks sheet
                              </DropdownMenuItem>
                              <DropdownMenuItem onSelect={() => setEditing(a)}>
                                <Pencil className="h-4 w-4" />
                                Edit assessment
                              </DropdownMenuItem>
                              <DropdownMenuSeparator />
                              {a.status !== "completed" && (
                                <DropdownMenuItem
                                  disabled={!readyToPublish(a)}
                                  onSelect={() => confirmPublish(a)}
                                >
                                  <Send className="h-4 w-4" />
                                  {readyToPublish(a)
                                    ? "Publish results"
                                    : `Publish results (${Math.max(a.student_count - a.graded_count, 0)} to grade)`}
                                </DropdownMenuItem>
                              )}
                              {a.status === "draft" && (
                                <DropdownMenuItem
                                  disabled={setStatus.isPending}
                                  onSelect={() =>
                                    setStatus.mutate({
                                      id: a.id,
                                      status: "published",
                                    })
                                  }
                                >
                                  <Eye className="h-4 w-4" />
                                  Show on students' calendars
                                </DropdownMenuItem>
                              )}
                              {a.status === "completed" && (
                                <DropdownMenuItem
                                  disabled={setStatus.isPending}
                                  onSelect={() =>
                                    setStatus.mutate({
                                      id: a.id,
                                      status: "published",
                                    })
                                  }
                                >
                                  <Undo2 className="h-4 w-4" />
                                  Withdraw results
                                </DropdownMenuItem>
                              )}
                              {a.status !== "draft" && (
                                <DropdownMenuItem
                                  disabled={setStatus.isPending}
                                  onSelect={() =>
                                    setStatus.mutate({
                                      id: a.id,
                                      status: "draft",
                                    })
                                  }
                                >
                                  <EyeOff className="h-4 w-4" />
                                  Move to draft
                                </DropdownMenuItem>
                              )}
                              <DropdownMenuSeparator />
                              <DropdownMenuItem
                                className="text-destructive focus:text-destructive"
                                onSelect={() => {
                                  setDeleting(a);
                                  setConfirmingDelete(true);
                                }}
                              >
                                <Trash2 className="h-4 w-4" />
                                Delete assessment
                              </DropdownMenuItem>
                            </DropdownMenuContent>
                          </DropdownMenu>
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}

      <CreateAssessmentDialog
        open={creating}
        onOpenChange={setCreating}
        classes={assessable}
        defaultSectionId={sectionId}
        onCreated={setOpenId}
      />
      <MarksEntryDialog
        assessmentId={openId}
        open={openId !== null}
        onOpenChange={(o) => !o && setOpenId(null)}
      />
      <EditAssessmentDialog
        assessment={editing}
        onOpenChange={(o) => !o && setEditing(null)}
      />
      <AlertDialog open={confirmingDelete} onOpenChange={setConfirmingDelete}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {deleting && deleting.graded_count > 0
                ? "Clear the marks first"
                : `Delete ${deleting?.title ?? "assessment"}?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {deleting && deleting.graded_count > 0
                ? `${deleting.title} has ${deleting.graded_count} recorded result${deleting.graded_count === 1 ? "" : "s"}. To protect students' records it can only be deleted once they are cleared from the marks sheet; to hide it from students instead, move it to draft.`
                : "It has no recorded results. This cannot be undone."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>
              {deleting && deleting.graded_count > 0 ? "Close" : "Cancel"}
            </AlertDialogCancel>
            {deleting && deleting.graded_count === 0 && (
              <AlertDialogAction
                onClick={() => remove.mutate(deleting)}
                className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              >
                Delete assessment
              </AlertDialogAction>
            )}
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <AlertDialog open={confirmingPublish} onOpenChange={setConfirmingPublish}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              Publish results to students & parents?
            </AlertDialogTitle>
            <AlertDialogDescription>
              {publishing
                ? `${publishing.student_count} student${publishing.student_count === 1 ? "" : "s"} in ${classOf(publishing)} will see their marks, grade and remarks for ${publishing.title}, and the results will count on report cards, class ranks and analytics. You can still correct marks afterwards, or withdraw the results.`
                : ""}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Not yet</AlertDialogCancel>
            {publishing && (
              <AlertDialogAction
                onClick={() =>
                  setStatus.mutate({ id: publishing.id, status: "completed" })
                }
              >
                <Send className="mr-2 h-4 w-4" />
                Publish results
              </AlertDialogAction>
            )}
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

import { useEffect, useMemo, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { BarChart3, ListTree } from "lucide-react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api, apiErrorMessage } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { TermSelect } from "@/modules/gradebook/components/pickers";
import { hasBlueprint, syllabusKeys } from "../lib";
import { CurriculumEditor } from "./curriculum-editor";
import { SectionOversight } from "./section-oversight";

/**
 * Administrators set each grade's curriculum, course by course, and compare
 * how far every section has got; staff see both, read-only.
 */
export function AdminCurriculumView({ canEdit }: { canEdit: boolean }) {
  const { user } = useAuth();
  const institution = user.institution_id;
  const [termId, setTermId] = useState<number | undefined>();
  const [gradeId, setGradeId] = useState<number | undefined>();
  const [courseId, setCourseId] = useState<number | undefined>();
  const [tab, setTab] = useState("curriculum");

  const terms = useQuery({
    queryKey: ["academics", "terms", institution],
    queryFn: api.getAcademicTerms,
  });
  const grades = useQuery({
    queryKey: ["academics", "grades", institution],
    queryFn: api.getGrades,
  });
  const courses = useQuery({
    queryKey: ["courses", institution],
    queryFn: api.getCourses,
  });
  const curriculumKey = syllabusKeys.curriculum(
    institution,
    termId,
    gradeId,
    courseId,
  );
  const curriculum = useQuery({
    queryKey: curriculumKey,
    queryFn: () =>
      api.getCurriculum({
        term_id: termId,
        grade_id: gradeId,
        course_id: courseId,
      }),
    placeholderData: keepPreviousData,
  });
  const coverage = curriculum.data?.coverage;

  // Courses to choose from: the active ones, and any archived one with a blueprint here
  const courseOptions = useMemo(
    () =>
      (courses.data ?? []).filter(
        (c) => c.status === "active" || hasBlueprint(coverage, gradeId, c.id),
      ),
    [courses.data, coverage, gradeId],
  );

  // Open on the first grade and course with a blueprint, else the first of each
  useEffect(() => {
    if (gradeId !== undefined || !grades.data?.length || !coverage) return;
    setGradeId(coverage[0]?.grade_id ?? grades.data[0].id);
  }, [gradeId, grades.data, coverage]);
  useEffect(() => {
    if (gradeId === undefined || !coverage || !courseOptions.length) return;
    if (courseOptions.some((c) => c.id === courseId)) return;
    const first = coverage.find((c) => c.grade_id === gradeId)?.course_id;
    setCourseId(first ?? courseOptions[0].id);
  }, [gradeId, courseId, coverage, courseOptions]);

  const ready =
    curriculum.data?.grade?.id === gradeId &&
    curriculum.data?.course?.id === courseId &&
    gradeId !== undefined &&
    courseId !== undefined;

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold">Curriculum &amp; Syllabus</h1>
        <p className="text-sm text-muted-foreground">
          {canEdit
            ? "Set each grade's chapters once: every section follows the same plan and records its own progress."
            : "Each grade's curriculum, and how far every section has got through it."}
        </p>
      </div>

      <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
        <TermSelect value={termId} onChange={setTermId} />
        <Select
          value={gradeId !== undefined ? String(gradeId) : undefined}
          onValueChange={(v) => {
            setGradeId(Number(v));
            setCourseId(undefined);
          }}
          disabled={!grades.data?.length}
        >
          <SelectTrigger className="w-full sm:w-48" aria-label="Grade">
            <SelectValue
              placeholder={grades.data ? "No grades" : "Loading grades…"}
            />
          </SelectTrigger>
          <SelectContent>
            {grades.data?.map((g) => (
              <SelectItem key={g.id} value={String(g.id)}>
                {g.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={courseId !== undefined ? String(courseId) : undefined}
          onValueChange={(v) => setCourseId(Number(v))}
          disabled={!courseOptions.length}
        >
          <SelectTrigger className="w-full sm:w-64" aria-label="Course">
            <SelectValue
              placeholder={courses.data ? "No courses" : "Loading courses…"}
            />
          </SelectTrigger>
          <SelectContent>
            {courseOptions.map((c) => {
              const units = coverage?.find(
                (x) => x.grade_id === gradeId && x.course_id === c.id,
              )?.unit_count;
              return (
                <SelectItem key={c.id} value={String(c.id)}>
                  {c.name} · {c.code}
                  {units ? ` · ${units} chapters` : " · no curriculum yet"}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
      </div>

      {curriculum.error ? (
        <Alert variant="destructive">
          <AlertDescription>
            {apiErrorMessage(curriculum.error)}
          </AlertDescription>
        </Alert>
      ) : grades.data?.length === 0 || courses.data?.length === 0 ? (
        <Alert>
          <AlertDescription>
            Add grades (Academics) and courses (Staff &amp; Courses) before
            setting a curriculum.
          </AlertDescription>
        </Alert>
      ) : (
        <Tabs value={tab} onValueChange={setTab} className="space-y-4">
          <TabsList className="w-full sm:w-auto">
            <TabsTrigger value="curriculum" className="gap-1.5">
              <ListTree className="h-4 w-4" />
              {canEdit ? "Set Curriculum" : "Curriculum"}
            </TabsTrigger>
            <TabsTrigger value="oversight" className="gap-1.5">
              <BarChart3 className="h-4 w-4" />
              Section Oversight
            </TabsTrigger>
          </TabsList>
          <TabsContent value="curriculum">
            {ready && curriculum.data ? (
              <CurriculumEditor
                data={curriculum.data}
                queryKey={curriculumKey}
                canEdit={canEdit}
                terms={terms.data ?? []}
              />
            ) : (
              <div className="space-y-3">
                <Skeleton className="h-28 w-full rounded-xl" />
                <Skeleton className="h-64 w-full rounded-xl" />
              </div>
            )}
          </TabsContent>
          <TabsContent value="oversight">
            {gradeId !== undefined && courseId !== undefined ? (
              <SectionOversight
                termId={termId}
                gradeId={gradeId}
                courseId={courseId}
              />
            ) : (
              <Skeleton className="h-64 w-full rounded-xl" />
            )}
          </TabsContent>
        </Tabs>
      )}
    </div>
  );
}

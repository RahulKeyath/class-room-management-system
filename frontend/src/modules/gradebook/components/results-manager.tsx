import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  FileSpreadsheet,
  GraduationCap,
  ListChecks,
  Medal,
  ScrollText,
} from "lucide-react";

import { AccessUnavailableNotice } from "@/components/route-guard";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api, type GradebookScope } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { institutionalReportKey, isNotYourChild, learnerKeys } from "../lib";
import { useScopeParam, useStudentParam, useWardParam } from "../student-param";
import {
  AdminStudentFilter,
  SelectedStudentBanner,
} from "./admin-student-filter";
import { GradebookManager } from "./gradebook-manager";
import { InstitutionalReportCard } from "./institutional-report";
import { StudentPicker, TermSelect, WardSelect } from "./pickers";
import { DownloadReportButton, ReportCardPanel } from "./report-card";
import { TestResultsFeed } from "./test-results-feed";

/** The two ways of reading a student's results, as tab triggers. */
function ResultViewTabs({
  compact,
  reportCardLocked,
}: {
  compact?: boolean;
  // A subject teacher's: the report card spans courses they do not teach
  reportCardLocked?: boolean;
}) {
  return (
    <TabsList className="no-print w-full sm:w-auto">
      <TabsTrigger value="tests" className="gap-1.5">
        <ListChecks className="h-4 w-4" />
        {compact ? "Test results" : "Individual Test Results"}
      </TabsTrigger>
      <TabsTrigger
        value="report-card"
        className="gap-1.5"
        disabled={reportCardLocked}
        title={
          reportCardLocked
            ? "The full report card is for the student's class teacher"
            : undefined
        }
      >
        <ScrollText className="h-4 w-4" />
        {compact ? "Report card" : "Official Report Card"}
      </TabsTrigger>
    </TabsList>
  );
}

/** Prints the view shown: the report card, or the tests as a table. */
function PrintButton({ view, disabled }: { view: string; disabled: boolean }) {
  return (
    <DownloadReportButton
      disabled={disabled}
      label={view === "tests" ? "Download / Print Feed" : "Download Report"}
    />
  );
}

/**
 * Graders look up any student in a section they can see, and read their
 * report card or their tests one by one. Without gradebook oversight, a
 * subject teacher sees only the tests of the courses they teach the student;
 * the report card is the class teacher's. With oversight, the school's report
 * shows until a student is searched for.
 */
function FacultyReportCards() {
  const { user, can } = useAuth();
  const seesSchool = can("gradebook.oversight");
  const [termId, setTermId] = useState<number | undefined>();
  const [gradeId, setGradeId] = useState<number | undefined>();
  const [studentId, setStudentId] = useStudentParam();
  const overview = seesSchool && studentId === undefined;
  // Teachers open on the tests, which every teacher of the student may see
  const [view, setView] = useState(seesSchool ? "report-card" : "tests");

  // Shares its cache with the feed; says whether every course may be seen
  const feed = useQuery({
    queryKey: learnerKeys.testFeed(
      user.institution_id,
      termId,
      studentId,
      undefined,
    ),
    queryFn: () =>
      api.getStudentTestFeed({ term_id: termId, student_id: studentId }),
    enabled: studentId !== undefined,
  });
  const subjectOnly = feed.data?.access === "subject";
  const shown = subjectOnly ? "tests" : view;
  // Without oversight, the report card waits until the feed says it may be
  // seen, so a subject teacher never asks for one only to be refused
  const cardAllowed =
    studentId !== undefined && (seesSchool || feed.data?.access === "full");
  // Shares its cache with the report card panel; read for the print button
  const card = useQuery({
    queryKey: learnerKeys.reportCard(user.institution_id, termId, studentId),
    queryFn: () => api.getStudentReportCard(termId, studentId),
    enabled: cardAllowed && shown === "report-card",
  });
  // Shares its cache with the school report; read for the print button
  const school = useQuery({
    queryKey: institutionalReportKey(user.institution_id, termId),
    queryFn: () => api.getInstitutionalReportCard(termId),
    enabled: overview,
  });

  return (
    <Tabs value={shown} onValueChange={setView} className="space-y-4">
      <div className="no-print flex flex-col gap-2 lg:flex-row lg:items-center lg:justify-between">
        <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
          <TermSelect value={termId} onChange={setTermId} />
          {seesSchool ? (
            <AdminStudentFilter
              termId={termId}
              gradeId={gradeId}
              onGradeChange={setGradeId}
              studentId={studentId}
              studentName={feed.data?.student_name}
              onStudentChange={setStudentId}
            />
          ) : (
            <StudentPicker
              termId={termId}
              studentId={studentId}
              onStudentChange={setStudentId}
            />
          )}
        </div>
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          {overview ? (
            <DownloadReportButton disabled={!school.data?.assessed_students} />
          ) : (
            <>
              <ResultViewTabs compact reportCardLocked={subjectOnly} />
              <PrintButton
                view={shown}
                disabled={
                  shown === "report-card"
                    ? !card.data?.subjects.length
                    : !feed.data?.tests.length
                }
              />
            </>
          )}
        </div>
      </div>
      {overview ? (
        <InstitutionalReportCard termId={termId} gradeId={gradeId} />
      ) : studentId === undefined ? (
        <p className="rounded-2xl border border-dashed border-border py-16 text-center text-sm text-muted-foreground">
          Choose a section and student to see their results.
        </p>
      ) : (
        <>
          {seesSchool && (
            <SelectedStudentBanner
              name={feed.data?.student_name}
              onClear={() => setStudentId(undefined)}
              clearLabel="View School Overview"
            />
          )}
          <TabsContent value="report-card" className="mt-0">
            <ReportCardPanel
              termId={termId}
              studentId={studentId}
              enabled={cardAllowed}
            />
          </TabsContent>
          <TabsContent value="tests" className="mt-0">
            <TestResultsFeed
              key={`${termId}-${studentId}`}
              termId={termId}
              studentId={studentId}
            />
          </TabsContent>
        </>
      )}
    </Tabs>
  );
}

/**
 * A learner's own results, or a guardian's ward's: every test once its
 * results are published, and the official report card for the term. In scope
 * "self" (a tab beside the gradebook, for an account that also grades) the
 * account's own are read as a learner's, never as a faculty look-up.
 */
function LearnerResults({ scope }: { scope?: GradebookScope }) {
  const { user } = useAuth();
  const Heading = scope === "self" ? "h2" : "h1";
  const [termId, setTermId] = useState<number | undefined>();
  // A guardian's choice of ward; the server ignores it for a student, who
  // always sees their own. Beside the gradebook, ?student_id= is the student
  // faculty looked up, never a ward; for a learner alone it can only be an
  // older link's ward.
  const [wardId, setWardId] = useWardParam({
    allowLegacyStudentParam: scope !== "self",
  });
  const [view, setView] = useState("tests");

  // Both share their caches with the panels below; read here for the header,
  // the children to switch between and the print button. Either names the
  // children, so the switch stays when one fails, and while the next child's
  // results load.
  const card = useQuery({
    queryKey: learnerKeys.reportCard(
      user.institution_id,
      termId,
      wardId,
      scope,
    ),
    queryFn: () => api.getStudentReportCard(termId, wardId, scope),
    placeholderData: keepPreviousData,
  });
  const feed = useQuery({
    queryKey: learnerKeys.testFeed(
      user.institution_id,
      termId,
      wardId,
      undefined,
      scope,
    ),
    queryFn: () =>
      api.getStudentTestFeed({ term_id: termId, student_id: wardId, scope }),
    placeholderData: keepPreviousData,
  });
  const student = card.data ?? feed.data;
  const wards = card.data?.wards ?? feed.data?.wards;
  // A guardian is an account with wards, whatever its role is called
  const isParent = (wards?.length ?? 0) > 0;
  // Only a child who is not theirs (a stale link) falls back to the first;
  // any other failure leaves the choice alone
  useEffect(() => {
    if (
      wardId !== undefined &&
      (isNotYourChild(card.error) || isNotYourChild(feed.error))
    )
      setWardId(undefined);
  }, [wardId, card.error, feed.error, setWardId]);

  return (
    <Tabs value={view} onValueChange={setView} className="space-y-6">
      <div className="no-print flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
        <div>
          <Heading className="flex items-center gap-2 text-2xl font-semibold">
            <Medal className="h-6 w-6 text-primary" />
            {isParent ? "Academic Results" : "My Results"}
          </Heading>
          <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
            {student ? (
              <>
                <GraduationCap className="h-4 w-4 shrink-0" />
                {student.student_name}
                {student.class_name ? ` · ${student.class_name}` : ""} ·{" "}
                {student.term_name}
              </>
            ) : (
              "Every test once its results are published, and the term's report card"
            )}
          </p>
        </div>
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          {isParent && student && (
            <WardSelect
              wards={wards}
              value={wardId ?? student.student_id}
              onChange={setWardId}
            />
          )}
          <TermSelect value={termId} onChange={setTermId} />
          <PrintButton
            view={view}
            disabled={
              view === "report-card"
                ? card.isPlaceholderData || !card.data?.subjects.length
                : feed.isPlaceholderData || !feed.data?.tests.length
            }
          />
        </div>
      </div>
      <ResultViewTabs />
      <TabsContent value="tests" className="mt-0">
        <TestResultsFeed
          key={`${termId}-${wardId}`}
          termId={termId}
          studentId={wardId}
          scope={scope}
        />
      </TabsContent>
      <TabsContent value="report-card" className="mt-0">
        <ReportCardPanel termId={termId} studentId={wardId} scope={scope} />
      </TabsContent>
    </Tabs>
  );
}

/**
 * Results for whoever is signed in, by what their role grants: graders run
 * the gradebook and look up students' results; an account with self-service
 * sees its own (or its ward's), in a tab of its own when it also grades.
 */
export function ResultsManager() {
  const { can } = useAuth();
  const seesSchool = can("gradebook.oversight");
  // The faculty look-up only: a ward is kept apart (useWardParam)
  const [studentId] = useStudentParam();
  // ?scope=self opens the account's own (or its ward's) results, on a reload
  // or from a learner dashboard's link, as well as on picking the tab
  const [scopeParam, setScopeParam] = useScopeParam();
  // Administrators and staff open on the school's results, as does anyone
  // arriving with a student chosen (from /performance, say)
  const [facultyTab, setFacultyTab] = useState(
    seesSchool || studentId !== undefined ? "report-cards" : "gradebook",
  );

  // Checked here too, so an account the route would turn away never reaches
  // the gradebook's calls, even when this is mounted directly
  const isFaculty = can({ any: ["academics.grades", "gradebook.oversight"] });
  const hasSelf = can("gradebook.self");
  if (!isFaculty && hasSelf) return <LearnerResults />;
  if (!isFaculty) return <AccessUnavailableNotice title="Results" />;

  const tab = scopeParam === "self" && hasSelf ? "self" : facultyTab;
  // The ward and the faculty look-up each keep their own parameter, so
  // switching leaves both as they were
  const switchTab = (next: string) => {
    if (next !== "self") setFacultyTab(next);
    void setScopeParam(next === "self" ? "self" : undefined);
  };

  return (
    <div className="space-y-6">
      <div className="no-print">
        <h1 className="flex items-center gap-2 text-2xl font-semibold">
          <Medal className="h-6 w-6 text-primary" />
          Results & Gradebook
        </h1>
        <p className="text-sm text-muted-foreground">
          {!seesSchool
            ? "Set assessments for the courses you teach, enter marks, publish results and review your students' tests."
            : "The school's published results grade by grade and subject by subject, any student's records, and the assessments behind them."}
        </p>
      </div>
      <Tabs value={tab} onValueChange={switchTab} className="space-y-4">
        <TabsList className="no-print w-full sm:w-auto">
          <TabsTrigger value="gradebook" className="gap-1.5">
            <FileSpreadsheet className="h-4 w-4" />
            Assessment & Gradebook Manager
          </TabsTrigger>
          <TabsTrigger
            value="report-cards"
            className={seesSchool ? "order-first gap-1.5" : "gap-1.5"}
          >
            <ScrollText className="h-4 w-4" />
            {seesSchool ? "School & Student Results" : "Student Results"}
          </TabsTrigger>
          {hasSelf && (
            <TabsTrigger value="self" className="gap-1.5">
              <GraduationCap className="h-4 w-4" />
              My / Ward Results
            </TabsTrigger>
          )}
        </TabsList>
        <TabsContent value="gradebook" className="mt-0">
          <GradebookManager />
        </TabsContent>
        <TabsContent value="report-cards" className="mt-0">
          <FacultyReportCards />
        </TabsContent>
        {hasSelf && (
          <TabsContent value="self" className="mt-0">
            <LearnerResults scope="self" />
          </TabsContent>
        )}
      </Tabs>
    </div>
  );
}

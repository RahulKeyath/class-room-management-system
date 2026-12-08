import { useEffect, useMemo, type ReactNode } from "react";
import { Info } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import { roleLabel } from "@/lib/role-label";
import { hasCapability, type PermissionSet } from "@/lib/permissions";
import { WardSelect } from "@/modules/gradebook/components/pickers";
import { isNotYourChild } from "@/modules/gradebook/lib";
import { useWardParam } from "@/modules/gradebook/student-param";
import { featuresFor } from "../feature-catalog";
import { expectedSections, firstName, localIsoDate } from "../lib";
import {
  learnerCards,
  schoolCards,
  teacherCards,
  useDashboardSummary,
  useNow,
} from "../use-dashboard-data";
import { AdminDashboard } from "./admin-dashboard";
import {
  FeatureDock,
  FeatureSearch,
  type DockBadges,
} from "./feature-launcher";
import { LearnerDashboard } from "./learner-dashboard";
import { TeacherDashboard } from "./teacher-dashboard";

/** The banner's line, by what the account's dashboard is mostly about. */
function intro(perms: PermissionSet, guardian: boolean) {
  if (
    hasCapability(perms, "attendanceOversight") ||
    hasCapability(perms, "gradebookOversight")
  )
    return "Here's what's happening across the school today.";
  if (hasCapability(perms, "teaching"))
    return "Your classes, registers and grading queue — all in one place.";
  if (hasCapability(perms, "viewStudents") || hasCapability(perms, "viewStaff"))
    return "Campus operations and records at a glance.";
  if (guardian) return "Your ward's attendance, results and today's classes.";
  return "Stay on top of your timetable, results and progress.";
}

/** What each part of the school's figures needs, as the API builds them. */
function schoolCardAccess(perms: PermissionSet) {
  return {
    students: hasCapability(perms, "viewStudents"),
    staff: hasCapability(perms, "viewStaff"),
    attendance: hasCapability(perms, "attendanceOversight"),
    results: hasCapability(perms, "gradebookOversight"),
  };
}

function greeting(hour: number) {
  if (hour < 12) return "Good morning";
  if (hour < 17) return "Good afternoon";
  return "Good evening";
}

/** The banner: the date, a greeting, whose portal this is, and the search. */
function Hero({
  now,
  name,
  portal,
  institution,
  subtitle,
  aside,
  search,
}: {
  now: Date;
  name: string;
  portal?: string;
  institution?: string;
  subtitle: ReactNode;
  aside?: ReactNode;
  search?: ReactNode;
}) {
  const date = now.toLocaleDateString("en-US", {
    weekday: "long",
    month: "long",
    day: "numeric",
    year: "numeric",
  });
  const first = firstName(name);
  return (
    // Above the page so the search's results can overlay the cards below
    <section
      className="relative z-20 rounded-2xl p-5 text-white shadow-[var(--shadow-elegant)] sm:p-7 lg:p-8"
      style={{ background: "var(--gradient-primary)" }}
      aria-label="Welcome"
    >
      <div className="flex flex-col gap-5 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0 max-w-2xl">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-white/70">
            <span>{date}</span>
            {portal && (
              <span className="rounded-full border border-white/20 bg-white/10 px-2 py-0.5 font-medium text-white/90">
                {portal}
              </span>
            )}
            {institution && <span className="truncate">{institution}</span>}
          </div>
          <h1 className="mt-2 text-2xl font-semibold tracking-tight sm:text-3xl">
            {greeting(now.getHours())}
            {first ? `, ${first}` : ""}
          </h1>
          <div className="mt-1.5 text-sm text-white/75 sm:text-[15px]">
            {subtitle}
          </div>
        </div>
        {aside && <div className="w-full shrink-0 sm:w-auto">{aside}</div>}
      </div>

      {search && <div className="relative mt-6 max-w-2xl">{search}</div>}
    </section>
  );
}

/** A role that opens nothing the dashboard shows: say so. */
function NothingToShowNotice({ role }: { role: string }) {
  return (
    <Alert className="rounded-2xl border-border/60 bg-card">
      <Info className="h-4 w-4" />
      <AlertTitle>Nothing to show yet</AlertTitle>
      <AlertDescription>
        Your role{role ? ` “${roleLabel(role)}”` : ""} does not include any of
        the permissions the portal's pages need, so there is nothing to show
        here. Ask an administrator to grant your role the access you need.
      </AlertDescription>
    </Alert>
  );
}

/**
 * The dashboard: a welcome banner with feature search, the pages the
 * account's permissions open as tiles, and the live figures the server built
 * for them: the school's, the account's own teaching, its own (or its ward's)
 * learning, or any mix, whatever its role is called.
 */
export function DashboardHub() {
  const { user, permissions } = useAuth();
  const now = useNow();
  const todayIso = localIsoDate(now);
  const features = useMemo(() => featuresFor(permissions), [permissions]);

  // A guardian's chosen ward; the server ignores it for a student
  const [wardParam, setWardId] = useWardParam();
  const wardId = hasCapability(permissions, "gradebookSelf")
    ? wardParam
    : undefined;

  // Every card's figures, in one request; each portal reads its own
  const summary = useDashboardSummary(todayIso, wardId);
  const school = schoolCards(summary);
  const teacher = teacherCards(summary);
  const learner = learnerCards(summary);

  // Only a child who is not theirs (a stale link) falls back to the first;
  // any other failure leaves the choice alone
  const summaryError = summary.error;
  useEffect(() => {
    if (wardId !== undefined && isNotYourChild(summaryError))
      setWardId(undefined);
  }, [wardId, summaryError, setWardId]);

  // Who the learner widgets are about: the child chosen, else the one shown
  const learnerData = summary.data?.learner;
  const wards = learnerData?.wards;
  // An account is a guardian when it has wards, whatever its role is called
  const isParent = (wards?.length ?? 0) > 0;
  const shownId = wardId ?? learnerData?.active_student_id;
  const ward = wards?.find((w) => w.student_id === shownId);
  const learnerName = ward?.full_name ?? learnerData?.student_name;
  const learnerClass = ward?.class_name ?? learnerData?.class_name;

  // The parts the server built; until it answers, those the grants bring
  const expected = expectedSections(permissions);
  const shows = summary.data
    ? {
        school: !!summary.data.school,
        teacher: !!summary.data.teacher,
        learner: !!summary.data.learner,
      }
    : expected;

  // Live counts for the tiles, from the summary the dashboard already loads
  const badges: DockBadges = {};
  const atRiskCount = school.atRisk.data?.total ?? 0;
  if (shows.school && atRiskCount > 0)
    badges["at-risk"] = { label: `${atRiskCount} At-Risk`, tone: "warning" };
  if (shows.teacher && teacher.activeSession.data?.has_active_session)
    badges["live-session"] = {
      label: "Live Session",
      tone: "live",
      pulse: true,
    };
  const newResults = learner.testFeed.data?.summary.new_this_week ?? 0;
  if (shows.learner && newResults > 0)
    badges["new-results"] = { label: `${newResults} New`, tone: "violet" };

  const hasFeatures = features.modules.length + features.workflows.length > 0;
  const showsAnything = hasFeatures || summary.data?.supported !== false;
  const onlyLearner = !shows.school && !shows.teacher && !!learnerData;
  let subtitle: ReactNode = showsAnything
    ? intro(permissions, isParent)
    : "You're signed in, but your role opens nothing here yet.";
  if (onlyLearner && isParent && learnerName) {
    subtitle = (
      <>
        Viewing <span className="font-semibold text-white">{learnerName}</span>
        {learnerClass ? ` · ${learnerClass}` : ""} —{" "}
        {intro(permissions, true).toLowerCase()}
      </>
    );
  } else if (onlyLearner && learnerClass) {
    subtitle = `${learnerClass} · ${intro(permissions, false)}`;
  }

  return (
    <div className="space-y-6">
      <Hero
        now={now}
        name={user.name}
        portal={user.role ? `${roleLabel(user.role)} portal` : undefined}
        institution={user.institution?.name}
        subtitle={subtitle}
        aside={
          isParent && wards && wards.length >= 2 && shownId !== undefined ? (
            <div className="rounded-md bg-card text-card-foreground shadow-sm">
              <WardSelect wards={wards} value={shownId} onChange={setWardId} />
            </div>
          ) : undefined
        }
        search={hasFeatures ? <FeatureSearch features={features} /> : undefined}
      />

      {hasFeatures ? (
        <FeatureDock modules={features.modules} badges={badges} />
      ) : (
        <NothingToShowNotice role={user.role} />
      )}

      {shows.school && (
        <AdminDashboard q={school} show={schoolCardAccess(permissions)} />
      )}
      {shows.teacher && <TeacherDashboard q={teacher} now={now} />}
      {shows.learner && <LearnerDashboard q={learner} isParent={isParent} />}
    </div>
  );
}

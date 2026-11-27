import { useEffect, useMemo, type ReactNode } from "react";
import { Info } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import { WardSelect } from "@/modules/gradebook/components/pickers";
import { isNotYourChild } from "@/modules/gradebook/lib";
import { useStudentParam } from "@/modules/gradebook/student-param";
import { featuresFor } from "../feature-catalog";
import {
  firstName,
  isLearnerRole,
  isStandardRole,
  localIsoDate,
  seesSchool,
  type StandardRole,
} from "../lib";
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

const PORTAL: Record<StandardRole, { label: string; intro: string }> = {
  admin: {
    label: "Administrator",
    intro: "Here's what's happening across the school today.",
  },
  staff: {
    label: "Staff",
    intro: "Campus operations, records and today's register at a glance.",
  },
  teacher: {
    label: "Teacher",
    intro: "Your classes, registers and grading queue — all in one place.",
  },
  student: {
    label: "Student",
    intro: "Stay on top of your timetable, results and progress.",
  },
  parent: {
    label: "Parent",
    intro: "Your ward's attendance, results and today's classes.",
  },
};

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

/** A role the portal has no dashboard for: say so, and call nothing. */
function CustomRoleNotice({ role }: { role: string }) {
  return (
    <Alert className="rounded-2xl border-border/60 bg-card">
      <Info className="h-4 w-4" />
      <AlertTitle>No dashboard for this role yet</AlertTitle>
      <AlertDescription>
        Your account signs in with the custom role “{role}”, which has no portal
        view of its own, so there is nothing to show here. Ask an administrator
        to give your account one of the standard portal roles to see live
        figures and shortcuts.
      </AlertDescription>
    </Alert>
  );
}

/**
 * The dashboard: a welcome banner with feature search, the role's pages as
 * tiles, and the role's live figures. Everything follows the signed-in
 * account's role, never the "View as" preview, since every request runs as
 * the account.
 */
export function DashboardHub() {
  const { user } = useAuth();
  const now = useNow();
  const todayIso = localIsoDate(now);
  const role = user.role;
  const standard = isStandardRole(role);
  const features = useMemo(() => featuresFor(role), [role]);

  // A parent's chosen child; students always see their own
  const [wardParam, setWardId] = useStudentParam();
  const isParent = role === "parent";
  const wardId = isParent ? wardParam : undefined;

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
  const shownId = wardId ?? learnerData?.active_student_id;
  const ward = wards?.find((w) => w.student_id === shownId);
  const learnerName = ward?.full_name ?? learnerData?.student_name;
  const learnerClass = ward?.class_name ?? learnerData?.class_name;

  // Live counts for the tiles, from the summary the dashboard already loads
  const badges: DockBadges = {};
  const atRiskCount = school.atRisk.data?.total ?? 0;
  if (seesSchool(role) && atRiskCount > 0)
    badges["at-risk"] = { label: `${atRiskCount} At-Risk`, tone: "warning" };
  if (role === "teacher" && teacher.activeSession.data?.has_active_session)
    badges["live-session"] = {
      label: "Live Session",
      tone: "live",
      pulse: true,
    };
  const newResults = learner.testFeed.data?.summary.new_this_week ?? 0;
  if (isLearnerRole(role) && newResults > 0)
    badges["new-results"] = { label: `${newResults} New`, tone: "violet" };

  let subtitle: ReactNode = standard
    ? PORTAL[role].intro
    : "You're signed in, but your role has no dashboard yet.";
  if (isParent && learnerName) {
    subtitle = (
      <>
        Viewing <span className="font-semibold text-white">{learnerName}</span>
        {learnerClass ? ` · ${learnerClass}` : ""} —{" "}
        {PORTAL.parent.intro.toLowerCase()}
      </>
    );
  } else if (role === "student" && learnerClass) {
    subtitle = `${learnerClass} · ${PORTAL.student.intro}`;
  }

  return (
    <div className="space-y-6">
      <Hero
        now={now}
        name={user.name}
        portal={standard ? `${PORTAL[role].label} portal` : undefined}
        institution={user.institution?.name}
        subtitle={subtitle}
        aside={
          isParent && wards && wards.length >= 2 && shownId !== undefined ? (
            <div className="rounded-md bg-card text-card-foreground shadow-sm">
              <WardSelect wards={wards} value={shownId} onChange={setWardId} />
            </div>
          ) : undefined
        }
        search={
          features.modules.length + features.workflows.length > 0 ? (
            <FeatureSearch features={features} />
          ) : undefined
        }
      />

      {standard ? (
        <FeatureDock modules={features.modules} badges={badges} />
      ) : (
        <CustomRoleNotice role={role} />
      )}

      {seesSchool(role) && <AdminDashboard q={school} />}
      {role === "teacher" && <TeacherDashboard q={teacher} now={now} />}
      {isLearnerRole(role) && (
        <LearnerDashboard q={learner} isParent={isParent} />
      )}
    </div>
  );
}

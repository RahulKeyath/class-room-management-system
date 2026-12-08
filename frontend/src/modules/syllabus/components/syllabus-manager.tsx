import { BookOpen, ClipboardCheck, GraduationCap } from "lucide-react";

import { AccessUnavailableNotice } from "@/components/route-guard";
import { ViewSwitcher, type ViewOption } from "@/components/view-switcher";
import { useAuth } from "@/lib/auth-context";
import { useScopedViewChoice } from "@/modules/gradebook/student-param";
import { AdminCurriculumView } from "./admin-curriculum-view";
import { LearnerSyllabusView } from "./learner-syllabus-view";
import { TeacherSyllabusView } from "./teacher-syllabus-view";

type SyllabusView = "curriculum" | "delivery" | "self";

/**
 * The syllabus page as the account's role grants it: authoring the
 * curriculum (syllabus.manage) or overseeing it read-only (syllabus.view),
 * recording progress in the sections it teaches (syllabus.deliver), and
 * following its own (or its ward's) section's (syllabus.self). An account
 * granted more than one switches between them.
 */
export function SyllabusManager() {
  const { can } = useAuth();
  const canManage = can("syllabus.manage");
  const views: ViewOption<SyllabusView>[] = [];
  if (canManage || can("syllabus.view"))
    views.push({ value: "curriculum", label: "Curriculum", icon: BookOpen });
  if (can("syllabus.deliver"))
    views.push({
      value: "delivery",
      // With syllabus.manage the list is every class, not just one's own
      label: canManage ? "Record Progress" : "My Teaching",
      icon: ClipboardCheck,
    });
  if (can("syllabus.self"))
    views.push({
      value: "self",
      label: "My / Ward Syllabus",
      icon: GraduationCap,
    });
  // ?scope=self (a learner dashboard's link) opens the account's own
  const [view, setView] = useScopedViewChoice(
    views.map((v) => v.value),
    "self",
  );

  if (view === undefined) return <AccessUnavailableNotice title="Syllabus" />;
  const page =
    view === "curriculum" ? (
      <AdminCurriculumView canEdit={canManage} />
    ) : view === "delivery" ? (
      <TeacherSyllabusView />
    ) : (
      <LearnerSyllabusView />
    );
  if (views.length < 2) return page;
  return (
    <div className="space-y-4">
      <ViewSwitcher
        views={views}
        value={view}
        onChange={setView}
        label="Syllabus view"
      />
      {page}
    </div>
  );
}

import { RoleNotice } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { AdminCurriculumView } from "./admin-curriculum-view";
import { LearnerSyllabusView } from "./learner-syllabus-view";
import { TeacherSyllabusView } from "./teacher-syllabus-view";

/**
 * The syllabus page as each role needs it: administrators set and oversee
 * the curriculum (staff read both), teachers record their classes' progress,
 * and students and parents follow their section's.
 */
export function SyllabusManager() {
  const { user } = useAuth();
  switch (user.role) {
    case "admin":
      return <AdminCurriculumView canEdit />;
    case "staff":
      return <AdminCurriculumView canEdit={false} />;
    case "teacher":
      return <TeacherSyllabusView />;
    case "student":
    case "parent":
      return <LearnerSyllabusView />;
    default:
      return (
        <RoleNotice allowed={ROUTE_ACCESS["/syllabus"]} title="Syllabus" />
      );
  }
}

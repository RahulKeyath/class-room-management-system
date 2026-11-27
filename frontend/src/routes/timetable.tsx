import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import {
  validateStudentSearch,
  type StudentSearch,
} from "@/modules/gradebook/student-param";
import { TimetableManager } from "@/modules/timetable/components/timetable-manager";

type TimetableSearch = StudentSearch & {
  sectionId?: string;
  teacherId?: string;
  termId?: string;
  gradeId?: string;
};

export const Route = createFileRoute("/timetable")({
  validateSearch: (search: Record<string, unknown>): TimetableSearch => ({
    sectionId: search.sectionId ? String(search.sectionId) : undefined,
    teacherId: search.teacherId ? String(search.teacherId) : undefined,
    termId: search.termId ? String(search.termId) : undefined,
    gradeId: search.gradeId ? String(search.gradeId) : undefined,
    // A parent's chosen child (a positive integer, else left out), as on
    // the dashboard, /attendance, /results and /performance
    ...validateStudentSearch(search),
  }),
  search: { middlewares: [retainSearchParams(["student_id"])] },
  head: () => ({
    meta: [
      { title: "Timetable — Classroom Suite" },
      {
        name: "description",
        content:
          "Weekly class timetables by section and faculty member, with conflict-checked scheduling.",
      },
    ],
  }),
  component: TimetablePage,
});

function TimetablePage() {
  const { user } = useAuth();
  const search = Route.useSearch();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/timetable"]} title="Timetable">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <TimetableManager
        key={user.institution_id}
        initialSectionId={search.sectionId}
        initialTeacherId={search.teacherId}
        initialTermId={search.termId}
        initialGradeId={search.gradeId}
      />
    </RouteRoleGuard>
  );
}

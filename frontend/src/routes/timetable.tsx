import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import {
  validateWardSearch,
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
    // A guardian's chosen ward (a positive integer, else left out), carried
    // over between the pages that show one; ?scope=self stays with this page
    ...validateWardSearch(search),
  }),
  search: { middlewares: [retainSearchParams(["ward_id"])] },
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
    <PermissionGuard path="/timetable">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <TimetableManager
        key={user.institution_id}
        initialSectionId={search.sectionId}
        initialTeacherId={search.teacherId}
        initialTermId={search.termId}
        initialGradeId={search.gradeId}
      />
    </PermissionGuard>
  );
}

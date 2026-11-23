import { createFileRoute } from "@tanstack/react-router";

import { useAuth } from "@/lib/auth-context";
import { TimetableManager } from "@/modules/timetable/components/timetable-manager";

type TimetableSearch = {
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
  }),
  head: () => ({
    meta: [
      { title: "Timetable — Northgate Academy" },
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
  // Keyed so a different tenant never inherits the previous selection or cached view
  return (
    <TimetableManager
      key={user.institution_id}
      initialSectionId={search.sectionId}
      initialTeacherId={search.teacherId}
      initialTermId={search.termId}
      initialGradeId={search.gradeId}
    />
  );
}

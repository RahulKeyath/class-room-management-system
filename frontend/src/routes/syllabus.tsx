import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { validateStudentSearch } from "@/modules/gradebook/student-param";
import { SyllabusManager } from "@/modules/syllabus/components/syllabus-manager";

export const Route = createFileRoute("/syllabus")({
  // A parent's chosen child carries over from the other ward pages
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["student_id"])] },
  head: () => ({
    meta: [
      { title: "Syllabus — Classroom Suite" },
      {
        name: "description",
        content:
          "Grade curricula of chapters and topics, each section's progress through them, and every student's syllabus by subject.",
      },
    ],
  }),
  component: SyllabusPage,
});

function SyllabusPage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/syllabus"]} title="Syllabus">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <SyllabusManager key={user.institution_id} />
    </RouteRoleGuard>
  );
}

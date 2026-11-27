import { createFileRoute } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { StudentsDirectory } from "@/modules/students/components/students-directory";

export const Route = createFileRoute("/students")({
  head: () => ({
    meta: [
      { title: "Students — Classroom Suite" },
      {
        name: "description",
        content:
          "Student directory, enrollment, class placement and guardian contacts.",
      },
    ],
  }),
  component: StudentsPage,
});

function StudentsPage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard
      allowed={ROUTE_ACCESS["/students"]}
      title="Student directory"
    >
      {/* Keyed so a different tenant never inherits the previous filters or cached view */}
      <StudentsDirectory key={user.institution_id} />
    </RouteRoleGuard>
  );
}

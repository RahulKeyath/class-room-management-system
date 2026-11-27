import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { validateStudentSearch } from "@/modules/gradebook/student-param";
import { PerformanceManager } from "@/modules/gradebook/components/performance-view";

export const Route = createFileRoute("/performance")({
  // The student shown carries over between /results and /performance
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["student_id"])] },
  head: () => ({
    meta: [
      { title: "Performance — Classroom Suite" },
      {
        name: "description",
        content:
          "Personal growth trajectory, assessment-format strengths, mastery bands and study consistency.",
      },
    ],
  }),
  component: PerformancePage,
});

function PerformancePage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/performance"]} title="Performance">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <PerformanceManager key={user.institution_id} />
    </RouteRoleGuard>
  );
}

import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { validateStudentSearch } from "@/modules/gradebook/student-param";
import { ResultsManager } from "@/modules/gradebook/components/results-manager";

export const Route = createFileRoute("/results")({
  // The student shown carries over between /results and /performance
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["student_id"])] },
  head: () => ({
    meta: [
      { title: "Results — Classroom Suite" },
      {
        name: "description",
        content:
          "Every test result as it is graded, term report cards with subject grades and class rank, and the gradebook teachers enter marks in.",
      },
    ],
  }),
  component: ResultsPage,
});

function ResultsPage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/results"]} title="Results">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <ResultsManager key={user.institution_id} />
    </RouteRoleGuard>
  );
}

import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { validateStudentSearch } from "@/modules/gradebook/student-param";
import { PerformanceManager } from "@/modules/gradebook/components/performance-view";

export const Route = createFileRoute("/performance")({
  // The student faculty looked up and the guardian's chosen ward each carry
  // over, apart; ?scope=self (the account's own view) stays with this page
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["ward_id", "student_id"])] },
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
    <PermissionGuard path="/performance">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <PerformanceManager key={user.institution_id} />
    </PermissionGuard>
  );
}

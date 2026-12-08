import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { validateStudentSearch } from "@/modules/gradebook/student-param";
import { ResultsManager } from "@/modules/gradebook/components/results-manager";

export const Route = createFileRoute("/results")({
  // The student faculty looked up and the guardian's chosen ward each carry
  // over, apart; ?scope=self (the account's own view) stays with this page
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["ward_id", "student_id"])] },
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
    <PermissionGuard path="/results">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <ResultsManager key={user.institution_id} />
    </PermissionGuard>
  );
}

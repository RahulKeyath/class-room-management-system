import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { validateWardSearch } from "@/modules/gradebook/student-param";
import { SyllabusManager } from "@/modules/syllabus/components/syllabus-manager";

export const Route = createFileRoute("/syllabus")({
  // A guardian's chosen ward carries over between the pages that show one;
  // ?scope=self (the account's own view) stays with this page
  validateSearch: validateWardSearch,
  search: { middlewares: [retainSearchParams(["ward_id"])] },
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
    <PermissionGuard path="/syllabus">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <SyllabusManager key={user.institution_id} />
    </PermissionGuard>
  );
}

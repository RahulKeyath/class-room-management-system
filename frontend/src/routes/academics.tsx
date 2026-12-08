import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { AcademicsManager } from "@/modules/academics/components/academics-manager";

export const Route = createFileRoute("/academics")({
  head: () => ({
    meta: [
      { title: "Academic Structure — Classroom Suite" },
      {
        name: "description",
        content:
          "Academic terms, grade levels, and class sections for your institution.",
      },
    ],
  }),
  component: AcademicsPage,
});

function AcademicsPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/academics">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <AcademicsManager key={user.institution_id} />
    </PermissionGuard>
  );
}

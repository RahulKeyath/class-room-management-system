import { createFileRoute } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { AcademicsManager } from "@/modules/academics/components/academics-manager";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";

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
    <RouteRoleGuard
      allowed={ROUTE_ACCESS["/academics"]}
      title="Academic structure"
    >
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <AcademicsManager key={user.institution_id} />
    </RouteRoleGuard>
  );
}

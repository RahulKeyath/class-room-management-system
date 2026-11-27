import { createFileRoute } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { StaffDirectory } from "@/modules/staff/components/staff-directory";

export const Route = createFileRoute("/staff")({
  head: () => ({
    meta: [
      { title: "Staff — Classroom Suite" },
      {
        name: "description",
        content:
          "Faculty directory, employee onboarding, course catalog and teaching assignments.",
      },
    ],
  }),
  component: StaffPage,
});

function StaffPage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/staff"]} title="Staff directory">
      {/* Keyed so a different tenant never inherits the previous filters or cached view */}
      <StaffDirectory key={user.institution_id} />
    </RouteRoleGuard>
  );
}

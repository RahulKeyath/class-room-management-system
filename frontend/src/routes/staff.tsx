import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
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
    <PermissionGuard path="/staff">
      {/* Keyed so a different tenant never inherits the previous filters or cached view */}
      <StaffDirectory key={user.institution_id} />
    </PermissionGuard>
  );
}

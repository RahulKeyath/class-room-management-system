import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { useAuth } from "@/lib/auth-context";
import { AttendanceManager } from "@/modules/attendance/components/attendance-manager";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
import { validateStudentSearch } from "@/modules/gradebook/student-param";

export const Route = createFileRoute("/attendance")({
  // A parent's chosen child, as on the dashboard, /results and /performance
  validateSearch: validateStudentSearch,
  search: { middlewares: [retainSearchParams(["student_id"])] },
  head: () => ({
    meta: [
      { title: "Attendance — Classroom Suite" },
      {
        name: "description",
        content:
          "Daily homeroom and period attendance with live section summaries and chronic absence alerts.",
      },
    ],
  }),
  component: AttendancePage,
});

function AttendancePage() {
  const { user } = useAuth();
  return (
    <RouteRoleGuard allowed={ROUTE_ACCESS["/attendance"]} title="Attendance">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <AttendanceManager key={user.institution_id} />
    </RouteRoleGuard>
  );
}

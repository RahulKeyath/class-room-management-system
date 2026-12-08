import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { AttendanceManager } from "@/modules/attendance/components/attendance-manager";
import { validateWardSearch } from "@/modules/gradebook/student-param";

export const Route = createFileRoute("/attendance")({
  // A guardian's chosen ward carries over between the pages that show one;
  // ?scope=self (the account's own view) stays with this page
  validateSearch: validateWardSearch,
  search: { middlewares: [retainSearchParams(["ward_id"])] },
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
    <PermissionGuard path="/attendance">
      {/* Keyed so a different tenant never inherits the previous selection or cached view */}
      <AttendanceManager key={user.institution_id} />
    </PermissionGuard>
  );
}

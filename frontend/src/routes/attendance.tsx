import { createFileRoute } from "@tanstack/react-router";

import { useAuth } from "@/lib/auth-context";
import { AttendanceManager } from "@/modules/attendance/components/attendance-manager";

export const Route = createFileRoute("/attendance")({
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
  // Keyed so a different tenant never inherits the previous selection or cached view
  return <AttendanceManager key={user.institution_id} />;
}

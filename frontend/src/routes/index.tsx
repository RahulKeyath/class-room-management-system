import { createFileRoute } from "@tanstack/react-router";

import { useAuth } from "@/lib/auth-context";
import { DashboardHub } from "@/modules/dashboard/components/dashboard-hub";
import { validateWardSearch } from "@/modules/gradebook/student-param";

export const Route = createFileRoute("/")({
  // A guardian's chosen ward, as on the other pages that show one
  validateSearch: validateWardSearch,
  head: () => ({
    meta: [
      { title: "Dashboard — Classroom Suite" },
      {
        name: "description",
        content:
          "Live attendance, results, timetables and shortcuts for every role in the school.",
      },
    ],
  }),
  component: DashboardPage,
});

function DashboardPage() {
  const { user } = useAuth();
  // Keyed so another tenant or account never inherits the previous state
  return <DashboardHub key={`${user.institution_id ?? "none"}-${user.id}`} />;
}

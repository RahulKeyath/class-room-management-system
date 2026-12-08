import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import {
  useWardParam,
  validateWardSearch,
} from "@/modules/gradebook/student-param";
import { SchedulingCenter } from "@/modules/scheduling/components/scheduling-center";

export const Route = createFileRoute("/schedules")({
  // A guardian's chosen ward (a positive integer, else left out), carried
  // over between the pages that show one
  validateSearch: validateWardSearch,
  search: { middlewares: [retainSearchParams(["ward_id"])] },
  head: () => ({
    meta: [
      { title: "Exams & Events — Classroom Suite" },
      {
        name: "description",
        content:
          "Tests, exams and events booked into classrooms, exam halls and campus areas, with clash-free scheduling.",
      },
    ],
  }),
  component: SchedulesPage,
});

function SchedulesPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/schedules">
      <WardScopedCenter key={user.institution_id} />
    </PermissionGuard>
  );
}

// Keyed by institution (above), so a different tenant never inherits the
// previous filters, drafts or cached view
function WardScopedCenter() {
  const [wardId, setWardId] = useWardParam();
  return <SchedulingCenter wardId={wardId} onWardChange={setWardId} />;
}

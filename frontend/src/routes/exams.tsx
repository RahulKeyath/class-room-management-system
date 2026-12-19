import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import {
  useWardParam,
  validateWardSearch,
  type StudentSearch,
} from "@/modules/gradebook/student-param";
import { ExamsCenter } from "@/modules/exams/components/exams-center";

type ExamsSearch = StudentSearch & {
  /** One exam to open on arrival (a deep link) */
  event?: number;
};

export const Route = createFileRoute("/exams")({
  // A guardian's chosen ward, carried over between the pages that show one,
  // and an exam to open (each a positive integer, else left out)
  validateSearch: (search: Record<string, unknown>): ExamsSearch => {
    const event = Number(search.event);
    return {
      ...validateWardSearch(search),
      ...(Number.isInteger(event) && event > 0 ? { event } : {}),
    };
  },
  search: { middlewares: [retainSearchParams(["ward_id"])] },
  head: () => ({
    meta: [
      { title: "Examinations & Tests — Classroom Suite" },
      {
        name: "description",
        content:
          "Tests and examinations: date sheets, exam halls, invigilators and clash-free scheduling.",
      },
    ],
  }),
  component: ExamsPage,
});

function ExamsPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/exams">
      <WardScopedExams key={user.institution_id} />
    </PermissionGuard>
  );
}

// Keyed by institution (above), so a different tenant never inherits the
// previous filters, drafts or cached view
function WardScopedExams() {
  const [wardId, setWardId] = useWardParam();
  const { event } = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <ExamsCenter
      wardId={wardId}
      onWardChange={setWardId}
      openEventId={event}
      onEventOpened={() =>
        void navigate({
          // Set, never deleted: the key is cleared once the exam is shown
          search: (prev) => ({ ...prev, event: undefined }),
          replace: true,
        })
      }
    />
  );
}

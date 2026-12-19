import { useCallback } from "react";
import { createFileRoute, retainSearchParams } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import {
  useWardParam,
  validateWardSearch,
  type StudentSearch,
} from "@/modules/gradebook/student-param";
import { HomeworkCenter } from "@/modules/homework/components/homework-center";
import { isHomeworkTab, type HomeworkTab } from "@/modules/homework/lib";

type HomeworkSearch = StudentSearch & {
  /** One assignment to open on arrival (a deep link) */
  assignment?: number;
  /** One resource to open on arrival (a deep link) */
  resource?: number;
  /** The tab shown */
  tab?: HomeworkTab;
};

function positiveId(v: unknown): number | undefined {
  const id = Number(v);
  return Number.isSafeInteger(id) && id > 0 ? id : undefined;
}

export const Route = createFileRoute("/homework")({
  // A guardian's chosen ward, carried over between the pages that show one;
  // an assignment or resource to open, and a tab (each left out if invalid)
  validateSearch: (search: Record<string, unknown>): HomeworkSearch => {
    const assignment = positiveId(search.assignment);
    const resource = positiveId(search.resource);
    return {
      ...validateWardSearch(search),
      ...(assignment !== undefined ? { assignment } : {}),
      ...(resource !== undefined ? { resource } : {}),
      ...(isHomeworkTab(search.tab) ? { tab: search.tab } : {}),
    };
  },
  search: { middlewares: [retainSearchParams(["ward_id"])] },
  head: () => ({
    meta: [
      { title: "Homework & Resources — Classroom Suite" },
      {
        name: "description",
        content:
          "Homework and assignments: due dates, submissions, grading and feedback, and shared learning resources.",
      },
    ],
  }),
  component: HomeworkPage,
});

function HomeworkPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/homework">
      <WardScopedHomework key={user.institution_id} />
    </PermissionGuard>
  );
}

// Keyed by institution (above), so a different tenant never inherits the
// previous filters, drafts or cached view
function WardScopedHomework() {
  const [wardId, setWardId] = useWardParam();
  const { assignment, resource, tab } = Route.useSearch();
  const navigate = Route.useNavigate();
  const onLinkHandled = useCallback(
    () =>
      void navigate({
        // Set, never deleted: the keys are cleared once the item is shown
        search: (prev) => ({
          ...prev,
          assignment: undefined,
          resource: undefined,
        }),
        replace: true,
      }),
    [navigate],
  );
  const onTabChange = useCallback(
    (next: HomeworkTab) =>
      void navigate({
        search: (prev) => ({ ...prev, tab: next }),
        replace: true,
      }),
    [navigate],
  );
  return (
    <HomeworkCenter
      wardId={wardId}
      onWardChange={setWardId}
      tab={tab}
      onTabChange={onTabChange}
      openAssignmentId={assignment}
      openResourceId={resource}
      onLinkHandled={onLinkHandled}
    />
  );
}

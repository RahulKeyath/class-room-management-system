import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { AnnouncementsCenter } from "@/modules/announcements/components/announcements-center";

export const Route = createFileRoute("/announcements")({
  head: () => ({
    meta: [
      { title: "Announcements — Classroom Suite" },
      {
        name: "description",
        content:
          "Notices from school, released results and attendance alerts, and the broadcast studio.",
      },
    ],
  }),
  component: AnnouncementsPage,
});

function AnnouncementsPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/announcements">
      {/* Keyed so a different tenant never inherits the previous filters, drafts or cached view */}
      <AnnouncementsCenter key={user.institution_id} />
    </PermissionGuard>
  );
}

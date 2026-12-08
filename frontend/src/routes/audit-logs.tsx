import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { AuditLogsManager } from "@/modules/audit/components/audit-logs-manager";

export const Route = createFileRoute("/audit-logs")({
  head: () => ({
    meta: [
      { title: "Audit Logs — Classroom Suite" },
      {
        name: "description",
        content:
          "The institution's audit trail: sign-ins, refused requests and every change, with who made it.",
      },
    ],
  }),
  component: AuditLogsPage,
});

function AuditLogsPage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/audit-logs">
      {/* Keyed so a different tenant never inherits the previous filters or cached view */}
      <AuditLogsManager key={user.institution_id} />
    </PermissionGuard>
  );
}

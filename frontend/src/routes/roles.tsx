import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { RolesManager } from "@/modules/roles/components/roles-manager";

export const Route = createFileRoute("/roles")({
  head: () => ({
    meta: [
      { title: "Roles & Access Control — Classroom Suite" },
      {
        name: "description",
        content:
          "Institutional role management, permissions matrix, and portal access authorization.",
      },
    ],
  }),
  component: RolesPage,
});

function RolesPage() {
  return (
    <PermissionGuard path="/roles">
      <RolesManager />
    </PermissionGuard>
  );
}

import { createFileRoute } from "@tanstack/react-router";

import { RouteRoleGuard } from "@/components/route-role-guard";
import { ROUTE_ACCESS } from "@/modules/dashboard/feature-catalog";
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
    <RouteRoleGuard
      allowed={ROUTE_ACCESS["/roles"]}
      title="Roles & access control"
    >
      <RolesManager />
    </RouteRoleGuard>
  );
}

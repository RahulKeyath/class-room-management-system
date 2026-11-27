import type { ReactNode } from "react";
import { ShieldAlert } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import type { StandardRole } from "@/modules/dashboard/lib";

const ROLE_NAMES: Record<StandardRole, string> = {
  admin: "administrators",
  staff: "staff",
  teacher: "teachers",
  student: "students",
  parent: "parents",
};

/** "administrators, staff and teachers" */
function roleList(roles: readonly StandardRole[]) {
  const names = roles.map((r) => ROLE_NAMES[r]);
  return names.length <= 1
    ? (names[0] ?? "nobody")
    : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** Says a page is not for the signed-in account's role, and who it is for. */
export function RoleNotice({
  allowed,
  title,
}: {
  allowed: readonly StandardRole[];
  /** The page's name: "Student directory". */
  title: string;
}) {
  const { user } = useAuth();
  return (
    <Alert>
      <ShieldAlert className="h-4 w-4" />
      <AlertTitle>{title} unavailable</AlertTitle>
      <AlertDescription>
        Only {roleList(allowed)} can open this page. Your account signs in as “
        {user.role}”.
      </AlertDescription>
    </Alert>
  );
}

/**
 * Renders a page only for the roles allowed to reach it (pass its entry of
 * ROUTE_ACCESS, the portal's one list of who reaches which page), and a notice
 * for anyone else, custom roles included. A page refused here never mounts, so
 * it never calls the API for a role it was not built for; the API refuses such
 * calls in any case.
 */
export function RouteRoleGuard({
  allowed,
  title,
  children,
}: {
  allowed: readonly StandardRole[];
  /** The page's name, for the notice: "Student directory". */
  title: string;
  children: ReactNode;
}) {
  const { user } = useAuth();
  if (!(allowed as readonly string[]).includes(user.role))
    return <RoleNotice allowed={allowed} title={title} />;
  return <>{children}</>;
}

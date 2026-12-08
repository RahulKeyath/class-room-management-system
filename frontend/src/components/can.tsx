import type { ReactNode } from "react";

import { useCan } from "@/hooks/use-can";
import type { PermissionGate, PermissionId } from "@/lib/permissions";

/**
 * Renders its children only for an account whose role satisfies the gate,
 * and the fallback (nothing, by default) for anyone else:
 *
 *   <Can gate="students.edit"><EnrollButton /></Can>
 */
export function Can({
  gate,
  fallback = null,
  children,
}: {
  gate: PermissionGate | PermissionId;
  fallback?: ReactNode;
  children: ReactNode;
}) {
  return <>{useCan(gate) ? children : fallback}</>;
}

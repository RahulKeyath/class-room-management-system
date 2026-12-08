import { useAuth } from "@/lib/auth-context";
import type { PermissionGate, PermissionId } from "@/lib/permissions";

/**
 * Whether the signed-in account's role grants a permission, or satisfies a
 * gate ({ any: [...] } / { all: [...] }). For deciding what to offer: the API
 * enforces every permission regardless.
 */
export function useCan(gate: PermissionGate | PermissionId): boolean {
  return useAuth().can(gate);
}

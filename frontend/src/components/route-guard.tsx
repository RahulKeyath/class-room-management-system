import type { ReactNode } from "react";
import { ShieldAlert } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import { roleLabel } from "@/lib/role-label";
import {
  FEATURE_REGISTRY,
  canOpen,
  type FeaturePath,
} from "@/modules/dashboard/feature-catalog";

/**
 * Says a page (or part of one) is not open to the signed-in account. It names
 * no role it would be open to: which roles grant what is the institution's.
 */
export function AccessUnavailableNotice({
  title,
  detail,
}: {
  /** The page's name: "Student directory". */
  title: string;
  /** What is missing, when more can be said than that the page is closed. */
  detail?: string;
}) {
  const { user } = useAuth();
  return (
    <Alert>
      <ShieldAlert className="h-4 w-4" />
      <AlertTitle>{title} unavailable</AlertTitle>
      <AlertDescription>
        {detail ??
          "Your role does not include the permissions this page needs."}{" "}
        {user.role
          ? `You are signed in as “${roleLabel(user.role)}”. `
          : undefined}
        Ask an administrator to grant your role access if you need it.
      </AlertDescription>
    </Alert>
  );
}

/**
 * Renders a page only for an account whose role grants what the page's entry
 * of FEATURE_REGISTRY requires, and a notice for anyone else. A page refused
 * here never mounts, so it never calls the API for an account it is not open
 * to; the API refuses such calls in any case.
 */
export function PermissionGuard({
  path,
  children,
}: {
  path: FeaturePath;
  children: ReactNode;
}) {
  const { permissions } = useAuth();
  if (!canOpen(permissions, path))
    return <AccessUnavailableNotice title={FEATURE_REGISTRY[path].title} />;
  return <>{children}</>;
}

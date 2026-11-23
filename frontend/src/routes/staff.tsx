import { createFileRoute } from "@tanstack/react-router";
import { ShieldAlert } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import { canManageStaff } from "@/modules/staff/lib";
import { StaffDirectory } from "@/modules/staff/components/staff-directory";

export const Route = createFileRoute("/staff")({
  head: () => ({
    meta: [
      { title: "Staff — Northgate Academy" },
      {
        name: "description",
        content:
          "Faculty directory, employee onboarding, course catalog and teaching assignments.",
      },
    ],
  }),
  component: StaffPage,
});

function StaffPage() {
  const { user } = useAuth();

  if (!canManageStaff(user.role)) {
    return (
      <Alert>
        <ShieldAlert className="h-4 w-4" />
        <AlertTitle>Staff directory unavailable</AlertTitle>
        <AlertDescription>
          Only administrators and staff can view employee records.
        </AlertDescription>
      </Alert>
    );
  }
  // Keyed so a different tenant never inherits the previous filters or cached view
  return <StaffDirectory key={user.institution_id} />;
}

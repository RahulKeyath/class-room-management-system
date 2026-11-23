import { createFileRoute } from "@tanstack/react-router";
import { ShieldAlert } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { useAuth } from "@/lib/auth-context";
import { StudentsDirectory } from "@/modules/students/components/students-directory";

// Roles the API lets read student records
const DIRECTORY_ROLES = ["admin", "staff", "teacher"];

export const Route = createFileRoute("/students")({
  head: () => ({
    meta: [
      { title: "Students — Northgate Academy" },
      {
        name: "description",
        content:
          "Student directory, enrollment, class placement and guardian contacts.",
      },
    ],
  }),
  component: StudentsPage,
});

function StudentsPage() {
  const { user } = useAuth();

  if (!DIRECTORY_ROLES.includes(user.role)) {
    return (
      <Alert>
        <ShieldAlert className="h-4 w-4" />
        <AlertTitle>Student directory unavailable</AlertTitle>
        <AlertDescription>
          Only administrators, staff and teachers can view student records.
        </AlertDescription>
      </Alert>
    );
  }
  // Keyed so a different tenant never inherits the previous filters or cached view
  return <StudentsDirectory key={user.institution_id} />;
}

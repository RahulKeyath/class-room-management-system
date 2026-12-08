import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { StudentsDirectory } from "@/modules/students/components/students-directory";

export const Route = createFileRoute("/students")({
  head: () => ({
    meta: [
      { title: "Students — Classroom Suite" },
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
  return (
    <PermissionGuard path="/students">
      {/* Keyed so a different tenant never inherits the previous filters or cached view */}
      <StudentsDirectory key={user.institution_id} />
    </PermissionGuard>
  );
}

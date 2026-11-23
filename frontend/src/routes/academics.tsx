import { createFileRoute } from "@tanstack/react-router";
import { AcademicsManager } from "@/modules/academics/components/academics-manager";
import { useAuth } from "@/lib/auth-context";

export const Route = createFileRoute("/academics")({
  head: () => ({
    meta: [
      { title: "Academic Structure — Northgate Academy" },
      {
        name: "description",
        content:
          "Academic terms, grade levels, and class sections for your institution.",
      },
    ],
  }),
  component: AcademicsPage,
});

function AcademicsPage() {
  const { user } = useAuth();
  // Keyed so a different tenant never inherits the previous selection or cached view
  return <AcademicsManager key={user.institution_id} />;
}

import { createFileRoute } from "@tanstack/react-router";
import { LoginPage } from "@/components/login-page";

export const Route = createFileRoute("/login")({
  head: () => ({
    meta: [
      { title: "Sign In — Classroom Suite" },
      {
        name: "description",
        content:
          "Institutional login portal for students, faculty, and administrative staff.",
      },
    ],
  }),
  component: LoginPage,
});

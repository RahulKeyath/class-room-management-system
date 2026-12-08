import { ROLE_CREDENTIALS } from "@/lib/auth-types";
import type { Role } from "@/lib/mock-data";
import { type Institution, emailForInstitution } from "@/lib/institutions";

/** The sign-in form, or self-service onboarding in its place. */
export type LoginView = "sign-in" | "register";

/** What the help dialog is showing. */
export type HelpTopic = "access" | "privacy";

export interface Credentials {
  email: string;
  password: string;
}

export const EMPTY_CREDENTIALS: Credentials = { email: "", password: "" };

/** The generic platform name, used wherever no institution is known yet. */
export const PLATFORM_NAME = "Classroom Suite";

/**
 * Demo sign-in (the demo accounts listed in the help dialog, with a button to
 * fill each in) is only built in when VITE_ENABLE_DEMO_LOGIN=true. The server
 * only seeds the demo accounts on the demo institutions anyway.
 */
export const DEMO_LOGIN_ENABLED =
  import.meta.env.VITE_ENABLE_DEMO_LOGIN === "true";

/** The demo personas, in the order the help dialog lists them. */
export const DEMO_ROLES: { role: Role; label: string }[] = [
  { role: "admin", label: "Administrator" },
  { role: "teacher", label: "Teacher" },
  { role: "student", label: "Student" },
  { role: "parent", label: "Parent" },
  { role: "staff", label: "Staff" },
];

// Demo credentials are issued per-institution on the institution's own domain
export function getDemoCredentials(
  role: Role,
  institution?: Institution,
): Credentials {
  if (!DEMO_LOGIN_ENABLED) return EMPTY_CREDENTIALS;
  const creds = ROLE_CREDENTIALS[role];
  // Roles created per institution have no demo account
  if (!creds) return EMPTY_CREDENTIALS;
  return {
    email: institution
      ? emailForInstitution(creds.email, institution)
      : creds.email,
    password: creds.pass,
  };
}

// Branding falls back to the platform name until an institution is chosen
export function getBrandName(institution?: Institution) {
  return institution?.name ?? PLATFORM_NAME;
}

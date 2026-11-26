import { toast } from "sonner";
import { ROLE_CREDENTIALS } from "@/lib/auth-types";
import type { Role } from "@/lib/mock-data";
import { type Institution, emailForInstitution } from "@/lib/institutions";

export type AuthStep = "institution" | "login" | "register-institution";

export interface Credentials {
  email: string;
  password: string;
}

export const PERSONA_LABELS: Record<
  Role,
  { shortName: string; roleLabel: string; title: string }
> = {
  admin: {
    shortName: "Dr. Vance",
    roleLabel: "Administrator",
    title: "Principal & Executive",
  },
  teacher: {
    shortName: "Mr. Carter",
    roleLabel: "Faculty",
    title: "Mathematics Dept.",
  },
  student: {
    shortName: "Aarav S.",
    roleLabel: "Student",
    title: "Grade 10-A Scholar",
  },
  parent: {
    shortName: "Mrs. Sharma",
    roleLabel: "Parent",
    title: "Guardian (Aarav)",
  },
  staff: {
    shortName: "Mr. Wilson",
    roleLabel: "Staff",
    title: "Senior Registrar",
  },
};

/** The generic platform name, used wherever no institution is known yet. */
export const PLATFORM_NAME = "Classroom Suite";

/**
 * Demo sign-in (quick-access tiles, credential autofill, the credentials list
 * in the help dialog) is only built in when VITE_ENABLE_DEMO_LOGIN=true. The
 * server only seeds the demo accounts on the demo institutions anyway.
 */
export const DEMO_LOGIN_ENABLED =
  import.meta.env.VITE_ENABLE_DEMO_LOGIN === "true";

const NO_CREDENTIALS: Credentials = { email: "", password: "" };

// Demo credentials are issued per-institution on the institution's own domain
export function getDemoCredentials(
  role: Role,
  institution?: Institution,
): Credentials {
  if (!DEMO_LOGIN_ENABLED) return NO_CREDENTIALS;
  const creds = ROLE_CREDENTIALS[role];
  // Roles created per institution have no demo account
  if (!creds) return NO_CREDENTIALS;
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

/** Shows the sign-in outcome toast; quick-login tiles use slightly different copy. */
export function notifyAuthResult(ok: boolean, quick = false) {
  if (!ok) {
    toast.error(
      quick
        ? "Quick sign-in encountered an issue."
        : "Authentication failed. Please verify institutional credentials.",
    );
    return;
  }
  toast.success("Welcome back!", {
    description: "Signed in to your institutional portal.",
  });
}

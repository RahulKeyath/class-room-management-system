import type { Institution } from "@/lib/institutions";
import { fetchAPI } from "./client";

/* ── Institution Types (Matching backend Go models) ────────── */

/** An institution and the administrator account it is registered with. */
export type RegisterInstitutionPayload = Omit<Institution, "id"> & {
  adminName: string;
  adminEmail: string;
  /** At least 12 characters */
  adminPassword: string;
};

export const institutionsApi = {
  // The public directory the sign-in screen picks from
  getInstitutions: () => fetchAPI<Institution[]>("/api/v1/institutions"),
  // Self-service onboarding: the institution, its default roles, academic
  // year and grades, and its administrator, created together. Refused (403)
  // where self-registration is turned off.
  registerInstitution: (payload: RegisterInstitutionPayload) =>
    fetchAPI<Institution>("/api/v1/institutions", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
};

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
  // Searches the public directory (at most 50 matches by name, short name,
  // code, city or domain). The directory is never listed whole: the server
  // refuses an empty search, so callers only search once something is typed.
  searchInstitutions: (q: string) =>
    fetchAPI<Institution[]>(
      "/api/v1/institutions?" + new URLSearchParams({ q }).toString(),
    ),
  // One directory entry: the institution remembered on the sign-in screen,
  // or the signed-in user's own
  getInstitution: (id: number) =>
    fetchAPI<Institution>(`/api/v1/institutions/${id}`),
  // Self-service onboarding: the institution, its default roles, academic
  // year and grades, and its administrator, created together. Refused (403)
  // where self-registration is turned off.
  registerInstitution: (payload: RegisterInstitutionPayload) =>
    fetchAPI<Institution>("/api/v1/institutions", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
};

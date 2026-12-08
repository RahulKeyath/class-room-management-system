import { apiErrorStatus, fetchAPI } from "./client";

/* ── Auth Types (Matching backend Go models) ────────────── */
export interface ApiUser {
  id: string;
  name: string;
  email: string;
  /** The key of the account's role, for display only: authorize by permissions */
  role: string;
  role_id: number;
  /** What the account's role grants, sorted; [] when nothing */
  permissions: string[];
  title: string;
  department: string;
  institution_id: number;
  /** The account's institution, for the portal's branding */
  institution?: { id: number; name: string; shortName: string };
}

export interface LoginResponse {
  token: string;
  user: ApiUser;
}

export const authApi = {
  // Health check
  getHealth: () => fetchAPI<{ status: string; time: string }>("/health"),

  // Auth endpoints. Signing in names the institution: an email only opens
  // that institution's account for it.
  login: (institutionId: number, email: string, password: string) =>
    fetchAPI<LoginResponse>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ institution_id: institutionId, email, password }),
    }),
  getMe: () => fetchAPI<ApiUser>("/api/v1/auth/me"),
};

/**
 * Why a sign-in failed, in words fit for the sign-in form. A refused sign-in
 * reads the same whether the email is unknown at the institution, belongs to
 * another institution or has the wrong password: the server does not tell
 * them apart, and neither does this.
 */
export function signInErrorMessage(err: unknown): string {
  switch (apiErrorStatus(err)) {
    case 401:
      return "Invalid email or password.";
    case 429:
      return "Too many failed attempts. Please wait a few minutes before trying again.";
    case 400:
      return "Select your institution, then enter your email and password.";
    case undefined:
      return "We couldn't reach the sign-in service. Check your connection and try again.";
    default:
      return "Sign-in is unavailable right now. Please try again shortly.";
  }
}

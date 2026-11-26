import { fetchAPI } from "./client";

/* ── Auth Types (Matching backend Go models) ────────────── */
export interface ApiUser {
  id: string;
  name: string;
  email: string;
  role: string;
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

  // Auth endpoints
  login: (email: string, password: string) =>
    fetchAPI<LoginResponse>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ email, password }),
    }),
  getMe: () => fetchAPI<ApiUser>("/api/v1/auth/me"),
};

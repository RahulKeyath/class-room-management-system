const rawUrl = (import.meta.env.VITE_API_URL || "http://localhost:8000").trim();
// Automatically ensure localhost development uses http:// to prevent SSL protocol errors
export const API_BASE_URL = rawUrl.replace(
  /^https:\/\/localhost/,
  "http://localhost",
);

const AUTH_TOKEN_KEY = "crm_auth_token";

export function getAuthToken(): string | null {
  try {
    return sessionStorage.getItem(AUTH_TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setAuthToken(token: string) {
  try {
    sessionStorage.setItem(AUTH_TOKEN_KEY, token);
  } catch {
    // Ignore storage errors
  }
}

export function clearAuthToken() {
  try {
    sessionStorage.removeItem(AUTH_TOKEN_KEY);
  } catch {
    // Ignore storage errors
  }
}

/**
 * Dispatched on `window` when a signed-in request comes back 401 (an expired
 * or revoked session). The token is already cleared; the auth provider
 * listens and signs the user out.
 */
export const UNAUTHORIZED_EVENT = "crm:unauthorized";

// Helper for standard API calls
export async function fetchAPI<T>(
  endpoint: string,
  options?: RequestInit,
): Promise<T> {
  const url = `${API_BASE_URL}${endpoint}`;
  const token = getAuthToken();
  try {
    const response = await fetch(url, {
      ...options,
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...options?.headers,
      },
    });

    if (!response.ok) {
      // A session that stops being valid signs the user out everywhere,
      // rather than leaving the portal half signed in
      if (
        response.status === 401 &&
        token &&
        !endpoint.startsWith("/api/v1/auth/login")
      ) {
        clearAuthToken();
        if (typeof window !== "undefined") {
          window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
        }
      }
      const errorBody = await response.text();
      throw new Error(`API Error ${response.status}: ${errorBody}`);
    }

    if (response.status === 204) {
      return null as T;
    }

    const text = await response.text();
    return text ? (JSON.parse(text) as T) : (null as T);
  } catch (err) {
    console.error(`[API] Error calling ${url}:`, err);
    throw err;
  }
}

// Extracts the `error` field of a failed API call, falling back to the raw message
export function apiErrorMessage(err: unknown): string {
  const message = err instanceof Error ? err.message : String(err);
  const match = message.match(/\{.*\}/);
  if (match) {
    try {
      const body = JSON.parse(match[0]) as { error?: string };
      if (body.error) return body.error;
    } catch {
      // Fall through to the raw message
    }
  }
  return message;
}

// Query string of the parameters that are set
export function queryString(
  params: Record<string, string | number | null | undefined>,
) {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== "")
      search.set(key, String(value));
  }
  return search.toString();
}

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

/**
 * Dispatched on `window` when a signed-in request comes back 403. The account
 * may have lost a permission since its profile was loaded (an administrator
 * edited its role), so the auth provider listens and reloads the profile.
 */
export const FORBIDDEN_EVENT = "crm:forbidden";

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
      await failed(response, endpoint, token);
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

// Reports a failed signed-in call (401 signs out, 403 reloads the profile) and
// throws "API Error <status>: <body>", which apiErrorMessage/Status read
async function failed(
  response: Response,
  endpoint: string,
  token: string | null,
): Promise<never> {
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
  if (response.status === 403 && token && typeof window !== "undefined") {
    window.dispatchEvent(new Event(FORBIDDEN_EVENT));
  }
  const errorBody = await response.text();
  throw new Error(`API Error ${response.status}: ${errorBody}`);
}

/** A file the API answered with, and its headers. */
export interface DownloadedFile {
  blob: Blob;
  /** From Content-Disposition, else the fallback given */
  filename: string;
  headers: Headers;
}

/**
 * Downloads a file from the API as the signed-in account: the token goes in
 * the Authorization header, never the URL, and failures are handled as
 * fetchAPI handles them.
 */
export async function fetchFile(
  endpoint: string,
  fallbackName: string,
): Promise<DownloadedFile> {
  const token = getAuthToken();
  const response = await fetch(`${API_BASE_URL}${endpoint}`, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    await failed(response, endpoint, token);
  }
  return {
    blob: await response.blob(),
    filename:
      dispositionFilename(response.headers.get("Content-Disposition")) ||
      fallbackName,
    headers: response.headers,
  };
}

/**
 * The file name a Content-Disposition header gives: its RFC 5987 form
 * (filename*=UTF-8''…, for a name beyond ASCII) when present, else its
 * plain one. Path separators are never kept.
 */
export function dispositionFilename(header: string | null): string {
  if (!header) return "";
  let name = "";
  const extended = header.match(/filename\*\s*=\s*([\w-]+)'[^']*'([^;]+)/i);
  if (extended) {
    try {
      name = decodeURIComponent(extended[2].trim());
    } catch {
      name = "";
    }
  }
  if (!name) {
    name =
      header
        .match(/filename\s*=\s*"((?:[^"\\]|\\.)*)"/i)?.[1]
        ?.replace(/\\(.)/g, "$1") ??
      header.match(/filename\s*=\s*([^;"\s]+)/i)?.[1] ??
      "";
  }
  return name.replace(/[\\/]/g, "_").trim();
}

/**
 * Uploads a multipart form (a file) as the signed-in account. The browser
 * sets the Content-Type, with the form's boundary: none is given here.
 * Failures are handled as fetchAPI handles them.
 */
export async function uploadFile<T>(
  endpoint: string,
  formData: FormData,
  init?: { signal?: AbortSignal },
): Promise<T> {
  const token = getAuthToken();
  const response = await fetch(`${API_BASE_URL}${endpoint}`, {
    method: "POST",
    body: formData,
    headers: token ? { Authorization: `Bearer ${token}` } : {},
    signal: init?.signal,
  });
  if (!response.ok) {
    await failed(response, endpoint, token);
  }
  const text = await response.text();
  return (text ? JSON.parse(text) : null) as T;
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

// The HTTP status of a failed API call, or undefined when the server was never reached
export function apiErrorStatus(err: unknown): number | undefined {
  const match =
    err instanceof Error && err.message.match(/^API Error (\d{3})\b/);
  return match ? Number(match[1]) : undefined;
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

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import {
  api,
  clearAuthToken,
  getAuthToken,
  setAuthToken,
  signInErrorMessage,
  FORBIDDEN_EVENT,
  UNAUTHORIZED_EVENT,
  type ApiUser,
} from "./api";
import type { AuthUser } from "./auth-types";
import {
  NO_PERMISSIONS,
  satisfiesGate,
  toPermissionSet,
  type PermissionGate,
  type PermissionId,
  type PermissionSet,
} from "./permissions";

/** What signing in needs: the institution is part of the credentials. */
export interface LoginCredentials {
  institutionId: number;
  email: string;
  password: string;
}

export type LoginResult = { ok: true } | { ok: false; error: string };

interface AuthContextValue {
  isAuthenticated: boolean;
  isInitializing: boolean;
  user: AuthUser;
  /** What the signed-in account's role grants (empty when signed out) */
  permissions: PermissionSet;
  /** Whether the account's grants satisfy a gate (or hold a permission) */
  can: (gate: PermissionGate | PermissionId) => boolean;
  /**
   * Reloads the signed-in account's profile (and so its permissions) from the
   * API, as after its own role was edited. Concurrent calls share one request.
   */
  refreshProfile: () => Promise<void>;
  login: (credentials: LoginCredentials) => Promise<LoginResult>;
  logout: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

// Written by the former mock login; removed on sign-out so no stale session survives
const LEGACY_STORAGE_KEY = "northgate_academy_auth";

const SIGNED_OUT_USER: AuthUser = {
  id: "",
  name: "",
  title: "",
  avatar: "",
  role: "",
  role_id: 0,
  permissions: [],
  email: "",
};

/** How long after one reload a refused (403) request may trigger another. */
const FORBIDDEN_REFRESH_COOLDOWN_MS = 5_000;

function toAuthUser(user: ApiUser): AuthUser {
  const initials = user.name
    .replace(/^(Dr|Mr|Mrs|Ms|Prof)\.?\s+/i, "")
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
  // An older API, or a role granting nothing, may leave permissions out
  return { ...user, permissions: user.permissions ?? [], avatar: initials };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<AuthUser>(SIGNED_OUT_USER);
  const [isAuthenticated, setIsAuthenticated] = useState<boolean>(false);
  const [isInitializing, setIsInitializing] = useState<boolean>(true);

  const applyUser = (apiUser: ApiUser) => {
    const next = toAuthUser(apiUser);
    // An unchanged profile keeps its object, so nothing re-renders for it
    setUser((prev) =>
      JSON.stringify(prev) === JSON.stringify(next) ? prev : next,
    );
    setIsAuthenticated(true);
  };

  // Bumped on every sign-in and sign-out. A profile request answers for the
  // session it was sent in: one that answers after that session ended (or
  // another began) is dropped, so it never signs the old account back in.
  const sessionEpoch = useRef(0);
  const applyIfCurrent = useCallback(
    (apiUser: ApiUser, expectedEpoch: number, expectedToken: string) => {
      if (
        sessionEpoch.current !== expectedEpoch ||
        getAuthToken() !== expectedToken
      )
        return;
      applyUser(apiUser);
    },
    [],
  );

  const inFlight = useRef<Promise<void> | null>(null);
  const refreshProfile = useCallback((): Promise<void> => {
    const requestToken = getAuthToken();
    if (!requestToken) return Promise.resolve();
    if (inFlight.current) return inFlight.current;
    const epoch = sessionEpoch.current;
    // A revoked session answers 401, which signs out (UNAUTHORIZED_EVENT)
    const request: Promise<void> = api
      .getMe()
      .then((apiUser) => applyIfCurrent(apiUser, epoch, requestToken))
      .finally(() => {
        // A later session's request may have taken its place
        if (inFlight.current === request) inFlight.current = null;
      });
    inFlight.current = request;
    return request;
  }, [applyIfCurrent]);

  const logout = () => {
    sessionEpoch.current += 1;
    inFlight.current = null;
    clearAuthToken();
    try {
      sessionStorage.removeItem(LEGACY_STORAGE_KEY);
    } catch {
      // Ignore
    }
    setUser(SIGNED_OUT_USER);
    setIsAuthenticated(false);
    // Settled, even with the first profile request still out
    setIsInitializing(false);
  };

  // A request that finds the session expired or revoked signs out everywhere
  useEffect(() => {
    const onUnauthorized = () => logout();
    window.addEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED_EVENT, onUnauthorized);
  }, []);

  // A refused request may mean the account's role lost a permission since
  // its profile loaded: reload it, at most once per cooldown however many
  // requests a page makes, so the pages offered follow the grants
  const lastForbiddenRefresh = useRef(0);
  useEffect(() => {
    const onForbidden = () => {
      const now = Date.now();
      if (now - lastForbiddenRefresh.current < FORBIDDEN_REFRESH_COOLDOWN_MS)
        return;
      lastForbiddenRefresh.current = now;
      refreshProfile().catch(() => {});
    };
    window.addEventListener(FORBIDDEN_EVENT, onForbidden);
    return () => window.removeEventListener(FORBIDDEN_EVENT, onForbidden);
  }, [refreshProfile]);

  useEffect(() => {
    const requestToken = getAuthToken();
    if (!requestToken) {
      setIsInitializing(false);
      return;
    }

    let cancelled = false;
    const epoch = sessionEpoch.current;
    // Only while the session it was sent in is still the current one
    const current = () =>
      !cancelled &&
      sessionEpoch.current === epoch &&
      getAuthToken() === requestToken;
    api
      .getMe()
      .then((apiUser) => {
        if (!cancelled) applyIfCurrent(apiUser, epoch, requestToken);
      })
      .catch(() => {
        if (current()) logout();
      })
      .finally(() => {
        // A sign-in or sign-out since has settled the state already
        if (!cancelled && sessionEpoch.current === epoch)
          setIsInitializing(false);
      });
    return () => {
      cancelled = true;
    };
    // applyIfCurrent is stable: this runs once, on mount
  }, [applyIfCurrent]);

  const login = async ({
    institutionId,
    email,
    password,
  }: LoginCredentials): Promise<LoginResult> => {
    try {
      const { token, user: apiUser } = await api.login(
        institutionId,
        email,
        password,
      );
      // A new session: a profile request still out for an earlier one is
      // dropped when it answers
      sessionEpoch.current += 1;
      inFlight.current = null;
      setAuthToken(token);
      applyUser(apiUser);
      setIsInitializing(false);
      return { ok: true };
    } catch (err) {
      return { ok: false, error: signInErrorMessage(err) };
    }
  };

  const permissions = useMemo(
    () =>
      isAuthenticated ? toPermissionSet(user.permissions) : NO_PERMISSIONS,
    [isAuthenticated, user.permissions],
  );
  const can = useCallback(
    (gate: PermissionGate | PermissionId) => satisfiesGate(permissions, gate),
    [permissions],
  );

  return (
    <AuthContext.Provider
      value={{
        isAuthenticated,
        isInitializing,
        user,
        permissions,
        can,
        refreshProfile,
        login,
        logout,
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

// The provider and its hook live together; fast refresh reloads the module whole
// eslint-disable-next-line react-refresh/only-export-components
export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within AuthProvider");
  return ctx;
}

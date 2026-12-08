// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, waitFor } from "@testing-library/react";

import { FORBIDDEN_EVENT, setAuthToken, type ApiUser } from "@/lib/api";
import { AuthProvider, useAuth } from "@/lib/auth-context";

// Only the two calls the provider makes are mocked; the token helpers and
// events are the real ones, over jsdom's sessionStorage
const api = vi.hoisted(() => ({ getMe: vi.fn(), login: vi.fn() }));
vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api };
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function apiUser(over: Partial<ApiUser> = {}): ApiUser {
  return {
    id: "7",
    name: "Jo Carter",
    email: "j.carter@example.test",
    role: "teacher",
    role_id: 2,
    permissions: [],
    title: "",
    department: "",
    institution_id: 1,
    ...over,
  };
}

type Auth = ReturnType<typeof useAuth>;
let auth: Auth;
function Probe() {
  auth = useAuth();
  return null;
}

// Signed in with a token, the provider loads the profile on mount
async function mountSignedIn(user = apiUser()) {
  setAuthToken("token-1");
  api.getMe.mockResolvedValueOnce(user);
  render(
    <AuthProvider>
      <Probe />
    </AuthProvider>,
  );
  await waitFor(() => expect(auth.isAuthenticated).toBe(true));
  expect(auth.isInitializing).toBe(false);
  api.getMe.mockClear();
}

beforeEach(() => {
  api.getMe.mockReset();
  api.login.mockReset();
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  sessionStorage.clear();
});

describe("refreshProfile", () => {
  it("reloads the grants, sharing one request between concurrent calls", async () => {
    await mountSignedIn();
    expect(auth.can("gradebook.self")).toBe(false);

    const me = deferred<ApiUser>();
    api.getMe.mockReturnValueOnce(me.promise);
    let first!: Promise<void>;
    let second!: Promise<void>;
    act(() => {
      first = auth.refreshProfile();
      second = auth.refreshProfile();
    });
    expect(second).toBe(first);
    expect(api.getMe).toHaveBeenCalledTimes(1);

    await act(async () => {
      me.resolve(apiUser({ permissions: ["gradebook.self"] }));
      await first;
    });
    expect(auth.can("gradebook.self")).toBe(true);

    // Settled, the next call asks again
    api.getMe.mockResolvedValueOnce(apiUser());
    await act(() => auth.refreshProfile());
    expect(api.getMe).toHaveBeenCalledTimes(2);
  });

  it("does nothing signed out", async () => {
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    );
    await act(() => auth.refreshProfile());
    expect(api.getMe).not.toHaveBeenCalled();
    expect(auth.isInitializing).toBe(false);
  });
});

describe("a refused request", () => {
  it("reloads the profile at most once per cooldown", async () => {
    await mountSignedIn();
    let now = 1_000_000;
    vi.spyOn(Date, "now").mockImplementation(() => now);
    api.getMe.mockResolvedValue(apiUser());
    const refused = () =>
      act(async () => {
        window.dispatchEvent(new Event(FORBIDDEN_EVENT));
      });

    await refused();
    expect(api.getMe).toHaveBeenCalledTimes(1);
    now += 4_999;
    await refused();
    expect(api.getMe).toHaveBeenCalledTimes(1);
    now += 1;
    await refused();
    expect(api.getMe).toHaveBeenCalledTimes(2);
  });
});

describe("a profile answering after its session ended", () => {
  it("does not sign back in after logout", async () => {
    await mountSignedIn();
    const me = deferred<ApiUser>();
    api.getMe.mockReturnValueOnce(me.promise);
    let refresh!: Promise<void>;
    act(() => {
      refresh = auth.refreshProfile();
    });
    act(() => auth.logout());
    expect(auth.isAuthenticated).toBe(false);

    await act(async () => {
      me.resolve(apiUser({ permissions: ["gradebook.self"] }));
      await refresh;
    });
    expect(auth.isAuthenticated).toBe(false);
    expect(auth.user.id).toBe("");
    expect(auth.can("gradebook.self")).toBe(false);
  });

  it("does not replace the account signed in since", async () => {
    await mountSignedIn();
    const me = deferred<ApiUser>();
    api.getMe.mockReturnValueOnce(me.promise);
    let refresh!: Promise<void>;
    act(() => {
      refresh = auth.refreshProfile();
    });
    act(() => auth.logout());

    // Another account, of another institution
    api.login.mockResolvedValueOnce({
      token: "token-2",
      user: apiUser({ id: "40", institution_id: 2, name: "Sam Lee" }),
    });
    await act(async () => {
      await auth.login({ institutionId: 2, email: "s@x.test", password: "p" });
    });
    expect(auth.user.id).toBe("40");

    await act(async () => {
      me.resolve(apiUser());
      await refresh;
    });
    expect(auth.user.id).toBe("40");
    expect(auth.user.institution_id).toBe(2);

    // The new session's own refresh is not blocked by the old one
    api.getMe.mockResolvedValueOnce(
      apiUser({
        id: "40",
        institution_id: 2,
        permissions: ["attendance.self"],
      }),
    );
    await act(() => auth.refreshProfile());
    expect(auth.can("attendance.self")).toBe(true);
  });

  it("does not sign in from the first profile request after logout", async () => {
    setAuthToken("token-1");
    const me = deferred<ApiUser>();
    api.getMe.mockReturnValueOnce(me.promise);
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    );
    expect(auth.isInitializing).toBe(true);
    act(() => auth.logout());
    expect(auth.isInitializing).toBe(false);

    await act(async () => {
      me.resolve(apiUser());
      await me.promise;
    });
    expect(auth.isAuthenticated).toBe(false);
    expect(auth.user.id).toBe("");
  });

  it("does not sign out a session begun while the first request failed", async () => {
    setAuthToken("token-1");
    const me = deferred<ApiUser>();
    api.getMe.mockReturnValueOnce(me.promise);
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    );
    api.login.mockResolvedValueOnce({
      token: "token-2",
      user: apiUser({ id: "40" }),
    });
    await act(async () => {
      await auth.login({ institutionId: 1, email: "s@x.test", password: "p" });
    });

    await act(async () => {
      me.reject(new Error("API Error 401"));
      await me.promise.catch(() => {});
    });
    expect(auth.isAuthenticated).toBe(true);
    expect(auth.user.id).toBe("40");
  });
});

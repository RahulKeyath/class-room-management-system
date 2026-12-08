// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent, { type UserEvent } from "@testing-library/user-event";
import type { LoginCredentials, LoginResult } from "@/lib/auth-context";
import type { Institution } from "@/lib/institutions";
import { LAST_INSTITUTION_KEY } from "@/lib/institutions";
import { LoginPage } from "../login-page";
import { BEACON, NORTHGATE, searchDirectory } from "../auth/__tests__/fixtures";

const mocks = vi.hoisted(() => ({
  login: vi.fn<(credentials: LoginCredentials) => Promise<LoginResult>>(),
  searchInstitutions: vi.fn<(q: string) => Promise<Institution[]>>(),
  getInstitution: vi.fn<(id: number) => Promise<Institution>>(),
}));

vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({ login: mocks.login }),
}));

vi.mock("@/lib/api", async () => {
  const client =
    await vi.importActual<typeof import("@/lib/api/client")>(
      "@/lib/api/client",
    );
  return {
    api: {
      searchInstitutions: mocks.searchInstitutions,
      getInstitution: mocks.getInstitution,
      registerInstitution: vi.fn(),
    },
    apiErrorMessage: client.apiErrorMessage,
    apiErrorStatus: client.apiErrorStatus,
  };
});

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <LoginPage />
    </QueryClientProvider>,
  );
}

const searchBox = () => screen.getByRole("combobox", { name: "Institution" });
const emailInput = () =>
  screen.getByLabelText("Email Address") as HTMLInputElement;
const passwordInput = () =>
  screen.getByLabelText("Password") as HTMLInputElement;
const chosenCard = () => screen.getByRole("group", { name: "Institution" });

async function chooseInstitution(user: UserEvent, query: string, name: string) {
  await user.type(searchBox(), query);
  await user.click(
    await screen.findByRole("option", { name: new RegExp(name) }),
  );
}

describe("LoginPage", () => {
  beforeEach(() => {
    localStorage.clear();
    mocks.login.mockReset();
    mocks.login.mockResolvedValue({ ok: true });
    mocks.searchInstitutions.mockReset();
    mocks.searchInstitutions.mockImplementation(searchDirectory);
    mocks.getInstitution.mockReset();
  });
  afterEach(cleanup);

  it("is one form: institution, then email and password, with no role picker", () => {
    renderPage();
    const form = screen.getByRole("form", { name: "Sign in" });
    expect(
      within(form).getByRole("combobox", { name: "Institution" }),
    ).toBeTruthy();
    expect(within(form).getByLabelText("Email Address")).toBeTruthy();
    expect(within(form).getByLabelText("Password")).toBeTruthy();
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(screen.queryByRole("radiogroup")).toBeNull();
    expect(screen.queryByText(/Step \d of \d/)).toBeNull();
  });

  it("blocks sign-in until an institution is selected", async () => {
    const user = userEvent.setup();
    renderPage();

    await user.type(emailInput(), "e.vance@northgate.edu");
    await user.type(passwordInput(), "Admin#2026");
    await user.click(screen.getByRole("button", { name: "Sign In" }));

    expect(mocks.login).not.toHaveBeenCalled();
    expect(screen.getByRole("alert").textContent).toBe(
      "Please search and select your institution first.",
    );
    expect(document.activeElement).toBe(searchBox());
    expect(searchBox().getAttribute("aria-invalid")).toBe("true");
  });

  it("signs in with the selected institution's id, email and password", async () => {
    const user = userEvent.setup();
    renderPage();

    await chooseInstitution(user, "northgate", "Northgate Academy");
    expect(chosenCard().textContent).toContain("Northgate Academy");
    expect(localStorage.getItem(LAST_INSTITUTION_KEY)).toBe("1");
    // On to the email
    expect(document.activeElement).toBe(emailInput());

    await user.type(emailInput(), "  e.vance@northgate.edu ");
    await user.type(passwordInput(), "Admin#2026");
    await user.click(
      screen.getByRole("button", { name: "Sign In to Northgate" }),
    );

    expect(mocks.login).toHaveBeenCalledTimes(1);
    expect(mocks.login).toHaveBeenCalledWith({
      institutionId: NORTHGATE.id,
      email: "e.vance@northgate.edu",
      password: "Admin#2026",
    });
  });

  it("clears the password when the institution changes, and signs in to the new one", async () => {
    const user = userEvent.setup();
    renderPage();

    await chooseInstitution(user, "north", "Northgate Academy");
    await user.type(emailInput(), "student@gmail.com");
    await user.type(passwordInput(), "password-at-northgate");

    await user.click(
      screen.getByRole("button", { name: /Change institution/ }),
    );
    expect(passwordInput().value).toBe("");
    // The same email may have an account at the next institution too
    expect(emailInput().value).toBe("student@gmail.com");
    await waitFor(() => expect(document.activeElement).toBe(searchBox()));
    expect(screen.queryAllByRole("option")).toHaveLength(0);

    await chooseInstitution(user, "beacon", "Beacon International School");
    expect(localStorage.getItem(LAST_INSTITUTION_KEY)).toBe("2");
    await user.type(passwordInput(), "password-at-beacon");
    await user.click(screen.getByRole("button", { name: "Sign In to Beacon" }));

    expect(mocks.login).toHaveBeenCalledTimes(1);
    expect(mocks.login).toHaveBeenCalledWith({
      institutionId: BEACON.id,
      email: "student@gmail.com",
      password: "password-at-beacon",
    });
  });

  it("shows a refused sign-in inline", async () => {
    const user = userEvent.setup();
    mocks.login.mockResolvedValue({
      ok: false,
      error: "Invalid email or password.",
    });
    renderPage();

    await chooseInstitution(user, "beacon", "Beacon International School");
    await user.type(emailInput(), "e.vance@northgate.edu");
    await user.type(passwordInput(), "Admin#2026");
    await user.click(screen.getByRole("button", { name: "Sign In to Beacon" }));

    expect((await screen.findByRole("alert")).textContent).toBe(
      "Invalid email or password.",
    );
    expect(document.activeElement).toBe(passwordInput());
  });

  it("restores the remembered institution alone, without listing the directory", async () => {
    localStorage.setItem(LAST_INSTITUTION_KEY, String(BEACON.id));
    mocks.getInstitution.mockResolvedValue(BEACON);
    renderPage();

    await waitFor(() =>
      expect(chosenCard().textContent).toContain("Beacon International School"),
    );
    expect(mocks.getInstitution).toHaveBeenCalledWith(BEACON.id);
    expect(mocks.searchInstitutions).not.toHaveBeenCalled();
    expect(screen.queryAllByRole("option")).toHaveLength(0);
  });

  it("forgets a remembered institution the directory no longer has", async () => {
    localStorage.setItem(LAST_INSTITUTION_KEY, "99");
    mocks.getInstitution.mockRejectedValue(
      new Error('API Error 404: {"error":"institution not found"}'),
    );
    renderPage();

    await waitFor(() =>
      expect(localStorage.getItem(LAST_INSTITUTION_KEY)).toBeNull(),
    );
    expect(searchBox()).toBeTruthy();
    expect(screen.queryAllByRole("option")).toHaveLength(0);
  });
});

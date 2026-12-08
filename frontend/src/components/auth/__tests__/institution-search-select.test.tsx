// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Institution } from "@/lib/institutions";
import {
  InstitutionSearchSelect,
  SEARCH_DEBOUNCE_MS,
} from "../institution-search-select";
import {
  BEACON,
  NORTHFIELD,
  NORTHGATE,
  searchDirectory,
  sleep,
} from "./fixtures";

const mocks = vi.hoisted(() => ({
  searchInstitutions: vi.fn<(q: string) => Promise<Institution[]>>(),
}));

vi.mock("@/lib/api", () => ({
  api: { searchInstitutions: mocks.searchInstitutions },
}));

function renderSelect(props: { value?: Institution } = {}) {
  const onSelect = vi.fn<(institution: Institution) => void>();
  const onClear = vi.fn<() => void>();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <InstitutionSearchSelect
        value={props.value}
        onSelect={onSelect}
        onClear={onClear}
      />
    </QueryClientProvider>,
  );
  return { onSelect, onClear };
}

const searchBox = () => screen.getByRole("combobox", { name: "Institution" });

describe("InstitutionSearchSelect", () => {
  beforeEach(() => {
    mocks.searchInstitutions.mockReset();
    mocks.searchInstitutions.mockImplementation(searchDirectory);
  });
  afterEach(cleanup);

  it("lists no institution while the search is empty", async () => {
    const user = userEvent.setup();
    renderSelect();

    await user.click(searchBox());
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(
      screen.getByText(
        "Type your school name, domain, or code to find your institution",
      ),
    ).toBeTruthy();

    // Spaces are no search either
    await user.type(searchBox(), "   ");
    await sleep(SEARCH_DEBOUNCE_MS + 100);
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(mocks.searchInstitutions).not.toHaveBeenCalled();
  });

  it("lists the matches once something is typed, and none once it is cleared", async () => {
    const user = userEvent.setup();
    renderSelect();

    await user.type(searchBox(), "north");
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual([
      expect.stringContaining("Northfield College"),
      expect.stringContaining("Northgate Academy"),
    ]);
    expect(options[1].textContent).toContain("Boston • NGA-01");
    expect(options[1].textContent).toContain("northgate.edu");
    // Typing is debounced into one search
    expect(mocks.searchInstitutions).toHaveBeenCalledTimes(1);
    expect(mocks.searchInstitutions).toHaveBeenCalledWith("north");

    await user.clear(searchBox());
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(
      screen.getByText(
        "Type your school name, domain, or code to find your institution",
      ),
    ).toBeTruthy();
  });

  it("says so when nothing matches", async () => {
    const user = userEvent.setup();
    renderSelect();

    await user.type(searchBox(), "atlantis");
    expect(
      await screen.findByText(/No institution matches “atlantis”/),
    ).toBeTruthy();
    expect(screen.queryAllByRole("option")).toHaveLength(0);
  });

  it("picks a match with the keyboard", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderSelect();

    await user.type(searchBox(), "north");
    await screen.findAllByRole("option");
    // The first match starts highlighted; ArrowDown moves on, ArrowUp wraps around
    expect(searchBox().getAttribute("aria-activedescendant")).toBe(
      screen.getAllByRole("option")[0].id,
    );
    await user.keyboard("{ArrowDown}");
    expect(screen.getAllByRole("option")[1].getAttribute("aria-selected")).toBe(
      "true",
    );
    await user.keyboard("{ArrowUp}{ArrowUp}{Enter}");
    expect(onSelect).toHaveBeenCalledWith(NORTHGATE);

    // Escape closes the list
    mocks.searchInstitutions.mockImplementation(async () => [BEACON]);
    await user.type(searchBox(), "beacon");
    await screen.findAllByRole("option");
    await user.keyboard("{Escape}");
    expect(searchBox().getAttribute("aria-expanded")).toBe("false");
  });

  it("picks a match with a click", async () => {
    const user = userEvent.setup();
    const { onSelect } = renderSelect();

    await user.type(searchBox(), "leeds");
    await user.click(await screen.findByRole("option", { name: /Northfield/ }));
    expect(onSelect).toHaveBeenCalledWith(NORTHFIELD);
  });

  it("shows the chosen institution with a way to change it", async () => {
    const user = userEvent.setup();
    const { onClear } = renderSelect({ value: BEACON });

    expect(screen.queryByRole("combobox")).toBeNull();
    const card = screen.getByRole("group", { name: "Institution" });
    expect(card.textContent).toContain("Beacon International School");
    expect(card.textContent).toContain("beacon.edu · Pune");

    await user.click(
      screen.getByRole("button", { name: /Change institution/ }),
    );
    expect(onClear).toHaveBeenCalledTimes(1);
    expect(mocks.searchInstitutions).not.toHaveBeenCalled();
  });
});

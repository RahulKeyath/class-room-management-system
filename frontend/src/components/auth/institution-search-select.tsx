import {
  type KeyboardEvent,
  type RefObject,
  memo,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { useQuery } from "@tanstack/react-query";
import { BadgeCheck, Loader2, RotateCw, Search, X } from "lucide-react";
import { api } from "@/lib/api";
import type { Institution } from "@/lib/institutions";
import { cn } from "@/lib/utils";
import { InstitutionAvatar } from "./institution-avatar";

/** How long typing must pause before the directory is searched. */
export const SEARCH_DEBOUNCE_MS = 200;
/** Matches shown at once; typing more narrows them down. */
export const MAX_VISIBLE_RESULTS = 8;

const NO_RESULTS: Institution[] = [];

/** The value, once it has stopped changing for `delay` ms. */
function useDebouncedValue<T>(value: T, delay: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delay);
    return () => clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

/** The text with the first case-insensitive occurrence of `term` emphasised. */
function Highlight({ text, term }: { text: string; term: string }) {
  const at = term ? text.toLowerCase().indexOf(term.toLowerCase()) : -1;
  if (at < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, at)}
      <mark className="bg-transparent text-foreground font-semibold">
        {text.slice(at, at + term.length)}
      </mark>
      {text.slice(at + term.length)}
    </>
  );
}

/**
 * The institution field of the sign-in form: a search-only combobox. Nothing
 * is listed until something is typed, so the directory is never shown whole.
 * Once an institution is chosen it collapses into a card with a "Change"
 * button.
 */
export const InstitutionSearchSelect = memo(function InstitutionSearchSelect({
  value,
  onSelect,
  onClear,
  inputRef,
  isRestoring = false,
  error,
  disabled = false,
}: {
  value?: Institution;
  onSelect: (institution: Institution) => void;
  /** "Change" was pressed: the field goes back to searching */
  onClear: () => void;
  inputRef?: RefObject<HTMLInputElement | null>;
  /** The remembered institution is still loading */
  isRestoring?: boolean;
  /** Shown under the field, which is marked invalid */
  error?: string;
  disabled?: boolean;
}) {
  const id = useId();
  const labelId = `${id}-label`;
  const inputId = `${id}-input`;
  const listboxId = `${id}-listbox`;
  const statusId = `${id}-status`;
  const errorId = `${id}-error`;
  const optionId = (inst: Institution) => `${id}-option-${inst.id}`;

  const localRef = useRef<HTMLInputElement>(null);
  const searchRef = inputRef ?? localRef;
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);

  const term = query.trim();
  const debounced = useDebouncedValue(term, SEARCH_DEBOUNCE_MS);
  const search = useQuery({
    queryKey: ["institution-search", debounced],
    queryFn: () => api.searchInstitutions(debounced),
    enabled: debounced.length > 0 && !value,
    staleTime: 60_000,
    retry: false,
  });

  // Results only ever answer what is typed now: none for an empty query, and
  // none while the search for the latest text is still on its way
  const settled = term.length > 0 && debounced === term;
  const results =
    settled && search.data
      ? search.data.slice(0, MAX_VISIBLE_RESULTS)
      : NO_RESULTS;
  const isSearching =
    term.length > 0 && (!settled || (search.isFetching && !search.data));
  const activeIndex = Math.min(active, Math.max(results.length - 1, 0));
  const activeOption = open ? results[activeIndex] : undefined;
  const showResults = open && results.length > 0;

  // "Change" swaps the card for the search box, which takes the focus
  const focusAfterClear = useRef(false);
  useEffect(() => {
    if (value || !focusAfterClear.current) return;
    focusAfterClear.current = false;
    searchRef.current?.focus();
    setOpen(true);
  }, [value, searchRef]);

  // Keep the highlighted match in view as the arrow keys move it
  useEffect(() => {
    if (!activeOption) return;
    document
      .getElementById(optionId(activeOption))
      ?.scrollIntoView?.({ block: "nearest" });
    // optionId depends only on the stable id
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeOption]);

  const choose = (institution: Institution) => {
    setQuery("");
    setOpen(false);
    setActive(0);
    onSelect(institution);
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case "ArrowDown":
      case "ArrowUp": {
        e.preventDefault();
        setOpen(true);
        if (results.length === 0) return;
        const step = e.key === "ArrowDown" ? 1 : -1;
        setActive((activeIndex + step + results.length) % results.length);
        return;
      }
      case "Enter":
        // Picks the highlighted match, rather than submitting the form
        if (open && term) {
          e.preventDefault();
          if (activeOption) choose(activeOption);
        }
        return;
      case "Escape":
        if (open) {
          e.preventDefault();
          setOpen(false);
        } else if (query) {
          e.preventDefault();
          setQuery("");
        }
        return;
    }
  };

  const label = (
    <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
      <label
        id={labelId}
        htmlFor={value || isRestoring ? undefined : inputId}
        className="text-xs font-medium text-foreground"
      >
        Institution
      </label>
      {error && (
        <p
          id={errorId}
          role="alert"
          className="text-xs font-medium text-destructive"
        >
          {error}
        </p>
      )}
    </div>
  );

  if (value) {
    return (
      <div className="space-y-1.5">
        {label}
        <div
          role="group"
          aria-labelledby={labelId}
          className="flex items-center gap-3 rounded-xl border border-border/80 bg-muted/40 px-3 py-2.5 animate-in fade-in duration-200"
        >
          <InstitutionAvatar institution={value} size="sm" />
          <div className="min-w-0 flex-1">
            <p className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
              <span className="min-w-0 truncate">{value.name}</span>
              <BadgeCheck
                className="h-4 w-4 shrink-0 text-primary-glow dark:text-sky-300"
                aria-label="Verified institution"
              />
            </p>
            <p className="truncate font-mono text-[11px] text-muted-foreground">
              {value.domain} · {value.city}
            </p>
          </div>
          <button
            type="button"
            disabled={disabled}
            onClick={() => {
              focusAfterClear.current = true;
              onClear();
            }}
            aria-label={`Change institution (${value.name} selected)`}
            className="shrink-0 rounded-lg px-2.5 py-1.5 text-xs font-medium text-primary-glow dark:text-sky-300 hover:bg-primary-glow/10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-glow/40 disabled:opacity-50 cursor-pointer"
          >
            Change
          </button>
        </div>
      </div>
    );
  }

  if (isRestoring) {
    return (
      <div className="space-y-1.5">
        {label}
        <div
          aria-busy="true"
          aria-labelledby={labelId}
          className="flex h-[3.625rem] items-center gap-3 rounded-xl border border-border/60 bg-muted/30 px-3"
        >
          <div className="h-9 w-9 rounded-lg bg-muted animate-pulse" />
          <div className="flex-1 space-y-1.5">
            <div className="h-3 w-2/3 rounded bg-muted animate-pulse" />
            <div className="h-2.5 w-1/3 rounded bg-muted/70 animate-pulse" />
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-1.5">
      {label}
      <div className="relative">
        <Search
          aria-hidden="true"
          className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground"
        />
        <input
          ref={searchRef}
          id={inputId}
          type="text"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={showResults}
          aria-controls={listboxId}
          aria-activedescendant={
            activeOption ? optionId(activeOption) : undefined
          }
          aria-invalid={error ? true : undefined}
          aria-describedby={
            [open && statusId, error && errorId].filter(Boolean).join(" ") ||
            undefined
          }
          autoComplete="off"
          spellCheck={false}
          disabled={disabled}
          value={query}
          placeholder="Search by school name, city, domain, or code..."
          onChange={(e) => {
            setQuery(e.target.value);
            setActive(0);
            setOpen(true);
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={handleKeyDown}
          className={cn(
            "flex h-11 w-full rounded-xl border bg-background pl-10 pr-10 text-sm shadow-xs transition-colors placeholder:text-muted-foreground/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-glow/30 focus-visible:border-primary-glow disabled:cursor-not-allowed disabled:opacity-50",
            error ? "border-destructive/70" : "border-border/80",
          )}
        />
        {query && (
          <button
            type="button"
            aria-label="Clear search"
            // Keeps the focus (and the panel) in the search box
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setQuery("");
              searchRef.current?.focus();
            }}
            className="absolute right-2.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        )}

        {/* The listbox stays mounted (empty) so aria-controls always resolves */}
        <div
          className={cn(
            "absolute left-0 right-0 top-full z-30 mt-1.5 overflow-hidden rounded-xl border border-border/80 bg-popover text-popover-foreground shadow-lg shadow-black/5",
            !open && "hidden",
          )}
        >
          <ul
            id={listboxId}
            role="listbox"
            aria-labelledby={labelId}
            className={cn(
              "max-h-80 overflow-y-auto p-1",
              !showResults && "hidden",
            )}
          >
            {results.map((inst, i) => (
              <li
                key={inst.id}
                id={optionId(inst)}
                role="option"
                aria-selected={i === activeIndex}
                onMouseDown={(e) => e.preventDefault()}
                onMouseMove={() => i !== activeIndex && setActive(i)}
                onClick={() => choose(inst)}
                className={cn(
                  "flex cursor-pointer items-center gap-3 rounded-lg px-2.5 py-2",
                  i === activeIndex && "bg-muted",
                )}
              >
                <InstitutionAvatar institution={inst} size="sm" />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm text-foreground/90">
                    <Highlight text={inst.name} term={term} />
                  </p>
                  <p className="truncate text-[11px] text-muted-foreground">
                    {inst.city} • {inst.code}
                  </p>
                </div>
                <span className="hidden shrink-0 font-mono text-[11px] text-muted-foreground sm:inline">
                  {inst.domain}
                </span>
              </li>
            ))}
          </ul>

          <div id={statusId} role="status" aria-live="polite">
            {!term ? (
              <p className="px-3.5 py-3 text-xs text-muted-foreground">
                Type your school name, domain, or code to find your institution
              </p>
            ) : isSearching ? (
              <p className="flex items-center gap-2 px-3.5 py-3 text-xs text-muted-foreground">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                Searching…
              </p>
            ) : search.isError ? (
              <div className="flex items-center justify-between gap-3 px-3.5 py-3 text-xs">
                <span className="text-muted-foreground">
                  Couldn't reach the institution directory.
                </span>
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => void search.refetch()}
                  className="inline-flex items-center gap-1 font-medium text-primary-glow dark:text-sky-300 hover:underline cursor-pointer"
                >
                  <RotateCw className="h-3 w-3" />
                  Retry
                </button>
              </div>
            ) : results.length === 0 ? (
              <p className="px-3.5 py-3 text-xs text-muted-foreground">
                No institution matches “{term}”. Try its city or web domain.
              </p>
            ) : (search.data?.length ?? 0) > MAX_VISIBLE_RESULTS ? (
              <p className="border-t border-border/60 px-3.5 py-2 text-[11px] text-muted-foreground">
                Showing the first {MAX_VISIBLE_RESULTS} matches. Keep typing to
                narrow them down.
              </p>
            ) : (
              <span className="sr-only">
                {results.length}{" "}
                {results.length === 1 ? "institution" : "institutions"} found
              </span>
            )}
          </div>
        </div>
      </div>
    </div>
  );
});

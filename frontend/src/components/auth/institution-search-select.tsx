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
        className="text-[12px] font-semibold tracking-[0.01em] text-foreground/90"
      >
        Institution
      </label>
      {error && (
        <p
          id={errorId}
          role="alert"
          className="text-[11px] font-medium text-destructive"
        >
          {error}
        </p>
      )}
    </div>
  );

  if (value) {
    return (
      <div className="space-y-2">
        {label}
        <div
          role="group"
          aria-labelledby={labelId}
          className="flex items-center gap-3 rounded-xl border border-[#1E447A]/20 bg-gradient-to-br from-[#F4F7FC] to-[#FAFBFD] px-3.5 py-2.5 shadow-[inset_0_1px_0_rgba(255,255,255,0.85),0_2px_8px_-4px_rgba(15,23,42,0.08)] animate-in fade-in zoom-in-[0.99] duration-200 dark:border-[#6B96D6]/25 dark:from-[#16233D]/70 dark:to-[#111B30]/70 dark:shadow-none"
        >
          <InstitutionAvatar institution={value} size="sm" />
          <div className="min-w-0 flex-1">
            <p className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
              <span className="min-w-0 truncate">{value.name}</span>
              <BadgeCheck
                className="h-4 w-4 shrink-0 text-[#1E447A] dark:text-[#8FB4EC]"
                aria-label="Verified institution"
              />
            </p>
            <p className="login-font-mono truncate text-[11px] text-muted-foreground">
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
            className="shrink-0 rounded-lg border border-border/80 bg-background/80 px-2.5 py-1.5 text-[11px] font-semibold text-[#1E447A] shadow-2xs transition-colors hover:border-[#1E447A]/30 hover:bg-background hover:text-[#122C54] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1E447A]/35 disabled:opacity-50 dark:text-[#9BB8E8] dark:hover:bg-white/[0.06] cursor-pointer"
          >
            Change
          </button>
        </div>
      </div>
    );
  }

  if (isRestoring) {
    return (
      <div className="space-y-2">
        {label}
        <div
          aria-busy="true"
          aria-labelledby={labelId}
          className="flex h-[3.875rem] items-center gap-3 rounded-xl border border-border/70 bg-[#F8FAFD] px-3.5 dark:bg-white/[0.03]"
        >
          <div className="h-9 w-9 rounded-xl bg-muted animate-pulse" />
          <div className="flex-1 space-y-2">
            <div className="h-3 w-2/3 rounded bg-muted animate-pulse" />
            <div className="h-2.5 w-1/3 rounded bg-muted/70 animate-pulse" />
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-2">
      {label}
      <div className="group/field relative">
        <Search
          aria-hidden="true"
          className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground/80 transition-colors group-focus-within/field:text-[#1E447A] dark:group-focus-within/field:text-[#9BB8E8]"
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
            "flex h-12 w-full rounded-xl border bg-[#F8FAFD] pl-10 pr-10 text-sm text-foreground shadow-[inset_0_1px_2px_rgba(15,23,42,0.03)] transition-all duration-150 placeholder:text-muted-foreground/65 hover:border-slate-900/20 focus-visible:border-[#1E447A] focus-visible:bg-background focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-[#1E447A]/10 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white/[0.03] dark:hover:border-white/20 dark:focus-visible:border-[#6B96D6] dark:focus-visible:bg-background/80 dark:focus-visible:ring-[#6B96D6]/15",
            error
              ? "border-destructive/60 focus-visible:border-destructive focus-visible:ring-destructive/15"
              : "border-slate-900/[0.11] dark:border-white/[0.12]",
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
            className="absolute right-2.5 top-1/2 flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted/80 hover:text-foreground cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        )}

        {/* The listbox stays mounted (empty) so aria-controls always resolves */}
        <div
          className={cn(
            "absolute left-0 right-0 top-full z-30 mt-2 overflow-hidden rounded-2xl border border-slate-900/[0.1] bg-popover/98 text-popover-foreground shadow-[0_22px_50px_-14px_rgba(15,23,42,0.22),0_4px_12px_-4px_rgba(15,23,42,0.06)] backdrop-blur-xl dark:border-white/[0.12]",
            !open && "hidden",
          )}
        >
          <ul
            id={listboxId}
            role="listbox"
            aria-labelledby={labelId}
            className={cn(
              "max-h-80 overflow-y-auto p-1.5",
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
                  "flex cursor-pointer items-center gap-3 rounded-xl px-2.5 py-2.5 transition-colors",
                  i === activeIndex
                    ? "bg-[#1E447A]/[0.07] dark:bg-white/[0.08]"
                    : "hover:bg-muted/60",
                )}
              >
                <InstitutionAvatar institution={inst} size="sm" />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium text-foreground">
                    <Highlight text={inst.name} term={term} />
                  </p>
                  <p className="truncate text-[11px] text-muted-foreground">
                    {inst.city} • {inst.code}
                  </p>
                </div>
                <span className="login-font-mono hidden shrink-0 rounded-md border border-border/60 bg-background/70 px-1.5 py-0.5 text-[10px] text-muted-foreground sm:inline">
                  {inst.domain}
                </span>
              </li>
            ))}
          </ul>

          <div id={statusId} role="status" aria-live="polite">
            {!term ? (
              <p className="px-4 py-3.5 text-xs text-muted-foreground">
                Type your school name, domain, or code to find your institution
              </p>
            ) : isSearching ? (
              <p className="flex items-center gap-2 px-4 py-3.5 text-xs text-muted-foreground">
                <Loader2 className="h-3.5 w-3.5 animate-spin text-[#1E447A] dark:text-[#9BB8E8]" />
                Searching…
              </p>
            ) : search.isError ? (
              <div className="flex items-center justify-between gap-3 px-4 py-3.5 text-xs">
                <span className="text-muted-foreground">
                  Couldn't reach the institution directory.
                </span>
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => void search.refetch()}
                  className="inline-flex items-center gap-1 font-semibold text-[#1E447A] hover:underline dark:text-[#9BB8E8] cursor-pointer"
                >
                  <RotateCw className="h-3 w-3" />
                  Retry
                </button>
              </div>
            ) : results.length === 0 ? (
              <p className="px-4 py-3.5 text-xs text-muted-foreground">
                No institution matches “{term}”. Try its city or web domain.
              </p>
            ) : (search.data?.length ?? 0) > MAX_VISIBLE_RESULTS ? (
              <p className="border-t border-border/60 px-4 py-2.5 text-[11px] text-muted-foreground">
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

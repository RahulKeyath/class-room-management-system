import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { ArrowUpRight, CornerDownLeft, Search, SearchX, X } from "lucide-react";

import { cn } from "@/lib/utils";
import {
  searchFeatures,
  type Feature,
  type FeatureBadgeKey,
  type FeatureTone,
  type RoleFeatures,
} from "../feature-catalog";
import {
  dialogOpen,
  FEATURE_SEARCH_ATTR,
  featureShortcut,
  isEditable,
  isMac,
} from "../shortcuts";
import { StatusPill, type PillTone } from "./dashboard-primitives";

// Literal class strings so Tailwind keeps them
const TONE_CLASSES: Record<FeatureTone, string> = {
  sky: "bg-sky-500/10 text-sky-700 ring-sky-500/20 dark:bg-sky-400/10 dark:text-sky-300",
  violet:
    "bg-violet-500/10 text-violet-700 ring-violet-500/20 dark:bg-violet-400/10 dark:text-violet-300",
  emerald:
    "bg-emerald-500/10 text-emerald-700 ring-emerald-500/20 dark:bg-emerald-400/10 dark:text-emerald-300",
  amber:
    "bg-amber-500/15 text-amber-800 ring-amber-500/25 dark:bg-amber-400/10 dark:text-amber-200",
  rose: "bg-rose-500/10 text-rose-700 ring-rose-500/20 dark:bg-rose-400/10 dark:text-rose-300",
  indigo:
    "bg-indigo-500/10 text-indigo-700 ring-indigo-500/20 dark:bg-indigo-400/10 dark:text-indigo-300",
  teal: "bg-teal-500/10 text-teal-700 ring-teal-500/20 dark:bg-teal-400/10 dark:text-teal-300",
  slate:
    "bg-slate-500/10 text-slate-700 ring-slate-500/20 dark:bg-slate-400/10 dark:text-slate-300",
};

/** A live count on a tile: "3 New", "2 At-Risk", "Live Session". */
export interface DockBadge {
  label: string;
  tone: PillTone;
  pulse?: boolean;
}
export type DockBadges = Partial<Record<FeatureBadgeKey, DockBadge>>;

// The most results listed at once; a narrower query finds the rest
const MAX_RESULTS = 8;

export function FeatureIcon({
  feature,
  size = "md",
}: {
  feature: Feature;
  size?: "sm" | "md";
}) {
  const Icon = feature.icon;
  return (
    <span
      className={cn(
        "flex shrink-0 items-center justify-center ring-1 ring-inset",
        size === "md" ? "h-10 w-10 rounded-xl" : "h-8 w-8 rounded-lg",
        TONE_CLASSES[feature.tone],
      )}
    >
      <Icon className={size === "md" ? "h-5 w-5" : "h-4 w-4"} aria-hidden />
    </span>
  );
}

function Keycap({ children }: { children: string }) {
  return (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded border border-white/25 bg-white/10 px-1 font-sans text-[10px] font-semibold text-white/80">
      {children}
    </kbd>
  );
}

/**
 * The dashboard's search: every page and task the signed-in role may open.
 * "/" or ⌘K (Ctrl+K) focuses it from anywhere but another field; ↑ ↓ move
 * through the results, Enter opens one and Escape clears the search.
 */
export function FeatureSearch({ features }: { features: RoleFeatures }) {
  const navigate = useNavigate();
  const inputRef = useRef<HTMLInputElement>(null);
  const listId = useId();
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const [focused, setFocused] = useState(false);
  const [mac] = useState(isMac);

  const all = useMemo(
    () => [...features.modules, ...features.workflows],
    [features],
  );
  const results = useMemo(
    () => searchFeatures(all, query).slice(0, MAX_RESULTS),
    [all, query],
  );
  const hasQuery = query.trim() !== "";
  const open = focused && hasQuery;
  const activeIndex = Math.min(active, Math.max(results.length - 1, 0));
  const optionId = (f: Feature) => `${listId}-${f.id}`;

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented || !featureShortcut(e)) return;
      if (isEditable(e.target)) return;
      // Leave an open dialog its focus
      if (dialogOpen()) return;
      e.preventDefault();
      inputRef.current?.focus();
      inputRef.current?.select();
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);

  // Keep the highlighted result in view as the arrows move through a long list
  const activeFeature = open ? results[activeIndex] : undefined;
  useEffect(() => {
    if (!activeFeature) return;
    document
      .getElementById(`${listId}-${activeFeature.id}`)
      ?.scrollIntoView({ block: "nearest" });
  }, [activeFeature, listId]);

  function clear() {
    setQuery("");
    setActive(0);
  }

  function go(feature: Feature) {
    clear();
    inputRef.current?.blur();
    navigate({ to: feature.to });
  }

  function onKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    switch (e.key) {
      case "ArrowDown":
        if (!results.length) return;
        e.preventDefault();
        setActive((activeIndex + 1) % results.length);
        break;
      case "ArrowUp":
        if (!results.length) return;
        e.preventDefault();
        setActive((activeIndex - 1 + results.length) % results.length);
        break;
      case "Enter":
        if (activeFeature) {
          e.preventDefault();
          go(activeFeature);
        }
        break;
      case "Escape":
        e.preventDefault();
        clear();
        inputRef.current?.blur();
        break;
    }
  }

  return (
    <div className="relative w-full">
      <div
        className={cn(
          "flex h-12 items-center gap-2.5 rounded-xl border border-white/20 bg-white/10 px-3.5 text-white shadow-[inset_0_1px_0_0_rgb(255_255_255/0.08)] backdrop-blur-md transition-colors",
          "focus-within:border-white/40 focus-within:bg-white/15 focus-within:ring-2 focus-within:ring-white/25",
        )}
      >
        <Search className="h-4.5 w-4.5 shrink-0 text-white/70" aria-hidden />
        <input
          ref={inputRef}
          type="text"
          role="combobox"
          aria-label="Search features and workflows"
          aria-expanded={open}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={
            activeFeature ? optionId(activeFeature) : undefined
          }
          autoComplete="off"
          spellCheck={false}
          // While shown, it takes the search shortcuts from the header's quick jump
          {...{ [FEATURE_SEARCH_ATTR]: "" }}
          placeholder="Search features, pages and workflows…"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setActive(0);
          }}
          onFocus={() => setFocused(true)}
          onBlur={() => setFocused(false)}
          onKeyDown={onKeyDown}
          className="h-full min-w-0 flex-1 bg-transparent text-sm text-white outline-none placeholder:text-white/60"
        />
        {hasQuery ? (
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={clear}
            className="flex h-6 w-6 items-center justify-center rounded-md text-white/70 hover:bg-white/15 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/40"
            aria-label="Clear search"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        ) : (
          <span className="hidden items-center gap-1 sm:flex" aria-hidden>
            <Keycap>/</Keycap>
            <span className="text-[10px] text-white/50">or</span>
            <Keycap>{mac ? "⌘K" : "Ctrl K"}</Keycap>
          </span>
        )}
      </div>

      {open && (
        <div className="absolute inset-x-0 top-full z-40 mt-2 overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-[var(--shadow-elegant)]">
          {results.length > 0 ? (
            <>
              <ul
                id={listId}
                role="listbox"
                aria-label="Matching features"
                className="max-h-[min(60vh,26rem)] overflow-y-auto p-1.5"
              >
                {results.map((f, i) => {
                  const selected = i === activeIndex;
                  return (
                    <li
                      key={f.id}
                      id={optionId(f)}
                      role="option"
                      aria-selected={selected}
                      onMouseDown={(e) => e.preventDefault()}
                      onMouseMove={() => i !== activeIndex && setActive(i)}
                      onClick={() => go(f)}
                      className={cn(
                        "flex cursor-pointer items-center gap-3 rounded-lg px-2.5 py-2 transition-colors",
                        selected ? "bg-muted" : "hover:bg-muted/60",
                      )}
                    >
                      <FeatureIcon feature={f} size="sm" />
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-sm font-medium">
                          {f.title}
                        </p>
                        <p className="truncate text-xs text-muted-foreground">
                          {f.description}
                        </p>
                      </div>
                      <span className="hidden shrink-0 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground sm:block">
                        {f.kind === "module" ? "Page" : "Workflow"} ·{" "}
                        {f.category}
                      </span>
                      <CornerDownLeft
                        className={cn(
                          "h-3.5 w-3.5 shrink-0 text-muted-foreground transition-opacity",
                          selected ? "opacity-100" : "opacity-0",
                        )}
                        aria-hidden
                      />
                    </li>
                  );
                })}
              </ul>
              <div className="flex items-center gap-3 border-t border-border px-3 py-2 text-[11px] text-muted-foreground">
                <span>
                  <kbd className="font-sans font-semibold">↑ ↓</kbd> to move
                </span>
                <span>
                  <kbd className="font-sans font-semibold">↵</kbd> to open
                </span>
                <span>
                  <kbd className="font-sans font-semibold">esc</kbd> to clear
                </span>
              </div>
            </>
          ) : (
            <div
              id={listId}
              role="listbox"
              aria-label="Matching features"
              className="flex flex-col items-center gap-2 px-6 py-8 text-center"
            >
              <SearchX className="h-6 w-6 text-muted-foreground" aria-hidden />
              <p className="text-sm font-medium">
                No matching accessible features
              </p>
              <p className="max-w-xs text-xs text-muted-foreground">
                Nothing your role can open matches “{query.trim()}”.
              </p>
              <button
                type="button"
                onMouseDown={(e) => e.preventDefault()}
                onClick={clear}
                className="mt-1 rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                Clear search
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

/** The role's pages as tiles, each carrying a live count where it has one. */
export function FeatureDock({
  modules,
  badges,
}: {
  modules: Feature[];
  badges: DockBadges;
}) {
  return (
    <section aria-labelledby="quick-access-heading" className="space-y-3">
      <div className="flex items-baseline justify-between gap-3">
        <h2
          id="quick-access-heading"
          className="text-sm font-semibold tracking-tight text-foreground"
        >
          Quick access
        </h2>
        <p className="text-xs text-muted-foreground">
          {modules.length} {modules.length === 1 ? "page" : "pages"} for your
          role
        </p>
      </div>
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
        {modules.map((f) => {
          const badge = f.badge ? badges[f.badge] : undefined;
          return (
            <li key={f.id} className="min-w-0">
              <Link
                to={f.to}
                className="group relative flex h-full min-w-0 flex-col rounded-2xl border border-border/60 bg-card p-4 text-card-foreground shadow-[var(--shadow-soft)] transition-all duration-300 hover:-translate-y-0.5 hover:border-ring/40 hover:shadow-[var(--shadow-elegant)] hover:ring-2 hover:ring-ring/15 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <div className="flex items-start justify-between gap-2">
                  <FeatureIcon feature={f} />
                  {badge ? (
                    <StatusPill
                      tone={badge.tone}
                      pulse={badge.pulse}
                      className="tabular-nums"
                    >
                      {badge.label}
                    </StatusPill>
                  ) : (
                    <ArrowUpRight
                      className="h-4 w-4 text-muted-foreground/0 transition-all group-hover:-translate-y-0.5 group-hover:translate-x-0.5 group-hover:text-muted-foreground"
                      aria-hidden
                    />
                  )}
                </div>
                <p className="mt-3 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
                  {f.category}
                </p>
                <p className="mt-0.5 truncate text-sm font-semibold">
                  {f.title}
                </p>
                <p
                  className="mt-0.5 truncate text-xs text-muted-foreground"
                  title={f.description}
                >
                  {f.description}
                </p>
              </Link>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

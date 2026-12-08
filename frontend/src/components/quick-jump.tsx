import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { Search } from "lucide-react";

import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import { DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { FeatureIcon } from "@/modules/dashboard/components/feature-launcher";
import {
  featuresFor,
  searchFeatures,
  type Feature,
} from "@/modules/dashboard/feature-catalog";
import {
  dialogOpen,
  FEATURE_SEARCH_ATTR,
  featureShortcut,
  isEditable,
  isMac,
} from "@/modules/dashboard/shortcuts";

// The most results listed at once; a narrower query finds the rest
const MAX_RESULTS = 8;

function Keycap({ children }: { children: string }) {
  return (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded border border-border bg-background px-1 font-sans text-[10px] font-semibold text-muted-foreground">
      {children}
    </kbd>
  );
}

function FeatureRow({
  feature,
  onSelect,
}: {
  feature: Feature;
  onSelect: (f: Feature) => void;
}) {
  return (
    <CommandItem
      value={feature.id}
      onSelect={() => onSelect(feature)}
      // Highlighted as the dashboard's search highlights, keeping the muted text legible
      className="cursor-pointer gap-3 rounded-lg data-[selected=true]:bg-muted data-[selected=true]:text-foreground"
    >
      <FeatureIcon feature={feature} size="sm" />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{feature.title}</p>
        <p className="truncate text-xs text-muted-foreground">
          {feature.description}
        </p>
      </div>
      <span className="hidden shrink-0 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground sm:block">
        {feature.kind === "module" ? "Page" : "Workflow"} · {feature.category}
      </span>
    </CommandItem>
  );
}

/**
 * The header's quick jump: a button, and "/" or ⌘K (Ctrl+K), open a search of
 * every page and task the signed-in account's permissions open (featuresFor,
 * the dashboard's own catalog). On the dashboard its hero search takes the
 * shortcuts instead, so they never open both. A role that opens nothing gets
 * no button.
 */
export function QuickJump() {
  const { permissions } = useAuth();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [mac] = useState(isMac);

  const features = useMemo(() => featuresFor(permissions), [permissions]);
  const all = useMemo(
    () => [...features.modules, ...features.workflows],
    [features],
  );
  const hasQuery = query.trim() !== "";
  const results = useMemo(
    () => searchFeatures(all, query).slice(0, MAX_RESULTS),
    [all, query],
  );
  const offered = all.length > 0;

  useEffect(() => {
    if (!offered) return;
    function onKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented) return;
      const shortcut = featureShortcut(e);
      if (!shortcut) return;
      if (open) {
        // ⌘K closes it again; "/" is typed into its search
        if (shortcut === "command-k") {
          e.preventDefault();
          setOpen(false);
        }
        return;
      }
      if (isEditable(e.target) || dialogOpen()) return;
      // The dashboard's own search is on screen: it takes the shortcut
      if (document.querySelector(`[${FEATURE_SEARCH_ATTR}]`)) return;
      e.preventDefault();
      setOpen(true);
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [offered, open]);

  if (!offered) return null;

  function onOpenChange(next: boolean) {
    setOpen(next);
    if (!next) setQuery("");
  }

  function go(feature: Feature) {
    onOpenChange(false);
    navigate({ to: feature.to });
  }

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-haspopup="dialog"
        aria-label="Quick jump to a page or workflow"
        className={cn(
          "flex h-9 items-center gap-2 rounded-md bg-muted/50 px-2.5 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
          "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:w-full md:max-w-sm",
        )}
      >
        <Search className="h-4 w-4 shrink-0" aria-hidden />
        <span className="hidden flex-1 text-left md:inline">Quick jump…</span>
        <span className="hidden items-center gap-1 md:flex" aria-hidden>
          <Keycap>/</Keycap>
          <Keycap>{mac ? "⌘K" : "Ctrl K"}</Keycap>
        </span>
      </button>

      <CommandDialog
        open={open}
        onOpenChange={onOpenChange}
        commandProps={{ shouldFilter: false, loop: true }}
      >
        <DialogTitle className="sr-only">Quick jump</DialogTitle>
        <DialogDescription className="sr-only">
          Search the pages and workflows your role can open.
        </DialogDescription>
        <CommandInput
          placeholder="Jump to a page or workflow…"
          value={query}
          onValueChange={setQuery}
        />
        <CommandList className="max-h-[min(60vh,26rem)]">
          {hasQuery ? (
            <>
              <CommandEmpty>
                Nothing matches “{query.trim()}”. Try a page name such as
                attendance or results.
              </CommandEmpty>
              {results.length > 0 && (
                <CommandGroup heading="Results">
                  {results.map((f) => (
                    <FeatureRow key={f.id} feature={f} onSelect={go} />
                  ))}
                </CommandGroup>
              )}
            </>
          ) : (
            <CommandGroup heading="Pages">
              {features.modules.map((f) => (
                <FeatureRow key={f.id} feature={f} onSelect={go} />
              ))}
            </CommandGroup>
          )}
        </CommandList>
      </CommandDialog>
    </>
  );
}

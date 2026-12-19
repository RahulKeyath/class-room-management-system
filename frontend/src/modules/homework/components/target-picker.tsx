import { useMemo, useState } from "react";
import { Loader2, Search, X } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  apiErrorMessage,
  type HomeworkAudience,
  type HomeworkTarget,
} from "@/lib/api";
import { cn } from "@/lib/utils";
import { useDebouncedValue } from "@/modules/students/lib";
import { AUDIENCE_LABELS } from "../lib";
import { useHomeworkOptions } from "../options";

const keyOf = (t: Pick<HomeworkTarget, "type" | "id">) => `${t.type}:${t.id}`;

/**
 * Who an item is for: an audience, then its grades, sections or students
 * (found by name, two letters or more). Chosen ones show as chips, kept
 * while the list below is searched; changing the audience starts over.
 */
export function TargetPicker({
  audiences,
  audience,
  onAudienceChange,
  selected,
  onChange,
  disabled,
}: {
  audiences: readonly HomeworkAudience[];
  audience: HomeworkAudience;
  onAudienceChange: (a: HomeworkAudience) => void;
  selected: HomeworkTarget[];
  onChange: (next: HomeworkTarget[]) => void;
  disabled?: boolean;
}) {
  const [search, setSearch] = useState("");
  const debounced = useDebouncedValue(search.trim(), 300);
  const q =
    audience === "individuals" && debounced.length >= 2 ? debounced : "";
  const options = useHomeworkOptions(q);
  const o = options.data;
  const chosen = useMemo(() => new Set(selected.map(keyOf)), [selected]);
  const list =
    audience === "grades"
      ? (o?.grades ?? [])
      : audience === "sections"
        ? (o?.sections ?? [])
        : audience === "individuals"
          ? q
            ? (o?.students ?? [])
            : []
          : [];

  const toggle = (t: HomeworkTarget) =>
    onChange(
      chosen.has(keyOf(t))
        ? selected.filter((s) => keyOf(s) !== keyOf(t))
        : [...selected, t],
    );

  return (
    <fieldset className="space-y-2" disabled={disabled}>
      <legend className="text-sm font-medium">For</legend>
      <div
        role="radiogroup"
        aria-label="Audience"
        className="flex flex-wrap gap-1.5"
      >
        {audiences.map((a) => (
          <button
            key={a}
            type="button"
            role="radio"
            aria-checked={audience === a}
            onClick={() => {
              if (a === audience) return;
              onAudienceChange(a);
              onChange([]);
              setSearch("");
            }}
            className={cn(
              "rounded-full border px-3 py-1 text-xs transition-colors",
              audience === a
                ? "border-foreground/70 bg-foreground/5 font-medium"
                : "text-muted-foreground hover:bg-muted",
            )}
          >
            {AUDIENCE_LABELS[a]}
          </button>
        ))}
      </div>

      {audience !== "school" && (
        <div className="space-y-2">
          {selected.length > 0 && (
            <div className="flex flex-wrap gap-1.5" aria-label="Chosen">
              {selected.map((t) => (
                <Badge
                  key={keyOf(t)}
                  variant="secondary"
                  className="gap-1 pr-1 font-normal"
                >
                  {t.label || `#${t.id}`}
                  <button
                    type="button"
                    className="rounded-sm p-0.5 hover:bg-muted-foreground/20"
                    aria-label={`Remove ${t.label || `#${t.id}`}`}
                    onClick={() => toggle(t)}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              ))}
            </div>
          )}
          {audience === "individuals" && (
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={
                  o?.scope === "teaching"
                    ? "Search your students by name"
                    : "Search students by name or admission number"
                }
                aria-label="Search students"
                maxLength={100}
                className="pl-9"
              />
            </div>
          )}
          <div className="max-h-48 overflow-y-auto rounded-xl border p-1">
            {options.isPending ? (
              <p className="flex items-center gap-2 px-3 py-4 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" /> Loading…
              </p>
            ) : options.isError ? (
              <p className="px-3 py-4 text-sm text-destructive">
                {apiErrorMessage(options.error)}
              </p>
            ) : list.length === 0 ? (
              <p className="px-3 py-4 text-sm text-muted-foreground">
                {audience === "individuals"
                  ? q
                    ? "No student matches."
                    : "Type two or more letters to find students."
                  : audience === "sections" && o?.scope === "teaching"
                    ? "You do not teach any active sections."
                    : "Nothing to choose from."}
              </p>
            ) : (
              list.map((opt) => {
                const t: HomeworkTarget = {
                  type: opt.type as HomeworkTarget["type"],
                  id: opt.id,
                  label: opt.label,
                };
                return (
                  <label
                    key={keyOf(t)}
                    className="flex cursor-pointer items-center gap-3 rounded-lg px-3 py-2 hover:bg-muted/60"
                  >
                    <Checkbox
                      checked={chosen.has(keyOf(t))}
                      onCheckedChange={() => toggle(t)}
                      aria-label={opt.label}
                    />
                    <span className="min-w-0">
                      <span className="block truncate text-sm">
                        {opt.label}
                      </span>
                      {opt.detail && (
                        <span className="block truncate text-[11px] text-muted-foreground">
                          {opt.detail}
                        </span>
                      )}
                    </span>
                  </label>
                );
              })
            )}
          </div>
        </div>
      )}
    </fieldset>
  );
}

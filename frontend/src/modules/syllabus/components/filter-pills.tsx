import { cn } from "@/lib/utils";
import { TOPIC_FILTERS, type TopicFilter } from "../lib";

/** All / Completed / Remaining, with how many topics each shows. */
export function FilterPills({
  value,
  onChange,
  counts,
  className,
}: {
  value: TopicFilter;
  onChange: (filter: TopicFilter) => void;
  counts: Record<TopicFilter, number>;
  className?: string;
}) {
  return (
    <div
      role="radiogroup"
      aria-label="Show topics"
      className={cn("flex flex-wrap gap-1.5", className)}
    >
      {TOPIC_FILTERS.map((f) => {
        const active = f.value === value;
        return (
          <button
            key={f.value}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(f.value)}
            className={cn(
              "inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors",
              active
                ? "border-primary bg-primary text-primary-foreground"
                : "border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
            )}
          >
            {f.label}
            <span
              className={cn(
                "rounded-full px-1.5 tabular-nums",
                active ? "bg-primary-foreground/20" : "bg-muted",
              )}
            >
              {counts[f.value]}
            </span>
          </button>
        );
      })}
    </div>
  );
}

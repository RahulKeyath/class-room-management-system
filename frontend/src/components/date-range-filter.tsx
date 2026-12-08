import { X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

/**
 * A From and To pair of calendar days (YYYY-MM-DD, the viewer's), either
 * optional, with a way to clear both. The caller turns the days into
 * instants (localDayStartISO / localDayEndISO) and holds back an inverted
 * range, which this says is invalid.
 */
export function DateRangeFilter({
  from,
  to,
  onFromChange,
  onToChange,
  onClear,
  invalid = false,
}: {
  from: string;
  to: string;
  onFromChange: (value: string) => void;
  onToChange: (value: string) => void;
  onClear: () => void;
  invalid?: boolean;
}) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
        From
        <Input
          type="date"
          aria-label="From date"
          value={from}
          max={to || undefined}
          onChange={(e) => onFromChange(e.target.value)}
          aria-invalid={invalid || undefined}
          className="h-8 w-[9.5rem] text-sm"
        />
      </label>
      <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
        To
        <Input
          type="date"
          aria-label="To date"
          value={to}
          min={from || undefined}
          onChange={(e) => onToChange(e.target.value)}
          aria-invalid={invalid || undefined}
          className="h-8 w-[9.5rem] text-sm"
        />
      </label>
      {(from || to) && (
        <Button
          variant="ghost"
          size="sm"
          className="h-8 gap-1 px-2 text-xs text-muted-foreground"
          onClick={onClear}
        >
          <X className="h-3.5 w-3.5" />
          Clear dates
        </Button>
      )}
      {invalid && (
        <span role="alert" className="text-xs text-destructive">
          End date must be on or after start date.
        </span>
      )}
    </div>
  );
}

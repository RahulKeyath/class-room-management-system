import type { LucideIcon } from "lucide-react";

import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";

export interface ViewOption<K extends string> {
  value: K;
  label: string;
  icon?: LucideIcon;
}

/**
 * Switches a page between the views an account's permissions open, such as
 * the registers it keeps and its own (or its ward's) record. Render it only
 * when there is more than one.
 */
export function ViewSwitcher<K extends string>({
  views,
  value,
  onChange,
  label,
}: {
  views: readonly ViewOption<K>[];
  value: K;
  onChange: (value: K) => void;
  /** What is being switched, for assistive technology: "Attendance view". */
  label: string;
}) {
  return (
    <Tabs value={value} onValueChange={(v) => onChange(v as K)}>
      <TabsList aria-label={label} className="no-print w-full sm:w-auto">
        {views.map(({ value: v, label: text, icon: Icon }) => (
          <TabsTrigger key={v} value={v} className="gap-1.5">
            {Icon && <Icon className="h-4 w-4" />}
            {text}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}

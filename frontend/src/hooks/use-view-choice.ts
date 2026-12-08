import { useState } from "react";

/**
 * The view chosen among those an account's permissions open: the first until
 * one is picked, and the first again should the picked one stop being open
 * (its grant removed mid-session). Undefined when none is open.
 */
export function useViewChoice<K extends string>(available: readonly K[]) {
  const [chosen, setChosen] = useState<K | undefined>();
  const active =
    chosen !== undefined && available.includes(chosen) ? chosen : available[0];
  return [active, setChosen] as const;
}

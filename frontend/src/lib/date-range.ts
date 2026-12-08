/**
 * Calendar days picked in the viewer's time zone (YYYY-MM-DD, as a date
 * input gives them) as the instants an API filters by: a day runs from its
 * first instant to its last millisecond, where the viewer is.
 */

/** A YYYY-MM-DD date's year, month (1-12) and day, or null for anything else. */
export function parseYmd(ymd: string): [number, number, number] | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(ymd);
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
}

/**
 * The instant a local time of the day falls at, as RFC 3339, or undefined
 * for a date that does not exist (2026-02-30 would otherwise roll over into
 * March).
 */
export function localInstant(
  ymd: string,
  [h, min, sec, ms]: [number, number, number, number],
): string | undefined {
  const parts = parseYmd(ymd);
  if (!parts) return undefined;
  const [year, month, day] = parts;
  const d = new Date(year, month - 1, day, h, min, sec, ms);
  if (
    d.getFullYear() !== year ||
    d.getMonth() !== month - 1 ||
    d.getDate() !== day
  )
    return undefined;
  return d.toISOString();
}

/** The first instant of a calendar day in the viewer's time zone, as RFC 3339. */
export function localDayStartISO(ymd: string): string | undefined {
  return localInstant(ymd, [0, 0, 0, 0]);
}

/** The last millisecond of a calendar day in the viewer's time zone, as RFC 3339. */
export function localDayEndISO(ymd: string): string | undefined {
  return localInstant(ymd, [23, 59, 59, 999]);
}

/** Whether a range of days ends before it starts (it is then never sent). */
export function isDateRangeInvalid(from: string, to: string): boolean {
  return Boolean(from && to && from > to);
}

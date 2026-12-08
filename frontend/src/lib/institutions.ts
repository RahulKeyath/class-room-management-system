export interface Institution {
  id: number;
  name: string;
  shortName: string;
  code: string;
  type: "K-12 Campus" | "University" | "Autonomous" | "International School";
  city: string;
  campus: string;
  domain: string;
  established: number;
  motto: string;
  /** Tailwind gradient classes used for the initials avatar */
  gradient: string;
}

/**
 * Avatar gradients used by seeded and self-registered institutions. Gradients
 * now arrive from the API at runtime, so they are listed here to keep the
 * classes in Tailwind's source scan.
 */
export const INSTITUTION_GRADIENTS = [
  "from-blue-500 to-indigo-600",
  "from-emerald-500 to-teal-600",
  "from-rose-500 to-pink-600",
  "from-amber-500 to-orange-600",
  "from-sky-500 to-cyan-600",
  "from-violet-500 to-purple-600",
] as const;

export const LAST_INSTITUTION_KEY = "last_selected_institution";

export function getInstitutionInitials(inst: Institution): string {
  return inst.name
    .replace(/[^A-Za-z\s]/g, "")
    .split(/\s+/)
    .filter((w) => w.length > 2 || /^[A-Z]/.test(w))
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
}

export function loadLastInstitutionId(): number | undefined {
  try {
    const raw = localStorage.getItem(LAST_INSTITUTION_KEY);
    if (!raw) return undefined;
    const num = Number(raw);
    return Number.isInteger(num) && num > 0 ? num : undefined;
  } catch {
    return undefined;
  }
}

export function saveLastInstitution(inst: Institution) {
  try {
    localStorage.setItem(LAST_INSTITUTION_KEY, String(inst.id));
  } catch {
    // Ignore
  }
}

/** Forgets the remembered institution, e.g. once the directory no longer has it. */
export function clearLastInstitution() {
  try {
    localStorage.removeItem(LAST_INSTITUTION_KEY);
  } catch {
    // Ignore
  }
}

/** Rewrites a demo email (e.g. `e.vance@northgate.edu`) onto the institution's domain. */
export function emailForInstitution(email: string, inst: Institution): string {
  return email.replace(/@.*$/, `@${inst.domain}`);
}

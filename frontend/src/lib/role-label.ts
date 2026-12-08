/**
 * A role key as people read it: "exam_coordinator" → "Exam Coordinator".
 * For display only; what an account may do is its permissions.
 */
export function roleLabel(slug: string): string {
  return slug
    .split(/[_\s-]+/)
    .filter(Boolean)
    .map((w) => w[0].toUpperCase() + w.slice(1))
    .join(" ");
}

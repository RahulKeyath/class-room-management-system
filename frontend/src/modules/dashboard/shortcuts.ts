/*
 * The feature search's keyboard shortcuts, shared by the dashboard's hero
 * search and the header's quick jump: "/" or ⌘K (Ctrl+K on other systems).
 * On the dashboard its own search takes them; everywhere else they open the
 * quick jump.
 */

/** Marks the dashboard's hero search input, which takes the shortcuts while shown. */
export const FEATURE_SEARCH_ATTR = "data-feature-search";

/** Which shortcut a key press is, if either. */
export function featureShortcut(
  e: Pick<
    KeyboardEvent,
    "key" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey" | "isComposing"
  >,
): "slash" | "command-k" | null {
  if (e.isComposing || e.altKey) return null;
  if (e.key === "/" && !e.metaKey && !e.ctrlKey) return "slash";
  if ((e.metaKey || e.ctrlKey) && !e.shiftKey && e.key.toLowerCase() === "k")
    return "command-k";
  return null;
}

/** Typing somewhere already: a shortcut must not steal the keystroke. */
export function isEditable(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return true;
  const role = target.getAttribute("role");
  return role === "textbox" || role === "combobox" || role === "searchbox";
}

/** A dialog is open, and keeps its focus. */
export function dialogOpen() {
  return (
    document.querySelector(
      '[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]',
    ) !== null
  );
}

export function isMac() {
  return (
    typeof navigator !== "undefined" &&
    /Mac|iPhone|iPad|iPod/.test(navigator.userAgent)
  );
}

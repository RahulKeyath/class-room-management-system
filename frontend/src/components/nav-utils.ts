/**
 * Whether the sidebar link to url is the current page's: the page itself or
 * a page beneath it, matched by whole path segments, so /staff is not
 * active on /staff-attendance. A trailing slash on the current path is
 * ignored; the dashboard ("/") matches only itself.
 */
export function isNavItemActive(url: string, currentPath: string): boolean {
  const path =
    currentPath.length > 1 && currentPath.endsWith("/")
      ? currentPath.slice(0, -1)
      : currentPath;
  if (url === "/") return path === "/";
  return path === url || path.startsWith(`${url}/`);
}

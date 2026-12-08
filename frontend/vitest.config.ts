import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// The copy of a package the frontend itself resolves
const require = createRequire(import.meta.url);
const packageDir = (name: string) =>
  dirname(require.resolve(`${name}/package.json`));

// Unit tests of plain modules and components: none of the app's Vite plugins
// (TanStack Start, Cloudflare) are needed, only the "@" alias the sources
// import through. Tests run in node; component tests opt in to a DOM with a
// `// @vitest-environment jsdom` comment.
export default defineConfig({
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
      // The workspace root can hold a second React. Components and Testing
      // Library must share the frontend's, so Testing Library's ES module
      // build is run through Vite (below), where these aliases apply to it.
      react: packageDir("react"),
      "react-dom": packageDir("react-dom"),
      "@testing-library/react": join(
        packageDir("@testing-library/react"),
        "dist/@testing-library/react.esm.js",
      ),
    },
  },
  test: {
    include: ["src/**/*.test.{ts,tsx}"],
    environment: "node",
    server: { deps: { inline: [/@testing-library\/react/] } },
  },
});

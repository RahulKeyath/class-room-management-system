import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// Unit tests of plain modules: none of the app's Vite plugins (TanStack Start,
// Cloudflare) are needed, only the "@" alias the sources import through.
export default defineConfig({
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  test: {
    include: ["src/**/*.test.ts"],
    environment: "node",
  },
});

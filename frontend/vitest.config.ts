import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// Component and unit tests (npm test). Runs in jsdom; no browser is needed.
export default defineConfig({
  esbuild: { jsx: "automatic" },
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test/setup.ts"],
    restoreMocks: true,
  },
});

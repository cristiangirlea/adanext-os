import { defineConfig } from "vitest/config";

// Nothing is built here: the desktop and the extension bundle these sources into their own output.
export default defineConfig({
  test: { environment: "node", include: ["src/**/*.test.ts"] },
});

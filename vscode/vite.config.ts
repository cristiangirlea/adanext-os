import { builtinModules } from "node:module";
import { defineConfig } from "vitest/config";

const node = [...builtinModules, ...builtinModules.map((name) => `node:${name}`)];

// The extension, with client-node bundled in, is CommonJS for VS Code's extension host; `vscode`
// and Node's own modules stay external. ADA_BUILD=test builds the host tests into dist-test
// instead, which the .vsix leaves out.
const test = process.env.ADA_BUILD === "test";
export default defineConfig({
  build: {
    outDir: test ? "dist-test" : "dist",
    emptyOutDir: true,
    target: "node22",
    minify: false,
    sourcemap: false,
    lib: {
      entry: test ? { suite: "test/host/suite.ts", run: "test/host/run.ts" } : { extension: "src/extension.ts" },
      formats: ["cjs"],
      fileName: (_format, name) => `${name}.cjs`,
    },
    rollupOptions: { external: ["vscode", "@vscode/test-electron", ...node] },
  },
  test: { environment: "node", include: ["src/**/*.test.ts"] },
});

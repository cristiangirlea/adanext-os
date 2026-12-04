// Copies what the extension carries besides its bundle: the built UI (M4c.3's webview loads it)
// and the repository's licence. Run after `vite build`, with ../ui built first.
import { cpSync, existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const ui = path.join(root, "..", "ui", "dist");
if (!existsSync(path.join(ui, "index.html"))) {
  console.error("ui/dist/index.html is missing: build ui first");
  process.exit(1);
}
cpSync(ui, path.join(root, "dist", "ui"), { recursive: true });
cpSync(path.join(root, "..", "LICENSE"), path.join(root, "LICENSE"));

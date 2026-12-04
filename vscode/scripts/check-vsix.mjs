// Checks a packed .vsix: it holds the extension bundle with the shared client in it and the UI
// bundle, and none of the sources, tests or dependencies. A .vsix is a zip; its central directory
// lists every entry.
import { readFileSync } from "node:fs";
import { inflateRawSync } from "node:zlib";

const file = process.argv[2];
if (!file) throw new Error("usage: check-vsix.mjs <file.vsix>");
const zip = readFileSync(file);
let end = zip.length - 22;
while (end >= 0 && zip.readUInt32LE(end) !== 0x06054b50) end--;
if (end < 0) throw new Error(`${file} is not a zip`);
const count = zip.readUInt16LE(end + 10);
let at = zip.readUInt32LE(end + 16);
const names = [];
for (let i = 0; i < count; i++) {
  if (zip.readUInt32LE(at) !== 0x02014b50) throw new Error(`${file}: bad central directory`);
  const nameLength = zip.readUInt16LE(at + 28);
  names.push(zip.toString("utf8", at + 46, at + 46 + nameLength));
  at += 46 + nameLength + zip.readUInt16LE(at + 30) + zip.readUInt16LE(at + 32);
}

const failures = [];
for (const needed of ["extension/package.json", "extension/dist/extension.cjs", "extension/dist/ui/index.html", "extension/LICENSE.txt"]) {
  if (!names.includes(needed)) failures.push(`missing ${needed}`);
}
if (!names.some((name) => name.startsWith("extension/dist/ui/assets/"))) failures.push("missing the UI's assets");
for (const name of names) {
  if (/^extension\/(src|test|scripts|node_modules|dist-test|\.vscode-test)\//.test(name) || name.endsWith(".ts") || name.endsWith(".map")) failures.push(`carries ${name}`);
}
// The shared client is bundled in: its endpoint handshake is in the extension's code.
const bundle = readEntry("extension/dist/extension.cjs");
if (bundle !== undefined && !bundle.includes("adanext-endpoint-v1")) failures.push("the bundle lacks the shared client's endpoint handshake");
if (failures.length) {
  console.error(`${file}:\n  ${failures.join("\n  ")}`);
  process.exit(1);
}
console.log(`${file}: ${names.length} entries, the extension, the shared client and the UI bundle`);

function readEntry(wanted) {
  let at = zip.readUInt32LE(end + 16);
  for (let i = 0; i < count; i++) {
    const nameLength = zip.readUInt16LE(at + 28);
    const name = zip.toString("utf8", at + 46, at + 46 + nameLength);
    if (name === wanted) {
      const method = zip.readUInt16LE(at + 10);
      const size = zip.readUInt32LE(at + 20);
      const local = zip.readUInt32LE(at + 42);
      const start = local + 30 + zip.readUInt16LE(local + 26) + zip.readUInt16LE(local + 28);
      const data = zip.subarray(start, start + size);
      return (method === 8 ? inflateRawSync(data) : data).toString("utf8");
    }
    at += 46 + nameLength + zip.readUInt16LE(at + 30) + zip.readUInt16LE(at + 32);
  }
  return undefined;
}


// Deterministic gzip pre-compression for the UI build.
//
// Every byte in ui_dist is embedded in the Go binary, so each asset is stored
// ONCE: as <file>.gz when that is smaller, as the plain file when it is not
// (png, woff2). The server (internal/server/ui.go) sends the gzip bytes as they
// are and unpacks them for a client that does not accept gzip.
//
// No brotli copies: browsers accept brotli only over https or localhost, so a
// phone on plain http over the LAN needs the gzip anyway, and Go's standard
// library cannot unpack brotli.
//
// The plain file is deleted only after its .gz has been read back from disk and
// matched byte for byte. That check is not a formality: two parallel
// `vite-plugin-compression2` instances once shipped corrupt siblings that broke
// lazy chunk loading, and with no plain copy left, a bad .gz has no fallback.
//
// Run automatically by `npm run build` (wired in package.json).

import { gzipSync, gunzipSync } from "node:zlib";
import { readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const OUT_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "internal", "server", "ui_dist");
const THRESHOLD = 1024; // leave smaller files alone
const MIN_SAVING = 0.05; // gzip must save at least this much to be worth it

function walk(dir, out = []) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, entry.name);
    if (entry.isDirectory()) walk(p, out);
    else out.push(p);
  }
  return out;
}

let compressed = 0;
let before = 0;
let after = 0;
for (const file of walk(OUT_DIR)) {
  if (file.endsWith(".gz")) continue;
  const size = statSync(file).size;
  before += size;
  after += size;
  if (size <= THRESHOLD) continue;

  const data = readFileSync(file);
  const gz = gzipSync(data, { level: 9 });
  if (gz.length > data.length * (1 - MIN_SAVING)) continue;

  const gzFile = file + ".gz";
  writeFileSync(gzFile, gz);
  if (!gunzipSync(readFileSync(gzFile)).equals(data)) {
    rmSync(gzFile);
    console.error(`compress-assets: ${relative(OUT_DIR, gzFile)} does not unpack to the original, stopping`);
    process.exit(1);
  }
  rmSync(file);
  after += gz.length - size;
  compressed++;
}

const mb = (n) => (n / 1e6).toFixed(1);
console.log(`compress-assets: ${compressed} files compressed and verified, ${mb(before)} MB -> ${mb(after)} MB`);

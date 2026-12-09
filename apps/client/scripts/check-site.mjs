// Fails when site/ is missing a file the client asks for, or when a worker in site/ drifts from src/.
// Catches the class of bug where heroes didn't render because site/heroworker.js was never copied.
import { readFileSync, existsSync } from "node:fs";
import { fileURLToPath } from "node:url";

const APP = fileURLToPath(new URL("..", import.meta.url)); // apps/client/

const SITE = `${APP}site`;
// Deliberately not served locally: sw.js pins /ref/* art in a cache that never refreshes during development;
// the client swallows the failed register().
const SKIP = new Set(["/sw.js"]);
const read = (p) => readFileSync(p, "utf8");
const errors = [];

const refs = new Set();
const literal = /["'`](\/[\w./-]+\.(?:js|json|png|webmanifest|html|ogg|css))["'`]/g;
for (const f of ["index.html", "app/app.js"]) {
  for (const m of read(`${SITE}/${f}`).matchAll(literal)) refs.add(m[1]);
}
for (const icon of JSON.parse(read(`${SITE}/manifest.webmanifest`)).icons) refs.add(icon.src);
for (const a of JSON.parse(read(`${SITE}/audio/manifest.json`)).assets) refs.add(`/audio/${a.file}`);

for (const p of refs) {
  if (!SKIP.has(p) && !existsSync(SITE + p)) errors.push(`missing: ${SITE}${p}`);
}

// Workers are served as-is, so the readable copy in src/ must match byte for byte.
for (const w of ["heroworker.js", "clock.js"]) {
  if (!existsSync(`${SITE}/${w}`) || read(`${APP}src/${w}`) !== read(`${SITE}/${w}`)) {
    errors.push(`out of sync: src/${w} vs ${SITE}/${w}`);
  }
}

if (errors.length) {
  console.error(errors.join("\n"));
  process.exit(1);
}
console.log(`ok: ${refs.size} referenced paths present, workers in sync`);

// Exports a zone's collision grid from the client's own map generator so the dev backend walls match the
// client exactly. Loads the page in headless chromium with app.js patched to expose I0 (zone -> map).
// Usage: node scripts/extract-map.mjs [zone ...]   (server.mjs must be running on BASE, default :8080)
// Writes scripts/data/maps.json: { zone: { w, h, spawn: {tx, ty}, tiles: base64 Uint8Array } }.
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const BASE = process.env.BASE || "http://127.0.0.1:8080";
const ZONES = process.argv.slice(2).length ? process.argv.slice(2) : ["eldoria"];
const HOOK = "function I0(e){"; // top-level declaration in the bundle's IIFE; a statement before it sees I0 (hoisted)
const OUT = "scripts/data/maps.json";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const bundle = readFileSync("site/app/app.js", "utf8");
if (!bundle.includes(HOOK)) throw new Error(`hook "${HOOK}" not found in site/app/app.js; update HOOK for this build`);
const patched = bundle.replace(HOOK, `window.__mlZone=(z)=>I0(z);${HOOK}`);

const profile = mkdtempSync(join(tmpdir(), "mythlore-map-"));
const port = 9800 + Math.floor(Math.random() * 100);
const chrome = spawn(process.env.CHROME || "chromium", ["--headless=new", `--remote-debugging-port=${port}`,
  `--user-data-dir=${profile}`, "--no-first-run", "about:blank"], { stdio: "ignore" });

let ws;
try {
  let target;
  for (let i = 0; i < 50 && !target; i++) {
    await sleep(200);
    target = await fetch(`http://127.0.0.1:${port}/json/list`).then((r) => r.json()).then((l) => l.find((t) => t.type === "page")).catch(() => null);
  }
  if (!target) throw new Error("chromium did not start");
  ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  let nextId = 1;
  const waiters = new Map();
  const send = (method, params = {}) => new Promise((r) => { const id = nextId++; waiters.set(id, r); ws.send(JSON.stringify({ id, method, params })); });
  ws.onmessage = (m) => {
    const msg = JSON.parse(m.data);
    if (msg.id && waiters.has(msg.id)) { waiters.get(msg.id)(msg); waiters.delete(msg.id); return; }
    if (msg.method === "Fetch.requestPaused") {
      send("Fetch.fulfillRequest", { requestId: msg.params.requestId, responseCode: 200,
        responseHeaders: [{ name: "content-type", value: "text/javascript" }], body: Buffer.from(patched).toString("base64") });
    }
  };
  await send("Fetch.enable", { patterns: [{ urlPattern: "*/app/app.js*" }] });
  await send("Page.navigate", { url: BASE + "/" });
  await sleep(3000);

  const maps = {};
  for (const zone of ZONES) {
    const r = await send("Runtime.evaluate", { returnByValue: true, expression: `(() => {
      const m = window.__mlZone(${JSON.stringify(zone)});
      let s = ""; for (const b of m.tiles) s += String.fromCharCode(b);
      return { w: m.w, h: m.h, spawn: m.def.spawn, tiles: btoa(s) };
    })()` });
    const v = r.result?.result?.value;
    if (!v) throw new Error(`zone ${zone}: ${JSON.stringify(r.result?.exceptionDetails?.exception?.description ?? r)}`);
    maps[zone] = v;
    console.log(`${zone}: ${v.w}x${v.h}`);
  }
  mkdirSync("scripts/data", { recursive: true });
  writeFileSync(OUT, JSON.stringify(maps) + "\n");
  console.log(`wrote ${OUT}`);
} finally {
  ws?.close();
  chrome.kill();
  await sleep(300);
  rmSync(profile, { recursive: true, force: true });
}

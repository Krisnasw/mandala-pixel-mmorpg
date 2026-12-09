// Exports game data from the client bundle's own runtime, so the Go backend uses exactly the client's
// maps, monsters, spawn tables, class stats and EXP curve instead of a hand-copied (and drifting) version.
// Loads the page in headless chromium with app.js patched to expose bundle-scope values on window.
// Usage: node tools/extract-data.mjs   (apps/client/server.mjs must be running on BASE, default :8080; needs chromium)
// Writes apps/backend/data/game.json and the item rule test vectors in internal/domain/item/testdata/.
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const BASE = process.env.BASE || "http://127.0.0.1:8080";
const ROOT = fileURLToPath(new URL("..", import.meta.url));
const OUT = `${ROOT}apps/backend/data/game.json`;
const VECTORS = `${ROOT}apps/backend/internal/domain/item/testdata/client_vectors.json`;
// Top-level declaration in the bundle's IIFE: a statement placed before it can see every top-level binding.
// Rename here if a new build minifies these differently (check with grep on apps/client/site/app/app.js).
const HOOK = "function I0(e){";
const EXPOSE = "window.__ml={zone:(z)=>I0(z),te:()=>te,qr:()=>qr,fe:()=>fe,Ve:()=>Ve,up:(j,l,w)=>up(j,l,w),AC:(l)=>AC(l),G4:()=>G4,du:()=>du," +
  "items:()=>({list:Go,stats:Cm,aff:Yh,affRange:B5,rarMul:Pz,affCount:wT,slotMul:gle,affSlotMul:ple,round2:cBe," +
  "upMul:yle,divine:Tc,setFrom:Wz,maxIlvl:Oz,slots:$r,loot:H5,goldMul:x3,scrollChance:TT,potions:xT,potionCdMs:vl," +
  "rageFromPotion:Iz,bagSize:Bd,sets:fle,merchantRange:Dz,essenceChance:_T," +
  "essences:{always:AT,banded:Lz.map((i)=>({id:i,band:on[i.slice(4)].band}))}}),vr:(z)=>vr(z),y3:(r,b,l,n)=>y3(r,b,l,n)," +
  "wBe:(r,l,e,j)=>wBe(r,l,e,j),j5:(i)=>j5(i),Sle:(eq)=>Sle(eq),wp:(i)=>wp(i),G5:(i,j,l)=>G5(i,j,l),zz:(s)=>zz(s)};";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const bundle = readFileSync(`${ROOT}apps/client/site/app/app.js`, "utf8");
if (bundle.split(HOOK).length !== 2) throw new Error(`hook "${HOOK}" must occur exactly once in app.js`);
const patched = bundle.replace(HOOK, EXPOSE + HOOK);

// Runs in the page: everything the backend needs, as plain JSON.
const COLLECT = `(() => {
  const ml = window.__ml, te = ml.te(), Ve = ml.Ve(), maxLevel = ml.G4();
  const zones = {}, failed = [];
  for (const id of Object.keys(te)) {
    let m; try { m = ml.zone(id); } catch (e) { failed.push(id + ": " + e.message); continue; }
    let s = ""; for (const b of m.tiles) s += String.fromCharCode(b);
    const d = m.def;
    zones[id] = { id, name: d.name, kind: d.kind ?? "field", level: d.level, w: m.w, h: m.h, spawn: d.spawn,
      town: d.town ?? null, sanctuary: d.sanctuary ?? null, safe: d.safe ?? null,
      portals: d.portals ?? [], tiles: btoa(s) };
  }
  const jobs = {};
  for (const [id, j] of Object.entries(Ve)) {
    const weapons = (j.weapons ?? [{}]).map((_, w) => {
      const rows = [];
      for (let l = 1; l <= maxLevel; l++) rows.push(ml.up(id, l, w));
      return rows;
    });
    jobs[id] = { id, name: j.name, resource: j.resource, weapons };
  }
  const expNext = [0];
  for (let l = 1; l <= maxLevel; l++) expNext.push(ml.AC(l));
  const blocking = ml.du().map((v, i) => v ? i : -1).filter((i) => i >= 0);
  const it = ml.items();
  const merchants = {};
  for (const id of Object.keys(zones)) {
    const m = (ml.vr(id) ?? []).filter((o) => o.kind === "merchant").map((o) => ({ x: o.x, y: o.y }));
    if (m.length) merchants[id] = m;
  }
  const items = { ...it, list: JSON.parse(JSON.stringify(it.list)), merchants };

  // Test vectors: the client's own answers for the item rules the Go port must reproduce. Each case records
  // the random numbers it consumed, so the Go test replays exactly the same rolls.
  let seed = 12345;
  const next = () => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed / 2147483648; };
  const taped = () => { const tape = []; return { tape, rng: () => { const v = next(); tape.push(v); return v; } }; };
  const equip = it.list.filter((d) => d.kind === "equip" && !d.unique);
  const rolls = [];
  for (let i = 0; i < 60; i++) {
    const { tape, rng } = taped();
    const base = equip[(i * 7) % equip.length].id, ilvl = 1 + (i * 13) % 200, rar = i % 6;
    const item = ml.y3(rng, base, ilvl, rar);
    rolls.push({ tape, base, ilvl, rar, item, stats: ml.j5(item), price: ml.wp(item) });
  }
  const loots = [];
  const jobIds = Object.keys(Ve);
  for (let i = 0; i < 60; i++) {
    const { tape, rng } = taped();
    const level = 1 + (i * 11) % 150, elite = i % 4 === 0, job = jobIds[i % jobIds.length];
    loots.push({ tape, level, elite, job, out: ml.wBe(rng, level, elite, job) });
  }
  const gear = rolls.slice(0, 12).map((r) => r.item);
  const eq = {};
  for (const g of gear) { const slot = it.list.find((d) => d.id === g.base).slot; if (!eq[slot]) eq[slot] = g; }
  const checks = rolls.slice(0, 30).map((r, i) => ({ item: r.item, job: jobIds[i % jobIds.length], level: 1 + (i * 17) % 200,
    why: ml.G5(r.item, jobIds[i % jobIds.length], 1 + (i * 17) % 200) }));
  const setNames = ["a", "uid-1", "x9f3", "longsword17"].map((s) => ({ s, set: ml.zz(s) }));
  const vectors = { rolls, loots, gear: { eq, stats: ml.Sle(eq) }, checks, setNames,
    sell: ["hp_potion", "mana_potion", "upgrade_stone"].map((b) => ({ base: b, price: ml.wp({ base: b, qty: 1 }) })) };

  return { maxLevel, blocking, expNext, jobs, monsters: ml.fe(), spawns: ml.qr(), zones, items, vectors, failed };
})()`;

const profile = mkdtempSync(join(tmpdir(), "mythlore-data-"));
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

  const r = await send("Runtime.evaluate", { expression: COLLECT, returnByValue: true });
  const data = r.result?.result?.value;
  if (!data) throw new Error(JSON.stringify(r.result?.exceptionDetails?.exception?.description ?? r).slice(0, 500));
  const { failed, vectors, ...game } = data;
  writeFileSync(OUT, JSON.stringify(game) + "\n");
  writeFileSync(VECTORS, JSON.stringify(vectors) + "\n");
  console.log(`wrote ${OUT}: ${Object.keys(game.zones).length} zones, ${Object.keys(game.monsters).length} monsters, ` +
    `${Object.keys(game.jobs).length} jobs, max level ${game.maxLevel}`);
  if (failed.length) console.log(`zones skipped (generator needs extra context):\n  ${failed.join("\n  ")}`);
} finally {
  ws?.close();
  chrome.kill();
  await sleep(300);
  rmSync(profile, { recursive: true, force: true });
}

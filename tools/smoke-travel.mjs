// End-to-end zone change check without a browser: a bot registers, is raised to level 10 in the LOCAL
// database (every Eldoria portal is level-gated), walks (BFS) onto the portal to Starfields, expects a
// new welcome in Starfields, then reconnects and expects to still be there.
// Usage: node tools/smoke-travel.mjs [baseUrl] [account.json]
// Needs psql and DATABASE_URL (default: the scripts/devdb.sh cluster). Never point it at production.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const BASE = process.argv[2] || "http://127.0.0.1:8080";
const DB = process.env.DATABASE_URL || "postgres://mythlore@127.0.0.1:5440/mythlore?sslmode=disable";
const ROOT = fileURLToPath(new URL("..", import.meta.url));
const game = JSON.parse(readFileSync(`${ROOT}apps/backend/data/game.json`, "utf8"));
const blocking = new Set(game.blocking);
const T = 32, FROM = "eldoria", TO = "starfields";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const fail = (msg) => { console.error(`FAIL: ${msg}`); process.exit(1); };
if (!/@(127\.0\.0\.1|localhost)[:/]/.test(DB)) fail("DATABASE_URL must be a local database");

async function api(path, body, token) {
  const r = await fetch(BASE + path, {
    method: body ? "POST" : "GET",
    headers: { "content-type": "application/json", ...(token ? { authorization: `Bearer ${token}` } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(`${path} ${r.status} ${JSON.stringify(j)}`);
  return j;
}

// Shortest tile path in zone z from (sx,sy) to (gx,gy); the goal tile itself may be a portal.
function bfs(z, sx, sy, gx, gy) {
  const tiles = Buffer.from(z.tiles, "base64");
  const ok = (x, y) => x >= 0 && y >= 0 && x < z.w && y < z.h && (!blocking.has(tiles[x + y * z.w]) || (x === gx && y === gy));
  const prev = new Int32Array(z.w * z.h).fill(-1), start = sx + sy * z.w, goal = gx + gy * z.w;
  prev[start] = start;
  const q = [start];
  for (let i = 0; i < q.length; i++) {
    const cur = q[i];
    if (cur === goal) {
      const path = [];
      for (let c = cur; c !== start; c = prev[c]) path.push([c % z.w, (c / z.w) | 0]);
      return path.reverse();
    }
    const cx = cur % z.w, cy = (cur / z.w) | 0;
    for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
      const nx = cx + dx, ny = cy + dy, n = nx + ny * z.w;
      if (ok(nx, ny) && prev[n] < 0) { prev[n] = cur; q.push(n); }
    }
  }
  return null;
}

function connect(token, characterId) {
  const s = { welcomes: [], x: 0, y: 0, no: [] };
  const ws = new WebSocket(BASE.replace(/^http/, "ws") + "/ws");
  ws.onopen = () => ws.send(JSON.stringify({ t: "join", token, characterId, v: 2 }));
  ws.onmessage = (ev) => {
    const m = JSON.parse(ev.data);
    if (m.t === "welcome") { s.welcomes.push(m); s.x = m.x; s.y = m.y; }
    if (m.t === "snap") { s.x = m.x; s.y = m.y; }
    if (m.t === "no") s.no.push(m.why);
  };
  s.ws = ws;
  s.send = (o) => ws.readyState === 1 && ws.send(JSON.stringify(o));
  return s;
}

// fieldChar makes a character that starts in Eldoria: only an account that already has one may skip the
// prologue (the client's proSkip), so a throwaway first character comes first.
const fieldChar = async (token, name, job) => {
  await api("/api/characters", { name: `Pro${Math.floor(Math.random() * 1e9)}`, job, appearance: {} }, token);
  return (await api("/api/characters", { name, job, appearance: {}, skip: true }, token)).character;
};
const user = `trv${Date.now() % 1e8}`;
const { token } = await api("/api/register", { username: user, password: "smoke-pass-1" });
const character = await fieldChar(token, `Trv${Date.now() % 1e5}`, "ranger");
execFileSync("psql", [DB, "-qAtc", `UPDATE game.characters SET level = 10 WHERE id = ${Number(character.id)}`]);

const s = connect(token, character.id);
for (let i = 0; i < 50 && !s.welcomes.length; i++) await sleep(100);
if (s.welcomes[0]?.zone !== FROM) fail(`expected to join in ${FROM}: ${JSON.stringify(s.welcomes[0]?.zone)}`);

const portal = game.zones[FROM].portals.find((p) => p.to === TO);
const path = bfs(game.zones[FROM], Math.floor(s.x / T), Math.floor(s.y / T), portal.tx, portal.ty);
if (!path) fail(`no path to the ${TO} portal`);
console.log(`walking ${path.length} tiles to the ${TO} portal at ${portal.tx},${portal.ty}`);
let seq = 0;
const deadline = Date.now() + 120_000;
while (s.welcomes.length < 2 && Date.now() < deadline) {
  while (path.length > 1 && Math.hypot(path[0][0] * T + 16 - s.x, path[0][1] * T + 16 - s.y) < 9) path.shift(); // > one step: no oscillation
  const [tx, ty] = path[0];
  const dx = tx * T + 16 - s.x, dy = ty * T + 16 - s.y;
  // One axis at a time: a diagonal step clips wall corners with the 20x20 collision box.
  // Within half a step on an axis counts as there, or the bot overshoots back and forth forever.
  const ax = Math.abs(dx) > 4.5 ? Math.sign(dx) : 0, ay = Math.abs(dy) > 4.5 ? Math.sign(dy) : 0;
  const alongX = ax !== 0 && (ay === 0 || Math.abs(dx) < Math.abs(dy)); // centre on the minor axis first
  s.send({ t: "in", s: ++seq, x: alongX ? ax : 0, y: alongX ? 0 : ay, r: 1 });
  await sleep(50);
}
const arrived = s.welcomes[1];
if (!arrived) fail(`no zone change at ${s.x},${s.y} (tile ${Math.floor(s.x / T)},${Math.floor(s.y / T)}; refusals: ${s.no.join("; ") || "none"})`);
if (arrived.zone !== TO) fail(`arrived in ${arrived.zone}, not ${TO}`);
const want = [portal.toTx * T + 16, portal.toTy * T + 16];
console.log(`arrived in ${arrived.zone} at ${arrived.x},${arrived.y} (portal target ${want})`);
await sleep(500);
s.ws.close();

await sleep(500);
const s2 = connect(token, character.id);
for (let i = 0; i < 50 && !s2.welcomes.length; i++) await sleep(100);
if (s2.welcomes[0]?.zone !== TO) fail(`zone not saved: rejoined in ${s2.welcomes[0]?.zone}`);
console.log(`reconnected in ${s2.welcomes[0].zone}`);
s2.ws.close();
if (process.argv[3]) writeFileSync(process.argv[3], JSON.stringify({ token, characterId: character.id }));
console.log("ok");

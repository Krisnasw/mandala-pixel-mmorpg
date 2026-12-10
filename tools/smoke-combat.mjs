// End-to-end combat check without a browser: a bot registers, joins, walks (BFS over the same collision grid
// the server uses) to the nearest monster, attacks it until it dies, and checks it got EXP, then reconnects
// and checks the EXP was saved. Exits non-zero on any failure.
// Usage: node tools/smoke-combat.mjs [baseUrl] [account.json]
// With account.json, saves {token, characterId} so tools/smoke-play.mjs can log in next to the monsters.
import { readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const BASE = process.argv[2] || "http://127.0.0.1:8080";
const ROOT = fileURLToPath(new URL("..", import.meta.url));
const game = JSON.parse(readFileSync(`${ROOT}apps/backend/data/game.json`, "utf8"));
const zone = game.zones.eldoria;
const tiles = Buffer.from(zone.tiles, "base64");
const blocking = new Set(game.blocking);
const T = 32, MON_BASE = 2 ** 30;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const walkable = (tx, ty) => tx >= 0 && ty >= 0 && tx < zone.w && ty < zone.h && !blocking.has(tiles[tx + ty * zone.w]);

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

// Shortest tile path from (sx,sy) to any tile within `near` tiles of (gx,gy).
function bfs(sx, sy, gx, gy, near = 1) {
  const prev = new Int32Array(zone.w * zone.h).fill(-1);
  const start = sx + sy * zone.w;
  prev[start] = start;
  const q = [start];
  for (let i = 0; i < q.length; i++) {
    const cur = q[i], cx = cur % zone.w, cy = (cur / zone.w) | 0;
    if (Math.abs(cx - gx) <= near && Math.abs(cy - gy) <= near) {
      const path = [];
      for (let c = cur; c !== start; c = prev[c]) path.push([c % zone.w, (c / zone.w) | 0]);
      return path.reverse();
    }
    for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
      const nx = cx + dx, ny = cy + dy, n = nx + ny * zone.w;
      if (walkable(nx, ny) && prev[n] < 0) { prev[n] = cur; q.push(n); }
    }
  }
  return null;
}

function connect(token, characterId) {
  const s = { me: null, x: 0, y: 0, mons: new Map(), dmByMe: 0, xp: 0, exp: 0, welcome: null, kicked: "", loot: [], inv: null };
  const ws = new WebSocket(BASE.replace(/^http/, "ws") + "/ws");
  ws.onopen = () => ws.send(JSON.stringify({ t: "join", token, characterId, v: 2 }));
  ws.onmessage = (ev) => {
    const m = JSON.parse(ev.data);
    if (m.t === "welcome") { s.welcome = m; s.me = m.self.id; s.x = m.x; s.y = m.y; s.exp = m.exp; s.inv = m; }
    if (m.t === "loot") s.loot.push(m);
    if (m.t === "inv") s.inv = m;
    if (m.t === "kick") s.kicked = m.reason;
    if (m.t !== "snap") return;
    s.x = m.x; s.y = m.y; s.exp = m.me.exp;
    if (m.me.xp) s.xp += m.me.xp;
    for (const a of m.add ?? []) if (a.id >= MON_BASE) s.mons.set(a.id, { ...a });
    for (const id of m.rm ?? []) s.mons.delete(id);
    for (const [id, x, y] of m.mv ?? []) { const o = s.mons.get(id); if (o) { o.x = x; o.y = y; } }
    for (const [id, hp] of m.hp ?? []) { const o = s.mons.get(id); if (o) o.hp = hp; }
    for (const [target, amount, , src] of m.dm ?? []) if (src === s.me && amount > 0 && s.mons.has(target)) s.dmByMe++;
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
const fail = (msg) => { console.error(`FAIL: ${msg}`); process.exit(1); };
const user = `bot${Date.now() % 1e8}`;
const { token } = await api("/api/register", { username: user, password: "smoke-pass-1" });
const character = await fieldChar(token, `Bot${Date.now() % 1e5}`, "knight");

const s = connect(token, character.id);
for (let i = 0; i < 50 && !s.welcome; i++) await sleep(100);
if (!s.welcome) fail(`no welcome ${s.kicked}`);
const range = s.welcome.stats.range;
if (!s.welcome.eq?.weapon) fail("a character must start with its class weapon equipped");
console.log(`joined at ${s.x},${s.y}; ${s.mons.size} monsters visible`);

let seq = 0, target = null, path = [], lastPlan = 0, killed = false;
const deadline = Date.now() + 120_000;
while (!killed && Date.now() < deadline) {
  const now = Date.now();
  if (!target || !s.mons.get(target.id) || s.mons.get(target.id).hp <= 0) {
    // EXP goes to the killer: if another player took this kill, just pick a new target.
    if (target && s.mons.get(target.id)?.hp <= 0) {
      await sleep(200);
      if (s.xp > 0) { killed = true; break; }
    }
    target = [...s.mons.values()].filter((m) => m.hp > 0 && game.monsters[m.mt].aggro === 0)
      .sort((a, b) => Math.hypot(a.x - s.x, a.y - s.y) - Math.hypot(b.x - s.x, b.y - s.y))[0];
    if (!target) fail("no passive monster to fight");
    s.send({ t: "tgt", id: target.id });
    lastPlan = 0;
  }
  const m = s.mons.get(target.id);
  const dist = Math.hypot(m.x - s.x, m.y - s.y) - game.monsters[m.mt].radius;
  if (dist <= range) {
    s.send({ t: "act", k: 0 });
    await sleep(300);
    continue;
  }
  if (now - lastPlan > 700) {
    path = bfs(Math.floor(s.x / T), Math.floor(s.y / T), Math.floor(m.x / T), Math.floor(m.y / T)) ?? [];
    lastPlan = now;
    if (!path.length) { // reached the tile next to it: close the last gap directly
      path = [[Math.floor(m.x / T), Math.floor(m.y / T)]];
    }
  }
  while (path.length && Math.hypot(path[0][0] * T + 16 - s.x, path[0][1] * T + 16 - s.y) < 4) path.shift();
  const [tx, ty] = path[0] ?? [Math.floor(m.x / T), Math.floor(m.y / T)];
  const dx = tx * T + 16 - s.x, dy = ty * T + 16 - s.y;
  s.send({ t: "in", s: ++seq, x: Math.abs(dx) > 3 ? Math.sign(dx) : 0, y: Math.abs(dy) > 3 ? Math.sign(dy) : 0, r: 1 });
  await sleep(50);
}
if (!killed) fail(`no kill within the time limit (damage dealt: ${s.dmByMe} hits; last target ${target?.mt} hp ${s.mons.get(target?.id)?.hp}, ${s.mons.size} monsters in view)`);
await sleep(300);
if (s.dmByMe === 0) fail("killed without any damage entry from the bot");
if (s.xp <= 0) fail("no EXP float after the kill");
console.log(`killed ${target.mt} with ${s.dmByMe} hits, +${s.xp} EXP (exp now ${s.exp})`);
for (let i = 0; i < 20 && !s.loot.length; i++) await sleep(100);
const bagAfterKill = JSON.stringify(s.inv.inv), goldAfterKill = s.inv.gold;
console.log(`loot: ${s.loot.map((l) => `+${l.gold} gold, ${l.items.map((it) => it.base).join(", ") || "no items"}`).join(" / ") || "nothing"};` +
  ` bag ${s.inv.inv.length} stacks, ${goldAfterKill} gold`);
const expAfterKill = s.exp;
s.ws.close();

// Reconnect: the EXP must have been saved when the bot left.
await sleep(500);
const s2 = connect(token, character.id);
for (let i = 0; i < 50 && !s2.welcome; i++) await sleep(100);
if (!s2.welcome) fail("no welcome on reconnect");
if (s2.welcome.exp !== expAfterKill && s2.welcome.self.level === 1) fail(`exp not persisted: ${s2.welcome.exp} != ${expAfterKill}`);
if (JSON.stringify(s2.welcome.inv) !== bagAfterKill || s2.welcome.gold !== goldAfterKill) fail("bag or gold not persisted");
console.log(`reconnected: level ${s2.welcome.self.level}, exp ${s2.welcome.exp}, at ${s2.welcome.x},${s2.welcome.y}`);
s2.ws.close();
if (process.argv[3]) writeFileSync(process.argv[3], JSON.stringify({ token, characterId: character.id }));
console.log("ok");

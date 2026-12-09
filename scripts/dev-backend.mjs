// Local dev backend: just enough of the MYTH LORE HTTP API for register/login, the character list and
// character creation, plus a minimal /ws game world, so the client can be tested without touching production.
// shortcut: in-memory; the /ws world is one town with walking and chat only. Replace with the real backend when available.
import http from "node:http";
import { readFileSync } from "node:fs";
import { createHash, randomBytes, randomUUID, scryptSync, timingSafeEqual } from "node:crypto";

const PORT = Number(process.env.BACKEND_PORT || 8081);
const MAX_CHARS = 4;
const JOBS = ["knight", "mage", "ranger", "assassin", "cleric", "berserker"]; // client Ve keys
const users = new Map(); // username -> { salt, hash, characters: [] }
const tokens = new Map(); // token -> username
let nextId = 1;

const hashPw = (pw, salt) => scryptSync(pw, salt, 32);

function send(res, status, body) {
  res.writeHead(status, { "content-type": "application/json" });
  res.end(JSON.stringify(body));
}

async function readJson(req) {
  let raw = "";
  for await (const chunk of req) {
    raw += chunk;
    if (raw.length > 64 * 1024) throw new Error("body too large");
  }
  try { return raw ? JSON.parse(raw) : {}; } catch { return {}; }
}

function userOf(req) {
  const m = /^Bearer (.+)$/.exec(req.headers.authorization || "");
  const name = m && tokens.get(m[1]);
  return name ? users.get(name) : null;
}

function issueToken(username) {
  const token = randomBytes(24).toString("hex");
  tokens.set(token, username);
  return token;
}

const routes = {
  "GET /api/config": () => [200, {}],

  "POST /api/register": (_u, b) => {
    const username = String(b.username ?? "").trim();
    const password = String(b.password ?? "");
    if (!/^\w{3,20}$/.test(username)) return [400, { error: "Username must be 3-20 letters, digits or _" }];
    if (password.length < 6) return [400, { error: "Password must be at least 6 characters" }];
    if (users.has(username.toLowerCase())) return [409, { error: "Username taken" }];
    const salt = randomBytes(16);
    users.set(username.toLowerCase(), { salt, hash: hashPw(password, salt), characters: [], settings: null });
    return [200, { token: issueToken(username.toLowerCase()) }];
  },

  "POST /api/login": (_u, b) => {
    const key = String(b.username ?? "").trim().toLowerCase();
    const u = users.get(key);
    if (!u || !timingSafeEqual(u.hash, hashPw(String(b.password ?? ""), u.salt))) {
      return [401, { error: "Invalid username or password" }];
    }
    return [200, { token: issueToken(key) }];
  },

  "POST /api/logout": () => [200, {}],
  "GET /api/account": (u) => (u ? [200, { hasPassword: true, google: null, googleEnabled: false }] : [401, {}]),
  "GET /api/settings": (u) => (u ? [200, { gameSaved: !!u.settings, game: u.settings }] : [401, {}]),
  "PUT /api/settings": (u, b) => {
    if (!u) return [401, {}];
    u.settings = b.game ?? null;
    return [200, {}];
  },

  "GET /api/characters": (u) => (u ? [200, { characters: u.characters, max: MAX_CHARS, prologue: false }] : [401, {}]),

  "POST /api/characters": (u, b) => {
    if (!u) return [401, {}];
    const name = String(b.name ?? "").trim();
    if (!/^[\p{L}\p{N}_ ]{2,16}$/u.test(name)) return [400, { error: "Name must be 2-16 letters or digits" }];
    if (!JOBS.includes(b.job)) return [400, { error: "Pick a class" }];
    if (u.characters.length >= MAX_CHARS) return [400, { error: "Character limit reached" }];
    const taken = [...users.values()].some((x) => x.characters.some((c) => c.name.toLowerCase() === name.toLowerCase()));
    if (taken) return [409, { error: "Name taken" }];
    const character = {
      id: nextId++, uuid: randomUUID(), name, job: b.job, stage: 1, level: 1,
      appearance: b.appearance ?? {}, afk: null,
    };
    u.characters.push(character);
    return [200, { character }];
  },

  "POST /api/characters/delete": (u, b) => {
    if (!u) return [401, {}];
    u.characters = u.characters.filter((c) => c.id !== b.id);
    return [200, {}];
  },

  "POST /api/characters/afk/stop": (u) => (u ? [200, { afk: null }] : [401, {}]),
  "POST /api/clienterr": () => [200, {}],
};

// --- WebSocket framing (RFC 6455, text frames only; enough for the client's JSON protocol) ---
function wsText(str) {
  const p = Buffer.from(str);
  const n = p.length;
  const head = n < 126 ? Buffer.from([0x81, n])
    : n < 65536 ? Buffer.from([0x81, 126, n >> 8, n & 255])
    : Buffer.concat([Buffer.from([0x81, 127]), (() => { const b = Buffer.alloc(8); b.writeBigUInt64BE(BigInt(n)); return b; })()]);
  return Buffer.concat([head, p]);
}

// Yields [opcode, payload] for each complete client frame in buf; returns the unconsumed rest.
function wsParse(buf, onFrame) {
  while (buf.length >= 2) {
    const op = buf[0] & 15, masked = buf[1] & 128;
    let len = buf[1] & 127, off = 2;
    if (len === 126) { if (buf.length < 4) break; len = buf.readUInt16BE(2); off = 4; }
    else if (len === 127) { if (buf.length < 10) break; len = Number(buf.readBigUInt64BE(2)); off = 10; }
    if (len > 1 << 20) throw new Error("frame too large");
    const need = off + (masked ? 4 : 0) + len;
    if (buf.length < need) break;
    const payload = Buffer.from(buf.subarray(need - len, need));
    if (masked) for (let i = 0; i < len; i++) payload[i] ^= buf[off + (i & 3)];
    onFrame(op, payload);
    buf = buf.subarray(need);
  }
  return buf;
}

// --- Game world: one shared town, walking and chat. No monsters, combat or items yet. ---
const TICK_MS = 50;
const ZONE = "eldoria";
// Collision grid generated by the client itself (scripts/extract-map.mjs), so server walls match the client's.
const MAP = (() => {
  const m = JSON.parse(readFileSync(new URL("./data/maps.json", import.meta.url), "utf8"))[ZONE];
  return { w: m.w, h: m.h, spawn: m.spawn, tiles: Buffer.from(m.tiles, "base64") };
})();
const SPAWN = { x: MAP.spawn.tx * 32 + 16, y: MAP.spawn.ty * 32 + 16 };
const BLOCKING = new Set([2, 3, 4, 5, 9, 11]); // client du[]
const tileAt = (tx, ty) => (tx < 0 || ty < 0 || tx >= MAP.w || ty >= MAP.h ? 3 : MAP.tiles[tx + ty * MAP.w]);

// Port of the client's A2: a 20x20 box around the feet must not touch a blocking tile.
function blocked(x, y) {
  for (let ty = Math.floor((y - 10) / 32); ty <= Math.floor((y + 10 - 0.01) / 32); ty++) {
    for (let tx = Math.floor((x - 10) / 32); tx <= Math.floor((x + 10 - 0.01) / 32); tx++) {
      if (BLOCKING.has(tileAt(tx, ty))) return true;
    }
  }
  return false;
}
const players = new Map(); // character id -> player
const tick = () => Math.floor(Date.now() / TICK_MS);
const round2 = (v) => Math.round(v * 100) / 100;

function baseStats(level) {
  const maxHp = 100 + level * 20;
  return { maxHp, maxRes: 50 + level * 5, atk: 10 + level * 2, def: 5 + level, range: 40, moveMul: 1, critPct: 5, aspd: 1 };
}

function welcome(pl) {
  const c = pl.char;
  return {
    t: "welcome", zone: ZONE, channel: 1, x: pl.x, y: pl.y, hp: pl.hp, fxs: 1,
    self: { id: c.id, uuid: c.uuid, name: c.name, job: c.job, level: c.level, stage: c.stage, ap: c.appearance },
    stats: pl.stats, res: pl.stats.maxRes, exp: 0, next: 100, gold: 0,
    build: { skills: {}, runes: { slots: [null], lv: {}, xp: {} } },
    inv: [], eq: {}, disc: [],
    auto: { skillList: [], bar: [] },
  };
}

// Remote-player entry for other clients' snapshots.
const remote = (pl) => ({
  id: pl.char.id, name: pl.char.name, job: pl.char.job, level: pl.char.level, stage: pl.char.stage,
  ap: pl.char.appearance, x: pl.x, y: pl.y, d: pl.d, hp: pl.hp, mhp: pl.stats.maxHp, st: [],
});

function broadcastChat(from, text) {
  for (const pl of players.values()) {
    pl.send({ t: "chat", ch: "zone", from: from.char.name, id: from.char.id, text });
  }
}

// Same step and per-axis collision as the client's f3/h3, so its prediction never needs correcting.
function applyInput(pl, m) {
  const dx = Math.sign(m.x || 0), dy = Math.sign(m.y || 0);
  pl.ack = Math.max(pl.ack, Number(m.s) || 0);
  if (!dx && !dy) return;
  const step = round2((m.r === 1 ? 160 : 96) * TICK_MS / 1000 * pl.stats.moveMul) * (dx && dy ? Math.SQRT1_2 : 1);
  const nx = round2(pl.x + dx * step);
  if (!blocked(nx, pl.y)) pl.x = nx;
  const ny = round2(pl.y + dy * step);
  if (!blocked(pl.x, ny)) pl.y = ny;
  pl.d = dx < 0 ? 1 : dx > 0 ? 2 : dy < 0 ? 3 : 0;
  pl.moved = true;
}

setInterval(() => {
  const k = tick();
  const list = [...players.values()];
  const moved = list.filter((p) => p.moved);
  for (const pl of list) {
    const add = [], rm = [];
    for (const o of list) {
      if (o !== pl && !pl.seen.has(o.char.id)) { pl.seen.add(o.char.id); add.push(remote(o)); }
    }
    for (const id of pl.seen) if (!players.has(id)) { pl.seen.delete(id); rm.push(id); }
    const mv = moved.filter((o) => o !== pl).map((o) => [o.char.id, o.x, o.y, o.d, 1]);
    // Snapshots carry the authoritative self position plus the last input seq applied (a).
    pl.send({ t: "snap", k, a: pl.ack, x: pl.x, y: pl.y,
      me: { st: [], dead: 0, hp: pl.hp, tgt: 0, atk: 0 },
      ...(add.length ? { add } : {}), ...(rm.length ? { rm } : {}), ...(mv.length ? { mv } : {}) });
  }
  for (const p of moved) p.moved = false;
}, TICK_MS).unref?.();

function onGameMessage(conn, m) {
  if (m.t === "join") {
    const name = tokens.get(String(m.token || ""));
    const char = name && users.get(name)?.characters.find((c) => c.id === m.characterId);
    if (!char) return conn.kick("Session expired, please sign in again.");
    const prev = players.get(char.id);
    if (prev) prev.kick("Signed in from another window.");
    const stats = baseStats(char.level);
    const pl = conn.player = {
      char, stats, x: SPAWN.x, y: SPAWN.y, d: 0, hp: stats.maxHp, ack: 0, moved: false, seen: new Set(),
      send: conn.send, kick: conn.kick,
    };
    players.set(char.id, pl);
    return conn.send(welcome(pl));
  }
  const pl = conn.player;
  if (!pl) return;
  if (m.t === "in") return applyInput(pl, m);
  if (m.t === "ping") return conn.send({ t: "pong", c: m.c });
  if (m.t === "chat" && typeof m.text === "string" && m.text.trim()) return broadcastChat(pl, m.text.slice(0, 200));
  // shortcut: every other message type (skills, trade, guild, ...) is ignored until the world grows.
}

const server = http.createServer(async (req, res) => {
  const path = new URL(req.url, "http://x").pathname;
  const route = routes[`${req.method} ${path}`];
  if (!route) return send(res, 404, { error: "Not implemented in dev backend" });
  try {
    const body = req.method === "GET" ? {} : await readJson(req);
    const [status, out] = route(userOf(req), body);
    send(res, status, out);
  } catch (e) {
    send(res, 400, { error: e.message });
  }
});

server.on("upgrade", (req, socket) => {
  const key = req.headers["sec-websocket-key"];
  if (new URL(req.url, "http://x").pathname !== "/ws" || !key) return socket.destroy();
  const accept = createHash("sha1").update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  socket.setNoDelay(true);
  socket.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
    `Sec-WebSocket-Accept: ${accept}\r\n\r\n`);
  const conn = {
    player: null,
    send: (msg) => { if (!socket.destroyed) socket.write(wsText(JSON.stringify(msg))); },
    // "kick" tells the client to stop reconnecting and show the reason.
    kick: (reason) => { conn.send({ t: "kick", reason }); socket.end(Buffer.from([0x88, 0x02, 0x03, 0xe8])); },
  };
  let buf = Buffer.alloc(0);
  const leave = () => { if (conn.player && players.get(conn.player.char.id) === conn.player) players.delete(conn.player.char.id); };
  socket.on("data", (chunk) => {
    try {
      buf = wsParse(Buffer.concat([buf, chunk]), (op, payload) => {
        if (op === 8) return socket.end(Buffer.from([0x88, 0x00]));
        if (op === 9) return socket.write(Buffer.concat([Buffer.from([0x8a, payload.length]), payload]));
        if (op !== 1) return;
        let m;
        try { m = JSON.parse(payload.toString()); } catch { return; }
        onGameMessage(conn, m);
      });
    } catch { socket.destroy(); }
  });
  socket.on("close", leave);
  socket.on("error", leave);
});

server.listen(PORT, () => console.log(`mythlore dev backend on http://localhost:${PORT} (in-memory, town ${ZONE})`));

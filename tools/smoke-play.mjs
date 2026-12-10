// Headless end-to-end check: registers on the local server, creates a character, presses Play, walks right,
// and reports page exceptions, console errors, the HUD status and how far the hero moved. Needs chromium.
// With SMOKE_ACCOUNT=<json from tools/smoke-combat.mjs> it plays that character instead (it stands near
// monsters) and also presses attack, checking the HUD shows a fight, then opens the bag (starter gear).
// Usage: node tools/smoke-play.mjs [baseUrl] [screenshot.png]
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const BASE = process.argv[2] || "http://127.0.0.1:8080";
const SHOT = process.argv[3] || "";
const CHROME = process.env.CHROME || "chromium";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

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

// fieldChar makes a character that starts in Eldoria: only an account that already has one may skip the
// prologue (the client's proSkip), so a throwaway first character comes first.
const fieldChar = async (token, name, job) => {
  await api("/api/characters", { name: `Pro${Math.floor(Math.random() * 1e9)}`, job, appearance: {} }, token);
  return (await api("/api/characters", { name, job, appearance: {}, skip: true }, token)).character;
};
const user = `smoke${Date.now() % 1e8}`;
const ACCOUNT = process.env.SMOKE_ACCOUNT ? JSON.parse(readFileSync(process.env.SMOKE_ACCOUNT, "utf8")) : null;
const { token } = ACCOUNT ?? await api("/api/register", { username: user, password: "smoke-pass-1" });
const hero = ACCOUNT ? { id: ACCOUNT.characterId }
  : await fieldChar(token, `Hero${Date.now() % 1e5}`, process.env.JOB || "knight");

// A second player watches the hero through the game socket: proves server-side movement and remote visibility.
const w = await api("/api/register", { username: `${user}w`, password: "smoke-pass-1" });
const watcher = await fieldChar(w.token, `Watch${Date.now() % 1e5}`, "mage");
const seen = []; // hero positions as reported to the watcher
const watch = new WebSocket(BASE.replace(/^http/, "ws") + "/ws");
watch.onopen = () => watch.send(JSON.stringify({ t: "join", token: w.token, characterId: watcher.id, v: 2 }));
watch.onmessage = (m) => {
  const msg = JSON.parse(m.data);
  for (const a of msg.add ?? []) if (a.id === hero.id) seen.push([a.x, a.y]);
  for (const [id, x, y] of msg.mv ?? []) if (id === hero.id) seen.push([x, y]);
};

const profile = mkdtempSync(join(tmpdir(), "mandala-smoke-"));
const port = 9300 + Math.floor(Math.random() * 500);
const chrome = spawn(CHROME, ["--headless=new", `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
  "--no-first-run", "--window-size=1280,800", "--autoplay-policy=no-user-gesture-required", "about:blank"], { stdio: "ignore" });

let ws, nextId = 1;
const waiters = new Map();
const errors = [];
try {
  let target;
  for (let i = 0; i < 50 && !target; i++) {
    await sleep(200);
    target = await fetch(`http://127.0.0.1:${port}/json/list`).then((r) => r.json()).then((l) => l.find((t) => t.type === "page")).catch(() => null);
  }
  if (!target) throw new Error("chromium did not start");
  ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  ws.onmessage = (m) => {
    const msg = JSON.parse(m.data);
    if (msg.id && waiters.has(msg.id)) { waiters.get(msg.id)(msg); waiters.delete(msg.id); return; }
    if (msg.method === "Runtime.exceptionThrown") {
      const d = msg.params.exceptionDetails;
      errors.push(`exception: ${d.exception?.description?.split("\n").slice(0, 3).join(" | ") ?? d.text}`);
    }
    if (msg.method === "Runtime.consoleAPICalled" && ["error", "warning"].includes(msg.params.type)) {
      errors.push(`console.${msg.params.type}: ${msg.params.args.map((a) => a.value ?? a.description ?? "").join(" ").slice(0, 300)}`);
    }
  };
  const send = (method, params = {}) => new Promise((r) => { const id = nextId++; waiters.set(id, r); ws.send(JSON.stringify({ id, method, params })); });
  const evaluate = async (expr) => (await send("Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true })).result?.result?.value;
  const shoot = async (file) => writeFileSync(file, Buffer.from((await send("Page.captureScreenshot", { format: "png" })).result.data, "base64"));
  const key = async (type, code, keyName, vk) => send("Input.dispatchKeyEvent", { type, code, key: keyName, windowsVirtualKeyCode: vk });

  await send("Runtime.enable");
  await send("Page.enable");
  await send("Page.navigate", { url: BASE + "/" });
  await sleep(1500);
  await evaluate(`localStorage.setItem("mandala.token", ${JSON.stringify(token)}); location.reload(); 1`);
  await sleep(3000);
  // the hero's own card: the account's first character is a throwaway that sits in the prologue
  const picked = await evaluate(`(() => { const rows = [...document.querySelectorAll(".cs-row:not(.empty)")];
    const b = rows.find((c) => c.innerText.includes(${JSON.stringify(hero.name ?? "")})) ?? rows[0]; if (b) b.click(); return !!b; })()`);
  await sleep(300); // let the selection render before pressing Enter world
  if (!(await evaluate(`(() => { const go = document.querySelector(".cs-enter"); if (go) go.click(); return !!go; })()`))) errors.push("no Enter world button");
  if (!picked) errors.push("no character card on the select screen");
  await sleep(5000);

  const state = `(() => ({ text: document.body.innerText.slice(0, 200).replace(/\\s+/g, " "),
    canvas: !!document.querySelector("canvas"), reconnecting: /reconnect/i.test(document.body.innerText) }))()`;
  await key("keyDown", "Escape", "Escape", 27);
  await key("keyUp", "Escape", "Escape", 27);
  await sleep(300);
  if (SHOT) await shoot(SHOT.replace(/\.png$/, "-before.png"));
  const before = await evaluate(state);
  await key("keyDown", "KeyD", "d", 68);
  await sleep(1500);
  await key("keyUp", "KeyD", "d", 68);
  await sleep(800);
  const after = await evaluate(state);
  // Measured now: the fight below walks the hero toward a monster, in any direction.
  const moved = seen.length > 1 ? Math.round(seen.at(-1)[0] - seen[0][0]) : 0;

  let fight = null;
  if (ACCOUNT) {
    const hud = `document.body.innerText.match(/EXP\\s*(\\d+)/)?.[1]`;
    const expBefore = Number(await evaluate(hud));
    await key("keyDown", "Tab", "Tab", 9); // target the nearest monster; attacking walks into range
    await key("keyUp", "Tab", "Tab", 9);
    for (let i = 0; i < 12; i++) {
      await key("keyDown", "Space", " ", 32);
      await key("keyUp", "Space", " ", 32);
      await sleep(1000);
    }
    const expAfter = Number(await evaluate(hud));
    fight = { expBefore, expAfter };
    if (SHOT) await shoot(SHOT.replace(/\.png$/, "-fight.png"));
    await key("keyDown", "KeyI", "i", 73); // the bag: starter potions must be listed
    await key("keyUp", "KeyI", "i", 73);
    await sleep(800);
    // Items render as icons; the counters show the starter weapon is worn and the bag is not empty.
    fight.bag = await evaluate(`(() => { const t = document.body.innerText;
      return { worn: Number(t.match(/EQUIPPED\\s*(\\d+)\\s*\\/\\s*\\d+/i)?.[1] ?? -1),
        free: Number(t.match(/(\\d+) free slots/)?.[1] ?? -1) }; })()`);
    if (!(fight.bag?.worn >= 1)) errors.push(`bag shows no equipped item: ${JSON.stringify(fight.bag)}`);
    if (!(fight.bag?.free >= 0 && fight.bag.free < 200)) errors.push(`bag shows no items: ${JSON.stringify(fight.bag)}`);
    if (SHOT) await shoot(SHOT.replace(/\.png$/, "-bag.png"));
    await key("keyDown", "Escape", "Escape", 27);
    await key("keyUp", "Escape", "Escape", 27);
  }
  watch.send(JSON.stringify({ t: "chat", text: "smoke-hello", ch: "zone" }));
  await sleep(800);
  if (!(await evaluate(`document.body.innerText.includes("smoke-hello")`))) errors.push("chat from the other player not shown");
  if (SHOT) await shoot(SHOT);
  if (!seen.length) errors.push("watcher never saw the hero");
  else if (moved <= 0) errors.push("hero did not move right on the server");
  console.log(JSON.stringify({ before, after, heroSeen: seen.length, movedRightPx: moved, fight }, null, 1));
  console.log(errors.length ? `ERRORS (${errors.length}):\n${[...new Set(errors)].join("\n")}` : "no page errors");
  process.exitCode = errors.length || before.reconnecting || after.reconnecting || !picked ? 1 : 0;
} finally {
  ws?.close();
  watch.close();
  chrome.kill();
  await sleep(300);
  rmSync(profile, { recursive: true, force: true });
}

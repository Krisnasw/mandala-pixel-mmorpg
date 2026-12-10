// Local Mandala - Realm of Conquest server: serves the cloned client from site/ and proxies every
// /api/* request and the /ws websocket to UPSTREAM: a local backend by default, so
// testing never touches real accounts unless UPSTREAM is set to production.
import http from "node:http";
import https from "node:https";
import { readFile, stat } from "node:fs/promises";
import { existsSync } from "node:fs";
import { extname, join, normalize } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const ROOT = fileURLToPath(new URL("./site", import.meta.url)); // independent of the cwd
const PORT = Number(process.env.PORT || 8080);
const UPSTREAM = process.env.UPSTREAM || "http://localhost:8081";
const up = new URL(UPSTREAM);
const transport = up.protocol === "https:" ? https : http;

const TYPES = {
  ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8",
  ".json": "application/json", ".webmanifest": "application/manifest+json",
  ".png": "image/png", ".ico": "image/x-icon", ".webp": "image/webp", ".ogg": "audio/ogg", ".wav": "audio/wav", ".css": "text/css",
};
// text files go out gzipped (app.js: 4 MB -> 1.3 MB); images and audio are already compressed
const GZIP = new Set([".html", ".js", ".json", ".webmanifest", ".css"]);
const gzCache = new Map(); // file -> { mtime, body }: compress once per change, not per request

function proxyApi(req, res) {
  const headers = { ...req.headers, host: up.host };
  delete headers["accept-encoding"]; // ask for identity so proxied bodies need no re-encoding
  delete headers["sec-fetch-mode"];
  const r = transport.request({
    protocol: up.protocol, hostname: up.hostname, port: up.port || undefined,
    method: req.method, path: req.url, headers,
  }, (ur) => {
    const out = { ...ur.headers };
    // body piped verbatim; identity encoding was requested upstream
    res.writeHead(ur.statusCode ?? 502, out);
    ur.pipe(res);
  });
  r.on("error", (e) => {
    if (!res.headersSent) res.writeHead(502, { "content-type": "text/plain" });
    res.end(`upstream error: ${e.message}`);
  });
  req.pipe(r);
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://x");
  const p = url.pathname;

  if (p.startsWith("/api/")) return proxyApi(req, res);

  let file = normalize(join(ROOT, p === "/" ? "index.html" : p));
  if (!file.startsWith(normalize(ROOT + "/")) && file !== normalize(ROOT)) { res.writeHead(403); return res.end(); }
  const st = existsSync(file) && await stat(file);
  if (!st || !st.isFile()) { res.writeHead(404, { "content-type": "text/plain" }); return res.end("Not found"); }
  // ?v=<hash> URLs (audio) change name when the file changes, so the browser may keep them for good.
  const cache = url.searchParams.has("v") ? "public, max-age=31536000, immutable" : "no-cache";
  const headers = { "content-type": TYPES[extname(file)] ?? "application/octet-stream", "cache-control": cache };
  if (GZIP.has(extname(file))) {
    headers.vary = "accept-encoding";
    if (/\bgzip\b/.test(req.headers["accept-encoding"] ?? "")) {
      let gz = gzCache.get(file);
      if (gz?.mtime !== st.mtimeMs) gzCache.set(file, gz = { mtime: st.mtimeMs, body: gzipSync(await readFile(file)) });
      res.writeHead(200, { ...headers, "content-encoding": "gzip", "content-length": gz.body.length });
      return res.end(req.method === "HEAD" ? undefined : gz.body);
    }
  }
  const data = await readFile(file);
  res.writeHead(200, { ...headers, "content-length": data.length });
  res.end(req.method === "HEAD" ? undefined : data);
});

// Raw TCP relay for the game socket: the client's framed messages go to the
// live /ws unchanged, and the live frames come back unchanged.
server.on("upgrade", (req, socket, head) => {
  if (new URL(req.url, "http://x").pathname !== "/ws") return socket.destroy();
  const headers = { ...req.headers, host: up.host };
  headers.origin = up.origin; // upstream checks Origin; local clone pages are the same client
  delete headers["sec-websocket-extensions"]; // response extensions aren't relayed, so never negotiate any
  const ureq = transport.request({
    protocol: up.protocol, hostname: up.hostname, port: up.port || undefined,
    method: "GET", path: "/ws", headers,
  });
  ureq.on("upgrade", (ures, usocket, uhead) => {
    const lines = [`HTTP/1.1 101 Switching Protocols`];
    for (const [k, v] of Object.entries(ures.headers)) {
      if (["upgrade", "connection", "sec-websocket-accept"].includes(k.toLowerCase())) lines.push(`${k}: ${v}`);
    }
    socket.write(lines.join("\r\n") + "\r\n\r\n");
    if (uhead?.length) socket.write(uhead);
    if (head?.length) usocket.write(head);
    socket.pipe(usocket);
    usocket.pipe(socket);
    socket.on("error", () => usocket.destroy());
    usocket.on("error", () => socket.destroy());
    socket.on("close", () => usocket.destroy());
    usocket.on("close", () => socket.destroy());
  });
  ureq.on("response", (r) => { console.log("upstream refused upgrade:", r.statusCode); r.resume(); socket.destroy(); });
  ureq.on("error", (e) => { console.log("upstream ws error:", e.message); socket.destroy(); });
  ureq.end();
});

server.listen(PORT, () => console.log(`mandala client server on http://127.0.0.1:${PORT}/ (upstream ${UPSTREAM})`));

// U3: the installed app's service worker. It keeps a small offline page, and the reference art (/ref/*: sprites,
// buildings, boss sheets, effect sprites), which only changes with a new build: each image is kept the first time
// it is served (the client preloads what each zone needs, client/src/game/preload.ts), so reloads and later visits
// read it from the device and work offline. The game code itself always comes from the network, so an update is
// never hidden behind an old copy. REF_VERSION is a hash of assets/ref stamped in by scripts/build-client.mjs: new
// art gets a new cache and the old one is deleted.
const REF_VERSION = 'a4e57b71d188';
const CACHE = 'aetherion-shell-1';
const REF_CACHE = 'aetherion-ref-' + REF_VERSION;
// The front boss atlas pages (/assets/bosses/front/<id>.<content hash>.png, scripts/front-atlas.ts): kept the same way,
// in a cache named after a hash of the boss sheets (BOSS_VERSION, stamped in by the build).
const BOSS_VERSION = '1faa9b282760';
const BOSS_CACHE = 'aetherion-boss-' + BOSS_VERSION;
const SHELL = ['/offline.html', '/icon-192.png'];
self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});
self.addEventListener('activate', (e) => {
  e.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((k) => k !== CACHE && k !== REF_CACHE && k !== BOSS_CACHE).map((k) => caches.delete(k)))).then(() => self.clients.claim()));
});
self.addEventListener('fetch', (e) => {
  const req = e.request;
  if (req.mode === 'navigate') {
    e.respondWith(fetch(req).catch(() => caches.match('/offline.html')));
    return;
  }
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== self.location.origin) return;
  const ref = url.pathname.startsWith('/ref/'), boss = /^\/assets\/bosses\/front\/[\w-]+\.[0-9a-f]{10}\.png$/.test(url.pathname);
  if (!ref && !boss) return; // everything else goes straight to the network
  // the reference art and the boss atlas pages: from the cache when there, else from the network and kept
  e.respondWith(caches.open(ref ? REF_CACHE : BOSS_CACHE).then((c) => c.match(req).then((hit) => hit || fetch(req).then((res) => {
    if (res.ok && res.status === 200) c.put(req, res.clone()).catch(() => {});
    return res;
  }))));
});

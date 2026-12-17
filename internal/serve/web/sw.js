// vault service worker: keeps the app shell available offline.
// /api/* is never intercepted or cached: those responses carry vault data.
const CACHE = "vault-shell-v34";
const SHELL = [
  "/",
  "/index.html",
  "/app.js",
  "/servers.js",
  "/screen.js",
  "/sound.js",
  "/renewals.js",
  "/guide.md",
  "/third_party.md",
  "/license.txt",
  "/look.js",
  "/style.css",
  "/manifest.webmanifest",
  "/fonts/Figtree.woff2",
  "/icons/icon.svg",
  "/icons/icon-192.png",
  "/icons/icon-512.png",
  "/icons/icon-maskable-512.png",
  "/vendor/xterm/xterm.js",
  "/vendor/xterm/xterm.css",
  "/vendor/xterm/addon-fit.js",
  "/vendor/xterm/addon-unicode11.js",
  "/vendor/xterm/addon-search.js",
];

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/") || url.pathname === "/api") return; // straight to network, never cached
  const key = req.mode === "navigate" ? "/index.html" : url.pathname;
  // Fonts, icons and the terminal's files are kept once used, so the
  // terminal fonts and app icons are there offline too.
  const kept = /^\/(fonts|icons|vendor)\//.test(key);
  if (!SHELL.includes(key) && !kept && key !== "/sw.js") return;
  // Network first so a rebuilt binary's UI shows up at once; cache when offline.
  e.respondWith(
    fetch(req)
      .then((res) => {
        if (res.ok && key !== "/sw.js") {
          const copy = res.clone();
          caches.open(CACHE).then((c) => c.put(key, copy));
        }
        return res;
      })
      .catch(() => caches.match(key).then((r) => r || caches.match("/index.html")))
  );
});

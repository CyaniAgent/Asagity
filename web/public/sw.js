const STATIC_CACHE = "asagity-static-v2";
const DYNAMIC_CACHE = "asagity-dynamic-v2";
const OFFLINE_URL = "/offline.html";

const STATIC_ASSETS = [
  "/",
  "/manifest.json",
  "/favicon.ico",
  OFFLINE_URL,
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(STATIC_CACHE).then((cache) => cache.addAll(STATIC_ASSETS))
  );
  // New worker activates immediately; the page reload is handled by
  // ServiceWorkerRegistration's controllerchange listener.
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((key) => key !== STATIC_CACHE && key !== DYNAMIC_CACHE)
          .map((key) => caches.delete(key))
      )
    )
  );
  self.clients.claim();
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);

  // Only handle GET requests from our own origin.
  if (request.method !== "GET" || url.origin !== self.location.origin) return;

  // Navigations: network-first, fall back to the offline shell.
  // Skipping HTML from the cache avoids stale bundle loops after a deploy.
  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request).catch(() => caches.match(OFFLINE_URL))
    );
    return;
  }

  // API + health: network-first with cache fallback so read calls survive
  // a flaky connection without serving stale writes.
  if (url.pathname.startsWith("/api/") || url.pathname === "/healthz") {
    event.respondWith(
      fetch(request)
        .then((response) => {
          const clone = response.clone();
          caches.open(DYNAMIC_CACHE).then((cache) => cache.put(request, clone));
          return response;
        })
        .catch(() => caches.match(request))
    );
    return;
  }

  // Fonts, sounds, images and PWA icons: cache-first, then network fill.
  if (
    url.pathname.startsWith("/fonts/") ||
    url.pathname.startsWith("/sounds/") ||
    url.pathname.startsWith("/icons/") ||
    /\.(woff2?|ttf|png|jpg|jpeg|svg|ico)$/.test(url.pathname)
  ) {
    event.respondWith(
      caches.match(request).then((cached) => {
        if (cached) return cached;
        return fetch(request).then((response) => {
          const clone = response.clone();
          caches.open(STATIC_CACHE).then((cache) => cache.put(request, clone));
          return response;
        });
      })
    );
    return;
  }

  // Everything else: network-first.
  event.respondWith(fetch(request));
});

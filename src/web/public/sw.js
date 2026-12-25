// Makes the app start without a connection and receives files from the Android share sheet.
const SHELL = 'shell-v1';
const SHARED = 'shared-files';
const FIXED = ['/icons/icon.svg', '/fonts/GoogleSans.woff2'];

self.addEventListener('install', (event) => {
  event.waitUntil(fetch('/', { cache: 'no-cache' }).then(storePage).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((key) => key !== SHELL && key !== SHARED).map((key) => caches.delete(key))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', (event) => {
  const { request } = event;
  const { origin, pathname } = new URL(request.url);
  if (origin !== location.origin) return;
  if (request.method === 'POST' && pathname === '/share') return event.respondWith(receiveShare(request));
  if (request.method !== 'GET') return;
  if (pathname === '/') event.respondWith(openPage(event));
  else if (FIXED.includes(pathname) || pathname.startsWith('/assets/')) event.respondWith(cacheFirst(request, pathname));
});

/** Keeps the page together with the scripts and styles it refers to, and drops those of older versions. */
async function storePage(response) {
  if (!response.ok) throw new Error(`The page answered with ${response.status}`);
  const cache = await caches.open(SHELL);
  const html = await response.clone().text();
  const files = [...FIXED, ...new Set(html.match(/\/assets\/[\w.-]+/g))];
  const known = (await cache.keys()).map((key) => new URL(key.url).pathname);
  await cache.addAll(files.filter((file) => !known.includes(file)));
  await cache.put('/', response);
  await Promise.all(known.filter((file) => file !== '/' && !files.includes(file)).map((file) => cache.delete(file)));
}

async function openPage(event) {
  try {
    const response = await fetch(event.request);
    if (response.ok) event.waitUntil(storePage(response.clone()).catch(() => {}));
    return response;
  } catch (error) {
    const cached = await (await caches.open(SHELL)).match('/');
    if (cached) return cached;
    throw error;
  }
}

async function cacheFirst(request, pathname) {
  return (await (await caches.open(SHELL)).match(pathname)) ?? fetch(request);
}

async function receiveShare(request) {
  try {
    await storeShared(request);
    return Response.redirect('/?shared', 303);
  } catch (error) {
    // For example not enough space for a long video
    console.error(error);
    await caches.delete(SHARED).catch(() => {});
    return Response.redirect('/?shared=failed', 303);
  }
}

async function storeShared(request) {
  const form = await request.formData();
  const cache = await caches.open(SHARED);
  for (const file of form.getAll('files')) {
    if (!(file instanceof File) || file.size === 0) continue;
    const headers = {
      'content-type': file.type || 'application/octet-stream',
      'x-file-name': encodeURIComponent(file.name),
      'x-last-modified': String(file.lastModified),
    };
    await cache.put(`/shared/${crypto.randomUUID()}`, new Response(file, { headers }));
  }
}

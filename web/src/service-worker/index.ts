import { self } from '$app/service-worker';
import { version } from '$app/env';
import { immutable, assets } from '$app/manifest';

// The worker only makes the app itself open without a network. What the app shows offline
// is the state it keeps in `localStorage`; nothing under `/api/` passes through here.

/** Every cache this worker has ever made starts with this; other caches of the origin do not. */
const CACHE_PREFIX = 'humifocus-';

/** One cache per build, so a new release never reads the files of an old one. */
const CACHE = `${CACHE_PREFIX}${version}`;

/** Manifest paths are relative to the base path, which is where this worker is served from. */
const pathname = (path: string) => new URL(path, self.location.href).pathname;

/** The page every route is served from. */
const SHELL = pathname('./');

/** Everything a cold start needs: the Vite output, the files in `static`, and the page. */
const PRECACHED = [...immutable, ...assets].map((file) => pathname(file.path)).concat(SHELL);

self.addEventListener('install', (event) => {
	async function precache() {
		const cache = await caches.open(CACHE);
		await cache.addAll(PRECACHED);
		// Take over at once: the page reloads itself when its worker is replaced.
		await self.skipWaiting();
	}

	event.waitUntil(precache());
});

self.addEventListener('activate', (event) => {
	async function takeOver() {
		for (const key of await caches.keys()) {
			if (key.startsWith(CACHE_PREFIX) && key !== CACHE) await caches.delete(key);
		}
		await self.clients.claim();
	}

	event.waitUntil(takeOver());
});

self.addEventListener('fetch', (event) => {
	const { request } = event;
	if (request.method !== 'GET') return;

	const url = new URL(request.url);
	if (url.origin !== self.location.origin) return;
	if (url.pathname.startsWith('/api/')) return;

	if (request.mode === 'navigate') {
		// The server answers every route with the same page, so the cached one stands in for any.
		async function navigate() {
			try {
				return await fetch(request);
			} catch (err) {
				const cached = await caches.match(SHELL, { cacheName: CACHE });
				if (cached) return cached;
				throw err;
			}
		}

		event.respondWith(navigate());
		return;
	}

	if (PRECACHED.includes(url.pathname)) {
		async function precached() {
			const cached = await caches.match(url.pathname, { cacheName: CACHE });
			return cached ?? fetch(request);
		}

		event.respondWith(precached());
	}
});

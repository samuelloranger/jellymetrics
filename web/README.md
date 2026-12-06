# web

Svelte 5 + Vite single-page app for JellyMetrics. Bun manages dependencies.

## Commands

```sh
bun install --frozen-lockfile
bun run dev       # Vite dev server, proxies nothing: run the Go API on the same origin
bun run build     # dist/ + PWA verification (scripts/verify-build.mjs)
bun run test      # Vitest: API/setup flow, routes/shell, service-worker policy
bun run check     # svelte-check
```

`bun run build` fails if the service-worker precache manifest contains an
`/api` or image-proxy path, or if a required PWA icon is missing/mis-sized.

## Integration

- Serve `dist/` from the Go binary. Answer unknown `GET` navigations with
  `dist/index.html`; never rewrite `/api/*`.
- The client calls `/api/v1/*` on the same origin and sends
  `Cache-Control: no-store` expectations. No Jellyfin key or login session is
  stored in the browser.
- Send `Cache-Control: no-store` on every private API response. The service
  worker contains no runtime cache, so `/api/*` (including image-proxy
  responses) is never stored.
- Setup (`/setup`) is the only unauthenticated flow: read
  `GET /api/v1/setup/status`, post the one-time form to `POST /api/v1/setup`,
  then the app opens `/overview` with no login.
- The PWA scope is `/`; `index.html`, `offline.html`, the manifest, and the
  icons are precached along with Vite's content-hashed assets. `/api/*` is
  excluded by policy and checked at build time.

## Layout

- `src/lib/` — API client (`api.ts`), DTOs (`types.ts`), router/routes, setup
  flow, formatting, service-worker policy.
- `src/components/` — app shell, navigation, panels, charts, state blocks.
- `src/routes/` — Overview, Activity, Insights, Catalog, Quality, Settings,
  Setup. Wave 1 ships real shell/setup behaviour and honest data states;
  screen integration continues in Wave 2.
- `src/sw.ts` — injectManifest service worker: precache only, no runtime cache,
  navigation fallback to `offline.html`.
- `public/icons/` — PNGs generated from `brand/jellymetrics-icon.svg`
  (192, 512, 180 Apple touch, and a 512 maskable derivative with safe-zone
  padding).

Design tokens live in `src/app.css` and map `docs/design-system.md` onto
daisyUI/Tailwind tokens. Components do not hard-code colours.

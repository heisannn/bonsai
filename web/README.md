## Solid `basic` template

`bare` plus the app floors most projects want: `@solidjs/router` with file-system routes, per-page titles via `@solidjs/meta`, and a `vitest` test suite.

**Deployment contract:** still zero server dependencies — `vite build` emits a purely static site; deploy `dist/client` to any static host. There is no server and no `start` script: on platforms that build and then run `npm start` in a Node container (Firebase App Hosting, most buildpacks), pick the static product instead (on Firebase, that is Hosting), or flip on SSR (below) to get a real server.

## How it works

There is no `index.html` and no mount file. `@solidjs/vite-plugin`'s turnkey mode (`start: true` in `vite.config.ts`) generates the entries around two conventions:

- **`src/App.tsx`** — the app, router included. The `<Router>` wraps a shared nav and a `<Loading>` boundary; its routes come from the file system (below).
- **`src/Document.tsx`** — the document shell, the new `index.html`. Site-wide head tags go here; it is compiled only into the prerendered static shell and adds **zero client-side JS**. Per-page head tags (`<Title>` from `@solidjs/meta`) live in the route modules.

## File-system routing

The `fileRoutes()` plugin (from `filesystem-routing/vite`) scans `src/routes` and exposes the result as the `virtual:file-routes` module, which `@solidjs/router/fs` turns into router routes inside `src/App.tsx`. You edit files under `src/routes`; the route table follows:

- `index.tsx` is `/`, `users/index.tsx` is `/users`, `users/[id].tsx` is `/users/:id`, `[...404].tsx` catches everything else.
- Pairing `users.tsx` with the `users/` directory makes it a layout wrapping every page inside; `users/index.tsx` is what the layout shows at `/users` itself.
- A module is a page when it has a **default export** (a file without one is not a route), and may export a `route` config object — `src/routes/users/[id].tsx` uses `preload` to start its data load as navigation begins.

Every route is code-split automatically; navigating loads only that page's module.

## Data loading

`src/routes/users/[id].tsx` shows the data pattern: an async `query()` (from `@solidjs/router`) read through a memo. The surrounding `<Loading>` boundary in `App.tsx` shows its fallback until the promise settles, and `query()` caches by key so preload and render share one request. The data is a local JSON module (`src/data/users.json`); swap the query body for any API call. Two things to keep in mind once SSR is on: use absolute URLs, and don't `fetch` your own origin from the server — behind a proxy (most PaaS hosts) the incoming `Host` header rarely routes back to the container. Data that lives with the app belongs in a server function (the `fullstack` template shows this).

## Testing

`vitest` runs component tests in jsdom via `@solidjs/testing-library` — add `*.test.tsx` files next to what they test. See `src/components/Counter.test.tsx` for the pattern; note Solid 2.0 batches DOM updates, so tests call `flush()` after firing events before asserting on the DOM.

## Local development

```bash
pnpm install
pnpm dev   # http://localhost:5173
```

The dev server runs on port 5173, the origin the Web API allows by default (`CORS_ORIGINS` defaults to `http://localhost:5173` in `compose.yaml` and the Go server). It proxies two paths so the browser only talks to one origin:

| Path    | Proxied to                                                                        |
| ------- | --------------------------------------------------------------------------------- |
| `/api`  | `BONSAI_API_URL` (default `https://api.bonsai.test`)                       |
| `/d/*`  | `BONSAI_OSU_URL` (default: `BONSAI_API_URL` with `api.` replaced by `osu.`), for `.osz` downloads |

Set these in `web/.env.local` or the shell:

- `BONSAI_API_URL`, `BONSAI_OSU_URL`: dev proxy targets (read by `vite.config.ts`, never shipped to the browser).
- `VITE_API_BASE`: absolute Web API origin baked into the build, e.g. `https://api.example.com`. Leave unset to call `/api` on the page's own origin (the dev proxy, or a reverse proxy in production).
- `VITE_OSU_BASE`: origin serving `/d/:id` downloads. Unset in dev uses the proxy; unset in production uses `osu.<current host>`.

On the server side (`compose.yaml`):

- `CORS_ORIGINS`: comma-separated origins allowed to call the API with cookies. Add the web origin when it differs from `http://localhost:5173`.
- `COOKIE_SECURE`: forces the session cookie's `Secure` flag on or off. Unset, it is on for every domain except `localhost`; set `false` if you serve a non-localhost dev domain over plain HTTP.

## Usage

Those templates dependencies are maintained via [pnpm](https://pnpm.io) via `pnpm up -Lri`.

This is the reason you see a `pnpm-lock.yaml`. That being said, any package manager will work. This file can be safely be removed once you clone a template.

```bash
$ npm install # or pnpm install or yarn install
```

### Learn more on the [Solid Website](https://solidjs.com) and come chat with us on our [Discord](https://discord.com/invite/solidjs)

## Available Scripts

In the project directory, you can run:

### `npm run dev`

Runs the app in the development mode.<br>
Open [http://localhost:5173](http://localhost:5173) to view it in the browser.

The page will reload if you make edits.<br>

### `npm run build`

Builds the static production site to `dist/client`, routes code-split.

### `npm run serve`

Serves the production build locally.

### `npm test`

Runs the test suite.

### `pnpm generate`

Regenerates `src/api/client.gen.ts` from `../docs/api/web` with [Orval](https://orval.dev). Run `devenv shell` at the repo root before entering `web/` to put `redocly` on `PATH`. `make generate` at the repository root runs it too.

## The `ssr` flip

Streaming SSR is one boolean: add `ssr: true` next to `start: true` in `vite.config.ts`. `src/App.tsx`, `src/Document.tsx`, and the routes carry over unchanged: `<HydrationScript />` is already in place in the Document (in client mode it is stripped from the static shell). The build then emits a request handler to `dist/server`; to run it on Node, use `start: { nodeServer: true }` so the build also emits a ready-to-run `dist/server/node.js` (`fullstack`'s README covers deployment).

## Growing out of `basic`

- **A server** (data loading via server functions, mutations, sessions, API routes) is the `fullstack` template — same structure, more floors.
- Want less? The `bare` template is the same shape without the router.

## This project was created with the [Solid CLI](https://github.com/solidjs-community/solid-cli)

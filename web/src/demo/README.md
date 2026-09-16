# Demo Mode

Runs the real Vue SPA against the prototype's static dataset so the implemented
UI can be compared side-by-side with the design-system reference.

## Start

```
make frontend-demo
```

Opens the Vite dev server at `http://localhost:5173` with demo data. A **DEMO
MODE** badge appears in the sidebar footer.

## How it works

- `VITE_DEMO=1` is set by the `frontend-demo` Makefile target.
- `apiFetch` in `web/src/api/client.ts` detects the flag and routes every call
  through `web/src/demo/index.ts` instead of hitting the real API.
- The demo module reads `docs/design_system/ui_kits/console/data.js` at
  build time via Vite's `?raw` import and adapts its shape to the real OpenAPI
  schema types.
- The adapter only translates canonical fixture fields. Demo-only scenarios belong in
  `data.js` so the console prototype and Vue implementation exercise the same state.
- The WebSocket event stream is short-circuited (demo data is static).
- `/api/me` returns an admin identity so confirmation and mutation flows can be exercised.
- Mutating actions (restart, stop, delete) return an accepted stub and fire the
  normal success toast — no state changes occur.
- The sidebar **Demo state** switch (`DemoStateSwitch.vue`, the console kit's
  `DemoStatePanel`) replaces the old static "DEMO MODE" badge. Choosing
  *Controller unreachable* drives the real connection model (`connectivity.ts`)
  and makes `demoFetch` fail every request, so the connection-lost banner, the
  red health pill, disabled mutations and cached data all come from the
  production code paths. It is lazily imported behind `VITE_DEMO`, so it never
  reaches a production bundle.

## File layout

```
web/src/demo/
  index.ts      demoFetch<T> — entrypoint called by client.ts
  connectivity.ts       Demo state: simulated controller loss
  controllerLost.ts     Demo state flag read by demoFetch (import-cycle-free leaf)
  DemoStateSwitch.vue   Sidebar Demo state switch (demo builds only)
  handlers.ts   URL pattern router (method × path → handler)
  adapter.ts    data.js shape → components['schemas']['X'] types
  dataset.ts    ?raw import + Function-eval of data.js
  ids.ts        Deterministic slug → UUID-shaped IDs (FNV-32)
  time.ts       Frozen "now" + relative string → ISO-8601 converter
  README.md     This file
```

## Updating the dataset

The dataset comes directly from `docs/design_system/ui_kits/console/data.js`.
Edit that file, then restart the dev server — the change is picked up
automatically (hot module reload triggers a page refresh).

## Production builds

Demo code is **never** included in the real production bundle. Vite replaces
`import.meta.env.VITE_DEMO` with `undefined` and Rollup dead-code-eliminates
the dynamic import of `@/demo`. The `dist/` directory produced by `make build`
is not affected.

To produce a demo build artifact: `npm run build:demo` (outputs to `dist-demo/`).

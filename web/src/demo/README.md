# Demo Mode

Runs the real Vue SPA against the prototype's static dataset so the implemented
UI can be compared side-by-side with the design-system reference.

## Start

```
make web-demo
```

Opens the Vite dev server at `http://localhost:5173` with demo data. A **DEMO
MODE** badge appears in the sidebar footer.

To find where the demo and the prototype differ, run the parity harness, `make demo-parity`. It
drives both through the same scenarios and holds the known differences in a ratcheted baseline; see
[`docs/engineering/demo-parity.md`](../../../docs/engineering/demo-parity.md).

## How it works

- `VITE_DEMO=1` is set by the `web-demo` Makefile target.
- `apiFetch` in `web/src/api/client.ts` detects the flag and routes every call
  through `web/src/demo/index.ts` instead of hitting the real API.
- `demoDataPlugin` (`web/vite.config.ts`) serves the dataset, `web/src/demo/data.js`, as
  `virtual:demo-data` at build time, and the demo module adapts its shape to the real OpenAPI
  schema types.
- The adapter only translates canonical fixture fields. Demo-only scenarios belong in `data.js`.
  Keep the console prototype's own copy of it identical, so both exercise the same state.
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
  adapter.ts    Public surface of the adapter (re-exports ./adapter/)
  adapter/      data.js shape → components['schemas']['X'] types, one module per resource
  problems.ts   Stand-in for the controller's problems module over the fixture dataset
  data.js       The fixture dataset
  dataset.ts    Function-eval of data.js, with its types
  ids.ts        Deterministic slug → UUID-shaped IDs (FNV-32)
  time.ts       Frozen "now" + relative string → ISO-8601 converter
  README.md     This file
```

## Fixture notes

Where the adapter derives or simulates what the controller would compute, it mirrors the server
rather than inventing its own answer:

- **Sort chips.** `GET /api/workloads?sort=` is sorted like the controller's
  `projections/workloads/sort.rs`: attention tiers by default, name as the final tie-break, empty
  values last. **Last action** is the newest fixture audit event against the workload or any
  container behind it. A Swarm service's `project` is its stack namespace. Containers and Nodes sort
  client-side, as in production.
- **Activity.** `GET /api/audit` honors `order=asc|desc` and pages by `offset`, newest first by
  default.
- **Nodes.** Each node carries `agentId`, service and container counts, and vCPU/RAM from the
  fixture's `cpus`/`memTotal` (IEC units such as `32 GiB` are parsed). Node inspect returns the same
  sanitized `docker info` projection a real agent sends, decorated with a `Runhold` block — never
  proxies, system status or security options.
- **Agents.** `GET /api/agents` lists `DL.agents`, which includes `tethys`, an agent bound to no
  node. The controller status reports `targetAgentVersion` `0.9.0` and `rhea` runs `0.8.1`, so the
  Settings → Agents `differs` marker shows on one row.
- **Logs.** Container, service and agent log starts (`POST /api/agents/:id/logs` included) all
  replay `DL.logLines` on one demo stream and then end it, so lease renewal never fires and there is
  no live follow. `DELETE /api/streams/:id` is a no-op.

## Updating the dataset

The dataset is `web/src/demo/data.js`. Edit that file, then restart the dev server — the change is
picked up automatically (hot module reload triggers a page refresh).

## Production builds

Demo code is **never** included in the real production bundle. Vite replaces
`import.meta.env.VITE_DEMO` with `undefined` and Rollup dead-code-eliminates
the dynamic import of `@/demo`. The `dist/` directory produced by `make build`
is not affected.

To produce a demo build artifact: `npm run build:demo` (outputs to `dist-demo/`).

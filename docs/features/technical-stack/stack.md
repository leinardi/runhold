# Recommended Stack

[Feature index](../README.md) / [Technical Stack](README.md) / Recommended Stack

## Backend

- **Language:** Go
- **HTTP server:** Go standard `net/http`
- **API style:** REST or ConnectRPC; prefer ConnectRPC if type-safe generated APIs are desired
- **Real-time transport:** REST-created log streams delivered over the event WebSocket; WebSocket
  for terminal sessions, agent connections, and live event streams
- **Docker integration:** Docker Go SDK (`github.com/moby/moby/client` and `api`). Requires Docker
  Engine 19.03+ (API 1.40); tested on 27.x–29.x. `DOCKER_API_VERSION`, when set, is validated
  against the same range and a value above the SDK's maximum (1.56) is refused too — see
  [edge cases §15.16](../edge-cases.md#1516-engine-api-floor)
- **Registry integration:** `go-containerregistry` and/or `oras-go`
- **Persistence:** SQLite first
- **SQL layer:** `sqlc`
- **Migrations:** `goose`, `atlas`, or similar
- **Scheduler:** Go-native cron scheduler, for example `robfig/cron`
- **Metrics:** Prometheus `client_golang`
- **Logging:** Go `slog` or `zerolog`
- **Configuration:** YAML config file plus environment variable overrides
- **Packaging:** Single controller container image plus agent image; optionally one combined image
  with different entrypoints

## Frontend

- **Framework:** Vue 3
- **Build tool:** Vite
- **Language:** TypeScript
- **UI library:** shadcn-vue components on Reka UI primitives inside plain Vue/Vite; no full Nuxt
  app, Nuxt routing, or SSR
- **Styling:** Tailwind CSS
- **Toasts:** vue-sonner
- **Icons:** lucide-vue-next
- **Server-state management:** TanStack Query for Vue
- **Routing:** Vue Router
- **Tables:** plain Vue markup. The Vue-native option proved simpler: every list is filtered and
  sorted by its own composable, so no table library is used
- **Terminal:** xterm.js
- **Charts:** Minimal charting only where useful, for example lightweight charts or ECharts if
  needed later
- **Schema validation:** Zod or Valibot if frontend-side validation becomes useful
- **Generated API client:** OpenAPI, ConnectRPC, or manually typed API client depending on backend
  API choice

## Related

- [Backend design](backend.md)
- [Frontend design](frontend.md)
- [Build and packaging](build-packaging.md)

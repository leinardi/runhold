# Technical Stack

[Feature index](../README.md) / Technical Stack

This section defines the recommended implementation stack for DriftLock. It is grouped separately because the technical decisions are large enough to
evolve independently from the product feature specification.

## Sections

- [Recommended stack](stack.md)
- [Why this stack fits DriftLock](rationale.md)
- [High-level architecture](architecture.md)
- [Backend design](backend.md)
- [Frontend design](frontend.md)
- [Configuration and security](configuration-security.md)
- [Build and packaging](build-packaging.md)
- [Testing strategy](testing.md)
- [AI-assisted development guidelines](ai-guidelines.md)
- [Decisions to avoid and open technical decisions](decisions.md)

## Initial MVP Stack

Keep the MVP intentionally small:

```text
Backend:
  Go
  net/http
  REST API initially, ConnectRPC optional
  WebSockets
  Docker Go SDK
  SQLite
  sqlc
  robfig/cron
  slog
  Prometheus metrics

Frontend:
  Vue 3
  Vite
  TypeScript
  Vue Router
  shadcn-vue components on Reka UI primitives
  Tailwind CSS
  TanStack Query for Vue
  vue-sonner
  lucide-vue-next
  xterm.js
```

Avoid introducing too many abstractions before the core product behavior is validated.

## Final Recommendation

The selected stack is a good fit for DriftLock:

```text
Go backend + Go agents
Vue 3 + Vite + TypeScript frontend
shadcn-vue + Reka UI + Tailwind for polished UI, without Nuxt routing or SSR
TanStack Query for server state
REST-created log streams over the event WebSocket; WebSockets + xterm.js for terminals
SQLite + sqlc for simple persistence
Go-native scheduler for maintenance jobs
Prometheus metrics for observability
```

This gives DriftLock a modern UI, a strong infrastructure-oriented backend, simple deployment, and a codebase that should remain approachable for both
human contributors and AI-assisted development.

## Related

- [Architecture](../architecture.md)
- [Configuration](../configuration.md)
- [Deployment example](../deployment-example.md)
- [Security model](../security.md)

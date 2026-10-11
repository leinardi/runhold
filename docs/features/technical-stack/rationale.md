# Why This Stack Fits Runhold

[Feature index](../README.md) / [Technical Stack](README.md) / Rationale

## Go Backend

Go is the best backend choice for Runhold because Docker itself is Go-native and the Docker
ecosystem has mature Go libraries.

Benefits:

- Excellent fit for Docker Engine API integration.
- Good concurrency model for agents, log streams, terminal sessions, registry checks, and scheduled
  jobs.
- Easy to ship as a static-ish binary.
- Strong standard library.
- Good long-term maintainability for infrastructure tooling.
- Familiar ecosystem for open-source DevOps users.
- Easy to reason about with AI-assisted development because Go code tends to be explicit and
  structured.

## Vue 3, Vite, and TypeScript

Vue 3 with Vite gives Runhold a modern frontend without the complexity of a full SSR/frontend-server
framework.

Benefits:

- Clean single-file components.
- Less boilerplate than React for many UI/dashboard cases.
- Good TypeScript support.
- Good AI compatibility, even if React has the largest training footprint.
- Vite keeps development and production builds simple.
- Frontend can be built as static assets and served by the Go controller.
- No Node.js runtime is required in production.

## shadcn-vue on Plain Vue/Vite

The chosen UI direction is shadcn-vue with a plain Vue/Vite app rather than a full Nuxt application.

Why:

- Runhold does not need SSR.
- Runhold does not need SEO-oriented rendering.
- Runhold does not need frontend server routes because the backend is Go.
- Runhold benefits from polished UI primitives, Tailwind styling, and predictable markup that can
  match the design-system UI kit closely.
- shadcn-vue mirrors the shadcn/ui component model while staying native to Vue through Reka UI
  primitives.
- Generated components are easy to inspect and compose, which keeps product-specific behavior in
  Runhold components rather than hidden inside a large component framework.

Important implementation notes:

- Keep Runhold semantic tokens as the source of truth and map them to shadcn-vue CSS variables in
  `web/src/styles/tokens.css`.
- Keep generated shadcn-vue primitives under `web/src/components/ui/` and compose them from product
  components.
- Use `vue-sonner` for toasts and `lucide-vue-next` for icons.

## TanStack Query

Runhold is a server-state-heavy application. Most UI data comes from the backend and needs caching,
invalidation, polling, and controlled mutations.

Good fits:

- Services list.
- Service details.
- Task state.
- Containers list.
- Node health.
- Agent connection state.
- Image digest checks.
- Scheduled job status.
- Audit events.
- Prune reports.

TanStack Query should handle fetching, caching, retries, mutations, invalidating stale resources
after actions, and periodic polling for non-streamed resources.

## Streaming for Logs and Terminals

Browser log streams use a request/stream split: the UI starts a log stream with the REST API, then
consumes `logs.chunk` / `logs.end` events from the shared event WebSocket. Terminal sessions also
use WebSockets.

Do not force terminal sessions through standard request/response APIs.

Expected flow:

```text
Browser
  -> log viewer
  -> POST /api/containers/{id}/logs
  -> /api/stream/events WebSocket
  -> Runhold controller
  -> Runhold agent
  -> local Docker Engine

Browser
  -> xterm.js
  -> WebSocket terminal stream
  -> Runhold controller
  -> Runhold agent
  -> local Docker Engine
```

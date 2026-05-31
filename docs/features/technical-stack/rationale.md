# Why This Stack Fits DriftLock

[Feature index](../README.md) / [Technical Stack](README.md) / Rationale

## Go Backend

Go is the best backend choice for DriftLock because Docker itself is Go-native and the Docker ecosystem has mature Go libraries.

Benefits:

- Excellent fit for Docker Engine API integration.
- Good concurrency model for agents, log streams, terminal sessions, registry checks, and scheduled jobs.
- Easy to ship as a static-ish binary.
- Strong standard library.
- Good long-term maintainability for infrastructure tooling.
- Familiar ecosystem for open-source DevOps users.
- Easy to reason about with AI-assisted development because Go code tends to be explicit and structured.

## Vue 3, Vite, and TypeScript

Vue 3 with Vite gives DriftLock a modern frontend without the complexity of a full SSR/frontend-server framework.

Benefits:

- Clean single-file components.
- Less boilerplate than React for many UI/dashboard cases.
- Good TypeScript support.
- Good AI compatibility, even if React has the largest training footprint.
- Vite keeps development and production builds simple.
- Frontend can be built as static assets and served by the Go controller.
- No Node.js runtime is required in production.

## Nuxt UI Without Full Nuxt

The chosen UI direction is Nuxt UI with a plain Vue/Vite app rather than a full Nuxt application.

Why:

- DriftLock does not need SSR.
- DriftLock does not need SEO-oriented rendering.
- DriftLock does not need frontend server routes because the backend is Go.
- DriftLock benefits from polished UI components and Tailwind styling.

Important implementation note:

- At project bootstrap, verify that the selected Nuxt UI version works smoothly in a plain Vue 3 + Vite setup.
- If the integration is awkward, the preferred fallback should be **shadcn-vue + Reka UI + Tailwind CSS**, not a switch to full Nuxt by default.

## TanStack Query

DriftLock is a server-state-heavy application. Most UI data comes from the backend and needs caching, invalidation, polling, and controlled mutations.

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

TanStack Query should handle fetching, caching, retries, mutations, invalidating stale resources after actions, and periodic polling for non-streamed resources.

## WebSockets for Logs and Terminals

WebSockets should be used for live container logs, follow-mode service logs, terminal sessions, and possibly live Docker event streams.

Do not force these through standard request/response APIs.

Expected flow:

```text
Browser
  -> xterm.js / log viewer
  -> WebSocket
  -> DriftLock controller
  -> DriftLock agent
  -> local Docker Engine
```

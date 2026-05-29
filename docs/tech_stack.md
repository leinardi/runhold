# DriftLock Tech Stack Specification

## 2. Recommended Stack

### Backend

- **Language:** Go
- **HTTP server:** Go standard `net/http`
- **API style:** REST or ConnectRPC; prefer ConnectRPC if type-safe generated APIs are desired
- **Real-time transport:** WebSocket for logs, terminal sessions, and live event streams
- **Docker integration:** Docker Go SDK
- **Registry integration:** `go-containerregistry` and/or `oras-go`
- **Persistence:** SQLite first
- **SQL layer:** `sqlc`
- **Migrations:** `goose`, `atlas`, or similar
- **Scheduler:** Go-native cron scheduler, for example `robfig/cron`
- **Metrics:** Prometheus `client_golang`
- **Logging:** Go `slog` or `zerolog`
- **Configuration:** YAML config file + environment variable overrides
- **Packaging:** Single controller container image plus agent image; optionally one combined image with different entrypoints

### Frontend

- **Framework:** Vue 3
- **Build tool:** Vite
- **Language:** TypeScript
- **UI library:** Nuxt UI
- **Styling:** Tailwind CSS
- **Server-state management:** TanStack Query for Vue
- **Routing:** Vue Router
- **Tables:** TanStack Table for Vue or a Vue-native table abstraction if it proves simpler
- **Terminal:** xterm.js
- **Charts:** Minimal charting only where useful, for example lightweight charts or ECharts if needed later
- **Schema validation:** Zod or Valibot if frontend-side validation becomes useful
- **Generated API client:** OpenAPI, ConnectRPC, or manually typed API client depending on backend API choice

---

## 3. Why This Stack Fits DriftLock

### 3.1 Go Backend

Go is the best backend choice for DriftLock because Docker itself is Go-native and the Docker ecosystem has mature Go libraries.

Benefits:

- Excellent fit for Docker Engine API integration.
- Good concurrency model for agents, log streams, terminal sessions, registry checks, and scheduled jobs.
- Easy to ship as a static-ish binary.
- Strong standard library.
- Good long-term maintainability for infrastructure tooling.
- Familiar ecosystem for open-source DevOps users.
- Easy to reason about with Claude Code because Go code tends to be explicit and structured.

### 3.2 Vue 3 + Vite + TypeScript

Vue 3 with Vite gives DriftLock a modern frontend without the complexity of a full SSR/frontend-server framework.

Benefits:

- Clean single-file components.
- Less boilerplate than React for many UI/dashboard cases.
- Good TypeScript support.
- Good AI compatibility, even if React has the largest training footprint.
- Vite keeps development and production builds simple.
- Frontend can be built as static assets and served by the Go controller.
- No Node.js runtime is required in production.

### 3.3 Nuxt UI Without Full Nuxt

The chosen UI direction is Nuxt UI with a plain Vue/Vite app rather than a full Nuxt application.

Why:

- DriftLock does not need SSR.
- DriftLock does not need SEO-oriented rendering.
- DriftLock does not need frontend server routes because the backend is Go.
- DriftLock benefits from polished UI components and Tailwind styling.

Important implementation note:

- At project bootstrap, verify that the selected Nuxt UI version works smoothly in a plain Vue 3 + Vite setup.
- If the integration is awkward, the preferred fallback should be **shadcn-vue + Reka UI + Tailwind CSS**, not a switch to full Nuxt by default.

### 3.4 TanStack Query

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

TanStack Query should handle:

- Fetching.
- Caching.
- Retries.
- Mutations.
- Invalidating stale resources after actions.
- Periodic polling for non-streamed resources.

### 3.5 WebSockets for Logs and Terminals

WebSockets should be used for:

- Live container logs.
- Follow-mode service logs.
- Terminal sessions.
- Possibly live Docker event streams.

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

---

## 4. High-Level Architecture

### 4.1 Components

```text
Browser UI
  |
  | HTTPS
  v
DriftLock Controller
  |
  | mTLS / authenticated internal agent protocol
  v
DriftLock Agent on each Docker node
  |
  v
Local Docker Engine socket
```

### 4.2 Controller Responsibilities

The controller owns:

- Web UI serving.
- Public API.
- Authentication and authorization.
- Audit log.
- Scheduled maintenance jobs.
- Cluster-wide inventory.
- Swarm service operations.
- Image digest intelligence.
- Registry credential handling.
- Notification routing.
- Prometheus metrics endpoint.
- Persistence.

### 4.3 Agent Responsibilities

The agent owns node-local operations:

- Local container inspection.
- Container logs.
- Container exec / terminal.
- Local image inspection.
- Node-local Docker events.
- Node-local prune execution.
- Local Docker disk usage reporting.
- Node heartbeat.

The agent should expose a narrow API. It should not provide a generic remote shell to the host.

### 4.4 Deployment Modes

DriftLock should support:

1. **Single-node Docker mode**
   - Controller and agent may run together.
   - Useful for standalone Docker or small Compose installations.

2. **Docker Compose mode**
   - Controller plus one local agent.
   - Compose metadata is read from Docker labels.
   - DriftLock does not deploy Compose projects.

3. **Docker Swarm mode**
   - Controller runs as one replicated service, preferably constrained to manager nodes.
   - Agent runs as a global service on all nodes.
   - Swarm service operations go through a manager-capable controller/agent path.

---

## 5. Backend Design

### 5.1 Suggested Go Modules

A possible internal package layout:

```text
cmd/
  driftlock-controller/
  driftlock-agent/

internal/
  api/
  auth/
  audit/
  config/
  docker/
  registry/
  scheduler/
  maintenance/
  services/
  containers/
  swarm/
  compose/
  agents/
  terminal/
  logs/
  metrics/
  notifications/
  db/
  ui/
```

### 5.2 API Design

Recommended API split:

- Request/response API for normal resources.
- WebSocket API for streaming operations.
- Internal agent API for controller-agent communication.

Resource APIs:

```text
GET    /api/nodes
GET    /api/services
GET    /api/services/{id}
POST   /api/services/{id}/restart
POST   /api/services/{id}/remove
POST   /api/services/{id}/refresh-image
GET    /api/containers
GET    /api/containers/{id}
POST   /api/containers/{id}/restart
POST   /api/containers/{id}/stop
POST   /api/containers/{id}/remove
GET    /api/networks
GET    /api/volumes
GET    /api/configs
GET    /api/secrets
GET    /api/jobs
POST   /api/jobs/{id}/run
GET    /api/audit
```

Streaming APIs:

```text
WS /api/stream/logs
WS /api/stream/terminal
WS /api/stream/events
```

If using ConnectRPC, keep WebSockets separate for terminal/log streaming.

### 5.3 Persistence

Use SQLite first.

Store:

- Audit events.
- Operation history.
- Scheduled job runs.
- Image scan results.
- Prune reports.
- Agent registrations.
- User/session data if local auth is implemented.
- Notification delivery history.

Avoid storing:

- Secret values.
- Registry tokens in plaintext.
- Terminal session contents by default.
- Full raw logs indefinitely.

### 5.4 Registry Integration

Registry logic should support:

- Docker Hub.
- GHCR.
- Quay.
- GitLab registry.
- Private registries.
- Docker-compatible OCI registries.

Core features:

- Resolve tag to digest.
- Handle multi-arch manifests.
- Select digest by node platform.
- Detect registry auth errors.
- Detect rate limits.
- Detect missing tags.
- Compare currently running digest with remote digest for the same image reference.

Recommended rule:

```text
DriftLock may refresh only the digest behind the same declared image reference.
It must never switch to a different tag automatically.
```

### 5.5 Scheduler

The scheduler should be part of the controller, not Unix cron inside the container.

Reasons:

- Easier to configure declaratively.
- Easier to show next/last run in UI.
- Easier to audit.
- Easier to lock and avoid concurrent jobs.
- Easier to expose manual run buttons.

Example config:

```yaml
maintenance:
  timezone: Europe/Berlin

  jobs:
    - name: nightly-image-refresh
      type: image-refresh
      schedule: "0 3 * * *"
      enabled: true
      scope: default

    - name: weekly-prune
      type: prune
      schedule: "0 4 * * 0"
      enabled: true
      policy:
        until: 168h
        containers: true
        networks: true
        images: true
        build_cache: true
        all_images: false
        volumes: false
```

### 5.6 Metrics

Expose Prometheus metrics from the controller.

Suggested metrics:

```text
driftlock_agent_connected
driftlock_agent_last_seen_timestamp_seconds
driftlock_image_scans_total
driftlock_image_refreshes_total
driftlock_image_refresh_failures_total
driftlock_prune_runs_total
driftlock_prune_failures_total
driftlock_prune_reclaimed_bytes_total
driftlock_terminal_sessions_active
driftlock_service_restarts_total
driftlock_service_removals_total
driftlock_rollback_detected_total
```

---

## 6. Frontend Design

### 6.1 Vue Structure

Suggested frontend layout:

```text
web/
  src/
    app/
    components/
    composables/
    layouts/
    pages/
    router/
    api/
    types/
    stores/
    utils/
    styles/
```

Suggested route structure:

```text
/
/nodes
/nodes/:nodeId
/services
/services/:serviceId
/services/:serviceId/tasks
/services/:serviceId/logs
/containers
/containers/:containerId
/images
/networks
/volumes
/configs
/secrets
/jobs
/jobs/:jobId
/audit
/settings
```

### 6.2 Component Strategy

Use small, focused Vue components.

Examples:

```text
ServiceStatusBadge.vue
DigestStatusBadge.vue
RollbackDetectedBadge.vue
AgentStatusBadge.vue
ResourceRiskBadge.vue
ServiceTaskTimeline.vue
ImageDigestPanel.vue
PruneReportPanel.vue
TerminalSession.vue
LogViewer.vue
ConfirmDangerDialog.vue
RawInspectJsonViewer.vue
```

Keep business logic in composables and API modules rather than large page components.

### 6.3 TanStack Query Usage

Use query keys consistently.

Examples:

```ts
['nodes']
['node', nodeId]
['services']
['service', serviceId]
['service-tasks', serviceId]
['containers']
['container', containerId]
['jobs']
['job', jobId]
['audit', filters]
```

After mutations:

- Restart service -> invalidate service, tasks, events, audit.
- Refresh image -> invalidate service, tasks, images, job history.
- Prune node -> invalidate node disk usage, images, containers, prune reports.
- Remove resource -> invalidate corresponding resource list and audit.

### 6.4 UI Principles

The UI should be:

- Dense enough for operators.
- Polished enough to feel modern.
- Explicit about dangerous actions.
- Transparent about why updates are allowed or blocked.
- Focused on runtime truth.
- Not optimized for creating deployments.

Important UI concepts:

- Drift badges.
- Image digest comparison panels.
- Task failure timelines.
- Update/rollback forensic panel.
- Per-node agent status.
- Per-node prune reports.
- Maintenance job history.
- Full logs with filtering and follow mode.
- Terminal sessions with clear privilege warnings.

### 6.5 Terminal UI

Use xterm.js.

Features:

- Configurable idle timeout.
- Reconnect support if feasible.
- Explicit close/kill session.
- Shell fallback from `/bin/bash` to `/bin/sh`.
- Clear message for distroless images.
- Audit metadata for terminal open/close.
- Do not record terminal contents by default.

---

## 7. Configuration Philosophy

DriftLock should be IaC-friendly.

Primary configuration should come from:

- YAML config file mounted into the controller.
- Environment variables for secrets and deployment-specific overrides.
- Docker labels for per-resource policy.

The UI should initially be read-only for configuration.

Allowed in UI:

- View active config.
- View schedules.
- View last/next run.
- Trigger predefined jobs.
- Temporarily pause jobs only if explicitly supported.

Avoid initially:

- Creating schedules in UI.
- Editing job policies in UI.
- Editing service definitions.
- Editing Compose files.
- Editing labels/env/mounts/networks.

---

## 8. Security Model

### 8.1 Docker Socket Risk

Any component with access to the Docker socket is highly privileged.

Rules:

- Agents should be treated as privileged components.
- Agent API must be authenticated.
- Agent API should not be exposed publicly.
- Controller-agent traffic should use mTLS or another strong authentication mechanism.
- The UI should never talk directly to agents.
- All mutating actions should be audited.

### 8.2 Authentication

Initial options:

- Reverse proxy auth.
- Local admin user.
- OIDC later.

For OSS friendliness, plan for:

```yaml
auth:
  mode: oidc
  oidc:
    issuer: https://auth.example.com
    client_id: driftlock
```

### 8.3 Authorization

Use capability-based permissions.

Example roles:

```yaml
roles:
  viewer:
    view: true

  operator:
    view: true
    view_logs: true
    restart: true

  maintainer:
    view: true
    view_logs: true
    restart: true
    run_jobs: true

  admin:
    view: true
    view_logs: true
    restart: true
    remove: true
    terminal: true
    run_jobs: true
```

Terminal access should be separate from log access.

### 8.4 Secrets Handling

Rules:

- Never display secret values.
- Never store registry credentials in plaintext if avoidable.
- Prefer Docker secrets, mounted files, or environment references.
- Redact sensitive values in logs and audit events.

---

## 9. Build and Packaging

### 9.1 Development Workflow

Suggested commands:

```text
make check
make test
make lint
make build
make dev-controller
make dev-agent
make dev-web
```

### 9.2 Production Build

Preferred deployment artifact:

- Controller image containing:
    - Go controller binary.
    - Embedded or copied frontend static assets.
- Agent image containing:
    - Go agent binary.

Alternative:

- Single image with two entrypoints:
    - `driftlock controller`
    - `driftlock agent`

### 9.3 Frontend Build

```text
cd web
npm ci
npm run build
```

Output:

```text
web/dist
```

The Go controller can serve this as static content.

### 9.4 Container Images

Prefer minimal images.

Options:

- Distroless/static if the binaries and runtime requirements allow it.
- Chainguard/Wolfi-style images if shell/debuggability or CA handling requires it.
- Debian/Alpine only if necessary.

Important:

- Agent may need CA certificates for registry/API communication.
- Terminal shell lives inside target containers, not inside the agent image.

---

## 10. Testing Strategy

### 10.1 Backend Tests

Use Go tests for:

- Image reference parsing.
- Digest comparison logic.
- Update eligibility policy.
- Registry error classification.
- Scheduler locking.
- Prune policy generation.
- Agent protocol.
- Authorization checks.
- Audit event creation.

### 10.2 Integration Tests

Use Docker-based integration tests for:

- Single-node Docker.
- Compose metadata detection.
- Swarm service listing.
- Swarm service restart.
- Same-reference image refresh simulation.
- Agent-controller communication.
- Logs streaming.
- Terminal session setup.

### 10.3 Frontend Tests

Use a pragmatic frontend testing setup:

- Unit tests for composables and utility functions.
- Component tests for critical UI states.
- E2E tests for key workflows.

Important UI workflows:

- Service details page.
- Restart confirmation.
- Remove confirmation.
- Image refresh eligibility display.
- Job run report.
- Log viewer.
- Terminal open/close.

---

## 11. AI / Claude Code Guidelines

The project should include explicit guidelines for AI-assisted development.

Recommended files:

```text
CLAUDE.md
AGENTS.md
CONTRIBUTING.md
```

Guidelines should state:

- Go backend must remain explicit and small-package oriented.
- Vue components should be small and focused.
- Do not add deployment-authoring features.
- Do not add UI forms that modify Docker service specs.
- Do not introduce full Nuxt unless explicitly decided later.
- Do not add SSR.
- Do not add GraphQL unless explicitly decided later.
- Prefer typed API clients.
- Prefer testable business logic outside UI components.
- Do not log secrets.
- Mutating operations require audit events.
- Terminal access requires explicit permission checks.

Suggested frontend convention for AI:

```text
Page components orchestrate data and layout.
Reusable components render UI.
Composables contain stateful frontend logic.
API modules contain backend calls.
Types are centralized and generated where possible.
```

Suggested backend convention for AI:

```text
Handlers should be thin.
Business logic belongs in services.
Docker calls belong in Docker-specific packages.
Registry calls belong in registry-specific packages.
Persistence belongs behind explicit interfaces or sqlc-generated code.
```

---

## 12. Stack Decisions to Avoid for Now

Avoid:

- Full Nuxt application unless plain Vue/Vite proves insufficient.
- Next.js or React migration unless Vue becomes a blocker.
- GraphQL.
- Heavy ORM.
- Generic scripting engine.
- Browser-to-agent direct access.
- UI-based deployment authoring.
- UI-based Compose editing.
- UI-based service scaling.
- Recording terminal contents by default.

---

## 13. Open Technical Decisions

These should be decided during early implementation:

1. REST vs ConnectRPC for controller API.
2. Exact controller-agent protocol.
3. mTLS implementation details.
4. SQLite migration tool.
5. Exact Nuxt UI integration strategy with Vue/Vite.
6. Fallback UI library if Nuxt UI is awkward without Nuxt.
7. Registry library choice: `go-containerregistry`, `oras-go`, or both.
8. Terminal reconnect model.
9. Whether logs are streamed only or optionally persisted/indexed.
10. Whether Postgres support is needed later.

---

## 14. Recommended Initial MVP Stack

For the MVP, keep the stack intentionally small:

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
  Nuxt UI
  Tailwind CSS
  TanStack Query for Vue
  xterm.js
```

Avoid introducing too many abstractions before the core product behavior is validated.

---

## 15. Final Recommendation

The selected stack is a good fit for DriftLock:

```text
Go backend + Go agents
Vue 3 + Vite + TypeScript frontend
Nuxt UI + Tailwind for polished UI
TanStack Query for server state
WebSockets + xterm.js for logs and terminals
SQLite + sqlc for simple persistence
Go-native scheduler for maintenance jobs
Prometheus metrics for observability
```

This gives DriftLock a modern UI, a strong infrastructure-oriented backend, simple deployment, and a codebase that should remain approachable for both human contributors and AI-assisted development.

# QA areas and their standing checks

Five areas. Each lists what to cover and the **standing checks**: classes of bug earlier rounds
found, re-checked every round because they recur wherever new code is added. They are classes, not
findings; the findings themselves live in `docs/engineering/qa/`.

The lab fixtures are described in [`deployments/lab/README.md`](../../../../deployments/lab/README.md),
including its checklist of expected readings. Use the fixture that exercises a state rather than
waiting for it to happen.

## Checks that apply to every area

- **Confirmation:** every state-changing action confirms before it dispatches, from every entry
  point: card, detail page, overflow menu, palette and letter shortcut. Click it and watch the
  network: a request before a dialog is a high.
- **Disabled with a reason:** a blocked action is disabled and says why (a tooltip or toast), for
  every role and every reason: agent offline, update in flight or paused, pinned image, viewer.
- **Status readings:** the same object reads the same status on the list, the card, the detail
  header, the signals, the Dashboard and the palette, and that status matches the API and `docker`.
- **Not-found and error states:** an unknown ID in every detail route shows an empty state with a
  way back, a 404 does not degrade the connection pill, and a failed load says so.
- **Counts:** every "Used by", consumer, instance and badge count matches `docker`; a service and
  its tasks, and a Compose project and its containers, count once.
- **Live updates:** after an action the page reflects the result without a reload, including the
  tables further down the page.
- **Phone width:** no page scrolls sideways at 390 px, even after an action adds a long row.
- **URL state:** filters, search, sort and tabs survive a reload, and an unknown value is corrected
  in the URL.
- **Copy:** no raw keys, no untranslated route names, no copy that contradicts the state shown
  beside it, dates in the UI locale.

## Dashboard and global chrome

- Problems feed against `GET /api/problems`; each row opens the affected object.
- Available maintenance: which digest refreshes and prune rows are offered, by project, and which
  are correctly not offered (standalone containers have no digest refresh).
- Inventory tiles, recent activity updating live.
- Sidebar expanded, collapsed (`\`) and as a tablet rail: badges, active item on every route,
  logomark.
- Top bar: search, refresh, theme, connection pill and its status popover, account chip popover.
- Toasts: overlap with their close button and with the bottom action bar on phones.
- Mobile navigation drawer: focus moves in, Esc closes, the background is inert, `aria-expanded`.
- Command palette: word matching in any order, groups, status-filter navigation ("show failed
  services"), every workload type present, blocked actions inert, destructive ones confirmed, the
  full-height sheet on phones.
- Keyboard: every `g` chord and its timing, `/`, Ctrl+K, `?` overlay per page, j/k on lists and the
  row letters (L/T/I/R/X), Esc leaving a search field.
- Load: no Degraded or "Live updates paused" flash on page load; skip-to-content link; tab titles.

## Workloads

- List: Type, Project and Group facets with counts, quick filters, search (name, project, image,
  node), sort, attention-first order, URL state.
- Cards: status, replicas, node(s), image and update state, release pills, condition badges, every
  action's gate.
- Swarm states, one fixture each: running, pending, failed, scaled to zero, global, jobs (complete
  and failed), rollback completed, update paused, a rollout in progress.
- Detail pages for Swarm, Compose and standalone: header and signals, Instances (replaced and
  failed tasks kept for forensics), timeline, configuration, networks by name, image section,
  activity and last action.
- Same-reference digest refresh for Swarm and Compose after `make lab-bump`: the dialog, the exact
  Compose command, the result, and every part of the page updating.
- Restart, Force refresh against policy, the newer-major reading, `runhold.update` labels.

## Containers, logs and terminal

- List: status readings (exit codes, OOM, health, created, start-failed, paused, a deliberate stop,
  a task replaced by a rollout), task containers against standalone ones, managed/unmanaged flags,
  search by ID and node name.
- Card and detail agreeing on status, timing (local time or a UTC marker), Uptime only while
  running, signals and their tone.
- Actions: restart, stop, start, remove with blast radius; Inspect with environment values
  redacted.
- Logs: follow, line cap, timestamps, wrap, search and match highlighting (message and prefix),
  newest first, download, task prefixes on a multi-replica service, ANSI colour, stream end.
- Terminal: shell probe and the no-shell explanation, replica picker by task name and host, focus,
  mono font alignment, resize (`stty size`), Resume after detach, End session really ending the
  shell (`docker top`), the audit's process outcome.
- Runtime CPU and memory against `docker stats`.

## Resources, nodes, maintenance, activity, settings

- Resources: every tab's count against `docker`, Used by and the consumers drawer, Safe to remove,
  removal eligibility and reasons (`host`, `none`, `ingress`, `docker_gwbridge` never removable),
  the protect label and its override, labels columns, Inspect (no secret or config payload), the
  Images tab's update states, Remote digest and filters, table width at 1440.
- Nodes: list and detail tiles, relative times that tick, recent events (including the ones
  recorded against the node), workloads on the node by project, disk telemetry, prune preview.
- Maintenance: jobs, Run now, dry-run sheets (focus trap, Esc), prune copy (would remove, would
  reclaim, the policy in plain words), run reports, what a read-only job asks to confirm.
- Activity: icons for every action, dry runs reading as dry runs, server-side search (older events,
  container IDs), export opening on a click.
- Settings: every section, `?section=` correction, appearance.

## Authentication, authorization and the HTTP edge

Needs the [auth harness](auth-harness.md).

- `local_admin`: the Basic challenge, a wrong password, throttling and its log, the username being
  ignored, the sign-in-required state and recovery without a reload.
- `api_tokens`: Bearer handling and its challenge, viewer and admin tokens, what the console shows.
- `reverse_proxy`: untrusted peers ignored (with a spoofed `X-Forwarded-For` too), a repeated user
  header, `role_map` from YAML and from environment variables, a user outside it being a viewer,
  switching user or dropping the header while the console is open.
- Viewer: every mutation disabled with a reason in the UI **and** refused with 403 by the API;
  Settings showing Appearance only; audit actors.
- Bad configuration: a missing, empty or non-bcrypt password file and an empty token file must
  fail closed and say so.
- HTTP edge: security headers, no directory listing, the JSON error envelope for unknown `/api/*`,
  `HEAD`, `Cache-Control` on JSON, `index.html` and hashed assets, a missing hashed asset, CSRF on
  unsafe requests, WebSocket tickets (single use, bound to their route, foreign `Origin`),
  enrollment rate limit and `Retry-After`.

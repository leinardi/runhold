# Command Palette and Search

[Feature index](../README.md) / [UI](README.md) / Command Palette and Search

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> press `Ctrl+K` or `⌘K`. Implemented in
> [`ui_kits/console/Overlays.jsx`](../../design_system/ui_kits/console/Overlays.jsx) —
> `<CommandPalette>`.
>
> **Visual contracts:**
> layout → [`components/layout.md`](../../design_system/components/layout.md),
> states → [`components/states.md`](../../design_system/components/states.md).

---

## Command Palette

The command palette ships in v0.1. See [Roadmap
§16.1](../roadmap.md#161-version-01-swarm-first-readaction-core--done).

Example:

```text
Ctrl+K

> traefik logs
> restart jellyfin
> terminal qbittorrent
> prune preview castor
> refresh images
> show failed services
```

For an operations tool, this can be faster than clicking through pages. A query is read as words,
in any order: `traefik logs` and `logs traefik` find the same command, and `show failed services`
finds the view of the workloads that need attention.

The command palette must respect permissions and show warnings before dangerous actions.

### Dynamic Candidates

The palette is a dynamic candidate registry, not a static list of links. It builds commands from the
current navigation model, loaded runtime inventory, user permissions, and feature availability.

Candidate groups:

- `Go to` — generated from the canonical navigation items, not duplicated by hand.
- `Workloads` — every kind: Swarm services, Compose services and standalone containers. Labels
  are the workload name, with image context as a hint; a Compose service's hint leads with its
  project, which is also a keyword, so `media web` finds that project's `web`. Palette actions on
  a workload stay Swarm only.
- `Containers` — concrete container/task instances when instance-level logs, inspect, terminal, or
  remove actions are available.
- `Nodes` — nodes with address, role, availability, and agent-state hints.
- `Resources` — networks, volumes, configs, secrets, images, digests, and labels once those list and
  inspect endpoints are loaded.
- `Actions` — global and contextual actions derived from the same action definitions used by row,
  card, and detail-page action bars. The one global action, for an admin, is **Refresh images
  (re-check all)**: the scheduled image check run now, every image with its release pass. It opens
  a confirmation on the Images tab, and its toast counts in images, each once however many
  workloads run it, what was checked, what has an update and what failed, any registry failure
  included.
- `Recent events` — audit and runtime events once event data is loaded.
- `Maintenance` — configured jobs, manual triggers, prune previews, and digest-refresh opportunities
  once scheduler and maintenance reports exist. A refresh opportunity is a Swarm service or a
  Compose service with an available update; it opens that workload's refresh confirmation.

Candidate rules:

- A command must only appear when its target data is loaded and the current user is allowed to see
  or invoke it.
- Disabled or blocked mutating actions should either be omitted or shown with the same blocked
  reason used by the action bar; they must never execute directly. A workload's Restart reads the
  service's rollout state through the same gate as the card and the detail page, so it is blocked
  while an update or rollback is moving or paused.
- Destructive commands (`restart`, `remove`, `prune`, `refresh digest`) navigate to the shared
  confirmation or preflight surface before doing anything.
- Search matches labels, hints and keywords, so queries such as image names, node addresses,
  digests, labels, and event targets can surface the relevant object. The query is split into words,
  and a candidate matches when every word appears in one of those, in any order. A candidate whose
  label is the query, then one whose label starts with it, ranks first; at most nine are shown, in
  group order.
- Action candidates carry their verb and their target's name as keywords. `Go to` also offers views
  an operator asks for by what is wrong, each opening the list already narrowed to it: workloads
  that need attention (failed or rolling back), workloads with updates available, and the
  Dashboard's problems, which is where a degraded service's replica deficit is listed.
- As new milestones add data domains, they extend the same candidate builder instead of introducing
  separate palette implementations.

### Palette Safety

Destructive palette commands (`restart`, `remove`, `prune`, `refresh digest`) must open the same
review and confirmation surfaces as the action-bar buttons — they never execute directly on Enter.
The palette navigates the user to the relevant preflight panel; see [Actions and edge cases —
Dangerous-action preflight](actions-and-edge-cases.md#dangerous-action-preflight). Bypassing the
preflight from the palette is not allowed.

A scan's **Run now** has no confirmation to open, so its palette entry opens the job with Run now
focused and runs nothing; the click stays with the operator. A `?confirm=run` link to a scan does
the same. The admin and offline gates apply to the link as to the button.

See [Keyboard shortcuts](keyboard-shortcuts.md) for the full set of keyboard bindings, including the
chord-style global navigation and row-action keys.

## Global Search

Search should find:

- Services.
- Containers.
- Nodes.
- Networks.
- Volumes.
- Configs.
- Secrets.
- Images.
- Digests.
- Labels.
- Recent events.
- Maintenance jobs.

Example searches:

```text
sha256:abc
traefik
node:pollux
status:failed
update:available
rollback:true
label:com.docker.compose.project=arr
```

This should make Runhold feel more powerful than a basic Docker UI.

## Related

- [Navigation and layout](navigation.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Activity and settings](activity-settings.md)

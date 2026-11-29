# Actions and Edge Cases

[Feature index](../README.md) / [UI](README.md) / Actions and Edge Cases

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) →
> open any workload → action bar; overflow `⋯` → dangerous actions → preflight. Preflight
> implemented in [`ui_kits/console/Overlays.jsx`](../../design_system/ui_kits/console/Overlays.jsx)
> — `<ConfirmModal>`.
>
> **Visual contracts:** preflight modal →
> [`components/layout.md`](../../design_system/components/layout.md#alert-dialogs), states →
> [`components/states.md`](../../design_system/components/states.md).

---

This page defines the action-bar pattern, the preflight requirements for dangerous actions, and the
ownership- and policy-aware edge cases that affect how actions are surfaced. It is the canonical
source for action behaviour — other pages should link here rather than restate these rules.

## Action Bar Pattern

Every resource detail page should have a fixed or sticky contextual action bar.

This solves the observable-vs-actionable problem by placing safe actions next to the runtime truth
that justifies them. Common safe actions remain visible; dangerous or rare actions may sit behind a
confirmation menu, but never behind a sub-page.

### Examples

For a Swarm service:

```text
[Logs] [Terminal] [Restart] [Refresh digest] [Inspect] [Remove]
```

For a container:

```text
[Logs] [Terminal] [Restart] [Stop] [Inspect] [Remove]
```

For a volume:

```text
[Inspect] [Show consumers] [Remove]
```

For a node:

```text
[Inspect] [Prune preview] [Run prune] [View containers]
```

For a maintenance job:

```text
[Run now] [Dry run] [History] [View config]
```

Action-bar items also drive contextual keyboard shortcuts — see
[Keyboard shortcuts](keyboard-shortcuts.md#row-and-detail-actions).

## Dangerous-Action Preflight

Any action that removes or replaces runtime state must show a preflight panel before the user
confirms. This is the canonical block — other pages link here rather than restate it.

```text
Used by
Protected labels
Last seen used
What will happen
Whether action is blocked
```

Targets that require preflight:

- Remove network, volume, config, secret.
- Remove or stop a container that backs declared state.
- Run prune on a node.
- Force a digest refresh against policy. Its preflight adds an **Update policy** row between
  Protected labels and Last seen used, naming the policy the run overrides (pinned tag,
  monitor-only, do-not-auto-update): a policy is not a label, so it never fills the Protected
  labels row.
- Revoke an agent's credential (Settings → Agents). It removes no runtime state at all — that is the
  point of the panel: the preflight says what stops (the session, and every node-local action that
  depends on it), what does not (everything the host is actually running), and what undoes it
  (enrolling the same hostname again, which keeps the agent's identity).

### Blocked verdict

The preflight's last row answers **Blocked?**. When the answer is yes it states the reason and a
remedy, the line that says what would unblock the action. The confirm button stays on screen and
focusable but unavailable (`aria-disabled`), and the footer says why, so an operator never meets a
button that silently does nothing. Two kinds of block are kept apart:

- **Hard block** — removal is not supported for the kind, the resource is in use, or Runhold cannot
  tell whether it is safe. Nothing in the dialog clears it: a hard-blocked dialog offers no override
  at all, whether or not the resource is also protected. A decided "in use" does not reach the
  dialog; the Remove button carries the reason in its tooltip instead.
- **Protect label** — the target carries `runhold.prune.protect`. An admin may override it with an
  explicit checkbox inside the preflight. Ticking it flips the verdict to "Overridden" and enables
  the confirm, and the override is recorded in the audit event. The checkbox starts unticked every
  time the dialog opens.

Where nothing is blocked, the same checkbox can serve as an opt-in for a wider effect, such as
including protected objects in a manual prune.

### Discouraged actions

An action that is allowed but rarely right, such as restarting, stopping or removing a Swarm task's
container, keeps a factual body and carries the steer in a warn note above the scope line: what the
operator probably wants instead, and why. The action stays available.

On mobile the preflight is rendered as a bottom sheet — see
[Viewports](viewports.md#dangerous-action-preflight).

Anatomy, variants, copy rules and dismissal:
[`components/layout.md` — Alert dialogs](../../design_system/components/layout.md#alert-dialogs).

Visual contract (modal anatomy, IaC-safety reassurance line):
[`docs/design_system/components/layout.md`](../../design_system/components/layout.md#alert-dialogs).

## Ownership-Aware Actions

Container-level actions depend on what owns the container. The action bar copy and confirmation
wording must reflect ownership so the user is never surprised by Swarm or Compose reconciling their
change away.

For a Swarm task container:

```text
Restart/remove container is usually not the right action.
Use service restart instead.
```

For a Compose container:

```text
Compose-managed container.
Direct restart / stop / remove is acceptable, but Compose / IaC may recreate this container on the next apply. Your declared definition is untouched.
```

For a standalone container:

```text
Standalone container.
No Swarm or Compose ownership metadata — actions apply directly to this container and nothing reconciles it back.
```

### Container Action Matrix

The action bar must vary availability, confirmation copy, and post-action expectation by owner. This
is the canonical matrix; Container Detail
([`ContainerDetail.jsx`](../../design_system/ui_kits/console/ContainerDetail.jsx)) drives its
ownership signal and confirmation wording from it.

| Owner | Restart | Stop | Remove | Post-action expectation |
| --- | --- | --- | --- | --- |
| **Swarm task** | Discouraged — steer to service restart | Discouraged | Allowed, strong warning | Swarm recreates the task; the toast says so |
| **Compose** | Allowed, recreate hint | Allowed, recreate hint | Allowed, recreate hint | Compose/IaC may recreate the container later |
| **Standalone** | Allowed (direct) | Allowed (direct) | Allowed with preflight | No reconciliation — action applies directly |

For Swarm and Compose containers the ownership signal banner and the confirmation copy steer the
operator toward the service-level action; for standalone containers nothing is discouraged. Every
dangerous path still runs the preflight and reassures that the declared IaC / source definition is
**not** edited. See [Containers](containers.md#ownership-behaviour) for the full per-ownership
behaviour table.

## Disabled-With-Reason Tooltip

An action a surface knows about but cannot run right now must stay **visible but disabled** with a
tooltip naming the reason — never hidden, never silently inert. Hiding it loses the affordance; an
unexplained disabled button looks like a bug. The tooltip states the cause and, where relevant, when
the action becomes available.

A tooltip on a control near the page's right edge (an Actions column, a detail page's action bar)
opens leftward from the control's right edge, so its reason is never clipped by the viewport and
never widens the page (QA-138).

| Disabled because | Tooltip reason |
| --- | --- |
| Node agent offline | `Agent offline — action unavailable` |
| No running task/container to attach to | `Container is not running` / `No running task to attach to` |
| Refresh digest not applicable | Matrix reason — e.g. `Already current`, `Semver-pinned tag`. A workload on `major-available` reads `Already current · major upgrade needs an IaC change`. |
| Unsupported logging driver | `This driver doesn't expose logs to the Docker API` |
| Digest-pinned, nothing to refresh to | `No same-reference digest to refresh to` |
| Permission denied | `Admin role required` — one reading on every surface, the palette included. For Refresh digest it comes ahead of the server's reason, which may describe an override a viewer cannot make (rendered inline, see error states) |

The disabled state is presentational only — it must not look like a failure or a missing feature.
A shell-less image is not a disabled reason: Terminal stays enabled, and the panel's probe reports
"No shell could be attached" with a custom-command fallback. Logs-driver and shell conditions are
framed as expected conditions, not Runhold errors. See
[Error, empty, and loading
states](error-empty-loading-states.md#logs-support-and-shell-availability).

## Restart-Is-Technically-an-Update

For Swarm services, the button label should remain:

```text
Restart
```

The confirmation text must spell out that this is a rolling task recreation, not a definition
change:

```text
This will force a rolling task recreation using the existing service definition.
It does not change the declared image, replicas, mounts, labels, or networks.
```

This keeps the user's mental model intact (they pressed Restart) while honouring the IaC-safety
invariant in the wording.

## Update-Availability Framing

Never show only:

```text
Update available
```

Always disclose the policy outcome. For a same-reference digest refresh:

```text
Digest refresh available
Action allowed: same reference, new digest
```

For a newer major release that Runhold will not auto-apply:

```text
New major available
Informational only: automatic major upgrades are disabled
```

This separation makes the difference between an action Runhold can take and information it can only
surface unambiguous.

## Related

- [Runtime actions](../runtime-actions.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
- [Panels and overlays](panels-and-overlays.md)
- [Image update decision explanations](../images.md#96-update-decision-explanation)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Security model](../security.md)
- [Preflight visual contract](../../design_system/components/layout.md#alert-dialogs)

# Actions and Edge Cases

[Feature index](../README.md) / [UI](README.md) / Actions and Edge Cases

> **Canonical UI:** [`ui_kits/console/index.html`](../../design_system/ui_kits/console/index.html) → open any workload → action bar; overflow `⋯` →
> dangerous actions → preflight.
> Preflight implemented in [`ui_kits/console/Overlays.jsx`](../../design_system/ui_kits/console/Overlays.jsx) — `<ConfirmModal>`.
>
> **Visual contracts:**
> preflight modal → [`components/layout.md`](../../design_system/components/layout.md#dangerous-action-preflight),
> states → [`components/states.md`](../../design_system/components/states.md).

---

This page defines the action-bar pattern, the preflight requirements for dangerous actions, and the ownership- and policy-aware edge cases that
affect how actions are surfaced. It is the canonical source for action behaviour — other pages should link here rather than restate these rules.

## Action Bar Pattern

Every resource detail page should have a fixed or sticky contextual action bar.

This solves the observable-vs-actionable problem by placing safe actions next to the runtime truth that justifies them. Common safe actions remain
visible; dangerous or rare actions may sit behind a confirmation menu, but never behind a sub-page.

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

Any action that removes or replaces runtime state must show a preflight panel before the user confirms. This is the canonical block — other pages
link here rather than restate it.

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
- Force a digest refresh against policy.

On mobile the preflight is rendered as a full-screen sheet — see
[Viewports](viewports.md#dangerous-action-preflight).

Visual contract (modal anatomy, IaC-safety reassurance line):
[`docs/design_system/components/layout.md`](../../design_system/components/layout.md#dangerous-action-preflight).

## Ownership-Aware Actions

Container-level actions depend on what owns the container. The action bar copy and confirmation wording must reflect ownership so the user is never
surprised by Swarm or Compose reconciling their change away.

For a Swarm task container:

```text
Restart/remove container is usually not the right action.
Use service restart instead.
```

For a Compose container:

```text
Stop/restart/remove is acceptable, but Compose/IaC may recreate it later.
```

For a standalone container:

```text
Actions apply directly to this container.
```

See [Containers](containers.md#ownership-behaviour) for the per-ownership behaviour table.

## Restart-Is-Technically-an-Update

For Swarm services, the button label should remain:

```text
Restart
```

The confirmation text must spell out that this is a rolling task recreation, not a definition change:

```text
This will force a rolling task recreation using the existing service definition.
It does not change the declared image, replicas, mounts, labels, or networks.
```

This keeps the user's mental model intact (they pressed Restart) while honouring the IaC-safety invariant in the wording.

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

For a newer major release that DriftLock will not auto-apply:

```text
New major available
Informational only: automatic major upgrades are disabled
```

This separation makes the difference between an action DriftLock can take and information it can only surface unambiguous.

## Related

- [Runtime actions](../runtime-actions.md)
- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Viewports](viewports.md)
- [Panels and overlays](panels-and-overlays.md)
- [Image update decision explanations](../images.md#96-update-decision-explanation)
- [Swarm reconciliation](../edge-cases.md#1511-swarm-reconciliation)
- [Security model](../security.md)
- [Preflight visual contract](../../design_system/components/layout.md#dangerous-action-preflight)

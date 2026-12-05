# Runhold Design Tokens — Canonical Reference

The token names and values are the design snapshot's [tokens.md](../../../design_system/tokens.md)
and `tokens.css` ([Design export](../../../internal/design-export.md#design-export)). Frontend code
references tokens only, never a hard-coded value. `web/src/styles/tokens.css` is the one file in the
app that defines them, and the `design snapshot` hook checks every token it shares with the
snapshot. The rules for using a token, and for adding one, are in
[foundations.md](foundations.md#token-rules).

The sections below keep the snapshot's headings, so a link to a token group lands here and points
on; what stays on this page is what the spec owns, and the app's tokens the snapshot does not carry.

> **Theme switching:** `data-theme="light"` on the root element selects the paper theme; dark is the
> default (`:root`). [theming-and-i18n.md](../theming-and-i18n.md) has the theme selector's
> behaviour and the preference it persists.

---

## Surface tokens

The snapshot's [Surface tokens](../../../design_system/tokens.md#surface-tokens).

## Text tokens

The snapshot's [Text tokens](../../../design_system/tokens.md#text-tokens).

## Status tokens

The snapshot's [Status tokens](../../../design_system/tokens.md#status-tokens).

## Action tokens

The snapshot's [Action tokens](../../../design_system/tokens.md#action-tokens).

## Border tokens

The snapshot's [Border tokens](../../../design_system/tokens.md#border-tokens).

## Focus token

The snapshot's [Focus token](../../../design_system/tokens.md#focus-token). The focus ring is always
visible, never suppressed ([accessibility.md](../accessibility.md)).

## Operational tokens

Aliases the app defines in `web/src/styles/tokens.css` over the status triads, used by
[badges.md](badges.md) and [states.md](states.md). The snapshot's [Operational
tokens](../../../design_system/tokens.md#operational-tokens) uses the triads directly and carries
none of these names, so this table stays here until the design system names them
([design-system-upstream.md](../../../internal/notes/design-system-upstream.md)).

| Token | Resolves to | Meaning |
| --- | --- | --- |
| `--agent-online` | `--ok` | Agent heartbeat within expected window |
| `--agent-degraded` | `--warn` | Agent connected but its Docker daemon is unreachable |
| `--agent-offline` | `--warn` | No heartbeat: amber, not red |
| `--badge-drift` | `--warn` | `image-digest-drift` runtime condition |
| `--badge-rollback` | `--danger` | `rollback-detected` runtime condition |
| `--badge-orphaned` | `--fg-subtle` | `orphaned-compose-container` (neutral) |
| `--badge-agent` | `--warn` | `agent-offline` badge on workload/container |
| `--stale` | `--warn` | Stale-data foreground marker |
| `--stale-bg` | `--warn-bg` | Stale-data tinted background |
| `--stale-border` | `--warn-border` | Stale-data border |

An offline agent is told apart from a degraded one by its hollow status dot and its label, never by
hue alone ([accessibility.md](../accessibility.md#status-colours-and-badges)).

## Density tokens

The snapshot's [Density tokens](../../../design_system/tokens.md#density-tokens). Density is chosen
in Settings → Appearance ([theming-and-i18n.md](../theming-and-i18n.md#density)); comfortable is the
default.

## Overlay & utility tokens

The snapshot's [Overlay & utility tokens](../../../design_system/tokens.md#overlay--utility-tokens).

## Z-scale tokens

The snapshot's [Z-scale tokens](../../../design_system/tokens.md#z-scale-tokens).

## Typography tokens

The snapshot's [Typography tokens](../../../design_system/tokens.md#typography-tokens).

## Spacing and radii

The snapshot's [Spacing and radii](../../../design_system/tokens.md#spacing-and-radii).

## Runtime panel tokens

The snapshot's [Runtime panel tokens](../../../design_system/tokens.md#runtime-panel-tokens), for
the panel's resize edge ([panels-and-overlays.md § Resize](../panels-and-overlays.md#resize)).

### Runtime panel breakpoints

The snapshot's [Runtime panel
breakpoints](../../../design_system/tokens.md#runtime-panel-breakpoints).

The panel's geometry — 380px default, 200px minimum, 240px of page, 24px keyboard step, and the
440px split minimum — is behaviour, not styling. It lives as named constants in
`web/src/composables/useRuntimePanelGeometry.ts`.

### Log colour tokens

The snapshot's [Log colour tokens](../../../design_system/tokens.md#log-colour-tokens): the 16
colours a log line's ANSI SGR escapes select in the Logs tab
([logs.md](../../observability/logs.md)).

## Shell tokens

The snapshot's [Shell tokens](../../../design_system/tokens.md#shell-tokens). The phone navigation
scrim starts below `--topbar-h`.

## Modal tokens

The snapshot's [Modal tokens](../../../design_system/tokens.md#modal-tokens). The job icon tile of
a maintenance row mirrors `--modal-icon`.

## Motion tokens

The snapshot's [Motion tokens](../../../design_system/tokens.md#motion-tokens).
`prefers-reduced-motion` is honoured: [theming-and-i18n.md](../theming-and-i18n.md#reduced-motion)
has the degradation rules.

---

## Related

- `web/src/styles/tokens.css` — the app's tokens.
- [Foundations](foundations.md) — how the tokens are used, and how one is added.
- [Badges](badges.md) — how operational tokens render as components.
- [States](states.md) — skeleton, empty, error patterns.
- [Theming and i18n](../theming-and-i18n.md) — theme selector behavior, i18n.

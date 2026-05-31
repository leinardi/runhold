# Theming and Internationalisation

[Feature index](../README.md) / [UI](README.md) / Theming and Internationalisation

This page declares DriftLock's posture on dark mode and on internationalisation so the frontend code converges on a single approach. Both topics
have implementation implications even when they are not user-facing features yet.

## Dark Mode

Dark mode ships in v0.1. See [Roadmap §16.1](../roadmap.md#161-version-01-swarm-first-readaction-core).

- Theme is user-selectable: `System` (default — follows `prefers-color-scheme`), `Light`, `Dark`.
- The selector lives under `Settings → Appearance` (see [Activity and settings](activity-settings.md#settings)).
- The user's choice is persisted per account in controller storage, with a session fallback for unauthenticated states.

### Token convention

Frontend code must not hard-code hex values for colours. Use semantic CSS variables / design tokens, grouped as follows:

```text
surface.background
surface.elevated
surface.muted

text.primary
text.secondary
text.muted
text.inverse

status.info
status.success
status.warning
status.error

action.primary
action.danger
action.disabled

border.default
border.strong
focus.ring
```

Each token resolves to a different value per theme. Theme-aware components reference tokens only; never raw colours. This is enforced by lint where
possible.

### Status tokens

Status tokens drive the badges defined in [Accessibility](accessibility.md#status-colours-and-badges) and the severity colours in
[Notifications and toasts](notifications-and-toasts.md#severity-colour-and-icons). The same severity uses the same token group across surfaces so a
`Failed` badge, a failed-action toast, and a connection-lost banner read as the same colour family.

### Reduced motion

Independent of theme, the frontend honours `prefers-reduced-motion`. See [Accessibility](accessibility.md#motion-and-reduced-motion).

## Internationalisation

The product ships in English only. i18n localisation is unscheduled; see [Roadmap §16.9](../roadmap.md#169-beyond-v08--unscheduled).

Frontend code must still wrap every user-visible string in the project's i18n helper from day one (v0.1). This means a future i18n rollout is a
string-table swap, not a codebase-wide refactor.

### Wrapping convention

- Every user-visible string goes through `t('key')` (or the project's equivalent helper).
- Keys are namespaced by surface: `workloads.list.columns.name`, `actions.preflight.confirm`, `errors.connection.lost`, etc.
- Date, time, and number formatting goes through the i18n helper as well, even though the default locale is `en` — this prevents `toLocaleString()`
  drift between components.
- Pluralisation and gender are handled by the helper; do not concatenate strings.

### What does **not** need wrapping

- Identifiers that are user-supplied or Docker-supplied (workload names, image digests, container IDs, node labels).
- Code blocks and `<pre>` content.
- Developer-only debug surfaces.

## Related

- [Accessibility](accessibility.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Activity and settings](activity-settings.md)

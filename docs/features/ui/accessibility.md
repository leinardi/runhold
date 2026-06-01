# Accessibility

[Feature index](../README.md) / [UI](README.md) / Accessibility

DriftLock's accessibility target is **WCAG 2.2 level AA**. The console is a power-user tool that must be operable by anyone whose role includes
acknowledging notifications and acting on Docker runtime state — including users relying on keyboard-only input, screen readers, or non-default
colour/motion settings.

## Keyboard-Only Operation

Every action reachable by mouse must also be reachable by keyboard. This includes:

- Action-bar items on every resource (see [Actions and edge cases](actions-and-edge-cases.md#action-bar-pattern)).
- Row selection and detail navigation (see [Keyboard shortcuts](keyboard-shortcuts.md#list-navigation)).
- Panel and drawer dismissal (`Esc`).
- Multi-replica terminal selection.
- Filter chips on Workloads, Containers, Activity, and Maintenance.

The `?` overlay defined in [Keyboard shortcuts](keyboard-shortcuts.md#discoverability) is the canonical discoverability surface for keyboard users.

## Focus Management

- Tab order follows DOM order; visible focus rings on every interactive element.
- Opening a drawer or panel moves focus to the panel; closing returns focus to the originating element.
- Modal/sheet content traps focus until dismissed.
- Skip-to-content link on every page for screen readers and keyboard users.

Focus ring visual spec (2px teal outline, ~55% alpha):
[`docs/design_system/tokens.md`](../../design_system/tokens.md#focus-token).

## ARIA Roles

| Surface                    | Role                                                                    |
|----------------------------|-------------------------------------------------------------------------|
| Top bar                    | `banner`                                                                |
| Sidebar                    | `navigation`, labelled `Main`                                           |
| Main content region        | `main`                                                                  |
| Workload/container tables  | `table` with `rowheader` for the primary column                         |
| Action bar                 | `toolbar` with descriptive `aria-label`                                 |
| Side drawer / bottom panel | `dialog` with `aria-modal="true"` when modal, `complementary` otherwise |
| Command palette            | `combobox` + listbox pattern (W3C combobox practice)                    |
| Toasts / banners           | `status` (polite) or `alert` (assertive) per severity                   |

## Status Colours and Badges

Status must never rely on colour alone. Every status badge pairs an icon with text. Visual contracts
for all badge types are defined in
[`docs/design_system/components/badges.md`](../../design_system/components/badges.md).

Example pairings:

```text
●  Running
▲  Drift detected
✕  Failed
⏸  Paused
…  Pending
```

Colour-blind-safe palette: the badge component owns colour tokens from
[`docs/design_system/tokens.md`](../../design_system/tokens.md). Contrast against the badge background must meet AA (≥ 4.5:1 for text, ≥ 3:1 for
icons and UI components).

## Live Regions

- Log streams and terminal output are visually live but should **not** announce continuously to screen readers. They are wrapped in a non-live
  region by default; a `Mute / Announce` toggle near the panel header lets users opt into announcements.
- Action results that surface as toasts use `status` (polite) for success and `alert` (assertive) for failure.
- Connection-lost and agent-offline banners use `alert`.

Live-region visual implementation: [`docs/design_system/components/states.md`](../../design_system/components/states.md#toasts).

## Motion and Reduced Motion

Honour `prefers-reduced-motion`:

- Skeleton shimmer and transitions degrade to fades.
- Drawer slide-in becomes an instant appearance.
- Toast auto-dismiss timing remains unchanged; motion of dismissal is removed.

See [Theming and i18n](theming-and-i18n.md#reduced-motion) for the token wiring.

## Forms and Validation

Settings and Maintenance config forms must:

- Pair every input with a programmatically associated label.
- Surface validation errors inline next to the offending field, referenced via `aria-describedby`.
- Avoid `placeholder` as the only label.

## Testing Expectations

Each new surface added to the UI is reviewed against:

- Keyboard-only traversal of the happy path.
- VoiceOver / NVDA pass over the main content region.
- Axe-core run with zero AA violations in the page's default state.

## Related

- [Keyboard shortcuts](keyboard-shortcuts.md)
- [Theming and i18n](theming-and-i18n.md)
- [Notifications and toasts](notifications-and-toasts.md)
- [Error, empty, and loading states](error-empty-loading-states.md)
- [Viewports](viewports.md)
- [Badge visual contracts](../../design_system/components/badges.md)
- [Token reference](../../design_system/tokens.md)

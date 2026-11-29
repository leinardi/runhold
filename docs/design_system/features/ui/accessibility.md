# Accessibility

[Feature index](../README.md) / [UI](README.md) / Accessibility

Runhold's accessibility target is **WCAG 2.2 level AA**. The console is a power-user tool that must
be operable by anyone whose role includes acknowledging notifications and acting on Docker runtime
state — including users relying on keyboard-only input, screen readers, or non-default colour/motion
settings.

## Keyboard-Only Operation

Every action reachable by mouse must also be reachable by keyboard. This includes:

- Action-bar items on every resource (see [Actions and edge
  cases](actions-and-edge-cases.md#action-bar-pattern)).
- Row selection and detail navigation (see [Keyboard
  shortcuts](keyboard-shortcuts.md#list-navigation)).
- Panel and drawer dismissal (`Esc`).
- Multi-replica terminal selection.
- Filter chips on Workloads, Containers, Activity, and Maintenance.

The `?` overlay defined in [Keyboard shortcuts](keyboard-shortcuts.md#discoverability) is the
canonical discoverability surface for keyboard users.

## Focus Management

- Tab order follows DOM order; visible focus rings on every interactive element.
- Opening a panel moves focus to the panel; closing returns focus to the originating element. The
  runtime panel does not trap focus — it pushes the page, which stays reachable by Tab.
- Modal/sheet content traps focus until dismissed.
- An alert dialog places initial focus by its tone. A danger dialog focuses **Cancel**, so a stray
  `Enter` never confirms a destructive action; a primary dialog focuses its confirm button. A
  blocked confirm stays focusable with `aria-disabled` and points at the reason with
  `aria-describedby`. Closing a dialog returns focus to the control that opened it.
- When that control has gone or can no longer take focus, focus goes to the nearest thing that
  can, never to `body`. In order: the trigger of the menu or sheet it sat in, the overflow trigger
  of its card or row, the next row of its list, then the previous one, the list's heading, and the
  page's heading. So Remove from a detail ⋯ menu returns to ⋯, Stop from the phone Actions sheet
  returns to More actions, and a confirmed Restart whose button the rollout disabled returns to
  its card's ⋯. A row shortcut that opened a confirmation returns to the row, and one that
  navigated returns to the new page's heading. The palette closed without running a command
  returns to what was focused before it opened, or to the page's heading. Some controls are
  replaced by their result: End session gives focus to New session, and a Load more that loaded
  the last page gives it to the last card loaded.
- Skip-to-content link on every page for screen readers and keyboard users. It is the first
  focusable element and moves focus to the main content.
- The phone navigation drawer is a modal sheet. Opening it moves focus in, focus is trapped
  inside, and the page behind is inert. `Esc`, its Close button, the scrim and any navigation
  close it, and focus returns to the hamburger. While closed it is not rendered, so `Tab` never
  reaches its links. The hamburger carries `aria-expanded` and `aria-controls`, and its label
  reads Open navigation or Close navigation.

Focus ring visual spec (2px teal outline, ~55% alpha):
[`docs/design_system/tokens.md`](../../design_system/tokens.md#focus-token).

## ARIA Roles

| Surface | Role |
| --- | --- |
| Top bar | `banner` |
| Sidebar | `navigation`, labelled `Main` |
| Main content region | `main` |
| Workload/container tables | `table` with `rowheader` for the primary column |
| Action bar | `toolbar` with descriptive `aria-label` |
| Runtime panel (logs / terminal / inspect) | `complementary` with an `aria-label` — it pushes the page instead of covering it, so it is never `aria-modal`. Its top edge is a focusable `separator` with `aria-valuenow` / `aria-valuemin` / `aria-valuemax` in px |
| Command palette | `combobox` + listbox pattern (W3C combobox practice) |
| Tab bars (Resources, the panels' tabs) | `tablist` with an `aria-label`; each tab is a `tab`, the active one `aria-selected` |
| Disclosures (the multi-arch image expander) | `button` with `aria-expanded` |
| Alert dialog, danger tone | `alertdialog`, `aria-modal`, labelled by its title and described by its body — see [Alert dialogs](../../design_system/components/layout.md#alert-dialogs) |
| Alert dialog, primary tone | `dialog`, `aria-modal`, labelled by its title and described by its body |
| Toasts / banners | `status` (polite) or `alert` (assertive) per severity |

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
[`docs/design_system/tokens.md`](../../design_system/tokens.md). Contrast against the badge
background must meet AA (≥ 4.5:1 for text, ≥ 3:1 for icons and UI components).

## Live Regions

- Log streams and terminal output are visually live but should **not** announce continuously to
  screen readers. They are wrapped in a non-live region by default; a `Mute / Announce` toggle near
  the panel header lets users opt into announcements.
- Action results that surface as toasts use `status` (polite) for success and `alert` (assertive)
  for failure.
- Connection-lost and agent-offline banners use `alert`.

Live-region visual implementation:
[`docs/design_system/components/states.md`](../../design_system/components/states.md#toasts).

## Motion and Reduced Motion

Honour `prefers-reduced-motion`:

- Skeleton shimmer and transitions degrade to fades.
- The runtime panel’s rise from the bottom edge becomes an instant appearance.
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

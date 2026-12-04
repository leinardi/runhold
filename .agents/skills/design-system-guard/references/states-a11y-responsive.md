# Interaction states, accessibility, responsive and density — runhold

Detail for [design-system-guard](../SKILL.md). Read it before building or changing an interactive
or data-bearing surface.

## Interaction states

Every interactive or data-bearing surface accounts for the relevant states. Reference
`docs/features/ui/visual/states.md` and `docs/features/ui/error-empty-loading-states.md`.

Plus `default`, `hover`, `active`, `disabled` and `selected`, these have runhold-specific rules:

| State | Rule |
| --- | --- |
| `focus-visible` | Visible ring via `var(--ring)`; do not hide it |
| `loading` | Skeleton that **matches the final layout** — never spinner-only on initial load |
| `error` | Use the defined error families: connection-lost banner, agent-offline block, action-failed toast with Retry/Report, inline permission-denied |
| `empty` | Reassuring message; the CTA must never imply IaC authoring |
| `destructive` | Names the blast radius; confirms IaC is untouched |
| `stale` | Stale data is **marked, never hidden** — use `StaleMarker` / `var(--stale-*)` tokens |

**Agent-offline** blocks logs, terminal, restart, prune, and remove on the affected node, and greys
out update badges for all workloads owned by that agent.

## Accessibility

- **Focus-visible** — every interactive element shows `var(--ring)` on `:focus-visible`. Do not
  suppress outline globally.
- **Color + label** — never communicate state with color alone; pair it with text or an icon, as
  `StatusBadge` and `AgentPill` do.
- **Reduced motion** — section 5 of `web/src/styles/tokens.css` overrides motion durations under
  `prefers-reduced-motion`. Do not bypass it with hardcoded `transition` or `animation` values.
- **Contrast** — verify against both themes; toggle `data-theme="light"` on `<html>`.

## Responsive and density

- **Breakpoints** — use the existing ones from `docs/features/ui/viewports.md`. Do not introduce
  media queries outside the established breakpoints.
- **Density** — the `[data-density="compact"]` / `[data-density="comfortable"]` cascades are defined
  in section 4 of `web/src/styles/tokens.css`. Honor them; do not hardcode compact-only spacing in
  component styles.
- **Layout patterns** — read `docs/features/ui/visual/layout.md`, the design system's
  `docs/design_system/components/styles/shell.css` and the prototype's `Main.dc.html` before
  writing new layout CSS.

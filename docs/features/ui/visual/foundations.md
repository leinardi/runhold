# Runhold Foundations — Visual Contracts

The rules that belong to no single component: how a token is used or added, how an interactive
element answers, and what accessibility asks of the look. Read this, the design snapshot's [Visual
foundations](../../../design_system/README.md#visual-foundations) and the prototype's board before a
UI change.

How the console looks is the design snapshot's ([Design export](../../../internal/design-export.md#design-export)):
colour, type, spacing, motion, elevation and the token values live in its
[README](../../../design_system/README.md#visual-foundations) and
[tokens.md](../../../design_system/tokens.md), and the components in its `components/` and
`docs/components/`. These pages keep what the spec owns: behaviour, copy and accessibility
([decisions.md](../../technical-stack/decisions.md) wins over both). [tokens.md](tokens.md),
[badges.md](badges.md), [iconography.md](iconography.md), [layout.md](layout.md) and
[states.md](states.md) do the same for their components. Where none of these answers, the shipped
console is the visual reference.

---

## Themes

The look of both themes is the snapshot's ([Theme](../../../design_system/README.md#theme)). The
operator's preference starts at System. Every change is checked in both themes. See
[theming-and-i18n.md](../theming-and-i18n.md#dark-mode).

## Backgrounds

The snapshot's [Backgrounds](../../../design_system/README.md#backgrounds) and [Shadows and
elevation](../../../design_system/README.md#shadows-and-elevation).

## Colour

The snapshot's [Color](../../../design_system/README.md#color) and the status triads in its
[tokens.md](../../../design_system/tokens.md#status-tokens).

## Type

The snapshot's [Type](../../../design_system/README.md#type) and [Typography
tokens](../../../design_system/tokens.md#typography-tokens). Machine-truthful text is monospace
([iconography.md](iconography.md#typography-as-data-iconography)).

## Spacing

The grid and the scale are the snapshot's ([Spacing and
layout](../../../design_system/README.md#spacing-and-layout)).

- List surfaces take their vertical space from the density tokens, so both densities work
  ([tokens.md](tokens.md#density-tokens)). Compact-only spacing is never written into a component.
- The page breakpoints are the two in [viewports.md](../viewports.md#breakpoints); the local ones a
  component reflows at are the snapshot's
  ([layout.md](../../../design_system/docs/components/layout.md#breakpoints)).

## Motion

The durations, easings and what moves are the snapshot's
([Motion](../../../design_system/README.md#motion)).

Reduced motion removes all of it ([theming-and-i18n.md](../theming-and-i18n.md#reduced-motion)). A
hardcoded `transition` or `animation` duration would bypass that.

## Interaction states

How each state looks is the snapshot's ([Interaction
states](../../../design_system/README.md#interaction-states)). What the spec adds:

| State | Rule |
| --- | --- |
| Focus | A visible focus ring on every interactive element, never suppressed |
| Disabled | A reason where the block has one ([states.md](states.md#disabled-with-a-reason-blockedbtn)) |
| Loading, empty, error, stale | [states.md](states.md) |
| Destructive | A confirmation that names the blast radius. One unconfirmed click never destroys ([layout.md](layout.md#alert-dialogs)) |

Hover, pointer and focus styling match behaviour: a row that navigates nowhere stays inert.

State is never carried by colour alone: an icon or text always says it too
([accessibility.md](../accessibility.md#status-colours-and-badges)). Contrast is checked in both
themes.

## Token rules

`web/src/styles/tokens.css` is the only file in the app that defines a design value, and the
`design snapshot` hook checks every token it shares with the snapshot's `tokens.css`.

- No raw colour literal (`#hex`, `rgb()`, `oklch()`, `hsl()`) outside it.
- No raw number for spacing, radius, shadow, font size, line height, z-index, duration or easing:
  use `var(--space-*)`, `var(--radius-*)`, `var(--shadow-*)`, `var(--text-*)`, `var(--lh-*)`,
  `var(--z-*)`, `var(--dur-*)`, `var(--ease-*)`.
- A component reads a semantic token (`--surface-2`, `--fg-muted`), never a step of a primitive ramp
  (`--slate-9`); the ramps exist for the semantic tokens to resolve to.
- No arbitrary Tailwind value (`bg-[#abc]`, `w-[123px]`, `text-[14px]`, `duration-[200ms]`). A value
  that no token expresses means a token is missing.
- For a one-off surface, a composition of existing tokens
  (`color-mix(in oklch, var(--fg) 8%, transparent)`) is better than a new token.

Conditional classes are merged with `cn()` (`web/src/lib/utils.ts`). A new component composes the
shadcn-vue primitives and existing components before it adds anything; a generated primitive is
extended by composition or by a variant, and never forked unless its variants cannot express the
difference, with the reason in the file's header.

### Adding a token

A token is durable API. Add one only when no existing token covers the meaning and the value recurs
across surfaces.

1. Add it to the design system first: a row in
   [design-system-upstream.md](../../../internal/notes/design-system-upstream.md), published to the
   artifact's `tokens.json` and synced (`design-sync`), which brings it into the snapshot's
   `tokens.json`, `tokens.md` and `tokens.css`.
2. Add the custom property to `web/src/styles/tokens.css` with the same value, dark (`:root`) and
   light (`[data-theme="light"]`), and in the shadcn-vue bridge if it maps to one of its slots.
3. Name it for its meaning (`--surface-glass`, `--agent-degraded-fg`), never for how it looks
   (`--gray-overlay-3`).

## Changing a visual rule

A change to how the console looks is made in the design artifacts and synced
([design-system-upstream.md](../../../internal/notes/design-system-upstream.md)), then followed in
`web/`. A change to behaviour, copy or accessibility updates the page that owns the rule in the same
change as the code. When a page, the snapshot and the console disagree, work out which is stale
before changing any of them, and say so in the commit.

---

## Related

- [Token reference](tokens.md)
- [Content](../content.md)
- [Accessibility](../accessibility.md)
- [Viewports](../viewports.md)
- [Theming and i18n](../theming-and-i18n.md)

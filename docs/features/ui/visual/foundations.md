# Runhold Foundations — Visual Contracts

The visual rules that belong to no single component: how colour, type, space and motion are used,
how an interactive element answers, and how a token is used or added. Read this before a UI change.
[tokens.md](tokens.md) names the tokens; [badges.md](badges.md), [iconography.md](iconography.md),
[layout.md](layout.md) and [states.md](states.md) own the components. Where none of these pages
answers, the shipped console is the visual reference.

The aesthetic is a **control room**: calm, dark-first, instrument-grade. Structure is hairline,
anything machine-truthful is monospace, and colour carries operational meaning.

---

## Themes

The dark theme is the base (`:root`) and sets the mood. The light "paper" theme is a full
alternative, not a fallback. The operator's preference starts at System. Every change is checked in
both themes. See
[theming-and-i18n.md](../theming-and-i18n.md#dark-mode).

## Backgrounds

- Flat neutral surfaces. No imagery, no gradients as decoration, no patterns.
- The only texture is the monospace data itself and the hairline borders.
- Hairline borders do most of the structural work. In the dark theme, elevation is a step of surface
  lightness with a border, not a heavy shadow. See
  [layout.md](layout.md#shadows--elevation).

## Colour

- Neutrals are a cool slate with a hint of blue, never a warm grey.
- One brand accent, the cyan-teal `--primary`, means live, selected or interactive: primary actions,
  focus rings, selected state, live indicators. It is never decoration.
- Colour is low-chroma and carries meaning. Large fills are neutral; saturated colour appears only
  in pills, indicators, thin accents and small soft-tinted backgrounds.
- Every status uses its foreground, soft background and border triad
  ([tokens.md](tokens.md#status-tokens)). Danger alone has a filled treatment, for a destructive
  confirm button: `--danger-solid`, `--danger-solid-hover` on hover, and `--fg-on-solid` text.

## Type

- IBM Plex Sans for UI text, IBM Plex Sans Condensed for tracked uppercase eyebrows and dense column
  labels, IBM Plex Mono for everything machine-truthful
  ([iconography.md](iconography.md#typography-as-data-iconography)). The fonts are self-hosted.
- Headings are 600 with slightly negative tracking, body is 400, labels are 600 condensed.
- The scale runs from 10px to 48px. Dense screens use 13–14px.
- Numbers that align use tabular numerals.

## Spacing

- A 4px grid, with 2px half-steps for dense inner spacing.
- Dense data uses 8/12/16; comfortable reading uses 16/24/32.
- List surfaces take their vertical space from the density tokens, so both densities work
  ([tokens.md](tokens.md#density-tokens)). Compact-only spacing is never written into a component.
- The breakpoints are the two in [viewports.md](../viewports.md#breakpoints). A component adds no
  media query of its own outside them.

## Motion

- Calm and quick: 120–280ms, `--ease-out` or `--ease-standard`. No bounce, no spring.
- Menus, panels and toasts fade with a small (2–4px) translate or scale.
- A live update flashes a brief, soft highlight. It never slides.
- Loading is a thin progress bar or a subtle skeleton, not a spinner where one can be avoided.
- Reduced motion removes all of it ([theming-and-i18n.md](../theming-and-i18n.md#reduced-motion)). A
  hardcoded `transition` or `animation` duration would bypass that.

## Interaction states

| State | Rule |
| --- | --- |
| Hover | A clickable card moves to `--surface-1` with a `--border-default` border, a clickable row to `--surface-1`; a button moves one surface step (ghost and secondary) or to `--primary-hover`; a link underlines or lightens |
| Press | A primary button darkens to `--primary-active`. Nothing shrinks or moves, and no other control has a press style |
| Focus | A 2px `--ring` outline, offset, on every interactive element and never suppressed |
| Selected | `--primary-bg` fill, `--primary` text or marker |
| Disabled | 0.45 opacity (0.4 on an icon or card action), and a reason where the block has one ([states.md](states.md#disabled-with-a-reason-blockedbtn)) |
| Loading, empty, error, stale | [states.md](states.md) |
| Destructive | The danger triad and a confirmation that names the blast radius. One unconfirmed click never destroys ([layout.md](layout.md#alert-dialogs)) |

Hover, pointer and focus styling match behaviour: a row that navigates nowhere stays inert.

State is never carried by colour alone: an icon or text always says it too
([accessibility.md](../accessibility.md#status-colours-and-badges)). Contrast is checked in both
themes.

## Token rules

`web/src/styles/tokens.css` is the only file that defines a design value.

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

1. Add the custom property to `web/src/styles/tokens.css`, with its dark (`:root`) and light
   (`[data-theme="light"]`) values, and in the shadcn-vue bridge if it maps to one of its slots.
2. Add a row to the matching table in [tokens.md](tokens.md).
3. Name it for its meaning (`--surface-glass`, `--agent-degraded-fg`), never for how it looks
   (`--gray-overlay-3`).

## Changing a visual rule

Update the page that owns the rule in the same change as the code. When a page and the console
disagree, work out which is stale before changing either, and say so in the commit.

---

## Related

- [Token reference](tokens.md)
- [Content](../content.md)
- [Accessibility](../accessibility.md)
- [Viewports](../viewports.md)
- [Theming and i18n](../theming-and-i18n.md)

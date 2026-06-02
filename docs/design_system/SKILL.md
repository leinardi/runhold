---
name: driftlock-design
description: Use this skill to generate well-branded interfaces and assets for DriftLock, either for production or throwaway prototypes/mocks/etc. Contains essential design guidelines, colors, type, fonts, assets, and UI kit components for prototyping a calm, control-room runtime console for Docker Swarm & Compose.
user-invocable: true
---

# DriftLock Design System

Read the `README.md` file within this skill, and explore the other available files.

If creating visual artifacts (slides, mocks, throwaway prototypes, etc), copy assets out and create
static HTML files for the user to view. If working on production code, you can copy assets and read the
rules here to become an expert in designing with this brand.

If the user invokes this skill without any other guidance, ask them what they want to build or design,
ask some questions, and act as an expert designer who outputs HTML artifacts _or_ production code,
depending on the need.

## Quick map

- `README.md` — context, content + visual foundations, iconography, full index. **Read first.**
- `colors_and_type.css` — the token foundation (color, type, spacing, radii, motion). **Import first**
  in any artifact, then layer your own styles on the CSS variables. Dark theme is `:root`; add
  `data-theme="light"` for the paper theme.
- `assets/` — `logomark.svg`, `logomark-mono.svg`, `favicon.svg`.
- `preview/` — small spec cards (colors, type, spacing, components) you can read for exact patterns.
- `ui_kits/console/` — the product: copy components / patterns from here for any in-app screen.
- `ui_kits/web/` — the open-source landing/marketing site.

## Production Vue translation

- Use shadcn-vue primitives on Reka UI for shared chrome: buttons, inputs, badges, tooltips, dialogs,
  sheets, skeletons, menus, and toasts.
- Keep generated primitives under `web/src/components/ui/`; compose them from DriftLock components rather
  than editing generated internals for product behavior.
- Bridge DriftLock semantic tokens to shadcn-vue CSS variables; `colors_and_type.css` and `tokens.md`
  remain the visual source of truth.
- Use `lucide-vue-next` for icons and `vue-sonner` for toasts.

## Non-negotiables when designing for DriftLock

1. **Dark-first control room.** Cool slate-ink neutrals; elevation by surface lightness + hairline
   borders; one calm cyan-teal accent (`--primary`) used only for interactive/live/lock meaning.
2. **Status colors carry meaning, never decoration:** `--ok` synced, `--warn` drift, `--danger`
   destructive/failed, `--info` neutral, `--release` new-version awareness (informational only).
   Always pair a color with a text label.
3. **IBM Plex Sans** for UI, **IBM Plex Mono** for anything machine-truthful (digests, refs, metrics,
   timestamps, terminals). Eyebrows are tracked uppercase IBM Plex Sans Condensed.
4. **Lucide icons**, ~1.75px stroke, `currentColor`. No emoji.
5. **Voice:** calm, precise, verb-first ("Refresh image"). Sentence case. Address the operator as
   "you". Every destructive action names its blast radius and reassures that **IaC is the source of
   truth** and won't be touched.
6. **Image updates are same-reference digest refreshes only** — never call them upgrades.
7. **Calm motion** (120–280ms, ease-out, no bounce). Subtle shadows. Moderate radii (7px controls,
   10px cards).
8. **Agent status is tri-state** (Online green · Degraded amber · Offline amber). Offline stays in the
   **amber/attention** family, not red, and is told apart from degraded by a **hollow status dot** —
   never hue alone. Offline blocks logs/terminal/restart/prune/remove on that node.
9. **Runtime drift badges** are a fixed vocabulary (`image-digest-drift`, `rollback-detected`,
   `unmanaged-resource`, `orphaned-compose-container`, `agent-offline`) — rounded condensed-caps pills
   with an icon + short readable label (`Digest drift`, not the raw key), one hue each, distinct from
   the headline status pill. They describe a _current condition_ — a past operator action is an
   **Activity-log event, not a badge** (the old `manual-runtime-action` badge is retired).
   9b. **Status & update badges** carry workload state. The **status badge** is the headline runtime state
   as icon + text (`Running`/`Restarting`/`Pending`/`Paused`/`Failed`), never colour alone; the
   **update badge** discloses the image/update _policy outcome_ (`Current`, `Update available`, `Major
   available`, `Pinned`, `Monitor only`, `Registry auth failed`) — never a bare "update available" —
   and greys out when the owning agent is offline. **Workload type** is one canonical `typechip`
   (`Swarm`/`Compose`/`Standalone`) everywhere it appears.
10. **Declare loading / empty / error for every surface.** Skeleton-on-initial-load (matches final
    layout), reassuring empties (CTAs never imply IaC authoring), and the defined error families
    (connection-lost banner, agent-offline block, action-failed toast with Retry/Report, inline
    permission-denied). Stale data is **marked, never hidden**.

When in doubt, open the closest `preview/` card or a `ui_kits/console` component and match it.

# DriftLock open-source site — UI kit

A single-page marketing / project site for the open-source DriftLock console. It reuses the same
design tokens and control-room aesthetic as the product, so the brand reads consistently from landing
page to console.

## Run it

Open `index.html`. Loads React 18 + Babel, Lucide, the design tokens (`../../colors_and_type.css`), and
`site.css`.

## Sections (all in `Landing.jsx`)

- **Nav** — sticky, blurred; logo, links, version badge, GitHub star button, docs CTA.
- **Hero** — eyebrow, headline with teal accent, lede, CTAs, and a **copyable install command**
  (click the copy button — uses the Clipboard API).
- **Product preview** — a framed static mock of the console's **Workloads** view (browser chrome +
  canonical sidebar + workload rows with icon+text **status badges** and a **digest-drift** badge) so
  visitors see the current product. Nav taxonomy and status vocabulary track the console UI kit.
- **Features** — six cards: observe across nodes, digest-aware refresh, safe/auditable actions,
  logs &amp; terminals, scheduled maintenance, release awareness.
- **Scope** — "What DriftLock is — and isn't": the honest is/isn't list that encodes the core principle
  that IaC stays the source of truth.
- **Footer** — brand, links, GPLv3 license.

## Files

| File          | Role                                                                             |
|---------------|----------------------------------------------------------------------------------|
| `index.html`  | Page shell; loads deps and mounts `<Site>`.                                      |
| `site.css`    | All landing styles, built on the design tokens. Responsive at 860px.             |
| `Landing.jsx` | `Nav`, `Hero`, `ProductPreview`, `Features`, `Scope`, `Footer` + a local `Icon`. |

## Notes

- Cosmetic only — copy and stats (stars, version) are placeholders.
- The teal/violet radial wash (`.bg-wash`) is the **only** place decorative gradient is allowed in the
  brand; never use it behind dense data.

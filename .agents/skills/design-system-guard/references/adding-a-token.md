# Adding a new design token — runhold

Detail for the token rules in [design-system-guard](../SKILL.md). Read it only when no existing
token, token composition, or token-backed Tailwind utility can express the value.

New tokens are durable API — only add one when an existing token cannot semantically cover the need
and the value will recur across surfaces. For a one-off surface, compose existing tokens instead
(e.g. `color-mix(in oklch, var(--fg) 8%, transparent)`).

1. Add the CSS custom property to `docs/design_system/colors_and_type.css` with dark (`:root`) and
   light (`[data-theme="light"]`) values.
2. Add a row to the matching table in `docs/features/ui/visual/tokens.md`.
3. Mirror the token in `web/src/styles/tokens.css` (sections 2a/2b for theme tokens; section 7 if it
   maps to a shadcn-vue slot like `--background`, `--border`, etc.).
4. Use a semantic name (`--surface-glass`, `--agent-degraded-fg`), never a visual one
   (`--gray-overlay-3`).

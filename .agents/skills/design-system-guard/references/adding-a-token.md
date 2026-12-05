# Adding a new design token — runhold

Detail for the token rules in [design-system-guard](../SKILL.md). Read it only when no existing
token, token composition, or token-backed Tailwind utility can express the value.

New tokens are durable API — only add one when an existing token cannot semantically cover the need
and the value will recur across surfaces. For a one-off surface, compose existing tokens instead
(e.g. `color-mix(in oklch, var(--fg) 8%, transparent)`).

**A design token is added upstream first.** The design system owns every token it defines, and the
`design snapshot` hook holds `web/src/styles/tokens.css` to it, so a token the app adds alone
fails the hook:

1. Write a note in
   [`design-system-upstream.md`](../../../../docs/internal/notes/design-system-upstream.md): the
   value in dark and light, the semantic name, and the surfaces that use it.
2. Add it to the design system's `tokens.json` through `design-sync`'s publish procedure, with
   the user's approval of the batch; the design system's page regenerates its `tokens.css`.
3. Mirror it in `web/src/styles/tokens.css` (sections 2a/2b for theme tokens; section 7 if it
   maps to a shadcn-vue slot like `--background`, `--border`, etc.) with the same value. The
   snapshot's `tokens.md` documents it; `docs/features/ui/visual/tokens.md` holds no token table.
4. Sync the snapshot (`design-sync` §1) in the same commit, so the hook sees both sides agree.

**An app-only token** — the shadcn-vue bridge, the agent and badge palettes, a layout constant only
the app has — is added to `tokens.css` and to `APP_ONLY_TOKENS` in `scripts/design-import.mjs`,
whose comment says why the design system does not hold it. An app-only alias a spec page names
gets a row in the Operational tokens table of `docs/features/ui/visual/tokens.md`.

Either way, use a semantic name (`--surface-glass`, `--agent-degraded-fg`), never a visual one
(`--gray-overlay-3`).

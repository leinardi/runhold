# Design system changes to send upstream

The design lives in two claude.ai artifacts, pinned unedited in `docs/design_system/`
([Design export](../README.md#design-export)). A change the repository needs from the design is
never made in the snapshot: it is listed here, then worked off by publishing it to the artifacts and
syncing (`design-sync`). Remove an entry in the sync commit that brings it.

Paths are relative to `docs/design_system/`, the snapshot the notes were last checked against
(2026-12-04); a `features/` path is the spec page under `docs/features/`. The fixture,
`prototype/assets/8b6f14c5….js`, is `web/src/demo/data.js` as of the batch (a) sync.

The notes are worked off in batches, one sync commit each, in this order. A note that touches more
than one batch sits in the one that carries most of it, and names the others under "Also in".

## (a) Fixture

Done in the batch (a) sync (2026-12-04): the prototype loads `web/src/demo/data.js` as
`prototype/assets/8b6f14c5….js`. The notes it fixed only in part moved to (c), and an (a) still
named under "Also in" is a fixture part `data.js` does not carry yet.

## (b) Copy and wording

Done in the batch (b) sync (2026-12-04). Its two parts in design-system component files moved to
(d), which rebuilds `components/bundle.js`.

## (c) States and behavior

Done in the batch (c) to (e) syncs (2026-12-04 and 2026-12-05). The last three rows contradicted
the console; the user had them settled on what serves the operator best, not by precedence: a
Compose or standalone card acts on its sole container and refuses with several (the console and
`workloads.md` now say so for Terminal, Inspect and Remove too); run times read in the viewer's
zone, and a cadence names the schedule's zone (`maintenance.md`); and an exited container's badge
reads its exit code, so exit 0 is Complete (`containers.md` § Attention tiers).

## (d) Components and CSS

This section's rows are done in the batch (d1) and (d2a) syncs (2026-12-04); the component and CSS
parts of the (c) and (e) rows shipped with those rows: `components/bundle.js` is rebuilt from
`components/src/`, and `bundle.css` repeats each style edit.

## (e) Tokens

Done in the batch (e) sync (2026-12-05): `--modal-w`, `--modal-icon` and the shell's `--topbar-h`
are in `tokens.json`, `tokens.md` and the generated `tokens.css`, and `dialog.css` reads the
modal two.

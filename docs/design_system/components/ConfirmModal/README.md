The ONE alert dialog.

```text
Variant follows from the config
(components/layout.md § Alert dialogs):
confirm       kind:"primary"                        reversible runtime action
review        kind:"primary", preflight (+diff)      replaces runtime state, recommended path
destroy       kind:"danger"                         Runhold-side deletion, no runtime blast radius
preflight     kind:"danger", preflight              removes / replaces / halts runtime state
consequences  kind:"danger", steps + note, wide     withdraws trust or ends a session
States: blocked:{reason, remedy} (verdict = Yes, confirm unavailable) ·
override:{label, detail} (admin switch; shown only when blocked.protect,
so a hard block is never overridable) ·
noteKind:"warn" (discouraged — steer to the better action).
`icon` is the verb glyph; the confirm button repeats it. Danger dialogs
take initial focus on Cancel so Enter never destroys. A scrim click
cancels every variant; Esc cancels and stops at the dialog.
```

```jsx
<ConfirmModal config={confirm} onCancel={() => setConfirm(null)} onConfirm={confirm.onConfirm} />
```

Props: `config`, `onCancel`, `onConfirm`.

The copy for each action comes from the builders in `components/src/Dialogs.jsx` — `refreshDigestDialog(w)`, `restartWorkloadDialog(w)`, `removeWorkloadDialog(w)`, `deleteJobDialog(m)`, `revokeAgentDialog(a)`, `endSessionDialog(t)`, `removeResourceDialog(r)`, `restartContainerDialog(c)`, `stopContainerDialog(c)`, `removeContainerDialog(c)`, `forceRefreshDialog(w)`, `stopWorkloadDialog(w)`, `runRefreshJobDialog(m)`, `runPruneJobDialog(m)`, `nodePruneDialog(n)`, `endOwnSessionDialog(task, node)` (plus `SCOPE_RUNHOLD`, `containerOwner`, `recreateLine`). Spread one and add the handler: `setConfirm({ ...refreshDigestDialog(w), onConfirm })`. Every confirmation in the console comes from one of these — none is written inline. The Alert dialogs spec cards call the same builders.

Source: `components/src/Overlays.jsx` (first written in the console's `Overlays.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

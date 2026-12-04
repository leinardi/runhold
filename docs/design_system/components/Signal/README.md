State-specific troubleshooting signal.

Variants: danger / warn / info / ok.
icon + title + body + optional action — color is never the only signal.

```jsx
<Signal variant={ownNote.v} icon={ownNote.icon} title={ownNote.title} action={ownNote.action}>
```

Props: `variant="info"`, `icon`, `title`, `children`, `action`.

The signals themselves come from `workloadSignals(w, { blocked, onOpenNode })` and `containerSignals(c, { owner, node, parent, offline, degraded, onOpenNode, onOpenWorkload })` → `{ ownNote, signals }` in `components/src/WorkloadParts.jsx` — the Detail states spec card renders them.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Spec grid — label : value.

rows = [{ k, v, mono, full, copy }]. `v` may be a
React node. `full` spans the value across both columns (long refs). Fields
that are unknown ("—") render muted, never guessed.

```jsx
<KV rows={[
    { k: "Name", v: c.name || c.id, mono: true },
    { k: "Short ID", v: <CopyableId value={c.fullId} short={c.shortId} onCopy={onCopy} what="container ID" />, mono: true },
    {
      k: "Full ID",
      v: <CopyableId value={c.fullId} short={c.fullId.slice(0, 24) + "…"} onCopy={onCopy} what="full container ID" />,
      mono: true
    }
  ]} />
```

Props: `rows`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

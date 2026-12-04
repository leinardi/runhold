Overflow (⋯) menu — the canonical home for rare/destructive actions (workloads.md § Quick Actions).

md § Quick Actions). A real dropdown so ⋯ is never one hidden
action; destructive items open the preflight, never run inline.

```jsx
<OverflowMenu label={"More actions for " + m.name} btnClass="btn secondary icon" items={[
    { icon: "copy", label: "Copy job ID", onClick: () => onCopy && onCopy(m.id, "job ID") },
    { divider: true },
    { icon: "trash-2", label: "Delete job", danger: true, disabled: fileManaged,
      hint: fileManaged ? "Configured by file" : undefined, onClick: () => onDelete(m) },
  ]} />
```

Props: `items`, `label`, `size=15`, `btnClass="iconact"`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

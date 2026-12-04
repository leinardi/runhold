Node as a card: agent health, role, a disk-usage gauge with the reclaimable amount, and service/container counts.

The grid reflows from a 3-up wall on
desktop to a single column on phones (viewports.md).

```jsx
<NodeCard key={n.id} n={n} onOpenNode={onOpenNode} onInspect={onInspect} />
```

Props: `n`, `onOpenNode`, `onInspect`.

Source: `components/src/MiscViews.jsx` (first written in the console's `MiscViews.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

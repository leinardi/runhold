The Dashboard's orientation tiles; each tile is a button into the list it counts.

```jsx
<InventoryStrip items={[{ label: "Nodes", value: 4, icon: "server", hint: "View all nodes", onClick: () => onNav("nodes") }, …]} />
```

- Counts are healthy / total where a bare count would hide trouble ("21 / 24").

Source: `components/src/Dashboard.jsx`. Styles: `components/styles/dashboard.css`.

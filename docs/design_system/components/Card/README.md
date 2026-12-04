The surface panel — surface-2, hairline border, radius-lg — with an optional header row.

```jsx
<Card title="Recent runs" icon="history" padded={false}><Table … /></Card>
<Card title="Workloads on this node" icon="boxes" padded={false} meta={<>{n} workloads · {c} containers</>}>…</Card>
<Card title="Recent node events" icon="history" compact clip={false}>…timeline…</Card>
```

- `padded` (default) wraps children in the 16 px body; turn it off for a table, row list or empty state that brings its own spacing.
- `clip` (default) clips to the radius; turn it off when a popup must escape.
- `meta` is a muted caption at the header's right; `actions` holds controls. The title is a span unless `headingLevel` asks for a heading.
- Prop names match the BitGauge system's Card. `CardNote` is the muted info line under a settings table. Detail pages use `Section`.

Source: `components/src/Card.jsx`. Styles: `components/styles/surfaces.css`.

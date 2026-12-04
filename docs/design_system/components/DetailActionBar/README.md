Canonical action bar.

Common safe actions stay visible; destructive/rare
actions live in the ⋯ menu and open the preflight (actions-and-edge-cases.md).
Sticky so it stays reachable while the operator scrolls a long detail page.

```jsx
<DetailActionBar label={"Actions for " + (c.name || c.id)}>
```

Props: `label`, `children`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

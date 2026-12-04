Facet chip with a value menu; shows the facet name while unset and the chosen value once set.

```jsx
<FilterChip label="Role" allLabel="All roles" value={role} onChange={setRole}
  options={facetOptions(data.nodes.filter((n) => byAgent(n) && byQuery(n)), (n) => n.role)} />
```

Props: `label`, `value="all"`, `options`, `onChange`, `allLabel`.

Shown in the FilterBar preview.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

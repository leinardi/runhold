Shared filter-bar search input — one look for filtering every list view (Workloads / Containers / Resources / Nodes).

Mirrors the Activity search.

```jsx
<SearchInput value={q} onChange={setQ} placeholder="Filter by node, address, role…" />
```

Props: `value`, `onChange`, `placeholder`, `width=240`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

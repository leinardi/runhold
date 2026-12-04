Sortable column header (review 4.2) — aria-sort on the th, whole content is the toggle button.

2) — aria-sort on the th, whole content is
the toggle button. Cycle: unsorted → asc → desc → unsorted.

```jsx
<SortTh label="Name" k="name" sort={sort} onSort={onSort} />
```

Props: `label`, `k`, `sort`, `onSort`, `num`, `width`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

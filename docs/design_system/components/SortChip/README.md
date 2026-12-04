Sort chip — presentation ORDER, not narrowing.

There is no "unsorted" state,
so it never takes the .on treatment that marks an active filter, and it
renders in the bar's tail rather than in the facet run.

```jsx
<SortChip label="Sort nodes" value={sort} onChange={setSort} options={sortOptions(N_SORT)} />
```

Props: `label="Sort"`, `value`, `options`, `onChange`.

Shown in the FilterBar preview.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

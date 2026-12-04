The one filter-bar shape for every list view: search, quick filter, facet chips, then sort and a shown/total count.

```jsx
<FilterBar label="Filter nodes" shown={shown.length} total={data.nodes.length} dirty={dirty} onClear={clearAll}
  sort={<SortChip label="Sort nodes" value={sort} onChange={setSort} options={sortOptions(N_SORT)} />}>
```

Props: `label`, `children`, `dirty`, `onClear`, `shown`, `total`, `unit`, `sort`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

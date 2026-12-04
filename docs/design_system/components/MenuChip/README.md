Filter chip with a value menu — the canonical filter-bar control for single-select facets (activity log and other audit surfaces).

The chip shows
the facet name while unset and the chosen value once set, and turns selected
so an active filter is never invisible. Same popover vocabulary as ⋯.

```jsx
<MenuChip chipClass={"chip filter" + (value !== "all" ? " on" : "")} chipLabel={sel.label}
  srLabel={label + ": " + sel.label} menuLabel={label} items={items} value={value} onChange={onChange} />
```

Props: `chipClass`, `chipLabel`, `srLabel`, `menuLabel`, `icon`, `items`, `value`, `onChange`.

Shown in the FilterBar preview.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

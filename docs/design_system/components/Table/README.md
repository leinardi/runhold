Data table — the only place `.tbl` markup is written: condensed caps heads, mono numeric columns, row links, card list on phones.

```jsx
<Table flip wrap rows={runs} columns={[
  { key: "t", label: "When", cellProps: () => ({ className: "mono subtle" }) },
  { key: "outcome", label: "Result", render: (r) => <RunOutcome outcome={r.outcome} /> },
  { key: "duration", label: "Duration", num: true },
]} rowProps={(r) => ({ className: "rowlink", onClick: () => open(r) })} />

// Sortable headers, a row-header column and a pinned actions column (Resources)
<Table flip rows={rows} onSort={(c) => sortBy(c.key)} columns={[
  { key: "name", label: "Name", sort: sortOf("name"), rowHeader: true, cellProps: () => ({ className: "rowhead" }) },
  { key: "usedBy", label: "Used by", num: true, sort: sortOf("usedBy") },
  { key: "actions", head: "Actions", headProps: { className: "col-actions", style: { width: 132 } }, cellProps: () => ({ className: "col-actions" }), render: actions },
]} />
```

- The consumer provides the data and the cell content; the table owns the markup, header and states.
- `label` also becomes each cell's `data-label`, which `flip` shows on phones; use `head` for a header that should not label cells.
- `wrap` puts the table in its horizontal-scroll `TableWrap` (`.tbl-wrap`), which pins the actions column.
- `after(row)` renders a row under a row (an expansion, an error disclosure).
- Prop names match the BitGauge system's Table. Don't write `<table className="tbl">` in a screen; add what's missing here.

Source: `components/src/Table.jsx`. Styles: `components/styles/tables.css`, `screens.css`, `responsive.css`.

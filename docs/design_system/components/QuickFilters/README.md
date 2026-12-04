---- Filter bar ---------------------------------------------------------- ONE bar shape for every list view, four control roles in a fixed order: 1.

```text
<SearchInput>    free text
2. <QuickFilters>   the ONE exclusive axis for the page — segmented and
counted, so "pick one of these" reads differently from
a facet menu
3. <FilterChip>     single-select facet with many values (Type, Project…)
4. .chip toggle     independent boolean narrowing ("Safe to remove")
then Clear filters + the "X of Y" tally, pinned right. A page uses only the
roles it needs, but never invents a fifth one.
```

```jsx
<QuickFilters label="Agent connectivity" value={agent} onChange={setAgent} options={agentOptions} />
```

Props: `label="Quick filter"`, `value`, `onChange`, `options`.

Shown in the FilterBar preview.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

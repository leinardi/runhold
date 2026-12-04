Fills a component's element prop from markup — what a Design canvas needs, since an `x-import` attribute cannot hold an element.

```html
<x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Card" title="Recent runs" icon="history">
  <x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Slot" name="actions">
    <x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Button" size="sm" icon="plus">New job</x-import>
  </x-import>
  …card body…
</x-import>
```

- `name` is the prop it fills: `actions` (Card, PageHead, MaintOpportunity), `meta` (Card), `body` (Empty), `right` (Section), `sort` (FilterBar), `title` (MaintOpportunity) — any prop that takes an element.
- Every component in the bundle accepts Slot children (the bundle wraps them once, after loading). A prop given directly wins over a slot of the same name; everything outside the slots stays `children`.
- Markup children that hold nothing — a false branch, an empty list — count as no children, so a component's optional parts stay out as they do in JSX.
- In JSX pass the element as the prop (`actions={<Button …/>}`); Slot renders nothing on its own. The console's own JSX is unaffected.

Source: `components/src/Slot.jsx` (same behaviour as the BitGauge system's Slot).

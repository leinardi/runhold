One action button.

`disabled` + `reason` renders the greyed button with a
tooltip that explains why (agent offline, already current, policy…) — shown
on hover AND keyboard focus, mirrored via aria-describedby (review 3.4).

```jsx
<ActionBtn icon="boxes" label={"Open " + c.workload} onClick={() => onOpenWorkload(c.workload)} />
```

Props: `icon`, `label`, `onClick`, `primary`, `danger`, `disabled`, `reason`, `tipSide`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Workload / owner type chip — one label form per type, everywhere it appears (list, detail header, owner column).

```jsx
<TypeChip lg>{typeLabel(w.type)}</TypeChip>
```

Props: `lg` (detail-header size), `children`.

Source: `components/src/common.jsx` (first written as inline `.typechip` spans in the console's `WorkloadDetail.jsx`, `ContainerDetail.jsx` and `Workloads.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

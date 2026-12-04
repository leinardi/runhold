Headline runtime state of a workload, task or container — always icon + text, never colour alone.

```jsx
<StatusBadge status={c.state} pulse={running} />
```

Props: `status`, `pulse`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

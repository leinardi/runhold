Outcome of a maintenance run or target: ok, warning, skipped, failed, would change.

```jsx
<RunOutcome outcome={r.result} label={r.result === "would" ? (wouldLabel || "Would change") : undefined} />
```

Props: `outcome`, `label`.

Source: `components/src/Maintenance.jsx` (first written in the console's `Maintenance.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

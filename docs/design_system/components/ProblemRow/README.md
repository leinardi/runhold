One actionable problem on the Dashboard; the whole row navigates to the affected resource.

```jsx
<ProblemRow icon="circle-x" sev="danger" title="payments" detail="1/2 replicas running" tag="replica deficit" onClick={open} />
```

- `sev` is `danger` or `warn`; the tag names the kind in words, never colour alone.

Source: `components/src/Dashboard.jsx`. Styles: `components/styles/dashboard.css`.

An available maintenance action on the Dashboard — an opportunity, not a problem.

```jsx
<MaintOpportunity icon="arrow-down-circle" tone="info" title={<>{w.id} · Digest refresh available</>}
  detail="Same reference, new digest — Runhold can apply this."
  actions={<Button variant="primary" size="sm" icon="refresh-cw" onClick={refresh}>Refresh digest</Button>} />
```

Source: `components/src/Dashboard.jsx`. Styles: `components/styles/dashboard.css`.

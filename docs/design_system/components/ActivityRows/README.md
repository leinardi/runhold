The audit/event rows shared by the Dashboard stream and the Activity log.

```jsx
<ActivityRows rows={data.activity.slice(0, 5)} compact onNav={onNav} />
<ActivityRows rows={rows} resolveTarget={resolveTarget} onOpenTarget={openTarget} />
```

- `compact` (Dashboard) drops the jump column. On the log, `resolveTarget` returns `{ label }` for a target with a detail route, or null — the row then has no jump arrow.

Source: `components/src/MiscViews.jsx`. Styles: `components/styles/dashboard.css`.

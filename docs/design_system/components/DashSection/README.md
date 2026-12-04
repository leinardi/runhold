A titled Dashboard region — Problems, Available maintenance, Recent activity.

```jsx
<DashSection icon="triangle-alert" title="Problems" count={problems.length}>…</DashSection>
<DashSection icon="history" title="Recent activity" onMore={() => onNav("activity")}>…</DashSection>
```

- `count` shows even at 0 (the zero is information). `onMore` adds the "View all" link.

Source: `components/src/Dashboard.jsx`. Styles: `components/styles/dashboard.css`.

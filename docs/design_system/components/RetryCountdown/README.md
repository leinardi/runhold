Reconnect countdown — honest about backoff (review §7.6): "retry in 4s · attempt 3", mono/tabular.

6): "retry in 4s ·
attempt 3", mono/tabular. Backoff doubles per attempt, capped at 16s.

```jsx
<RetryCountdown />
```

Props: `initial=4`, `attempt=3`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

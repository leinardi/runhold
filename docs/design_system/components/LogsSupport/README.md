Logging driver / API-read support.

Renders a clear unsupported-driver state
rather than implying logs simply don't exist (containers.md state handling).

```jsx
<LogsSupport driver={c.logDriver} available={c.logsAvailable !== false} onOpenLogs={() => onLogs(drawerTarget)} blocked={blocked} />
```

Props: `driver`, `available`, `onOpenLogs`, `blocked`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Node-agent connectivity pill: online, degraded or offline (offline is a hollow amber dot, not red).

```jsx
<AgentPill status={node.agent} pulse={node.agent === "online"} />
```

Props: `status`, `pulse`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Containers view — instance-scoped escape hatch behind Workloads.

Card grid:
the desktop table here ran to eight columns and h-scrolled on anything below a
laptop. As cards each instance keeps its id, owning workload, node, status and
image without truncation, and the grid reflows to one column on phones.

```jsx
<ContainerCard key={c.id} c={c} wl={wlOf(c.workload)} stale={offlineNodes.has(c.node)}
  onOpenContainer={onOpenContainer} onLogs={onLogs} onTerminal={onTerminal} onRestart={onRestart} />
```

Props: `c`, `wl`, `stale`, `onOpenContainer`, `onLogs`, `onTerminal`, `onRestart`.

Source: `components/src/NodeDetail.jsx` (first written in the console's `NodeDetail.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

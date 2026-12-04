The primary workload unit: status and condition badges, image, update outcome, release, placement and quick actions, in a card that reflows in a grid.

```jsx
<WorkloadCard key={w.id} w={w} onOpenWorkload={onOpenWorkload}
  onLogs={onLogs} onTerminal={onTerminal} onInspect={onInspect} onRestart={onRestart} onRefresh={onRefresh}
  onMore={onMore} onForceRefresh={onForceRefresh} onStop={onStop} onCopy={onCopy} />
```

Props: `w`, `onOpenWorkload`, `...handlers`.

Source: `components/src/Workloads.jsx` (first written in the console's `Workloads.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

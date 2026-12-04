Workload instances — ≤6 columns; a row opens Container Detail, or task inspect for a Swarm task that never got a container (`task` tag). Build rows with `instancesOf(w, data)`.

```jsx
<InstancesTable instances={instancesOf(w, data)} onOpen={(t) => t.containerId ? openContainer(t.containerId) : openTask(w, t)} />
```

Props: `instances`, `onOpen`.

Source: `components/src/WorkloadParts.jsx` (first written in the console's `WorkloadDetail.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Maintenance job row — schedule (cron + words), enabled pill, offline-target marker, last outcome, next run, and the canonical quick actions (Run now with inline progress, Dry run). The row opens the job.

```jsx
<MaintRow m={job} data={data} runState={runStates[job.id] || "idle"} onOpen={openJob} onRun={runJob} onDryRun={dryRun} />
```

Props: `m`, `data` (needs `nodes`), `runState`, `onOpen`, `onRun`, `onDryRun`.

Source: `components/src/Maintenance.jsx` (first written in the console's `Maintenance.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

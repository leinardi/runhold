One job-category group on the Maintenance page — header with count, then a `<MaintRow>` per job, or an empty state that invites creating one. Groups come from `MAINT_GROUPS`.

```jsx
{MAINT_GROUPS.map((g) => <MaintGroup key={g.cat} group={g} jobs={jobsOf(g.cat)} data={data} runStates={runStates} … />)}
```

Props: `group`, `jobs`, `data`, `runStates`, `onOpenJob`, `onRunJob`, `onDryRun`, `onNewJob`.

Source: `components/src/Maintenance.jsx` (first written in the console's `Maintenance.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

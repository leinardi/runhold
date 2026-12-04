New / edit maintenance job — type cards, name, scope, schedule (cadence + time, cron preview) and the prune policy with inline `.fmsg` validation. Runtime-only framing throughout.

```jsx
<JobEditor mode="new" category={preset} onClose={close} onCreate={createJob} />
```

Props: `mode` ("new" | "edit"), `category`, `job`, `onClose`, `onCreate`, `onSave`.

Source: `components/src/MaintenanceOverlays.jsx` (first written in the console's `MaintenanceOverlays.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

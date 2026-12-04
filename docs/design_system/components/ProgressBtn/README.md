Inline action progress (states.md): [Run now] → [Running…] → [Done ✓].

md): [Run now] → [Running…] → [Done ✓].
Routine job/action progress is NEVER a modal; the button itself carries the
state. The caller owns the state machine ("idle" | "running" | "done") and
resets to idle after ~3s. Supports the disabled-with-reason tooltip like
<ActionBtn>. Added by the Maintenance pass — the only DetailParts extension.

```jsx
<ProgressBtn icon="play" label="Run now" runningLabel="Running…" doneLabel="Done"
  sm state={runState} onClick={() => onRun(m)}
  disabled={allOffline} reason="All targeted agents are offline — nothing to run against" />
```

Props: `icon`, `label`, `runningLabel="Running…"`, `doneLabel="Done"`, `state="idle"`, `onClick`, `primary=true`, `sm`, `disabled`, `reason`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Image & update panel on Workload Detail — declared / running / remote digests, the update outcome with its reason, release awareness, and Refresh digest when it applies. Wrap it in `<Section icon="layers" title="Image & update">`.

```jsx
<ImagePanel w={w} onRefresh={onRefresh} blocked={blocked} inFlight={inFlight} />
```

Props: `w`, `onRefresh`, `blocked`, `inFlight`.

Source: `components/src/WorkloadParts.jsx` (first written in the console's `WorkloadDetail.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

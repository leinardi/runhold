Per-image update re-check.

A check is monitor-only — it reads the registry and
mutates nothing — so it needs no confirmation; progress is INLINE on the
button (states.md: idle → checking… → done ✓), never a modal. A failed check
returns to idle so it can be retried, and reports why via toast.

```jsx
<CheckBtn state={checks[im.ref]} onClick={() => runCheck(im)}
  title={im.update === "pinned" ? "Re-check for updates — policy skips this tag; a check still reports what it resolves to" : "Re-check for updates"} />
```

Props: `state`, `onClick`, `title`.

Source: `components/src/Resources.jsx` (first written in the console's `Resources.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

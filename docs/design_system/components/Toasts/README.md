Toast stack — a polite live region of confirmations with optional actions.

```jsx
<Toasts toasts={toasts} onDismiss={(id) => setToasts((ts) => ts.filter((x) => x.id !== id))} />
```

Props: `toasts`, `onDismiss`.

Source: `components/src/Overlays.jsx` (first written in the console's `Overlays.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

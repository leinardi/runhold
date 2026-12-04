Segmented control for a small set of exclusive options, each with an optional icon.

```jsx
<Seg ariaLabel="Theme" value={theme} onChange={onTheme}
  options={[["system", "System", "monitor"], ["light", "Light", "sun"], ["dark", "Dark", "moon"]]} />
```

Props: `options`, `value`, `onChange`, `ariaLabel`.

Shown in the SetRow preview.

Source: `components/src/Settings.jsx` (first written in the console's `Settings.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

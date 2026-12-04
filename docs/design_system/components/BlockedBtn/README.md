A disabled button that explains why, with the reason in a tooltip on hover and keyboard focus.

```jsx
<BlockedBtn className={cls} icon={icon} label={label} reason={reason} tipEnd={tipSide === "end"} />
```

Props: `className="btn secondary"`, `icon`, `iconSize=15`, `label`, `ariaLabel`, `reason`, `tipEnd`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

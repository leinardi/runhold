Relative timestamp — "4m ago" displayed, absolute on hover + a machine datetime (review 4.5).

5). One component so the rel↔abs convention can't drift.

```jsx
<RelTime className="act-t" rel={a.rel} abs={a.t + " UTC"} dateTime={a.t.replace(" ", "T") + "Z"} />
```

Props: `rel`, `abs`, `dateTime`, `className`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Three states, not two.

`safe` and `in-use` are decided answers; `unknown` means the consumer
inventory needed to decide was stale, incomplete, or from an offline or degraded agent. It must
never be rendered as either of the other two — showing it as "safe" is precisely the falsely-safe
answer the consumer model exists to prevent. Pass `state` as "safe" | "in-use" | "unknown".

```jsx
<SafeCell state={n.safety} />
```

Props: `state`.

Source: `components/src/Resources.jsx` (first written in the console's `Resources.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

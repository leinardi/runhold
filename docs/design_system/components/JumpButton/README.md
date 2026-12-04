The small arrow at the end of a row that jumps to its audit entries or affected resource.

```jsx
<JumpButton label={"View audit entries for this run of " + job} title="View audit entries in Activity" onClick={() => onNav("activity")} />
```

- `label` is the accessible name and, unless `title` is given, the tooltip. Omit the button (render an empty cell) when the row has no destination — no dead affordances.

Source: `components/src/Button.jsx`. Styles: `components/styles/screens.css` (`.act-jump`).

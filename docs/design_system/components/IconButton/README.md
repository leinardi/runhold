Square, borderless control for the top bar and panel headers (refresh, theme, full screen, close).

```jsx
<IconButton icon="x" label="Close panel" onClick={onClose} />
<IconButton icon="refresh-cw" size={15} iconClassName={busy ? "spin" : ""} label="Refresh backend data" onClick={refresh} />
```

- Always pass `label` (the accessible name); `title` adds a tooltip. In content, use `Button` with `iconOnly` instead.

Source: `components/src/IconButton.jsx`. Styles: `components/styles/polish.css` (`.icon-btn`).

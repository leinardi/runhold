Inline text link that performs an action — "View all", "View audit entries".

```jsx
<LinkButton onClick={() => onNav("activity")}>View all</LinkButton>
<LinkButton icon="arrow-up-right" onClick={openAudit}>View audit entries</LinkButton>
```

- The trailing glyph says where it goes: `chevron-right` stays in the console, `arrow-up-right` jumps to another view.

Source: `components/src/Button.jsx`. Styles: `components/styles/dashboard.css` (`.dash-link`).

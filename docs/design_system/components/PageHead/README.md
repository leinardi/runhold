The title block at the top of every list screen: h1, a one-line subtitle, optional actions.

```jsx
<PageHead title="Activity" sub="The audit/event log — who did what, when, and the result." actions={<Button icon="download">Export</Button>} />
```

- One per screen. The subtitle says what the screen is for in the operator's words; actions are at most one or two `Button`s.

Source: `components/src/PageHead.jsx`. Styles: `components/styles/shell.css` (`.page-head`).

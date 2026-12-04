Verb-first action button — the one definition of `.btn` markup; one primary per view.

```jsx
<Button variant="primary" size="sm" icon="refresh-cw" onClick={refresh}>Refresh digest</Button>
<Button icon="file-json" onClick={inspect}>Inspect</Button>
<Button variant="ghost" size="sm" iconAfter="chevron-right">Preview &amp; run prune</Button>
<Button variant="back" onClick={onBack}>Workloads</Button>
<Button variant="primary" disabled disabledReason="Pick a schedule first">Create job</Button>
```

- Variants: `primary`, `secondary` (default), `ghost`, `danger` (outline), `danger-solid` (destructive confirm), `back` (the small ghost link above a detail page, leading chevron).
- Sizes: `sm` 28, `md` 34 (default), `lg` 38. Glyphs default to 14 / 15 / 16 px; `iconSize` overrides where a row needs it.
- `disabledReason` keeps the button focusable and explains why — never disable silently. For action-bar buttons use `ActionBtn`; for inline progress `ProgressBtn`.
- Prop names match the BitGauge system's Button. Don't restyle with `style`; placement margins only.

Source: `components/src/Button.jsx`. Styles: `components/styles/buttons.css`.

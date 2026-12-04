Pagination footer — table variant (review 4.1): range label + prev/next.

1): range label + prev/next.
For stream-style lists use the .pager.stream / load-older pattern instead
(see Activity in MiscViews.jsx).

```jsx
<Pager page={histPage} pageSize={HIST_PAGE} total={m.history.length} onPage={setHistPage} />
```

Props: `page`, `pageSize`, `total`, `onPage`, `loading`.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Sibling instances — other containers/tasks of the same parent workload.

```jsx
<SiblingList siblings={siblings} currentId={c.id} onOpen={onOpenContainer}
  onOpenTask={(s) => onOpenTask && onOpenTask(parent, s)} />
```

Props: `siblings`, `currentId`, `onOpen`, `onOpenTask`.

Source: `components/src/DetailParts.jsx` (first written in the console's `DetailParts.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

The horizontal-scroll container a wide table sits in (`.tbl-wrap`); the console pins the actions column inside it.

```jsx
<TableWrap><InstancesTable instances={instances} onOpen={open} /></TableWrap>
```

- `Table` takes `wrap` for its own tables; use `TableWrap` around a table component that doesn't.

Source: `components/src/Table.jsx`.

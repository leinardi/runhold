The node a resource runs on; a button that opens the node when `onClick` is given.

```jsx
<NodeChip node={x.node} />
<NodeChip node={c.node} onClick={() => onOpenNode(c.node)} />
<NodeChips nodes={w.nodes} offline={["helios"]} onOpen={onOpenNode} />
```

- `NodeChips` lays out a row of clickable chips; `offline` adds the agent-offline glyph so a stale node is never only a colour.

Source: `components/src/NodeChip.jsx`. Styles: `components/styles/detail.css`.

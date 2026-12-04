An agent is offline — the warn strip under the top bar (`role="alert"`), with a *View node* button. Amber, not red: a lost heartbeat means attention, not failure.

```jsx
<AgentOfflineBanner node={offlineNode} onView={() => openNode(offlineNode.id)} />
```

Props: `node` ({ id, lastSeen }), `onView`.

Source: `components/src/Banners.jsx` (first written in the console's `App.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

Marks a resource a prune would reclaim (Resources › Volumes).

```jsx
{v.reclaim ? <ReclaimBadge /> : <span className="subtle">—</span>}
```

- An observation, not an update state: it is not `UpdateBadge`, though it shares its chip shape.

Source: `components/src/Resources.jsx`. Styles: `components/styles/badges.css`.

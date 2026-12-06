Image/update policy outcome, never a bare "update available"; its tooltip states what Runhold will or won't do.

```jsx
<UpdateBadge update={wl.update} from={wl.major && wl.major[0]} to={wl.major && wl.major[1]} stale={stale} />
```

Props: `update`, `from`, `to`, `stale`, `compact`.

`compact` holds the badge to one line in a dense table, as on the Images tab: the major version
range moves to the tooltip, since the Release pill beside it names the newer version, and
Registry auth failed reads Auth failed, since the Failure column beside it names the failure.

Source: `components/src/common.jsx` (first written in the console's `common.jsx`; the console now runs on the Runhold prototype canvas). Styles: `components/bundle.css`.

A centred overlay on a scrim that is modal while open: the page behind is inert, focus moves inside and Tab wraps, and focus returns on close.

```jsx
{open && (
  <Modal onOutside={close}>
    <div className="palette" role="dialog" aria-label="Command palette">…</div>
  </Modal>
)}
```

- For custom overlays such as the command palette. Confirmations use `ConfirmModal`, never a hand-built modal.
- The consumer gives the content its role and label. Prop names match the BitGauge system's Modal; unlike BitGauge's, it carries the scrim.

Source: `components/src/Modal.jsx`. Styles: `components/styles/dialog.css`.

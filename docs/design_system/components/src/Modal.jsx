/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

/* Runhold Design System — Modal.jsx
   A centred overlay on a scrim (`.modal-wrap` + `.scrim`, dialog.css) that makes
   its content modal while `active`: the rest of the page is inert, focus moves
   inside and Tab wraps; on close focus returns to the invoking control.
   Prop names match the BitGauge system's Modal (`as`, `active`, `onOutside`);
   unlike BitGauge's it carries the scrim, because every Runhold overlay has one. */

const _MODAL_FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]):not([type="hidden"]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';
const _MODAL_SKIP = /^(SCRIPT|STYLE|LINK|META|TEMPLATE|NOSCRIPT)$/;

function useModal(ref, active = true) {
  React.useEffect(() => {
    const el = ref.current;
    if (!active || !el) return undefined;
    const prev = document.activeElement, hidden = [];
    for (let n = el; n.parentElement && n !== document.body; n = n.parentElement) {
      for (const s of n.parentElement.children) {
        if (s === n || _MODAL_SKIP.test(s.tagName) || s.inert || s.hasAttribute("data-modal-exempt")) continue;
        s.inert = true; hidden.push(s);
      }
    }
    const tabbables = () => [...el.querySelectorAll(_MODAL_FOCUSABLE)].filter((x) => x.getClientRects().length);
    if (!el.contains(document.activeElement)) { const t = tabbables(); if (t[0]) t[0].focus({ preventScroll: true }); }
    const key = (e) => {
      if (e.key !== "Tab" || e.defaultPrevented) return;
      const t = tabbables(); if (!t.length) return;
      const a = document.activeElement;
      if (e.shiftKey && a === t[0]) { e.preventDefault(); t[t.length - 1].focus(); }
      else if (!e.shiftKey && a === t[t.length - 1]) { e.preventDefault(); t[0].focus(); }
    };
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("keydown", key, true);
      hidden.forEach((s) => { s.inert = false; });
      if (prev && prev.isConnected && prev.focus) prev.focus({ preventScroll: true });
    };
  }, [active]);
}

/* Modal — <Modal onOutside={onClose}><div className="palette" role="dialog" aria-label="…">…</div></Modal> */
function Modal({ as = "div", active = true, onOutside, children, className, ...rest }) {
  const ref = React.useRef(null);
  useModal(ref, active);
  return React.createElement(as, Object.assign({ ref, className: "modal-wrap" + (className ? " " + className : "") }, rest),
      <div className="scrim" onClick={onOutside} />, children);
}

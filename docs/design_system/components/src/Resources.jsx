/* Runhold Design System — Resources.jsx
   First written in the console's Resources.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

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

/* Resources — non-primary Docker objects (resources.md): networks, volumes,
   configs, secrets, images. Observation and actions stay together. Removal of
   networks/volumes/configs/secrets routes through the dangerous-action
   preflight (handled by App's onMore/confirm).

   These stay tables on desktop/tablet: they are genuine reference data — rows of
   parallel boolean/metadata columns you scan and compare, where alignment reads
   better than cards. Below the mobile breakpoint each `.tbl.flip` row reflows
   into a stacked card (label : value pairs from data-label) so nothing
   h-scrolls (viewports.md). */
const { useState: _useStateRes, useEffect: _useEffectRes } = React;

/* Three states, not two. `safe` and `in-use` are decided answers; `unknown` means the consumer
   inventory needed to decide was stale, incomplete, or from an offline or degraded agent. It must
   never be rendered as either of the other two — showing it as "safe" is precisely the falsely-safe
   answer the consumer model exists to prevent. Pass `state` as "safe" | "in-use" | "unknown". */
function SafeCell({ state }) {
  if (state === "safe") {
    return <span className="safe yes"><Icon name="check" size={13} />Safe to remove</span>;
  }
  if (state === "in-use") {
    return <span className="safe no"><Icon name="lock" size={13} />In use</span>;
  }
  if (state === "protected") {
    return <span className="safe no"><Icon name="shield" size={13} />Protected</span>;
  }
  return <span className="safe unknown"><Icon name="circle-help" size={13} />Unknown</span>;
}

/* ReclaimBadge — marks a resource a prune would reclaim (volumes tab). */
function ReclaimBadge({ label = "candidate" }) {
  return <span className="ubadge u-avail"><Icon name="trash-2" size={12} />{label}</span>;
}

function Bool({ v }) {
  return <span className="subtle">{v ? "Yes" : "No"}</span>;
}

/* Per-image update re-check. A check is monitor-only — it reads the registry and
   mutates nothing — so it needs no confirmation; progress is INLINE on the
   button (states.md: idle → checking… → done ✓), never a modal. A failed check
   returns to idle so it can be retried, and reports why via toast. */
function CheckBtn({ state, onClick, title }) {
  if (state === "running") {
    return <button className="iconact is-running" disabled aria-live="polite" title="Checking registry…" aria-label="Checking registry"><Icon
        name="loader" size={15} className="m-spin" /></button>;
  }
  if (state === "done") {
    return <button className="iconact is-done" disabled title="Check complete" aria-label="Check complete"><Icon name="check" size={15} /></button>;
  }
  return <button className="iconact" onClick={onClick} title={title} aria-label="Re-check for updates"><Icon name="refresh-cw" size={15} /></button>;
}

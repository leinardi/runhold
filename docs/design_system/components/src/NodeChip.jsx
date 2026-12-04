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

/* Runhold Design System — NodeChip.jsx
   The node-name chip used wherever a resource names the node it runs on
   (`.nodechip`, `.nodechips`, detail.css). */

/* NodeChip — a node name; a button that opens the node when `onClick` is given.
   `offline` adds the agent-offline glyph. */
function NodeChip({ node, onClick, offline = false }) {
  if (!onClick) return <span className="nodechip">{node}</span>;
  return (
      <button className="nodechip clickable" onClick={onClick}>
        {node}{offline && <Icon name="wifi-off" size={11} style={{ color: "var(--warn-fg)", marginLeft: 4 }} />}
      </button>
  );
}

/* NodeChips — a wrapped row of clickable node chips.
   <NodeChips nodes={w.nodes} offline={["helios"]} onOpen={onOpenNode} /> */
function NodeChips({ nodes = [], offline = [], onOpen }) {
  return (
      <span className="nodechips">
        {nodes.map((n) => <NodeChip key={n} node={n} offline={offline.includes(n)} onClick={() => onOpen && onOpen(n)} />)}
      </span>
  );
}

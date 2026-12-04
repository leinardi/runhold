/* Runhold Design System — NodeDetail.jsx
   First written in the console's NodeDetail.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Node detail (agent status + prune preview) and the Swarm Task view */
const { useState: _useStateNode } = React;

function DisabledAction({ label, icon, reason }) {
  return <BlockedBtn className="btn secondary" icon={icon} label={label} reason={reason} />;
}

/* Containers view — instance-scoped escape hatch behind Workloads. Card grid:
   the desktop table here ran to eight columns and h-scrolled on anything below a
   laptop. As cards each instance keeps its id, owning workload, node, status and
   image without truncation, and the grid reflows to one column on phones. */
function ContainerCard({ c, wl, stale, onOpenContainer, onLogs, onTerminal, onRestart }) {
  const target = {
    id: c.name || c.id, image: c.image, type: "Standalone", replicas: [1, 1], nodes: [c.node],
    logsAvailable: wl ? wl.logsAvailable !== false : true, logDriver: wl ? wl.logDriver : "json-file"
  };
  const Act = ({ icon, label, on }) => (
      stale
          ? <BlockedBtn className="cardact" icon={icon} iconSize={16} ariaLabel={label} reason="Agent offline — action unavailable" />
          : <button className="cardact" title={label} aria-label={label} onClick={(e) => {
            e.stopPropagation();
            on && on();
          }}><Icon name={icon} size={16} /></button>
  );
  return (
      <div className="ccard" tabIndex={0} role="button" aria-label={"Open container detail for " + (c.name || c.id)}
           onClick={() => onOpenContainer(c.id)}
           onKeyDown={(e) => {
             if (e.key === "Enter" || e.key === " ") {
               e.preventDefault();
               onOpenContainer(c.id);
             }
           }}>
        <div className="ccard-h">
          <div className="ccard-id">
            <div className="nm mono">{c.name || c.id}</div>
            <div className="sub">{c.workload} · Uptime <span className="mono">{c.since}</span></div>
          </div>
          <TypeChip>{wl ? typeLabel(wl.type) : c.owner}</TypeChip>
        </div>
        <div className="ccard-status">
          <StatusBadge status={c.state} />
          {stale && <ConditionBadge kind="agent-offline" />}
        </div>
        <div className="wcard-fields">
          <span className="fk">Image</span>
          <span className="fv mono img">{c.image}</span>
          <span className="fk">Update</span>
          <span className="fv">{wl ? <UpdateBadge update={wl.update} from={wl.major && wl.major[0]} to={wl.major && wl.major[1]} stale={stale} /> :
              <span className="faint">—</span>}</span>
          <span className="fk">Node</span>
          <span className="fv"><span className="nodechips"><span className="nodechip">{c.node}</span></span></span>
        </div>
        <div className="ccard-foot" onClick={(e) => e.stopPropagation()}>
          <div className="qa" role="toolbar" aria-label={"Actions for " + (c.name || c.id)}>
            <Act icon="scroll-text" label="Logs" on={() => onLogs && onLogs(target)} />
            <Act icon="terminal-square" label="Terminal" on={() => onTerminal && onTerminal(target)} />
            <Act icon="rotate-cw" label="Restart" on={() => onRestart && onRestart(c)} />
            <button className="cardact" title="Inspect" aria-label="Inspect" onClick={(e) => {
              e.stopPropagation();
              onOpenContainer(c.id);
            }}><Icon name="file-json" size={16} /></button>
          </div>
        </div>
      </div>
  );
}

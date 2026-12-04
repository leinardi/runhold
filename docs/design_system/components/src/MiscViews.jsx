/* Runhold Design System — MiscViews.jsx
   First written in the console's MiscViews.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Nodes and Activity views (Maintenance moved to Maintenance.jsx /
   MaintenanceDetail.jsx in the maintenance design pass) */

/* Node as a card: agent health, role, a disk-usage gauge with the reclaimable
   amount, and service/container counts. The grid reflows from a 3-up wall on
   desktop to a single column on phones (viewports.md). */
function NodeCard({ n, onOpenNode, onInspect }) {
  const offline = n.agent === "offline";
  // Disk gauge — used vs total when known; greyed/empty while the agent is offline.
  const usedPct = (!offline && n.disk.total && n.disk.used && n.disk.used !== "—")
      ? Math.min(100, Math.round((parseFloat(n.disk.used) / parseFloat(n.disk.total)) * 100)) : 0;
  const reclaimPct = (!offline && n.disk.total && n.disk.reclaimable && n.disk.reclaimable !== "—")
      ? Math.min(100 - usedPct, Math.round((parseFloat(n.disk.reclaimable) / parseFloat(n.disk.total)) * 100)) : 0;
  const pressure = !offline && nodePressure(n);
  return (
      <div className="ncard node-card" tabIndex={0} role="button" aria-label={"Open node " + n.id}
           onClick={() => onOpenNode(n.id)}
           onKeyDown={(e) => {
             if (e.key === "Enter" || e.key === " ") {
               e.preventDefault();
               onOpenNode(n.id);
             }
           }}>
        <div className="ncard-h">
          <span className="si"><Icon name="server" size={17} /></span>
          <div className="ncard-id">
            <div className="nm">{n.id}{n.leader && <span className="leadtag">leader</span>}</div>
            <div className="faint mono sub">{n.addr} · {n.role}</div>
          </div>
          <AgentPill status={n.agent} pulse />
        </div>

        <div className="ncard-disk">
          <div className="bar-row">
            <div className="lab">
              <span>Disk{pressure && <span className="pressure-tag" title={"Used disk at or above " + DISK_PRESSURE_PCT + "% — the disk-pressure threshold"}>pressure</span>}</span>
              <span className="mono" title={offline ? undefined : parseFloat(n.disk.used) + " / " + n.disk.total}>{offline ? "unknown" : usedPct + "% used"}</span>
            </div>
            <div className="gauge" aria-hidden="true">
              <i style={{ width: usedPct + "%", background: "var(--fg-subtle)" }} />
              <i style={{ width: reclaimPct + "%", background: pressure ? "var(--warn)" : "var(--fg-faint)" }} />
            </div>
            <div className="lab">
              <span className="faint">{offline ? "agent offline · stale" : "reclaimable"}</span>
              <span className="mono"
                    style={{ color: offline ? "var(--fg-faint)" : pressure ? "var(--warn-fg)" : "var(--fg)" }}>{n.disk.reclaimable}</span>
            </div>
          </div>
        </div>

        <div className="ncard-stats">
          <span className="nstat"><Icon name="boxes" size={14} className="faint" /><b className="mono">{n.services}</b> services</span>
          <span className="nstat"><Icon name="container" size={14} className="faint" /><b className="mono">{n.containers}</b> containers</span>
          {/* Capacity, not usage: both come off `docker info` with the rest of the
            node payload (NCPU / MemTotal), so they cost nothing extra, need no
            per-card metrics fan-out, and stay true while the agent is offline.
            A usage percentage would be a point-in-time sample an operator can
            neither act on nor see the trend of. */}
          <span className="nstat"><Icon name="cpu" size={14} className="faint" /><b className="mono">{n.cpus}</b> vCPU</span>
          <span className="nstat"><Icon name="memory-stick" size={14} className="faint" /><b className="mono">{n.memTotal}</b> RAM</span>
        </div>

        <div className="ncard-foot" onClick={(e) => e.stopPropagation()}>
          <div className="qa" role="toolbar" aria-label={"Actions for " + n.id}>
            {/* Inspect opens the runtime panel on Inspect, the same as the button of the
              same name on Node Detail — it previously just navigated to the
              node page, so one label did two different things. Prune stays a
              navigation: it needs the detail page's preflight. */}
            <button className="cardact" title="Inspect" aria-label={"Inspect " + n.id} onClick={(e) => {
              e.stopPropagation();
              onInspect(n);
            }}><Icon name="file-json" size={16} /></button>
            {offline
                ? <BlockedBtn className="cardact" icon="trash-2" iconSize={16} ariaLabel="Prune" reason="Agent offline — prune disabled" />
                : <button className="cardact" title="Prune" aria-label="Prune" onClick={(e) => {
                  e.stopPropagation();
                  onOpenNode(n.id);
                }}><Icon name="trash-2" size={16} /></button>}
          </div>
        </div>
      </div>
  );
}

/* Nodes are few, so ordering matters less here than consistency with the other
   grids — but an offline agent should still never sit below a healthy node.
   Disk pressure is the same used-share verdict NodeCard renders. */
/* The pressure tier reads the SAME verdict NodeCard's pressure tag renders, so
   a card's position always agrees with the badge it shows. Both are the
   fixture stand-in for the controller's `node_disk_pressure` projection
   (nodes.md § Disk section) — they must not drift into two thresholds. */
/* Pressure is the used share reaching 85%; reclaimable space is never evidence of it. */
const DISK_PRESSURE_PCT = 85;
const diskUsedPct = (n) => (n.disk && n.disk.total && n.disk.used && n.disk.used !== "—")
    ? (parseFloat(n.disk.used) / parseFloat(n.disk.total)) * 100 : null;
const nodePressure = (n) => { const p = diskUsedPct(n); return p != null && p >= DISK_PRESSURE_PCT; };

/* Activity action_type → glyph. */
const ACT_ICON = {
  image_digest_refresh: "refresh-cw", service_restart: "rotate-cw", node_prune: "trash-2",
  container_remove: "trash-2", terminal_session: "terminal-square", image_scan: "scan-search"
};

/* ActivityRows — the shared audit/event rows, used by the Dashboard stream and the full Activity log.
   Carries a column header so the stream reads like the Recent-runs table.
   The trailing arrow opens the row's subject: on the Dashboard it jumps to the
   full log; on the Activity log it opens the affected resource, and is omitted
   when the target has no detail route (review: no dead affordances). */
function ActivityRows({ rows, compact, onNav, onOpenTarget, resolveTarget }) {
  return (
      <div className="act-list">
        <div className="act-head" aria-hidden="true">
          <span>When</span>
          <span></span>
          <span>Actor</span>
          <span>Action</span>
          <span>Target</span>
          <span>Detail</span>
          {!compact && <span></span>}
        </div>
        {rows.map((a, i) => {
          const dest = !compact && resolveTarget ? resolveTarget(a) : null;
          return (
              <div key={i} className="act-row">
                <RelTime className="act-t" rel={a.rel} abs={a.t + " UTC"} dateTime={a.t.replace(" ", "T") + "Z"} />
                <span className={"act-ic " + auditResultKind(a.result)} role="img" aria-label={auditResultLabel(a.result)}>
            <Icon name={ACT_ICON[a.action] || "dot"} size={14} />
          </span>
                <span className="act-actor">{a.actor}</span>
                <span className="act-action mono">{a.action}</span>
                <span className="act-target">{a.target}</span>
                <span className="act-detail">{a.detail}</span>
                {!compact && (dest
                    ? <JumpButton label={dest.label} onClick={() => onOpenTarget && onOpenTarget(dest)} />
                    : <span />)}
              </div>
          );
        })}
      </div>
  );
}

/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

/* Nodes, Maintenance, Activity views */

/* Node as a card: agent health, role, a disk-usage gauge with the reclaimable
   amount, and service/container counts. The grid reflows from a 3-up wall on
   desktop to a single column on phones (viewports.md). */
function NodeCard({ n, onOpenNode }) {
  const offline = n.agent === "offline";
  // Disk gauge — used vs total when known; greyed/empty while the agent is offline.
  const usedPct = (!offline && n.disk.total && n.disk.used && n.disk.used !== "—")
      ? Math.min(100, Math.round((parseFloat(n.disk.used) / parseFloat(n.disk.total)) * 100)) : 0;
  const reclaimPct = (!offline && n.disk.total && n.disk.reclaimable && n.disk.reclaimable !== "—")
      ? Math.min(100 - usedPct, Math.round((parseFloat(n.disk.reclaimable) / parseFloat(n.disk.total)) * 100)) : 0;
  const pressure = !offline && n.disk && parseFloat(n.disk.reclaimable) > 5;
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
              <span>Disk{pressure && <span className="pressure-tag" title="Above the disk-pressure threshold">pressure</span>}</span>
              <span className="mono">{offline ? "unknown" : parseFloat(n.disk.used) + " / " + n.disk.total}</span>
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
          <span className="nstat"><Icon name="cpu" size={14} className="faint" /><b
              className="mono">{offline ? "—" : Math.round(n.cpu * 100) + "%"}</b> cpu</span>
        </div>

        <div className="ncard-foot" onClick={(e) => e.stopPropagation()}>
          <div className="qa" role="toolbar" aria-label={"Actions for " + n.id}>
            <button className="cardact" title="Inspect" aria-label="Inspect" onClick={(e) => {
              e.stopPropagation();
              onOpenNode(n.id);
            }}><Icon name="file-json" size={16} /></button>
            {offline
                ? <span className="has-tip"><button className="cardact" disabled aria-label="Prune"><Icon name="trash-2" size={16} /></button><span
                    className="tip">Agent offline — prune disabled</span></span>
                : <button className="cardact" title="Prune" aria-label="Prune" onClick={(e) => {
                  e.stopPropagation();
                  onOpenNode(n.id);
                }}><Icon name="trash-2" size={16} /></button>}
          </div>
        </div>
      </div>
  );
}

function Nodes({ data, onOpenNode }) {
  const [agent, setAgent] = React.useState("all");
  const [q, setQ] = React.useState("");
  const counts = {
    all: data.nodes.length,
    online: data.nodes.filter((n) => n.agent === "online").length,
    offline: data.nodes.filter((n) => n.agent !== "online").length
  };
  const ql = q.trim().toLowerCase();
  const shown = data.nodes.filter((n) => {
    const byChip = agent === "all" ? true : agent === "online" ? n.agent === "online" : n.agent !== "online";
    const byQuery = !ql || (n.id + " " + n.addr + " " + n.role + (n.leader ? " leader" : "")).toLowerCase().includes(ql);
    return byChip && byQuery;
  });
  const clearAll = () => {
    setAgent("all");
    setQ("");
  };
  return (
      <div>
        <div className="page-head">
          <div><h1>Nodes</h1>
            <div className="sub">Swarm node health &amp; agent connectivity · multi-node is first-class</div>
          </div>
        </div>
        <div className="filterbar" role="group" aria-label="Filter nodes">
          <SearchInput value={q} onChange={setQ} placeholder="Filter by node, address, role…" />
          {[["all", "All"], ["online", "Online"], ["offline", "Offline / degraded"]].map(([k, lbl]) => (
              <button key={k} className={"chip" + (agent === k ? " on" : "")} aria-pressed={agent === k} onClick={() => setAgent(k)}>
                {lbl}<span className="n">{counts[k]}</span>
              </button>
          ))}
          <span className="fb-count">{shown.length} of {data.nodes.length}</span>
        </div>
        {shown.length === 0 ? (
            <Empty icon="filter-x" title="No nodes match this filter." cta="Clear filters" onCta={clearAll} />
        ) : (
            <div className="cardgrid narrow" role="list" aria-label="Nodes">
              {shown.map((n) => <NodeCard key={n.id} n={n} onOpenNode={onOpenNode} />)}
            </div>
        )}
      </div>
  );
}

const RUN_OUTCOME = {
  ok: { icon: "circle-check", cls: "ok", label: "OK" },
  warn: { icon: "triangle-alert", cls: "warn", label: "Warning" },
  skip: { icon: "minus-circle", cls: "muted", label: "Skipped" },
  fail: { icon: "circle-x", cls: "danger", label: "Failed" }
};
const MAINT_GROUPS = [
  { cat: "digest-refresh", title: "Image digest refresh jobs", icon: "git-compare" },
  { cat: "scan", title: "Image scan / monitor-only jobs", icon: "scan-search" },
  { cat: "prune", title: "Prune jobs", icon: "trash-2" }
];

function MaintRow({ m, onRun }) {
  const o = RUN_OUTCOME[m.lastRun.outcome] || RUN_OUTCOME.ok;
  // Schedule state and last-run outcome are distinct (review 9.1): the pill shows
  // the schedule state; the last-run line carries the run's terminal result.
  return (
      <div className="maint-row">
        <div className="mic">
          <Icon name={m.category === "prune" ? "trash-2" : m.category === "scan" ? "scan-search" : "git-compare"} size={17} />
        </div>
        <div style={{ width: 230 }}>
          <div className="nm">{m.name}</div>
          <div className="sc">{m.schedule} · {m.scope}</div>
        </div>
        <Pill variant="ok">Enabled</Pill>
        <div className="res" style={{ flex: 1 }}>
          <span className={"run-outcome " + o.cls}><Icon name={o.icon} size={13} />{o.label}</span>
          <span className="faint"> · last run {m.lastRun.at} · </span>{m.lastRun.detail}
        </div>
        <div className="next">{m.next}</div>
        {/* Canonical maintenance-job action bar (actions-and-edge-cases.md): Run now / Dry run / History / View config */}
        <div className="qa" role="toolbar" aria-label={"Actions for " + m.name}>
          <button className="btn primary sm" onClick={() => onRun(m)}><Icon name="play" size={14} />Run now</button>
          <button className="iconact" title="Dry run" aria-label="Dry run"><Icon name="search" size={15} /></button>
          <button className="iconact" title="View history" aria-label="View history"><Icon name="history" size={15} /></button>
          <button className="iconact" title="View config" aria-label="View config"><Icon name="file-cog" size={15} /></button>
        </div>
      </div>
  );
}

function Maintenance({ data, onRun }) {
  const runs = data.maintenanceRuns || [];
  return (
      <div>
        <div className="page-head">
          <div><h1>Maintenance</h1>
            <div className="sub">Scheduled image digest refresh, image scans, and prune · safe, auditable jobs</div>
          </div>
          <div className="actions">
            <button className="btn secondary"><Icon name="plus" size={15} />New job</button>
          </div>
        </div>

        {MAINT_GROUPS.map((g) => {
          const jobs = data.maintenance.filter((m) => m.category === g.cat);
          if (jobs.length === 0) return null;
          return (
              <div key={g.cat} className="card" style={{ overflow: "hidden", marginBottom: "var(--space-4)" }}>
                <div className="card-h">
                  <span className="ico"><Icon name={g.icon} size={16} /></span>
                  <span className="t">{g.title}</span>
                </div>
                {jobs.map((m) => <MaintRow key={m.id} m={m} onRun={onRun} />)}
              </div>
          );
        })}

        {/* Recent runs — cross-job execution history (maintenance.md § Page Structure). */}
        <div className="card" style={{ overflow: "hidden" }}>
          <div className="card-h">
            <span className="ico"><Icon name="history" size={16} /></span>
            <span className="t">Recent runs</span>
          </div>
          <div className="tbl-wrap">
            <table className="tbl flip">
              <thead>
              <tr>
                <th>When</th>
                <th>Job</th>
                <th>Result</th>
                <th>Detail</th>
                <th className="num">Duration</th>
              </tr>
              </thead>
              <tbody>
              {runs.map((rn, i) => {
                const o = RUN_OUTCOME[rn.outcome] || RUN_OUTCOME.ok;
                return (
                    <tr key={i} style={{ cursor: "default" }}>
                      <td data-label="When" className="mono subtle" style={{ fontSize: "var(--text-caption)" }}>{rn.t}</td>
                      <td data-label="Job" style={{ fontWeight: "var(--weight-semibold)" }}>{rn.job}</td>
                      <td data-label="Result"><span className={"run-outcome " + o.cls}><Icon name={o.icon} size={13} />{o.label}</span></td>
                      <td data-label="Detail" className="subtle">{rn.detail}</td>
                      <td data-label="Duration" className="num mono">{rn.duration}</td>
                    </tr>
                );
              })}
              </tbody>
            </table>
          </div>
        </div>
      </div>
  );
}

/* Activity action_type → glyph. */
const ACT_ICON = {
  image_digest_refresh: "refresh-cw", service_restart: "rotate-cw", node_prune: "trash-2",
  container_remove: "trash-2", terminal_session: "terminal-square", image_scan: "scan-search"
};

/* Shared activity rows — used by the Dashboard stream and the full Activity log.
   Carries a column header so the stream reads like the Recent-runs table. */
function ActivityRows({ rows, compact, onNav }) {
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
        {rows.map((a, i) => (
            <div key={i} className="act-row">
              <span className="act-t mono">{a.t}</span>
              <span className={"act-ic " + (a.result === "ok" ? "ok" : a.result === "warn" ? "warn" : a.result === "skip" ? "muted" : "info")}>
            <Icon name={ACT_ICON[a.action] || "dot"} size={14} />
          </span>
              <span className="act-actor">{a.actor}</span>
              <span className="act-action mono">{a.action}</span>
              <span className="act-target">{a.target}</span>
              <span className="act-detail">{a.detail}</span>
              {!compact &&
                  <button className="act-jump" title="View in activity" onClick={() => onNav && onNav("activity")}><Icon name="arrow-up-right"
                                                                                                                         size={13} /></button>}
            </div>
        ))}
      </div>
  );
}

function Activity({ data }) {
  const [q, setQ] = React.useState("");
  const rows = data.activity.filter((a) =>
      !q || (a.actor + a.action + a.target + a.detail).toLowerCase().includes(q.toLowerCase()));
  return (
      <div>
        <div className="page-head">
          <div><h1>Activity</h1>
            <div className="sub">The audit/event log — who did what, when, and the result. DriftLock has privileged access to Docker, so every action
              lands here.
            </div>
          </div>
          <div className="actions">
            <button className="btn secondary"><Icon name="download" size={15} />Export</button>
          </div>
        </div>
        <div className="filterbar" role="group" aria-label="Filter activity">
          <div className="logs-search" style={{ maxWidth: 260 }}>
            <Icon name="search" size={14} />
            <input placeholder="Filter by actor, action, target…" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Filter activity" />
          </div>
          <button className="chip filter">All resources<Icon name="chevron-down" size={13} /></button>
          <button className="chip filter">All nodes<Icon name="chevron-down" size={13} /></button>
          <button className="chip filter">All action types<Icon name="chevron-down" size={13} /></button>
          <button className="chip filter">All results<Icon name="chevron-down" size={13} /></button>
          <button className="chip filter">All triggers<Icon name="chevron-down" size={13} /></button>
          <button className="chip filter">Last 24h<Icon name="chevron-down" size={13} /></button>
        </div>
        <div className="card" style={{ overflow: "hidden" }}>
          {rows.length === 0
              ? <Empty icon="history" title="No activity in this range." cta="Clear filter" onCta={() => setQ("")} />
              : <ActivityRows rows={rows} onNav={() => {
              }} />}
        </div>
      </div>
  );
}

Object.assign(window, { Nodes, Maintenance, Activity, ActivityRows });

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

function PrunePreview({ node, ranAt }) {
  if (node.agent === "offline" || !node.prune) {
    return (
        <div className="card-b">
          <div className="subtle" style={{ fontSize: "var(--text-sm)", display: "flex", gap: "var(--space-2)", alignItems: "center" }}>
            <Icon name="wifi-off" size={15} />
            {/* One span: as loose flex items, the gap would open between the name and its ’s. */}
            <span>Prune preview is unavailable while <span className="mono">{node.id}</span>’s agent is offline.</span>
          </div>
        </div>
    );
  }
  const p = node.prune;
  // docker system prune excludes volumes by default; the maintenance prune policy
  // is volumes=false too (review 8.3). Volumes are shown as an opt-in extra and
  // are NOT counted in the default reclaimable total.
  const cats = [
    ["Containers", p.containers, "box", false],
    ["Images", p.images, "layers", false],
    ["Build cache", p.buildcache, "database", false],
    ["Networks", p.networks, "network", false],
    ["Volumes", p.volumes, "hard-drive", true]
  ];
  const defaultTotal = cats
      .filter(([, , , optIn]) => !optIn)
      .reduce((a, [, v]) => a + (parseFloat(v[1]) || 0), 0);
  return (
      <div className="card-b">
        <div className="subtle" style={{ fontSize: "var(--text-sm)", marginBottom: "var(--space-3)", lineHeight: 1.5 }}>
          Dry-run of <span className="mono">docker system prune</span> on <span className="mono">{node.id}</span>, ran at <span
            className="mono">{ranAt}</span>.
          Running resources are never touched. Review before you run.
        </div>
        <div className="prune">
          {cats.map(([k, v, ic, optIn]) => (
              <div key={k} className={"pc" + (optIn ? " optin" : "")}
                   title={optIn ? "Excluded by default — volumes=false. Opt in explicitly to reclaim." : undefined}>
                <div className="k">{k}{optIn && <span className="pc-opt">opt-in</span>}</div>
                <div className="n">{v[0]}</div>
                <div className="b">{v[1]}</div>
              </div>
          ))}
        </div>
        <div className="prune-foot">
          <span className="total">Reclaimable: <b>{defaultTotal.toFixed(1)} GB</b></span>
          <span className="subtle" style={{ fontSize: "var(--text-caption)" }}>· volumes excluded by default · dry-run estimate</span>
        </div>
      </div>
  );
}

/* Prune preview is a dry run against the engine, not a disclosure: it is
   admin-only, needs a reachable agent, and is specced as an action that
   "requires a result page". So the card has run / not-run states rather than
   shown / hidden — it previously rendered pre-populated and expanded, which
   showed an engine result nobody had asked the engine for, and carried a
   Show/Hide that duplicated the action-bar button. */
function PruneNotRun({ node, onRun }) {
  return (
      <div className="card-b">
        <div className="subtle" style={{ fontSize: "var(--text-sm)", lineHeight: 1.5, marginBottom: "var(--space-3)" }}>
          No preview yet. Runhold asks <span className="mono">{node.id}</span>’s agent for a dry run of
          <span className="mono"> docker system prune</span> — nothing is deleted, and running resources are never touched.
        </div>
        <button className="btn secondary" onClick={onRun}><Icon name="search" size={15} />Run prune preview</button>
      </div>
  );
}

function NodeDetail({ node, data, onBack, onRunPrune, onViewContainers, onOpenAgentLogs, onOpenWorkload, onInspect }) {
  const [preview, setPreview] = _useStateNode(null);
  /* A dry run is a query, so its result carries the time it was taken — a
     reclaimable figure with no timestamp cannot be judged stale. */
  const runPreview = () => setPreview({ at: new Date().toLocaleTimeString() });
  const offline = node.agent === "offline";
  /* Recent node events: the audit events that target this node, newest first (nodes.md). */
  const nodeEvents = data.activity
      .filter((a) => a.targetType === "node" && a.target === node.id)
      .sort((a, b) => b.t.localeCompare(a.t))
      .slice(0, 10);
  // Disk pressure is the same condition the Dashboard Problems list flags (review 8.2):
  // surface it as a header badge, not only via the reclaimable tile colour.
  const pressure = !offline && nodePressure(node);
  /* Name A-Z: an inventory of one node, read in a predictable order rather
     than the dataset's. */
  const locals = data.workloads.filter((s) => s.nodes.includes(node.id))
      .sort((a, b) => a.id.localeCompare(b.id));

  return (
      <div>
        <button className="btn ghost sm" onClick={onBack} style={{ marginBottom: "var(--space-2-5)", paddingLeft: "var(--space-1-5)" }}>
          <Icon name="chevron-left" size={15} />Nodes
        </button>

        <div className="nd-head">
          <div style={{ flex: 1 }}>
            <h1 style={{
              display: "flex",
              alignItems: "center",
              gap: "var(--space-3)",
              margin: 0,
              fontSize: "var(--text-3xl)",
              fontWeight: "var(--weight-semibold)",
              flexWrap: "wrap"
            }}>
              {node.id}
              <AgentPill status={node.agent} pulse />
              {node.leader && <Pill variant="neutral">leader</Pill>}
              {pressure && (
                  <span className="badge agent"
                        title={parseFloat(node.disk.used) + " of " + node.disk.total + " used — above the disk-pressure threshold"}>
                <Icon name="hard-drive" size={12} />Disk pressure
              </span>
              )}
            </h1>
            <div className="meta">
              <span>{node.role === "manager" ? "Swarm manager" : "Swarm worker"}</span>
              <span className="faint">·</span>
              <span>Docker <span className="mono">{node.engine}</span></span>
              <span className="faint">·</span>
              <span>heartbeat <span className="mono">{node.lastSeen}</span></span>
            </div>
          </div>
        </div>

        {offline && (
            <div className="block" style={{ marginBottom: "var(--space-4)" }}>
              <div className="h"><Icon name="wifi-off" size={16} />This node’s agent is unreachable.</div>
              <div className="b">
                Last contact <b>{node.lastSeen}</b>. Read-only inventory is shown below and may be stale —
                logs, terminal, prune, restart, and remove are unavailable on this node.
              </div>
            </div>
        )}

        <div className="actions" style={{ display: "flex", gap: "var(--space-2-5)", marginBottom: "var(--space-4-5)", flexWrap: "wrap" }}>
          <button className="btn secondary" onClick={() => onInspect(node)}><Icon name="file-json" size={15} />Inspect</button>
          {offline ? (
              <React.Fragment>
                <DisabledAction label="Prune preview" icon="search" reason="Agent offline — cannot reach the Docker engine" />
                <DisabledAction label="Run prune" icon="trash-2" reason="Agent offline — actions are disabled on this node" />
              </React.Fragment>
          ) : (
              <React.Fragment>
                <button className="btn secondary" onClick={runPreview}>
                  <Icon name="search" size={15} />Prune preview
                </button>
                <button className="btn secondary" onClick={() => onRunPrune(node)}><Icon name="trash-2" size={15} />Run prune</button>
              </React.Fragment>
          )}
          <button className="btn secondary" onClick={() => onViewContainers(node)}><Icon name="box" size={15} />View containers</button>
          {offline
              ? <DisabledAction label="View agent logs" icon="scroll-text" reason="Agent offline — no live log stream" />
              : <button className="btn secondary" onClick={() => onOpenAgentLogs(node)}><Icon name="scroll-text" size={15} />View agent logs</button>}
        </div>

        <div className="nd-grid">
          <div className="sumcard">
            <div className="k">Agent</div>
            <div className="v"><AgentPill status={node.agent} pulse /></div>
            <div className="sub">last seen {node.lastSeen}</div>
          </div>
          <div className="sumcard">
            <div className="k">Docker engine</div>
            <div className="v mono" style={{ fontSize: "var(--text-base)" }}>{node.engine}</div>
            <div className="sub">{node.addr}</div>
          </div>
          <div className="sumcard">
            <div className="k">Swarm role</div>
            <div className="v">{node.role === "manager" ? "Manager" : "Worker"}{node.leader ? " · leader" : ""}</div>
            <div className="sub">availability active</div>
          </div>
          {/* One capacity tile rather than separate CPU and memory columns: they
            are one fact about the host, and they arrive together. */}
          <div className="sumcard">
            <div className="k">Capacity</div>
            <div className="v mono" style={{ fontSize: "var(--text-base)" }}>{node.cpus} vCPU</div>
            <div className="sub"><span className="mono">{node.memTotal}</span> RAM</div>
          </div>
          <div className="sumcard">
            <div className="k">Disk reclaimable</div>
            <div className="v mono"
                 style={{ fontSize: "var(--text-base)", color: offline ? "var(--fg-faint)" : "var(--warn-fg)" }}>{node.disk.reclaimable}</div>
            {/* Used / total too: every figure the node CARD shows must be
              reachable on the detail page, and the card's gauge shows both. */}
            <div className="sub">{offline ? "unknown · stale" : parseFloat(node.disk.used) + " of " + node.disk.total + " used"}</div>
          </div>
        </div>

        <div className="detail-grid" style={{ gridTemplateColumns: "minmax(0, 1fr) 320px" }}>
          <div style={{ display: "flex", flexDirection: "column", gap: "var(--space-4)" }}>
            <div className="card" style={{ overflow: "hidden" }}>
              <div className="card-h">
                <span className="ico"><Icon name="boxes" size={16} /></span>
                <span className="t">Workloads on this node</span>
                <span className="right subtle"
                      style={{ fontSize: "var(--text-caption)" }}>{locals.length} workloads · {node.containers} containers</span>
              </div>
              <table className="tbl flip">
                <thead>
                <tr>
                  <th>Workload</th>
                  <th>Image</th>
                  <th>State</th>
                  <th className="num">Replicas</th>
                </tr>
                </thead>
                <tbody>
                {locals.map((s) => (
                    <tr key={s.id} className="rowlink" tabIndex={0} role="button" aria-label={"Open workload " + s.id}
                        onClick={() => onOpenWorkload(s.id)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onOpenWorkload(s.id);
                          }
                        }}>
                      <td data-label="Workload" style={{ fontWeight: "var(--weight-semibold)" }}>{s.id}</td>
                      <td data-label="Image" className="img" style={{ overflowWrap: "anywhere" }}>{s.image}</td>
                      <td data-label="State">
                      <span style={{ display: "inline-flex", gap: "var(--space-2)", alignItems: "center" }}>
                        <StatusBadge status={s.status} />
                        {offline && <Stale since={node.lastSeen} />}
                      </span>
                      </td>
                      <td data-label="Replicas" className="num">{s.replicas[0]} / {s.replicas[1]}</td>
                    </tr>
                ))}
                </tbody>
              </table>
            </div>

            <div className="card" style={{ overflow: "hidden" }}>
              <div className="card-h">
                <span className="ico"><Icon name="search" size={16} /></span>
                <span className="t">Prune preview</span>
              </div>
              {offline
                  ? <PrunePreview node={node} />
                  : preview
                      ? <PrunePreview node={node} ranAt={preview.at} />
                      : <PruneNotRun node={node} onRun={runPreview} />}
            </div>
          </div>

          <div className="card">
            <div className="card-h"><span className="ico"><Icon name="history" size={16} /></span><span className="t">Recent node events</span></div>
            <div className="card-b" style={{ paddingTop: "var(--space-1-5)", paddingBottom: "var(--space-1-5)" }}>
              {offline ? (
                  <div className="subtle" style={{ fontSize: "var(--text-sm)", padding: "var(--space-1-5) 0", lineHeight: 1.5 }}>
                    No events since the agent went offline at <span className="mono">{node.lastSeen}</span>.
                  </div>
              ) : (
                  nodeEvents.length > 0 ? (
                      <div className="timeline">
                        {nodeEvents.map((a, i) => (
                            <div key={i} className={"tl-row " + auditResultKind(a.result)}>
                              <span className="tm">{actTime(a.t)}</span>
                              <span className="dot" role="img" title={auditResultLabel(a.result)} aria-label={auditResultLabel(a.result)} />
                              <span className="tx">{a.action}</span>
                            </div>
                        ))}
                      </div>
                  ) : (
                      <p className="subtle" style={{ margin: 0, fontSize: "var(--text-sm)", padding: "var(--space-2) 0", lineHeight: 1.5 }}>
                        No events recorded for this node.
                      </p>
                  )
              )}
            </div>
          </div>
        </div>
      </div>
  );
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
  const offline = stale ? "Agent offline — action unavailable" : null;
  const Act = ({ icon, label, on, reason }) => (
      reason
          ? <BlockedBtn className="cardact" icon={icon} iconSize={16} ariaLabel={label} reason={reason} />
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
          <span className="typechip">{wl ? typeLabel(wl.type) : c.owner}</span>
        </div>
        <div className="ccard-status">
          <StatusBadge status={cardStatus(c)} />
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
            <Act icon="scroll-text" label="Logs" on={() => onLogs && onLogs(target)} reason={offline} />
            <Act icon="terminal-square" label="Terminal" on={() => onTerminal && onTerminal(target)}
                 reason={offline || (c.state !== "running" ? "Container is not running" : null)} />
            <Act icon="rotate-cw" label="Restart" on={() => onRestart && onRestart(c)} reason={offline} />
            <Act icon="file-json" label="Inspect" on={() => onOpenContainer(c.id)} reason={offline} />
          </div>
        </div>
      </div>
  );
}

/* A container card shows the engine's state (containers.md): an exited
   container reads Complete when its own exit code is 0 and Failed otherwise —
   an unknown code included, since unknown is not success — dead reads Failed,
   and every other state is shown as the engine reports it. */
const cardStatus = (c) => {
  if (c.state === "exited") return c.exitCode === 0 ? "complete" : "failed";
  return c.state === "dead" ? "failed" : c.state;
};

/* Container attention tiers, agreeing with the card's badge: tier 0 is Failed;
   restarts and a stale reading are the "look at this" middle; tier 2 is still
   coming up. */
const C_TIER = (c) => {
  if (cardStatus(c) === "failed" || c.state === "rejected") return 0;
  if ((c.restartCount || 0) > 0 || c.health === "stale" || c.health === "unhealthy") return 1;
  if (c.state === "created" || c.state === "restarting") return 2;
  return 3;
};
const C_SORT = {
  attention: { label: "Attention first", tier: C_TIER },
  name: { label: "Name A\u2013Z" },
  workload: { label: "Workload", key: (c) => c.workload || "\uffff" },
  node: { label: "Node", key: (c) => c.node || "\uffff" },
  restarts: { label: "Restarts high\u2013low", key: (c) => c.restartCount || 0, dir: -1 },
  newest: { label: "Newest first", key: (c) => agoMinutes(c.since) }
};

function Containers({ data, onOpenContainer, onOpenWorkload, onLogs, onTerminal, onRestart }) {
  const [status, setStatus] = React.useState("all");
  const [q, setQ] = React.useState("");
  const [sort, setSort] = React.useState("attention");
  const offlineNodes = new Set(data.nodes.filter((n) => n.agent === "offline").map((n) => n.id));
  const wlOf = (id) => data.workloads.find((w) => w.id === id);
  const [node, setNode] = React.useState("all");
  const ql = q.trim().toLowerCase();
  const byQuery = (c) => !ql || (c.id + " " + c.workload + " " + c.image + " " + c.node + " " + c.owner).toLowerCase().includes(ql);
  const byStatus = (c) => status === "all" ? true : status === "running" ? c.state === "running" : c.state !== "running";
  const byNode = (c) => node === "all" || c.node === node;
  const forState = data.containers.filter((c) => byNode(c) && byQuery(c));
  const statusOptions = [
    { value: "all", label: "All", n: forState.length },
    { value: "running", label: "Running", n: forState.filter((c) => c.state === "running").length },
    { value: "failed", label: "Not running", n: forState.filter((c) => c.state !== "running").length }
  ];
  const shown = sortCards(data.containers.filter((c) => byStatus(c) && byNode(c) && byQuery(c)), C_SORT[sort], (c) => c.name || c.id);
  const dirty = status !== "all" || node !== "all" || q !== "";
  const clearAll = () => {
    setStatus("all");
    setNode("all");
    setQ("");
  };
  return (
      <div>
        <div className="page-head">
          <div><h1>Containers</h1>
            <div className="sub">Raw runtime instances behind the workloads · reach for this when an instance-level concern surfaces</div>
          </div>
        </div>
        <FilterBar label="Filter containers" shown={shown.length} total={data.containers.length} dirty={dirty} onClear={clearAll}
                   sort={<SortChip label="Sort containers" value={sort} onChange={setSort} options={sortOptions(C_SORT)} />}>
          <SearchInput value={q} onChange={setQ} placeholder="Filter by container, workload, node, image…" />
          <QuickFilters label="Container state" value={status} onChange={setStatus} options={statusOptions} />
          <span className="fb-sep" aria-hidden="true" />
          <FilterChip label="Node" allLabel="All nodes" value={node} onChange={setNode}
                      options={facetOptions(data.containers.filter((c) => byStatus(c) && byQuery(c)), (c) => c.node)} />
        </FilterBar>
        {shown.length === 0 ? (
            dirty
                ? <Empty icon="filter-x" title="No containers match these filters." cta="Clear filters" onCta={clearAll} />
                : <Empty icon="container" title="No containers yet." body="Containers appear here once an agent reports them from its node." />
        ) : (
            <div className="cardgrid" role="list" aria-label="Containers">
              {shown.map((c) => (
                  <ContainerCard key={c.id} c={c} wl={wlOf(c.workload)} stale={offlineNodes.has(c.node)}
                                 onOpenContainer={onOpenContainer} onLogs={onLogs} onTerminal={onTerminal} onRestart={onRestart} />
              ))}
            </div>
        )}
      </div>
  );
}

Object.assign(window, { NodeDetail, Containers });

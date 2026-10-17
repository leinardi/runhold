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
              <span>Disk{pressure && <span className="pressure-tag" title="Above the disk-pressure threshold">pressure</span>}</span>
              <span className="mono">{offline ? "unknown" : usedPct + "% used"}</span>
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
   grids — but an offline agent should still never sit below a healthy node. */
/* The pressure tier reads the SAME verdict NodeCard's pressure tag and Node
   Detail's badge render, so a card's position always agrees with the badge it
   shows. It is the fixture stand-in for the controller's `node_disk_pressure`
   projection: the used share crossing its threshold (nodes.md § Disk section).
   Reclaimable space is never pressure evidence. */
const DISK_PRESSURE_PCT = 85;
const nodePressure = (n) => !!n.disk && nodeDiskPct(n) >= DISK_PRESSURE_PCT;
const N_TIER = (n) => n.agent === "offline" ? 0 : n.agent !== "online" ? 1 : (nodePressure(n) ? 2 : 3);
/* An offline node's disk reading is frozen, not zero — it sorts last. */
const nodeDiskPct = (n) => (n.agent === "offline" || !n.disk.total || n.disk.used === "\u2014")
    ? -1 : (parseFloat(n.disk.used) / parseFloat(n.disk.total)) * 100;
const N_SORT = {
  attention: { label: "Attention first", tier: N_TIER },
  name: { label: "Name A\u2013Z" },
  disk: { label: "Disk used high\u2013low", key: nodeDiskPct, dir: -1 },
  reclaim: { label: "Reclaimable high\u2013low", key: (n) => sizeMiB(n.disk.reclaimable), dir: -1 },
  containers: { label: "Containers high\u2013low", key: (n) => n.containers || 0, dir: -1 }
};

function Nodes({ data, onOpenNode, onInspect }) {
  const [agent, setAgent] = React.useState("all");
  const [role, setRole] = React.useState("all");
  const [q, setQ] = React.useState("");
  const [sort, setSort] = React.useState("attention");
  const ql = q.trim().toLowerCase();
  const byQuery = (n) => !ql || (n.id + " " + n.addr + " " + n.role + (n.leader ? " leader" : "")).toLowerCase().includes(ql);
  const byAgent = (n) => agent === "all" ? true : agent === "online" ? n.agent === "online" : n.agent !== "online";
  const byRole = (n) => role === "all" || n.role === role;
  const forState = data.nodes.filter((n) => byRole(n) && byQuery(n));
  const agentOptions = [
    { value: "all", label: "All", n: forState.length },
    { value: "online", label: "Online", n: forState.filter((n) => n.agent === "online").length },
    { value: "offline", label: "Offline / degraded", n: forState.filter((n) => n.agent !== "online").length }
  ];
  const shown = sortCards(data.nodes.filter((n) => byAgent(n) && byRole(n) && byQuery(n)), N_SORT[sort], (n) => n.id);
  const dirty = agent !== "all" || role !== "all" || q !== "";
  const clearAll = () => {
    setAgent("all");
    setRole("all");
    setQ("");
  };
  return (
      <div>
        <div className="page-head">
          <div><h1>Nodes</h1>
            <div className="sub">Swarm node health &amp; agent connectivity · multi-node is first-class</div>
          </div>
        </div>
        <FilterBar label="Filter nodes" shown={shown.length} total={data.nodes.length} dirty={dirty} onClear={clearAll}
                   sort={<SortChip label="Sort nodes" value={sort} onChange={setSort} options={sortOptions(N_SORT)} />}>
          <SearchInput value={q} onChange={setQ} placeholder="Filter by node, address, role…" />
          <QuickFilters label="Agent connectivity" value={agent} onChange={setAgent} options={agentOptions} />
          <span className="fb-sep" aria-hidden="true" />
          <FilterChip label="Role" allLabel="All roles" value={role} onChange={setRole}
                      options={facetOptions(data.nodes.filter((n) => byAgent(n) && byQuery(n)), (n) => n.role)} />
        </FilterBar>
        {shown.length === 0 ? (
            dirty
                ? <Empty icon="filter-x" title="No nodes match these filters." cta="Clear filters" onCta={clearAll} />
                : <Empty icon="server" title="No nodes yet." body="Nodes appear here once an agent enrolls and connects to the controller." />
        ) : (
            <div className="cardgrid narrow" role="list" aria-label="Nodes">
              {shown.map((n) => <NodeCard key={n.id} n={n} onOpenNode={onOpenNode} onInspect={onInspect} />)}
            </div>
        )}
      </div>
  );
}

/* Activity action → glyph: the API's AuditAction names (activity-settings.md, Action Icons). */
const ACT_ICON = {
  "container.restart": "rotate-cw", "service.restart": "rotate-cw", "container.stop": "circle-stop",
  "container.remove": "trash-2", "service.remove": "trash-2", "network.remove": "trash-2",
  "volume.remove": "trash-2", "config.remove": "trash-2", "secret.remove": "trash-2",
  "node.prune": "trash-2", "prune.protect_override": "shield-off",
  "service.image_digest_refresh": "refresh-cw", "compose.image_digest_refresh": "refresh-cw",
  "refresh.skipped": "skip-forward", "job.skip": "skip-forward", "job.run": "play",
  "job.dry_run": "scan-search", "terminal.start": "terminal-square", "terminal.attach": "terminal-square",
  "terminal.detach": "terminal-square", "terminal.end_requested": "terminal-square",
  "terminal.end": "terminal-square", "agent.revoke": "ban", "quarantine.acknowledge": "shield-check",
};

/* Shared activity rows — used by the Dashboard stream and the full Activity log.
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
                <span className={"act-ic " + auditResultKind(a.result)} role="img"
                      title={auditResultLabel(a.result)} aria-label={auditResultLabel(a.result)}>
            <Icon name={ACT_ICON[a.action] || "dot"} size={14} />
          </span>
                <span className="act-actor">{a.actor}</span>
                <span className="act-action mono">{a.action}</span>
                <span className="act-target">{a.target}</span>
                <span className="act-detail">{a.detail}</span>
                {!compact && (dest
                    ? <button className="act-jump" title={dest.label} aria-label={dest.label} onClick={() => onOpenTarget && onOpenTarget(dest)}><Icon
                        name="arrow-up-right" size={13} /></button>
                    : <span />)}
              </div>
          );
        })}
      </div>
  );
}

/* Activity facets. Each chip is a real single-select filter over one row field;
   "resource" is the acted-on target. Relative age is parsed from the row's rel
   string so the range chip needs no clock. */
const REL_UNIT = { m: 1, h: 60, d: 1440, w: 10080 };

function relMinutes(rel) {
  const m = /^(\d+)\s*([mhdw])/.exec(rel || "");
  return m ? Number(m[1]) * REL_UNIT[m[2]] : Infinity;
}

const ACT_RANGES = [{ value: "1h", label: "Last hour", max: 60 }, { value: "24h", label: "Last 24h", max: 1440 }, {
  value: "7d",
  label: "Last 7 days",
  max: 10080
}];
const RESULT_LABEL = { ok: "OK", warn: "Warning", fail: "Failed", skip: "Skipped" };
const prettyAction = (a) => a.replace(/_/g, " ");

/* Time direction — the ONLY ordering axis the audit log offers. See the
   Activity section of activity-settings.md: column sorting is deliberately
   absent because chronology is itself data here, and every column the header
   shows is already a facet. Reversing time is the one reorder that adds
   something filtering cannot. */
const ACT_DIR = { newest: { label: "Newest first" }, oldest: { label: "Oldest first" } };

function Activity({ data, onOpenWorkload, onOpenNode, onOpenContainer, onOpenJob }) {
  const PAGE = 20;
  const [q, setQ] = React.useState("");
  const [dir, setDir] = React.useState("newest");
  const [f, setF] = React.useState({ target: "all", node: "all", action: "all", result: "all", trigger: "all", range: "all" });
  // Load-older pagination (review 4.1): the audit log is unbounded; the list
  // grows in pages from a footer button. Loading keeps existing rows and shows
  // the slim top progress bar; the end state names the first entry.
  const [shown, setShown] = React.useState(PAGE);
  const [loadingOlder, setLoadingOlder] = React.useState(false);
  /* Row → its subject's detail route. Targets are workload ids, container slots,
     or node ids; anything else (a maintenance job, a registry) has no route. */
  const resolveTarget = (a) => {
    // A job event carrying a run opens that run's report; a job with no run has no page.
    if (a.targetType === "job") return a.runId ? { kind: "run", id: a.runId.split(":")[0], label: "View run report" } : null;
    // A Compose service is recorded as "<project>/<service>", the name the console shows for it.
    const w = (data.workloads || []).find((x) => x.id === a.target
        || (x.compose && x.compose + "/" + (x.composeService || x.id) === a.target));
    if (w) return { kind: "workload", id: w.id, label: "Open workload " + a.target };
    const c = (data.containers || []).find((x) => x.slot === a.target || x.name === a.target || x.id === a.target);
    if (c) return { kind: "container", id: c.id, label: "Open container " + (c.name || c.id) };
    const n = (data.nodes || []).find((x) => x.id === a.target);
    if (n) return { kind: "node", id: n.id, label: "Open node " + n.id };
    return null;
  };
  const openTarget = (d) => {
    if (d.kind === "workload") onOpenWorkload && onOpenWorkload(d.id);
    else if (d.kind === "container") onOpenContainer && onOpenContainer(d.id);
    else if (d.kind === "node") onOpenNode && onOpenNode(d.id);
    else if (d.kind === "run") onOpenJob && onOpenJob(d.id);
  };
  const facet = (key, label) => {
    const seen = [];
    data.activity.forEach((a) => {
      if (!seen.includes(a[key])) seen.push(a[key]);
    });
    return seen.sort().map((v) => ({
      value: v, label: label ? label(v) : v,
      n: data.activity.filter((a) => a[key] === v).length
    }));
  };
  const range = ACT_RANGES.find((r) => r.value === f.range);
  const matched = data.activity.filter((a) =>
      (!q || (a.actor + a.action + a.target + a.detail).toLowerCase().includes(q.toLowerCase()))
      && (f.target === "all" || a.target === f.target)
      && (f.node === "all" || a.node === f.node)
      && (f.action === "all" || a.action === f.action)
      && (f.result === "all" || a.result === f.result)
      && (f.trigger === "all" || a.trigger === f.trigger)
      && (!range || relMinutes(a.rel) <= range.max));
  /* The fixture is authored newest-first, so oldest-first is a reversal rather
     than a key sort — the rel strings are not a sortable timestamp. */
  const all = dir === "oldest" ? [...matched].reverse() : matched;
  const oldestFirst = dir === "oldest";
  const dirty = q !== "" || Object.keys(f).some((k) => f[k] !== "all");
  const setFacet = (k) => (v) => {
    setF((p) => Object.assign({}, p, { [k]: v }));
    setShown(PAGE);
  };
  const clearAll = () => {
    setQ("");
    setF({ target: "all", node: "all", action: "all", result: "all", trigger: "all", range: "all" });
    setShown(PAGE);
  };
  const rows = all.slice(0, shown);
  const atEnd = shown >= all.length;
  const loadOlder = () => {
    setLoadingOlder(true);
    setTimeout(() => {
      setShown((s) => s + PAGE);
      setLoadingOlder(false);
    }, 650);
  };
  const setQuery = (v) => {
    setQ(v);
    setShown(PAGE);
  };
  return (
      <div>
        <div className="page-head">
          <div><h1>Activity</h1>
            <div className="sub">The audit/event log — who did what, when, and the result. Runhold has privileged access to Docker, so every action
              lands here.
            </div>
          </div>
          <div className="actions">
            {/* Every event the filters match, as GET /api/audit/export streams it (activity-settings.md). */}
            <OverflowMenu btnClass="btn secondary" icon="download" text="Export" items={[
              { icon: "sheet", label: "Export as CSV", onClick: () => {} },
              { icon: "braces", label: "Export as NDJSON", onClick: () => {} }
            ]} />
          </div>
        </div>
        <FilterBar label="Filter activity" shown={rows.length} total={all.length} unit="events" dirty={dirty} onClear={clearAll}
                   sort={<SortChip label="Time direction" value={dir} onChange={(v) => {
                     setDir(v);
                     setShown(PAGE);
                   }} options={sortOptions(ACT_DIR)} />}>
          <SearchInput value={q} onChange={setQuery} placeholder="Filter by actor, action, target…" width={260} />
          <span className="fb-sep" aria-hidden="true" />
          <FilterChip label="Resource" allLabel="All resources" value={f.target} onChange={setFacet("target")} options={facet("target")} />
          <FilterChip label="Node" allLabel="All nodes" value={f.node} onChange={setFacet("node")} options={facet("node")} />
          <FilterChip label="Action type" allLabel="All action types" value={f.action} onChange={setFacet("action")}
                      options={facet("action", prettyAction)} />
          <FilterChip label="Result" allLabel="All results" value={f.result} onChange={setFacet("result")}
                      options={facet("result", (v) => RESULT_LABEL[v] || v)} />
          <FilterChip label="Trigger" allLabel="All triggers" value={f.trigger} onChange={setFacet("trigger")} options={facet("trigger")} />
          <FilterChip label="Time range" allLabel="Any time" value={f.range} onChange={setFacet("range")}
                      options={ACT_RANGES.map((r) => ({
                        value: r.value,
                        label: r.label,
                        n: data.activity.filter((a) => relMinutes(a.rel) <= r.max).length
                      }))} />
        </FilterBar>
        <div className="card" style={{ overflow: "hidden" }}>
          {all.length === 0
              ? (dirty
                  ? <Empty icon="filter-x" title="No activity matches these filters." cta="Clear filters" onCta={clearAll} />
                  : <Empty icon="history" title="No activity yet." body="Actions, maintenance runs and runtime events are recorded here as they happen." />)
              : (
                  <React.Fragment>
                    <ActivityRows rows={rows} resolveTarget={resolveTarget} onOpenTarget={openTarget} />
                    <div className="pager stream" aria-live="polite">
                      {loadingOlder && <div className="progress-top" aria-hidden="true"><i /></div>}
                      <span className="pg-range">1–{rows.length} of {all.length}</span>
                      {atEnd
                          ? <span className="pg-end"><Icon name="flag" size={12} />
                            {(oldestFirst ? "End of log · latest entry " : "Beginning of log · first entry ")
                                + new Date(all[all.length - 1].t.replace(" ", "T") + "Z").toLocaleString()}
                    </span>
                          : <button className="btn ghost sm" disabled={loadingOlder} onClick={loadOlder}>
                            <Icon name="history" size={14} />{loadingOlder ? "Loading…" : oldestFirst ? "Load newer" : "Load older"}
                          </button>}
                    </div>
                  </React.Fragment>
              )}
        </div>
      </div>
  );
}

Object.assign(window, { Nodes, Activity, ActivityRows });

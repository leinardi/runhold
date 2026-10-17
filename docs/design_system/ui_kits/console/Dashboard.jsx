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

/* Dashboard — exception-first (dashboard.md). Answers "what needs my attention?"
   A small inventory strip for orientation; everything else serves exceptions:
   Problems (clickable rows) → Available maintenance → Recent activity. */

/* Kind order within a severity band, as the controller's problem projection ranks them. */
const KIND_RANK = {
  "replica-deficit": 0,
  "rollback": 1,
  "task-failed": 2,
  "agent-offline": 3,
  "agent-degraded": 4,
  "registry-auth-failed": 5,
  "prune-failure": 6
};

/* The tag pill's category label per kind, in sentence case as the console
   labels them (dashboard.md: "a categorical tag pill"). */
const PROBLEM_TAG = {
  "replica-deficit": "Replica deficit",
  "rollback": "Rollback",
  "task-failed": "Failed tasks",
  "agent-offline": "Agent offline",
  "agent-degraded": "Docker unreachable",
  "registry-auth-failed": "Registry auth",
  "prune-failure": "Prune failure"
};
const problemTag = (p) => PROBLEM_TAG[p.kind.startsWith("rollback-") ? "rollback" : p.kind];

/* Compute the actionable problem set from runtime state. */
function computeProblems(data) {
  const out = [];
  data.workloads.forEach((w) => {
    const isJob = w.mode === "job" || w.mode === "replicated-job" || w.mode === "global-job";
    const hasDeficit = !isJob && w.replicas && w.replicas[1] > 0 && w.replicas[0] < w.replicas[1];
    const rollbackPhase = w.forensics && w.forensics.rollbackPhase;
    const hasActiveRollback = w.flags && w.flags.includes("rollback-detected") &&
        (rollbackPhase === "started" || rollbackPhase === "paused");
    if (hasActiveRollback) {
      out.push({
        kind: "rollback-" + rollbackPhase,
        icon: "undo-2",
        sev: "danger",
        title: w.id,
        detail: "rollback " + rollbackPhase + (hasDeficit ? ` · ${w.replicas[0]}/${w.replicas[1]} replicas running` : ""),
        view: "workload",
        id: w.id
      });
      return;
    }
    if (hasDeficit) {
      out.push({
        kind: "replica-deficit",
        icon: "circle-x",
        sev: "danger",
        title: w.id,
        detail: `${w.replicas[0]}/${w.replicas[1]} replicas running${w.health ? ` · ${w.health}` : ""}`,
        view: "workload",
        id: w.id
      });
      return;
    }
    // Services with failed tasks (dashboard.md), even at full replicas: the rollback and the
    // deficit rows above already say what is wrong, so this is the last of the three.
    const failure = w.forensics && w.forensics.failures && w.forensics.failures[0];
    if (failure)
      out.push({
        kind: "task-failed",
        icon: "circle-x",
        sev: "danger",
        title: w.id,
        detail: "tasks failing · " + failure.reason,
        view: "workload",
        id: w.id
      });
  });
  data.nodes.forEach((n) => {
    if (n.agent === "offline")
      out.push({
        kind: "agent-offline",
        icon: "wifi-off",
        sev: "warn",
        title: n.id,
        detail: "agent offline · last contact " + n.lastSeen,
        view: "node",
        id: n.id
      });
  });
  // Degraded agents are their own row, after offline (offline means no transport at all). Read from
  // enrolled agents, not nodes: an agent that never bound to a node has no node row but is still a
  // problem, and it routes to Settings > Agents instead of a node page.
  (data.agents || []).forEach((a) => {
    if (a.status === "degraded")
      out.push({
        kind: "agent-degraded",
        icon: "plug-zap",
        sev: "warn",
        title: a.hostname,
        detail: "docker daemon unreachable" + (a.lastError ? ": " + a.lastError : ""),
        view: a.node ? "node" : "settings",
        id: a.node
      });
  });
  (data.resources?.images || []).forEach((image) => {
    if (image.update === "registry-auth")
      out.push({
        kind: "registry-auth-failed",
        icon: "image-off",
        sev: "warn",
        title: image.ref,
        /* The check's own answer when it has one, as the controller reports the problem. */
        detail: image.checkError || "registry authentication failed",
        view: "images"
      });
  });
  (data.maintenance || []).forEach((job) => {
    const run = job.history && job.history[0];
    if (job.category === "prune" && run && (run.outcome === "fail" || run.outcome === "warn")) {
      const failedTargets = (run.targets || []).filter((target) => target.result === "fail").length;
      out.push({
        kind: "prune-failure",
        icon: "trash-2",
        sev: run.outcome === "fail" ? "danger" : "warn",
        title: job.id,
        detail: `prune ${run.outcome === "fail" ? "failed" : "partial"}` +
            (failedTargets ? ` · ${failedTargets} target${failedTargets === 1 ? "" : "s"} failed` : "") +
            ` · ${run.age || run.at}`,
        view: "maintenance"
      });
    }
  });
  // Danger first, then by kind, then by title, as the controller's problem projection orders them.
  const sevRank = (p) => (p.sev === "danger" ? 0 : 1);
  const kindRank = (p) => KIND_RANK[p.kind.startsWith("rollback-") ? "rollback" : p.kind];
  return out.sort((a, b) => sevRank(a) - sevRank(b) || kindRank(a) - kindRank(b) ||
      (a.title < b.title ? -1 : a.title > b.title ? 1 : 0));
}

/* Inventory tiles double as entry points: each one navigates to the list view
   that owns that resource. Agents have no page of their own; Settings > Agents is
   the one list with a row for every enrolled agent — including one that never
   bound to a node, which Nodes cannot show — so that tile lands there. */
function InventoryStrip({ data, onNav }) {
  const running = data.containers.filter((c) => c.state === "running").length;
  const total = data.containers.length;
  // Counted from enrolled agents, not nodes: an agent bound to no node still counts. Only online
  // counts as online: a degraded agent is connected but cannot reach Docker.
  const onlineAgents = data.agents.filter((a) => a.status === "online").length;
  const items = [
    ["Nodes", data.nodes.length, "server", "nodes", "View all nodes"],
    ["Workloads", data.workloads.length, "boxes", "workloads", "View all workloads"],
    // Exception-first: surface healthy/total, not a bare running count (review 2.4).
    ["Containers", running + " / " + total, "container", "containers", "View all containers"],
    ["Agents", onlineAgents + " / " + data.agents.length, "radio", "settings", "View all agents", "agents"]
  ];
  return (
      <div className="inv-strip" aria-label="Inventory">
        {items.map(([k, v, ic, dest, hint, section]) => (
            <button type="button" className="inv-item" key={k} onClick={() => onNav(dest, section)} aria-label={k + ": " + v + " · " + hint}
                    title={hint}>
              <span className="ik"><Icon name={ic} size={13} className="faint" />{k}<Icon name="arrow-right" size={12} className="inv-go" /></span>
              <span className="iv">{v}</span>
            </button>
        ))}
      </div>
  );
}

function Dashboard({ data, onOpenWorkload, onOpenNode, onOpenJob, onRefresh, onNav, onReleaseInfo }) {
  const problems = computeProblems(data);
  /* Swarm and Compose alike, ordered by name as the services API orders its own (dashboard.md). */
  /* "project / name", ordered as it reads: two projects' "web" are two workloads. */
  const digestLabel = (w) => (projectOf(w) ? projectOf(w) + " / " + w.id : w.id);
  const digestRefreshes = data.workloads.filter((w) => w.update === "available")
      .sort((a, b) => digestLabel(a).localeCompare(digestLabel(b)));
  const majors = data.workloads.filter((w) => w.update === "major");
  const pruneJobs = (data.maintenance || []).filter((job) => job.category === "prune" && job.enabled);
  /* What a prune would free: the last reclaimable reading of each node a prune can run on now
     (dashboard.md). An offline node's space is not on offer, and the node count is part of the
     claim, so a total over the nodes that answered never reads as cluster-wide. */
  const reclaimNodes = data.nodes.filter((n) => n.agent !== "offline" && !isNaN(parseFloat(n.disk.reclaimable)));
  const reclaimGB = reclaimNodes.reduce((total, n) => total + parseFloat(n.disk.reclaimable), 0);
  const maintenanceCount = digestRefreshes.length + pruneJobs.length + majors.length;
  /* Last checked is the age of the page's last data load, as the product's is the age of its last
     fetch: "now" right after it loads. The prototype's data never refetches, so it only ages. */
  const [loadedAt] = React.useState(() => Date.now());
  const [, setTick] = React.useState(0);
  React.useEffect(() => {
    const id = setInterval(() => setTick((n) => n + 1), 30000);
    return () => clearInterval(id);
  }, []);
  const checkedMin = Math.floor((Date.now() - loadedAt) / 60000);
  const lastChecked = checkedMin < 1 ? "now" : checkedMin < 60 ? checkedMin + "m ago" : Math.floor(checkedMin / 60) + "h ago";

  const go = (p) => p.view === "node" ? onOpenNode(p.id) :
      p.view === "settings" ? onNav("settings", "agents") :
          p.view === "images" ? onNav("resources") : p.view === "maintenance" ? onNav("maintenance") : onOpenWorkload(p.id);

  return (
      <div>
        <div className="page-head">
          <div>
            <h1>Dashboard</h1>
            <div className="sub">What needs your attention · last checked {lastChecked}</div>
          </div>
        </div>

        <InventoryStrip data={data} onNav={onNav} />

        {/* PROBLEMS — actionable rows, each navigates to the affected resource. */}
        <section className="dash-section" aria-label="Problems">
          <div className="dash-h">
            <Icon name="triangle-alert" size={15} />
            <span className="t">Problems</span>
            <span className="count">{problems.length}</span>
          </div>
          {problems.length === 0 ? (
              <Empty icon="shield-check" title="Nothing needs your attention."
                     body="No replica deficits, active rollbacks, offline or degraded agents, image failures, or failed maintenance runs." />
          ) : (
              <div className="card" style={{ overflow: "hidden" }}>
                {problems.map((p, i) => (
                    <button key={i} className="prob-row" onClick={() => go(p)}>
                      <span className={"prob-ic " + p.sev}><Icon name={p.icon} size={16} /></span>
                      <span className="prob-main">
                  <span className="nm">{p.title}</span>
                  <span className="dt">{p.detail}</span>
                </span>
                      <span className={"prob-tag " + p.sev}>{problemTag(p)}</span>
                      <Icon name="chevron-right" size={16} className="faint" />
                    </button>
                ))}
              </div>
          )}
        </section>

        {/* AVAILABLE MAINTENANCE — opportunities, not problems. */}
        <section className="dash-section" aria-label="Available maintenance">
          <div className="dash-h">
            <Icon name="calendar-clock" size={15} />
            <span className="t">Available maintenance</span>
          </div>
          {maintenanceCount === 0 ? (
              <Empty icon="calendar-clock" title="No maintenance opportunities right now."
                     body="Digest refreshes and enabled prune previews will appear here." />
          ) : (
              <div className="card" style={{ overflow: "hidden" }}>
                {digestRefreshes.map((w) => (
                    <div key={w.id} className="maint-opp">
                      <span className="mo-ic info"><Icon name="arrow-down-circle" size={16} /></span>
                      <span className="mo-main">
                <span className="nm">{digestLabel(w)} · Digest refresh available</span>
                <span className="dt">Same reference, new digest — Runhold can apply this.</span>
              </span>
                      <button className="btn primary sm" onClick={() => onRefresh(w)}><Icon name="refresh-cw" size={14} />Refresh digest</button>
                    </div>
                ))}
                {majors.map((w) => (
                    <div key={w.id} className="maint-opp">
                      <span className="mo-ic neutral"><Icon name="arrow-up-circle" size={16} /></span>
                      <span className="mo-main">
                    <span className="nm">{w.id} · New major available — {w.major[0]} → {w.major[1]}</span>
                    <span className="dt">Informational: Runhold will not upgrade. Update your IaC to adopt.</span>
                  </span>
                      <button className="btn ghost sm" onClick={() => onReleaseInfo ? onReleaseInfo(w) : onOpenWorkload(w.id)}>How to adopt<Icon
                          name="arrow-up-circle" size={14} /></button>
                    </div>
                ))}
                {pruneJobs.map((job) => (
                    <div key={job.id} className="maint-opp">
                      <span className="mo-ic neutral"><Icon name="trash-2" size={16} /></span>
                      <span className="mo-main">
                    <span className="nm">{job.id} · Prune preview available</span>
                    <span className="dt">{reclaimNodes.length
                        ? `≈ ${reclaimGB.toFixed(1)} GB reclaimable across ${reclaimNodes.length} node${reclaimNodes.length === 1 ? "" : "s"}`
                        : "Review configured targets and protected resources before running prune."}</span>
                  </span>
                      {/* Navigates rather than acts: a link, styled as the ghost button. */}
                      <a className="btn ghost sm" href={"#maintenance/" + job.id} onClick={(e) => {
                        e.preventDefault();
                        onOpenJob ? onOpenJob(job.id) : onNav("maintenance");
                      }}>Preview &amp; run prune<Icon name="chevron-right" size={14} /></a>
                    </div>
                ))}
              </div>
          )}
        </section>

        {/* RECENT ACTIVITY — compact stream; full log lives under Activity. */}
        <section className="dash-section" aria-label="Recent activity">
          <div className="dash-h">
            <Icon name="history" size={15} />
            <span className="t">Recent activity</span>
            <button className="dash-link" onClick={() => onNav("activity")}>View all<Icon name="chevron-right" size={13} /></button>
          </div>
          <div className="card" style={{ overflow: "hidden" }}>
            <ActivityRows rows={data.activity.slice(0, 5)} compact onNav={onNav} />
          </div>
        </section>
      </div>
  );
}

Object.assign(window, { Dashboard, computeProblems });

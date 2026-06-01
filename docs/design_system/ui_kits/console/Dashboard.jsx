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

/* Dashboard — exception-first (dashboard.md). Answers "what needs my attention?"
   A small inventory strip for orientation; everything else serves exceptions:
   Problems (clickable rows) → Available maintenance → Recent activity. */

/* Compute the actionable problem set from runtime state. */
function computeProblems(data) {
  const out = [];
  data.workloads.forEach((w) => {
    if (w.status === "failed")
      out.push({ kind: "failed-task", icon: "circle-x", sev: "danger", title: w.id, detail: w.health || "task failed", view: "workload", id: w.id });
    if (w.flags && w.flags.includes("rollback-detected"))
      out.push({
        kind: "rolled-back",
        icon: "undo-2",
        sev: "danger",
        title: w.id,
        detail: "rolled back from a newer spec",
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
    if (n.agent !== "offline" && n.disk && parseFloat(n.disk.reclaimable) > 5)
      out.push({
        kind: "disk-pressure",
        icon: "hard-drive",
        sev: "warn",
        title: n.id,
        detail: n.disk.reclaimable + " reclaimable",
        view: "node",
        id: n.id
      });
  });
  return out;
}

function InventoryStrip({ data }) {
  const running = data.containers.filter((c) => c.state === "running").length;
  const total = data.containers.length;
  const onlineAgents = data.nodes.filter((n) => n.agent !== "offline").length;
  const items = [
    ["Nodes", data.nodes.length, "server"],
    ["Workloads", data.workloads.length, "boxes"],
    // Exception-first: surface healthy/total, not a bare running count (review 2.4).
    ["Healthy containers", running + " / " + total, "container"],
    ["Agents online", onlineAgents + " / " + data.nodes.length, "radio"]
  ];
  return (
      <div className="inv-strip" aria-label="Inventory">
        {items.map(([k, v, ic], i) => (
            <React.Fragment key={k}>
              {i > 0 && <span className="inv-sep" aria-hidden="true" />}
              <span className="inv-item">
            <Icon name={ic} size={14} className="faint" />
            <span className="iv">{v}</span>
            <span className="ik">{k}</span>
          </span>
            </React.Fragment>
        ))}
      </div>
  );
}

function Dashboard({ data, onOpenWorkload, onOpenNode, onRefresh, onNav }) {
  const problems = computeProblems(data);
  const digestRefreshes = data.workloads.filter((w) => w.update === "available");
  const majors = data.workloads.filter((w) => w.update === "major");
  const reclaimable = data.nodes.filter((n) => n.prune).reduce((a, n) => a + parseFloat(n.disk.reclaimable || 0), 0);

  const go = (p) => p.view === "node" ? onOpenNode(p.id) : onOpenWorkload(p.id);

  return (
      <div>
        <div className="page-head">
          <div>
            <h1>Dashboard</h1>
            <div className="sub">What needs your attention · last checked 4m ago</div>
          </div>
        </div>

        <InventoryStrip data={data} />

        {/* PROBLEMS — actionable rows, each navigates to the affected resource. */}
        <section className="dash-section" aria-label="Problems">
          <div className="dash-h">
            <Icon name="triangle-alert" size={15} />
            <span className="t">Problems</span>
            <span className="count">{problems.length}</span>
          </div>
          {problems.length === 0 ? (
              <Empty icon="shield-check" title="Nothing needs your attention."
                     body="No failed tasks, rollbacks, offline agents, or disk pressure across the cluster." />
          ) : (
              <div className="card" style={{ overflow: "hidden" }}>
                {problems.map((p, i) => (
                    <button key={i} className="prob-row" onClick={() => go(p)}>
                      <span className={"prob-ic " + p.sev}><Icon name={p.icon} size={16} /></span>
                      <span className="prob-main">
                  <span className="nm">{p.title}</span>
                  <span className="dt">{p.detail}</span>
                </span>
                      <span className={"prob-tag " + p.sev}>{p.kind.replace(/-/g, " ")}</span>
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
          <div className="card" style={{ overflow: "hidden" }}>
            {digestRefreshes.map((w) => (
                <div key={w.id} className="maint-opp">
                  <span className="mo-ic info"><Icon name="arrow-down-circle" size={16} /></span>
                  <span className="mo-main">
                <span className="nm">{w.id} · Digest refresh available</span>
                <span className="dt">Same reference, new digest — DriftLock can apply this.</span>
              </span>
                  <button className="btn primary sm" onClick={() => onRefresh(w)}><Icon name="refresh-cw" size={14} />Refresh digest</button>
                </div>
            ))}
            {majors.map((w) => (
                <div key={w.id} className="maint-opp">
                  <span className="mo-ic neutral"><Icon name="arrow-up-circle" size={16} /></span>
                  <span className="mo-main">
                <span className="nm">{w.id} · New major available — {w.major[0]} → {w.major[1]}</span>
                <span className="dt">Informational only: DriftLock will not upgrade. Update your IaC to adopt.</span>
              </span>
                  <button className="btn ghost sm" onClick={() => onOpenWorkload(w.id)}>View image panel<Icon name="chevron-right" size={14} />
                  </button>
                </div>
            ))}
            <div className="maint-opp">
              <span className="mo-ic neutral"><Icon name="trash-2" size={16} /></span>
              <span className="mo-main">
              <span className="nm">Prune reclaimable space — ~{reclaimable.toFixed(1)} GB cluster-wide</span>
              <span className="dt">Stopped containers, dangling images, and build cache. Running resources are never touched.</span>
            </span>
              <button className="btn ghost sm" onClick={() => onNav("maintenance")}>Preview &amp; run prune<Icon name="chevron-right" size={14} />
              </button>
            </div>
          </div>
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

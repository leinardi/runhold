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

/* Workload detail — the signature screen (workloads.md § Workload Detail).
   Top area always carries status, image, update state, and the canonical
   action bar. Common safe actions are never hidden; destructive actions live
   behind the ⋯ overflow and open the dangerous-action preflight. */
const { useState: _useStateDet } = React;

function typeLabel(t) {
  return t === "Swarm" ? "Swarm" : t === "Compose" ? "Compose" : "Standalone";
}

/* Image and Update panel — explanation of why an image can or cannot update is
   first-class (workloads.md § Image and Update Panel + actions-and-edge-cases
   § Update-Availability Framing). */
function ImagePanel({ w, onRefresh, blocked }) {
  const U = UPDATE_BADGE[w.update];
  return (
      <div className="card">
        <div className="card-h">
          <span className="ico"><Icon name="layers" size={16} /></span>
          <span className="t">Image &amp; update</span>
          <span className="right"><UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} /></span>
        </div>
        <div className="card-b">
          <div className="digest">
            <div className="digline"><span className="tag">Declared ref</span><span
                className="hash declared">{w.declared === "—" ? "— (unmanaged)" : w.image}</span></div>
            <div className="digline"><span className="tag">Running</span><span className="hash same">{w.running}</span></div>
            {w.remote && w.update === "available" && (
                <div className="digline"><span className="tag">Remote</span><span className="arrow"><Icon name="arrow-right" size={14} /></span><span
                    className="hash diff">{w.remote}</span></div>
            )}
          </div>

          <div className="updnote">
            <div className="us">Status: {U ? U.label : "—"}</div>
            <div className="um">{U ? U.tip : ""}</div>
            {w.update === "pinned" && w.releases && (
                <div className="rel-list">
                  <div className="faint" style={{ fontSize: "var(--text-micro)", marginBottom: "var(--space-1)" }}>Newer releases visible:</div>
                  {w.releases.map((r) => <span key={r} className="rel-chip">{r}</span>)}
                </div>
            )}
          </div>

          {w.update === "available" && (
              <button className="btn primary" style={{ marginTop: "var(--space-3-5)" }} disabled={blocked} onClick={() => onRefresh(w)}>
                <Icon name="refresh-cw" size={15} />Refresh digest
              </button>
          )}
        </div>
      </div>
  );
}

function ForensicsPanel({ f }) {
  return (
      <div className="card-b">
        {f.rollback && <div className="badge-row" style={{ marginBottom: "var(--space-3-5)" }}><DriftBadge kind="rollback-detected" /></div>}
        <div className="forensic">
          <span className="k">Requested ref</span><span className="v mono">{f.declaredRef}</span>
          <span className="k">Resolved digest</span><span className="v mono">{f.resolvedDigest}</span>
          <span className="k">Previous spec</span><span className="v mono muted">{f.previousImage}</span>
          <span className="k">Update state</span>
          <span className="v" style={{ display: "flex", alignItems: "center", gap: "var(--space-2)" }}>
          <StatusBadge status={f.rollback ? "failed" : "running"} /><span>{f.updateState}</span>
        </span>
          <span className="k">Detail</span><span className="v muted">{f.updateMsg}</span>
          <span className="k">Window</span><span className="v mono muted">{f.lastStart} → {f.lastEnd}</span>
        </div>
        {f.failures && f.failures.length > 0 && (
            <div style={{ marginTop: "var(--space-4)" }}>
              <div className="section-title">Task failure timeline</div>
              {f.failures.map((x, i) => (
                  <div key={i} style={{
                    display: "flex",
                    alignItems: "center",
                    gap: "var(--space-2-5)",
                    padding: "var(--space-2) 0",
                    borderTop: i ? "1px solid var(--border-subtle)" : "none"
                  }}>
                    <Icon name="circle-x" size={15} style={{ color: "var(--danger)" }} />
                    <span className="mono" style={{ fontSize: "var(--text-sm)" }}>{x.task}</span>
                    <span className="nodechip">{x.node}</span>
                    <span className="subtle" style={{ fontSize: "var(--text-sm)" }}>{x.reason}</span>
                  </div>
              ))}
            </div>
        )}
        <div className="scope" style={{ marginTop: "var(--space-4)" }}>
          <Icon name="shield-check" size={14} style={{ color: "var(--ok)", flex: "none", marginTop: 1 }} />
          Observability, not deployment authoring. DriftLock surfaces the update/rollback record — it exposes no arbitrary service-update controls and
          does not change your IaC.
        </div>
      </div>
  );
}

function WorkloadDetail({
                          workload: w,
                          data,
                          onBack,
                          onRefresh,
                          onRestart,
                          onOpenLogs,
                          onOpenTerminal,
                          onInspect,
                          onMore,
                          onForceRefresh,
                          onStop,
                          onCopy
                        }) {
  const [tab, setTab] = _useStateDet(w.forensics ? "forensics" : "instances");
  const blocked = !!w.stale;
  const tasks = data.tasks[w.id] || Array.from({ length: w.replicas[1] }, (_, i) => ({
    slot: w.id + "." + (i + 1),
    node: w.nodes[i % w.nodes.length],
    state: i < w.replicas[0] ? "running" : "failed",
    since: "—", digest: w.running || "—"
  }));
  const tl = data.timeline[w.id];

  // Refresh digest is a canonical action on every workload type, incl. Compose
  // (review 5.1). It's enabled only for a same-reference digest refresh; for any
  // other policy outcome it stays visible but greyed, with the reason.
  const refreshTip = w.update === "available" ? "Agent offline — runtime actions disabled"
      : w.update === "current" ? "Already current — running the declared digest."
          : w.update === "pinned" ? "Refresh disabled by policy — semver-pinned tag."
              : w.update === "monitor" ? "Monitor-only — DriftLock will not act on this workload."
                  : w.update === "major" ? "A major upgrade needs an IaC change — digest refresh won’t adopt it."
                      : w.update === "registry-auth" ? "Can’t check — registry authentication failed."
                          : "Digest refresh is unavailable.";

  const Act = ({ icon, label, on, primary, disabled, reason }) => {
    const off = blocked || disabled;
    const tip = blocked ? (reason || "Agent offline — action unavailable") : reason;
    return off
        ? <span className="has-tip"><button className={"btn " + (primary ? "primary" : "secondary")} disabled><Icon name={icon}
                                                                                                                    size={15} />{label}</button>
          {tip && <span className="tip">{tip}</span>}</span>
        : <button className={"btn " + (primary ? "primary" : "secondary")} onClick={() => on(w)}><Icon name={icon} size={15} />{label}</button>;
  };

  return (
      <div>
        <div className="page-head">
          <div>
            <button className="btn ghost sm" onClick={onBack} style={{ marginBottom: "var(--space-2)", paddingLeft: "var(--space-1-5)" }}>
              <Icon name="chevron-left" size={15} />Workloads
            </button>
            <h1 style={{ display: "flex", alignItems: "center", gap: "var(--space-3)" }}>
              {w.id}
              <span className="typechip lg">{typeLabel(w.type)}</span>
            </h1>
            <div className="wl-substatus">
              <StatusBadge status={w.status} pulse />
              <span className="faint">·</span>
              <span className="mono">{w.replicas[0]}/{w.replicas[1]}</span>
              <span className="faint">·</span>
              <span className="mono">{w.image}</span>
              <UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} />
              {w.stale && <Stale since={w.lastSeen} />}
            </div>
            {w.flags && w.flags.length > 0 && (
                <div className="badge-row" style={{ marginTop: "var(--space-2-5)" }}>{w.flags.map((b) => <DriftBadge key={b} kind={b} />)}</div>
            )}
          </div>
          {/* Canonical action bar: Logs / Terminal / Restart / Refresh digest / Inspect / ⋯ */}
          <div className="actions" role="toolbar" aria-label={"Actions for " + w.id}>
            <Act icon="scroll-text" label="Logs" on={onOpenLogs} reason="Agent offline — log stream unavailable" />
            <Act icon="terminal-square" label="Terminal" on={onOpenTerminal} reason="Agent offline — terminal unavailable" />
            <Act icon="rotate-cw" label="Restart" on={onRestart} reason="Agent offline — runtime actions disabled" />
            <Act icon="refresh-cw" label="Refresh digest" on={onRefresh} primary disabled={w.update !== "available"} reason={refreshTip} />
            <button className="btn secondary" onClick={() => onInspect(w)}><Icon name="file-json" size={15} />Inspect</button>
            <OverflowMenu label={"More actions for " + w.id} btnClass="btn secondary icon" items={[
              { icon: "copy", label: "Copy workload ID", onClick: () => onCopy && onCopy(w.id, "workload ID") },
              (w.update !== "available" && w.update !== "current") && {
                icon: "refresh-cw",
                label: "Force refresh against policy",
                disabled: blocked,
                hint: blocked ? "Agent offline" : undefined,
                onClick: () => onForceRefresh && onForceRefresh(w)
              },
              (w.type === "Standalone") && {
                icon: "square",
                label: "Stop",
                disabled: blocked,
                hint: blocked ? "Agent offline" : undefined,
                onClick: () => onStop && onStop(w)
              },
              { divider: true },
              {
                icon: "trash-2",
                label: "Remove",
                danger: true,
                disabled: blocked,
                hint: blocked ? "Agent offline — disabled" : undefined,
                onClick: () => onMore(w)
              }
            ]} />
          </div>
        </div>

        {w.stale && (
            <div className="banner warn" role="status" style={{ marginBottom: "var(--space-4-5)" }}>
              <span className="x"><Icon name="wifi-off" size={17} /></span>
              <div className="body">
                <span className="mono">{w.id}</span> runs on a node whose agent is unreachable (last contact <b>{w.lastSeen}</b>).
                The state below is last-known and may be stale — runtime actions, logs, and terminal are unavailable.
              </div>
            </div>
        )}

        <div className="detail-grid">
          <div className="card" style={{ overflow: "hidden" }}>
            <div className="tabs" style={{ padding: "0 var(--space-3)" }}>
              {w.forensics && (
                  <button className={"tab" + (tab === "forensics" ? " active" : "")} onClick={() => setTab("forensics")}>
                    <Icon name="undo-2" size={15} />Update &amp; rollback
                  </button>
              )}
              <button className={"tab" + (tab === "instances" ? " active" : "")} onClick={() => setTab("instances")}>
                <Icon name="layers" size={15} />Instances <span className="faint mono">{tasks.length}</span>
              </button>
              <button className={"tab" + (tab === "history" ? " active" : "")} onClick={() => setTab("history")}>
                <Icon name="history" size={15} />Timeline
              </button>
            </div>

            {tab === "forensics" && w.forensics && <ForensicsPanel f={w.forensics} />}

            {tab === "instances" && (
                <table className="tbl flip">
                  <thead>
                  <tr>
                    <th>Instance</th>
                    <th>Node</th>
                    <th>State</th>
                    <th className="num">Uptime</th>
                    <th>Digest</th>
                  </tr>
                  </thead>
                  <tbody>
                  {tasks.map((t) => (
                      <tr key={t.slot} style={{ cursor: "default" }}>
                        <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)" }}>{t.slot}</th>
                        <td data-label="Node"><span className="nodechip">{t.node}</span></td>
                        <td data-label="State">
                          <StatusBadge status={t.state} />
                          {t.err && <span className="danger mono" style={{
                            fontSize: "var(--text-micro)",
                            marginLeft: "var(--space-2)",
                            color: "var(--danger-fg)"
                          }}>{t.err}</span>}
                        </td>
                        <td data-label="Uptime" className="num">{t.since}</td>
                        <td data-label="Digest" className="mono"
                            style={{ fontSize: "var(--text-caption)", color: "var(--fg-muted)" }}>{fmtDigest(t.digest)}</td>
                      </tr>
                  ))}
                  </tbody>
                </table>
            )}

            {tab === "history" && (
                <div className="card-b">
                  {tl ? (
                      <div className="timeline">
                        {tl.map((e, i) => (
                            <div key={i} className={"tl-row " + e.kind}>
                              <span className="tm">{e.t}</span><span className="dot" />
                              <span className="tx">{e.text}{e.src && <span className="src">{e.src}</span>}</span>
                            </div>
                        ))}
                      </div>
                  ) : (
                      <div className="subtle" style={{ fontSize: "var(--text-sm)", padding: "var(--space-2) 0" }}>No changes recorded in this
                        window.</div>
                  )}
                </div>
            )}
          </div>

          <div style={{ display: "flex", flexDirection: "column", gap: "var(--space-4)" }}>
            <ImagePanel w={w} onRefresh={onRefresh} blocked={blocked} />

            <div className="card">
              <div className="card-h"><span className="ico"><Icon name="activity" size={16} /></span><span
                  className="t">Runtime &amp; placement</span></div>
              <div className="card-b">
                <div className="kv">
                  <span className="k">Replicas</span><span className="v mono">{w.replicas[0]} / {w.replicas[1]}</span>
                  <span className="k">Nodes</span><span className="v">{w.nodes.join(", ")}</span>
                  <span className="k">CPU</span><span className="v mono">{w.cpu ? (w.cpu * 100).toFixed(1) + "%" : "—"}</span>
                  <span className="k">Memory</span><span className="v mono">{w.mem}</span>
                  {w.compose &&
                      <React.Fragment><span className="k">Compose project</span><span className="v mono">{w.compose}</span></React.Fragment>}
                  <span className="k">Last action</span><span className="v">{w.lastAction || "—"}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { WorkloadDetail });

/* Runhold Design System — Workload & Container Detail parts.
   First written in the console (WorkloadDetail.jsx, ContainerDetail.jsx,
   common.jsx); the console consumes them from the bundle.

     fmtDigest()            canonical short digest (sha256:9 hex…4 hex)
     <ImagePanel>           Image & update panel (declared / running / remote digests)
     <RefreshHistoryTable>  one row per digest-refresh attempt
     instancesOf()          a workload's instances (Swarm tasks, else containers)
     <InstancesTable>       workload instances (tasks / containers)
     workloadSignals()      Workload Detail state signals
     containerSignals()     Container Detail ownership note + state signals */

/* Canonical digest display — one truncation rule everywhere (cross-cutting 12.1):
   always sha256:<first 9>…<last 4>. Inputs may arrive pre-truncated or full. */
function fmtDigest(d) {
  if (!d || d === "—") return "—";
  let s = String(d);
  if (!s.startsWith("sha256:")) s = "sha256:" + s;
  const hex = s.slice(7);
  if (hex.includes("…")) return s;            // already in canonical short form
  if (hex.length <= 13) return s;             // short enough, leave as-is
  return "sha256:" + hex.slice(0, 9) + "…" + hex.slice(-4);
}

/* Refresh history — one row per digest-refresh attempt (manual or scheduled).
   Outcome reuses the maintenance RunOutcome vocabulary; digests only appear
   when a refresh actually applied. Sample rows unless the workload carries its own. */
/* A timeout is the absence of knowledge, not a degraded outcome, so it stays
   neutral; partial is a degradation Runhold observed (amber). */
const REFRESH_OUTCOME = { applied: "ok", skipped: "skip", failed: "fail", partial: "warn", timeout: "skip" };

function refreshHistoryOf(w) {
  if (w.refreshHistory) return w.refreshHistory;
  return [
    { started: "10/6/2026, 5:54:37 PM", outcome: "applied", actor: "admin", oldDigest: "sha256:aaaa1111", newDigest: "sha256:bbbb2222" },
    { started: "10/6/2026, 4:54:37 PM", outcome: "skipped", actor: "scheduler" },
    { started: "10/6/2026, 3:54:37 PM", outcome: "failed", actor: "admin", detail: "dial tcp: connect: connection refused" }
  ];
}

function RefreshHistoryTable({ rows }) {
  const dash = <span className="faint">—</span>;
  const dig = (d) => d ? <span className="mono rht-dig">{d}</span> : dash;
  return (
      <div className="tbl-wrap rht-wrap">
        <table className="tbl flip rht-tbl">
          <thead>
          <tr><th>Started</th><th>Outcome</th><th>Actor</th><th>Old digest</th><th>New digest</th><th>Detail</th></tr>
          </thead>
          <tbody>
          {rows.map((r, i) => (
              <tr key={i}>
                <th scope="row" className="rowhead mono rht-started">{r.started}</th>
                <td data-label="Outcome"><span className={"outcome-chip outcome--" + r.outcome}>{r.outcome}</span></td>
                <td data-label="Actor" className={r.actor === "scheduler" ? "subtle" : ""}>{r.actor}</td>
                <td data-label="Old digest">{dig(r.oldDigest)}</td>
                <td data-label="New digest">{dig(r.newDigest)}</td>
                <td data-label="Detail">{r.detail ? <span className={"mono rht-detail" + (r.outcome === "failed" ? " err-text" : " subtle")}>{r.detail}</span> : dash}</td>
              </tr>
          ))}
          </tbody>
        </table>
      </div>
  );
}

/* Image & update — why an image can or cannot update is first-class
   (workloads.md § Image and Update + actions-and-edge-cases § Update framing). */
/* The server's sentence for why a digest refresh is unavailable on this
   workload (workloads.md § Per-type section rendering), or null. */
function refreshUnavailableOf(w) {
  if (w.stale) return "Digest refresh is unavailable: an agent backing this workload is offline.";
  if (w.type === "Standalone") return "Digest refresh is unavailable: digest refresh is not available for this workload type.";
  return null;
}

function ImagePanel({ w, onRefresh, blocked, inFlight }) {
  const U = UPDATE_BADGE[w.update];
  const unavailable = refreshUnavailableOf(w);
  const digestPinned = w.update === "pinned" && w.pinKind === "digest";
  return (
      <div className="digest">
        <div className="digline"><span className="tag">Declared</span><span
            className="hash declared">{w.declared === "—" && w.type !== "Standalone" ? "— (no declared reference)" : w.image}</span></div>
        <div className="digline"><span className="tag">Running</span><span className="hash same">{w.running}</span></div>
        {w.remote && (w.update === "available") && (
            <div className="digline"><span className="tag">Remote</span><span className="arrow"><Icon name="arrow-right" size={14} /></span><span
                className="hash diff">{w.remote}</span></div>
        )}
        <div className="updnote">
          <div className="us"><UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} /></div>
          <div className="um">
            {digestPinned ? "Immutable digest-pinned image — there is no same-reference digest to refresh to. Change the pinned digest in your IaC to move it."
                : w.update === "registry-auth" ? (w.registryError || "Couldn’t authenticate to the registry to check for updates.")
                    : w.update === "available" && unavailable ? "Same reference, new digest published."
                    : (U ? U.tip : "")}
          </div>
          {w.update === "major" && (
              <div className="rel-list">
                <span className="rel-chip">{w.major[1]} available — major upgrade needs an IaC change</span>
              </div>
          )}
          {/* Release detection — a newer published tag. Separate signal from the
            update outcome above, so it is stated separately (principles.md 2.4),
            in one line; several candidates are listed as chips after it. */}
          {w.update !== "major" && hasNewRelease(w) && (
              <div className="rel-list">
                <ReleaseBadge release={w.release} />
                <span className="rel-text">
              Upstream published {releaseLatest(w.release)} · running {w.release.runningTag || "—"} — informational; adopt it in your IaC.
            </span>
                {(w.release.candidates || []).length > 1 && (
                    <div className="rel-all">
                      <span className="rel-text">Newer releases visible (informational — adopt via IaC):</span>
                      {w.release.candidates.map((c) => <span key={c.tag} className="rel-chip">{c.kind === "major" ? c.tag + " major" : c.tag}</span>)}
                    </div>
                )}
              </div>
          )}
          {w.update !== "major" && w.release && RELEASE_UNANSWERED[w.release.status] && (
              <div className="rel-list rel-text">{RELEASE_UNANSWERED[w.release.status]}</div>
          )}
        </div>
        {w.update === "available" && !unavailable && (
            <ActionBtn icon="refresh-cw" label="Refresh digest" primary onClick={() => onRefresh(w)}
                       disabled={blocked || inFlight}
                       reason={blocked ? "Agent offline — runtime actions disabled" : "Update in progress — let it settle first"} />
        )}
        {unavailable && <p className="spec-note">{unavailable}</p>}
      </div>
  );
}

/* Unified instance rows for the workload — Swarm tasks when present, otherwise
   the backing containers. ≤6 columns (workloads.md § Instances). */
function instancesOf(w, data) {
  if (w.type === "Swarm" && data.tasks[w.id]) {
    return data.tasks[w.id].map((t) => ({
      kind: "task", label: t.slot, node: t.node, state: t.state, desired: t.desired,
      err: t.err, exitCode: t.exitCode, age: t.since, digest: t.digest,
      containerId: t.containerId, taskId: t.taskId
    }));
  }
  const cs = data.containers.filter((c) => c.workload === w.id);
  if (cs.length) return cs.map((c) => ({
    kind: "container", label: c.name || c.id, node: c.node, state: c.state, desired: c.desiredState,
    err: c.taskErr, exitCode: c.exitCode, age: c.since, health: c.health,
    digest: (c.repoDigests[0] || "").split("@")[1] || c.imageId, containerId: c.id
  }));
  return Array.from({ length: w.replicas[1] }, (_, i) => ({
    kind: "task", label: w.id + "." + (i + 1), node: w.nodes[i % w.nodes.length],
    state: i < w.replicas[0] ? "running" : "failed", age: "—", digest: w.running || "—", containerId: null
  }));
}

/* Workload instances — compact, ≤6 columns; a row opens Container Detail, or
   task inspect for a Swarm task that never got a container (inst-tag "task").
   instances = [{ kind, label, node, state, desired, err, exitCode, health, age,
   digest, containerId }].
   A container-backed workload (Compose, standalone) passes `actions`
   ({ onAll(action), onLogs(t), onTerminal(t), onAct(t, action) }): the table
   then carries an "All instances" bar and an Actions column, and the instance
   name is the button that opens Container Detail (workloads.md § Instances). */
const INSTANCE_ACTS = [
  { key: "restart", icon: "rotate-cw", one: "Restart this instance", all: "Restart all" },
  { key: "stop", icon: "square", one: "Stop this instance", all: "Stop all" },
  { key: "remove", icon: "trash-2", one: "Remove this instance", all: "Remove all", danger: true }
];

function InstancesTable({ instances, onOpen, actions, blocked }) {
  const offline = blocked ? "Agent offline — action unavailable" : null;
  const notRunning = (t) => t.state !== "running" ? "Container is not running" : null;
  const reasonOf = (t, key) => offline || (key === "stop" || key === "terminal" ? notRunning(t) : null);
  const Act = ({ icon, label, reason, danger, onClick }) => (
      <button type="button" className={"iact" + (danger ? " iact--danger" : "")} disabled={!!reason}
              title={reason || label} aria-label={label} onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}><Icon name={icon} size={14} /></button>
  );
  return (
    <React.Fragment>
      {actions && (
          <div className="allbar">
            <span className="allbar-label">All instances</span>
            {INSTANCE_ACTS.map((a) => (
                <button key={a.key} type="button" className={"allbtn" + (a.danger ? " allbtn--danger" : "")}
                        disabled={!!offline || !instances.length} title={offline || undefined}
                        onClick={() => actions.onAll && actions.onAll(a.key)}>{a.all}</button>
            ))}
          </div>
      )}
    <table className="tbl flip instances-tbl">
      <thead>
      <tr>
        <th>Instance</th>
        <th>Node</th>
        <th>State</th>
        <th>Health / error</th>
        <th className="num">Age</th>
        <th>Digest</th>
        {actions && <th className="acts-h col-actions">Actions</th>}
      </tr>
      </thead>
      <tbody>
      {instances.map((t) => {
        const openable = !!t.containerId || (t.kind === "task");
        const go = () => onOpen && onOpen(t);
        const rowOpens = openable && !actions;
        const desiredDiff = t.desired && t.desired !== t.state && !(t.state === "running" && t.desired === "running");
        return (
            <tr key={t.label} className={rowOpens ? "rowlink" : ""} tabIndex={rowOpens ? 0 : undefined}
                role={rowOpens ? "button" : undefined}
                aria-label={rowOpens ? (t.containerId ? "Open container detail for " + t.label : "Open task details for " + t.label) : undefined}
                onClick={rowOpens ? go : undefined}
                onKeyDown={rowOpens ? (e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    go();
                  }
                } : undefined}>
              <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)" }}>
                {actions && openable
                    ? <button type="button" className="inst-link" onClick={go}>{t.label}</button>
                    : t.label}
                {!t.containerId && t.kind === "task" &&
                    <span className="inst-tag" title="No container exists yet — opens task inspect">task</span>}
              </th>
              <td data-label="Node"><span className="nodechip">{t.node}</span></td>
              <td data-label="State">
                <StatusBadge status={t.state} pulse={t.state === "running"} />
                {desiredDiff && <span className="desired-diff" title={"Desired state: " + t.desired}>→ {t.desired}</span>}
              </td>
              <td data-label="Health / error">
                {t.err ? <span className="mono err-text">{t.err}</span>
                    : t.exitCode != null ? <span className="mono">exit {t.exitCode}</span>
                        : t.health ? <span className="subtle" style={{ fontSize: "var(--text-caption)" }}>{t.health}</span>
                            : <span className="faint">—</span>}
              </td>
              <td data-label="Age" className="num">{t.age}</td>
              <td data-label="Digest" className="mono"
                  style={{ fontSize: "var(--text-caption)", color: "var(--fg-muted)" }}>{fmtDigest(t.digest)}</td>
              {actions && (
                  <td className="acts col-actions" data-label="Actions">
                    <Act icon="scroll-text" label="Logs" reason={offline} onClick={() => actions.onLogs && actions.onLogs(t)} />
                    <Act icon="terminal-square" label="Terminal" reason={reasonOf(t, "terminal")} onClick={() => actions.onTerminal && actions.onTerminal(t)} />
                    {INSTANCE_ACTS.map((a) => (
                        <Act key={a.key} icon={a.icon} label={a.one} danger={a.danger} reason={reasonOf(t, a.key)}
                             onClick={() => actions.onAct && actions.onAct(t, a.key)} />
                    ))}
                  </td>
              )}
            </tr>
        );
      })}
      </tbody>
    </table>
    </React.Fragment>
  );
}

/* Workload Detail — state-specific troubleshooting signals, most-urgent first.
   Returns [{ v, icon, title, body, action }] for <Signal>. */
function workloadSignals(w, { blocked, onOpenNode } = {}) {
  const signals = [];
  if (blocked) signals.push({
    v: "warn", icon: "wifi-off", title: "This workload runs on a node whose agent is unreachable.",
    body: <React.Fragment>Last contact <b>{w.lastSeen}</b>. The state below is last-known and may be stale — logs, terminal, restart, refresh, stop,
      and remove are unavailable until the agent reconnects. Read-only inventory stays visible.</React.Fragment>,
    action: <ActionBtn icon="server" label="View node" onClick={() => onOpenNode && onOpenNode(w.nodes[0])} />
  });
  if (w.status === "failed") signals.push({
    v: "danger", icon: "circle-x", title: "Workload is failed.",
    body: <React.Fragment>{w.health || "One or more tasks are not running."} Review the failed instances and the timeline below to diagnose without
      opening raw JSON.</React.Fragment>
  });
  if (w.status === "updating") signals.push({
    v: "info", icon: "loader", title: "Update in progress.",
    body: "A rolling task recreation is underway. Avoid triggering another restart or refresh until it settles — runtime mutating actions are paused below."
  });
  if (w.forensics && w.forensics.rollback) signals.push({
    v: w.forensics.rollbackPhase === "completed" ? "warn" : "danger", icon: "undo-2",
    title: "Rollback " + (w.forensics.rollbackPhase || "detected") + ".",
    body: w.forensics.updateMsg
  });
  if (w.update === "registry-auth") signals.push({
    v: "danger", icon: "lock", title: "Image check failed — registry authentication.",
    body: <React.Fragment>{w.registryError || "Couldn’t authenticate to the registry."} Runhold can’t determine whether an update exists, so the
      update state is shown as <b>registry auth failed</b> rather than a misleading “current”.</React.Fragment>
  });
  if (w.mode === "job" && w.status === "complete") signals.push({
    v: "info", icon: "square-check", title: "Job completed.",
    body: "This is a Swarm job (run-to-completion). Runhold will not automatically restart or update it; re-running is an explicit action."
  });
  if (w.noShell) signals.push({
    v: "info", icon: "terminal", title: "Distroless image — no interactive shell.",
    body: "Terminal cannot attach because the image ships no shell (distroless). This is expected, not a Runhold failure."
  });
  if (w.logsAvailable === false) signals.push({
    v: "warn", icon: "file-x", title: "Unsupported logging driver.",
    body: <React.Fragment>The <span className="mono">{w.logDriver}</span> driver doesn’t expose logs to the Docker API. Opening Logs explains this
      rather than showing an empty stream.</React.Fragment>
  });
  return signals;
}

/* Container Detail — the ownership-aware action note plus state signals
   (most-urgent first). Returns { ownNote, signals } of { v, icon, title, body, action }. */
function containerSignals(c, { owner, node, parent, offline, degraded, onOpenNode, onOpenWorkload } = {}) {
  // Ownership-aware action note (actions-and-edge-cases.md § Ownership-aware).
  const ownNote = owner === "Swarm"
      ? {
        v: "warn",
        icon: "git-branch",
        title: "Swarm-managed container.",
        body: <React.Fragment>Restart / stop / remove on a single task is usually <b>not</b> the right action — Swarm will recreate it to reconcile
          the service. Prefer the service-level action on the parent workload.</React.Fragment>,
        action: parent && <ActionBtn icon="boxes" label={"Open " + c.workload} onClick={() => onOpenWorkload(c.workload)} />
      }
      : owner === "Compose"
          ? {
            v: "info",
            icon: "layers",
            title: "Compose-managed container.",
            body: <React.Fragment>Direct restart / stop / remove is acceptable, but Compose / IaC may recreate this container on the next apply. Your
              declared definition is untouched.</React.Fragment>
          }
          : {
            v: "info",
            icon: "box",
            title: "Standalone container.",
            body: "No Swarm or Compose ownership metadata — actions apply directly to this container and nothing reconciles it back."
          };

  // State signals (most-urgent first).
  const signals = [];
  if (offline) signals.push({
    v: "warn", icon: "wifi-off", title: "This node’s agent is unreachable.",
    body: <React.Fragment>Last contact <b>{node.lastSeen}</b>. The runtime state below is last-known and may be stale — logs, terminal, restart, stop,
      and remove are unavailable until <span className="mono">{c.node}</span> reconnects.</React.Fragment>,
    action: <ActionBtn icon="server" label="Open node" onClick={() => onOpenNode(c.node)} />
  });
  else if (degraded) signals.push({
    v: "warn", icon: "plug-zap", title: "Agent cannot reach the Docker daemon on this node.",
    body: "The agent is connected, but its local Docker daemon is unreachable, so the runtime state below is last-known and may be stale. Logs, terminal, restart, stop, and remove are unavailable until the daemon is reachable again."
  });
  if (c.state === "failed" || c.state === "exited") signals.push({
    v: "danger", icon: "circle-x", title: "Container " + (c.state === "exited" ? "exited" : "failed") + ".",
    body: <React.Fragment>{c.taskErr || "The container is no longer running."}{c.exitCode != null &&
        <React.Fragment> Exit code <b>{c.exitCode}</b>.</React.Fragment>}{c.finished &&
        <React.Fragment> Finished <b>{c.finished}</b>.</React.Fragment>} Parent workload context and the timeline are below.</React.Fragment>
  });
  if (c.state === "starting" || c.state === "created") signals.push({
    v: "info", icon: "loader", title: "Container is " + c.state + ".",
    body: "Logs, health, and terminal may not be available yet until it finishes starting."
  });
  if (c.desiredState && c.desiredState !== c.state && !(c.state === "running" && c.desiredState === "running"))
    signals.push({
      v: "info", icon: "git-compare-arrows", title: "Desired state differs from current.",
      body: <React.Fragment>Swarm wants this task <b>{c.desiredState}</b> but it is currently <b>{c.state}</b>. Reconciliation is in progress or
        blocked — check the parent service.</React.Fragment>
    });
  if (c.noShell) signals.push({
    v: "info", icon: "terminal", title: "Distroless image — no interactive shell.",
    body: "Terminal cannot attach because the image ships no shell. This is expected, not a Runhold failure."
  });
  if (c.logsAvailable === false) signals.push({
    v: "warn", icon: "file-x", title: "Unsupported logging driver.",
    body: <React.Fragment>The <span className="mono">{c.logDriver}</span> driver doesn’t expose logs to the Docker API. Opening Logs explains this
      rather than showing an empty stream.</React.Fragment>
  });
  return { ownNote, signals };
}

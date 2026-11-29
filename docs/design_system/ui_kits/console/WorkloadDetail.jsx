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

/* Workload Detail — the service/application-level view (workloads.md § Workload
   Detail). Redesigned as a single scrollable page: a sticky identity + action
   band, then state-specific troubleshooting signals, then grouped spec sections
   (Image & update · Identity · Placement · Runtime · Configuration · Instances ·
   Activity · Timeline). Layout/grouping is the design pass's; the product rules
   (observe-not-author, agent-offline safety, instances→Container Detail) are the
   spec's. */
const { useState: _useStateDet } = React;

function modeLabel(w) {
  if (w.mode === "job") return "Job (run-to-completion)";
  if (w.mode === "global") return "Global";
  return "Replicated";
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

/* Container-backed workloads (Compose, standalone) have no service spec: what Swarm reads off the
   service is read here off one instance, the first running one, and the section says which
   (workloads.md § Per-type section rendering). */
function representativeOf(w, data) {
  const cs = data.containers.filter((c) => c.workload === w.id);
  return cs.find((c) => c.state === "running") || cs[0] || null;
}

function ContainerIdentity({ w, rep, count, onCopy }) {
  const compose = w.type === "Compose";
  return (
      <React.Fragment>
        <KV rows={compose ? [
          { k: "Compose project", v: w.compose },
          { k: "Compose service", v: w.composeService || w.id },
          { k: "Instances", v: String(count) },
          { k: "Ownership", v: "Compose service" }
        ] : [
          { k: "Container name", v: rep ? rep.name || rep.id : w.id },
          { k: "Ownership", v: "Standalone container" }
        ]} />
        {rep && (
            <div className="wd-ids">
              <span className="k">Container ID</span>
              <CopyableId value={rep.fullId || rep.id} short={rep.shortId} onCopy={onCopy} what="container ID" />
            </div>
        )}
      </React.Fragment>
  );
}

function ContainerBackedSections({ w, rep }) {
  const c = rep || {};
  return (
      <React.Fragment>
        <div className="col-4">
          <Section icon="map-pin" title="Placement">
            <div className="wd-nodes">
              {w.nodes.length ? w.nodes.map((n) => <span key={n} className="nodechip">{n}</span>) : <span className="faint">—</span>}
            </div>
          </Section>
        </div>

        {/* CPU and memory are sampled per container by Container Detail, which the instance rows
            open; this section carries the instance's shape, not its load. */}
        <div className="col-8">
          <Section icon="cpu" title="Runtime resources">
            {rep && <p className="spec-note wd-from">From instance {c.name || c.id}. Other instances of this workload may differ.</p>}
            <div className="section-title">Published ports</div>
            <PortsTable ports={c.publishedPorts} />
            <div className="section-title">Networks</div>
            <NetworksTable networks={c.networks} />
            <div className="section-title">Mounts</div>
            <MountsTable mounts={c.mounts} />
          </Section>
        </div>

        <div className="col-6">
          <Section icon="tags" title="Configuration metadata">
            <div className="section-title">Labels</div>
            <ChipList items={c.labels} kind="label" empty="No labels." />
            <div className="section-title" style={{ marginTop: "var(--space-3-5)" }}>Environment variables <span
                className="faint">· values redacted</span></div>
            <ChipList items={c.envNames} redacted empty="No environment variables." />
          </Section>
        </div>

        {/* No Open logs here: logs are read from an instance, and the Instances section opens them
            against the container its row names. */}
        <div className="col-6">
          <Section icon="scroll-text" title="Logs support">
            <LogsSupport driver={c.logDriver} available={c.logsAvailable !== false} />
            <p className="spec-note">Logs for this workload are read from an instance — open them from a row in the Instances section.</p>
          </Section>
        </div>
      </React.Fragment>
  );
}

/* A release check that could not answer, in the words the console uses. */
const RELEASE_UNANSWERED = {
  "check-failed": "Release check failed — Runhold could not list this repository's tags, so it does not know whether a newer version exists.",
  "scheme-not-understood": "Version scheme not read — The running tag is not a version Runhold reads, so nothing was compared."
};

/* The server's sentence for why a digest refresh is unavailable (refreshBlockedReason), in its
   order: an offline agent first, then what the workload's kind allows. infra is the one Compose
   project no node is configured to refresh. */
function refreshUnavailableOf(w, instances) {
  if (w.stale) return "an agent backing this workload is offline";
  if (w.type === "Swarm") return null;
  if (w.type === "Standalone") return "digest refresh is not available for this workload type";
  if (w.compose === "infra") return "this node cannot refresh this Compose project";
  if (!instances.some((i) => i.state === "running")) return "this workload has no running instance to refresh";
  return null;
}

/* Image & update — why an image can or cannot update is first-class
   (workloads.md § Image and Update + actions-and-edge-cases § Update framing). */
function ImagePanel({ w, onRefresh, blocked, inFlight, refreshUnavailable }) {
  const U = UPDATE_BADGE[w.update];
  const digestPinned = w.update === "pinned" && w.pinKind === "digest";
  return (
      <div className="digest">
        <div className="digline"><span className="tag">Declared</span><span
            className="hash declared">{w.image && w.image !== "—" ? w.image : "— (no declared reference)"}</span></div>
        <div className="digline"><span className="tag">Running</span><span className="hash same">{w.running}</span></div>
        {w.remote && (w.update === "available") && (
            <div className="digline"><span className="tag">Remote</span><span className="arrow"><Icon name="arrow-right" size={14} /></span><span
                className="hash diff">{w.remote}</span></div>
        )}
        {/* A rollout under way is its own line: the update state keeps comparing the declared
            digest with the registry, whatever the tasks are doing. */}
        {w.status === "updating" && (
            <div className="digline"><span className="tag">Rollout</span><span className="hash declared">Rolling out</span></div>
        )}
        <div className="updnote">
          <div className="us"><UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} /></div>
          <div className="um">
            {digestPinned ? "Immutable digest-pinned image — there is no same-reference digest to refresh to. Change the pinned digest in your IaC to move it."
                : w.update === "registry-auth" ? (w.registryError || "Couldn’t authenticate to the registry to check for updates.")
                    : (U ? U.tip : "")}
          </div>
          {w.update === "major" && (
              <div className="rel-list">
                <span className="rel-chip">{w.major[1]} available — major upgrade needs an IaC change</span>
              </div>
          )}
          {/* Release detection — a newer published tag. Separate signal from the
            update outcome above, so it is stated separately (principles.md 2.4). A check that
            could not answer says so; nothing newer says nothing. */}
          {w.update !== "major" && hasNewRelease(w) ? (
              <div className="rel-list">
                <ReleaseBadge release={w.release} />
                <span className="faint" style={{ fontSize: "var(--text-micro)" }}>
              Upstream published {releaseLatest(w.release)} · running {w.release.runningTag || "—"} — informational; adopt it in your IaC.
            </span>
                {(w.release.candidates || []).length > 1 && (
                    <div className="rel-all">
                      <span className="faint" style={{ fontSize: "var(--text-micro)" }}>Newer releases visible (informational — adopt via IaC):</span>
                      {w.release.candidates.map((c) => <span key={c.tag} className="rel-chip">{c.kind === "major" ? c.tag + " major" : c.tag}</span>)}
                    </div>
                )}
              </div>
          ) : w.release && RELEASE_UNANSWERED[w.release.status] && (
              <div className="rel-list faint" style={{ fontSize: "var(--text-micro)" }}>{RELEASE_UNANSWERED[w.release.status]}</div>
          )}
        </div>
        {w.update === "available" && (
            <ActionBtn icon="refresh-cw" label="Refresh digest" primary onClick={() => onRefresh(w)}
                       disabled={blocked || inFlight}
                       reason={blocked ? "Agent offline — runtime actions disabled" : "Update in progress — let it settle first"} />
        )}
        {refreshUnavailable && <p className="spec-note">{refreshUnavailable}</p>}
      </div>
  );
}

/* Refresh outcome → what the chip's tooltip says it means. */
const REFRESH_OUTCOME_HINT = {
  applied: "Every instance is running the new digest.",
  skipped: "Nothing to do: the tag already resolves to what is deployed.",
  failed: "The refresh did not happen; the workload is unchanged."
};

/* One row per digest refresh run, newest first. Started is the browser's local date and time;
   a long failure detail is cut at 60 characters with the full text on hover. */
function RefreshHistoryTable({ runs }) {
  if (!runs || runs.length === 0) return <p className="rht-empty">No digest refresh runs recorded yet.</p>;
  const started = (t) => new Date(t.replace(" ", "T") + "Z").toLocaleString();
  const detail = (d) => !d ? "—" : d.length > 60 ? d.slice(0, 60) + "…" : d;
  return (
      <div className="rht-wrap">
        <table className="tbl flip rht-tbl">
          <thead>
          <tr>
            <th>Started</th>
            <th>Outcome</th>
            <th>Actor</th>
            <th>Old digest</th>
            <th>New digest</th>
            <th>Detail</th>
          </tr>
          </thead>
          <tbody>
          {runs.map((r) => (
              <tr key={r.t}>
                <td className="mono" data-label="Started">{started(r.t)}</td>
                <td data-label="Outcome">
                  <span className={"outcome-chip outcome--" + r.outcome} title={REFRESH_OUTCOME_HINT[r.outcome]}>{r.outcome}</span>
                </td>
                <td data-label="Actor">{r.actor}</td>
                <td className="mono dig" data-label="Old digest">{fmtDigest(r.oldDigest)}</td>
                <td className="mono dig" data-label="New digest">{fmtDigest(r.newDigest)}</td>
                <td data-label="Detail"><span className="faint" title={r.failureDetail}>{detail(r.failureDetail)}</span></td>
              </tr>
          ))}
          </tbody>
        </table>
      </div>
  );
}

function ForensicsPanel({ f, onCopy }) {
  const phase = f.rollbackPhase;
  return (
      <React.Fragment>
        {f.rollback && (
            <div className="badge-row" style={{ marginBottom: "var(--space-3-5)" }}>
              <ConditionBadge kind="rollback-detected" />
              {phase && <span className="typechip lg">rollback {phase}</span>}
            </div>
        )}
        <div className="forensic">
          <span className="k">Requested ref</span><span className="v mono">{f.declaredRef}</span>
          <span className="k">Resolved digest</span><span className="v mono">{f.resolvedDigest}</span>
          <span className="k">Previous spec</span><span className="v mono muted">{f.previousImage}</span>
          <span className="k">Update state</span>
          <span className="v" style={{ display: "flex", alignItems: "center", gap: "var(--space-2)" }}>
          <StatusBadge status={f.rollback ? (phase === "completed" ? "running" : "update-paused") : "updating"} /><span>{f.updateState}</span>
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
          Observability, not deployment authoring. Runhold surfaces the update/rollback record — it exposes no arbitrary service-update controls and
          does not change your IaC.
        </div>
      </React.Fragment>
  );
}

/* A container-backed workload's instances, with their own actions (workloads.md § Instances):
   each row acts on its one container, and "All instances" is a separate, confirmed run. The
   instance name opens Container Detail. */
function ContainerInstances({ w, instances, blocked, onOpenContainer, onOpenLogs, onOpenTerminal, onRestart, onStop, onRemove,
                              onRestartAll, onStopAll, onRemoveAll, containers }) {
  const ofRow = (t) => containers.find((c) => c.id === t.containerId) || {};
  const target = (c) => ({
    id: c.name || c.id, image: c.image, type: "Standalone", replicas: [1, 1], nodes: [c.node],
    logsAvailable: c.logsAvailable !== false, logDriver: c.logDriver, _container: c
  });
  const Act = ({ icon, label, danger, on, off }) => (
      <button type="button" className={"iact" + (danger ? " danger" : "")} disabled={!!off} title={off || label} aria-label={label}
              onClick={on}><Icon name={icon} size={14} /></button>
  );
  return (
      <Section icon="boxes" title="Instances" count={instances.length} pad={false}>
        <div className="allbar">
          <span className="allbar-label">All instances</span>
          <button type="button" className="allbtn" disabled={!instances.length} onClick={() => onRestartAll(w)}>Restart all</button>
          <button type="button" className="allbtn" disabled={!instances.length} onClick={() => onStopAll(w)}>Stop all</button>
          <button type="button" className="allbtn danger" disabled={!instances.length} onClick={() => onRemoveAll(w)}>Remove all</button>
        </div>
        <div className="tbl-wrap">
          <table className="tbl flip instances-tbl">
            <thead>
            <tr>
              <th>Instance</th>
              <th>Node</th>
              <th>State</th>
              <th>Health / error</th>
              <th className="num">Age</th>
              <th>Digest</th>
              <th className="col-actions acts-h">Actions</th>
            </tr>
            </thead>
            <tbody>
            {instances.map((t) => {
              const c = ofRow(t);
              const down = blocked ? "Agent offline — action unavailable" : null;
              const notRunning = t.state !== "running" ? "Container is not running" : null;
              return (
                  <tr key={t.label} className={blocked ? "row-stale" : undefined}>
                    <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)" }}>
                      <button type="button" className="inst-link" onClick={() => onOpenContainer(t.containerId)}>{t.label}</button>
                    </th>
                    <td data-label="Node"><span className="nodechip">{t.node}</span></td>
                    <td data-label="State">
                      <StatusBadge status={t.state} pulse={t.state === "running"} />
                      {blocked && <span className="stale-tag">stale</span>}
                    </td>
                    <td data-label="Health / error">
                      {t.err ? <span className="mono err-text">{t.err}</span>
                          : t.exitCode != null ? <span className="mono">exit {t.exitCode}</span>
                              : t.health && t.health !== "stale" ? <span className="subtle" style={{ fontSize: "var(--text-caption)" }}>{t.health}</span>
                                  : <span className="faint">—</span>}
                    </td>
                    <td data-label="Age" className="num">{t.age}</td>
                    <td data-label="Digest" className="mono"
                        style={{ fontSize: "var(--text-caption)", color: "var(--fg-muted)" }}>{fmtDigest(t.digest)}</td>
                    <td data-label="Actions" className="col-actions acts">
                      <Act icon="scroll-text" label="Logs" off={down} on={() => onOpenLogs(target(c))} />
                      <Act icon="terminal-square" label="Terminal" off={down || notRunning} on={() => onOpenTerminal(target(c))} />
                      <Act icon="rotate-ccw" label="Restart this instance" off={down} on={() => onRestart(c)} />
                      <Act icon="square" label="Stop this instance" off={down || notRunning} on={() => onStop(c)} />
                      <Act icon="trash-2" label="Remove this instance" danger off={down} on={() => onRemove(c)} />
                    </td>
                  </tr>
              );
            })}
            </tbody>
          </table>
        </div>
      </Section>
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
                          onCopy,
                          onOpenContainer,
                          onOpenTask,
                          onOpenNode,
                          onContainerRestart,
                          onContainerStop,
                          onContainerRemove
                        }) {
  const blocked = !!w.stale;                         // agent offline
  const inFlight = w.status === "updating" || w.status === "update-paused";
  const instances = instancesOf(w, data);
  const containerBacked = w.type !== "Swarm";
  const rep = containerBacked ? representativeOf(w, data) : null;
  const tl = data.timeline[w.id];
  // A container-backed workload's actions are recorded against the container they ran on, so its
  // instances' names count as its own.
  const instanceNames = data.containers.filter((c) => c.workload === w.id).map((c) => c.name || c.id);
  const acts = data.activity.filter((a) => a.target === w.id || (w.type !== "Swarm" && instanceNames.indexOf(a.target) >= 0)).slice(0, 5);

  // Refresh digest reason matrix (stays visible but greyed for any non-available outcome).
  // A paused rollout never completes on its own, so it says what has to happen to it.
  const pausedTip = (verb) => w.status !== "update-paused" ? null
      : w.forensics && w.forensics.rollbackPhase === "paused" ? "Rollback paused — resolve it before " + verb
          : "Update paused — resume or roll back the service before " + verb;
  const refreshTip = blocked ? "Agent offline — runtime actions disabled"
      : inFlight ? pausedTip("refreshing") || "Update in progress — let it settle before refreshing"
          : w.update === "current" ? "Already current — running the declared digest."
              : w.update === "pinned" ? (w.pinKind === "digest" ? "Immutable digest-pinned image — no same-reference refresh exists." : "Refresh disabled by policy — semver-pinned tag.")
                  : w.update === "monitor" ? "Monitor-only — Runhold will not act on this workload."
                      : w.update === "major" ? "A major upgrade needs an IaC change — digest refresh won’t adopt it."
                          : w.update === "registry-auth" ? "Can’t check — registry authentication failed."
                              : "Digest refresh is unavailable.";

  // State-specific troubleshooting signals, most-urgent first.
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

  const idRows = [
    { k: w.type === "Standalone" ? "Container name" : "Service name", v: w.id },
    w.type !== "Standalone" && {
      k: w.type === "Compose" ? "Compose service" : "Service ID",
      v: <CopyableId value={w.type === "Compose" ? w.composeService : w.serviceId} onCopy={onCopy}
                     what={w.type === "Compose" ? "Compose service" : "service ID"} />,
      mono: true
    },
    w.compose && { k: "Compose project", v: w.compose, mono: true },
    w.stack && { k: "Stack", v: w.stack, mono: true },
    w.labels && w.labels["runhold.group"] && { k: "Group", v: w.labels["runhold.group"], mono: true },
    {
      k: "Source",
      v: <span className="typechip">{typeLabel(w.type)}{w.type === "Swarm" ? " service" : w.type === "Compose" ? " service" : " container"}</span>
    },
    { k: "Created", v: w.created, mono: true }
  ];

  return (
      <div className="detail-page">
        {/* Sticky identity + action band */}
        <div className="detail-band">
          <button className="btn ghost sm" onClick={onBack} style={{ marginBottom: "var(--space-2)", paddingLeft: "var(--space-1-5)" }}>
            <Icon name="chevron-left" size={15} />Workloads
          </button>
          <div className="detail-head">
            <div className="dh-main">
              <h1>
                {w.id}
                <span className="typechip lg">{typeLabel(w.type)}</span>
              </h1>
              <div className="wl-substatus">
                <StatusBadge status={w.status} pulse={w.status === "running" || w.status === "updating"} />
                <HealthPill health={workloadHealth(w)} />
                <span className="faint">·</span>
                <span className="mono">{w.mode === "job" ? "job" : w.replicas[0] + "/" + w.replicas[1]}</span>
                <span className="faint">·</span>
                <span className="mono img">{w.image}</span>
                <UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} />
                {w.stale && <Stale since={w.lastSeen} />}
              </div>
              {w.flags && w.flags.length > 0 && (
                  <div className="badge-row" style={{ marginTop: "var(--space-2-5)" }}>{w.flags.map((b) => <ConditionBadge key={b} kind={b} />)}</div>
              )}
              {/* The runhold.description label, verbatim: prose beside the name it describes, so
                  it sits in the header rather than in a KV row (workloads.md § Header). */}
              {w.labels && w.labels["runhold.description"] && (
                  <p className="wl-description">{w.labels["runhold.description"]}</p>
              )}
            </div>
            {/* Canonical action bar: Logs / Terminal / Restart / Refresh digest / Inspect / ⋯ */}
            <DetailActionBar label={"Actions for " + w.id}>
              <ActionBtn icon="scroll-text" label="Logs" onClick={() => onOpenLogs(w)} disabled={blocked}
                         reason="Agent offline — log stream unavailable" />
              <ActionBtn icon="terminal-square" label="Terminal" onClick={() => onOpenTerminal(w)}
                         disabled={blocked || w.noShell || w.status === "complete" || w.status === "failed"}
                         reason={blocked ? "Agent offline — terminal unavailable" : w.noShell ? "Distroless image — no shell to attach" : "No running task to attach to"} />
              <ActionBtn icon="rotate-cw" label="Restart" onClick={() => onRestart(w)} disabled={blocked || inFlight}
                         reason={blocked ? "Agent offline — runtime actions disabled" : pausedTip("restarting") || "Update in progress — let it settle first"} />
              <ActionBtn icon="refresh-cw" label="Refresh digest" primary onClick={() => onRefresh(w)}
                         disabled={w.update !== "available" || blocked || inFlight} reason={refreshTip} />
              <button className="btn secondary" onClick={() => onInspect(w)}><Icon name="file-json" size={15} />Inspect</button>
              <OverflowMenu label={"More actions for " + w.id} btnClass="btn secondary icon" items={[
                {
                  icon: "copy",
                  label: "Copy " + (w.type === "Standalone" ? "container" : "service") + " name",
                  onClick: () => onCopy && onCopy(w.id, "name")
                },
                forceRefreshEligible(w) && {
                  icon: "refresh-cw",
                  label: "Force refresh against policy",
                  disabled: blocked,
                  hint: blocked ? "Agent offline" : undefined,
                  onClick: () => onForceRefresh && onForceRefresh(w)
                },
                (w.type === "Standalone" || w.type === "Compose") && {
                  icon: "square",
                  label: "Stop",
                  disabled: blocked,
                  hint: blocked ? "Agent offline" : undefined,
                  onClick: () => onStop && onStop(w)
                },
                { divider: true },
                {
                  icon: "trash-2",
                  label: w.type === "Swarm" ? "Remove service" : "Remove",
                  danger: true,
                  disabled: blocked,
                  hint: blocked ? "Agent offline — disabled" : undefined,
                  onClick: () => onMore(w)
                }
              ]} />
            </DetailActionBar>
          </div>
        </div>

        {/* State signals */}
        {signals.length > 0 && (
            <div className="signal-stack">
              {signals.map((s, i) => <Signal key={i} variant={s.v} icon={s.icon} title={s.title} action={s.action}>{s.body}</Signal>)}
            </div>
        )}

        {/* Spec sections */}
        <div className="wd-grid">
          <div className="col-8">
            <Section icon="layers" title="Image & update"
                     right={<UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} />}>
              <ImagePanel w={w} onRefresh={onRefresh} blocked={blocked} inFlight={inFlight}
                          refreshUnavailable={refreshUnavailableOf(w, instances)} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="id-card" title="Identity & ownership">
              {containerBacked ? <ContainerIdentity w={w} rep={rep} count={instances.length} onCopy={onCopy} /> : <KV rows={idRows} />}
            </Section>
          </div>

          {w.forensics && (
              <div className="col-12">
                <Section icon="undo-2" title="Update & rollback forensics">
                  <ForensicsPanel f={w.forensics} onCopy={onCopy} />
                </Section>
              </div>
          )}

          {/* Digest refresh history — Swarm only: a container-backed workload has no service whose
              runs could be listed, so the section is absent there rather than empty. */}
          {w.type === "Swarm" && (
              <div className="col-12">
                <Section icon="refresh-cw" title="Refresh history">
                  <RefreshHistoryTable runs={w.refreshHistory} />
                </Section>
              </div>
          )}

          {/* Placement, runtime, configuration and logs: a Swarm service reads them from its spec;
              a container-backed workload from one of its instances (workloads.md § Per-type section
              rendering). */}
          {containerBacked ? <ContainerBackedSections w={w} rep={rep} /> : (
              <React.Fragment>
              <div className="col-4">
                <Section icon="map-pin" title="Placement">
                  <KV rows={[
                    { k: "Mode", v: modeLabel(w) },
                    {
                      k: "Nodes",
                      v: <span className="nodechips">{w.nodes.map((n) => <button key={n} className="nodechip clickable"
                                                                                 onClick={() => onOpenNode && onOpenNode(n)}>{n}</button>)}</span>
                    },
                    { k: "Replicas", v: w.mode === "job" ? "run-to-completion" : w.replicas[0] + " / " + w.replicas[1], mono: w.mode !== "job" }
                  ]} />
                  {w.constraints && w.constraints.length > 0 && (
                      <div style={{ marginTop: "var(--space-3)" }}>
                        <div className="section-title">Placement constraints</div>
                        <div className="chiplist">{w.constraints.map((c) => <span key={c} className="speckip"><span
                            className="ck mono">{c}</span></span>)}</div>
                      </div>
                  )}
                </Section>
              </div>

              <div className="col-8">
                <Section icon="cpu" title="Runtime resources">
                  <div className="rt-summary">
                    <div className="rt-stat">
                      <div className="rk">CPU</div>
                      <div className="rv mono">{w.cpu ? (w.cpu * 100).toFixed(1) + "%" : "—"}</div>
                    </div>
                    <div className="rt-stat">
                      <div className="rk">Memory</div>
                      <div className="rv mono">{w.mem}</div>
                    </div>
                    <div className="rt-stat">
                      <div className="rk">Ports</div>
                      <div className="rv mono">{w.ports.length || "—"}</div>
                    </div>
                    <div className="rt-stat">
                      <div className="rk">Mounts</div>
                      <div className="rv mono">{w.mounts.length || "—"}</div>
                    </div>
                  </div>
                  <div className="rt-grid">
                    <div>
                      <div className="section-title">Published ports</div>
                      <PortsTable ports={w.ports} /></div>
                    <div>
                      <div className="section-title">Networks</div>
                      <NetworksTable networks={w.networks} /></div>
                    <div className="rt-wide">
                      <div className="section-title">Mounts</div>
                      <MountsTable mounts={w.mounts} /></div>
                  </div>
                  {!w.cpu && (
                      <div className="spec-note"><Icon name="info" size={13} />CPU / memory figures populate once the metrics endpoint reports for this
                        workload.</div>
                  )}
                </Section>
              </div>

              <div className="col-6">
                <Section icon="tags" title="Configuration metadata">
                  <div className="section-title">Labels</div>
                  <ChipList items={w.labels} kind="label" empty="No labels." />
                  <div className="section-title" style={{ marginTop: "var(--space-3-5)" }}>Environment variables <span
                      className="faint">· values redacted</span></div>
                  <ChipList items={w.envNames} redacted empty="No environment variables." />
                  {(w.configs.length > 0 || w.secrets.length > 0) && (
                      <React.Fragment>
                        <div className="section-title" style={{ marginTop: "var(--space-3-5)" }}>Configs &amp; secrets <span className="faint">· name / ID only</span>
                        </div>
                        <div className="chiplist">
                          {w.configs.map((c) => <span key={c} className="speckip"><Icon name="file-cog" size={12} /><span
                              className="ck mono">{c}</span></span>)}
                          {w.secrets.map((s) => <span key={s} className="speckip"><Icon name="key-round" size={12} /><span className="ck mono">{s}</span></span>)}
                        </div>
                      </React.Fragment>
                  )}
                </Section>
              </div>

              <div className="col-6">
                <Section icon="scroll-text" title="Logs support">
                  <LogsSupport driver={w.logDriver} available={w.logsAvailable !== false} onOpenLogs={() => onOpenLogs(w)} blocked={blocked} />
                </Section>
              </div>
              </React.Fragment>
          )}

          {/* Instances — compact, ≤6 columns; row opens Container Detail (or task inspect). A
              container-backed workload's rows carry their own actions. */}
          <div className="col-12">
            {containerBacked ? (
                <ContainerInstances w={w} instances={instances} blocked={blocked} containers={data.containers}
                                    onOpenContainer={onOpenContainer} onOpenLogs={onOpenLogs} onOpenTerminal={onOpenTerminal}
                                    onRestart={onContainerRestart} onStop={onContainerStop} onRemove={onContainerRemove}
                                    onRestartAll={onRestart} onStopAll={onStop} onRemoveAll={onMore} />
            ) : (
            <Section icon="boxes" title="Instances" count={instances.length} pad={false}
                     right={<span className="faint" style={{ fontSize: "var(--text-caption)" }}>open an instance for full runtime detail →</span>}>
              <div className="tbl-wrap">
                <table className="tbl flip instances-tbl">
                  <thead>
                  <tr>
                    <th>Instance</th>
                    <th>Node</th>
                    <th>State</th>
                    <th>Health / error</th>
                    <th className="num">Age</th>
                    <th>Digest</th>
                  </tr>
                  </thead>
                  <tbody>
                  {instances.map((t) => {
                    const openable = !!t.containerId || (t.kind === "task");
                    const go = () => t.containerId ? onOpenContainer(t.containerId) : onOpenTask && onOpenTask(w, t);
                    const desiredDiff = t.desired && t.desired !== t.state && !(t.state === "running" && t.desired === "running");
                    return (
                        <tr key={t.label} className={openable ? "rowlink" : ""} tabIndex={openable ? 0 : undefined}
                            role={openable ? "button" : undefined}
                            aria-label={openable ? (t.containerId ? "Open container detail for " + t.label : "Open task details for " + t.label) : undefined}
                            onClick={openable ? go : undefined}
                            onKeyDown={openable ? (e) => {
                              if (e.key === "Enter" || e.key === " ") {
                                e.preventDefault();
                                go();
                              }
                            } : undefined}>
                          <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)" }}>
                            {t.label}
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
                        </tr>
                    );
                  })}
                  </tbody>
                </table>
              </div>
            </Section>
            )}
          </div>

          <div className="col-6">
            <Section icon="history" title="Recent activity" right={<button className="dash-link" onClick={onBack && (() => {
            })} style={{ display: "none" }} />}>
              <LastAction acts={acts} />
              {acts.length > 0 ? (
                  <div className="act-mini">
                    {acts.map((a, i) => (
                        <div key={i} className="am-row">
                          <span className={"am-dot " + auditResultKind(a.result)} role="img"
                              title={auditResultLabel(a.result)} aria-label={auditResultLabel(a.result)} />
                          <span className="am-t mono">{actTime(a.t)}</span>
                          <span className="am-action mono">{a.action}</span>
                          <span className="am-detail subtle">{a.detail}</span>
                        </div>
                    ))}
                  </div>
              ) : (
                  <div className="spec-empty">No Runhold actions or audit entries for this workload yet.</div>
              )}
            </Section>
          </div>

          {/* The timeline is a service's merged feed; a container-backed workload has no service to
              read it from, so the section is absent there (workloads.md § Per-type section rendering). */}
          {!containerBacked && (
              <div className="col-6">
                <Section icon="git-commit-horizontal" title="Event timeline">
                  {tl ? (
                      <div className="timeline">
                        {tl.map((e, i) => (
                            <div key={i} className={"tl-row " + e.kind}>
                              <span className="tm">{actTime(e.t)}</span><span className="dot" />
                              <span className="tx">{e.text}{e.src && <span className="src">{e.src}</span>}</span>
                            </div>
                        ))}
                      </div>
                  ) : (
                      <div className="spec-empty">No Docker events, task changes, or notifications in this window.</div>
                  )}
                </Section>
              </div>
          )}
        </div>
      </div>
  );
}

Object.assign(window, { WorkloadDetail });

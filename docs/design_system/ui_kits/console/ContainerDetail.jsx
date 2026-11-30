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

/* Container Detail — the instance-level runtime/debug screen (containers.md §
   Container Detail). Single scrollable page that mirrors Workload Detail's
   structure one level down: a sticky identity + action band, ownership- and
   state-aware signals, then the full instance field set (identity · ownership ·
   node · runtime · timing · image · network · storage · process · limits ·
   metadata · logs support · siblings · activity).

   Product rules honoured: always links back to the parent workload when
   ownership can be derived; exposes sibling instances; actions are
   ownership-aware (Swarm task → discouraged, prefer service action; Compose →
   recreation hint; Standalone → direct); runtime actions disabled on an offline or
   degraded agent with read-only inventory still visible. */
const { useState: _useStateC } = React;

// The last healthcheck probes, read from the node only once opened (QA-133): the inventory has the
// status alone. The prototype makes them up from the status, as the demo does.
function HealthChecks({ health }) {
  const [open, setOpen] = _useStateC(false);
  const failing = health === "unhealthy";
  const probes = health === "starting" ? [] : [0, 1, 2].map((i) => ({
    exit: failing ? 1 : 0,
    end: "14:0" + (2 - i) + ":11",
    output: failing ? "curl: (7) Failed to connect to localhost port 8080: Connection refused" : "ok"
  }));
  return (
      <Section icon="heart-pulse" title="Health checks">
        <button type="button" className="link-btn" aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? "chevron-down" : "chevron-right"} size={14} />
          {open ? "Hide the probes" : "Show the last probes"}
        </button>
        {open && (probes.length === 0 ?
            <p className="faint" style={{ margin: "var(--space-3) 0 0" }}>No probe has run yet.</p> :
            <ol style={{ listStyle: "none", margin: "var(--space-3) 0 0", padding: 0, display: "flex", flexDirection: "column", gap: "var(--space-3)" }}>
              {probes.map((p, i) =>
                  <li key={i}>
                    <div style={{ display: "flex", gap: "var(--space-3)", fontSize: "var(--text-caption)" }}>
                      <span className="mono" style={{ color: p.exit === 0 ? "var(--ok-fg)" : "var(--danger-fg)" }}>exit {p.exit}</span>
                      <span className="mono faint">{p.end}</span>
                    </div>
                    <pre className="mono" style={{ margin: "var(--space-1-5) 0 0", padding: "var(--space-2) var(--space-2-5)", background: "var(--surface-1)", border: "1px solid var(--border-subtle)", borderRadius: "var(--radius-md)", fontSize: "var(--text-caption)", whiteSpace: "pre-wrap" }}>{p.output}</pre>
                  </li>)}
            </ol>)}
      </Section>);
}

/* Build the panel target for a container so Logs / Terminal / Inspect open
   scoped to this single instance (replicas [1,1] → no task selector). */
function containerDrawerTarget(c) {
  return {
    id: c.name || c.id, image: c.image, type: "Standalone",
    replicas: [1, 1], nodes: [c.node],
    logsAvailable: c.logsAvailable !== false, logDriver: c.logDriver,
    _container: c                                  // real container → container-shaped Inspect
  };
}

/* Live CPU and memory (containers.md Runtime status): the agent samples a running container
   on demand, so a stopped one reads "—". data.js only knows each workload's figures, so a
   replica gets an even share, against a fixed 2 GiB ceiling the fixtures stand in for. */
const MEM_UNIT_BYTES = { b: 1, kib: 1024, mib: 1024 ** 2, gib: 1024 ** 3, kb: 1e3, mb: 1e6, gb: 1e9 };
const DEMO_MEM_LIMIT_BYTES = 2 * 1024 ** 3;

function memBytesOf(s) {
  const m = /^([\d.]+)\s*([a-z]+)$/i.exec(String(s == null ? "" : s).trim());
  const unit = m && MEM_UNIT_BYTES[m[2].toLowerCase()];
  return unit ? Number(m[1]) * unit : null;
}

function decimalBytes(n) {
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1000, i = 0;
  while (v >= 1000 && i < units.length - 1) { v /= 1000; i++; }
  return v.toFixed(1) + " " + units[i];
}

function liveStats(c, parent) {
  if (c.state !== "running" || !parent) return { cpu: "—", mem: "—" };
  const share = Math.max((parent.replicas && parent.replicas[0]) || 1, 1);
  const mem = memBytesOf(parent.mem);
  return {
    cpu: (parent.cpu * 100 / share).toFixed(1) + "%",
    mem: mem == null ? "—" : decimalBytes(Math.round(mem / share)) + " / " + decimalBytes(DEMO_MEM_LIMIT_BYTES)
  };
}

function ContainerDetail({
                           container: c, data, onBack, onOpenWorkload, onOpenNode, onOpenContainer, onOpenTask,
                           onLogs, onTerminal, onInspect, onRestart, onStop, onRemove, onCopy
                         }) {
  const parent = data.workloads.find((w) => w.id === c.workload);
  const owner = ownerType(c.owner);                 // Swarm | Compose | Standalone
  const node = data.nodes.find((n) => n.id === c.node) || { agent: "online", lastSeen: "now", engine: c.engine };
  const offline = node.agent === "offline";
  const degraded = node.agent === "degraded";
  const blocked = offline || degraded;
  const blockedReason = offline ? "Agent offline" : "Docker daemon unreachable";
  const running = c.state === "running";
  const drawerTarget = containerDrawerTarget(c);
  const stats = liveStats(c, parent);

  // Sibling instances of the same parent workload (other containers + any Swarm
  // task that failed before a container existed).
  const siblings = [];
  data.containers.filter((x) => x.workload === c.workload).forEach((x) =>
      siblings.push({ id: x.id, label: x.name || x.id, state: x.state, node: x.node, kind: "container" }));
  if (owner === "Swarm" && data.tasks[c.workload]) {
    data.tasks[c.workload].filter((t) => !t.containerId).forEach((t) =>
        siblings.push({ id: t.slot, label: t.slot, state: t.state, node: t.node, kind: "task", containerId: null }));
  }

  const acts = data.activity.filter((a) => a.target === c.workload || a.target === c.slot || (c.name && a.target === c.name)).slice(0, 5);

  // Ownership-aware action note (actions-and-edge-cases.md § Ownership-aware).
  const ownNote = owner === "Swarm"
      ? {
        v: "warn",
        icon: "git-branch",
        title: "Swarm-managed container.",
        body: <React.Fragment>Restart / stop / remove on a single task is usually <b>not</b> the right action. A restart happens in place and the
          service is not reconciled; Swarm recreates a stopped or removed task. Prefer the service-level action on the parent workload.</React.Fragment>,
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
  const reading = containerReading(c);
  if (c.oomKilled) signals.push({
    v: "danger", icon: "circle-x", title: "Killed: out of memory.",
    body: "The kernel stopped this container's last run for exceeding its memory limit."
  });
  if (reading === "failed") signals.push({
    v: "danger", icon: "circle-x", title: "Container failed.",
    body: <React.Fragment>{c.taskErr || "The container is no longer running."}{c.exitCode != null &&
        <React.Fragment> Exit code <b>{c.exitCode}</b>.</React.Fragment>}{c.finished &&
        <React.Fragment> Finished <b>{c.finished}</b>.</React.Fragment>} Parent workload context and the timeline are below.</React.Fragment>
  });
  if (reading === "stopped") signals.push({
    v: "info", icon: "square", title: "Container stopped.",
    body: <React.Fragment>It ended with exit code <b>{c.exitCode}</b>, the way a deliberate stop ends a container. Not a failure.</React.Fragment>
  });
  if (reading === "replaced") signals.push({
    v: "info", icon: "arrow-left-right", title: "Task replaced.",
    body: "Swarm shut this task down to run a newer one in its place. Not a failure."
  });
  if (reading === "pending") signals.push({
    v: "info", icon: "loader", title: "Container is " + c.state + ".",
    body: "Logs, health, and terminal may not be available yet until it finishes starting."
  });
  /* Both sides in the task's own vocabulary: a task Swarm wants shut down has got there once it is
     in any terminal state, and the container's state never matches a task's desired state. */
  const taskState = c.taskState || (c.state === "exited" ? null : c.state);
  const terminal = ["complete", "failed", "shutdown", "rejected", "orphaned", "remove"];
  if (c.desiredState && taskState && c.desiredState !== taskState &&
      !((c.desiredState === "shutdown" || c.desiredState === "remove") && terminal.includes(taskState)))
    signals.push({
      v: "info", icon: "git-compare-arrows", title: "Desired state differs from current.",
      body: <React.Fragment>Swarm wants this task <b>{c.desiredState}</b> but it is currently <b>{taskState}</b>. Reconciliation is in progress or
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

  const backLabel = parent ? c.workload : "Containers";

  return (
      <div className="detail-page">
        <div className="detail-band">
          <div className="crumbs">
            <button className="btn ghost sm" onClick={() => onBack()} style={{ paddingLeft: "var(--space-1-5)" }}>
              <Icon name="chevron-left" size={15} />Containers
            </button>
            {parent && (
                <React.Fragment>
                  <span className="crumb-sep">/</span>
                  <button className="btn ghost sm crumb-parent" onClick={() => onOpenWorkload(c.workload)}>
                    <Icon name="boxes" size={14} />
                    {c.composeProject && <span className="crumb-project">{c.composeProject} <span className="crumb-project-sep">/</span></span>}
                    {c.workload}
                  </button>
                </React.Fragment>
            )}
          </div>
          <div className="detail-head">
            <div className="dh-main">
              <h1 className="mono ctr-title">
                {c.name || c.id}
                <span className="typechip lg">{owner}{owner === "Swarm" ? " task" : " container"}</span>
              </h1>
              <div className="wl-substatus">
                <StatusBadge status={containerReading(c)} pulse={running} />
                {c.health && c.health !== "stale" &&
                    <span className={"health-pill " + (c.health === "healthy" ? "ok" : c.health === "starting" ? "info" : "warn")}><Icon
                        name={c.health === "healthy" ? "heart-pulse" : "loader"} size={12} />{c.health}</span>}
                <span className="faint">·</span>
                <CopyableId value={c.fullId} short={c.shortId} onCopy={onCopy} what="container ID" />
                <span className="faint">·</span>
                <button className="nodechip clickable" onClick={() => onOpenNode(c.node)}>{c.node}</button>
                <AgentPill status={node.agent} pulse={node.agent === "online"} />
                {(offline || c.health === "stale") && <Stale since={node.lastSeen} />}
              </div>
            </div>
            {/* Canonical container action bar: Logs / Terminal / Restart / Stop / Inspect / Remove + open parent / node */}
            <DetailActionBar label={"Actions for " + (c.name || c.id)}>
              <ActionBtn icon="scroll-text" label="Logs" onClick={() => onLogs(drawerTarget)} disabled={blocked}
                         reason={blockedReason + " — log stream unavailable"} />
              <ActionBtn icon="terminal-square" label="Terminal" onClick={() => onTerminal(drawerTarget)}
                         disabled={blocked || !running || c.noShell}
                         reason={blocked ? blockedReason + " — terminal unavailable" : c.noShell ? "Distroless image — no shell to attach" : "Container is not running"} />
              <ActionBtn icon="rotate-cw" label="Restart" onClick={() => onRestart(c)} disabled={blocked}
                         reason={blockedReason + " — runtime actions disabled"} />
              <ActionBtn icon="square" label="Stop" onClick={() => onStop(c)} disabled={blocked || !running}
                         reason={blocked ? blockedReason + " — runtime actions disabled" : "Container is not running"} />
              <button className="btn secondary" onClick={() => onInspect(drawerTarget)}><Icon name="file-json" size={15} />Inspect</button>
              <OverflowMenu label={"More actions for " + (c.name || c.id)} btnClass="btn secondary icon" items={[
                { icon: "copy", label: "Copy container ID", onClick: () => onCopy && onCopy(c.fullId, "container ID") },
                parent && { icon: "boxes", label: "Open parent workload", onClick: () => onOpenWorkload(c.workload) },
                { icon: "server", label: "Open node", onClick: () => onOpenNode(c.node) },
                { divider: true },
                {
                  icon: "trash-2",
                  label: "Remove container",
                  danger: true,
                  disabled: blocked,
                  hint: blocked ? blockedReason + " — disabled" : undefined,
                  onClick: () => onRemove(c)
                }
              ]} />
            </DetailActionBar>
          </div>
        </div>

        <div className="signal-stack">
          <Signal variant={ownNote.v} icon={ownNote.icon} title={ownNote.title} action={ownNote.action}>{ownNote.body}</Signal>
          {signals.map((s, i) => <Signal key={i} variant={s.v} icon={s.icon} title={s.title} action={s.action}>{s.body}</Signal>)}
        </div>

        <div className="wd-grid">
          <div className="col-4">
            <Section icon="id-card" title="Identity">
              <KV rows={[
                { k: "Name", v: c.name || c.id, mono: true },
                { k: "Short ID", v: <CopyableId value={c.fullId} short={c.shortId} onCopy={onCopy} what="container ID" />, mono: true },
                {
                  k: "Full ID",
                  v: <CopyableId value={c.fullId} short={c.fullId.slice(0, 24) + "…"} onCopy={onCopy} what="full container ID" />,
                  mono: true
                }
              ]} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="git-branch" title="Ownership / source">
              <KV rows={[
                { k: "Owner", v: <span className="typechip">{owner}</span> },
                parent && {
                  k: "Parent workload",
                  v: <button className="link-btn" onClick={() => onOpenWorkload(c.workload)}>{c.workload}<Icon name="arrow-up-right" size={13} />
                  </button>
                },
                owner === "Swarm" && { k: "Task ID", v: <CopyableId value={c.taskId} onCopy={onCopy} what="task ID" />, mono: true },
                owner === "Swarm" && { k: "Slot", v: c.slot, mono: true },
                owner === "Compose" && { k: "Compose project", v: c.composeProject, mono: true },
                owner === "Compose" && { k: "Compose service", v: c.composeService, mono: true }
              ]} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="server" title="Node context">
              <KV rows={[
                {
                  k: "Node",
                  v: <button className="link-btn" onClick={() => onOpenNode(c.node)}>{c.node}<Icon name="arrow-up-right" size={13} /></button>
                },
                { k: "Agent", v: <AgentPill status={node.agent} pulse={node.agent === "online"} /> },
                { k: "Last contact", v: node.lastSeen, mono: true },
                { k: "Docker engine", v: c.engine || node.engine, mono: true }
              ]} />
            </Section>
          </div>

          <div className="col-6">
            <Section icon="activity" title="Runtime status">
              <KV rows={[
                { k: "State", v: <StatusBadge status={containerReading(c)} pulse={running} /> },
                { k: "Health", v: c.health || "—" },
                { k: "Restart count", v: String(c.restartCount), mono: true },
                owner === "Swarm" && { k: "Desired state", v: c.desiredState, mono: true },
                owner === "Swarm" && { k: "Current state", v: c.state, mono: true },
                c.exitCode != null && { k: "Exit code", v: String(c.exitCode), mono: true, muted: c.exitCode === 0 },
                c.taskErr && { k: "Task error", v: <span className="err-text mono">{c.taskErr}</span> },
                { k: "CPU", v: stats.cpu, mono: true },
                { k: "Memory", v: stats.mem, mono: true }
              ]} />
            </Section>
          </div>
          <div className="col-6">
            <Section icon="clock" title="Timing">
              <KV rows={[
                { k: "Created", v: c.created, mono: true },
                { k: "Started", v: c.started, mono: true },
                { k: c.finished ? "Finished" : "Uptime", v: c.finished || c.since, mono: true }
              ]} />
            </Section>
          </div>
          {c.health && c.health !== "stale" &&
              <div className="col-6"><HealthChecks health={c.health} /></div>}

          <div className="col-6">
            <Section icon="layers" title="Image">
              <KV rows={[
                { k: "Reference", v: c.image, mono: true },
                { k: "Image ID", v: c.imageId, mono: true },
                { k: "Platform", v: c.platform, mono: true }
              ]} />
              {c.repoDigests && c.repoDigests.length > 0 && (
                  <div style={{ marginTop: "var(--space-3)" }}>
                    <div className="section-title">Repo digests</div>
                    <div className="chiplist">{c.repoDigests.map((d) => <span key={d} className="speckip"><span
                        className="ck mono">{d}</span></span>)}</div>
                  </div>
              )}
            </Section>
          </div>
          <div className="col-6">
            <Section icon="network" title="Network">
              <div className="section-title">Networks</div>
              <NetworksTable networks={c.networks} />
              {c.exposedPorts && c.exposedPorts.length > 0 && (
                  <React.Fragment>
                    <div className="section-title" style={{ marginTop: "var(--space-3)" }}>Exposed ports</div>
                    <div className="chiplist">{c.exposedPorts.map((p) => <span key={p} className="speckip"><span
                        className="ck mono">{p}</span></span>)}</div>
                  </React.Fragment>
              )}
              <div className="section-title" style={{ marginTop: "var(--space-3)" }}>Published bindings</div>
              <PortsTable ports={c.publishedPorts} />
            </Section>
          </div>

          <div className="col-6">
            <Section icon="hard-drive" title="Storage">
              <MountsTable mounts={c.mounts} />
            </Section>
          </div>
          <div className="col-6">
            <Section icon="square-terminal" title="Process">
              <KV rows={[
                { k: "Entrypoint", v: c.entrypoint, mono: true },
                { k: "Command", v: c.command, mono: true },
                { k: "Working dir", v: c.workdir, mono: true }
              ]} />
            </Section>
          </div>

          <div className="col-4">
            <Section icon="gauge" title="Resource limits">
              <KV rows={[
                { k: "CPU limit", v: c.cpuLimit, mono: true },
                { k: "Memory limit", v: c.memLimit, mono: true },
                { k: "CPU reservation", v: c.cpuReservation, mono: true },
                { k: "Mem reservation", v: c.memReservation, mono: true }
              ]} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="scroll-text" title="Logs support">
              <LogsSupport driver={c.logDriver} available={c.logsAvailable !== false} onOpenLogs={() => onLogs(drawerTarget)} blocked={blocked} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="copy" title="Sibling instances" count={siblings.length}>
              <SiblingList siblings={siblings} currentId={c.id} onOpen={onOpenContainer}
                           onOpenTask={(s) => onOpenTask && onOpenTask(parent, s)} />
            </Section>
          </div>

          <div className="col-6">
            <Section icon="tags" title="Metadata">
              <div className="section-title">Labels</div>
              <ChipList items={c.labels} kind="label" empty="No labels." />
              <div className="section-title" style={{ marginTop: "var(--space-3-5)" }}>Environment variables <span
                  className="faint">· values redacted</span></div>
              <ChipList items={c.envNames} redacted empty="No environment variables." />
            </Section>
          </div>
          <div className="col-6">
            <Section icon="history" title="Recent activity">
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
                  <div className="spec-empty">No container/task events or Runhold actions recorded for this instance yet.</div>
              )}
            </Section>
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { ContainerDetail });

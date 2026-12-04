/* Runhold Design System — confirmation copy.
   The <ConfirmModal> config for each confirmable action, first written in
   the console's App.jsx. Each builder returns the config without its
   onConfirm; the console spreads it and adds the handler:
     setConfirm({ ...refreshDigestDialog(w), onConfirm: () => … })
   One source for the copy, so the spec cards and the product can't disagree. */

const SCOPE_RUNHOLD = "Runhold-side change — your Compose files, IaC and running workloads are not touched.";

/* What owns a container — drives ownership-aware copy (actions-and-edge-cases.md
   § Ownership-aware): Swarm recreates, Compose may recreate, standalone applies directly. */
function containerOwner(c) {
  return (c.owner || "").indexOf("Swarm") === 0 ? "Swarm" : (c.owner || "").indexOf("Compose") === 0 ? "Compose" : "Standalone";
}
function recreateLine(c) {
  const o = containerOwner(c);
  return o === "Swarm" ? "Swarm will immediately reconcile the service and recreate this task."
      : o === "Compose" ? "Compose / IaC may recreate this container on the next apply."
          : "Nothing reconciles a standalone container — the action applies directly.";
}

function refreshDigestDialog(w) {
  return {
    kind: "primary", icon: "refresh-cw", preflight: true, title: `Refresh digest for ${w.id}?`,
    body: `The reference <b>${w.image}</b> resolves to a newer digest. This is a same-reference digest refresh, <b>not</b> a version upgrade.`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: { ref: w.image, from: fmtDigest(w.running), to: fmtDigest(w.remote || w.declared) },
    willHappen: `Runhold pulls the new digest and performs a rolling restart of ${w.replicas[1]}/${w.replicas[1]} task(s).`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Refresh digest",
  };
}

function restartWorkloadDialog(w) {
  return {
    kind: "primary", icon: "rotate-cw", title: `Restart ${w.id}?`,
    body: `This will force a <b>rolling task recreation</b> using the existing service definition. It does not change the declared image, replicas, mounts, labels, or networks.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Restart",
  };
}

function removeWorkloadDialog(w) {
  return {
    kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${w.id}?`,
    usedBy: `${w.nodes.length} node(s) · ${w.replicas[1]} task(s)`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction || "active now",
    willHappen: w.type === "Swarm"
        ? "The service is removed and its tasks stop. Swarm will not recreate a removed service — but your IaC may recreate it on the next apply."
        : "The container is removed. Compose/IaC may recreate it on the next apply.",
    body: `Removing <b>${w.id}</b> affects running state. Review what depends on it before continuing.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove", confirmIcon: "trash-2",
  };
}

function deleteJobDialog(m) {
  return {
    kind: "danger", icon: "trash-2", title: `Delete job “${m.name}”?`,
    body: `The schedule is removed and future runs stop — <b>1 job</b> is deleted. This cannot be undone. Past runs and their audit entries are kept.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Delete job", confirmIcon: "trash-2",
  };
}

function revokeAgentDialog(a) {
  return {
    kind: "danger", icon: "key-round", wide: true, title: "Revoke this agent's credential?",
    body: `<b>${a.hostname}</b> will no longer be able to connect to this controller.`,
    steps: [
      "The agent's session ends immediately and its token stops working. Logs, terminals and node-local actions on that host become unavailable.",
      "What the agent last reported stays listed but stops being updated, so it ages like any other agent that has gone away.",
      "<b>Nothing on the host is changed.</b> Its containers and services keep running exactly as declared; only the controller's trust in what it reports is withdrawn.",
      "Enrolling the same hostname again reuses this agent and issues a new token, so its history stays attached.",
      "The revocation is recorded in the audit log."
    ],
    note: `<b>Node-scoped:</b> this revokes the credential held by <span class="mono">${a.hostname}</span> only. Other nodes' agents are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Revoke credential", confirmIcon: "key-round",
  };
}

function endSessionDialog(t) {
  return {
    kind: "danger", icon: "log-out", wide: true, title: "End this terminal session?",
    body: `Runhold stops managing <b>${t.owner}</b>'s session in <span class="mono">${t.container}</span> on <b>${t.node}</b> and asks its node agent to detach.`,
    steps: [
      "Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.",
      "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.",
      `The end is recorded in the audit log against you, and the session's own end is recorded against its owner, <b>${t.owner}</b>.`
    ],
    note: `<b>Session-scoped:</b> this ends session <span class="mono">${t.id}</span> only. Other sessions on <span class="mono">${t.container}</span> are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "End session", confirmIcon: "log-out",
  };
}

function removeResourceDialog(r) {
  return {
    kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${r.kind} “${r.name}”?`,
    usedBy: "no active consumers", protectedLabels: r.protected ? "runhold.prune.protect=true" : "—", lastSeen: "not in use",
    blocked: r.protected ? { protect: true, reason: "protected by runhold.prune.protect=true", remedy: "Remove the label in your IaC, or override it for this removal as an admin." } : undefined,
    override: r.protected ? { label: `Override the protect label and remove “${r.name}”`, detail: "Admin only · recorded in the audit log as prune.protect_override" } : undefined,
    willHappen: `The ${r.kind} is deleted. This cannot be undone.`,
    body: `Removing the ${r.kind} <b>${r.name}</b>. Runhold verified it has no active consumers.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove", confirmIcon: "trash-2",
  };
}

function restartContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "primary", icon: "rotate-cw", title: `Restart ${c.name || c.id}?`,
    body: o === "Swarm"
        ? `Swarm recreates the task to reconcile the service <b>${c.workload}</b>.`
        : o === "Compose"
            ? `This restarts the container directly. <b>Compose / IaC may recreate it</b> later, but your declared definition is unchanged.`
            : `This restarts the container directly. Nothing will reconcile it back — it is standalone.`,
    note: o === "Swarm" ? `<b>Usually not the right action.</b> Restart the service <b>${c.workload}</b> instead — it rolls every task in order.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Restart container",
  };
}

function stopContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "danger", icon: "square", preflight: true, title: `Stop ${c.name || c.id}?`,
    usedBy: `${c.workload} · node ${c.node}`,
    protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
    lastSeen: "running now",
    willHappen: o === "Swarm"
        ? "The task is stopped, then Swarm recreates it to keep the service at its desired replica count. Prefer a service-level action."
        : o === "Compose" ? "The container is stopped. Compose / IaC may recreate it on the next apply."
            : "The standalone container is stopped. It is not removed and can be started again.",
    body: o === "Swarm"
        ? `Stopping a task of <b>${c.workload}</b> halts this one container.`
        : `Stopping <b>${c.name || c.id}</b> halts the container.`,
    note: o === "Swarm" ? `<b>Discouraged.</b> Swarm recreates the task immediately to keep <b>${c.workload}</b> at its desired replica count. Scale or stop the service instead.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Stop", confirmIcon: "square",
  };
}

function removeContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${c.name || c.id}?`,
    usedBy: `${c.workload} · node ${c.node}`,
    protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
    lastSeen: c.state === "running" ? "running now" : (c.finished || "stopped"),
    willHappen: recreateLine(c),
    body: o === "Swarm"
        ? `Removing <b>${c.name || c.id}</b> deletes this task's container.`
        : `Removing <b>${c.name || c.id}</b> deletes the container.`,
    note: o === "Swarm" ? `<b>Rarely useful.</b> Swarm recreates the task immediately. Remove the service from Workload Detail if you mean to stop it permanently.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove", confirmIcon: "trash-2",
  };
}

function forceRefreshDialog(w) {
  return {
    kind: "danger", icon: "refresh-cw", preflight: true, title: `Force refresh ${w.id} against policy?`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.update === "pinned" ? "policy: pinned tag" : w.update === "monitor" ? "policy: monitor-only" : "policy: do-not-auto-update",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: { ref: w.image, from: fmtDigest(w.running || w.declared), to: fmtDigest(w.remote || w.running || w.declared) },
    willHappen: `Runhold pulls the latest digest and rolls ${w.replicas[1]}/${w.replicas[1]} task(s), overriding the policy for this run only.`,
    body: `<b>${w.id}</b> is governed by a policy that normally blocks automatic refresh. Forcing it overrides that policy <b>this one time</b>.`,
    note: "<b>This run only:</b> the standing policy is not changed — the next scheduled check behaves exactly as before.",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Force refresh", confirmIcon: "refresh-cw",
  };
}

function stopWorkloadDialog(w) {
  const compose = w.type === "Compose";
  return {
    kind: "danger", icon: "square", preflight: true, title: `Stop ${w.id}?`,
    usedBy: `${w.replicas[1]} container(s) on ${w.nodes.join(", ")}`,
    protectedLabels: compose ? "com.docker.compose.project" : "—",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    willHappen: compose
        ? "The backing container(s) are stopped. Compose / IaC may recreate them on the next apply."
        : "The standalone container is stopped. It is not removed and can be started again.",
    body: compose
        ? `Stopping <b>${w.id}</b> halts its container(s). <b>Compose / IaC may recreate</b> them later, but your declared definition is unchanged.`
        : `Stopping <b>${w.id}</b> halts the container. Nothing will reconcile it back — it is standalone.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Stop", confirmIcon: "square",
  };
}

function runPruneJobDialog(m) {
  return {
    kind: "danger", icon: "trash-2", preflight: true, title: `Run “${m.name}” now?`,
    usedBy: m.scope, protectedLabels: "running containers, named volumes, tagged images", lastSeen: "scheduled " + m.next,
    willHappen: "Stopped containers, dangling images, and build cache matching the policy are deleted on every reachable node. Deletion is permanent — this cannot be undone.",
    body: `Prune deletes runtime objects per the job policy (<b>until=${(m.policy && m.policy.until) || "168h"}</b>, <b>volumes=${String(!!(m.policy && m.policy.volumes))}</b>). Run a dry run first to see exactly what would be deleted.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run prune", confirmIcon: "trash-2",
  };
}

function runRefreshJobDialog(m) {
  return {
    kind: "primary", icon: "play", title: `Run “${m.name}” now?`,
    body: `Checks ${m.scope.toLowerCase()} and refreshes any whose declared reference resolves to a new digest — a <b>same-reference refresh</b>, never a version upgrade. Affected tasks are rolled.`,
    note: "Pinned and monitor-only workloads are skipped.",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run now", confirmIcon: "play",
  };
}

function nodePruneDialog(n) {
  return {
    kind: "danger", icon: "trash-2", preflight: true, title: `Run prune on ${n.id}?`,
    usedBy: `node ${n.id}`, protectedLabels: "running containers, named volumes", lastSeen: "agent " + n.lastSeen,
    willHappen: `Reclaims ${n.disk.reclaimable} — stopped containers, dangling images, build cache. Running resources are never touched.`,
    body: `Prune reclaims <b>${n.disk.reclaimable}</b> on <b>${n.id}</b>.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run prune", confirmIcon: "trash-2",
  };
}

/* Runtime panel → Terminal: end your own session on this task. */
function endOwnSessionDialog(task, node) {
  return {
    kind: "danger", icon: "log-out", wide: true, title: "End this terminal session?",
    body: `Runhold stops managing your session in <span class="mono">${task}</span> on <b>${node}</b> and asks its node agent to detach.`,
    steps: [
      "Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.",
      "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.",
      "The end is recorded in the audit log."
    ],
    note: `<b>Session-scoped:</b> this ends your session on <span class="mono">${task}</span> only. Other sessions are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "End session", confirmIcon: "log-out",
  };
}

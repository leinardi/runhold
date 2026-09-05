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

/* Overlays: confirmation modal, logs/terminal drawer, toasts */
const { useState: _useStateOv, useEffect: _useEffectOv, useRef: _useRefOv } = React;

function ConfirmModal({ config, onCancel, onConfirm }) {
  if (!config) return null;
  const c = config;
  _useEffectOv(() => {
    const h = (e) => {
      if (e.key === "Escape") onCancel();
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);
  return (
      <div className="modal-wrap">
        <div className="scrim" onClick={onCancel} />
        <div className="modal" role="dialog" aria-modal="true" aria-label={c.title}>
          <div className="mh">
            <div className={"mi " + (c.kind || "primary")}><Icon name={c.icon} size={19} /></div>
            <div>
              <div className="mt">{c.title}</div>
              <div className="md" dangerouslySetInnerHTML={{ __html: c.body }} />
            </div>
          </div>

          {/* Dangerous-action preflight block (actions-and-edge-cases.md):
            Used by / Protected labels / Last seen used / What will happen / Blocked. */}
          {c.preflight && (
              <div className="preflight">
                <div className="pf-row"><span className="pf-k">Used by</span><span className="pf-v">{c.usedBy}</span></div>
                <div className="pf-row"><span className="pf-k">Protected labels</span><span className="pf-v mono">{c.protectedLabels}</span></div>
                <div className="pf-row"><span className="pf-k">Last seen used</span><span className="pf-v">{c.lastSeen}</span></div>
                {/* Compact running → resolved diff (review 4.4) — reuses the forensics
                .digline/.hash vocabulary so “exactly what changes” is scannable. */}
                {c.diff ? (
                    <div className="pf-diff">
                      <div className="digline"><span className="tag">Running</span><span className="hash declared">{c.diff.from}</span></div>
                      <div className="digline"><span className="tag">Resolved</span><span className="arrow"><Icon name="arrow-right"
                                                                                                                  size={14} /></span><span
                          className="hash diff">{c.diff.to}</span></div>
                      {c.diff.ref && <div className="pf-diff-ref">reference <span className="mono">{c.diff.ref}</span> — unchanged</div>}
                    </div>
                ) : c.newDigest &&
                    <div className="pf-row"><span className="pf-k">New digest</span><span className="pf-v mono">{c.newDigest}</span></div>}
                <div className="pf-row"><span className="pf-k">What will happen</span><span className="pf-v">{c.willHappen}</span></div>
                <div className="pf-row"><span className="pf-k">Blocked?</span><span className="pf-v ok">No — allowed with confirmation</span></div>
              </div>
          )}

          {c.scope && (
              <div className="scope"><span className="ico"><Icon name="shield-check" size={14} /></span>{c.scope}</div>
          )}
          <div className="mf">
            <button className="btn secondary" onClick={onCancel}>Cancel</button>
            <button className={"btn " + (c.kind === "danger" ? "danger-solid" : "primary")} onClick={onConfirm} autoFocus>
              <Icon name={c.confirmIcon || c.icon} size={14} />{c.confirmLabel}
            </button>
          </div>
        </div>
      </div>
  );
}

/* Command palette (command-search.md). Destructive commands NEVER execute on
   Enter — they navigate to the same confirmation/preflight surface as the
   action-bar buttons. */
function CommandPalette({ data, onClose, onNav, onOpenWorkload, onOpenNode, onRestart, onRefresh, onRecheck, onRunPrune }) {
  const [q, setQ] = _useStateOv("");
  const [sel, setSel] = _useStateOv(0);
  const inputRef = _useRefOv(null);
  _useEffectOv(() => {
    inputRef.current && inputRef.current.focus();
  }, []);

  // Build candidate commands + navigable objects.
  const cmds = [];
  NAV.forEach((n) => cmds.push({ group: "Go to", icon: n.icon, label: "Go to " + n.label, run: () => onNav(n.id) }));
  cmds.push({ group: "Actions", icon: "refresh-cw", label: "Refresh images (re-check all)", run: () => onRecheck() });
  data.workloads.forEach((w) => {
    cmds.push({ group: "Workloads", icon: "box", label: w.id, hint: w.image, run: () => onOpenWorkload(w.id) });
    cmds.push({ group: "Actions", icon: "scroll-text", label: `${w.id} logs`, run: () => onOpenWorkload(w.id) });
    if (!w.stale) cmds.push({ group: "Actions", icon: "rotate-cw", label: `restart ${w.id}`, danger: true, run: () => onRestart(w) });
    if (w.update === "available") cmds.push({
      group: "Actions",
      icon: "refresh-cw",
      label: `refresh digest ${w.id}`,
      danger: true,
      run: () => onRefresh(w)
    });
  });
  data.nodes.forEach((n) => {
    cmds.push({ group: "Nodes", icon: "server", label: n.id, hint: n.addr, run: () => onOpenNode(n.id) });
    if (n.agent !== "offline") cmds.push({
      group: "Actions",
      icon: "trash-2",
      label: `prune preview ${n.id}`,
      danger: true,
      run: () => onRunPrune(n)
    });
  });

  const filtered = cmds.filter((c) => !q || c.label.toLowerCase().includes(q.toLowerCase()) || (c.hint || "").toLowerCase().includes(q.toLowerCase())).slice(0, 9);
  const groups = filtered.reduce((acc, c) => {
    (acc[c.group] = acc[c.group] || []).push(c);
    return acc;
  }, {});
  const flat = Object.values(groups).flat();
  const fire = (c) => {
    onClose();
    setTimeout(() => c.run(), 0);
  };

  const onKey = (e) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setSel((s) => Math.min(s + 1, flat.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setSel((s) => Math.max(s - 1, 0));
    } else if (e.key === "Enter" && flat[sel]) {
      e.preventDefault();
      fire(flat[sel]);
    }
  };

  let idx = -1;
  return (
      <div className="modal-wrap">
        <div className="scrim" onClick={onClose} />
        <div className="palette" role="combobox" aria-expanded="true" aria-haspopup="listbox">
          <div className="pal-input">
            <Icon name="search" size={17} className="faint" />
            <input ref={inputRef} value={q} onChange={(e) => {
              setQ(e.target.value);
              setSel(0);
            }} onKeyDown={onKey}
                   placeholder="Search workloads, nodes, resources · or type a command…" aria-label="Command palette" aria-controls="pal-list" />
            <span className="kbd">esc</span>
          </div>
          <div className="pal-list" id="pal-list" role="listbox">
            {flat.length === 0 && <div className="pal-empty">No matches for “{q}”</div>}
            {Object.entries(groups).map(([g, items]) => (
                <div key={g} className="pal-group">
                  <div className="pal-gh">{g}</div>
                  {items.map((c) => {
                    idx++;
                    const active = idx === sel;
                    return (
                        <button key={c.label} role="option" aria-selected={active}
                                className={"pal-item" + (active ? " active" : "")} onClick={() => fire(c)}>
                          <Icon name={c.icon} size={15} className="faint" />
                          <span className="pl">{c.label}</span>
                          {c.hint && <span className="ph mono">{c.hint}</span>}
                          {c.danger &&
                              <span className="pd" title="Opens a confirmation before running"><Icon name="shield-alert" size={13} />confirm</span>}
                        </button>
                    );
                  })}
                </div>
            ))}
          </div>
          <div className="pal-foot">
            <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
            <span><kbd>↵</kbd> select</span>
            <span className="faint">Destructive commands open a confirmation — they never run on Enter.</span>
          </div>
        </div>
      </div>
  );
}

function highlight(text, q) {
  if (!q) return text;
  const idx = text.toLowerCase().indexOf(q.toLowerCase());
  if (idx === -1) return text;
  return (
      <React.Fragment>
        {text.slice(0, idx)}
        <span className="hl">{text.slice(idx, idx + q.length)}</span>
        {text.slice(idx + q.length)}
      </React.Fragment>
  );
}

/* Tasks for a workload — same resolution the detail view uses, so Logs,
   Terminal and Inspect all agree on the instance list. */
function resolveTasks(w, data) {
  return (data.tasks && data.tasks[w.id]) || Array.from({ length: w.replicas[1] }, (_, i) => ({
    slot: w.id + "." + (i + 1),
    node: w.nodes[i % w.nodes.length],
    state: i < w.replicas[0] ? "running" : "failed",
    since: "—", digest: w.running || "—"
  }));
}

function LogsView({ service, data }) {
  const [q, setQ] = _useStateOv("");
  // Single "Live tail" control: streams new lines and sticks the view to the
  // bottom. Replaces the ambiguous Follow + Tail pair (review 4.3).
  const [live, setLive] = _useStateOv(true);
  const [limit, setLimit] = _useStateOv("1000");  // line cap retrieved
  const [showTs, setShowTs] = _useStateOv(true);  // display timestamps
  const [wrap, setWrap] = _useStateOv(false);     // wrap long lines
  // Time window retrieved — driven by the composed <RangePicker> DS component.
  // It owns its own draft/commit/validation; LogsView only stores the committed
  // result + a label for the stream header. Default = Last 15 minutes.
  const _shortDT = (d) => d ? new Date(d).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "—";
  const [rangeLabel, setRangeLabel] = _useStateOv("Last 15 minutes");
  const onRangeChange = (val, presetKey) => {
    if (!val || !val.from || !val.to) {
      setRangeLabel("All time");
      return;
    }
    const presetLabels = { "15m": "Last 15 minutes", "1h": "Last 1 hour", "6h": "Last 6 hours", "24h": "Last 24 hours", "7d": "Last 7 days" };
    setRangeLabel(presetKey && presetLabels[presetKey] ? presetLabels[presetKey] : `${_shortDT(val.from)} → ${_shortDT(val.to)}`);
  };
  // Logs are task-scoped — the same instance list the Terminal tab exposes, so
  // an operator can read the stream from one specific replica (review note).
  const tasks = resolveTasks(service, data);
  const [task, setTask] = _useStateOv((tasks[0] && tasks[0].slot) || service.id + ".1");

  if (service.logsAvailable === false) {
    return (
        <React.Fragment>
          <div className="logs-bar">
            <div className="logs-search"><Icon name="search" size={14} /><span>Search disabled</span></div>
          </div>
          <div className="term" style={{ alignItems: "center", justifyContent: "center", display: "flex" }}>
            <div className="empty" style={{ padding: "var(--space-10) var(--space-6)" }}>
              <div className="eg" style={{ color: "var(--warn-fg)", background: "var(--warn-bg)", borderColor: "var(--warn-border)" }}>
                <Icon name="file-x" size={20} />
              </div>
              <div className="et">Logs unavailable for this workload</div>
              <div className="em">
                The Docker logging driver is <span className="mono">{service.logDriver || "non-default"}</span>, which doesn’t expose container logs
                to the API.
                Historical logs may have been rotated or discarded. Switch the driver in your IaC to capture logs here.
              </div>
            </div>
          </div>
        </React.Fragment>
    );
  }

  const lines = data.logLines.filter((l) => !q || l.msg.toLowerCase().includes(q.toLowerCase()));
  return (
      <React.Fragment>
        <div className="logs-bar">
          {tasks.length > 1 && (
              <label className="logs-task">
                <span className="faint">task</span>
                <select value={task} onChange={(e) => setTask(e.target.value)} aria-label="Log source task">
                  {tasks.map((t) => <option key={t.slot} value={t.slot}>{t.slot}</option>)}
                </select>
              </label>
          )}
          <div className="logs-search">
            <Icon name="search" size={14} />
            <input placeholder="Filter log lines…" value={q} onChange={(e) => setQ(e.target.value)} />
            {q && <span className="faint mono" style={{ fontSize: "var(--text-micro)" }}>{lines.length} match</span>}
          </div>
          <button className={"toggle" + (live ? " on" : "")} onClick={() => setLive((v) => !v)} title="Stream new lines and stick to the bottom">
            <span className="led" />Live tail
          </button>
          <div className="logs-range">
            <RangePicker mode="datetime" align="end" defaultPreset="15m"
                         presets={["15m", "1h", "6h", "24h", "7d"]}
                         max={new Date()} minuteStep={1}
                         triggerClassName="logs-rangepick"
                         onChange={onRangeChange} />
          </div>
          {/* Timezone affordance (§7.4) — pasted excerpts stay unambiguous. */}
          <span className="tz-badge" title="Log timestamps are shown in UTC">UTC</span>
          <label className="logs-task" title="Line limit — how many entries to retrieve">
            <Icon name="list" size={13} className="faint" />
            <select value={limit} onChange={(e) => setLimit(e.target.value)} aria-label="Line limit">
              <option value="100">100 lines</option>
              <option value="500">500 lines</option>
              <option value="1000">1000 lines</option>
              <option value="5000">5000 lines</option>
              <option value="all">All available</option>
            </select>
          </label>
          <OverflowMenu label="Log display options" btnClass="btn ghost sm logs-ovf" size={16} items={[
            { icon: "clock", label: "Show timestamps", checked: showTs, keepOpen: true, onClick: () => setShowTs((v) => !v) },
            { icon: "wrap-text", label: "Wrap lines", checked: wrap, keepOpen: true, onClick: () => setWrap((v) => !v) },
            { divider: true },
            {
              icon: "download", label: "Download logs", onClick: () => {
              }
            }
          ]} />
        </div>
        <div className={"term" + (wrap ? " wrap" : "")}>
          {lines.length === 0 ? (
              <div className="ln"><span className="mg subtle">No lines match “{q}”.</span></div>
          ) : (
              <React.Fragment>
                <div className="ln"><span
                    className="mg subtle"># streaming {task} on {(tasks.find((t) => t.slot === task) || {}).node || service.nodes[0]} · {rangeLabel} · {limit === "all" ? "all lines" : limit + " line cap"}</span>
                </div>
                {lines.map((l, i) => (
                    <div className="ln" key={i}>
                      {showTs && <span className="ts">{l.t}</span>}
                      <span className={"lv " + l.lvl}>{l.lvl}</span>
                      <span className="mg">{highlight(l.msg, q)}</span>
                    </div>
                ))}
              </React.Fragment>
          )}
          {live && lines.length > 0 && (
              <div className="ln">{showTs && <span className="ts">{" "}</span>}<span className="lv" /><span className="mg"><span className="caret"
                                                                                                                                 style={{ display: "inline-block" }} /></span>
              </div>
          )}
        </div>
      </React.Fragment>
  );
}

function TerminalView({ service, data }) {
  const replicas = service.replicas[1];
  const [shell, setShell] = _useStateOv((data.shells && data.shells[0]) || "/bin/sh");
  const [task, setTask] = _useStateOv(service.id + ".1");
  const [ended, setEnded] = _useStateOv(false);
  const taskOpts = Array.from({ length: replicas }, (_, i) => service.id + "." + (i + 1));

  return (
      <React.Fragment>
        <div className="sess-bar">
          {replicas > 1 && (
              <label style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}>
                <span className="faint">task</span>
                <select value={task} onChange={(e) => setTask(e.target.value)}>
                  {taskOpts.map((t) => <option key={t} value={t}>{t}</option>)}
                </select>
              </label>
          )}
          <label style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}>
            <span className="faint">shell</span>
            <select value={shell} onChange={(e) => setShell(e.target.value)}>
              {(data.shells || ["/bin/sh"]).map((s) => <option key={s} value={s}>{s}</option>)}
            </select>
          </label>
          <span className="faint" style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}>
          <Icon name="clock" size={13} />idle timeout 30m · resumable
        </span>
          {/* Session recording disclosure at open — auditability principle (§7.3). */}
          <span className="faint" style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}
                title="Start, attach, detach and end are written to the Activity audit log">
          <Icon name="circle-dot" size={13} />session recorded to the audit log
        </span>
          {!ended ? (
              <span className="live"><span className="led" />session live</span>
          ) : (
              <span className="warn-fg" style={{ color: "var(--warn-fg)" }}>session closed</span>
          )}
          {/* "End session", never "kill": Runhold stops managing the session and asks the node
              agent to detach. Docker does not terminate an exec on detach, so no string here may
              claim the container process exited. */}
          <button className="btn danger sm end-session" onClick={() => setEnded(true)} disabled={ended}>
            <Icon name="square" size={13} />End session
          </button>
        </div>
        {ended ? (
            <div className="term" style={{ display: "flex", alignItems: "center", justifyContent: "center" }}>
              <div className="empty" style={{ padding: "var(--space-10) var(--space-6)" }}>
                <div className="eg"><Icon name="power-off" size={20} /></div>
                <div className="et">Session closed</div>
                <div className="em">Runhold stopped managing this session and asked the node agent to detach; start, attach, detach and end are
                  in the audit log. A shell exits on end-of-input, but a program still running in the foreground may keep running — Docker does
                  not terminate an exec on detach. Reopen the terminal to start a new session.
                </div>
                <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }} onClick={() => setEnded(false)}><Icon
                    name="terminal-square" size={14} />New session
                </button>
              </div>
            </div>
        ) : (
            <div className="term">
              <div className="ln"><span className="mg subtle"># attached to {task} on {service.nodes[0]} · {shell}</span></div>
              <div className="ln"><span className="mg"><span style={{ color: "var(--ok)" }}>operator@{task}</span>:/app$ ps aux</span></div>
              <div className="ln"><span className="mg subtle">PID  USER   %CPU  COMMAND</span></div>
              <div className="ln"><span className="mg subtle">1    root   0.4   /sbin/tini -- node server.js</span></div>
              <div className="ln"><span className="mg subtle">14   node   12.1  node server.js</span></div>
              <div className="ln"><span className="mg"><span style={{ color: "var(--ok)" }}>operator@{task}</span>:/app$ cat /etc/hostname</span>
              </div>
              <div className="ln"><span className="mg subtle">{task.replace(".", "-")}-9f2a1c</span></div>
              <div className="ln"><span className="mg"><span style={{ color: "var(--ok)" }}>operator@{task}</span>:/app$ <span className="caret"
                                                                                                                               style={{
                                                                                                                                 display: "inline-block",
                                                                                                                                 verticalAlign: "text-bottom"
                                                                                                                               }} /></span></div>
            </div>
        )}
      </React.Fragment>
  );
}

/* ---- Inspect (JSON) ----------------------------------------------------- */

/* Deterministic pseudo-IDs so the same object always inspects to the same
   digest/UUID across opens — these are mock fixtures, not live API reads. */
function _fnv(str) {
  let h = 0x811c9dc5;
  for (let i = 0; i < str.length; i++) {
    h ^= str.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}

function _hex(seed, len) {
  let h = _fnv(seed), out = "";
  while (out.length < len) {
    out += h.toString(16).padStart(8, "0");
    h = _fnv(out);
  }
  return out.slice(0, len);
}

function _uuid(seed) {
  const h = _hex(seed, 32);
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20, 32)}`;
}

function buildServiceInspect(w) {
  const standalone = w.type === "Standalone";
  const digest = w.running && w.running !== "—" ? w.running : w.declared;
  const labels = w.compose
      ? { "com.docker.compose.project": w.compose, "com.docker.stack.namespace": w.compose }
      : (w.type === "Swarm" ? { "com.docker.stack.namespace": w.id } : {});
  const obj = {
    ID: _uuid(w.id),
    Version: { Index: 1200 + (_fnv(w.id) % 800) },
    CreatedAt: "2026-05-31T13:46:02.118934201Z",
    UpdatedAt: w.lastAction && w.lastAction !== "—" ? "2026-06-03T14:01:11.402188340Z" : "2026-05-31T13:46:02.118934201Z",
    Spec: {
      Name: w.id,
      Labels: labels,
      TaskTemplate: {
        ContainerSpec: { Image: w.image + "@" + digest, Isolation: "default" },
        RestartPolicy: { Condition: "on-failure", Delay: 5000000000, MaxAttempts: 0 },
        Placement: { Constraints: w.nodes.map((n) => "node.hostname==" + n) },
        Runtime: "container", ForceUpdate: 0
      },
      Mode: standalone ? { Standalone: {} } : { Replicated: { Replicas: w.replicas[1] } },
      UpdateConfig: { Parallelism: 1, FailureAction: "rollback", Order: "stop-first" }
    },
    Endpoint: { Spec: { Mode: "vip" } },
    UpdateStatus: {
      State: w.forensics ? "rollback_completed" : (w.status === "failed" ? "paused" : "completed"),
      Message: w.forensics ? "rolled back to previous spec after task failures"
          : (w.status === "failed" ? "update paused due to failure" : "update completed")
    }
  };
  return obj;
}

/* Container-shaped inspect (docker container inspect) — used when Inspect is
   opened from Container Detail so the JSON matches the instance fields shown on
   the page, not a service/task object. */
function buildContainerInspect(c) {
  const running = c.state === "running";
  const netObj = {};
  (c.networks || []).forEach((n) => {
    netObj[n.name || n] = { IPAddress: n.ip || "", NetworkID: _hex((n.name || n) + c.id, 64) };
  });
  const portObj = {};
  (c.exposedPorts || []).forEach((p) => {
    const binding = (c.publishedPorts || []).find((b) => (b.target + "/" + b.proto) === p);
    portObj[p] = binding ? [{ HostIp: "0.0.0.0", HostPort: String(binding.published) }] : null;
  });
  return {
    Id: c.fullId,
    Created: (c.created || "").replace(" ", "T") + (c.created ? "Z" : ""),
    Name: "/" + (c.name || c.id),
    Image: c.imageId,
    State: {
      Status: c.state, Running: running, Paused: false, Restarting: c.state === "restarting",
      OOMKilled: /OOMKilled/i.test(c.taskErr || ""), Dead: false, Pid: running ? 14 : 0,
      ExitCode: c.exitCode == null ? 0 : c.exitCode, Error: c.taskErr || "",
      StartedAt: (c.started || "").replace(" ", "T") + (c.started ? "Z" : ""),
      FinishedAt: c.finished ? (c.finished.replace(" ", "T") + "Z") : "0001-01-01T00:00:00Z",
      Health: c.health ? { Status: c.health } : undefined
    },
    RestartCount: c.restartCount || 0,
    Platform: c.platform,
    Config: {
      Image: c.image, Entrypoint: c.entrypoint === "—" ? null : [c.entrypoint],
      Cmd: c.command === "—" ? null : c.command.split(" "), WorkingDir: c.workdir,
      Env: (c.envNames || []).map((n) => n + "=********"),
      Labels: c.labels || {}, ExposedPorts: (c.exposedPorts || []).reduce((o, p) => (o[p] = {}, o), {})
    },
    Image_RepoDigests: c.repoDigests || [],
    HostConfig: {
      LogConfig: { Type: c.logDriver || "json-file" },
      NanoCpus: c.cpuLimit && c.cpuLimit !== "—" ? Math.round(parseFloat(c.cpuLimit) * 1e9) : 0,
      Memory: c.memLimit || "—", RestartPolicy: { Name: "on-failure", MaximumRetryCount: 0 }
    },
    Mounts: (c.mounts || []).map((m) => ({ Type: m.type, Source: m.src, Destination: m.dest, RW: !m.ro, Mode: m.ro ? "ro" : "rw" })),
    NetworkSettings: { Ports: portObj, Networks: netObj }
  };
}

function buildTaskInspect(w, t, idx) {
  const failed = t.state === "failed";
  return {
    ID: _uuid(t.slot),
    Version: { Index: 1300 + idx },
    CreatedAt: "2026-05-31T13:46:02.200431900Z",
    UpdatedAt: failed ? "2026-06-03T14:00:11.880210400Z" : "2026-05-31T13:46:05.640771200Z",
    Slot: idx + 1,
    ServiceID: _uuid(w.id),
    NodeID: _uuid(t.node),
    Spec: {
      ContainerSpec: { Image: w.image + "@" + (t.digest && t.digest !== "—" ? t.digest : w.running) },
      RestartPolicy: { Condition: "on-failure", MaxAttempts: 0 }
    },
    Status: {
      Timestamp: failed ? "2026-06-03T14:00:11.870002100Z" : "2026-05-31T13:46:05.610884300Z",
      State: failed ? "failed" : "running",
      Message: failed ? "started" : "started",
      Err: failed ? (t.err || "task: non-zero exit (137)") : undefined,
      ContainerStatus: { ContainerID: _hex(t.slot, 64), PID: failed ? 0 : 14, ExitCode: failed ? 137 : 0 },
      PortStatus: {}
    },
    DesiredState: failed ? "shutdown" : "running",
    NodeHostname: t.node
  };
}

/* Syntax highlight a JSON string into theme-aware token spans. */
function highlightJSON(text) {
  const esc = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return esc.replace(/("(?:\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(?:true|false)\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+\-]?\d+)?)/g, (m) => {
    let cls = "j-num";
    if (/^"/.test(m)) cls = /:\s*$/.test(m) ? "j-key" : "j-str";
    else if (/true|false/.test(m)) cls = "j-bool";
    else if (/null/.test(m)) cls = "j-null";
    return "<span class=\"" + cls + "\">" + m + "</span>";
  });
}

function InspectView({ service, data }) {
  const w = service;
  const standalone = w.type === "Standalone";
  const tasks = resolveTasks(w, data);
  const targets = w._container
      ? [{ key: "container", label: "Container", obj: buildContainerInspect(w._container) }]
      : standalone
          ? [{ key: "service", label: "Container", obj: buildServiceInspect(w) }]
          : [{ key: "service", label: "Service", obj: buildServiceInspect(w) },
            ...tasks.map((t, i) => ({ key: t.slot, label: t.slot, obj: buildTaskInspect(w, t, i) }))];
  const [target, setTarget] = _useStateOv(targets[0].key);
  const [pretty, setPretty] = _useStateOv(true);
  const [copied, setCopied] = _useStateOv(false);
  const cur = targets.find((x) => x.key === target) || targets[0];
  const text = pretty ? JSON.stringify(cur.obj, null, 2) : JSON.stringify(cur.obj);

  const copy = () => {
    try {
      navigator.clipboard && navigator.clipboard.writeText(text);
    } catch (e) {
    }
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };

  return (
      <React.Fragment>
        <div className="logs-bar inspect-bar">
          <label className="logs-task">
            <span className="faint">inspect</span>
            <select value={target} onChange={(e) => setTarget(e.target.value)} aria-label="Inspect target">
              {targets.map((t) => <option key={t.key} value={t.key}>{t.label}</option>)}
            </select>
          </label>
          <div className="seg seg-sm" role="group" aria-label="JSON format">
            <button className={"seg-btn" + (pretty ? " on" : "")} aria-pressed={pretty} onClick={() => setPretty(true)}>Pretty</button>
            <button className={"seg-btn" + (!pretty ? " on" : "")} aria-pressed={!pretty} onClick={() => setPretty(false)}>Raw</button>
          </div>
          <button className="btn ghost sm" onClick={copy} style={{ marginLeft: "auto" }}>
            <Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy JSON"}
          </button>
        </div>
        <div className={"json-view" + (pretty ? "" : " raw")}>
          <pre dangerouslySetInnerHTML={{ __html: highlightJSON(text) }} />
        </div>
      </React.Fragment>
  );
}

function LogsDrawer({ panel, data, onClose }) {
  if (!panel) return null;
  const [tab, setTab] = _useStateOv(panel.mode || "logs");
  const [full, setFull] = _useStateOv(false);
  _useEffectOv(() => {
    setTab(panel.mode || "logs");
  }, [panel]);
  _useEffectOv(() => {
    const h = (e) => {
      if (e.key === "Escape") {
        if (full) {
          setFull(false);
        } else {
          onClose();
        }
      }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [full]);

  return (
      <React.Fragment>
        <div className="scrim" onClick={onClose} />
        <div className={"drawer" + (full ? " full" : "")} role="dialog" aria-modal="true">
          <div className="drawer-h">
            <Icon name={tab === "logs" ? "scroll-text" : tab === "terminal" ? "terminal-square" : "file-json"} size={17} className="subtle" />
            <div>
              <div className="t">{panel.service.id}</div>
              <div className="sub">{panel.service.image}</div>
            </div>
            <div style={{ marginLeft: "auto", display: "flex", gap: "var(--space-0-5)" }}>
              <button className={"tab" + (tab === "logs" ? " active" : "")} onClick={() => setTab("logs")} style={{ height: 32 }}>Logs</button>
              <button className={"tab" + (tab === "terminal" ? " active" : "")} onClick={() => setTab("terminal")} style={{ height: 32 }}>Terminal
              </button>
              <button className={"tab" + (tab === "inspect" ? " active" : "")} onClick={() => setTab("inspect")} style={{ height: 32 }}>Inspect
              </button>
              <button className="icon-btn" onClick={() => setFull((f) => !f)} title={full ? "Exit full screen" : "Full screen"}
                      aria-label={full ? "Exit full screen" : "Full screen"} aria-pressed={full} style={{ marginLeft: "var(--space-2)" }}><Icon
                  name={full ? "minimize-2" : "maximize-2"} size={15} /></button>
              <button className="icon-btn" onClick={onClose} aria-label="Close"><Icon name="x" size={16} /></button>
            </div>
          </div>

          {tab === "logs"
              ? <LogsView service={panel.service} data={data} />
              : tab === "terminal"
                  ? <TerminalView service={panel.service} data={data} />
                  : <InspectView service={panel.service} data={data} />}
        </div>
      </React.Fragment>
  );
}

function Toasts({ toasts, onDismiss }) {
  return (
      /* Polite live region — toast confirmations (incl. "Copied …") are announced
         to assistive tech, not just flashed visually (review 3.5). */
      <div className="toasts" role="status" aria-live="polite">
        {toasts.map((t) => (
            <div key={t.id} className={"toast " + (t.kind || "ok")}>
              <span className="i"><Icon name={t.icon || "circle-check"} size={16} /></span>
              <div style={{ flex: 1 }}>
                <div className="t">{t.title}</div>
                {t.msg && <div className="m" dangerouslySetInnerHTML={{ __html: t.msg }} />}
                {t.actions && (
                    <div style={{ display: "flex", gap: "var(--space-2)", marginTop: "var(--space-2-5)" }}>
                      {t.actions.map((a, i) => (
                          <button key={i} className={"btn sm " + (i === 0 ? "secondary" : "ghost")} onClick={() => {
                            a.onClick && a.onClick();
                            onDismiss(t.id);
                          }}>
                            {a.icon && <Icon name={a.icon} size={13} />}{a.label}
                          </button>
                      ))}
                    </div>
                )}
              </div>
              <button className="copybtn" onClick={() => onDismiss(t.id)} style={{ color: "var(--fg-faint)" }}><Icon name="x" size={14} /></button>
            </div>
        ))}
      </div>
  );
}

Object.assign(window, { ConfirmModal, CommandPalette, LogsDrawer, Toasts });

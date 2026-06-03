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
                {c.newDigest &&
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

function LogsView({ service, data }) {
  const [q, setQ] = _useStateOv("");
  // Single "Live tail" control: streams new lines and sticks the view to the
  // bottom. Replaces the ambiguous Follow + Tail pair (review 4.3).
  const [live, setLive] = _useStateOv(true);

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
          <div className="logs-search">
            <Icon name="search" size={14} />
            <input placeholder="Filter log lines…" value={q} onChange={(e) => setQ(e.target.value)} />
            {q && <span className="faint mono" style={{ fontSize: "var(--text-micro)" }}>{lines.length} match</span>}
          </div>
          <button className={"toggle" + (live ? " on" : "")} onClick={() => setLive((v) => !v)} title="Stream new lines and stick to the bottom">
            <span className="led" />Live tail
          </button>
          <span className="pick" style={{
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)",
            height: 28,
            padding: "0 var(--space-2-5)",
            border: "1px solid var(--border-default)",
            borderRadius: "var(--radius-md)",
            background: "var(--surface-2)",
            fontSize: "var(--text-caption)"
          }}>
          <Icon name="clock" size={13} />Last 15m
        </span>
          <button className="btn ghost sm"><Icon name="download" size={14} />Download</button>
        </div>
        <div className="term">
          {lines.length === 0 ? (
              <div className="ln"><span className="mg subtle">No lines match “{q}”.</span></div>
          ) : lines.map((l, i) => (
              <div className="ln" key={i}>
                <span className="ts">{l.t}</span>
                <span className={"lv " + l.lvl}>{l.lvl}</span>
                <span className="mg">{highlight(l.msg, q)}</span>
              </div>
          ))}
          {live && lines.length > 0 && (
              <div className="ln"><span className="ts">{" "}</span><span className="lv" /><span className="mg"><span className="caret"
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
  const [killed, setKilled] = _useStateOv(false);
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
          {!killed ? (
              <span className="live"><span className="led" />session live</span>
          ) : (
              <span className="warn-fg" style={{ color: "var(--warn-fg)" }}>session closed</span>
          )}
          <button className="btn danger sm kill" onClick={() => setKilled(true)} disabled={killed}>
            <Icon name="square" size={13} />Kill session
          </button>
        </div>
        {killed ? (
            <div className="term" style={{ display: "flex", alignItems: "center", justifyContent: "center" }}>
              <div className="empty" style={{ padding: "var(--space-10) var(--space-6)" }}>
                <div className="eg"><Icon name="power-off" size={20} /></div>
                <div className="et">Session closed</div>
                <div className="em">The PTY was terminated and recorded in the audit log (start, attach, close). Reopen the terminal to start a new
                  session.
                </div>
                <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }} onClick={() => setKilled(false)}><Icon
                    name="terminal-square" size={14} />New session
                </button>
              </div>
            </div>
        ) : (
            <React.Fragment>
              <div className="term">
                <div className="ln"><span className="mg subtle"># attached to {task} on {service.nodes[0]} · {shell}</span></div>
                <div className="ln"><span className="mg"><span style={{ color: "var(--ok)" }}>operator@{task}</span>:/app$ ps aux</span></div>
                <div className="ln"><span className="mg subtle">PID  USER   %CPU  COMMAND</span></div>
                <div className="ln"><span className="mg subtle">1    root   0.4   /sbin/tini -- node server.js</span></div>
                <div className="ln"><span className="mg subtle">14   node   12.1  node server.js</span></div>
                <div className="ln"><span className="mg"><span style={{ color: "var(--ok)" }}>operator@{task}</span>:/app$ cat /etc/hostname</span>
                </div>
                <div className="ln"><span className="mg subtle">{task.replace(".", "-")}-9f2a1c</span></div>
              </div>
              <div className="term-input">
                <span className="p">operator@{task}:/app$</span>
                <span className="caret" />
              </div>
            </React.Fragment>
        )}
      </React.Fragment>
  );
}

function LogsDrawer({ panel, data, onClose }) {
  if (!panel) return null;
  const [tab, setTab] = _useStateOv(panel.mode || "logs");
  _useEffectOv(() => {
    setTab(panel.mode || "logs");
  }, [panel]);
  _useEffectOv(() => {
    const h = (e) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);

  return (
      <React.Fragment>
        <div className="scrim" onClick={onClose} />
        <div className="drawer" role="dialog" aria-modal="true">
          <div className="drawer-h">
            <Icon name={tab === "logs" ? "scroll-text" : "terminal-square"} size={17} className="subtle" />
            <div>
              <div className="t">{panel.service.id}</div>
              <div className="sub">{panel.service.image}</div>
            </div>
            <div style={{ marginLeft: "auto", display: "flex", gap: "var(--space-0-5)" }}>
              <button className={"tab" + (tab === "logs" ? " active" : "")} onClick={() => setTab("logs")} style={{ height: 32 }}>Logs</button>
              <button className={"tab" + (tab === "terminal" ? " active" : "")} onClick={() => setTab("terminal")} style={{ height: 32 }}>Terminal
              </button>
              <button className="icon-btn" onClick={onClose} style={{ marginLeft: "var(--space-2)" }}><Icon name="x" size={16} /></button>
            </div>
          </div>

          {tab === "logs"
              ? <LogsView service={panel.service} data={data} />
              : <TerminalView service={panel.service} data={data} />}
        </div>
      </React.Fragment>
  );
}

function Toasts({ toasts, onDismiss }) {
  return (
      <div className="toasts">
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

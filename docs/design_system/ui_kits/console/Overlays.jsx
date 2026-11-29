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

/* Overlays: confirmation modal, bottom runtime panel (logs / terminal / inspect), toasts */
const { useState: _useStateOv, useEffect: _useEffectOv, useRef: _useRefOv } = React;

/* The canonical scope lines (layout.md § Alert dialogs · Copy), one per kind of
   target. Context that is specific to one action goes in the body or note, never here. */
const SCOPE_RUNTIME = "Runtime action — Runhold won't change your Compose files or IaC.";
const SCOPE_SWARM = "Runtime action — Runhold won't change your service definitions, stack files or IaC.";
const SCOPE_RUNHOLD = "Runhold-side change — your Compose files, IaC and running workloads are not touched.";

/* ConfirmModal — the ONE alert dialog. Variant follows from the config
   (components/layout.md § Alert dialogs):
     confirm       kind:"primary"                        reversible runtime action
     review        kind:"primary", preflight (+diff)      replaces runtime state, recommended path
     destroy       kind:"danger"                         Runhold-side deletion, no runtime blast radius
     preflight     kind:"danger", preflight              removes / replaces / halts runtime state
     consequences  kind:"danger", steps + note, wide     withdraws trust or ends a session
   States: blocked:{reason, remedy} (verdict = Yes, confirm unavailable) ·
   override:{label, detail} (admin switch that lifts a protect-label block) ·
   noteKind:"warn" (discouraged — steer to the better action).
   `icon` is the verb glyph; the confirm button repeats it. Danger dialogs
   take initial focus on Cancel so Enter never destroys. */
function ConfirmModal({ config, onCancel, onConfirm }) {
  if (!config) return null;
  const c = config;
  const danger = c.kind === "danger";
  const [overridden, setOverridden] = _useStateOv(false);
  const blocked = !!c.blocked && !(c.override && overridden);
  _useEffectOv(() => {
    /* Capture phase + stop: Esc belongs to the dialog only — the surface behind it
       (runtime panel, App shortcuts) must not also close (keyboard-shortcuts.md). */
    const h = (e) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onCancel();
      }
    };
    window.addEventListener("keydown", h, true);
    return () => window.removeEventListener("keydown", h, true);
  }, []);
  return (
      <div className="modal-wrap">
        <div className="scrim" onClick={onCancel} />
        <div className={"modal" + (c.wide ? " wide" : "")} role={danger ? "alertdialog" : "dialog"} aria-modal="true" aria-label={c.title}>
          <div className="mh">
            <div className={"mi " + (c.kind || "primary")}><Icon name={c.icon} size={19} /></div>
            <div>
              <h2 className="mt">{c.title}</h2>
              <div className="md" dangerouslySetInnerHTML={{ __html: c.body }} />
            </div>
          </div>

          {/* Dangerous-action preflight block (actions-and-edge-cases.md):
            Used by / Protected labels / Last seen used / What will happen / Blocked. */}
          {c.preflight && (
              <div className="preflight">
                <div className="pf-row"><span className="pf-k">Used by</span><span className="pf-v">{c.usedBy}</span></div>
                <div className="pf-row"><span className="pf-k">Protected labels</span><span className="pf-v mono">{c.protectedLabels}</span></div>
                {c.policy && <div className="pf-row"><span className="pf-k">Update policy</span><span className="pf-v">{c.policy}</span></div>}
                <div className="pf-row"><span className="pf-k">Last seen used</span><span className="pf-v">{c.lastSeen}</span></div>
                {/* Compact running → resolved diff (review 4.4) — reuses the forensics
                .digline/.hash vocabulary so “exactly what changes” is scannable. */}
                {c.diff ? (
                    <div className="pf-diff">
                      <div className="digline"><span className="tag">Running</span><span className="hash declared">{c.diff.from}</span></div>
                      <div className="digline"><span className="tag">Resolved<span className="arrow"><Icon name="arrow-right"
                                                                                                           size={14} /></span></span><span
                          className="hash diff">{c.diff.to}</span></div>
                      {c.diff.ref && <div className="pf-diff-ref">reference <span className="mono">{c.diff.ref}</span> — unchanged</div>}
                    </div>
                ) : c.newDigest &&
                    <div className="pf-row"><span className="pf-k">New digest</span><span className="pf-v mono">{c.newDigest}</span></div>}
                <div className="pf-row"><span className="pf-k">What will happen</span><span className="pf-v">{c.willHappen}</span></div>
                {c.blocked ? (
                    <div className={"pf-row" + (blocked ? " is-blocked" : "")}><span className="pf-k">Blocked?</span>
                      <span className={"pf-v " + (blocked ? "bad" : "ok")}>
                        {blocked ? "Yes — " + c.blocked.reason : "Overridden for this action — allowed with confirmation"}
                        {blocked && c.blocked.remedy && <span className="pf-remedy">{c.blocked.remedy}</span>}
                      </span></div>
                ) : (
                    <div className="pf-row"><span className="pf-k">Blocked?</span><span className="pf-v ok">No — allowed with confirmation</span>
                    </div>
                )}
                {c.blocked && c.override && (
                    <label className="pf-override">
                      <input type="checkbox" checked={overridden} onChange={(e) => setOverridden(e.target.checked)} />
                      <span><b>{c.override.label}</b><span className="pf-audit">{c.override.detail || "Admin only · recorded in the audit log"}</span></span>
                    </label>
                )}
              </div>
          )}

          {/* Consequence list — an ordered account of what changes (and what does
            not) for actions whose effect isn't one line, e.g. credential revocation. */}
          {c.steps && (
              <div className="md-steps">
                <div className="md-steps-k">{c.stepsTitle || "What will happen"}</div>
                <ul>{c.steps.map((s, i) => <li key={i} dangerouslySetInnerHTML={{ __html: s }} />)}</ul>
              </div>
          )}
          {c.note && (
              <div className={"md-note" + (c.noteKind === "warn" ? " warn" : "")}>
                <Icon name={c.noteKind === "warn" ? "triangle-alert" : "info"} size={14} /><span dangerouslySetInnerHTML={{ __html: c.note }} />
              </div>
          )}
          <div className="scope"><span className="ico"><Icon name="shield-check" size={14} /></span>{c.scope || SCOPE_RUNTIME}</div>
          <div className="mf">
            {blocked && <span className="mf-hint"
                              id="mf-why">{c.override ? "Blocked — an admin can override above." : "Blocked — resolve the verdict above to continue."}</span>}
            <button className="btn secondary" onClick={onCancel} autoFocus={danger}>Cancel</button>
            <button className={"btn " + (danger ? "danger-solid" : "primary")} autoFocus={!danger}
                    aria-disabled={blocked || undefined} aria-describedby={blocked ? "mf-why" : undefined}
                    onClick={() => {
                      if (!blocked) onConfirm();
                    }}>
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
  /* Views asked for by what is wrong ("show failed services"), each opening the list narrowed to it;
     the keywords are the words such a request is made of. */
  cmds.push({ group: "Go to", icon: "circle-x", label: "Show workloads that need attention",
    keywords: "failed failing services workloads unhealthy rolling back", run: () => onNav("workloads") });
  cmds.push({ group: "Go to", icon: "refresh-cw", label: "Show workloads with updates available",
    keywords: "update available outdated services digest refresh", run: () => onNav("workloads") });
  cmds.push({ group: "Go to", icon: "alert-triangle", label: "Show problems",
    keywords: "degraded replica deficit unhealthy restarting offline issues dashboard", run: () => onNav("dashboard") });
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
  /* In the spec's group order (command-search.md): entities before the actions on them, so an empty
     query's first page names things before it offers to change them. Array.sort is stable, so
     each group keeps its own order. */
  const GROUP_RANK = ["Go to", "Workloads", "Containers", "Nodes", "Resources", "Actions", "Recent events", "Maintenance"];
  cmds.sort((a, b) => GROUP_RANK.indexOf(a.group) - GROUP_RANK.indexOf(b.group));

  /* The query is read as words, in any order: every word must appear in the label, hint or
     keywords. An exact label, then a label prefix, ranks first; the nine kept stay in group order. */
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const phrase = words.join(" ");
  const rankOf = (c) => c.label.toLowerCase() === phrase ? 0 : c.label.toLowerCase().startsWith(phrase) ? 1 : 2;
  const filtered = cmds
      .map((c, i) => ({ c, i, hay: [c.label, c.hint || "", c.keywords || ""].join("\n").toLowerCase() }))
      .filter((e) => words.every((w) => e.hay.includes(w)))
      .sort((a, b) => (words.length ? rankOf(a.c) - rankOf(b.c) : 0) || a.i - b.i)
      .slice(0, 9)
      .sort((a, b) => a.i - b.i)
      .map((e) => e.c);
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
        {/* ARIA 1.2 combobox: the palette is a modal dialog, and its input is the combobox. */}
        <div className="palette" role="dialog" aria-modal="true" aria-label="Command palette">
          <div className="pal-input">
            <Icon name="search" size={17} className="faint" />
            <input ref={inputRef} value={q} onChange={(e) => {
              setQ(e.target.value);
              setSel(0);
            }} onKeyDown={onKey}
                   placeholder="Search workloads, nodes, resources · or type a command…" aria-label="Search commands"
                   role="combobox" aria-expanded="true" aria-haspopup="listbox" aria-controls="pal-list" />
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

/* ANSI SGR in a log message — the subset the fixtures use: the 16 colours, bold,
   dim and reset, with parameters applied in the order they are written. The
   console's own parser (web/src/lib/ansi.ts) holds the full contract: every
   other escape removed whole, extended colours mapped to the nearest of the 16. */
const ANSI_NAMES = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"];

function ansiSgrPattern() {
  return /\u001b\[([\d;]*)m/g;
}

/* The message as search and download see it: its text without escapes. */
function stripAnsi(msg) {
  return msg.replace(ansiSgrPattern(), "");
}

/* Runs of the stripped text, each with the .ansi* classes that style it. */
function ansiSegments(msg) {
  const segments = [];
  let fg = null, bg = null, bold = false, dim = false, last = 0, match;
  const push = (text) => {
    if (!text) return;
    const cls = ["ansi"];
    if (fg) cls.push("ansi-fg-" + fg);
    if (bg) cls.push("ansi-bg-" + bg);
    if (bold) cls.push("ansi-bold");
    if (dim) cls.push("ansi-dim");
    segments.push({ text, cls: cls.join(" ") });
  };
  const re = ansiSgrPattern();
  while ((match = re.exec(msg))) {
    push(msg.slice(last, match.index));
    last = re.lastIndex;
    match[1].split(";").forEach((param) => {
      const n = Number(param || 0);
      if (n === 0) { fg = null; bg = null; bold = false; dim = false; }
      else if (n === 1) bold = true;
      else if (n === 2) dim = true;
      else if (n === 22) { bold = false; dim = false; }
      else if (n >= 30 && n <= 37) fg = ANSI_NAMES[n - 30];
      else if (n === 39) fg = null;
      else if (n >= 40 && n <= 47) bg = ANSI_NAMES[n - 40];
      else if (n === 49) bg = null;
      else if (n >= 90 && n <= 97) fg = "bright-" + ANSI_NAMES[n - 90];
      else if (n >= 100 && n <= 107) bg = "bright-" + ANSI_NAMES[n - 100];
    });
  }
  push(msg.slice(last));
  return segments;
}

function highlight(text, q) {
  const needle = (q || "").trim().toLowerCase();
  if (!needle) return text;
  // Every match is marked, case-insensitively, as the Logs tab marks them.
  const lower = text.toLowerCase();
  const parts = [];
  let from = 0;
  for (let idx = lower.indexOf(needle); idx !== -1; idx = lower.indexOf(needle, idx + needle.length)) {
    parts.push(text.slice(from, idx), <mark key={idx} className="hl">{text.slice(idx, idx + needle.length)}</mark>);
    from = idx + needle.length;
  }
  if (parts.length === 0) return text;
  parts.push(text.slice(from));
  return <React.Fragment>{parts}</React.Fragment>;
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
  // Sort order: "asc" = oldest first (terminal-style, live lines append at the
  // bottom); "desc" = newest first (live lines arrive at the top).
  const [order, setOrder] = _useStateOv("asc");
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
  // "All tasks" (the default) is the service's aggregated stream, each line prefixed
  // with the task that wrote it; picking a task streams that task's container alone,
  // so an operator can read one specific replica (review note).
  const tasks = resolveTasks(service, data);
  const [task, setTask] = _useStateOv("all");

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

  const lines = data.logLines.filter((l) => !q || stripAnsi(l.msg).toLowerCase().includes(q.toLowerCase()));
  const desc = order === "desc";
  const shown = lines.slice().sort((a, b) => (desc ? -1 : 1) * String(a.t).localeCompare(String(b.t)));
  const liveCaret = live && lines.length > 0 && (
      <div className="ln">{showTs && <span className="ts">{" "}</span>}<span className="lv" /><span className="mg"><span className="caret"
                                                                                                                         style={{ display: "inline-block" }} /></span>
      </div>
  );
  return (
      <React.Fragment>
        <div className="logs-bar">
          {tasks.length > 1 && (
              <label className="logs-task">
                <span className="faint">task</span>
                <select value={task} onChange={(e) => setTask(e.target.value)} aria-label="Log source task">
                  <option value="all">All tasks</option>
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
          <button className="btn ghost sm logs-ovf" onClick={() => setOrder((o) => (o === "asc" ? "desc" : "asc"))}
                  aria-label={desc ? "Sorted newest first — switch to oldest first" : "Sorted oldest first — switch to newest first"}
                  title={desc ? "Newest first — click for oldest first" : "Oldest first — click for newest first"}>
            <Icon name={desc ? "arrow-down-wide-narrow" : "arrow-down-narrow-wide"} size={16} />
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
                    className="mg subtle"># streaming {task} on {(tasks.find((t) => t.slot === task) || {}).node || service.nodes[0]} · {rangeLabel} · {limit === "all" ? "all lines" : limit + " line cap"} · {desc ? "newest first" : "oldest first"}</span>
                </div>
                {desc && liveCaret}
                {shown.map((l, i) => (
                    <div className="ln" key={i}>
                      {showTs && <span className="ts">{l.t}</span>}
                      <span className={"lv " + l.lvl}>{l.lvl}</span>
                      {/* Highlight applies per segment of the stripped text, so a match that
                          crosses a colour boundary goes unhighlighted in the prototype. */}
                      <span className="mg">{ansiSegments(l.msg).map((seg, j) => (
                          <span key={j} className={seg.cls}>{highlight(seg.text, q)}</span>
                      ))}</span>
                    </div>
                ))}
              </React.Fragment>
          )}
          {!desc && liveCaret}
        </div>
      </React.Fragment>
  );
}

/* Shell attach is AUTOMATIC: the agent probes the image for the policy-defined
   shell candidates in order (Settings → Terminal policy) and attaches the first
   one that exists. The operator never picks from a dropdown — they see what was
   found, and may override it with a custom command when they want another shell
   or a one-off program. `probeMode` is UI-kit scaffolding (Demo state) that
   selects which outcome to render: first candidate hit, fallback hit, or none. */
function probeShell(candidates, mode) {
  const list = (candidates && candidates.length ? candidates : ["/bin/bash", "/bin/sh"]).slice(0, 3);
  if (mode === "none") return { found: null, tried: list.map((p) => ({ path: p, ok: false })) };
  const hit = mode === "fallback" ? Math.min(1, list.length - 1) : 0;
  return {
    found: list[hit],
    tried: list.slice(0, hit + 1).map((p, i) => ({ path: p, ok: i === hit }))
  };
}

function TerminalView({ service, data, probeMode }) {
  const replicas = service.replicas[1];
  const [task, setTask] = _useStateOv(service.id + ".1");
  const [ended, setEnded] = _useStateOv(false);
  /* End session goes through the SAME consequence-list confirm as Settings → Terminal
     (activity-settings.md) — never a one-click end. */
  const [confirmEnd, setConfirmEnd] = _useStateOv(false);
  const taskOpts = Array.from({ length: replicas }, (_, i) => service.id + "." + (i + 1));
  /* A distroless image can never resolve a shell, whatever the demo knob says. */
  const mode = service.noShell ? "none" : (probeMode || "auto");
  const probe = probeShell(data.shells, mode);
  /* Custom command: set from the override row (shell found) or from the recovery
     input (nothing found). Null = run whatever the probe attached. */
  const [custom, setCustom] = _useStateOv(null);
  const [editing, setEditing] = _useStateOv(false);
  const [draft, setDraft] = _useStateOv("");
  const attached = custom || probe.found;
  const openOverride = () => {
    setDraft(custom || probe.found || "");
    setEditing(true);
  };
  const commit = (e) => {
    e && e.preventDefault();
    const v = draft.trim();
    if (!v) return;
    setCustom(v);
    setEditing(false);
    setEnded(false);
  };
  const triedLabel = probe.tried.map((t) => t.path + (t.ok ? " (found)" : " (shell not found)")).join(", ");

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
          {/* Read-out, not a control: what the agent attached and how it got there. */}
          {attached ? (
              <React.Fragment>
                <span className="sess-shell" title={"Probed in policy order — " + triedLabel}>
                  <span className="faint">shell</span>
                  <span className="path">{attached}</span>
                  <span className={"how" + (custom ? " custom" : "")}>{custom ? "custom" : "auto-detected"}</span>
                </span>
                <button className="btn ghost sm" onClick={openOverride} disabled={editing}>
                  <Icon name="terminal" size={13} />{custom ? "Change command" : "Override…"}
                </button>
                {custom && probe.found && (
                    <button className="btn ghost sm" onClick={() => setCustom(null)}>Use auto-detected</button>
                )}
              </React.Fragment>
          ) : (
              <span className="sess-shell bad"><Icon name="circle-x" size={13} />no shell attached</span>
          )}
          {attached && (
              <span className="faint" style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}>
                <Icon name="clock" size={13} />idle timeout 30m · resumable
              </span>
          )}
          {/* Session recording disclosure at open — auditability principle (§7.3). */}
          <span className="faint" style={{ display: "inline-flex", alignItems: "center", gap: "var(--space-1-5)" }}
                title="Start, attach, detach and end are written to the Activity audit log">
          <Icon name="circle-dot" size={13} />session recorded to the audit log
        </span>
          {!attached ? null : !ended ? (
              <span className="live"><span className="led" />session live</span>
          ) : (
              <span className="warn-fg" style={{ color: "var(--warn-fg)" }}>session closed</span>
          )}
          {/* "End session", never "kill": the node agent ends the session's shell, and the
              container keeps running. An image with no sh cannot be sent the hangup, so no string
              here may promise that every program in the session stopped. */}
          <button className="btn danger sm end-session" onClick={() => setConfirmEnd(true)} disabled={ended || !attached}>
            <Icon name="log-out" size={13} />End session
          </button>
        </div>
        {/* Override row — a custom command replaces the auto-attached shell for a
            NEW session; the running one is not silently swapped underneath. */}
        {editing && attached && (
            <form className="sess-override" onSubmit={commit}>
              <label htmlFor="sess-cmd" className="faint">custom command</label>
              <input id="sess-cmd" autoFocus value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="/bin/zsh"
                     spellCheck={false} autoComplete="off" />
              <button className="btn primary sm" type="submit" disabled={!draft.trim()}>Attach</button>
              <button className="btn ghost sm" type="button" onClick={() => setEditing(false)}>Cancel</button>
              <span
                  className="hint">Starts a new session with this command instead of {probe.found}. A non-interactive command exits immediately.</span>
            </form>
        )}
        {confirmEnd && (
            <ConfirmModal onCancel={() => setConfirmEnd(false)} onConfirm={() => {
              setConfirmEnd(false);
              setEnded(true);
            }} config={{
              kind: "danger", icon: "log-out", wide: true, title: "End this terminal session?",
              body: `Runhold ends your session in <span class="mono">${task}</span> on <b>${service.nodes[0]}</b>, and its node agent ends the shell.`,
              steps: [
                "<b>The Runhold session ends, and so does its shell.</b> The shell gets end-of-input, then a hangup goes to whatever the session still runs. An image with no sh cannot be sent the hangup, so a program there may keep running.",
                "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.",
                "The end is recorded in the audit log."
              ],
              note: `<b>Session-scoped:</b> this ends your session on <span class="mono">${task}</span> only. Other sessions are unaffected.`,
              scope: SCOPE_RUNHOLD,
              confirmLabel: "End session", confirmIcon: "log-out"
            }} />
        )}
        {!attached ? (
            <div className="term" style={{ display: "flex", alignItems: "center", justifyContent: "center" }}>
              <div className="empty" style={{ padding: "var(--space-8) var(--space-6)", maxWidth: 520 }}>
                <div className="eg" style={{ color: "var(--danger-fg)", background: "var(--danger-bg)", borderColor: "var(--danger-border)" }}>
                  <Icon name="circle-x" size={20} />
                </div>
                <div className="et">No shell could be attached</div>
                <div className="em">
                  Runhold probed {task} for the shell candidates in Terminal policy, in order. None of them exist in this image
                  {service.noShell ? " — it is distroless" : ""}. This is an image property, not a Runhold or agent failure.
                </div>
                <ul className="probe-list">
                  {probe.tried.map((t) => (
                      <li key={t.path}><span className="p">{t.path}</span><span className="r">shell not found</span></li>
                  ))}
                </ul>
                <form className="sess-recover" onSubmit={commit}>
                  <label htmlFor="sess-cmd-recover" className="faint">custom command</label>
                  <div className="row">
                    <input id="sess-cmd-recover" value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="/app/bin/debug"
                           spellCheck={false} autoComplete="off" />
                    <button className="btn primary sm" type="submit" disabled={!draft.trim()}>Attach</button>
                  </div>
                  <span className="hint">Run any binary this image does ship — a static shell at a non-standard path, a debug
                    entrypoint, or a one-off command. Exec still runs as the container user, and the attempt is audited.</span>
                </form>
              </div>
            </div>
        ) : ended ? (
            <div className="term" style={{ display: "flex", alignItems: "center", justifyContent: "center" }}>
              <div className="empty" style={{ padding: "var(--space-10) var(--space-6)" }}>
                <div className="eg"><Icon name="power-off" size={20} /></div>
                <div className="et">Session closed</div>
                <div className="em">Runhold ended this session and its shell; start, attach, detach and end are in the audit log. Reopen the
                  terminal to start a new session.
                </div>
                <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }} onClick={() => setEnded(false)}><Icon
                    name="terminal-square" size={14} />New session
                </button>
              </div>
            </div>
        ) : (
            <div className="term">
              <div className="ln"><span
                  className="mg subtle"># attached to {task} on {service.nodes[0]} · {attached}{custom ? " (custom command)" : " (auto-detected)"}</span>
              </div>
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

/* Node inspect — `docker info` shaped (engine info, labels, version data per
   nodes.md § Operational Actions), NOT a service or container inspect. A node
   is not a runtime object, so reusing buildServiceInspect here would print a
   plausible-looking document describing something that does not exist. */
function buildNodeInspect(n) {
  const bytes = (s) => Math.round((typeof sizeMiB === "function" ? sizeMiB(s) : 0) * 1048576);
  return {
    ID: _uuid(n.id),
    Name: n.id,
    ServerVersion: n.engine,
    OSType: "linux",
    Architecture: "x86_64",
    NCPU: n.cpus,
    MemTotal: bytes(n.memTotal),
    Driver: "overlay2",
    DockerRootDir: "/var/lib/docker",
    Containers: n.containers,
    Labels: [],
    Swarm: {
      LocalNodeState: "active",
      ControlAvailable: n.role === "manager",
      NodeAvailability: "active",
      NodeStatus: n.swarm,
      NodeAddr: n.addr,
      Managers: n.role === "manager" ? 1 : undefined
    },
    /* Runhold's own view of the host, kept in a namespaced block so it is never
       mistaken for something the Docker API returned. */
    Runhold: {
      agent: n.agent,
      lastSeen: n.lastSeen,
      leader: !!n.leader,
      note: n.agent === "offline" ? "Agent unreachable — these values are the last reported reading, not current." : undefined
    }
  };
}

function InspectView({ service, data }) {
  const w = service;
  const standalone = w.type === "Standalone";
  const tasks = w._node ? [] : resolveTasks(w, data);
  const targets = w._node
      ? [{ key: "node", label: "Node", obj: buildNodeInspect(w._node) }]
      : w._container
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

/* ---- Resource panel mode (Resources actions) -----------------------------
   Inspect and Show consumers are two tabs on ONE surface — the same panel the
   workload actions already use — so every Resources tab answers the same two
   questions the same way: “what exactly is this object” (docker inspect JSON)
   and “what breaks if I remove it” (who declares it). Neither action mutates. */
const RES_KIND = {
  network: { icon: "network", label: "Network", cmd: "docker network inspect" },
  volume: { icon: "hard-drive", label: "Volume", cmd: "docker volume inspect" },
  config: { icon: "file-cog", label: "Config", cmd: "docker config inspect" },
  secret: { icon: "key-round", label: "Secret", cmd: "docker secret inspect" },
  image: { icon: "layers", label: "Image", cmd: "docker image inspect" }
};

/* Consumers come from data.consumersOf — the SAME derivation that produces the
   “Used by” counts and removability in the Resources tables, so the panel can
   never disagree with the row that opened it. */
function resolveConsumers(kind, obj, data) {
  return data.consumersOf ? data.consumersOf(kind, obj.name || obj.ref) : [];
}

function buildResourceInspect(kind, obj, data) {
  const name = obj.name || obj.ref;
  const cons = resolveConsumers(kind, obj, data);
  if (kind === "network") return {
    Name: name, Id: _hex(name, 64), Created: "2026-01-04T09:12:44.221084300Z",
    Scope: obj.scope, Driver: obj.driver, EnableIPv6: false,
    IPAM: { Driver: "default", Options: null, Config: [{ Subnet: "10.0.9.0/24", Gateway: "10.0.9.1" }] },
    Internal: !!obj.internal, Attachable: !!obj.attachable, Ingress: name === "ingress",
    Endpoints: obj.usedBy,
    Options: obj.driver === "overlay" ? { "com.docker.network.driver.overlay.vxlanid_list": "4097" } : {},
    Labels: {}
  };
  if (kind === "volume") return {
    Name: name, Driver: obj.driver, Mountpoint: obj.mountpoint,
    CreatedAt: "2026-01-04T09:13:02Z", Scope: "local",
    Status: null, Options: {}, Labels: obj.protected ? { "runhold.protected": "true" } : {},
    UsageData: { Size: -1, RefCount: obj.usedBy }
  };
  if (kind === "config") return {
    ID: _hex(name, 25), Version: { Index: 431 },
    CreatedAt: "2026-02-11T18:04:11.512200Z", UpdatedAt: "2026-02-11T18:04:11.512200Z",
    Spec: {
      Name: name, Labels: (obj.labels || []).reduce((a, l) => {
        a[l] = "";
        return a;
      }, {}), Data: "[redacted]"
    },
    UsedBy: cons.map((c) => c.w.id)
  };
  if (kind === "secret") return {
    ID: _hex(name, 25), Version: { Index: 512 },
    CreatedAt: "2026-05-04T07:41:55.901000Z", UpdatedAt: "2026-05-04T07:41:55.901000Z",
    Spec: { Name: name, Labels: {} },
    UsedBy: cons.map((c) => c.w.id)
  };
  return {
    Id: obj.running || "—", RepoTags: [name],
    RepoDigests: obj.running && obj.running !== "—" ? [name + "@" + obj.running] : [],
    Created: "2026-05-29T02:14:36.104Z", Size: obj.size,
    Architecture: (obj.platform || "/").split("/")[1] || "—", Os: (obj.platform || "").split("/")[0] || "—",
    Config: { Entrypoint: ["/entrypoint.sh"], Cmd: null, Labels: { "org.opencontainers.image.source": obj.registry || "—" } },
    Runhold: { Policy: obj.policy, LastChecked: obj.lastChecked, RemoteDigest: obj.remote || null, CheckError: obj.checkError || null }
  };
}

/* “What breaks if I remove this” — the same question the removal preflight asks,
   answerable before you reach for Remove. Rows open the workload. */
function ResourceConsumers({ res, data, onOpenWorkload }) {
  const cons = resolveConsumers(res.kind, res.obj, data);
  const name = res.obj.name || res.obj.ref;
  if (!cons.length) {
    return (
        <div className="rescon-empty">
          <Icon name="check" size={16} />
          <div>
            <div className="t">No consumers.</div>
            <div className="m">No workload declares <span className="mono">{name}</span>. Removing it affects nothing that is running.</div>
          </div>
        </div>
    );
  }
  return (
      <div className="rescon">
        <div className="rescon-h">{cons.length} workload{cons.length === 1 ? "" : "s"} declare this {RES_KIND[res.kind].label.toLowerCase()}</div>
        {cons.map(({ w, how }) => (
            <button key={w.id} className="rescon-row" onClick={() => onOpenWorkload && onOpenWorkload(w)}>
              <Icon name="box" size={15} className="subtle" />
              <span className="nm">{w.id}</span>
              <span className="ty">{typeLabel(w.type)}</span>
              <span className="how">{how}</span>
              <span className="nd mono">{(w.nodes || []).join(", ") || "—"}</span>
              <Icon name="arrow-up-right" size={14} className="faint" />
            </button>
        ))}
        <div className="rescon-f"><Icon name="info" size={13} />{res.kind === "image"
            ? "The services and containers using this reference, one entry per workload. Runhold does not remove images from this view."
            : "Derived from the declared workload specs — removal stays blocked while any consumer exists."}
        </div>
      </div>
  );
}

function ResourceInspectView({ res, data }) {
  const obj = buildResourceInspect(res.kind, res.obj, data);
  const name = res.obj.name || res.obj.ref;
  const [pretty, setPretty] = _useStateOv(true);
  const [copied, setCopied] = _useStateOv(false);
  const text = pretty ? JSON.stringify(obj, null, 2) : JSON.stringify(obj);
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
          <span className="mono faint" style={{ fontSize: "var(--text-caption)" }}>{RES_KIND[res.kind].cmd} {name}</span>
          <div className="seg seg-sm" role="group" aria-label="JSON format" style={{ marginLeft: "var(--space-3)" }}>
            <button className={"seg-btn" + (pretty ? " on" : "")} aria-pressed={pretty} onClick={() => setPretty(true)}>Pretty</button>
            <button className={"seg-btn" + (!pretty ? " on" : "")} aria-pressed={!pretty} onClick={() => setPretty(false)}>Raw</button>
          </div>
          <button className="btn ghost sm" onClick={copy} style={{ marginLeft: "auto" }}>
            <Icon name={copied ? "check" : "copy"} size={14} />{copied ? "Copied" : "Copy JSON"}
          </button>
        </div>
        {res.kind === "secret" && (
            <div className="res-note"><Icon name="eye-off" size={14} />Metadata only — Docker never returns a secret’s value, so there is nothing here
              to leak.</div>
        )}
        <div className={"json-view" + (pretty ? "" : " raw")}>
          <pre dangerouslySetInnerHTML={{ __html: highlightJSON(text) }} />
        </div>
      </React.Fragment>
  );
}

/* ---- Runtime panel (bottom dock) -----------------------------------------
   ONE surface for every logs / terminal / inspect / consumers use — workload,
   container, resource and node. It docks at the BOTTOM of the workspace, below
   the top bar and any banners, and PUSHES the page: the page above keeps its
   full width and stays scrollable and interactive, so there is no scrim and no
   blur (an operator reads a log line and clicks a row on the same screen).

   Geometry rules — the same everywhere the panel is used:
     · drag the top edge to resize; double-click (or Home on the handle) resets
       to the default height; the last height is remembered for the session.
     · the panel never shrinks below PANEL_H_MIN and never starves the page of
       PANEL_PAGE_MIN — below the sum of the two there IS no usable split, so
       the panel goes full screen automatically, the toggle is disabled with a
       reason, and the header says why.
     · a smartphone (≤768px) is always full screen. */
const PANEL_H_DEFAULT = 380;   // resting height, px
const PANEL_H_MIN = 200;       // smallest usable panel, px
const PANEL_PAGE_MIN = 240;    // the page above must keep at least this, px
let _panelHeightMemo = PANEL_H_DEFAULT; // survives close → reopen within the session

function RuntimePanel({ panel, data, onClose, onOpenWorkload, probeMode, boundsRef }) {
  const isRes = !!panel.resource;
  /* A node panel has no container to attach to, so it offers Agent logs +
     Inspect only — a Terminal tab here would be a dead affordance. */
  const isNode = !isRes && !!panel.service._node;
  const [tab, setTab] = _useStateOv(panel.mode || (isRes ? "consumers" : "logs"));
  const [full, setFull] = _useStateOv(false);
  const [height, setHeight] = _useStateOv(_panelHeightMemo);
  const [dragging, setDragging] = _useStateOv(false);
  const [room, setRoom] = _useStateOv(() => ({ h: window.innerHeight, w: window.innerWidth }));
  const [phone, setPhone] = _useStateOv(() => window.matchMedia("(max-width: 768px)").matches);
  const selfRef = _useRefOv(null);

  _useEffectOv(() => {
    setTab(panel.mode || (panel.resource ? "consumers" : "logs"));
  }, [panel]);
  _useEffectOv(() => {
    _panelHeightMemo = height;
  }, [height]);
  /* Measure the live workspace box the page and the panel share, so the clamp
     below reacts to window resize, sidebar reflow and banners appearing. */
  _useEffectOv(() => {
    const el = boundsRef && boundsRef.current;
    if (!el) return;
    const upd = () => {
      const r = el.getBoundingClientRect();
      setRoom({ h: r.height, w: r.width });
    };
    upd();
    const ro = new ResizeObserver(upd);
    ro.observe(el);
    return () => ro.disconnect();
  }, [boundsRef]);
  _useEffectOv(() => {
    const mq = window.matchMedia("(max-width: 768px)");
    const h = () => setPhone(mq.matches);
    mq.addEventListener("change", h);
    return () => mq.removeEventListener("change", h);
  }, []);
  /* Focus moves to the panel on open (accessibility.md § Focus management). */
  _useEffectOv(() => {
    selfRef.current && selfRef.current.focus({ preventScroll: true });
  }, []);

  const forcedFull = phone || room.h < PANEL_H_MIN + PANEL_PAGE_MIN;
  const isFull = full || forcedFull;
  const maxH = Math.max(PANEL_H_MIN, Math.round(room.h - PANEL_PAGE_MIN));
  const applied = Math.round(Math.min(Math.max(PANEL_H_MIN, height), maxH));
  const fullWhy = phone
      ? "Small screen — the panel always fills the viewport here"
      : "Not enough height to show the page and the panel together — a split needs " + (PANEL_H_MIN + PANEL_PAGE_MIN) + "px";
  const fullWhyShort = phone ? "small screen" : "window too short to split";

  /* Esc exits full screen first, then closes — but an AUTOMATIC full screen is
     not a state the operator can exit, so there Esc closes straight away.
     `F` toggles full screen (keyboard-shortcuts.md § Pane control). */
  _useEffectOv(() => {
    const inField = (t) => !t || /^(input|textarea|select)$/i.test(t.tagName) || t.isContentEditable;
    const h = (e) => {
      if (e.key === "Escape") {
        if (full && !forcedFull) setFull(false);
        else onClose();
        return;
      }
      if ((e.key === "f" || e.key === "F") && !e.metaKey && !e.ctrlKey && !e.altKey && !forcedFull && !inField(e.target)) {
        e.preventDefault();
        setFull((f) => !f);
      }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [full, forcedFull, onClose]);

  const clamp = (v) => Math.round(Math.min(maxH, Math.max(PANEL_H_MIN, v)));
  const startDrag = (e) => {
    e.preventDefault();
    const startY = e.clientY, startH = applied, max = maxH;
    setDragging(true);
    const move = (ev) => setHeight(Math.round(Math.min(max, Math.max(PANEL_H_MIN, startH + (startY - ev.clientY)))));
    const up = () => {
      setDragging(false);
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };
  const handleKeys = (e) => {
    if (e.key === "ArrowUp") {
      e.preventDefault();
      setHeight(clamp(applied + 24));
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setHeight(clamp(applied - 24));
    } else if (e.key === "Home" || e.key === "Enter") {
      e.preventDefault();
      setHeight(clamp(PANEL_H_DEFAULT));
    }
  };

  const res = isRes ? panel.resource : null;
  const k = res ? RES_KIND[res.kind] : null;
  const title = res ? (res.obj.name || res.obj.ref) : panel.service.id;
  const sub = res
      ? k.label + (res.obj.driver ? " · " + res.obj.driver : res.obj.registry ? " · " + res.obj.registry : "")
      : panel.service.image;
  const leadIcon = res ? k.icon : tab === "logs" ? "scroll-text" : tab === "terminal" ? "terminal-square" : "file-json";
  const tabs = res
      ? [{ id: "consumers", label: "Consumers" }, { id: "inspect", label: "Inspect" }]
      : isNode
          ? [{ id: "logs", label: "Agent logs" }, { id: "inspect", label: "Inspect" }]
          : [{ id: "logs", label: "Logs" }, { id: "terminal", label: "Terminal" }, { id: "inspect", label: "Inspect" }];

  const body = res
      ? (tab === "consumers"
          ? <ResourceConsumers res={res} data={data} onOpenWorkload={(w) => {
            onClose();
            onOpenWorkload && onOpenWorkload(w);
          }} />
          : <ResourceInspectView res={res} data={data} />)
      : tab === "logs"
          ? <LogsView service={panel.service} data={data} />
          : tab === "terminal"
              ? <TerminalView service={panel.service} data={data} probeMode={probeMode} />
              : <InspectView service={panel.service} data={data} />;

  return (
      <section ref={selfRef} tabIndex={-1} role="complementary" aria-label={title + " runtime panel"}
               className={"rpanel" + (isFull ? " full" : "") + (dragging ? " dragging" : "")}
               style={isFull ? undefined : { height: applied }}>
        {!isFull && (
            <div className="rp-handle" role="separator" aria-orientation="horizontal" tabIndex={0}
                 aria-label="Resize panel" aria-valuenow={applied} aria-valuemin={PANEL_H_MIN} aria-valuemax={maxH}
                 onPointerDown={startDrag} onKeyDown={handleKeys} onDoubleClick={() => setHeight(clamp(PANEL_H_DEFAULT))}
                 title="Drag to resize · double-click to reset"><span className="rp-grip" /></div>
        )}
        <div className="drawer-h">
          <Icon name={leadIcon} size={17} className="subtle dh-lead" />
          <div className="dh-id">
            <div className="t" title={title}>{title}</div>
            <div className="sub" title={sub}>{sub}</div>
          </div>
          <div className="dh-ctl">
            {tabs.map((t) => (
                <button key={t.id} className={"tab" + (tab === t.id ? " active" : "")} onClick={() => setTab(t.id)}
                        style={{ height: 32 }}>{t.label}</button>
            ))}
            {forcedFull && (
                <span className="dh-note" title={fullWhy}><Icon name="maximize-2" size={12} />full screen<span
                    className="why"> · {fullWhyShort}</span></span>
            )}
            <button className="icon-btn" onClick={() => setFull((f) => !f)} disabled={forcedFull}
                    title={forcedFull ? fullWhy : full ? "Exit full screen" : "Full screen"}
                    aria-label={isFull ? "Exit full screen" : "Full screen"} aria-pressed={isFull}
                    style={{ marginLeft: "var(--space-1)" }}><Icon name={isFull ? "minimize-2" : "maximize-2"} size={15} /></button>
            <button className="icon-btn" onClick={onClose} aria-label="Close panel"><Icon name="x" size={16} /></button>
          </div>
        </div>
        {body}
      </section>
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

Object.assign(window, { SCOPE_RUNTIME, SCOPE_SWARM, SCOPE_RUNHOLD, ConfirmModal, CommandPalette, RuntimePanel, Toasts, LogsView, TerminalView, InspectView });

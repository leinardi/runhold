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

/* DetailParts — shared building blocks for the Workload Detail and Container
   Detail screens (single-scroll, sectioned layout). These are the reusable
   components introduced by the detail redesign; both screens compose them so
   spec sections, state signals, and the canonical action bar read identically.

   Exports (window):
     <DetailActionBar>   sticky canonical action bar (safe actions + ⋯)
     <ActionBtn>         one action; disabled-with-reason tooltip variant
     <Section>           titled card section (icon · title · right slot · body)
     <KV>                label/value spec grid (values may be nodes)
     <CopyableId>        monospace id + copy affordance
     <Signal>            state-specific troubleshooting banner (4 variants)
     <PortsTable> <MountsTable> <NetworksTable>   compact spec tables
     <ChipList>          env-name / label chips (with redaction note)
     <LogsSupport>       logging-driver / API-read support block
     <SiblingList>       sibling-instance link row
     ownerType()         "Swarm" | "Compose" | "Standalone" from owner string */

/* Canonical action bar. Common safe actions stay visible; destructive/rare
   actions live in the ⋯ menu and open the preflight (actions-and-edge-cases.md).
   Sticky so it stays reachable while the operator scrolls a long detail page. */
function DetailActionBar({ label, children }) {
  return (
      <div className="detail-actionbar" role="toolbar" aria-label={label}>
        {children}
      </div>
  );
}

/* One action button. `disabled` + `reason` renders the greyed button with a
   tooltip that explains why (agent offline, already current, policy…) — shown
   on hover AND keyboard focus, mirrored via aria-describedby (review 3.4). */
function ActionBtn({ icon, label, onClick, primary, danger, disabled, reason, tipSide }) {
  const cls = "btn " + (primary ? "primary" : danger ? "danger" : "secondary");
  if (disabled) {
    return <BlockedBtn className={cls} icon={icon} label={label} reason={reason} tipEnd={tipSide === "end"} />;
  }
  return <button className={cls} onClick={onClick}><Icon name={icon} size={15} />{label}</button>;
}

/* Inline action progress (states.md): [Run now] → [Running…] → [Done ✓].
   Routine job/action progress is NEVER a modal; the button itself carries the
   state. The caller owns the state machine ("idle" | "running" | "done") and
   resets to idle after ~3s. Supports the disabled-with-reason tooltip like
   <ActionBtn>. Added by the Maintenance pass — the only DetailParts extension. */
function ProgressBtn({ icon, label, runningLabel = "Running…", doneLabel = "Done", state = "idle", onClick, primary = true, sm, disabled, reason, tipEnd }) {
  const base = "btn " + (primary ? "primary" : "secondary") + (sm ? " sm" : "");
  const isz = sm ? 13 : 15;
  if (state === "running") {
    return <button className={base + " is-running"} disabled aria-live="polite"><Icon name="loader" size={isz} className="m-spin" />{runningLabel}
    </button>;
  }
  if (state === "done") {
    return <button className={base + " is-done"} disabled aria-live="polite"><Icon name="check" size={isz} />{doneLabel} ✓</button>;
  }
  if (disabled) {
    return <BlockedBtn className={base} icon={icon} iconSize={isz} label={label} reason={reason} tipEnd={tipEnd} />;
  }
  return <button className={base} onClick={onClick}><Icon name={icon} size={isz} />{label}</button>;
}

/* Titled section — same card vocabulary as the rest of the console. */
function Section({ icon, title, right, children, count, pad = true, className }) {
  return (
      <section className={"card" + (className ? " " + className : "")} style={{ overflow: "hidden" }}>
        {title && (
            <div className="card-h">
              {icon && <span className="ico"><Icon name={icon} size={16} /></span>}
              <span className="t">{title}</span>
              {count != null && <span className="faint mono" style={{ fontSize: "var(--text-caption)" }}>{count}</span>}
              {right && <span className="right">{right}</span>}
            </div>
        )}
        {pad ? <div className="card-b">{children}</div> : children}
      </section>
  );
}

/* Spec grid — label : value. rows = [{ k, v, mono, full, copy }]. `v` may be a
   React node. `full` spans the value across both columns (long refs). Fields
   that are unknown ("—") render muted, never guessed. */
function KV({ rows }) {
  return (
      <div className="kv">
        {rows.filter(Boolean).map((r, i) => (
            <React.Fragment key={i}>
              <span className="k">{r.k}</span>
              <span className={"v" + (r.mono ? " mono" : "") + (r.v === "—" || r.muted ? " muted" : "")}>
            {r.v == null || r.v === "" ? "—" : r.v}
          </span>
            </React.Fragment>
        ))}
      </div>
  );
}

/* Copyable monospace identifier (container/service/task ID). */
function CopyableId({ value, short, onCopy, what }) {
  if (!value || value === "—") return <span className="faint mono">—</span>;
  return (
      <button className="idline" onClick={() => onCopy && onCopy(value, what || "ID")} title={"Copy " + (what || "ID")}>
        <span className="mono">{short || value}</span>
        <Icon name="copy" size={13} />
      </button>
  );
}

/* State-specific troubleshooting signal. Variants: danger / warn / info / ok.
   icon + title + body + optional action — color is never the only signal. */
function Signal({ variant = "info", icon, title, children, action }) {
  return (
      <div className={"signal " + variant} role={variant === "danger" ? "alert" : "status"}>
        <span className="si"><Icon
            name={icon || (variant === "danger" ? "circle-x" : variant === "warn" ? "triangle-alert" : variant === "ok" ? "circle-check" : "info")}
            size={17} /></span>
        <div className="body">
          {title && <div className="st">{title}</div>}
          {children && <div className="sb">{children}</div>}
        </div>
        {action && <div className="sa">{action}</div>}
      </div>
  );
}

function PortsTable({ ports }) {
  if (!ports || ports.length === 0) return <div className="spec-empty">No published ports.</div>;
  return (
      <table className="spectbl">
        <thead>
        <tr>
          <th>Published</th>
          <th>Target</th>
          <th>Proto</th>
        </tr>
        </thead>
        <tbody>
        {ports.map((p, i) => (
            <tr key={i}>
              <td className="mono">{p.published}</td>
              <td className="mono">{p.target}</td>
              <td className="mono">{p.proto}</td>
            </tr>
        ))}
        </tbody>
      </table>
  );
}

function NetworksTable({ networks }) {
  if (!networks || networks.length === 0) return <div className="spec-empty">No attached networks.</div>;
  // The IP column is always there: a Swarm service's spec names its networks but not the
  // addresses its tasks got, and "—" says so rather than hiding the question.
  return (
      <table className="spectbl">
        <thead>
        <tr>
          <th>Network</th>
          <th>IP</th>
        </tr>
        </thead>
        <tbody>
        {networks.map((n, i) => (
            <tr key={i}>
              <td>{n.name || n}</td>
              <td className="mono ip">{n.ip || "—"}</td>
            </tr>
        ))}
        </tbody>
      </table>
  );
}

function MountsTable({ mounts }) {
  if (!mounts || mounts.length === 0) return <div className="spec-empty">No mounts.</div>;
  return (
      <table className="spectbl">
        <thead>
        <tr>
          <th>Type</th>
          <th>Source</th>
          <th>Destination</th>
          <th>Mode</th>
        </tr>
        </thead>
        <tbody>
        {mounts.map((m, i) => (
            <tr key={i}>
              <td>{m.type}</td>
              <td className="mono wrap">{m.src}</td>
              <td className="mono wrap">{m.dest}</td>
              <td><span className={"rwflag " + (m.ro ? "ro" : "rw")}>{m.ro ? "ro" : "rw"}</span></td>
            </tr>
        ))}
        </tbody>
      </table>
  );
}

/* Chip list — environment-variable NAMES (values redacted) or label entries.
   Spec rule: env values and secret values are never shown. */
function ChipList({ items, redacted, empty, kind }) {
  if (!items || (Array.isArray(items) ? items.length === 0 : Object.keys(items).length === 0))
    return <div className="spec-empty">{empty || "None."}</div>;
  const entries = Array.isArray(items) ? items.map((x) => [x, null]) : Object.entries(items);
  return (
      <div className="chiplist">
        {entries.map(([k, v], i) => (
            <span className={"speckip" + (kind === "label" ? " label" : "")} key={i}>
          <span className="ck">{k}</span>
              {/* A redacted value is not shown at all, not even as a placeholder: the list's own
                  label says values are redacted. */}
              {!redacted && v != null && <span className="cv mono">{v}</span>}
        </span>
        ))}
      </div>
  );
}

/* Logging driver / API-read support. Renders a clear unsupported-driver state
   rather than implying logs simply don't exist (containers.md state handling). */
function LogsSupport({ driver, available, onOpenLogs, blocked }) {
  return (
      <div className={"logsupport" + (available ? " ok" : " warn")}>
        <div className="ls-row">
          <span className="ls-k">Logging driver</span>
          <span className="ls-v mono">{driver || "json-file"}</span>
        </div>
        <div className="ls-row">
          <span className="ls-k">Docker API log reads</span>
          <span className="ls-v">
          {available
              ? <span className="ls-yes"><Icon name="check" size={13} />Supported</span>
              : <span className="ls-no"><Icon name="file-x" size={13} />Not supported by this driver</span>}
        </span>
        </div>
        {!available && (
            <div className="ls-note">
              The <span className="mono">{driver}</span> driver doesn’t expose container logs to the Docker API. Historical lines may be rotated or
              shipped elsewhere — switch the driver in your IaC to read logs here. This is not a Runhold failure.
            </div>
        )}
        {available && onOpenLogs && (
            <ActionBtn icon="scroll-text" label="Open logs" onClick={onOpenLogs} disabled={blocked} reason="Agent offline — log stream unavailable" />
        )}
      </div>
  );
}

/* The most recent Runhold action and when, read off the same events the list below shows. */
function LastAction({ acts }) {
  const latest = acts && acts[0];
  return (
      <div className="last-action">
        <span className="la-k">Last action</span>
        <span className="la-v">{latest ? latest.action + " · " + latest.rel : "No Runhold actions recorded."}</span>
      </div>
  );
}

/* An activity row's time in the reader's locale, as the console writes every event time. */
function actTime(t) {
  return new Date(t.replace(" ", "T") + "Z").toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

/* Sibling instances — other containers/tasks of the same parent workload. */
function SiblingList({ siblings, currentId, onOpen, onOpenTask }) {
  if (!siblings || siblings.length === 0)
    return <div className="spec-empty">This is the only instance of its workload.</div>;
  return (
      <div className="sib-list">
        {siblings.map((s) => {
          const isCur = s.id === currentId;
          const failedPre = s.kind === "task" && !s.containerId;
          return (
              <button key={s.id} className={"sib" + (isCur ? " current" : "")} disabled={isCur}
                      onClick={() => isCur ? null : failedPre ? (onOpenTask && onOpenTask(s)) : (onOpen && onOpen(s.id))}
                      aria-current={isCur ? "true" : undefined}>
                <StatusBadge status={s.state} />
                <span className="sib-id mono">{s.label || s.id}</span>
                <span className="nodechip">{s.node}</span>
                {isCur ? <span className="sib-tag">this instance</span>
                    : failedPre ? <span className="sib-go"><Icon name="file-json" size={13} />task</span>
                        : <span className="sib-go"><Icon name="arrow-right" size={13} /></span>}
              </button>
          );
        })}
      </div>
  );
}

function ownerType(owner) {
  if (!owner) return "Standalone";
  if (owner.indexOf("Swarm") === 0) return "Swarm";
  if (owner.indexOf("Compose") === 0) return "Compose";
  return "Standalone";
}

Object.assign(window, {
  DetailActionBar, ActionBtn, ProgressBtn, Section, KV, CopyableId, Signal,
  PortsTable, NetworksTable, MountsTable, ChipList, LogsSupport, LastAction, actTime, SiblingList, ownerType
});

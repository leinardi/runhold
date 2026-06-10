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

/* Shared primitives for the DriftLock console kit */

const PILL_MAP = {
  synced: { v: "ok", label: "Synced" },
  running: { v: "ok", label: "Running" },
  ready: { v: "ok", label: "Ready" },
  ok: { v: "ok", label: "OK" },
  drift: { v: "warn", label: "Drift" },
  degraded: { v: "warn", label: "Degraded" },
  warn: { v: "warn", label: "Attention" },
  failed: { v: "danger", label: "Failed" },
  unreachable: { v: "danger", label: "Unreachable" },
  updating: { v: "info", label: "Updating" },
  pending: { v: "info", label: "Pending" },
  release: { v: "release", label: "New release" },
  stopped: { v: "neutral", label: "Stopped" }
};

function Pill({ variant = "neutral", children, pulse }) {
  return (
      <span className={"pill " + variant}>
      <span className={"d" + (pulse ? " pulse" : "")} />
        {children}
    </span>
  );
}

function StatusPill({ status, pulse }) {
  const m = PILL_MAP[status] || { v: "neutral", label: status };
  return <Pill variant={m.v} pulse={pulse}>{m.label}</Pill>;
}

/* Status badge — runtime state, ALWAYS icon + text (never colour alone).
   Glyph vocabulary per accessibility.md (● Running / ✕ Failed / ⏸ Paused / … Pending). */
const STATUS_BADGE = {
  running: { cls: "ok", icon: "circle-check", label: "Running" },
  synced: { cls: "ok", icon: "circle-check", label: "Running" },
  healthy: { cls: "ok", icon: "circle-check", label: "Healthy" },
  complete: { cls: "neutral", icon: "check", label: "Complete" },
  failed: { cls: "danger", icon: "circle-x", label: "Failed" },
  exited: { cls: "danger", icon: "circle-x", label: "Exited" },
  rejected: { cls: "danger", icon: "circle-x", label: "Rejected" },
  paused: { cls: "warn", icon: "pause", label: "Paused" },
  updating: { cls: "info", icon: "loader", label: "Updating" },
  starting: { cls: "info", icon: "loader", label: "Starting" },
  pending: { cls: "info", icon: "loader", label: "Pending" },
  restarting: { cls: "warn", icon: "rotate-cw", label: "Restarting" }
};

function StatusBadge({ status, pulse }) {
  const m = STATUS_BADGE[status] || { cls: "neutral", icon: "circle", label: status };
  return (
      <span className={"sbadge " + m.cls} role="status">
      <Icon name={m.icon} size={13} className={pulse && m.cls === "ok" ? "livedot" : ""} />
        {m.label}
    </span>
  );
}

/* Update badge — image/update policy outcome. Never bare "Update available";
   the tooltip always discloses the policy outcome (actions-and-edge-cases.md). */
const UPDATE_BADGE = {
  current: { cls: "u-current", icon: "check", label: "Current", tip: "Running digest matches the declared reference." },
  available: {
    cls: "u-avail",
    icon: "arrow-down-circle",
    label: "Update available",
    tip: "Digest refresh available · same reference, new digest. DriftLock can apply this."
  },
  major: {
    cls: "u-major",
    icon: "arrow-up-circle",
    label: "Major available",
    tip: "Informational only: automatic major upgrades are disabled. Update your IaC to adopt."
  },
  pinned: { cls: "u-pinned", icon: "pin", label: "Pinned", tip: "Semver-pinned tag; automatic refresh disabled by policy." },
  monitor: { cls: "u-monitor", icon: "eye", label: "Monitor only", tip: "DriftLock observes this workload but will not act on it." },
  "registry-auth": {
    cls: "u-auth",
    icon: "lock",
    label: "Registry auth failed",
    tip: "Could not authenticate to the registry to check for updates."
  }
};

function UpdateBadge({ update, from, to, stale }) {
  const m = UPDATE_BADGE[update];
  if (!m) return null;
  const label = update === "major" && from && to ? `${m.label} — ${from} → ${to}` : m.label;
  // When the owning agent is offline the update signal is registry-derived and
  // can't be reconciled against live runtime — grey it out and say so (3.1).
  const tip = stale ? m.tip + " Agent offline — this is registry data and may be stale." : m.tip;
  return (
      <span className={"ubadge " + m.cls + (stale ? " is-stale" : "")} title={tip}>
      <Icon name={m.icon} size={12} />{label}
    </span>
  );
}

/* Canonical workload-type label — ONE form per type across the list, the detail
   header, and the Containers owner column (workloads.md § Workload types). */
function typeLabel(t) {
  return t === "Swarm" ? "Swarm"
      : t === "Compose" ? "Compose"
          : t === "Standalone" ? "Standalone"
              : t;
}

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

/* OS-aware command-palette modifier (Ctrl+K, or ⌘K on macOS — keyboard-shortcuts.md).
   MOD_LABEL is the single-token hint shown in the top bar (never doubled). */
const IS_MAC = typeof navigator !== "undefined" && /Mac|iP(hone|ad)/.test(navigator.platform || navigator.userAgent || "");
const MOD_KEY = IS_MAC ? "⌘" : "Ctrl";
const MOD_LABEL = IS_MAC ? "⌘K" : "Ctrl+K";

/* Node agent connectivity — online / degraded / offline.
   Offline stays in the amber family (a lost heartbeat is "attention", not a
   workload failure) and is told apart from degraded by a HOLLOW dot + label. */
const AGENT_MAP = {
  online: { v: "ok", label: "Online" },
  degraded: { v: "warn", label: "Degraded" },
  offline: { v: "offline", label: "Offline" }
};

function AgentPill({ status, pulse }) {
  const m = AGENT_MAP[status] || AGENT_MAP.offline;
  return (
      <span className={"pill " + m.v}>
      <span className={"d" + (pulse && status === "online" ? " pulse" : "")} />
        {m.label}
    </span>
  );
}

/* Runtime-drift badges — the named operational vocabulary. Rectangular,
   monospace, lower-key than a status pill: these describe a condition, they
   are not the headline status. */
const BADGE_MAP = {
  "image-digest-drift": { cls: "drift", icon: "git-compare", label: "Digest drift", tip: "Running digest differs from the declared reference." },
  "rollback-detected": { cls: "rollback", icon: "undo-2", label: "Rollback detected", tip: "An update was rolled back to the previous spec." },
  "unmanaged-resource": {
    cls: "unmanaged",
    icon: "circle-help",
    label: "Unmanaged",
    tip: "Not declared in IaC — DriftLock observes but does not manage it."
  },
  "orphaned-compose-container": {
    cls: "orphaned",
    icon: "unplug",
    label: "Orphaned container",
    tip: "A Compose container whose project is no longer declared."
  },
  "agent-offline": { cls: "agent", icon: "wifi-off", label: "Agent offline", tip: "The node's agent is unreachable; state may be stale." }
  // "manual-runtime-action" removed — a past operator action is an Activity-log
  // event, not a current runtime-drift condition (review 3.2 / 10.2).
};

/* Runtime-drift badge — one badge vocabulary with the status family: same chip
   shape, same casing, readable labels (review 2.3, accessibility.md). */
function DriftBadge({ kind }) {
  const m = BADGE_MAP[kind];
  if (!m) return null;
  return (
      <span className={"badge " + m.cls} title={m.tip}>
      <Icon name={m.icon} size={12} />
        {m.label}
    </span>
  );
}

/* Overflow (⋯) menu — the canonical home for rare/destructive actions
   (workloads.md § Quick Actions). A real dropdown so ⋯ is never one hidden
   action; destructive items open the preflight, never run inline. */
function OverflowMenu({ items, label, size = 15, btnClass = "iconact" }) {
  const [open, setOpen] = React.useState(false);
  const [pos, setPos] = React.useState(null);
  const menuRef = React.useRef(null);
  const btnRef = React.useRef(null);
  const place = () => {
    const b = btnRef.current;
    if (!b) return;
    const r = b.getBoundingClientRect();
    setPos({ top: Math.round(r.bottom + 6), right: Math.round(window.innerWidth - r.right) });
  };
  React.useEffect(() => {
    if (!open) return;
    place();
    const onDoc = (e) => {
      if (!(menuRef.current && menuRef.current.contains(e.target)) && !(btnRef.current && btnRef.current.contains(e.target))) setOpen(false);
    };
    const onEsc = (e) => {
      if (e.key === "Escape") setOpen(false);
    };
    const close = () => setOpen(false);
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onEsc, true);
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open]);
  const visible = (items || []).filter(Boolean);
  return (
      <span className="ovf" onClick={(e) => e.stopPropagation()}>
      <button ref={btnRef} className={btnClass} aria-label={label || "More actions"} aria-haspopup="menu" aria-expanded={open}
              title="More actions" onClick={(e) => {
        e.stopPropagation();
        setOpen((o) => !o);
      }}>
        <Icon name="more-horizontal" size={size} />
      </button>
        {open && pos && (
            <div ref={menuRef} className="ovf-menu" role="menu" style={{ position: "fixed", top: pos.top, right: pos.right }}>
              {visible.map((it, i) => it.divider
                  ? <div key={"d" + i} className="ovf-sep" role="separator" />
                  : (
                      <button key={i} role={typeof it.checked === "boolean" ? "menuitemcheckbox" : "menuitem"}
                              aria-checked={typeof it.checked === "boolean" ? it.checked : undefined} disabled={it.disabled}
                              className={"ovf-item" + (it.danger ? " danger" : "")} title={it.disabled ? it.hint : undefined}
                              onClick={(e) => {
                                e.stopPropagation();
                                if (it.disabled) return;
                                if (!it.keepOpen) setOpen(false);
                                it.onClick && it.onClick();
                              }}>
                        <Icon name={it.icon} size={15} />{it.label}
                        {it.disabled && it.hint && <span className="ovf-hint">{it.hint}</span>}
                        {typeof it.checked === "boolean" && <span className="ovf-check">{it.checked && <Icon name="check" size={15} />}</span>}
                      </button>
                  ))}
            </div>
        )}
    </span>
  );
}

/* Stale-data marker — controller has not heard from the agent in-window. */
function Stale({ since }) {
  return (
      <span className="stale" title={"Last contact " + (since || "unknown") + " — data may be stale"}>
      <Icon name="clock-alert" size={12} />stale
    </span>
  );
}

/* tiny helper for copy affordance look */
function Copyable({ text }) {
  return (
      <span className="mono">
      {text}
        <span className="copybtn" title="Copy"><Icon name="copy" size={13} /></span>
    </span>
  );
}

/* Initial-load skeleton — matches the final table layout (shimmer rows). */
function Skeleton({ rows = 6 }) {
  return (
      <div>
        <div className="page-head">
          <div>
            <div className="skel" style={{ width: 160, height: 26 }} />
            <div className="skel" style={{ width: 280, height: 13, marginTop: "var(--space-2-5)" }} />
          </div>
        </div>
        <div className="card" style={{ overflow: "hidden" }}>
          <div className="skel-row">
            <div className="skel" style={{ width: 28, height: 28, borderRadius: 6 }} />
            <div className="skel" style={{ width: 120, height: 13 }} />
            <div className="skel" style={{ width: 220, height: 13 }} />
            <div className="skel" style={{ width: 70, height: 18, marginLeft: "auto", borderRadius: 999 }} />
          </div>
          {Array.from({ length: rows }).map((_, i) => (
              <div className="skel-row" key={i}>
                <div className="skel" style={{ width: 28, height: 28, borderRadius: 6 }} />
                <div className="skel" style={{ width: 90 + (i % 3) * 30, height: 13 }} />
                <div className="skel" style={{ width: 200, height: 13 }} />
                <div className="skel" style={{ width: 64, height: 18, marginLeft: "auto", borderRadius: 999 }} />
              </div>
          ))}
        </div>
      </div>
  );
}

/* Empty state — invites the next action, never implies DriftLock authors IaC. */
function Empty({ icon = "inbox", title, body, cta, onCta }) {
  return (
      <div className="card">
        <div className="empty">
          <div className="eg"><Icon name={icon} size={20} /></div>
          <div className="et">{title}</div>
          {body && <div className="em">{body}</div>}
          {cta && <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }} onClick={onCta}>{cta}</button>}
        </div>
      </div>
  );
}

/* Shared filter-bar search input — one look for filtering every list view
   (Workloads / Containers / Resources / Nodes). Mirrors the Activity search. */
function SearchInput({ value, onChange, placeholder, width = 240 }) {
  return (
      <div className="logs-search filter-search" style={{ flex: "1 1 " + width + "px", maxWidth: width }}>
        <Icon name="search" size={14} />
        <input placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)} aria-label={placeholder} />
        {value && <button className="search-clear" aria-label="Clear search" onClick={() => onChange("")}><Icon name="x" size={13} /></button>}
      </div>
  );
}

Object.assign(window, {
  Pill,
  StatusPill,
  StatusBadge,
  UpdateBadge,
  AgentPill,
  DriftBadge,
  Stale,
  Skeleton,
  Empty,
  SearchInput,
  Copyable,
  OverflowMenu,
  typeLabel,
  fmtDigest,
  PILL_MAP,
  AGENT_MAP,
  BADGE_MAP,
  STATUS_BADGE,
  UPDATE_BADGE,
  MOD_KEY,
  MOD_LABEL,
  IS_MAC
});

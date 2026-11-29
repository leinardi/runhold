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

/* Shared primitives for the Runhold console kit */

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
   Glyph vocabulary per accessibility.md (● Running / ✕ Failed / ⏸ Paused / … Pending).
   `paused` = intentionally paused (docker pause) — neutral, no failure implied.
   `update-paused` = a Swarm update/rollback stopped mid-flight (failure ratio
   hit) — warn, because it needs operator attention. Keep the two distinct. */
const STATUS_BADGE = {
  running: { cls: "ok", icon: "circle-check", label: "Running" },
  synced: { cls: "ok", icon: "circle-check", label: "Running" },
  healthy: { cls: "ok", icon: "circle-check", label: "Healthy" },
  complete: { cls: "neutral", icon: "check", label: "Complete" },
  failed: { cls: "danger", icon: "circle-x", label: "Failed" },
  exited: { cls: "danger", icon: "circle-x", label: "Exited" },
  stopped: { cls: "neutral", icon: "square", label: "Stopped" },
  replaced: { cls: "neutral", icon: "arrow-left-right", label: "Replaced" },
  rejected: { cls: "danger", icon: "circle-x", label: "Rejected" },
  paused: { cls: "neutral", icon: "pause", label: "Paused" },
  "update-paused": { cls: "warn", icon: "pause", label: "Update paused" },
  updating: { cls: "info", icon: "loader", label: "Updating" },
  starting: { cls: "info", icon: "loader", label: "Starting" },
  pending: { cls: "info", icon: "loader", label: "Pending" },
  restarting: { cls: "warn", icon: "rotate-cw", label: "Restarting" }
};

/* A container's reading (containers.md, D-6), the one the card, the detail page and the
   attention sort share. The order is fixed and a failure outranks every neutral reading: a
   failed start, dead, an OOM kill or a failed task is Failed whatever the exit code says; only
   then is exit 0 Complete, a task Swarm shut down to replace it Replaced, and a SIGTERM (143) or
   SIGKILL (137) with nothing else to explain it Stopped. Any other code, or none, is Failed:
   unknown is not success. data.js's "failed" state is the task's own failure. */
function containerReading(c) {
  if (c.state === "running" || c.state === "restarting" || c.state === "paused") return c.state;
  if (c.state === "created" && !c.err && !c.exitCode) return "pending";
  if (c.state === "created" || c.state === "dead" || c.oomKilled) return "failed";
  const task = c.taskState || c.state;
  if (task === "failed" || task === "rejected") return "failed";
  if (c.exitCode === 0) return "complete";
  if (c.desiredState === "shutdown" && c.taskState === "shutdown") return "replaced";
  if ((c.exitCode === 137 || c.exitCode === 143) && !c.err) return "stopped";
  return "failed";
}

/* A workload's health (workloads.md § Status row): the worst health-check verdict over its live
   instances — unhealthy, then starting, then healthy — and none without a check. A stopped
   container's last verdict is history. */
const HEALTH_RANK = { unhealthy: 3, starting: 2, healthy: 1 };
function workloadHealth(w) {
  let worst = null;
  for (const c of DL.containers) {
    if (c.workload !== w.id || (c.state !== "running" && c.state !== "restarting")) continue;
    if ((HEALTH_RANK[c.health] || 0) > (HEALTH_RANK[worst] || 0)) worst = c.health;
  }
  return worst;
}

function HealthPill({ health }) {
  if (!health) return null;
  const tone = health === "healthy" ? "ok" : health === "starting" ? "info" : "warn";
  return <span className={"health-pill " + tone}>{health}</span>;
}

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
    tip: "Digest refresh available · same reference, new digest. Runhold can apply this."
  },
  major: {
    cls: "u-major",
    icon: "arrow-up-circle",
    label: "Major available",
    tip: "Informational only: automatic major upgrades are disabled. Update your IaC to adopt."
  },
  pinned: { cls: "u-pinned", icon: "pin", label: "Pinned", tip: "Semver-pinned tag; automatic refresh disabled by policy." },
  monitor: { cls: "u-monitor", icon: "eye", label: "Monitor only", tip: "Runhold observes this workload but will not act on it." },
  unknown: { cls: "u-monitor", icon: "circle-help", label: "Unknown", tip: "Running digest could not be read, so nothing was compared; Runhold will not refresh it." },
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

/* Release badge — the repository publishes a newer version TAG than the one
   running. Informational only (principles.md § 2.4): Runhold never re-tags, so
   this wears the violet --release family and never amber, and it sits BESIDE
   the update badge rather than replacing it — `update` is what Runhold may do
   to the declared reference, `release` is only what upstream published. */
/* Shape is the API's ReleaseInfo (api/openapi.yaml): { status, runningTag,
   latestPatch, latestMinor, latestMajor, candidates[], policySource, … }. The
   three *-available statuses are the only ones that name a newer version; every
   other status (none, scheme-not-understood, check-failed, digest-pinned,
   disabled) is an answer the detail panel explains, not a badge. */
const RELEASE_BADGE = {
  "patch-available": { label: "Patch", tip: "newer patch release", pick: (r) => r.latestPatch },
  "minor-available": { label: "Minor", tip: "newer minor release", pick: (r) => r.latestMinor || r.latestPatch },
  "major-available": { label: "Major", tip: "newer major release", pick: (r) => r.latestMajor || r.latestMinor || r.latestPatch }
};

/* Single predicate behind the "New releases" quick filter — one definition so
   the list count, the badge, and the Dashboard tile can never disagree. */
function hasNewRelease(w) {
  return !!w && !!w.release && Object.prototype.hasOwnProperty.call(RELEASE_BADGE, w.release.status);
}

/* The newest tag this status names, read from the field that status refers to
   rather than from a single "latest" — the API reports one per kind. */
function releaseLatest(release) {
  const m = release && RELEASE_BADGE[release.status];
  return m ? (m.pick(release) || null) : null;
}

function ReleaseBadge({ release }) {
  const m = release && RELEASE_BADGE[release.status];
  if (!m) return null;
  const latest = releaseLatest(release);
  return (
      <span className="relbadge"
            title={"Upstream " + m.tip + (latest ? " (" + latest + ")" : "") + " is published. Informational only — adopt it in your IaC; Runhold will not change the tag."}>
      <Icon name="arrow-up-circle" size={12} />{m.label}
        {latest && <span className="v">{latest}</span>}
    </span>
  );
}

/* Release pill for the Images tab — every ReleaseInfo status, not only the three
   that name a newer version, because that column has to answer for a reference
   Runhold could not check as well as one it could. Violet --release only when a
   newer version actually exists; every explanatory answer (nothing newer, a tag
   scheme this does not read, a failed check, a digest-pinned reference, detection
   turned off) is neutral — the colour means "there is something newer", never
   "something is wrong" (principles.md § 2.4). */
const RELEASE_STATUS_LABEL = {
  "none": "Current",
  "patch-available": "Patch available",
  "minor-available": "Minor available",
  "major-available": "Major available",
  "scheme-not-understood": "Not versioned",
  "check-failed": "Check failed",
  "digest-pinned": "Digest-pinned",
  "disabled": "Detection off"
};

function ReleasePill({ release }) {
  if (!release || !RELEASE_STATUS_LABEL[release.status]) return <span className="subtle">—</span>;
  const newer = hasNewRelease({ release: release });
  const latest = releaseLatest(release);
  return (
      <span className={"pill " + (newer ? "release" : "neutral")}
            title={newer
                ? "Upstream published " + latest + " — informational; adopt it in your IaC. Runhold will not change the tag."
                : (release.failureDetail || "Release detection is informational only; Runhold never re-tags.")}>
      <span className="d" />{RELEASE_STATUS_LABEL[release.status]}{newer && latest ? " · " + latest : ""}
    </span>
  );
}

/* Canonical project of a workload — the Compose project, else the Swarm stack
   namespace. Standalone containers belong to no project. */
function projectOf(w) {
  return (w && (w.compose || w.stack)) || null;
}

/* Canonical workload-type label — ONE form per type across the list, the detail
   header, and the Containers owner column (workloads.md § Workload types). */
function typeLabel(t) {
  return t === "Swarm" ? "Swarm"
      : t === "Compose" ? "Compose"
          : t === "Standalone" ? "Standalone"
              : t;
}

/* An audit result's name and colour, as the console words and paints it (auditResultLabel,
   eventKind). The name is the icon's accessible name, so the colour is never the only signal;
   indeterminate is neutral, not amber, because it is an absence of knowledge, not a degraded
   outcome. */
const AUDIT_RESULT_LABEL = {
  success: "Succeeded",
  failure: "Failed",
  partial: "Partially applied",
  indeterminate: "Outcome unknown — the action may or may not have taken effect; the target is blocked until acknowledged"
};

function auditResultLabel(result) {
  return AUDIT_RESULT_LABEL[result] || result;
}

function auditResultKind(result) {
  if (result === "success") return "ok";
  if (result === "failure") return "danger";
  if (result === "indeterminate") return "unknown";
  return "warn";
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

/* Runtime condition badges — the named operational vocabulary. A rounded pill in
   condensed caps with an icon and a readable label — same family as the status
   pill but lower-key: these describe a condition, they are not the headline
   status. Canonical CSS: ui_kits/console/badges.css (.badge). */
const BADGE_MAP = {
  "image-digest-drift": { cls: "drift", icon: "git-compare", label: "Digest drift", tip: "Running digest differs from the declared reference." },
  "rollback-detected": { cls: "rollback", icon: "undo-2", label: "Rollback detected", tip: "An update was rolled back to the previous spec." },
  "unmanaged-resource": {
    cls: "unmanaged",
    icon: "circle-help",
    label: "Unmanaged",
    tip: "Not declared in IaC — Runhold observes but does not manage it."
  },
  "orphaned-compose-container": {
    cls: "orphaned",
    icon: "unplug",
    label: "Orphaned container",
    tip: "The container's configured Compose project no longer declares its service."
  },
  "agent-offline": { cls: "agent", icon: "wifi-off", label: "Agent offline", tip: "The node's agent is unreachable; state may be stale." }
  // "manual-runtime-action" removed — a past operator action is an Activity-log
  // event, not a current runtime condition (review 3.2 / 10.2).
};

/* Runtime condition badge — one badge vocabulary with the status family: same chip
   shape, same casing, readable labels (review 2.3, accessibility.md). */
function ConditionBadge({ kind }) {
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
/* `text` turns the icon trigger into a labelled button (an icon then the text), named by its text. */
function OverflowMenu({ items, label, size = 15, btnClass = "iconact", text, icon = "more-horizontal" }) {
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
      <button ref={btnRef} className={btnClass} aria-label={text ? undefined : label || "More actions"} aria-haspopup="menu"
              aria-expanded={open} title={text ? undefined : "More actions"} onClick={(e) => {
        e.stopPropagation();
        setOpen((o) => !o);
      }}>
        <Icon name={icon} size={size} />{text}
      </button>
        {open && pos && ReactDOM.createPortal(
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
            </div>,
            document.body
        )}
    </span>
  );
}

/* Filter chip with a value menu — the canonical filter-bar control for
   single-select facets (activity log and other audit surfaces). The chip shows
   the facet name while unset and the chosen value once set, and turns selected
   so an active filter is never invisible. Same popover vocabulary as ⋯. */
function MenuChip({ chipClass, chipLabel, srLabel, menuLabel, icon, items, value, onChange }) {
  const [open, setOpen] = React.useState(false);
  const [pos, setPos] = React.useState(null);
  const menuRef = React.useRef(null);
  const btnRef = React.useRef(null);
  React.useEffect(() => {
    if (!open) return;
    const b = btnRef.current;
    if (b) {
      const r = b.getBoundingClientRect();
      setPos({ top: Math.round(r.bottom + 6), left: Math.round(r.left) });
    }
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
  return (
      <span className="ovf">
      <button ref={btnRef} className={chipClass} aria-haspopup="menu" aria-expanded={open}
              aria-label={srLabel} onClick={() => setOpen((o) => !o)}>
        {icon && <Icon name={icon} size={13} />}{chipLabel}<Icon name="chevron-down" size={13} />
      </button>
        {open && pos && (
            <div ref={menuRef} className="ovf-menu fc-menu" role="menu" aria-label={menuLabel}
                 style={{ position: "fixed", top: pos.top, left: pos.left }}>
              {items.map((o) => (
                  <button key={o.value} role="menuitemradio" aria-checked={o.value === value} className="ovf-item"
                          onClick={() => {
                            setOpen(false);
                            onChange && onChange(o.value);
                          }}>
                    {o.label}
                    {typeof o.n === "number" && <span className="fc-n">{o.n}</span>}
                    <span className="ovf-check">{o.value === value && <Icon name="check" size={15} />}</span>
                  </button>
              ))}
            </div>
        )}
    </span>
  );
}

function FilterChip({ label, value = "all", options, onChange, allLabel }) {
  const items = [{ value: "all", label: allLabel || label }].concat((options || []).filter(Boolean));
  const sel = items.find((o) => o.value === value) || items[0];
  return (
      <MenuChip chipClass={"chip filter" + (value !== "all" ? " on" : "")} chipLabel={sel.label}
                srLabel={label + ": " + sel.label} menuLabel={label} items={items} value={value} onChange={onChange} />
  );
}

/* Sort chip — presentation ORDER, not narrowing. There is no "unsorted" state,
   so it never takes the .on treatment that marks an active filter, and it
   renders in the bar's tail rather than in the facet run. */
function SortChip({ label = "Sort", value, options, onChange }) {
  const items = (options || []).filter(Boolean);
  const sel = items.find((o) => o.value === value) || items[0];
  return (
      <MenuChip chipClass="chip sort" icon="arrow-up-down" chipLabel={sel ? sel.label : label}
                srLabel={label + ": " + (sel ? sel.label : "default")} menuLabel={label} items={items} value={value} onChange={onChange} />
  );
}

/* ---- Filter bar ----------------------------------------------------------
   ONE bar shape for every list view, four control roles in a fixed order:
     1. <SearchInput>    free text
     2. <QuickFilters>   the ONE exclusive axis for the page — segmented and
                         counted, so "pick one of these" reads differently from
                         a facet menu
     3. <FilterChip>     single-select facet with many values (Type, Project…)
     4. .chip toggle     independent boolean narrowing ("Safe to remove")
   then Clear filters + the "X of Y" tally, pinned right. A page uses only the
   roles it needs, but never invents a fifth one. */
function QuickFilters({ label = "Quick filter", value, onChange, options }) {
  return (
      <span className="fb-seg" role="radiogroup" aria-label={label}>
      {(options || []).filter(Boolean).map((o) => (
          <button key={o.value} type="button" role="radio" className="seg" aria-checked={value === o.value}
                  onClick={() => onChange && onChange(o.value)}>
            {o.icon && <Icon name={o.icon} size={13} />}{o.label}
            {typeof o.n === "number" && <span className="n">{o.n}</span>}
          </button>
      ))}
    </span>
  );
}

function FilterBar({ label, children, dirty, onClear, shown, total, unit, sort }) {
  return (
      <div className="filterbar" role="group" aria-label={label}>
        {children}
        <span className="fb-tail">
        {sort}
          {dirty && onClear && (
              <button className="btn ghost sm" onClick={onClear}><Icon name="x" size={14} />Clear filters</button>
          )}
          <span className="fb-count" aria-live="polite">
          {shown} of {total}{unit ? " " + unit : ""}
        </span>
      </span>
      </div>
  );
}

/* Facet option list built from rows — value + label + count, "all" excluded
   (FilterChip prepends it). Values with no rows are dropped, so a menu never
   offers a filter that can only return nothing. */
function facetOptions(rows, get, label) {
  const seen = [];
  const n = {};
  (rows || []).forEach((r) => {
    const v = get(r);
    if (v == null || v === "") return;
    if (!(v in n)) {
      n[v] = 0;
      seen.push(v);
    }
    n[v]++;
  });
  return seen.sort().map((v) => ({ value: v, label: label ? label(v) : v, n: n[v] }));
}

/* ---- Presentation order (sort) --------------------------------------------
   The card grids had no defined order at all — they rendered in whatever order
   the projection returned, which reads as random. Sort is NOT a filter: it
   never changes WHICH cards you see, so it sits outside the filter bar's
   dirty/clear contract (Clear filters must not silently reorder the grid) and
   lives in .fb-tail, visually apart from the facet chips.

   Every grid defaults to "attention first", and that default is bucketed by
   health tier rather than finely ranked: a card only moves when it crosses a
   tier, which is exactly when a jump is informative. A fine-grained ranking
   would reshuffle the grid under the pointer on every poll. Name breaks ties
   inside a tier, so positions stay predictable. */
function cmpName(a, b) {
  return String(a == null ? "" : a).localeCompare(String(b == null ? "" : b), undefined, { numeric: true, sensitivity: "base" });
}

/* "40s ago" / "6h" / "2d" / "—" → minutes; unknown sorts last. A real
   projection orders on the timestamp behind these strings — the fixtures only
   carry the human form, so the sort key is parsed back out of it. */
const AGO_UNIT = { s: 1 / 60, m: 1, h: 60, d: 1440, w: 10080 };

function agoMinutes(s) {
  const m = /(\d+(?:\.\d+)?)\s*([smhdw])/.exec(String(s == null ? "" : s));
  return m ? parseFloat(m[1]) * AGO_UNIT[m[2]] : Infinity;
}

/* "164 MiB" / "1.2 GB" → MiB. Unit-aware, so 900 MiB never outranks 2 GiB. */
const SIZE_UNIT = { k: 1 / 1024, m: 1, g: 1024, t: 1048576 };

function sizeMiB(s) {
  const m = /(\d+(?:\.\d+)?)\s*([kmgt])/i.exec(String(s == null ? "" : s));
  return m ? parseFloat(m[1]) * SIZE_UNIT[m[2].toLowerCase()] : -1;
}

/* Apply a sort spec — { label, tier?, key?, dir? } — with name as the stable
   final tiebreak so equal keys never reorder between renders. */
function sortCards(rows, spec, name) {
  if (!spec) return rows;
  return [...rows].sort((a, b) => {
    if (spec.tier) {
      const t = spec.tier(a) - spec.tier(b);
      if (t) return t;
    }
    if (spec.key) {
      const va = spec.key(a), vb = spec.key(b);
      const c = typeof va === "number" && typeof vb === "number" ? va - vb : cmpName(va, vb);
      if (c) return (spec.dir || 1) * c;
    }
    return cmpName(name(a), name(b));
  });
}

/* Menu options straight off a sort map, in declaration order. */
function sortOptions(map) {
  return Object.keys(map).map((k) => ({ value: k, label: map[k].label }));
}

/* Force-refresh-against-policy eligibility — ONE definition, because the card
   overflow and the detail overflow must offer the same action for the same
   reasons (workloads.md § Progressive enrichment: "hidden until a Semver-pinned
   or Monitor state is present … digest-only pinned is not override-eligible").

   It was written as `update !== "available" && update !== "current"`, which also
   offered the override on states where forcing cannot do anything:
     - digest-pinned — the reference IS a digest, so there is no other digest to
       move to; overriding the policy changes nothing.
     - major — adopting a newer major is an IaC change, not a digest refresh.
     - registry-auth — the check itself failed to authenticate; forcing the
       dispatch cannot resolve a digest it was never able to read.
   Offering an override that provably no-ops is worse than hiding it: it invites
   an operator to bypass a policy for nothing. */
function forceRefreshEligible(w) {
  if (!w) return false;
  if (w.update === "monitor") return true;
  return w.update === "pinned" && w.pinKind !== "digest";
}

/* Stale-data marker — controller has not heard from the agent in-window. */
function Stale({ since }) {
  return (
      <span className="stale" title={"Last contact " + (since || "unknown") + " — data may be stale"}>
      <Icon name="clock-alert" size={12} />stale
    </span>
  );
}

/* Blocked action with an accessible reason (review 3.4). Renders aria-disabled
   (NOT disabled) so the control stays in the tab order: the reason tooltip
   shows on hover AND :focus-within, and is mirrored to assistive tech via
   aria-describedby. Use for every disabled-with-reason control. */
let _tipSeq = 0;

function BlockedBtn({ className = "btn secondary", icon, iconSize = 15, label, ariaLabel, reason, tipEnd }) {
  const idRef = React.useRef(null);
  if (!idRef.current) idRef.current = "blocked-tip-" + (++_tipSeq);
  return (
      <span className={"has-tip" + (tipEnd ? " tip-end" : "")}>
      <button type="button" className={className} aria-disabled="true"
              aria-describedby={reason ? idRef.current : undefined} aria-label={ariaLabel}
              onClick={(e) => {
                e.preventDefault();
                e.stopPropagation();
              }}>
        {icon && <Icon name={icon} size={iconSize} />}{label}
      </button>
        {reason && <span className="tip" role="tooltip" id={idRef.current}>{reason}</span>}
    </span>
  );
}

/* Copy affordance — a real button in the tab order (review 3.5): announced
   label, copies the FULL value (never a truncated display string — §7.2), and
   confirms with a glyph swap + polite live region. */
function Copyable({ text, value, what }) {
  const [copied, setCopied] = React.useState(false);
  const doCopy = () => {
    try {
      navigator.clipboard && navigator.clipboard.writeText(String(value != null ? value : text));
    } catch (e) {
    }
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };
  return (
      <span className="mono">
      {text}
        <button type="button" className={"copybtn" + (copied ? " copied" : "")} aria-label={"Copy " + (what || "value")} onClick={doCopy}>
        <Icon name={copied ? "check" : "copy"} size={13} />
      </button>
      <span className="sr-only" role="status" aria-live="polite">{copied ? "Copied " + (what || "value") : ""}</span>
    </span>
  );
}

/* The dataset's clock (data.js DATA_NOW): a fixture that states only an age
   ("40s ago") is dated back from it, so its <time> still carries the absolute. */
const KIT_NOW = Date.parse("2026-06-03T14:05:00Z");
const AGE_UNIT_MS = { s: 1000, m: 60000, h: 3600000, d: 86400000 };

function absFromRel(rel) {
  if (rel === "now" || rel === "just now") return new Date(KIT_NOW);
  const m = /^(\d+)([smhd]) ago$/.exec(rel || "");
  return m ? new Date(KIT_NOW - Number(m[1]) * AGE_UNIT_MS[m[2]]) : null;
}

/* Relative timestamp — "4m ago" displayed, absolute on hover + a machine
   datetime (review 4.5). One component so the rel↔abs convention can't drift.
   Given only an age, the absolute is derived from the dataset's clock; mono={false}
   keeps an age in a sans cell set like its neighbours. */
function RelTime({ rel, abs, dateTime, className, mono = true }) {
  const derived = !abs && absFromRel(rel);
  const a = abs || (derived ? derived.toISOString().slice(0, 16).replace("T", " ") + " UTC" : undefined);
  return (
      <time className={"reltime" + (mono ? " mono" : "") + (className ? " " + className : "")}
            dateTime={dateTime || (derived ? derived.toISOString() : (a || "").replace(" ", "T"))} title={a}>
        {rel || abs}
      </time>
  );
}

/* Pagination footer — table variant (review 4.1): range label + prev/next.
   For stream-style lists use the .pager.stream / load-older pattern instead
   (see Activity in MiscViews.jsx). */
function Pager({ page, pageSize, total, onPage, loading }) {
  const start = total === 0 ? 0 : page * pageSize + 1;
  const end = Math.min(total, (page + 1) * pageSize);
  return (
      <div className="pager">
        {loading && <div className="progress-top" aria-hidden="true"><i /></div>}
        <span className="pg-range" aria-live="polite">{start}–{end} of {total}</span>
        <span className="pg-ctl">
        <button className="iconact" aria-label="Previous page" disabled={page === 0} onClick={() => onPage(page - 1)}><Icon name="chevron-left"
                                                                                                                            size={15} /></button>
        <button className="iconact" aria-label="Next page" disabled={end >= total} onClick={() => onPage(page + 1)}><Icon name="chevron-right"
                                                                                                                          size={15} /></button>
      </span>
      </div>
  );
}

/* Sortable column header (review 4.2) — aria-sort on the th, whole content is
   the toggle button. Cycle: unsorted → asc → desc → unsorted. */
function SortTh({ label, k, sort, onSort, num, width }) {
  const active = sort && sort.key === k;
  const dirWord = active ? (sort.dir === 1 ? "ascending" : "descending") : "none";
  return (
      <th className={"sortable" + (num ? " num" : "")} aria-sort={dirWord} style={width ? { width } : undefined}>
        <button type="button" className="th-sort" onClick={() => onSort(k)}
                title={active ? "Sorted " + dirWord + " — click to " + (sort.dir === 1 ? "reverse" : "clear") : "Sort by " + label}>
          {label}
          <Icon name={active ? (sort.dir === 1 ? "arrow-up" : "arrow-down") : "arrow-up-down"} size={12} />
        </button>
      </th>
  );
}

function sortRows(rows, sort) {
  if (!sort || !sort.key) return rows;
  return [...rows].sort((a, b) => {
    const va = a[sort.key], vb = b[sort.key];
    const na = parseFloat(va), nb = parseFloat(vb);
    const bothNum = !isNaN(na) && !isNaN(nb);
    const c = bothNum ? na - nb : String(va == null ? "" : va).localeCompare(String(vb == null ? "" : vb));
    return sort.dir * c;
  });
}

/* Reconnect countdown — honest about backoff (review §7.6): "retry in 4s ·
   attempt 3", mono/tabular. Backoff doubles per attempt, capped at 16s. */
function RetryCountdown({ initial = 4, attempt: a0 = 3 }) {
  const [left, setLeft] = React.useState(initial);
  const [attempt, setAttempt] = React.useState(a0);
  const delayRef = React.useRef(initial);
  React.useEffect(() => {
    const id = setInterval(() => {
      setLeft((s) => {
        if (s > 1) return s - 1;
        delayRef.current = Math.min(16, delayRef.current * 2);
        setAttempt((a) => a + 1);
        return delayRef.current;
      });
    }, 1000);
    return () => clearInterval(id);
  }, []);
  return <span className="mono tnum">retry in {left}s · attempt {attempt}</span>;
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
            <div className="skel" style={{ width: 28, height: 28, borderRadius: "var(--radius-sm)" }} />
            <div className="skel" style={{ width: 120, height: 13 }} />
            <div className="skel" style={{ width: 220, height: 13 }} />
            <div className="skel" style={{ width: 70, height: 18, marginLeft: "auto", borderRadius: "var(--radius-full)" }} />
          </div>
          {Array.from({ length: rows }).map((_, i) => (
              <div className="skel-row" key={i}>
                <div className="skel" style={{ width: 28, height: 28, borderRadius: "var(--radius-sm)" }} />
                <div className="skel" style={{ width: 90 + (i % 3) * 30, height: 13 }} />
                <div className="skel" style={{ width: 200, height: 13 }} />
                <div className="skel" style={{ width: 64, height: 18, marginLeft: "auto", borderRadius: "var(--radius-full)" }} />
              </div>
          ))}
        </div>
      </div>
  );
}

/* Empty state — invites the next action, never implies Runhold authors IaC. */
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

Object.assign(window, { auditResultLabel, auditResultKind, ReleaseBadge, ReleasePill, hasNewRelease, releaseLatest, projectOf, QuickFilters, FilterBar, facetOptions });
Object.assign(window, {
  containerReading,
  workloadHealth,
  HealthPill,
  Pill,
  StatusPill,
  StatusBadge,
  UpdateBadge,
  AgentPill,
  ConditionBadge,
  Stale,
  Skeleton,
  Empty,
  SearchInput,
  Copyable,
  OverflowMenu,
  FilterChip,
  BlockedBtn,
  RelTime,
  Pager,
  SortTh,
  sortRows,
  MenuChip,
  SortChip,
  forceRefreshEligible,
  sortCards,
  sortOptions,
  cmpName,
  agoMinutes,
  sizeMiB,
  RetryCountdown,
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

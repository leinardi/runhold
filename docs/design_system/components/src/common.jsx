/* Runhold Design System — common.jsx
   First written in the console's common.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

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

/* Shared primitives for the Runhold console */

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
  rejected: { cls: "danger", icon: "circle-x", label: "Rejected" },
  paused: { cls: "neutral", icon: "pause", label: "Paused" },
  "update-paused": { cls: "warn", icon: "pause", label: "Update paused" },
  updating: { cls: "info", icon: "loader", label: "Updating" },
  starting: { cls: "info", icon: "loader", label: "Starting" },
  pending: { cls: "info", icon: "loader", label: "Pending" },
  restarting: { cls: "warn", icon: "rotate-cw", label: "Restarting" },
  stopped: { cls: "neutral", icon: "square", label: "Stopped" }
};

/* A container's badge status, read in containers.md's fixed order, where a failure outranks every
   neutral reading: a dead container, a created one with an engine error or a non-zero exit, an
   OOM kill, and a failed or rejected Swarm task are Failed; exit 0 is Complete, a normal end state;
   exit 137 or 143 (docker stop, Runhold's Stop, compose stop) is Stopped; any other exit, or none
   reported, is Failed, because unknown is not success. Every other state reads as itself. */
function containerStatusOf(c) {
  const exit = c.exitCode;
  if (c.state === "dead") return "failed";
  if (c.state === "created") return c.taskErr || (exit != null && exit !== 0) ? "failed" : "pending";
  if (c.oomKilled) return "failed";
  if (c.state === "failed" || c.state === "rejected") return "failed";
  if (c.state !== "exited") return c.state;
  if (exit === 0) return "complete";
  if ((exit === 137 || exit === 143) && !c.taskErr) return "stopped";
  return "failed";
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
  "registry-auth": {
    cls: "u-auth",
    icon: "lock",
    label: "Registry auth failed",
    short: "Auth failed",
    tip: "Could not authenticate to the registry to check for updates."
  }
};

/* `compact` holds the badge to one line in a dense table (the Images tab): the
   version range moves to the tooltip, since the Release pill beside it names the
   newer version, and a label that names its context takes its short form, since
   the Failure column beside it names the registry's failure. */
function UpdateBadge({ update, from, to, stale, compact }) {
  const m = UPDATE_BADGE[update];
  if (!m) return null;
  const range = update === "major" && from && to ? ` — ${from} → ${to}` : "";
  const label = compact ? (m.short || m.label) : m.label + range;
  const own = compact ? m.tip + range : m.tip;
  // When the owning agent is offline the update signal is registry-derived and
  // can't be reconciled against live runtime — grey it out and say so (3.1).
  const tip = stale ? own + " Agent offline — this is registry data and may be stale." : own;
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

/* A release check that could not answer says so in the workload's Image &
   update section; nothing newer, a digest pin or detection turned off say
   nothing there, since the update state already covers them. */
const RELEASE_UNANSWERED = {
  "check-failed": "Release check failed — Runhold could not list this repository's tags, so it does not know whether a newer version exists.",
  "scheme-not-understood": "Version scheme not read — the running tag is not a version Runhold reads, so nothing was compared."
};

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
  // The kind alone: the column header already says Release ("Major · 17.0").
  "patch-available": "Patch",
  "minor-available": "Minor",
  "major-available": "Major",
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

/* Workload / owner type chip — one label form per type, everywhere it appears
   (list, detail header, owner column). `lg` is the detail-header size. */
function TypeChip({ lg, children }) {
  return <span className={"typechip" + (lg ? " lg" : "")}>{children}</span>;
}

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
      <span className={"d" + (pulse && status === "online" ? " heartbeat" : "")} />
        {m.label}
    </span>
  );
}

/* The API's audit result vocabulary, named and coloured as the console does
   (useAuditResultLabel, ActivityRow): a result is never colour alone, and
   "indeterminate" — the mutation may or may not have taken effect — cannot
   be guessed from a swatch. Anything unrecognised reads as a warning. */
const AUDIT_RESULT_LABEL = {
  success: "Succeeded",
  failure: "Failed",
  partial: "Partially applied",
  indeterminate: "Outcome unknown"
};

function auditResultLabel(result) {
  return AUDIT_RESULT_LABEL[result] || "Unrecognised result";
}

function auditResultKind(result) {
  return result === "success" ? "ok" : result === "failure" ? "danger" : result === "indeterminate" ? "muted" : "warn";
}

/* Runtime condition badges — the named operational vocabulary. A rounded pill in
   condensed caps with an icon and a readable label — same family as the status
   pill but lower-key: these describe a condition, they are not the headline
   status. Canonical CSS: components/styles/badges.css (.badge). */
const BADGE_MAP = {
  "disk-pressure": { cls: "agent", icon: "hard-drive", label: "Disk pressure", tip: "Used disk is at or above 85% — the disk-pressure threshold." },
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
function ConditionBadge({ kind, title }) {
  const m = BADGE_MAP[kind];
  if (!m) return null;
  return (
      <span className={"badge " + m.cls} title={title || m.tip}>
      <Icon name={m.icon} size={12} />
        {m.label}
    </span>
  );
}

/* Overflow (⋯) menu — the canonical home for rare/destructive actions
   (workloads.md § Quick Actions). A real dropdown so ⋯ is never one hidden
   action; destructive items open the preflight, never run inline. */
/* `text` (with `icon`) makes a labelled trigger, such as Activity's Export menu;
   without it the trigger is the bare ⋯. */
function OverflowMenu({ items, label, size = 15, btnClass = "iconact", text, icon }) {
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
      <button ref={btnRef} className={btnClass} aria-label={label || text || "More actions"} aria-haspopup="menu" aria-expanded={open}
              title={text ? undefined : "More actions"} onClick={(e) => {
        e.stopPropagation();
        setOpen((o) => !o);
      }}>
        <Icon name={icon || "more-horizontal"} size={size} />{text}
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

/* Relative timestamp — "4m ago" displayed, absolute on hover + a machine
   datetime (review 4.5). One component so the rel↔abs convention can't drift.
   Given only an age, it dates the age back from the dataset's clock, so every
   row time has its absolute form; mono={false} keeps an age in a sans cell. */
const DATASET_NOW = Date.parse("2026-06-03T14:05:00Z"); // web/src/demo/data.js DATA_NOW
const REL_UNIT_MS = { s: 1000, m: 60000, h: 3600000, d: 86400000, w: 604800000 };

function absFromRel(rel) {
  const s = String(rel || "").trim().toLowerCase();
  if (s === "now" || s === "just now") return new Date(DATASET_NOW);
  const m = /^(\d+)\s*([smhdw])[a-z]*\s+ago$/.exec(s);
  return m ? new Date(DATASET_NOW - Number(m[1]) * REL_UNIT_MS[m[2]]) : null;
}

function RelTime({ rel, abs, dateTime, className, mono = true }) {
  const dated = !abs && !dateTime ? absFromRel(rel) : null;
  return (
      <time className={"reltime" + (mono ? " mono" : "") + (className ? " " + className : "")}
            dateTime={dateTime || (dated ? dated.toISOString() : (abs || "").replace(" ", "T"))}
            title={abs || (dated ? dated.toISOString().slice(0, 16).replace("T", " ") + " UTC" : undefined)}>
        {rel || abs}
      </time>
  );
}

/* A run's instant in the viewer's zone, "YYYY-MM-DD HH:MM", as the console's LocalStamp prints
   every time a run happened (maintenance.md: run times read in the viewer's zone; only a cadence
   names the schedule's zone). The fixture writes run times in UTC, "YYYY-MM-DD HH:MM[:SS]". */
function utcDateOf(t) {
  const s = String(t || "").trim();
  if (!s) return null;
  const d = new Date(s.replace(" ", "T") + (/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? "" : "Z"));
  return Number.isNaN(d.getTime()) ? null : d;
}

function localStampOf(t) {
  const d = utcDateOf(t);
  if (!d) return "—";
  const p = (n) => String(n).padStart(2, "0");
  return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes());
}

function LocalStamp({ at, className, mono = true }) {
  const d = utcDateOf(at);
  if (!d) return <span className={"reltime" + (className ? " " + className : "")}>—</span>;
  return (
      <time className={"reltime" + (mono ? " mono" : "") + (className ? " " + className : "")} dateTime={d.toISOString()}
            title={d.toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", timeZoneName: "short" })}>
        {localStampOf(at)}
      </time>
  );
}

/* Pagination footer — table variant (review 4.1): range label + prev/next.
   For stream-style lists use the .pager.stream / load-older pattern instead
   (see Activity in MiscViews.jsx). */
function Pager({ page, pageSize, total, onPage, loading, stream = false, shown, endLabel, moreLabel = "Load older", onMore }) {
  /* Stream mode (the Activity log): "1–N of M" plus a load-more button, or the
     end-of-log marker once everything is shown. */
  if (stream) {
    return (
        <div className="pager stream" aria-live="polite">
          {loading && <div className="progress-top" aria-hidden="true"><i /></div>}
          <span className="pg-range">1–{shown} of {total}</span>
          {endLabel
              ? <span className="pg-end"><Icon name="flag" size={12} />{endLabel}</span>
              : <Button variant="ghost" size="sm" icon="history" disabled={loading} onClick={onMore}>{moreLabel}</Button>}
        </div>
    );
  }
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
function Empty({ icon = "inbox", title, body, cta, ctaIcon, onCta, tone, plain = false, children }) {
  /* `plain` drops the card (an empty state inside a panel that is already a
     surface, e.g. the logs / terminal panes); `tone` ("warn" | "danger") tints
     the glyph tile; `children` follow the body (a probe list, a recovery form). */
  const inner = (
      <div className="empty">
        <div className={"eg" + (tone ? " " + tone : "")}><Icon name={icon} size={20} /></div>
        <div className="et">{title}</div>
        {body && <div className="em">{body}</div>}
        {children}
        {cta && <Button size="sm" icon={ctaIcon} style={{ marginTop: "var(--space-1)" }} onClick={onCta}>{cta}</Button>}
      </div>
  );
  return plain ? inner : <div className="card">{inner}</div>;
}

/* Shared filter-bar search input — one look for filtering every list view
   (Workloads / Containers / Resources / Nodes). Mirrors the Activity search. */
function SearchInput({ value = "", onChange, placeholder, width = 240, disabled = false, meta }) {
  /* `width` is the preferred width in px, or "fill" to take the toolbar's free space;
     `disabled` keeps the field visible but inert (logs a driver can't expose);
     `meta` is a trailing read-out such as a match count. */
  return (
      <div className="logs-search filter-search" style={width === "fill" ? undefined : { flex: "1 1 " + width + "px", maxWidth: width }}>
        <Icon name="search" size={14} />
        <input placeholder={placeholder} value={value} disabled={disabled} onChange={(e) => onChange && onChange(e.target.value)} aria-label={placeholder} />
        {meta}
        {value && !disabled && <button className="search-clear" aria-label="Clear search" onClick={() => onChange("")}><Icon name="x" size={13} /></button>}
      </div>
  );
}

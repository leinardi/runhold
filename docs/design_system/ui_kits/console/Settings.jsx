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

/* Settings — "boring and not used daily" (activity-settings.md). Sections:
   Authentication / RBAC / Agents / Registries / Notifications / Maintenance
   config source / Terminal policy / Audit sinks / Appearance. Appearance owns
   the theme selector (theming-and-i18n.md → "lives under Settings → Appearance").

   The panel height is content-driven: sections carry different amounts of
   configuration, so each renders at its own natural height. Appearance is
   fully interactive; Registries shows a real-shaped read-only surface (no
   in-console editor — config is file-defined). Notifications, Terminal
   policy, and Audit sinks demonstrate the in-panel empty state for
   file-defined or deferred config; the remainder are honest placeholders. */
const SETTINGS_SECTIONS = [
  { id: "authentication", label: "Authentication", icon: "shield" },
  { id: "rbac", label: "RBAC", icon: "users" },
  { id: "agents", label: "Agents", icon: "radio" },
  { id: "registries", label: "Registries", icon: "package" },
  { id: "notifications", label: "Notifications", icon: "bell" },
  { id: "maintenance", label: "Maintenance config source", icon: "git-branch" },
  { id: "terminal", label: "Terminal policy", icon: "terminal-square" },
  { id: "audit", label: "Audit sinks", icon: "archive" },
  { id: "appearance", label: "Appearance", icon: "palette" }
];

/* Section header: title + description on the left, optional action on the right. */
function SecHead({ title, desc, action }) {
  return (
      <div className="set-sechead">
        <div>
          <div className="h">{title}</div>
          {desc && <div className="d">{desc}</div>}</div>
        {action && <div className="right">{action}</div>}
      </div>
  );
}

/* A single labelled control row (label + help on the left, control on the right). */
function SetRow({ label, help, children }) {
  return (
      <div className="set-row">
        <div>
          <div className="set-label">{label}</div>
          {help && <div className="set-help">{help}</div>}</div>
        {children}
      </div>
  );
}

function Seg({ options, value, onChange, ariaLabel }) {
  return (
      <div className="seg" role="radiogroup" aria-label={ariaLabel}>
        {options.map(([v, lbl, ic]) => (
            <button key={v} role="radio" aria-checked={value === v} className={"seg-btn" + (value === v ? " on" : "")} onClick={() => onChange(v)}>
              {ic && <Icon name={ic} size={14} />}{lbl}
            </button>
        ))}
      </div>
  );
}

function Switch({ checked, onChange, label }) {
  return (
      <button role="switch" aria-checked={checked} aria-label={label} className={"switch" + (checked ? " on" : "")}
              onClick={() => onChange(!checked)}>
        <span className="knob" />
      </button>
  );
}

/* ---- Appearance ---------------------------------------------------------- */
function AppearanceSection({ theme, onTheme, reducedMotion, onReducedMotion, density, onDensity }) {
  return (
      <div>
        <SecHead title="Appearance" desc="Personal display preferences, stored per browser — they never change cluster configuration." />
        <SetRow label="Theme" help="System follows your device appearance; Light and Dark override it.">
          <Seg ariaLabel="Theme" value={theme} onChange={onTheme}
               options={[["system", "System", "monitor"], ["light", "Light", "sun"], ["dark", "Dark", "moon"]]} />
        </SetRow>
        <SetRow label="Reduce motion"
                help="Skeleton shimmer and transitions degrade to fades; drawers appear instantly. Defaults to your system preference.">
          <Switch label="Reduce motion" checked={reducedMotion} onChange={onReducedMotion} />
        </SetRow>
        <SetRow label="Density" help="Comfortable spacing suits most operators; compact fits more rows on screen.">
          <Seg ariaLabel="Density" value={density} onChange={onDensity}
               options={[["comfortable", "Comfortable"], ["compact", "Compact"]]} />
        </SetRow>
      </div>
  );
}

/* ---- Registries — content-rich table surface ----------------------------- */
const REGISTRIES = [
  { host: "docker.io", auth: "Anonymous", scope: "Library + public", images: 3, status: "ok" },
  { host: "dhi.io", auth: "Token", scope: "Hardened base images", images: 1, status: "ok" },
  { host: "ghcr.io/acme", auth: "PAT", scope: "acme private", images: 1, status: "danger", note: "401 — token expired" }
];

function RegistriesSection() {
  return (
      <div>
        <SecHead title="Registries"
                 desc="Registries Runhold pulls from to check for digest updates, configured via the controller's config file — there is no in-console editor. Anonymous registries need no secret; private ones authenticate with a token or PAT stored as a cluster secret." />
        <div className="tbl-wrap" style={{ marginTop: "var(--space-3)" }}>
          <table className="tbl">
            <thead>
            <tr>
              <th>Registry</th>
              <th>Auth</th>
              <th>Scope</th>
              <th className="num">Images</th>
              <th>Status</th>
            </tr>
            </thead>
            <tbody>
            {REGISTRIES.map((r) => (
                <tr key={r.host}>
                  <th scope="row" className="rowhead"><span className="mono" style={{ fontFamily: "var(--font-mono)" }}>{r.host}</span></th>
                  <td>{r.auth}</td>
                  <td style={{ color: "var(--fg-muted)" }}>{r.scope}</td>
                  <td className="num">{r.images}</td>
                  <td>{r.status === "danger"
                      ? <Pill variant="danger">{r.note}</Pill>
                      : <Pill variant="ok">Connected</Pill>}</td>
                </tr>
            ))}
            </tbody>
          </table>
        </div>
        <div className="card-b scope" style={{ marginTop: "var(--space-3-5)" }}>
          <Icon name="info" size={14} />
          <span>Tokens are stored as cluster secrets and never displayed. A failing registry only blocks update checks for its own images.</span>
        </div>
      </div>
  );
}

/* ---- Terminal policy — policy is file-defined, so what this section offers
   is the live sessions it produced plus the one intervention over them.
   Session contents are never recorded, permanently, not just "not yet
   implemented" — see AGENTS.md "Never log/store/export ... terminal session
   contents." No recording-level control is ever offered here. */
const TERMINAL_SESSIONS = [
  {
    id: "4f1c0a2e",
    container: "jellyfin",
    node: "castor",
    owner: "roberto",
    shell: "/bin/bash",
    state: "attached",
    started: "18m ago",
    lastInput: "40s ago",
  },
  {
    id: "7b2d5e14",
    container: "qbittorrent",
    node: "pollux",
    owner: "roberto",
    shell: "/bin/sh",
    state: "detached",
    started: "2h ago",
    lastInput: "26m ago",
  },
];

function TerminalSection() {
  return (
      <div>
        <SecHead title="Terminal policy"
                 desc="Governs in-browser shell access to containers. Admin-only." />
        <div className="set-help" style={{ marginTop: "var(--space-2)" }}>
          Session policy — shell candidates, idle timeout, lifetime and limits — is file-defined and read at startup. This page lists what is
          running now.
        </div>
        <div className="tbl-wrap" style={{ marginTop: "var(--space-3)" }}>
          <table className="tbl">
            <thead>
            <tr>
              <th>Container</th>
              <th>Node</th>
              <th>Owner</th>
              <th>Shell</th>
              <th>State</th>
              <th>Started</th>
              <th>Last input</th>
              <th className="col-actions">Actions</th>
            </tr>
            </thead>
            <tbody>
            {TERMINAL_SESSIONS.map((s) => (
                <tr key={s.id}>
                  <th scope="row" className="rowhead">{s.container}</th>
                  <td style={{ color: "var(--fg-muted)" }}>{s.node}</td>
                  <td>{s.owner}</td>
                  <td><span className="mono" style={{ fontFamily: "var(--font-mono)" }}>{s.shell}</span></td>
                  {/* Detached is neutral: a session nobody is attached to is the resting state of a
                      resumable session, not a fault. */}
                  <td>{s.state === "attached" ? <Pill variant="ok">attached</Pill> : <Pill variant="neutral">detached</Pill>}</td>
                  <td style={{ color: "var(--fg-muted)" }}>{s.started}</td>
                  <td style={{ color: "var(--fg-muted)" }}>{s.lastInput}</td>
                  <td className="col-actions">
                    <button className="btn danger sm" aria-label={`End session on ${s.container}`}>
                      <Icon name="square" size={13} />End session
                    </button>
                  </td>
                </tr>
            ))}
            </tbody>
          </table>
        </div>
        <div className="card-b scope" style={{ marginTop: "var(--space-3-5)" }}>
          <Icon name="info" size={14} />
          <span>Only the identity that started a session may attach to it; any admin may see one here and end it. Ending stops Runhold managing
            the session and asks the node agent to detach — it does not terminate the container process. Session contents are never recorded.</span>
        </div>
      </div>
  );
}

/* ---- Notifications — file-defined config, no in-console editor ----------- */
function NotificationsSection() {
  return (
      <div>
        <SecHead title="Notifications"
                 desc="Where Runhold sends operational alerts. Channels and routing are file-defined configuration — there is no in-console editor." />
        <SetEmpty icon="bell" title="File-defined configuration"
                  body="Configured via the controller's notifications: YAML — Email, Webhook, Gotify, and Apprise channels, with dedup and per-job routing." />
      </div>
  );
}

/* ---- In-panel empty state ------------------------------------------------- */
function SetEmpty({ icon, title, body, cta }) {
  return (
      <div className="set-empty">
        <div className="eg"><Icon name={icon} size={20} /></div>
        <div className="et">{title}</div>
        {body && <div className="em">{body}</div>}
        {cta && <button className="btn secondary sm" style={{ marginTop: "var(--space-1)" }}><Icon name="plus" size={14} />{cta}</button>}
      </div>
  );
}

function Settings({ initialSection, theme, onTheme, reducedMotion, onReducedMotion, density, onDensity }) {
  const [section, setSection] = React.useState(initialSection || "appearance");
  const meta = SETTINGS_SECTIONS.find((s) => s.id === section);

  function renderSection() {
    switch (section) {
      case "appearance":
        return <AppearanceSection {...{ theme, onTheme, reducedMotion, onReducedMotion, density, onDensity }} />;
      case "registries":
        return <RegistriesSection />;
      case "terminal":
        return <TerminalSection />;
      case "notifications":
        return <NotificationsSection />;
      case "audit":
        return (
            <div>
              <SecHead title="Audit sinks"
                       desc="Forward the audit log to an external system for retention and compliance. The in-console log is always available regardless of sinks." />
              <SetEmpty icon="archive" title="No audit sinks configured"
                        body="Every privileged action is still recorded in the console audit log. Add a sink to stream those events to syslog, an S3 bucket, or an HTTP endpoint."
                        cta="Add sink" />
            </div>
        );
      default:
        return (
            <div>
              <SecHead title={meta.label}
                       desc="Part of the settings information architecture from the spec." />
              <SetEmpty icon={meta.icon} title={meta.label}
                        body="Part of the settings information architecture from the spec — a placeholder for the real configuration surface." />
            </div>
        );
    }
  }

  return (
      <div>
        <div className="page-head">
          <div><h1>Settings</h1>
            <div className="sub">Cluster-wide configuration · most operators rarely need to be here</div>
          </div>
        </div>

        <div className="settings-grid">
          <nav className="settings-nav" aria-label="Settings sections">
            {SETTINGS_SECTIONS.map((s) => (
                <button key={s.id} className={"set-item" + (section === s.id ? " active" : "")} aria-current={section === s.id ? "true" : undefined}
                        onClick={() => setSection(s.id)}>
                  <Icon name={s.icon} size={16} />{s.label}
                </button>
            ))}
          </nav>

          <div className="card settings-panel">
            <div className="card-b">{renderSection()}</div>
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { Settings });

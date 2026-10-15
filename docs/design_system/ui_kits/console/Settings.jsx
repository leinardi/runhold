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
                help="Skeleton shimmer and transitions degrade to fades; the runtime panel appears instantly. Defaults to your system preference.">
          <Switch label="Reduce motion" checked={reducedMotion} onChange={onReducedMotion} />
        </SetRow>
        <SetRow label="Density" help="Comfortable spacing suits most operators; compact fits more rows on screen.">
          <Seg ariaLabel="Density" value={density} onChange={onDensity}
               options={[["comfortable", "Comfortable"], ["compact", "Compact"]]} />
        </SetRow>
      </div>
  );
}

/* ---- Registries — the configured private registry hosts -------------------
   What the API reports (ServerInfo.registryHosts): hostnames only. Auth kind,
   scope, image count and status are not reported per registry, and credentials
   are never shown. */
const REGISTRY_HOSTS = ["dhi.io", "ghcr.io"];

function RegistriesSection() {
  return (
      <div>
        <SecHead title="Registries"
                 desc="Private registries Runhold authenticates to when it checks for digest updates, configured in the controller's config file — there is no in-console editor. A registry not listed here is checked anonymously." />
        <div className="tbl-wrap" style={{ marginTop: "var(--space-3)" }}>
          <table className="tbl">
            <thead>
            <tr>
              <th>Host</th>
            </tr>
            </thead>
            <tbody>
            {REGISTRY_HOSTS.map((host) => (
                <tr key={host}>
                  <td className="mono">{host}</td>
                </tr>
            ))}
            </tbody>
          </table>
        </div>
        <div className="card-b scope" style={{ marginTop: "var(--space-3-5)" }}>
          <Icon name="info" size={14} />
          <span>Credentials are read from secret files or environment variables and never displayed. A failing registry only blocks update checks for its own images.</span>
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
    container: "media-jellyfin-1",
    node: "pollux",
    owner: "roberto",
    shell: "/bin/bash",
    state: "attached",
    started: "18m ago",
    lastInput: "40s ago"
  },
  {
    id: "7b2d5e14",
    container: "open-speed-test",
    node: "castor",
    owner: "roberto",
    shell: "/bin/sh",
    state: "detached",
    started: "2h ago",
    lastInput: "26m ago"
  }
];

function TerminalSection({ onEndSession, onOpenContainer }) {
  const [ended, setEnded] = React.useState({});
  const end = (t) => onEndSession && onEndSession(t, () => setEnded((e) => ({ ...e, [t.id]: true })));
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
                  {/* The container a session runs in opens its detail, as every container name in a table does. */}
                  <th scope="row" className="rowhead">
                    <a className="inst-link" href={"#/containers/" + s.container}
                       onClick={(e) => { e.preventDefault(); onOpenContainer && onOpenContainer(s.container); }}>{s.container}</a>
                  </th>
                  {/* The node by its chip, as other tables name a node; the shell is a path, in mono. */}
                  <td><span className="nodechip">{s.node}</span></td>
                  <td>{s.owner}</td>
                  <td className="mono" style={{ fontSize: "var(--text-caption)" }}>{s.shell}</td>
                  {/* Detached is neutral: a session nobody is attached to is the resting state of a
                      resumable session, not a fault. */}
                  <td>{ended[s.id] ? <Pill variant="danger">ended</Pill> : s.state === "attached" ? <Pill variant="ok">attached</Pill> :
                      <Pill variant="neutral">detached</Pill>}</td>
                  <td style={{ color: "var(--fg-muted)" }}><RelTime rel={s.started} mono={false} /></td>
                  <td style={{ color: "var(--fg-muted)" }}><RelTime rel={s.lastInput} mono={false} /></td>
                  <td className="col-actions">
                    {ended[s.id]
                        ? <span style={{ color: "var(--fg-faint)", fontSize: "var(--text-caption)" }}>Session ended</span>
                        : <button type="button" className="btn danger sm" onClick={() => end(s)}
                                  aria-label={"End session on " + s.container}>
                          <Icon name="log-out" size={13} />End session
                        </button>}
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

/* ---- Agents — the enrolment / fleet surface ------------------------------
   Deliberately NOT a second agent-health page: Nodes is where an operator reads
   whether a node's agent is reachable. This list is keyed by ENROLLED AGENT, so
   it is the only surface that can show an agent bound to no node (`tethys`) —
   the Nodes page is keyed by node and hides that row entirely. The topbar
   diagnostics roll-up counts the same list, so the two always agree.

   The agent build target comes from the controller build; skew against it is
   only visible on a fleet view, which is why it is a column here. */
const AGENT_TARGET_VERSION = "0.9.0";

/* Last error is a verbatim command/transport message of arbitrary length, so it
   is a click-to-expand disclosure rather than a tooltip: .has-tip is
   white-space: nowrap and would run a daemon-socket error off the viewport.
   Expanding also lets the message be copied, which is what an operator
   actually does with it. */
function AgentError({ agent, open, onToggle }) {
  if (!agent.lastError) return <span className="faint">—</span>;
  return (
      <button type="button" className="agent-err" aria-expanded={open} onClick={onToggle}
              aria-label={(open ? "Hide" : "Show") + " last error for " + agent.hostname}>
        <Icon name="circle-alert" size={13} />
        <span className="agent-err-t">{agent.lastError}</span>
        <Icon name={open ? "chevron-up" : "chevron-down"} size={13} />
      </button>
  );
}

function AgentsSection({ data, onRevokeAgent }) {
  const agents = (data && data.agents) || [];
  const [open, setOpen] = React.useState(null);
  const [revoked, setRevoked] = React.useState({});
  const revoke = (a) => onRevokeAgent && onRevokeAgent(a, () => setRevoked((r) => ({ ...r, [a.id]: "just now" })));
  /* When the credential was withdrawn — the fixture's own `revoked`, or this session's confirm.
     Revoking ends the session, so a just-revoked agent reads offline like the fixture does. */
  const revokedAt = (a) => revoked[a.id] || a.revoked || null;
  const unbound = agents.filter((a) => !a.node).length;
  const skewed = agents.filter((a) => a.version !== AGENT_TARGET_VERSION).length;
  const revokedCount = agents.filter((a) => revokedAt(a)).length;
  return (
      <div>
        <SecHead title="Agents"
                 desc={"Enrolment and lifecycle for the node agents. " + agents.length + " enrolled · target build " + AGENT_TARGET_VERSION + "."} />
        <div className="set-help" style={{ marginTop: "var(--space-2)" }}>
          Agent <b>health</b> is read on <b>Nodes</b> — this page is the fleet: who is enrolled, on what build, and bound to which node.
        </div>
        {(unbound > 0 || skewed > 0 || revokedCount > 0) && (
            <div className="card-b scope" style={{ marginTop: "var(--space-3)" }}>
              <Icon name="info" size={14} />
              <span>
                {unbound > 0 && <React.Fragment><b>{unbound} enrolled agent{unbound > 1 ? "s" : ""} bound to no node.</b> An agent can be enrolled
                  before it joins the Swarm, or outlive the node it ran on. Either way it still holds a credential, so it is counted and listed
                  here rather than hidden. </React.Fragment>}
                {skewed > 0 && <React.Fragment><b>{skewed} agent{skewed > 1 ? "s" : ""} on a different build than the controller.</b> A different
                  build is not an error. Runhold does not upgrade agents; upgrading one is a deployment change made outside it. </React.Fragment>}
                {revokedCount > 0 && <React.Fragment><b>{revokedCount > 1 ? revokedCount + " agents whose credentials were revoked."
                    : revokedCount + " agent whose credential was revoked."}</b> A revoked agent is kept so the history attached to it stays
                  readable. It cannot connect, and enrolling its hostname again reuses the same agent and issues a fresh token.</React.Fragment>}
              </span>
            </div>
        )}
        <div className="tbl-wrap" style={{ marginTop: "var(--space-3)" }}>
          <table className="tbl">
            <thead>
            <tr>
              <th>Hostname</th>
              <th>Node</th>
              <th>Status</th>
              <th>Build</th>
              <th>Enrolled</th>
              <th>Last seen</th>
              <th>Last error</th>
              <th className="col-actions"><span className="sr-only">Actions</span></th>
            </tr>
            </thead>
            <tbody>
            {agents.map((a) => (
                <React.Fragment key={a.id}>
                  <tr>
                    <th scope="row" className="rowhead mono">{a.hostname}</th>
                    {/* Absent, not blank: an unbound agent is a state to name, not a gap. */}
                    <td>{a.node ? <span className="mono" style={{ color: "var(--fg-muted)" }}>{a.node}</span> :
                        <Pill variant="warn">not bound</Pill>}</td>
                    {/* Beside the connection status, never instead of it: the pill still answers "is this host
                        talking to the controller", and the marker answers "may it". */}
                    <td>
                      <span style={{ display: "inline-flex", gap: "var(--space-1-5)", alignItems: "center" }}>
                        <AgentPill status={revokedAt(a) ? "offline" : a.status} />
                        {revokedAt(a) && <span title="This agent's credential was revoked; it can no longer connect."><Pill variant="danger">revoked</Pill></span>}
                      </span>
                    </td>
                    <td>
                      <span className="mono" style={{ color: "var(--fg-muted)" }}>{a.version}</span>
                      {a.version !== AGENT_TARGET_VERSION &&
                          <span className="agent-skew" title={"The controller build is " + AGENT_TARGET_VERSION}>differs</span>}
                    </td>
                    <td style={{ color: "var(--fg-muted)" }}>{a.enrolled}</td>
                    <td style={{ color: "var(--fg-muted)" }}><RelTime rel={a.lastSeen} mono={false} /></td>
                    <td className="agent-err-cell">
                      <AgentError agent={a} open={open === a.id} onToggle={() => setOpen((o) => o === a.id ? null : a.id)} />
                    </td>
                    <td className="col-actions">
                      {/* An already-revoked agent has nothing left to withdraw; when it was is the
                          useful answer in its place. */}
                      {revokedAt(a)
                          ? <span style={{ color: "var(--fg-faint)", fontSize: "var(--text-caption)" }}>Revoked <RelTime rel={revokedAt(a)} mono={false} /></span>
                          : <button type="button" className="btn danger sm" onClick={() => revoke(a)}
                                    aria-label={"Revoke credential for " + a.hostname}>
                            <Icon name="key-round" size={13} />Revoke
                          </button>}
                    </td>
                  </tr>
                  {open === a.id && a.lastError && (
                      <tr className="agent-err-row">
                        <td colSpan={8}>
                          <div className="agent-err-full">
                            <div className="k">Last error reported by <span className="mono">{a.hostname}</span></div>
                            <pre className="agent-err-pre">{a.lastError}</pre>
                            <Copyable value={a.lastError} what="Error message" />
                          </div>
                        </td>
                      </tr>
                  )}
                </React.Fragment>
            ))}
            </tbody>
          </table>
        </div>
        <div className="card-b scope" style={{ marginTop: "var(--space-3-5)" }}>
          <Icon name="info" size={14} />
          <span>Errors are reported verbatim as the agent received them — Runhold does not rewrite a daemon or transport message, because the exact
            text is the diagnostic. Revoking an agent's credential is an admin action behind a confirmation; re-enrolling the same hostname issues a new token.</span>
        </div>
      </div>
  );
}

/* ---- Authentication, RBAC, Maintenance config source — read-only views of
   what the controller's config file says. Auth mode, tokens and jobs are all
   file-defined, so none of these sections offers an edit. The fixture runs in
   api_tokens mode with two bearer-token files. */
const API_TOKENS = [
  { name: "admin-token", role: "admin" },
  { name: "ci-viewer", role: "viewer" },
];

function AuthenticationSection() {
  return (
      <div>
        <SecHead title="Authentication" desc="How the controller authenticates incoming requests." />
        <SetRow label="Auth mode" help="How the controller authenticates incoming requests.">
          <span style={{ fontSize: "var(--text-sm)", fontWeight: "var(--weight-medium)", whiteSpace: "nowrap" }}>
            API tokens (bearer token files)
          </span>
        </SetRow>
      </div>
  );
}

/* Role per token name, as the auth mode derives it; reverse_proxy lists its
   role map's actors the same way. */
function RbacSection() {
  return (
      <div>
        <SecHead title="RBAC" desc="Role assignments derived from the configured auth mode." />
        <div className="tbl-wrap" style={{ marginTop: "var(--space-3)" }}>
          <table className="tbl">
            <thead>
            <tr>
              <th>Actor / token name</th>
              <th>Role</th>
            </tr>
            </thead>
            <tbody>
            {API_TOKENS.map((tok) => (
                <tr key={tok.name}>
                  <td>{tok.name}</td>
                  <td><Pill variant={tok.role === "admin" ? "info" : "neutral"}>{tok.role === "admin" ? "Admin" : "Viewer"}</Pill></td>
                </tr>
            ))}
            </tbody>
          </table>
        </div>
      </div>
  );
}

function MaintenanceSourceSection() {
  return (
      <div>
        <SecHead title="Maintenance config source" desc="Where scheduled maintenance jobs are defined." />
        <SetEmpty icon="git-branch" title="File-defined configuration"
                  body="Maintenance jobs are file-defined configuration. A UI job editor arrives in a future release." />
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

function Settings({ data, initialSection, theme, onTheme, reducedMotion, onReducedMotion, density, onDensity, onRevokeAgent, onEndSession, onOpenContainer, onNav }) {
  const [section, setSection] = React.useState(initialSection || "appearance");

  function renderSection() {
    switch (section) {
      case "appearance":
        return <AppearanceSection {...{ theme, onTheme, reducedMotion, onReducedMotion, density, onDensity }} />;
      case "registries":
        return <RegistriesSection />;
      case "agents":
        return <AgentsSection data={data} onRevokeAgent={onRevokeAgent} />;
      case "terminal":
        return <TerminalSection onEndSession={onEndSession} onOpenContainer={onOpenContainer} />;
      case "authentication":
        return <AuthenticationSection />;
      case "rbac":
        return <RbacSection />;
      case "maintenance":
        return <MaintenanceSourceSection />;
      case "notifications":
        return <NotificationsSection />;
      case "audit":
        /* External sinks (webhook, syslog) are file configuration with no in-console editor; what this
           section can say is that the log exists and where to read it. */
        return (
            <div>
              <SecHead title="Audit sinks" desc="Every mutating action is written to the audit log." />
              <SetRow label="Audit log" help="All mutating actions are written to the audit log. View the full history on the Activity page.">
                <button type="button" className="btn secondary" onClick={() => onNav && onNav("activity")}>
                  <Icon name="external-link" size={14} />Go to Activity
                </button>
              </SetRow>
            </div>
        );
      default:
        return null;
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

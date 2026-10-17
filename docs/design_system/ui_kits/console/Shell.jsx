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

/* Sidebar + Topbar for the Runhold console.
   Navigation taxonomy is canonical per navigation.md (Main Navigation):
   Dashboard / Workloads / Containers / Resources / Nodes / Maintenance /
   Activity / Settings. navigation.md orders Resources BEFORE Nodes (both in the
   nav list and the layout diagram), so that is what ships here. Docs is NOT a
   nav item — docs are link targets from empty-state CTAs only. */
const NAV = [
  { id: "dashboard", label: "Dashboard", icon: "layout-dashboard", chord: "d" },
  { id: "workloads", label: "Workloads", icon: "boxes", chord: "w" },
  { id: "containers", label: "Containers", icon: "container", chord: "c" },
  { id: "resources", label: "Resources", icon: "network", chord: "r" },
  { id: "nodes", label: "Nodes", icon: "server", chord: "n" },
  { id: "maintenance", label: "Maintenance", icon: "calendar-clock", chord: "m" },
  { id: "activity", label: "Activity", icon: "history", chord: "a" },
  { id: "settings", label: "Settings", icon: "settings", chord: "s" }
];

/* Which top-level nav item a detail view belongs to. */
const VIEW_PARENT = { workload: "workloads", node: "nodes", container: "containers" };

/* Shared dismiss behaviour for the dropdowns below: outside click, Escape and
   resize all close. */
function usePopoverDismiss(open, close, refs) {
  React.useEffect(() => {
    if (!open) return;
    const inside = (t) => refs.some((r) => r.current && r.current.contains(t));
    const onDoc = (e) => {
      if (!inside(e.target)) close();
    };
    const onKey = (e) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onKey, true);
      window.removeEventListener("resize", close);
    };
  }, [open, close, refs]);
}

/* ═══ DEBUG ONLY — NOT PART OF THE PRODUCT ════════════════════════════════
   Sidebar demo-state switch: it fakes controller connectivity so this UI kit
   can be driven without a controller behind it (it keeps the connection-loss
   simulation that used to live on the health pill's click, now that the pill
   opens the real diagnostics menu). Do NOT ship this in production — no
   operator-facing control may fake connectivity.
   ════════════════════════════════════════════════════════════════════════ */
const SHELL_MODES = [
  ["auto", "Shell found (/bin/bash)", "First policy candidate exists — the normal path."],
  ["fallback", "Fallback (/bin/sh)", "bash missing, sh found — attach falls through the probe order."],
  ["none", "No shell found", "Every candidate missing — recovery state with a custom command."]
];

function DemoStatePanel({ connLost, onToggleConn, shellMode, onSetShellMode }) {
  const [open, setOpen] = React.useState(false);
  const btnRef = React.useRef(null);
  const popRef = React.useRef(null);
  const close = React.useCallback(() => setOpen(false), []);
  usePopoverDismiss(open, close, React.useMemo(() => [btnRef, popRef], []));
  const pick = (lost) => {
    if (lost !== connLost) onToggleConn();
    setOpen(false);
  };
  return (
      <div className="demo-wrap">
        <button ref={btnRef} className={"demo-btn" + (open ? " open" : "")} onClick={() => setOpen((o) => !o)}
                aria-haspopup="menu" aria-expanded={open} title="Demo state — demo build only">
          <Icon name="flask-conical" size={16} />
          <span className="lbl">Demo state</span>
          <span className={"demo-dot" + (connLost ? " bad" : "")} />
        </button>
        {open && (
            <div ref={popRef} className="demo-menu" role="menu" aria-label="Demo state">
              <div className="demo-hd">Controller connectivity</div>
              <button role="menuitemradio" aria-checked={!connLost} className={"demo-item" + (!connLost ? " on" : "")} onClick={() => pick(false)}>
                <span className="demo-dot" />Connected
                <span className="demo-check">{!connLost && <Icon name="check" size={15} />}</span>
              </button>
              <button role="menuitemradio" aria-checked={connLost} className={"demo-item" + (connLost ? " on" : "")} onClick={() => pick(true)}>
                <span className="demo-dot bad" />Controller unreachable
                <span className="demo-check">{connLost && <Icon name="check" size={15} />}</span>
              </button>
              <div className="demo-hd" style={{ marginTop: "var(--space-2)" }}>Terminal shell detection</div>
              {SHELL_MODES.map(([id, label, desc]) => (
                  <button key={id} role="menuitemradio" aria-checked={shellMode === id} title={desc}
                          className={"demo-item" + (shellMode === id ? " on" : "")} onClick={() => {
                    onSetShellMode(id);
                    setOpen(false);
                  }}>
                    <span className={"demo-dot" + (id === "none" ? " bad" : id === "fallback" ? " warn" : "")} />{label}
                    <span className="demo-check">{shellMode === id && <Icon name="check" size={15} />}</span>
                  </button>
              ))}
              <div className="demo-foot">Simulates the offline path (banner, cached data, disabled mutations) and what the terminal's
                automatic shell probe finds. Kit-only control.
              </div>
            </div>
        )}
      </div>
  );
}

function Sidebar({ view, onNav, attention, navOpen, onClose, connLost, onToggleConn, shellMode, onSetShellMode }) {
  const parent = VIEW_PARENT[view] || view;
  return (
      <nav className={"sidebar" + (navOpen ? " open" : "")} role="navigation" aria-label="Main">
        {/* The brand repeats the document title, so only the close button is exposed. */}
        <div className="brand">
          <img src="../../assets/logomark.svg" alt="" aria-hidden="true" />
          <span className="wm" aria-hidden="true">Run<b>hold</b></span>
          <button className="nav-close" aria-label="Close navigation" onClick={onClose}><Icon name="x" size={18} /></button>
        </div>

        <ul className="nav-list">
          {NAV.map((n) => {
            const active = parent === n.id;
            /* Attention-only, never a total; hidden at zero. The count is in the button's name,
               so the badge itself is aria-hidden or it would be read twice. */
            const badge = attention && attention[n.id] && attention[n.id].count > 0 ? attention[n.id] : null;
            const need = badge && (badge.count === 1 ? "1 item needs attention" : badge.count + " items need attention");
            return (
                <li key={n.id}>
                  <button
                      className={"nav-item" + (active ? " active" : "")}
                      aria-current={active ? "page" : undefined}
                      title={n.label}
                      aria-label={badge ? n.label + ", " + need : undefined}
                      onClick={() => {
                        onNav(n.id);
                        onClose && onClose();
                      }}
                  >
                    <Icon name={n.icon} size={17} />
                    <span className="lbl">{n.label}</span>
                    {badge && (
                        <span className={"warn-count" + (badge.error ? " err" : "")} title={need} aria-hidden="true">{badge.count}</span>
                    )}
                  </button>
                </li>
            );
          })}
        </ul>

        <div className="spacer" />
        {/* DEBUG ONLY — kit scaffolding; see the banner comment above DemoStatePanel. */}
        <DemoStatePanel connLost={connLost} onToggleConn={onToggleConn} shellMode={shellMode} onSetShellMode={onSetShellMode} />
        <div className="side-hint">
          Press <kbd>?</kbd> for shortcuts · <kbd>g</kbd> then a key to navigate
        </div>
      </nav>
  );
}

/* Top bar = global navigation chrome only (navigation.md § Top Bar):
   health indicator · global search · quick theme cycle · user/session.
   No per-page title (that lives in the page header), no notifications bell
   (undefined in the spec). The theme button is a fast cycle (System → Light →
   Dark) over the same state owned by the full selector in Settings → Appearance. */
const THEME_META = { system: ["monitor", "System"], light: ["sun", "Light"], dark: ["moon", "Dark"] };

/* Diagnostics dropdown on the health pill — read-only detail behind the
   one-word connectivity summary: controller readiness, event-stream state,
   how stale the cached data is, agent roll-up, last scan. No actions: it
   explains the pill, it never changes state. */
function HealthMenu({ connLost, freshness, agentSummary }) {
  const sections = [
    {
      title: "Controller readiness", rows: [
        ["Database", connLost ? "unreachable" : "answering · 0.8 ms"],
        ["Version", "v0.7.0-demo"],
        ["Uptime", "6h"],
        ["Audit sinks", "1 delivering"]
      ]
    },
    {
      title: "Event stream", rows: [
        ["State", connLost ? "reconnecting" : "connected"],
        ["Last heartbeat", connLost ? "38s ago" : "just now"]
      ]
    },
    { title: "Cached data", note: "Updated " + freshness },
    { title: "Agents", note: agentSummary },
    { title: "Last image scan", note: "partial · 12m ago" }
  ];
  return (
      <div className="hm-menu" role="dialog" aria-label="Controller diagnostics">
        {sections.map((s, i) => (
            <div className="hm-sec" key={s.title}>
              {i > 0 && <div className="hm-sep" role="separator" />}
              <div className="hm-hd">{s.title}</div>
              {s.rows
                  ? s.rows.map(([k, v]) => (
                      <div className="hm-row" key={k}><span className="hm-k">{k}</span><span className="hm-v">{v}</span></div>
                  ))
                  : <div className="hm-note">{s.note}</div>}
            </div>
        ))}
      </div>
  );
}

// The account chip's details. No sign-out: the session belongs to the authentication mode (a
// reverse proxy, the browser's credentials), not to the console (navigation.md, Top Bar).
function AccountMenu({ onNav, onClose }) {
  return (
      <div className="hm-menu account-menu" role="dialog" aria-label="Account details">
        <div className="hm-hd">Signed in as</div>
        {[["Name", "roberto"], ["Role", "admin"], ["Authentication", "Reverse proxy"]].map(([k, v]) => (
            <div className="hm-row" key={k}><span className="hm-k">{k}</span><span className="hm-v">{v}</span></div>
        ))}
        <div className="hm-sep" role="separator" />
        <button className="account-menu-link" onClick={() => { onClose(); onNav("settings"); }}>
          <Icon name="shield" size={14} />Authentication settings
        </button>
      </div>
  );
}

function Topbar({
                  connLost,
                  agentOffline,
                  onToggleConn,
                  onOpenPalette,
                  onNav,
                  onOpenNav,
                  theme,
                  onCycleTheme,
                  showRefresh,
                  refreshing,
                  freshness,
                  agentSummary,
                  onRefreshData
                }) {
  const [healthOpen, setHealthOpen] = React.useState(false);
  const healthBtnRef = React.useRef(null);
  const healthPopRef = React.useRef(null);
  const closeHealth = React.useCallback(() => setHealthOpen(false), []);
  usePopoverDismiss(healthOpen, closeHealth, React.useMemo(() => [healthBtnRef, healthPopRef], []));
  const [accountOpen, setAccountOpen] = React.useState(false);
  const accountBtnRef = React.useRef(null);
  const accountPopRef = React.useRef(null);
  const closeAccount = React.useCallback(() => setAccountOpen(false), []);
  usePopoverDismiss(accountOpen, closeAccount, React.useMemo(() => [accountBtnRef, accountPopRef], []));
  const [themeIcon, themeLabel] = THEME_META[theme] || THEME_META.system;
  const healthLabel = connLost ? "Controller unreachable" : "Connected";
  return (
      <header className="topbar" role="banner">
        {/* Hamburger — only shown on the mobile breakpoint (off-canvas nav). */}
        <button className="nav-burger" aria-label="Open navigation" onClick={onOpenNav}>
          <Icon name="menu" size={20} />
        </button>

        {/* Health indicator = controller connectivity only (navigation.md § Top Bar).
          Agent-offline is a cluster-wide condition owned by the banner below, so
          it is NOT restated here (review 1.2). Single-cluster v0.x. */}
        <div className="health-wrap">
          <button
              ref={healthBtnRef}
              className={"health" + (connLost ? " bad" : "")}
              onClick={() => setHealthOpen((o) => !o)}
              aria-haspopup="dialog"
              aria-expanded={healthOpen}
              title="Controller connectivity — click for diagnostics"
              aria-label={"Controller status: " + healthLabel + ". Open details."}
          >
            <span className="dot" />
            {healthLabel}
            <Icon name="chevron-down" size={13} className="faint" />
          </button>
          {/* The live region cannot live on the trigger (role="status" is not a button's
            job); it announces a state change that has no banner of its own. */}
          <span className="sr-only" role="status" aria-live="polite">{healthLabel}</span>
          {healthOpen && (
              <div ref={healthPopRef}>
                <HealthMenu connLost={connLost} freshness={freshness} agentSummary={agentSummary} />
              </div>
          )}
        </div>

        <div className="spacer" style={{ flex: 1 }} />

        {/* Single omni entry: search objects (workloads, nodes, digests, labels…)
          AND run commands, opened by either / or ⌘K — one surface, two shortcuts.
          No separate palette button; the box is the only trigger. */}
        <button className="search" onClick={onOpenPalette} aria-label="Search or run a command">
          <Icon name="search" size={15} />
          <span>Search or run a command…</span>
          <span className="kbd-group">
          <span className="kbd">/</span>
          <span className="kbd">{MOD_LABEL}</span>
        </span>
        </button>

        <div className="topbar-user">
          {/* Manual backend re-sync — present on every screen except Settings and
            while the logs / terminal / inspect panel is open (it streams its own data).
            Read-only pull; disabled while the controller is unreachable. */}
          {showRefresh && (
              <button className="icon-btn refresh-btn" onClick={onRefreshData}
                      disabled={connLost || refreshing} aria-busy={refreshing}
                      title={connLost ? "Controller unreachable — can’t refresh" : refreshing ? "Refreshing…" : "Refresh backend data (updated " + freshness + ")"}
                      aria-label={refreshing ? "Refreshing data" : "Refresh backend data, last updated " + freshness}>
                <Icon name="refresh-cw" size={15} className={refreshing ? "spin" : ""} />
              </button>
          )}
          {/* Quick theme cycle — System → Light → Dark. Full selector: Settings → Appearance. */}
          <button className="icon-btn theme-toggle" onClick={onCycleTheme}
                  title={"Theme: " + themeLabel + " · click to switch"}
                  aria-label={"Theme: " + themeLabel + ". Click to switch theme."}>
            <Icon name={themeIcon} size={16} />
          </button>
          {/* The role is the /api/me enum (viewer | admin), shown as returned. The
            initials repeat the name read right after them, so they stay hidden. */}
          <div className="health-wrap">
            <button ref={accountBtnRef} className="user-chip" onClick={() => setAccountOpen((o) => !o)}
                    aria-haspopup="dialog" aria-expanded={accountOpen}
                    aria-label="Account: roberto, admin. Open account details."
                    title="Account: roberto, admin. Open account details.">
              <span className="avatar" aria-hidden="true">ro</span>
              <span className="who">
              <span className="nm">roberto</span>
              <span className="ro">admin</span>
            </span>
              <Icon name="chevron-down" size={14} className="faint" />
            </button>
            {accountOpen && (
                <div ref={accountPopRef}>
                  <AccountMenu onNav={onNav} onClose={closeAccount} />
                </div>
            )}
          </div>
        </div>
      </header>
  );
}

Object.assign(window, { Sidebar, Topbar, NAV });

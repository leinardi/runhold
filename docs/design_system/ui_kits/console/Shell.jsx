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

/* Sidebar + Topbar for the DriftLock console.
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

function Sidebar({ view, onNav, problemCount, navOpen, onClose }) {
  const parent = VIEW_PARENT[view] || view;
  return (
      <nav className={"sidebar" + (navOpen ? " open" : "")} role="navigation" aria-label="Main">
        <div className="brand">
          <img src="../../assets/logomark.svg" alt="DriftLock" />
          <span className="wm">Drift<b>Lock</b></span>
          <button className="nav-close" aria-label="Close navigation" onClick={onClose}><Icon name="x" size={18} /></button>
        </div>

        <ul className="nav-list">
          {NAV.map((n) => {
            const active = parent === n.id;
            return (
                <li key={n.id}>
                  <button
                      className={"nav-item" + (active ? " active" : "")}
                      aria-current={active ? "page" : undefined}
                      title={n.label}
                      onClick={() => {
                        onNav(n.id);
                        onClose && onClose();
                      }}
                  >
                    <Icon name={n.icon} size={17} />
                    <span className="lbl">{n.label}</span>
                    {/* Sidebar count is attention-only (problems), never a total. */}
                    {n.id === "dashboard" && problemCount > 0 && (
                        <span className="warn-count" title={problemCount + " items need attention"}>{problemCount}</span>
                    )}
                  </button>
                </li>
            );
          })}
        </ul>

        <div className="spacer" />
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
                  onRefreshData
                }) {
  const [themeIcon, themeLabel] = THEME_META[theme] || THEME_META.system;
  return (
      <header className="topbar" role="banner">
        {/* Hamburger — only shown on the mobile breakpoint (off-canvas nav). */}
        <button className="nav-burger" aria-label="Open navigation" onClick={onOpenNav}>
          <Icon name="menu" size={20} />
        </button>

        {/* Health indicator = controller connectivity only (navigation.md § Top Bar).
          Agent-offline is a cluster-wide condition owned by the banner below, so
          it is NOT restated here (review 1.2). Single-cluster v0.x. */}
        <button
            className={"health" + (connLost ? " bad" : "")}
            onClick={onToggleConn}
            title="Controller connectivity (click to simulate connection loss)"
            aria-label={connLost ? "Controller unreachable" : "Controller connected"}
        >
          <span className="dot" />
          {connLost ? "Controller unreachable" : "Connected"}
        </button>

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
            the logs/terminal/inspect drawer (those stream their own data).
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
          <button className="user-chip" aria-label="Account: roberto, Operator" title="roberto · Operator">
            <span className="avatar">ro</span>
            <span className="who">
            <span className="nm">roberto</span>
            <span className="ro">Operator</span>
          </span>
            <Icon name="chevron-down" size={14} className="faint" />
          </button>
        </div>
      </header>
  );
}

Object.assign(window, { Sidebar, Topbar, NAV });

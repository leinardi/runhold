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
   the theme selector (theming-and-i18n.md → "lives under Settings → Appearance"). */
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

function Settings({ theme, onTheme, reducedMotion, onReducedMotion, density, onDensity }) {
  const [section, setSection] = React.useState("appearance");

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
            {section === "appearance" ? (
                <div className="card-b">
                  <div className="set-row">
                    <div>
                      <div className="set-label">Theme</div>
                      <div className="set-help">System follows your device appearance; Light and Dark override it.</div>
                    </div>
                    <div className="seg" role="radiogroup" aria-label="Theme">
                      {[["system", "System", "monitor"], ["light", "Light", "sun"], ["dark", "Dark", "moon"]].map(([v, lbl, ic]) => (
                          <button key={v} role="radio" aria-checked={theme === v} className={"seg-btn" + (theme === v ? " on" : "")}
                                  onClick={() => onTheme(v)}>
                            <Icon name={ic} size={14} />{lbl}
                          </button>
                      ))}
                    </div>
                  </div>
                  <div className="set-row">
                    <div>
                      <div className="set-label">Reduce motion</div>
                      <div className="set-help">Skeleton shimmer and transitions degrade to fades; drawers appear instantly. Defaults to your system
                        preference.
                      </div>
                    </div>
                    <button role="switch" aria-checked={reducedMotion} className={"switch" + (reducedMotion ? " on" : "")}
                            onClick={() => onReducedMotion(!reducedMotion)}>
                      <span className="knob" />
                    </button>
                  </div>
                  <div className="set-row">
                    <div>
                      <div className="set-label">Density</div>
                      <div className="set-help">Comfortable spacing suits most operators; compact fits more rows on screen.</div>
                    </div>
                    <div className="seg" role="radiogroup" aria-label="Density">
                      {[["comfortable", "Comfortable"], ["compact", "Compact"]].map(([v, lbl]) => (
                          <button key={v} role="radio" aria-checked={density === v} className={"seg-btn" + (density === v ? " on" : "")}
                                  onClick={() => onDensity(v)}>{lbl}</button>
                      ))}
                    </div>
                  </div>
                </div>
            ) : (
                <div className="card-b">
                  <Empty icon={SETTINGS_SECTIONS.find((s) => s.id === section).icon}
                         title={SETTINGS_SECTIONS.find((s) => s.id === section).label}
                         body="This section is part of the settings information architecture from the spec. Appearance is wired up in this kit; the rest are placeholders for the real configuration surfaces." />
                </div>
            )}
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { Settings });

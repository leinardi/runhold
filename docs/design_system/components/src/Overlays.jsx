/* Runhold Design System — Overlays.jsx
   First written in the console's Overlays.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Overlays: confirmation modal, bottom runtime panel (logs / terminal / inspect), toasts */
const { useState: _useStateOv, useEffect: _useEffectOv, useRef: _useRefOv } = React;

/* The two canonical scope lines (layout.md § Alert dialogs · Copy). Context
   that is specific to one action goes in the body or note, never here. */
const SCOPE_RUNTIME = "Runtime action — Runhold won't change your Compose files or IaC.";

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
  /* Only a protect label can be overridden: a hard block (unsupported, safety
     unknown) offers no override, whatever the builder passed. */
  const canOverride = !!(c.blocked && c.blocked.protect && c.override);
  const blocked = !!c.blocked && !(canOverride && overridden);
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
                {canOverride && (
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
                              id="mf-why">{canOverride ? "Blocked — an admin can override above." : "Blocked — resolve the verdict above to continue."}</span>}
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

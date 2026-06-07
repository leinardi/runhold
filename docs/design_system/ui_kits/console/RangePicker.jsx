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

/* ============================================================================
   <RangePicker> — DriftLock design-system range component
   COMPOSES <Calendar>, <DatePicker>, and <TimePicker> — it owns range rules,
   presets, draft/commit state, and validation, but delegates all date/time
   entry to those components rather than reimplementing them.

   Modes: "datetime" (default) · "date" · "time".
   Presets: built-in keys ("15m","1h","6h","24h","7d","today","yesterday") or
   objects { key, label, getRange() } — getRange() is re-evaluated on open and
   on click so relative presets ("Last 15m") always resolve to *now*.
   Trigger → popover with preset rail + From/To fields + shared calendar +
   Apply / Cancel / Clear. Cancel restores the last committed value.
   ============================================================================ */
const { useState: _rpState, useEffect: _rpEffect, useRef: _rpRef, useMemo: _rpMemo, useCallback: _rpCb } = React;

const _RP_BUILTINS = {
  "15m": { label: "Last 15 minutes", ms: 15 * 60e3 },
  "1h": { label: "Last 1 hour", ms: 60 * 60e3 },
  "6h": { label: "Last 6 hours", ms: 6 * 3600e3 },
  "24h": { label: "Last 24 hours", ms: 24 * 3600e3 },
  "7d": { label: "Last 7 days", ms: 7 * 24 * 3600e3 },
  "30d": { label: "Last 30 days", ms: 30 * 24 * 3600e3 }
};

function _resolvePreset(p) {
  if (typeof p === "string") {
    if (_RP_BUILTINS[p]) {
      const b = _RP_BUILTINS[p];
      return { key: p, label: b.label, getRange: () => ({ from: new Date(Date.now() - b.ms), to: new Date() }) };
    }
    if (p === "today") return { key: p, label: "Today", getRange: () => ({ from: window.DLPick.startOfDay(new Date()), to: new Date() }) };
    if (p === "yesterday") return {
      key: p, label: "Yesterday", getRange: () => {
        const y = window.DLPick.addDays(new Date(), -1);
        return { from: window.DLPick.startOfDay(y), to: window.DLPick.endOfDay(y) };
      }
    };
    return { key: p, label: p, getRange: () => ({ from: null, to: null }) };
  }
  return p;
}

function RangePicker({
                       value, defaultValue, onChange,
                       mode = "datetime",
                       presets = ["15m", "1h", "6h", "24h", "7d"], defaultPreset,
                       min, max, minDurationMs, maxDurationMs,
                       firstDayOfWeek = 0, locale, format12h = false,
                       minuteStep = 1, showSeconds = false,
                       clearable = true, autoApply = false, dynamicEnd = false,
                       placeholder = "Select range…", label, hint, timezone, align = "end",
                       triggerClassName, onOpenChange
                     }) {
  const P = window.DLPick;
  const controlled = value !== undefined;
  const norm = (r) => r ? { from: P.toDate(r.from), to: P.toDate(r.to) } : null;
  const _seedPreset = (!controlled && defaultValue === undefined && defaultPreset) ? _resolvePreset(defaultPreset) : null;
  const [innerVal, setInnerVal] = _rpState(() => _seedPreset ? _seedPreset.getRange() : norm(defaultValue));
  const committed = controlled ? norm(value) : innerVal;
  const [open, setOpen] = _rpState(false);
  const [draft, setDraft] = _rpState(committed || { from: null, to: null });
  const [activePreset, setActivePreset] = _rpState(_seedPreset ? _seedPreset.key : null);
  const [committedPreset, setCommittedPreset] = _rpState(_seedPreset ? _seedPreset.key : null);
  const [view, setView] = _rpState(() => (committed && committed.from) || new Date());
  const [touched, setTouched] = _rpState(false);
  const rootRef = _rpRef(null);
  const triggerRef = _rpRef(null);
  const popRef = _rpRef(null);
  const [coords, setCoords] = _rpState(null);
  const resolved = _rpMemo(() => (presets || []).map(_resolvePreset), [presets]);
  const fmt = mode === "date" ? "MMM D, YYYY" : "MMM D, YYYY · " + (format12h ? "hh:mm A" : "HH:mm");

  _rpEffect(() => {
    onOpenChange && onOpenChange(open);
  }, [open]);

  // On open: seed the draft from the committed value (relative presets re-resolve
  // if the committed value WAS a preset), and mirror the committed preset into the
  // rail's draft highlight.
  const openPicker = () => {
    let seed = committed;
    if (committedPreset) {
      const pr = resolved.find((p) => p.key === committedPreset);
      if (pr) seed = pr.getRange();
    }
    setActivePreset(committedPreset);
    setDraft(seed || { from: null, to: null });
    setView((seed && seed.from) || new Date());
    setTouched(false);
    setOpen(true);
  };

  _rpEffect(() => {
    if (!open) return;
    const onDoc = (e) => {
      if ((popRef.current && popRef.current.contains(e.target)) || (triggerRef.current && triggerRef.current.contains(e.target))) return;
      cancel();
    };
    const onEsc = (e) => {
      if (e.key === "Escape") {
        cancel();
        triggerRef.current && triggerRef.current.focus();
      }
    };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onEsc, true);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
    };
  }, [open, committed]);

  // ---- validation --------------------------------------------------------
  const minD = P.toDate(min), maxD = P.toDate(max);
  const validate = (r) => {
    if (!r || !r.from || !r.to) return { ok: false, msg: r && (r.from || r.to) ? "Select both a start and an end." : null, partial: true };
    if (r.from > r.to) return { ok: false, msg: "Start must be on or before end." };
    if (minD && r.from < minD) return { ok: false, msg: "Start is before the earliest allowed date." };
    if (maxD && r.to > maxD) return { ok: false, msg: "End is after the latest allowed date." };
    const dur = r.to - r.from;
    if (minDurationMs && dur < minDurationMs) return { ok: false, msg: "Range is shorter than the minimum duration." };
    if (maxDurationMs && dur > maxDurationMs) return { ok: false, msg: "Range exceeds the maximum duration." };
    return { ok: true, msg: null };
  };
  const valid = validate(draft);

  // ---- mutate draft ------------------------------------------------------
  const setFrom = (d) => {
    setTouched(true);
    setActivePreset(null);
    setDraft((dr) => ({ ...dr, from: d }));
  };
  const setTo = (d) => {
    setTouched(true);
    setActivePreset(null);
    setDraft((dr) => ({ ...dr, to: d }));
  };

  // calendar click: alternate from → to, swap if needed
  const onCalPick = (day) => {
    setTouched(true);
    setActivePreset(null);
    const applyTimeOf = (base, src, fallbackEnd) => {
      const t = src || (mode === "date" ? null : null);
      const h = src ? src.getHours() : (fallbackEnd ? 23 : 0);
      const m = src ? src.getMinutes() : (fallbackEnd ? 59 : 0);
      const s = src ? src.getSeconds() : (fallbackEnd ? 59 : 0);
      return new Date(day.getFullYear(), day.getMonth(), day.getDate(), h, m, s, 0);
    };
    setDraft((dr) => {
      if (!dr.from || (dr.from && dr.to)) {
        return { from: applyTimeOf(day, dr.from, false), to: null };
      }
      const cand = applyTimeOf(day, dr.to, true);
      if (cand < dr.from) return { from: applyTimeOf(day, dr.from, false), to: dr.from };
      return { ...dr, to: cand };
    });
  };

  const onPreset = (p) => {
    const r = p.getRange();
    setActivePreset(p.key);
    setTouched(true);
    setDraft(r);
    setView(r.from || new Date());
    if (autoApply) commit(r, p.key);
  };

  const commit = (r = draft, presetKey = activePreset) => {
    const v = validate(r);
    if (!v.ok) return;
    const out = { from: r.from, to: dynamicEnd ? new Date() : r.to };
    if (!controlled) setInnerVal(out);
    setCommittedPreset(presetKey);
    onChange && onChange(out, presetKey);
    setOpen(false);
    triggerRef.current && triggerRef.current.focus();
  };
  const cancel = () => {
    setDraft(committed || { from: null, to: null });
    setActivePreset(committedPreset);
    setOpen(false);
  };
  const clearAll = () => {
    setDraft({ from: null, to: null });
    setActivePreset(null);
    setCommittedPreset(null);
    setTouched(true);
    if (!controlled) setInnerVal(null);
    onChange && onChange(null, null);
  };

  // The popover is portalled to <body>, so position:fixed is genuinely
  // viewport-relative (no transformed ancestor). Plain clamp keeps it on-screen.
  const placePop = () => {
    const b = triggerRef.current, pop = popRef.current;
    if (!b || !pop) return;
    const tr = b.getBoundingClientRect();
    const pad = 10;
    const popW = pop.offsetWidth || 470;
    const popH = pop.offsetHeight || 420;
    let left = align === "end" ? tr.right - popW : tr.left;
    left = Math.max(pad, Math.min(left, window.innerWidth - popW - pad));
    let top = tr.bottom + 6;
    if (top + popH > window.innerHeight - pad) {
      const above = tr.top - 6 - popH;
      top = above > pad ? above : Math.max(pad, window.innerHeight - popH - pad);
    }
    setCoords({ position: "fixed", top: Math.round(top), left: Math.round(left), right: "auto", zIndex: 70 });
  };
  React.useLayoutEffect(() => {
    if (!open) {
      setCoords(null);
      return;
    }
    placePop();
    const id = requestAnimationFrame(placePop);
    const onWin = () => placePop();
    window.addEventListener("resize", onWin);
    window.addEventListener("scroll", onWin, true);
    return () => {
      cancelAnimationFrame(id);
      window.removeEventListener("resize", onWin);
      window.removeEventListener("scroll", onWin, true);
    };
  }, [open]);

  // ---- trigger label -----------------------------------------------------
  const triggerLabel = _rpMemo(() => {
    if (committedPreset) {
      const pr = resolved.find((p) => p.key === committedPreset);
      if (pr) return pr.label;
    }
    if (committed && committed.from && committed.to) {
      // does it match a preset?
      const match = resolved.find((p) => {
        const r = p.getRange();
        return r.from && r.to && Math.abs(r.from - committed.from) < 60e3 && Math.abs(r.to - committed.to) < 60e3;
      });
      if (match) return match.label;
      return P.formatDate(committed.from, fmt, locale) + "  →  " + P.formatDate(committed.to, fmt, locale);
    }
    return null;
  }, [committed && committed.from && committed.from.getTime(), committed && committed.to && committed.to.getTime(), committedPreset, fmt]);

  const timeOf = (d) => d ? { h: d.getHours(), m: d.getMinutes(), s: d.getSeconds() } : null;
  const withTime = (date, t) => date ? new Date(date.getFullYear(), date.getMonth(), date.getDate(), t ? t.h : 0, t ? t.m : 0, t ? t.s : 0, 0) : null;

  return (
      <div className={"dl-field dl-rangepicker"} ref={rootRef}>
        {label && <label className="dl-field-label">{label}</label>}
        <div className="dl-pick-anchor">
          <button type="button" ref={triggerRef}
                  className={"dl-range-trigger" + (open ? " is-open" : "") + (triggerClassName ? " " + triggerClassName : "")}
                  aria-haspopup="dialog" aria-expanded={open} onClick={() => (open ? cancel() : openPicker())}>
            <Icon name="calendar-range" size={15} />
            <span className={"dl-range-label" + (triggerLabel ? "" : " ph")}>{triggerLabel || placeholder}</span>
            <Icon name="chevron-down" size={14} className="dl-range-caret" />
          </button>

          {open && ReactDOM.createPortal((
              <div ref={popRef} style={coords || { visibility: "hidden" }} className={"dl-pop dl-range-pop"} role="dialog" aria-label="Custom range">
                {resolved.length > 0 && (
                    <div className="dl-range-rail" role="group" aria-label="Presets">
                      {resolved.map((p) => (
                          <button type="button" key={p.key} className={"dl-range-presetrow" + (activePreset === p.key ? " active" : "")}
                                  aria-pressed={activePreset === p.key} disabled={p.disabled} onClick={() => onPreset(p)}>
                            {p.label}{activePreset === p.key && <Icon name="check" size={14} />}
                          </button>
                      ))}
                    </div>
                )}

                <div className="dl-range-main">
                  <div className="dl-range-fields">
                    <div className="dl-range-row">
                      <span className="dl-range-collbl">From</span>
                      <div className="dl-range-inputs">
                        {mode !== "time" && (
                            <DatePicker value={draft.from} onChange={(d) => setFrom(withTime(d, timeOf(draft.from)))}
                                        max={draft.to || maxD} min={minD} locale={locale} firstDayOfWeek={firstDayOfWeek}
                                        clearable={false} placeholder="Start date" align="start" />
                        )}
                        {mode !== "date" && (
                            <TimePicker value={timeOf(draft.from)} onChange={(t) => setFrom(withTime(draft.from || (draft.to || new Date()), t))}
                                        format={format12h ? "12h" : "24h"} minuteStep={minuteStep} showSeconds={showSeconds}
                                        clearable={false} placeholder="Start time" timezone={timezone} align="start" />
                        )}
                      </div>
                    </div>
                    <div className="dl-range-row">
                      <span className="dl-range-collbl">To</span>
                      <div className="dl-range-inputs">
                        {mode !== "time" && (
                            <DatePicker value={draft.to} onChange={(d) => setTo(withTime(d, timeOf(draft.to) || { h: 23, m: 59, s: 59 }))}
                                        min={draft.from || minD} max={maxD} locale={locale} firstDayOfWeek={firstDayOfWeek}
                                        clearable={false} placeholder="End date" align="start" />
                        )}
                        {mode !== "date" && (
                            <TimePicker value={timeOf(draft.to)} onChange={(t) => setTo(withTime(draft.to || (draft.from || new Date()), t))}
                                        format={format12h ? "12h" : "24h"} minuteStep={minuteStep} showSeconds={showSeconds}
                                        clearable={false} placeholder="End time" timezone={timezone} align="start" />
                        )}
                      </div>
                    </div>
                  </div>

                  {mode !== "time" && (
                      <Calendar month={view} onMonthChange={setView} selected={null} onSelect={onCalPick}
                                min={min} max={max} firstDayOfWeek={firstDayOfWeek} locale={locale}
                                rangePreview={draft.from && draft.to ? draft : null} />
                  )}

                  <div className="dl-range-foot">
                    <div className={"dl-range-msg" + (touched && valid.msg ? " err" : "")}>
                      {touched && valid.msg ? (<React.Fragment><Icon name="alert-circle" size={13} />{valid.msg}</React.Fragment>)
                          : valid.ok ? (<span className="dl-range-dur">{_humanDur(draft.to - draft.from)}</span>) : null}
                    </div>
                    <div className="dl-range-actions">
                      {clearable && (committed || draft.from) && <button type="button" className="btn ghost sm" onClick={clearAll}>Clear</button>}
                      <button type="button" className="btn secondary sm" onClick={cancel}>Cancel</button>
                      {!autoApply && <button type="button" className="btn primary sm" disabled={!valid.ok} onClick={() => commit()}>Apply</button>}
                    </div>
                  </div>
                </div>
              </div>
          ), document.body)}
        </div>
        {hint && <div className="dl-field-hint">{hint}</div>}
      </div>
  );
}

function _humanDur(ms) {
  if (ms == null || ms < 0) return "";
  const mins = Math.round(ms / 60e3);
  if (mins < 60) return mins + " min range";
  const hrs = Math.floor(mins / 60), rm = mins % 60;
  if (hrs < 48) return hrs + "h" + (rm ? " " + rm + "m" : "") + " range";
  const days = Math.floor(hrs / 24), rh = hrs % 24;
  return days + "d" + (rh ? " " + rh + "h" : "") + " range";
}

Object.assign(window, { RangePicker });

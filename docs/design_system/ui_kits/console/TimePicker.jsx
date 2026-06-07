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
   <TimePicker> — DriftLock design-system time component
   Parsing text input + column picker (hour / minute / optional second / AM·PM).
   24h or 12h, configurable granularity (minuteStep, showSeconds), min/max +
   disabledTime constraints, quick presets, clearing, validation states.
   Value is { h, m, s } (24h internal) — controlled or uncontrolled.
   ============================================================================ */
const { useState: _tpState, useEffect: _tpEffect, useRef: _tpRef, useMemo: _tpMemo } = React;

function _normTime(v) {
  if (v == null || v === "") return null;
  if (typeof v === "object" && "h" in v) return { h: v.h, m: v.m || 0, s: v.s || 0 };
  if (v instanceof Date) return { h: v.getHours(), m: v.getMinutes(), s: v.getSeconds() };
  // string "HH:mm[:ss]"
  const p = window.DLPick.parseTime(String(v), "24h");
  return p;
}

function TimePicker({
                      value, defaultValue, onChange,
                      format = "24h", minuteStep = 1, secondStep = 1, showSeconds = false,
                      min, max, disabledTime, separator = ":", padHours = true,
                      clearable = true, placeholder, state, readOnly = false, disabled = false,
                      label, hint, timezone, presets = ["now", "sod", "eod"], id, name, align = "start",
                      onOpenChange
                    }) {
  const P = window.DLPick;
  const controlled = value !== undefined;
  const [innerVal, setInnerVal] = _tpState(() => _normTime(defaultValue));
  const sel = controlled ? _normTime(value) : innerVal;
  const [open, setOpen] = _tpState(false);
  const [text, setText] = _tpState(sel ? P.formatTime(sel, { format, showSeconds, separator, pad: padHours }) : "");
  const [typing, setTyping] = _tpState(false);
  const [parseErr, setParseErr] = _tpState(false);
  const rootRef = _tpRef(null);
  const inputRef = _tpRef(null);
  const colRefs = { h: _tpRef(null), m: _tpRef(null), s: _tpRef(null) };

  const effState = disabled ? "disabled" : (parseErr ? "error" : state);
  const isReadOnly = readOnly || effState === "readonly";
  const ph = placeholder || (format === "12h" ? (showSeconds ? "hh:mm:ss AM" : "hh:mm AM") : (showSeconds ? "HH:mm:ss" : "HH:mm"));

  const minT = _normTime(min), maxT = _normTime(max);
  const outOfBounds = (t) => {
    const v = P.minutesOfDay(t);
    if (minT && v < P.minutesOfDay(minT)) return true;
    if (maxT && v > P.minutesOfDay(maxT)) return true;
    if (disabledTime && disabledTime(t)) return true;
    return false;
  };

  _tpEffect(() => {
    if (!typing) setText(sel ? P.formatTime(sel, { format, showSeconds, separator, pad: padHours }) : "");
  }, [sel && (sel.h * 3600 + sel.m * 60 + sel.s), format, showSeconds]);
  _tpEffect(() => {
    onOpenChange && onOpenChange(open);
  }, [open]);

  _tpEffect(() => {
    if (!open) return;
    const onDoc = (e) => {
      if (rootRef.current && !rootRef.current.contains(e.target)) setOpen(false);
    };
    const onEsc = (e) => {
      if (e.key === "Escape") {
        setOpen(false);
        inputRef.current && inputRef.current.focus();
      }
    };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onEsc, true);
    // scroll selected into view (centred) in each column — slight delay so the
    // popover has laid out and offsetTop is real.
    const _sc = setTimeout(() => {
      Object.values(colRefs).forEach((r) => {
        const col = r.current;
        const el = col && col.querySelector("[aria-selected=\"true\"]");
        if (el) col.scrollTop = el.offsetTop - col.clientHeight / 2 + el.offsetHeight / 2;
      });
    }, 50);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
      clearTimeout(_sc);
    };
  }, [open]);

  const commit = (t) => {
    if (!controlled) setInnerVal(t);
    setParseErr(false);
    onChange && onChange(t, t ? P.formatTime(t, { format: "24h", showSeconds: true }) : "");
  };

  const setPart = (part, val) => {
    const base = sel || { h: 0, m: 0, s: 0 };
    const next = { ...base, [part]: val };
    commit(next);
    setTyping(false);
    setText(P.formatTime(next, { format, showSeconds, separator, pad: padHours }));
  };

  const onBlur = () => {
    setTyping(false);
    if (!text.trim()) {
      commit(null);
      return;
    }
    const parsed = P.parseTime(text, format);
    if (parsed) {
      const t = { h: parsed.h, m: parsed.m, s: showSeconds ? parsed.s : 0 };
      commit(t);
      setText(P.formatTime(t, { format, showSeconds, separator, pad: padHours }));
    } else setParseErr(true);
  };

  const clear = (e) => {
    e.stopPropagation();
    commit(null);
    setText("");
    setTyping(false);
    inputRef.current && inputRef.current.focus();
  };

  const applyPreset = (k) => {
    const now = new Date();
    const map = { now: { h: now.getHours(), m: now.getMinutes(), s: now.getSeconds() }, sod: { h: 0, m: 0, s: 0 }, eod: { h: 23, m: 59, s: 59 } };
    const t = map[k];
    commit(t);
    setTyping(false);
    setText(P.formatTime(t, { format, showSeconds, separator, pad: padHours }));
  };
  const PRESET_LABEL = { now: "Now", sod: "Start of day", eod: "End of day" };

  // columns
  const hours = format === "12h" ? Array.from({ length: 12 }, (_, i) => i + 1) : Array.from({ length: 24 }, (_, i) => i);
  const minutes = Array.from({ length: Math.ceil(60 / minuteStep) }, (_, i) => i * minuteStep);
  const seconds = Array.from({ length: Math.ceil(60 / secondStep) }, (_, i) => i * secondStep);
  const cur = sel || { h: 0, m: 0, s: 0 };
  const ampm = cur.h < 12 ? "AM" : "PM";
  const selHour12 = cur.h % 12 === 0 ? 12 : cur.h % 12;

  const setHour = (h) => {
    if (format === "12h") {
      const base = ampm === "PM" ? (h % 12) + 12 : (h % 12);
      setPart("h", base);
    } else setPart("h", h);
  };
  const setAmPm = (ap) => {
    let h = cur.h % 12;
    if (ap === "PM") h += 12;
    setPart("h", h);
  };

  const colKeyNav = (e, list, val, onSet, idx) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const d = e.key === "ArrowDown" ? 1 : -1;
      const ni = Math.max(0, Math.min(list.length - 1, idx + d));
      onSet(list[ni]);
    }
  };

  const Column = ({ list, selVal, onSet, label: cl, colRef, fmt }) => (
      <div className="dl-tcol" role="listbox" aria-label={cl} ref={colRef}>
        {list.map((v, i) => {
          const isSel = v === selVal;
          const probe = cl === "Hour" ? (format === "12h" ? { h: (ampm === "PM" ? (v % 12) + 12 : v % 12), m: cur.m, s: cur.s } : {
            ...cur,
            h: v
          }) : cl === "Minute" ? { ...cur, m: v } : { ...cur, s: v };
          const dis = cl !== "Period" && outOfBounds(probe);
          return (
              <button type="button" key={v} role="option" aria-selected={isSel} disabled={dis}
                      className={"dl-tcell" + (isSel ? " sel" : "")} tabIndex={isSel ? 0 : -1}
                      onKeyDown={(e) => colKeyNav(e, list, selVal, onSet, i)}
                      onClick={() => onSet(v)}>{fmt ? fmt(v) : P.pad(v)}</button>
          );
        })}
      </div>
  );

  return (
      <div className={"dl-field dl-timepicker" + (disabled ? " is-disabled" : "")} ref={rootRef}>
        {label && <label className="dl-field-label" htmlFor={id}>{label}</label>}
        <div className="dl-pick-anchor">
          <div className={"dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : "")}
               onClick={() => {
                 if (!disabled && !isReadOnly) {
                   setOpen(true);
                   inputRef.current && inputRef.current.focus();
                 }
               }}>
            <Icon name="clock" size={15} />
            <input ref={inputRef} id={id} name={name} type="text" inputMode="numeric"
                   value={text} placeholder={ph} disabled={disabled} readOnly={isReadOnly} autoComplete="off"
                   role="combobox" aria-expanded={open} aria-haspopup="dialog" aria-label={label || "Time"} aria-invalid={effState === "error"}
                   onFocus={() => {
                     if (!isReadOnly) setOpen(true);
                   }}
                   onChange={(e) => {
                     setTyping(true);
                     setText(e.target.value);
                     setParseErr(false);
                   }}
                   onBlur={onBlur}
                   onKeyDown={(e) => {
                     if (e.key === "Enter") {
                       e.preventDefault();
                       onBlur();
                     }
                     if (e.key === "ArrowDown" && !open) setOpen(true);
                   }} />
            {timezone && <span className="dl-tz" title="Timezone">{timezone}</span>}
            {clearable && sel && !disabled && !isReadOnly && (
                <button type="button" className="dl-pick-clear" aria-label="Clear time" onMouseDown={(e) => e.preventDefault()} onClick={clear}><Icon
                    name="x" size={13} /></button>
            )}
            {effState === "error" && <Icon name="alert-circle" size={15} className="dl-state-ic err" />}
            {effState === "warning" && <Icon name="alert-triangle" size={15} className="dl-state-ic warn" />}
            {effState === "success" && <Icon name="check-circle" size={15} className="dl-state-ic ok" />}
          </div>
          {open && (
              <div className={"dl-pop dl-pop-" + align + " dl-time-pop"} role="dialog" aria-label="Choose time">
                <div className="dl-tcols">
                  <Column list={hours} selVal={format === "12h" ? selHour12 : cur.h} onSet={setHour} label="Hour" colRef={colRefs.h}
                          fmt={(v) => padHours ? P.pad(v) : String(v)} />
                  <span className="dl-tsep">{separator}</span>
                  <Column list={minutes} selVal={cur.m} onSet={(v) => setPart("m", v)} label="Minute" colRef={colRefs.m} />
                  {showSeconds && <React.Fragment><span className="dl-tsep">{separator}</span>
                    <Column list={seconds} selVal={cur.s} onSet={(v) => setPart("s", v)} label="Second" colRef={colRefs.s} /></React.Fragment>}
                  {format === "12h" && (
                      <div className="dl-tcol dl-tcol-ap" role="listbox" aria-label="Period">
                        {["AM", "PM"].map((ap) => (
                            <button type="button" key={ap} role="option" aria-selected={ampm === ap}
                                    className={"dl-tcell" + (ampm === ap ? " sel" : "")} onClick={() => setAmPm(ap)}>{ap}</button>
                        ))}
                      </div>
                  )}
                </div>
                {presets && presets.length > 0 && (
                    <div className="dl-time-presets">
                      {presets.map((k) => <button type="button" key={k} className="dl-time-preset"
                                                  onClick={() => applyPreset(k)}>{PRESET_LABEL[k] || k}</button>)}
                    </div>
                )}
              </div>
          )}
        </div>
        {hint && !parseErr && <div className="dl-field-hint">{hint}</div>}
        {parseErr && <div className="dl-field-hint err"><Icon name="alert-circle" size={12} />Unrecognised time — try “{ph}”.</div>}
      </div>
  );
}

Object.assign(window, { TimePicker });

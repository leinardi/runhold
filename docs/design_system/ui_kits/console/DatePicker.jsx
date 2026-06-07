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
   <Calendar> + <DatePicker> — DriftLock design-system date components
   Calendar is the reusable month grid (keyboard-navigable, ARIA grid roles).
   DatePicker wraps it with a parsing text input + popover/inline presentation,
   validation states, min/max + disabledDate constraints, and clearing.
   Controlled (value) or uncontrolled (defaultValue). Exports to window.
   ============================================================================ */
const { useState: _dpState, useEffect: _dpEffect, useRef: _dpRef, useMemo: _dpMemo, useCallback: _dpCb } = React;
const _P = () => window.DLPick;

/* ---- Calendar — the month grid ------------------------------------------ */
function Calendar({
                    month, onMonthChange, selected, onSelect,
                    min, max, disabledDate, firstDayOfWeek = 0, showWeekNumbers = false,
                    locale, today = new Date(), autoFocus = false, rangePreview = null
                  }) {
  const P = _P();
  const L = P.localeLabels(locale);
  const [focusDate, setFocusDate] = _dpState(() => selected || P.clampDate(today, P.toDate(min), P.toDate(max)));
  const [picking, setPicking] = _dpState(null); // null | "month" | "year"
  const gridRef = _dpRef(null);
  const minD = P.toDate(min) && P.startOfDay(P.toDate(min));
  const maxD = P.toDate(max) && P.startOfDay(P.toDate(max));

  _dpEffect(() => {
    if (selected) setFocusDate(selected);
  }, [selected && selected.getTime()]);

  const isDisabled = _dpCb((d) => {
    const sd = P.startOfDay(d);
    if (minD && sd < minD) return true;
    if (maxD && sd > maxD) return true;
    if (disabledDate && disabledDate(d)) return true;
    return false;
  }, [minD && minD.getTime(), maxD && maxD.getTime(), disabledDate]);

  const weeks = P.monthGrid(month, firstDayOfWeek);
  const dow = Array.from({ length: 7 }, (_, i) => L.daysNarrow[(i + firstDayOfWeek) % 7]);
  const dowFull = Array.from({ length: 7 }, (_, i) => L.days[(i + firstDayOfWeek) % 7]);

  const moveFocus = (next) => {
    if (next.getMonth() !== month.getMonth() || next.getFullYear() !== month.getFullYear()) {
      onMonthChange(new Date(next.getFullYear(), next.getMonth(), 1));
    }
    setFocusDate(next);
    requestAnimationFrame(() => {
      const el = gridRef.current && gridRef.current.querySelector("[data-focus=\"1\"]");
      if (el) el.focus();
    });
  };

  const onKey = (e, d) => {
    let next = null;
    switch (e.key) {
      case "ArrowLeft":
        next = P.addDays(d, -1);
        break;
      case "ArrowRight":
        next = P.addDays(d, 1);
        break;
      case "ArrowUp":
        next = P.addDays(d, -7);
        break;
      case "ArrowDown":
        next = P.addDays(d, 7);
        break;
      case "PageUp":
        next = P.addMonths(d, e.shiftKey ? -12 : -1);
        break;
      case "PageDown":
        next = P.addMonths(d, e.shiftKey ? 12 : 1);
        break;
      case "Home":
        next = P.addDays(d, -((d.getDay() - firstDayOfWeek + 7) % 7));
        break;
      case "End":
        next = P.addDays(d, 6 - ((d.getDay() - firstDayOfWeek + 7) % 7));
        break;
      case "Enter":
      case " ":
        e.preventDefault();
        if (!isDisabled(d)) onSelect(d);
        return;
      default:
        return;
    }
    e.preventDefault();
    next = P.clampDate(next, minD, maxD);
    moveFocus(next);
  };

  // Year selector range (12 years centred on view)
  const baseYear = month.getFullYear();
  const years = Array.from({ length: 12 }, (_, i) => baseYear - 5 + i);

  return (
      <div className="dl-cal" role="group" aria-label="Calendar">
        <div className="dl-cal-head">
          <button type="button" className="dl-cal-nav" aria-label="Previous month"
                  onClick={() => onMonthChange(P.addMonths(month, -1))}><Icon name="chevron-left" size={16} /></button>
          <div className="dl-cal-title">
            <button type="button" className="dl-cal-mtitle" aria-label="Choose month"
                    onClick={() => setPicking(picking === "month" ? null : "month")}>{L.months[month.getMonth()]}</button>
            <button type="button" className="dl-cal-mtitle" aria-label="Choose year"
                    onClick={() => setPicking(picking === "year" ? null : "year")}>{month.getFullYear()}</button>
          </div>
          <button type="button" className="dl-cal-nav" aria-label="Next month"
                  onClick={() => onMonthChange(P.addMonths(month, 1))}><Icon name="chevron-right" size={16} /></button>
        </div>

        {picking === "month" ? (
            <div className="dl-cal-quick" role="listbox" aria-label="Month">
              {L.monthsShort.map((m, i) => (
                  <button type="button" key={m} role="option" aria-selected={i === month.getMonth()}
                          className={"dl-quick-cell" + (i === month.getMonth() ? " sel" : "")}
                          onClick={() => {
                            onMonthChange(new Date(month.getFullYear(), i, 1));
                            setPicking(null);
                          }}>{m}</button>
              ))}
            </div>
        ) : picking === "year" ? (
            <div className="dl-cal-quick" role="listbox" aria-label="Year">
              <button type="button" className="dl-quick-cell nav" aria-label="Earlier years"
                      onClick={() => onMonthChange(P.addMonths(month, -12 * 12))}>«
              </button>
              {years.map((y) => (
                  <button type="button" key={y} role="option" aria-selected={y === month.getFullYear()}
                          className={"dl-quick-cell" + (y === month.getFullYear() ? " sel" : "")}
                          onClick={() => {
                            onMonthChange(new Date(y, month.getMonth(), 1));
                            setPicking(null);
                          }}>{y}</button>
              ))}
              <button type="button" className="dl-quick-cell nav" aria-label="Later years"
                      onClick={() => onMonthChange(P.addMonths(month, 12 * 12))}>»
              </button>
            </div>
        ) : (
            <table className="dl-cal-grid" role="grid" ref={gridRef}>
              <thead>
              <tr role="row">
                {showWeekNumbers && <th className="dl-wk" aria-label="Week number">Wk</th>}
                {dow.map((d, i) => <th key={i} scope="col" abbr={dowFull[i]}>{d}</th>)}
              </tr>
              </thead>
              <tbody>
              {weeks.map((row, wi) => (
                  <tr role="row" key={wi}>
                    {showWeekNumbers && <td className="dl-wk" role="rowheader">{P.isoWeek(row[0])}</td>}
                    {row.map((d) => {
                      const out = d.getMonth() !== month.getMonth();
                      const dis = isDisabled(d);
                      const sel = P.isSameDay(d, selected);
                      const isToday = P.isSameDay(d, today);
                      const isFocus = P.isSameDay(d, focusDate);
                      let inRange = false, isEnd = false;
                      if (rangePreview && rangePreview.from && rangePreview.to) {
                        const sd = P.startOfDay(d).getTime();
                        inRange = sd >= P.startOfDay(rangePreview.from).getTime() && sd <= P.startOfDay(rangePreview.to).getTime();
                        isEnd = P.isSameDay(d, rangePreview.from) || P.isSameDay(d, rangePreview.to);
                      }
                      return (
                          <td role="gridcell" key={d.getTime()} aria-selected={sel}
                              className={"dl-day-cell" + (inRange ? " in-range" : "") + (isEnd ? " range-end" : "")}>
                            <button type="button"
                                    className={"dl-day" + (sel ? " sel" : "") + (out ? " out" : "") + (isToday ? " today" : "")}
                                    data-focus={isFocus ? "1" : undefined}
                                    tabIndex={isFocus ? 0 : -1}
                                    disabled={dis} aria-disabled={dis}
                                    aria-label={P.formatDate(d, "dddd, MMMM D, YYYY", locale) + (isToday ? " (today)" : "")}
                                    aria-current={isToday ? "date" : undefined}
                                    onKeyDown={(e) => onKey(e, d)}
                                    onClick={() => !dis && onSelect(d)}>
                              <span>{d.getDate()}</span>
                            </button>
                          </td>
                      );
                    })}
                  </tr>
              ))}
              </tbody>
            </table>
        )}

        <div className="dl-cal-foot">
          <button type="button" className="dl-cal-today" disabled={isDisabled(today)}
                  onClick={() => {
                    onMonthChange(new Date(today.getFullYear(), today.getMonth(), 1));
                    if (!isDisabled(today)) onSelect(today);
                  }}>
            <Icon name="calendar-check" size={13} />Today
          </button>
        </div>
      </div>
  );
}

/* ---- DatePicker --------------------------------------------------------- */
function DatePicker({
                      value, defaultValue, onChange,
                      displayFormat = "MMM D, YYYY", valueFormat = "YYYY-MM-DD",
                      min, max, disabledDate, firstDayOfWeek = 0, showWeekNumbers = false, locale,
                      clearable = true, placeholder = "Select date…", state, readOnly = false, disabled = false,
                      presentation = "popover", label, hint, calendarIcon = true, id, name, autoFocus,
                      onOpenChange, align = "start"
                    }) {
  const P = _P();
  const controlled = value !== undefined;
  const initial = P.toDate(controlled ? value : defaultValue);
  const [innerVal, setInnerVal] = _dpState(initial);
  const selected = controlled ? P.toDate(value) : innerVal;
  const [open, setOpen] = _dpState(presentation === "inline");
  const [view, setView] = _dpState(() => selected || P.clampDate(new Date(), P.toDate(min), P.toDate(max)));
  const [text, setText] = _dpState(selected ? P.formatDate(selected, displayFormat, locale) : "");
  const [typing, setTyping] = _dpState(false);
  const [parseErr, setParseErr] = _dpState(false);
  const rootRef = _dpRef(null);
  const inputRef = _dpRef(null);

  const effState = disabled ? "disabled" : (parseErr ? "error" : state);
  const isReadOnly = readOnly || effState === "readonly";

  _dpEffect(() => {
    if (!typing) setText(selected ? P.formatDate(selected, displayFormat, locale) : "");
  }, [selected && selected.getTime(), displayFormat]);
  _dpEffect(() => {
    if (open && selected) setView(new Date(selected.getFullYear(), selected.getMonth(), 1));
  }, [open]);
  _dpEffect(() => {
    onOpenChange && onOpenChange(open);
  }, [open]);

  // outside-click + Escape
  _dpEffect(() => {
    if (!open || presentation === "inline") return;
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
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
    };
  }, [open, presentation]);

  const commit = (d) => {
    const clamped = d ? P.clampDate(d, P.toDate(min), P.toDate(max)) : null;
    if (!controlled) setInnerVal(clamped);
    setParseErr(false);
    onChange && onChange(clamped, clamped ? P.formatDate(clamped, valueFormat, locale) : "");
  };

  const onPick = (d) => {
    commit(d);
    setTyping(false);
    setText(P.formatDate(d, displayFormat, locale));
    if (presentation !== "inline") {
      setOpen(false);
      inputRef.current && inputRef.current.focus();
    }
  };

  const onBlur = () => {
    setTyping(false);
    if (!text.trim()) {
      commit(null);
      return;
    }
    const parsed = P.parseDate(text, displayFormat, locale);
    if (parsed) {
      commit(parsed);
      setText(P.formatDate(parsed, displayFormat, locale));
      setView(new Date(parsed.getFullYear(), parsed.getMonth(), 1));
    } else {
      setParseErr(true);
    }
  };

  const clear = (e) => {
    e.stopPropagation();
    commit(null);
    setText("");
    setTyping(false);
    inputRef.current && inputRef.current.focus();
  };

  const inputEl = (
      <div className={"dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : "")}
           onClick={() => {
             if (!disabled && !isReadOnly && presentation !== "inline") {
               setOpen(true);
               inputRef.current && inputRef.current.focus();
             }
           }}>
        {calendarIcon && <Icon name="calendar" size={15} />}
        <input ref={inputRef} id={id} name={name} type="text" inputMode="numeric"
               value={text} placeholder={placeholder} disabled={disabled} readOnly={isReadOnly} autoComplete="off"
               role="combobox" aria-expanded={open} aria-haspopup="dialog" aria-label={label || "Date"}
               aria-invalid={effState === "error"}
               onFocus={(e) => {
                 if (presentation !== "inline" && !isReadOnly) setOpen(true);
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
        {clearable && selected && !disabled && !isReadOnly && (
            <button type="button" className="dl-pick-clear" aria-label="Clear date" onMouseDown={(e) => e.preventDefault()} onClick={clear}><Icon
                name="x" size={13} /></button>
        )}
        {effState === "error" && <Icon name="alert-circle" size={15} className="dl-state-ic err" />}
        {effState === "warning" && <Icon name="alert-triangle" size={15} className="dl-state-ic warn" />}
        {effState === "success" && <Icon name="check-circle" size={15} className="dl-state-ic ok" />}
      </div>
  );

  const cal = (
      <Calendar month={view} onMonthChange={setView} selected={selected} onSelect={onPick}
                min={min} max={max} disabledDate={disabledDate} firstDayOfWeek={firstDayOfWeek}
                showWeekNumbers={showWeekNumbers} locale={locale} />
  );

  return (
      <div className={"dl-field dl-datepicker" + (disabled ? " is-disabled" : "")} ref={rootRef}>
        {label && <label className="dl-field-label" htmlFor={id}>{label}</label>}
        {presentation === "inline" ? (
            <div className="dl-pop dl-pop-inline" role="dialog" aria-label="Calendar">{cal}</div>
        ) : (
            <div className="dl-pick-anchor">
              {inputEl}
              {open && (
                  <div className={"dl-pop dl-pop-" + align} role="dialog" aria-label="Choose date">{cal}</div>
              )}
            </div>
        )}
        {hint && !parseErr && <div className="dl-field-hint">{hint}</div>}
        {parseErr && <div className="dl-field-hint err"><Icon name="alert-circle" size={12} />Unrecognised date — try
          “{P.formatDate(new Date(), displayFormat, locale)}”.</div>}
      </div>
  );
}

Object.assign(window, { Calendar, DatePicker });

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
   DriftLock pickers — shared date/time utilities
   Pure, framework-free helpers used by <DatePicker>, <TimePicker>, and the
   composing <RangePicker>. Locale-aware labels, configurable display vs. value
   formats, forgiving parsing, clamping, and range math live here so the three
   components share one source of truth.
   ============================================================================ */
(function() {
  "use strict";

  const pad = (n, len = 2) => String(Math.abs(n)).padStart(len, "0");

  /* Locale month / weekday labels via Intl, with a stable English fallback so
     the kit renders identically offline. */
  function localeLabels(locale) {
    try {
      const m = [], ms = [], d = [], ds = [], dn = [];
      const fmtM = new Intl.DateTimeFormat(locale, { month: "long" });
      const fmtMs = new Intl.DateTimeFormat(locale, { month: "short" });
      const fmtD = new Intl.DateTimeFormat(locale, { weekday: "long" });
      const fmtDs = new Intl.DateTimeFormat(locale, { weekday: "short" });
      const fmtDn = new Intl.DateTimeFormat(locale, { weekday: "narrow" });
      for (let i = 0; i < 12; i++) {
        const dt = new Date(2021, i, 1);
        m.push(fmtM.format(dt));
        ms.push(fmtMs.format(dt));
      }
      for (let i = 0; i < 7; i++) {
        const dt = new Date(2021, 7, 1 + i);
        d.push(fmtD.format(dt));
        ds.push(fmtDs.format(dt));
        dn.push(fmtDn.format(dt));
      }
      // 2021-08-01 is a Sunday → arrays are Sun..Sat
      return { months: m, monthsShort: ms, days: d, daysShort: ds, daysNarrow: dn };
    } catch (e) {
      return {
        months: ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"],
        monthsShort: ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"],
        days: ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"],
        daysShort: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"],
        daysNarrow: ["S", "M", "T", "W", "T", "F", "S"]
      };
    }
  }

  /* ---- Date formatting — token-based, configurable -----------------------
     Tokens: YYYY YY  MMMM MMM MM M  DD D  dddd ddd  HH H mm m ss s  A a       */
  function formatDate(date, fmt, locale) {
    if (!(date instanceof Date) || isNaN(date)) return "";
    const L = localeLabels(locale);
    const h24 = date.getHours();
    const h12 = h24 % 12 === 0 ? 12 : h24 % 12;
    const map = {
      YYYY: pad(date.getFullYear(), 4), YY: pad(date.getFullYear() % 100),
      MMMM: L.months[date.getMonth()], MMM: L.monthsShort[date.getMonth()],
      MM: pad(date.getMonth() + 1), M: String(date.getMonth() + 1),
      DD: pad(date.getDate()), D: String(date.getDate()),
      dddd: L.days[date.getDay()], ddd: L.daysShort[date.getDay()],
      HH: pad(h24), H: String(h24),
      hh: pad(h12), h: String(h12),
      mm: pad(date.getMinutes()), m: String(date.getMinutes()),
      ss: pad(date.getSeconds()), s: String(date.getSeconds()),
      A: h24 < 12 ? "AM" : "PM", a: h24 < 12 ? "am" : "pm"
    };
    return fmt.replace(/YYYY|YY|MMMM|MMM|MM|M|DD|D|dddd|ddd|HH|H|hh|h|mm|m|ss|s|A|a/g, (t) => map[t]);
  }

  /* ---- Forgiving date parsing --------------------------------------------
     1) token-aligned parse against the supplied format (handles MMM names);
     2) fall back to extracting numbers and ordering them by the format's field
        order; 3) finally native Date.parse. Returns a Date or null.            */
  function parseDate(str, fmt, locale) {
    if (str == null) return null;
    const s = String(str).trim();
    if (!s) return null;
    const L = localeLabels(locale);

    // Month-name aware: replace a recognised month name with its number.
    let work = s;
    const monIdx = L.months.concat(L.monthsShort).findIndex((nm) =>
        new RegExp("\\b" + nm.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\b", "i").test(s));
    let namedMonth = null;
    if (monIdx >= 0) {
      const nm = L.months.concat(L.monthsShort)[monIdx];
      namedMonth = monIdx % 12;
      work = s.replace(new RegExp(nm.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "i"), " ");
    }

    const nums = (work.match(/\d+/g) || []).map(Number);
    const order = (fmt.match(/YYYY|YY|MMMM|MMM|MM|M|DD|D/g) || []).filter((t) => t[0] === "Y" || t[0] === "M" || t[0] === "D");

    let y, mo, da;
    if (namedMonth != null) {
      mo = namedMonth;
      const dayYear = nums.filter((n) => n);
      // day is the 1–31 value, year is the 4-digit / >31 value
      da = dayYear.find((n) => n >= 1 && n <= 31);
      y = dayYear.find((n) => n > 31) || (dayYear.length > 1 ? dayYear[dayYear.length - 1] : new Date().getFullYear());
    } else if (nums.length >= 3) {
      // map by format field order
      const fields = {};
      let ni = 0;
      for (const tok of order) {
        const key = tok[0]; // Y / M / D
        if (fields[key] == null) {
          fields[key] = nums[ni++];
        }
      }
      y = fields.Y;
      mo = fields.M != null ? fields.M - 1 : undefined;
      da = fields.D;
      if (y == null || mo == null || da == null) {
        y = nums[0];
        mo = nums[1] - 1;
        da = nums[2];
      }
      if (y < 100) y += 2000;
    } else {
      const native = new Date(s);
      return isNaN(native) ? null : native;
    }
    if (y == null || mo == null || da == null || isNaN(y) || isNaN(mo) || isNaN(da)) {
      const native = new Date(s);
      return isNaN(native) ? null : native;
    }
    const d = new Date(y, mo, da, 0, 0, 0, 0);
    // reject overflow (e.g. Feb 31 → Mar 3)
    if (d.getFullYear() !== y || d.getMonth() !== mo || d.getDate() !== da) return null;
    return d;
  }

  /* ---- Time parsing (forgiving): "14:30", "2:30 pm", "0930", "9" --------- */
  function parseTime(str, format /* "12h"|"24h" */) {
    if (str == null) return null;
    const s = String(str).trim().toLowerCase();
    if (!s) return null;
    const pm = /p/.test(s), am = /a/.test(s);
    const nums = s.replace(/[^\d:]/g, "");
    let h, mi = 0, se = 0;
    if (nums.includes(":")) {
      const parts = nums.split(":").map((n) => parseInt(n, 10));
      h = parts[0];
      mi = parts[1] || 0;
      se = parts[2] || 0;
    } else if (nums.length >= 3) { // 0930 / 093045
      h = parseInt(nums.slice(0, nums.length - (nums.length >= 5 ? 4 : 2)), 10);
      const rest = nums.slice(String(h).length);
      mi = parseInt(rest.slice(0, 2), 10) || 0;
      se = parseInt(rest.slice(2, 4), 10) || 0;
    } else {
      h = parseInt(nums, 10);
    }
    if (isNaN(h)) return null;
    if (pm && h < 12) h += 12;
    if (am && h === 12) h = 0;
    if (h > 23 || mi > 59 || se > 59) return null;
    return { h, m: mi, s: se };
  }

  function formatTime(t, { format = "24h", showSeconds = false, separator = ":", pad: doPad = true } = {}) {
    if (!t) return "";
    const p = (n) => (doPad ? pad(n) : String(n));
    if (format === "12h") {
      const h12 = t.h % 12 === 0 ? 12 : t.h % 12;
      const ap = t.h < 12 ? "AM" : "PM";
      let out = (doPad ? pad(h12) : String(h12)) + separator + pad(t.m);
      if (showSeconds) out += separator + pad(t.s || 0);
      return out + " " + ap;
    }
    let out = p(t.h) + separator + pad(t.m);
    if (showSeconds) out += separator + pad(t.s || 0);
    return out;
  }

  /* ---- Calendar grid math ------------------------------------------------ */
  const startOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, 0, 0, 0);
  const endOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate(), 23, 59, 59, 999);
  const addMonths = (d, n) => {
    const x = new Date(d);
    x.setDate(1);
    x.setMonth(x.getMonth() + n);
    return x;
  };
  const addDays = (d, n) => {
    const x = new Date(d);
    x.setDate(x.getDate() + n);
    return x;
  };
  const isSameDay = (a, b) => a && b && a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
  const toDate = (v) => v == null ? null : (v instanceof Date ? v : (isNaN(new Date(v)) ? null : new Date(v)));

  // ISO week number
  function isoWeek(date) {
    const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()));
    const day = d.getUTCDay() || 7;
    d.setUTCDate(d.getUTCDate() + 4 - day);
    const yearStart = new Date(Date.UTC(d.getUTCFullYear(), 0, 1));
    return Math.ceil((((d - yearStart) / 86400000) + 1) / 7);
  }

  /* 6-week grid (42 cells) for a given month, honouring firstDayOfWeek. */
  function monthGrid(viewDate, firstDayOfWeek = 0) {
    const first = new Date(viewDate.getFullYear(), viewDate.getMonth(), 1);
    let lead = (first.getDay() - firstDayOfWeek + 7) % 7;
    const start = addDays(first, -lead);
    const weeks = [];
    for (let w = 0; w < 6; w++) {
      const row = [];
      for (let i = 0; i < 7; i++) row.push(addDays(start, w * 7 + i));
      weeks.push(row);
    }
    return weeks;
  }

  function clampDate(d, min, max) {
    if (!d) return d;
    if (min && d < min) return new Date(min);
    if (max && d > max) return new Date(max);
    return d;
  }

  const minutesOfDay = (t) => t.h * 60 + t.m + (t.s || 0) / 60;

  window.DLPick = {
    pad, localeLabels, formatDate, parseDate, parseTime, formatTime,
    startOfDay, endOfDay, addMonths, addDays, isSameDay, toDate, isoWeek,
    monthGrid, clampDate, minutesOfDay
  };
})();

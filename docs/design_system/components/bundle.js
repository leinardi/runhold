/* @ds-bundle: {"format":4,"namespace":"RunholdDesignSystem_2aa18d","components":[{"name":"Icon"},{"name":"Pill"},{"name":"StatusPill"},{"name":"StatusBadge"},{"name":"UpdateBadge"},{"name":"ReleaseBadge"},{"name":"ReleasePill"},{"name":"TypeChip"},{"name":"AgentPill"},{"name":"ConditionBadge"},{"name":"OverflowMenu"},{"name":"MenuChip"},{"name":"FilterChip"},{"name":"SortChip"},{"name":"QuickFilters"},{"name":"FilterBar"},{"name":"Stale"},{"name":"BlockedBtn"},{"name":"Copyable"},{"name":"RelTime"},{"name":"Pager"},{"name":"SortTh"},{"name":"RetryCountdown"},{"name":"Skeleton"},{"name":"Empty"},{"name":"SearchInput"},{"name":"Button"},{"name":"JumpButton"},{"name":"LinkButton"},{"name":"IconButton"},{"name":"Card"},{"name":"CardNote"},{"name":"PageHead"},{"name":"TableWrap"},{"name":"Table"},{"name":"Modal"},{"name":"NodeChip"},{"name":"NodeChips"},{"name":"SpecEmpty"},{"name":"DetailActionBar"},{"name":"ActionBtn"},{"name":"ProgressBtn"},{"name":"Section"},{"name":"KV"},{"name":"CopyableId"},{"name":"Signal"},{"name":"PortsTable"},{"name":"NetworksTable"},{"name":"MountsTable"},{"name":"ChipList"},{"name":"LogsSupport"},{"name":"SiblingList"},{"name":"ConnLostBanner"},{"name":"AgentOfflineBanner"},{"name":"NodeOfflineBlock"},{"name":"RefreshHistoryTable"},{"name":"ImagePanel"},{"name":"InstancesTable"},{"name":"SecHead"},{"name":"SetRow"},{"name":"Seg"},{"name":"Switch"},{"name":"SetEmpty"},{"name":"SafeCell"},{"name":"ReclaimBadge"},{"name":"Bool"},{"name":"CheckBtn"},{"name":"ConfirmModal"},{"name":"Toasts"},{"name":"RunOutcome"},{"name":"TargetResults"},{"name":"MaintRow"},{"name":"MaintGroup"},{"name":"DryRunSheet"},{"name":"JobEditor"},{"name":"Calendar"},{"name":"DatePicker"},{"name":"TimePicker"},{"name":"RangePicker"},{"name":"CardActions"},{"name":"WorkloadCard"},{"name":"InventoryStrip"},{"name":"DashSection"},{"name":"ProblemRow"},{"name":"MaintOpportunity"},{"name":"DisabledAction"},{"name":"ContainerCard"},{"name":"NodeCard"},{"name":"ActivityRows"},{"name":"Slot"}]} */
/* Runhold Design System — component bundle. Built from components/src/*.jsx
   with Babel preset-react; reads window.React and window.ReactDOM only (icons
   are a bundled glyph map, components/src/icons.jsx).
   Exposes every component and helper on window.RunholdDesignSystem_2aa18d; also defines
   window.DLPick (the pickers' date/time utilities), as the console expects. */
(() => {
const __ns = (window.RunholdDesignSystem_2aa18d = window.RunholdDesignSystem_2aa18d || {});
// ---- components/src/pickers-utils.js ----
/* ============================================================================
   Runhold pickers — shared date/time utilities
   Pure, framework-free helpers used by <DatePicker>, <TimePicker>, and the
   composing <RangePicker>. Locale-aware labels, configurable display vs. value
   formats, forgiving parsing, clamping, and range math live here so the three
   components share one source of truth.
   ============================================================================ */
(function () {
  "use strict";

  const pad = (n, len = 2) => String(Math.abs(n)).padStart(len, "0");

  /* Locale month / weekday labels via Intl, with a stable English fallback so
     the console renders identically offline. */
  function localeLabels(locale) {
    try {
      const m = [], ms = [], d = [], ds = [], dn = [];
      const fmtM = new Intl.DateTimeFormat(locale, { month: "long" });
      const fmtMs = new Intl.DateTimeFormat(locale, { month: "short" });
      const fmtD = new Intl.DateTimeFormat(locale, { weekday: "long" });
      const fmtDs = new Intl.DateTimeFormat(locale, { weekday: "short" });
      const fmtDn = new Intl.DateTimeFormat(locale, { weekday: "narrow" });
      for (let i = 0; i < 12; i++) { const dt = new Date(2021, i, 1); m.push(fmtM.format(dt)); ms.push(fmtMs.format(dt)); }
      for (let i = 0; i < 7; i++) { const dt = new Date(2021, 7, 1 + i); d.push(fmtD.format(dt)); ds.push(fmtDs.format(dt)); dn.push(fmtDn.format(dt)); }
      // 2021-08-01 is a Sunday → arrays are Sun..Sat
      return { months: m, monthsShort: ms, days: d, daysShort: ds, daysNarrow: dn };
    } catch (e) {
      return {
        months: ["January","February","March","April","May","June","July","August","September","October","November","December"],
        monthsShort: ["Jan","Feb","Mar","Apr","May","Jun","Jul","Aug","Sep","Oct","Nov","Dec"],
        days: ["Sunday","Monday","Tuesday","Wednesday","Thursday","Friday","Saturday"],
        daysShort: ["Sun","Mon","Tue","Wed","Thu","Fri","Sat"],
        daysNarrow: ["S","M","T","W","T","F","S"],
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
      A: h24 < 12 ? "AM" : "PM", a: h24 < 12 ? "am" : "pm",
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
        if (fields[key] == null) { fields[key] = nums[ni++]; }
      }
      y = fields.Y; mo = fields.M != null ? fields.M - 1 : undefined; da = fields.D;
      if (y == null || mo == null || da == null) { y = nums[0]; mo = nums[1] - 1; da = nums[2]; }
      if (y < 100) y += 2000;
    } else {
      const native = new Date(s);
      return isNaN(native) ? null : native;
    }
    if (y == null || mo == null || da == null || isNaN(y) || isNaN(mo) || isNaN(da)) {
      const native = new Date(s); return isNaN(native) ? null : native;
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
      h = parts[0]; mi = parts[1] || 0; se = parts[2] || 0;
    } else if (nums.length >= 3) { // 0930 / 093045
      h = parseInt(nums.slice(0, nums.length - (nums.length >= 5 ? 4 : 2)), 10);
      const rest = nums.slice(String(h).length);
      mi = parseInt(rest.slice(0, 2), 10) || 0; se = parseInt(rest.slice(2, 4), 10) || 0;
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
  const addMonths = (d, n) => { const x = new Date(d); x.setDate(1); x.setMonth(x.getMonth() + n); return x; };
  const addDays = (d, n) => { const x = new Date(d); x.setDate(x.getDate() + n); return x; };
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
    monthGrid, clampDate, minutesOfDay,
  };
})();


// ---- components/src/icons.jsx ----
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

/* Runhold Design System — icons.jsx
   Icon renders a Lucide glyph (lucide 1.71.0, ISC) from the bundled map below: the
   glyphs the console and the system use, nothing else. The svg is in the first
   render (no DOM work after mount), with Lucide's own attributes.
   Usage: <Icon name="refresh-cw" size={16} />
   A name missing from the map renders an empty span marked data-icon-missing:
   add the glyph here (copy its children from lucide 1.71.0). */

const ICON_GLYPHS = {
  'activity': '<path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"></path>',
  'alert-circle': '<circle cx="12" cy="12" r="10"></circle><line x1="12" x2="12" y1="8" y2="12"></line><line x1="12" x2="12.01" y1="16" y2="16"></line>',
  'alert-triangle': '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"></path><path d="M12 9v4"></path><path d="M12 17h.01"></path>',
  'archive': '<rect width="20" height="5" x="2" y="3" rx="1"></rect><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"></path><path d="M10 12h4"></path>',
  'arrow-down': '<path d="M12 5v14"></path><path d="m19 12-7 7-7-7"></path>',
  'arrow-down-circle': '<circle cx="12" cy="12" r="10"></circle><path d="M12 8v8"></path><path d="m8 12 4 4 4-4"></path>',
  'arrow-down-narrow-wide': '<path d="m3 16 4 4 4-4"></path><path d="M7 20V4"></path><path d="M11 4h4"></path><path d="M11 8h7"></path><path d="M11 12h10"></path>',
  'arrow-down-wide-narrow': '<path d="m3 16 4 4 4-4"></path><path d="M7 20V4"></path><path d="M11 4h10"></path><path d="M11 8h7"></path><path d="M11 12h4"></path>',
  'arrow-right': '<path d="M5 12h14"></path><path d="m12 5 7 7-7 7"></path>',
  'arrow-up': '<path d="m5 12 7-7 7 7"></path><path d="M12 19V5"></path>',
  'arrow-up-circle': '<circle cx="12" cy="12" r="10"></circle><path d="m16 12-4-4-4 4"></path><path d="M12 16V8"></path>',
  'arrow-up-down': '<path d="m21 16-4 4-4-4"></path><path d="M17 20V4"></path><path d="m3 8 4-4 4 4"></path><path d="M7 4v16"></path>',
  'arrow-up-right': '<path d="M7 7h10v10"></path><path d="M7 17 17 7"></path>',
  'bell': '<path d="M10.268 21a2 2 0 0 0 3.464 0"></path><path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"></path>',
  'box': '<path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"></path><path d="m3.3 7 8.7 5 8.7-5"></path><path d="M12 22V12"></path>',
  'boxes': '<path d="M2.97 12.92A2 2 0 0 0 2 14.63v3.24a2 2 0 0 0 .97 1.71l3 1.8a2 2 0 0 0 2.06 0L12 19v-5.5l-5-3-4.03 2.42Z"></path><path d="m7 16.5-4.74-2.85"></path><path d="m7 16.5 5-3"></path><path d="M7 16.5v5.17"></path><path d="M12 13.5V19l3.97 2.38a2 2 0 0 0 2.06 0l3-1.8a2 2 0 0 0 .97-1.71v-3.24a2 2 0 0 0-.97-1.71L17 10.5l-5 3Z"></path><path d="m17 16.5-5-3"></path><path d="m17 16.5 4.74-2.85"></path><path d="M17 16.5v5.17"></path><path d="M7.97 4.42A2 2 0 0 0 7 6.13v4.37l5 3 5-3V6.13a2 2 0 0 0-.97-1.71l-3-1.8a2 2 0 0 0-2.06 0l-3 1.8Z"></path><path d="M12 8 7.26 5.15"></path><path d="m12 8 4.74-2.85"></path><path d="M12 13.5V8"></path>',
  'bridge': '<path d="M10 9.728V16"></path><path d="M14 9.728V16"></path><path d="M18 20V4"></path><path d="m22 11-4-4A7.5 7.5 0 0 1 6 7l-4 4"></path><path d="M22 16H2"></path><path d="M6 20V4"></path>',
  'calendar': '<path d="M8 2v3"></path><path d="M16 2v3"></path><rect x="3" y="3" width="18" height="18" rx="2"></rect><path d="M3 9h18"></path>',
  'calendar-check': '<path d="M8 2v3"></path><path d="M16 2v3"></path><rect x="3" y="3" width="18" height="18" rx="2"></rect><path d="M3 9h18"></path><path d="m9 15 2 2 4-4"></path>',
  'calendar-clock': '<path d="M16 14v2.2l1.6 1"></path><path d="M16 2v3"></path><path d="M21 7.338V5a2 2 0 00-2-2H5a2 2 0 00-2 2v14a2 2 0 002 2h2.338"></path><path d="M3 9h5.859"></path><path d="M8 2v3"></path><circle cx="16" cy="16" r="6"></circle>',
  'calendar-cog': '<path d="m15.228 16.852-.923-.383"></path><path d="m15.228 19.148-.923.383"></path><path d="M16 2v3"></path><path d="m16.47 14.305.382.923"></path><path d="m16.852 20.772-.383.924"></path><path d="m19.148 15.228.383-.923"></path><path d="m19.53 21.696-.382-.924"></path><path d="m20.773 16.852.924-.383"></path><path d="m20.773 19.148.924.383"></path><path d="M21 10.5V5a2 2 0 00-2-2H5a2 2 0 00-2 2v14a2 2 0 002 2h5.5"></path><path d="M3 9h18"></path><path d="M8 2v3"></path><circle cx="18" cy="18" r="3"></circle>',
  'calendar-range': '<rect x="3" y="3" width="18" height="18" rx="2"></rect><path d="M16 2v3"></path><path d="M3 9h18"></path><path d="M8 2v3"></path><path d="M17 13h-6"></path><path d="M13 17H7"></path><path d="M7 13h.01"></path><path d="M17 17h.01"></path>',
  'check': '<path d="M20 6 9 17l-5-5"></path>',
  'check-circle': '<path d="M21.801 10A10 10 0 1 1 17 3.335"></path><path d="m9 11 3 3L22 4"></path>',
  'chevron-down': '<path d="m6 9 6 6 6-6"></path>',
  'chevron-left': '<path d="m15 18-6-6 6-6"></path>',
  'chevron-right': '<path d="m9 18 6-6-6-6"></path>',
  'chevron-up': '<path d="m18 15-6-6-6 6"></path>',
  'circle': '<circle cx="12" cy="12" r="10"></circle>',
  'circle-alert': '<circle cx="12" cy="12" r="10"></circle><line x1="12" x2="12" y1="8" y2="12"></line><line x1="12" x2="12.01" y1="16" y2="16"></line>',
  'circle-check': '<circle cx="12" cy="12" r="10"></circle><path d="m16 9-5.5 5.5L8 12"></path>',
  'circle-dashed': '<path d="M10.1 2.182a10 10 0 0 1 3.8 0"></path><path d="M13.9 21.818a10 10 0 0 1-3.8 0"></path><path d="M17.609 3.721a10 10 0 0 1 2.69 2.7"></path><path d="M2.182 13.9a10 10 0 0 1 0-3.8"></path><path d="M20.279 17.609a10 10 0 0 1-2.7 2.69"></path><path d="M21.818 10.1a10 10 0 0 1 0 3.8"></path><path d="M3.721 6.391a10 10 0 0 1 2.7-2.69"></path><path d="M6.391 20.279a10 10 0 0 1-2.69-2.7"></path>',
  'circle-dot': '<circle cx="12" cy="12" r="1"></circle><circle cx="12" cy="12" r="10"></circle>',
  'circle-help': '<circle cx="12" cy="12" r="10"></circle><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"></path><path d="M12 17h.01"></path>',
  'circle-x': '<circle cx="12" cy="12" r="10"></circle><path d="m15 9-6 6"></path><path d="m9 9 6 6"></path>',
  'clipboard-check': '<rect width="8" height="4" x="8" y="2" rx="1" ry="1"></rect><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"></path><path d="m9 14 2 2 4-4"></path>',
  'clock': '<circle cx="12" cy="12" r="10"></circle><path d="M12 6v6l4 2"></path>',
  'clock-alert': '<path d="M12 6v6l4 2"></path><path d="M20 12v5"></path><path d="M20 21h.01"></path><path d="M21.25 8.2A10 10 0 1 0 16 21.16"></path>',
  'cloud-off': '<path d="M10.94 5.274A7 7 0 0 1 15.71 10h1.79a4.5 4.5 0 0 1 4.222 6.057"></path><path d="M18.796 18.81A4.5 4.5 0 0 1 17.5 19H9A7 7 0 0 1 5.79 5.78"></path><path d="m2 2 20 20"></path>',
  'command': '<path d="M15 6v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3"></path>',
  'container': '<path d="M22 7.7c0-.6-.4-1.2-.8-1.5l-6.3-3.9a1.72 1.72 0 0 0-1.7 0l-10.3 6c-.5.2-.9.8-.9 1.4v6.6c0 .5.4 1.2.8 1.5l6.3 3.9a1.72 1.72 0 0 0 1.7 0l10.3-6c.5-.3.9-1 .9-1.5Z"></path><path d="M10 21.9V14L2.1 9.1"></path><path d="m10 14 11.9-6.9"></path><path d="M14 19.8v-8.1"></path><path d="M18 17.5V9.4"></path>',
  'copy': '<rect width="14" height="14" x="8" y="8" rx="2" ry="2"></rect><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"></path>',
  'cpu': '<path d="M12 20v2"></path><path d="M12 2v2"></path><path d="M17 20v2"></path><path d="M17 2v2"></path><path d="M2 12h2"></path><path d="M2 17h2"></path><path d="M2 7h2"></path><path d="M20 12h2"></path><path d="M20 17h2"></path><path d="M20 7h2"></path><path d="M7 20v2"></path><path d="M7 2v2"></path><rect x="4" y="4" width="16" height="16" rx="2"></rect><rect x="8" y="8" width="8" height="8" rx="1"></rect>',
  'crosshair': '<circle cx="12" cy="12" r="10"></circle><line x1="22" x2="18" y1="12" y2="12"></line><line x1="6" x2="2" y1="12" y2="12"></line><line x1="12" x2="12" y1="6" y2="2"></line><line x1="12" x2="12" y1="22" y2="18"></line>',
  'database': '<ellipse cx="12" cy="5" rx="9" ry="3"></ellipse><path d="M3 5V19A9 3 0 0 0 21 19V5"></path><path d="M3 12A9 3 0 0 0 21 12"></path>',
  'diff': '<path d="M12 3v14"></path><path d="M5 10h14"></path><path d="M5 21h14"></path>',
  'dot': '<circle cx="12" cy="12" r="1"></circle>',
  'download': '<path d="M12 15V3"></path><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path><path d="m7 10 5 5 5-5"></path>',
  'edit': '<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"></path>',
  'engine': '<path d="M10 3h6"></path><path d="M13 3v4"></path><path d="M2 10v6"></path><path d="M2 13h4"></path><path d="M6 16a2 2 0 002 2h1a2 2 0 011.6.8l.3.4a2 2 0 001.6.8h2.264a2 2 0 001.789-1.106l1.67-3.341a1 1 0 01.895-.553H21a1 1 0 001-1v-4a1 1 0 00-1-1h-3.5a1 1 0 01-.8-.4l-.9-1.2A1 1 0 0015 7h-4a1 1 0 00-.8.4l-.9 1.2a1 1 0 01-.8.4H7a1 1 0 00-1 1z"></path>',
  'eye': '<path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"></path><circle cx="12" cy="12" r="3"></circle>',
  'eye-off': '<path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"></path><path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"></path><path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"></path><path d="m2 2 20 20"></path>',
  'file': '<path d="M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"></path><path d="M14 2v5a1 1 0 0 0 1 1h5"></path>',
  'file-cog': '<path d="M15 8a1 1 0 0 1-1-1V2a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8z"></path><path d="M20 8v12a2 2 0 0 1-2 2h-4.182"></path><path d="m3.305 19.53.923-.382"></path><path d="M4 10.592V4a2 2 0 0 1 2-2h8"></path><path d="m4.228 16.852-.924-.383"></path><path d="m5.852 15.228-.383-.923"></path><path d="m5.852 20.772-.383.924"></path><path d="m8.148 15.228.383-.923"></path><path d="m8.53 21.696-.382-.924"></path><path d="m9.773 16.852.922-.383"></path><path d="m9.773 19.148.922.383"></path><circle cx="7" cy="18" r="3"></circle>',
  'file-json': '<path d="M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"></path><path d="M14 2v5a1 1 0 0 0 1 1h5"></path><path d="M10 12a1 1 0 0 0-1 1v1a1 1 0 0 1-1 1 1 1 0 0 1 1 1v1a1 1 0 0 0 1 1"></path><path d="M14 18a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1 1 1 0 0 1-1-1v-1a1 1 0 0 0-1-1"></path>',
  'file-x': '<path d="M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"></path><path d="M14 2v5a1 1 0 0 0 1 1h5"></path><path d="m14.5 12.5-5 5"></path><path d="m9.5 12.5 5 5"></path>',
  'filter-x': '<path d="M12.531 3H3a1 1 0 0 0-.742 1.67l7.225 7.989A2 2 0 0 1 10 14v6a1 1 0 0 0 .553.895l2 1A1 1 0 0 0 14 21v-7a2 2 0 0 1 .517-1.341l.427-.473"></path><path d="m16.5 3.5 5 5"></path><path d="m21.5 3.5-5 5"></path>',
  'flag': '<path d="M4 22V4a1 1 0 0 1 .4-.8A6 6 0 0 1 8 2c3 0 5 2 7.333 2q2 0 3.067-.8A1 1 0 0 1 20 4v10a1 1 0 0 1-.4.8A6 6 0 0 1 16 16c-3 0-5-2-8-2a6 6 0 0 0-4 1.528"></path>',
  'flask-conical': '<path d="M14 2v6a2 2 0 0 0 .245.96l5.51 10.08A2 2 0 0 1 18 22H6a2 2 0 0 1-1.755-2.96l5.51-10.08A2 2 0 0 0 10 8V2"></path><path d="M6.453 15h11.094"></path><path d="M8.5 2h7"></path>',
  'funnel': '<path d="M10 20a1 1 0 0 0 .553.895l2 1A1 1 0 0 0 14 21v-7a2 2 0 0 1 .517-1.341L21.74 4.67A1 1 0 0 0 21 3H3a1 1 0 0 0-.742 1.67l7.225 7.989A2 2 0 0 1 10 14z"></path>',
  'gauge': '<path d="m12 14 4-4"></path><path d="M3.34 19a10 10 0 1 1 17.32 0"></path>',
  'ghost': '<path d="M15 10v1"></path><path d="M7.528 20.472a1.6 1.6 0 012.277 0l1.057 1.056a1.6 1.6 0 002.276 0l1.057-1.056a1.6 1.6 0 012.277 0l1.114 1.114a1.4 1.4 0 002.414-1V10a8 8 0 00-16 0v10.586a1.4 1.4 0 002.414 1z"></path><path d="M9 10v1"></path>',
  'git-branch': '<path d="M15 6a9 9 0 0 0-9 9V3"></path><circle cx="18" cy="6" r="3"></circle><circle cx="6" cy="18" r="3"></circle>',
  'git-commit-horizontal': '<circle cx="12" cy="12" r="3"></circle><line x1="3" x2="9" y1="12" y2="12"></line><line x1="15" x2="21" y1="12" y2="12"></line>',
  'git-compare': '<circle cx="18" cy="18" r="3"></circle><circle cx="6" cy="6" r="3"></circle><path d="M13 6h3a2 2 0 0 1 2 2v7"></path><path d="M11 18H8a2 2 0 0 1-2-2V9"></path>',
  'git-compare-arrows': '<circle cx="5" cy="6" r="3"></circle><path d="M12 6h5a2 2 0 0 1 2 2v7"></path><path d="m15 9-3-3 3-3"></path><circle cx="19" cy="18" r="3"></circle><path d="M12 18H7a2 2 0 0 1-2-2V9"></path><path d="m9 15 3 3-3 3"></path>',
  'grid': '<rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="M3 9h18"></path><path d="M3 15h18"></path><path d="M9 3v18"></path><path d="M15 3v18"></path>',
  'group': '<path d="M3 7V5c0-1.1.9-2 2-2h2"></path><path d="M17 3h2c1.1 0 2 .9 2 2v2"></path><path d="M21 17v2c0 1.1-.9 2-2 2h-2"></path><path d="M7 21H5c-1.1 0-2-.9-2-2v-2"></path><rect width="7" height="5" x="7" y="7" rx="1"></rect><rect width="7" height="5" x="10" y="12" rx="1"></rect>',
  'hard-drive': '<path d="M10 16h.01"></path><path d="M2.212 11.577a2 2 0 0 0-.212.896V18a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-5.527a2 2 0 0 0-.212-.896L18.55 5.11A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"></path><path d="M21.946 12.013H2.054"></path><path d="M6 16h.01"></path>',
  'heart-pulse': '<path d="M2 9.5a5.5 5.5 0 0 1 9.591-3.676.56.56 0 0 0 .818 0A5.49 5.49 0 0 1 22 9.5c0 2.29-1.5 4-3 5.5l-5.492 5.313a2 2 0 0 1-3 .019L5 15c-1.5-1.5-3-3.2-3-5.5"></path><path d="M3.22 13H9.5l.5-1 2 4.5 2-7 1.5 3.5h5.27"></path>',
  'history': '<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"></path><path d="M3 3v5h5"></path><path d="M12 7v5l4 2"></path>',
  'id-card': '<path d="M13 19a4 4 0 00-8 0"></path><path d="M16 10h2"></path><path d="M16 14h2"></path><circle cx="9" cy="12" r="3"></circle><rect x="2" y="5" width="20" height="14" rx="2"></rect>',
  'image': '<rect width="18" height="18" x="3" y="3" rx="2" ry="2"></rect><circle cx="9" cy="9" r="2"></circle><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"></path>',
  'image-off': '<line x1="2" x2="22" y1="2" y2="22"></line><path d="M10.41 10.41a2 2 0 1 1-2.83-2.83"></path><line x1="13.5" x2="6" y1="13.5" y2="21"></line><line x1="18" x2="21" y1="12" y2="15"></line><path d="M3.59 3.59A1.99 1.99 0 0 0 3 5v14a2 2 0 0 0 2 2h14c.55 0 1.052-.22 1.41-.59"></path><path d="M21 15V5a2 2 0 0 0-2-2H9"></path>',
  'images': '<path d="m22 11-1.296-1.296a2.4 2.4 0 0 0-3.408 0L11 16"></path><path d="M4 8a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2"></path><circle cx="13" cy="7" r="1" fill="currentColor"></circle><rect x="8" y="2" width="14" height="14" rx="2"></rect>',
  'inbox': '<polyline points="22 12 16 12 14 15 10 15 8 12 2 12"></polyline><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"></path>',
  'info': '<circle cx="12" cy="12" r="10"></circle><path d="M12 16v-4"></path><path d="M12 8h.01"></path>',
  'inspect': '<path d="M12.034 12.681a.498.498 0 0 1 .647-.647l9 3.5a.5.5 0 0 1-.033.943l-3.444 1.068a1 1 0 0 0-.66.66l-1.067 3.443a.5.5 0 0 1-.943.033z"></path><path d="M21 11V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h6"></path>',
  'key-round': '<path d="M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z"></path><circle cx="16.5" cy="7.5" r=".5" fill="currentColor"></circle>',
  'layers': '<path d="M12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"></path><path d="M2 12a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 12"></path><path d="M2 17a1 1 0 0 0 .58.91l8.6 3.91a2 2 0 0 0 1.65 0l8.58-3.9A1 1 0 0 0 22 17"></path>',
  'layout-dashboard': '<rect width="7" height="9" x="3" y="3" rx="1"></rect><rect width="7" height="5" x="14" y="3" rx="1"></rect><rect width="7" height="9" x="14" y="12" rx="1"></rect><rect width="7" height="5" x="3" y="16" rx="1"></rect>',
  'list': '<path d="M3 5h.01"></path><path d="M3 12h.01"></path><path d="M3 19h.01"></path><path d="M8 5h13"></path><path d="M8 12h13"></path><path d="M8 19h13"></path>',
  'loader': '<path d="M12 2v4"></path><path d="m16.2 7.8 2.9-2.9"></path><path d="M18 12h4"></path><path d="m16.2 16.2 2.9 2.9"></path><path d="M12 18v4"></path><path d="m4.9 19.1 2.9-2.9"></path><path d="M2 12h4"></path><path d="m4.9 4.9 2.9 2.9"></path>',
  'lock': '<rect width="18" height="11" x="3" y="11" rx="2" ry="2"></rect><path d="M7 11V7a5 5 0 0 1 10 0v4"></path>',
  'log-out': '<path d="m16 17 5-5-5-5"></path><path d="M21 12H9"></path><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path>',
  'logs': '<path d="M3 5h1"></path><path d="M3 12h1"></path><path d="M3 19h1"></path><path d="M8 5h1"></path><path d="M8 12h1"></path><path d="M8 19h1"></path><path d="M13 5h8"></path><path d="M13 12h8"></path><path d="M13 19h8"></path>',
  'map-pin': '<path d="M20 10c0 4.993-5.539 10.193-7.399 11.799a1 1 0 0 1-1.202 0C9.539 20.193 4 14.993 4 10a8 8 0 0 1 16 0"></path><circle cx="12" cy="10" r="3"></circle>',
  'maximize-2': '<path d="M15 3h6v6"></path><path d="m21 3-7 7"></path><path d="m3 21 7-7"></path><path d="M9 21H3v-6"></path>',
  'memory-stick': '<path d="M12 12v-2"></path><path d="M12 18v-2"></path><path d="M16 12v-2"></path><path d="M16 18v-2"></path><path d="M2 11h1.5"></path><path d="M20 18v-2"></path><path d="M20.5 11H22"></path><path d="M4 18v-2"></path><path d="M8 12v-2"></path><path d="M8 18v-2"></path><rect x="2" y="6" width="20" height="10" rx="2"></rect>',
  'menu': '<path d="M4 5h16"></path><path d="M4 12h16"></path><path d="M4 19h16"></path>',
  'mic': '<path d="M12 19v3"></path><path d="M19 10v2a7 7 0 0 1-14 0v-2"></path><rect x="9" y="2" width="6" height="13" rx="3"></rect>',
  'minimize-2': '<path d="m14 10 7-7"></path><path d="M20 10h-6V4"></path><path d="m3 21 7-7"></path><path d="M4 14h6v6"></path>',
  'minus-circle': '<circle cx="12" cy="12" r="10"></circle><path d="M8 12h8"></path>',
  'monitor': '<rect width="20" height="14" x="2" y="3" rx="2"></rect><line x1="8" x2="16" y1="21" y2="21"></line><line x1="12" x2="12" y1="17" y2="21"></line>',
  'moon': '<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"></path>',
  'more-horizontal': '<circle cx="12" cy="12" r="1"></circle><circle cx="19" cy="12" r="1"></circle><circle cx="5" cy="12" r="1"></circle>',
  'navigation': '<polygon points="3 11 22 2 13 21 11 13 3 11"></polygon>',
  'network': '<rect x="16" y="16" width="6" height="6" rx="1"></rect><rect x="2" y="16" width="6" height="6" rx="1"></rect><rect x="9" y="2" width="6" height="6" rx="1"></rect><path d="M5 16v-3a1 1 0 0 1 1-1h12a1 1 0 0 1 1 1v3"></path><path d="M12 12V8"></path>',
  'option': '<path d="M14 3h7"></path><path d="M3 3h5.28a1 1 0 0 1 .948.684l5.544 16.632a1 1 0 0 0 .949.684H21"></path>',
  'package': '<path d="M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73z"></path><path d="M12 22V12"></path><polyline points="3.29 7 12 12 20.71 7"></polyline><path d="m7.5 4.27 9 5.15"></path>',
  'palette': '<path d="M12 22a1 1 0 0 1 0-20 10 9 0 0 1 10 9 5 5 0 0 1-5 5h-2.25a1.75 1.75 0 0 0-1.4 2.8l.3.4a1.75 1.75 0 0 1-1.4 2.8z"></path><circle cx="13.5" cy="6.5" r=".5" fill="currentColor"></circle><circle cx="17.5" cy="10.5" r=".5" fill="currentColor"></circle><circle cx="6.5" cy="12.5" r=".5" fill="currentColor"></circle><circle cx="8.5" cy="7.5" r=".5" fill="currentColor"></circle>',
  'pause': '<rect x="14" y="3" width="5" height="18" rx="1"></rect><rect x="5" y="3" width="5" height="18" rx="1"></rect>',
  'pin': '<path d="M12 17v5"></path><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"></path>',
  'play': '<path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"></path>',
  'plug-zap': '<path d="M6.3 20.3a2.4 2.4 0 0 0 3.4 0L12 18l-6-6-2.3 2.3a2.4 2.4 0 0 0 0 3.4Z"></path><path d="m2 22 3-3"></path><path d="M7.5 13.5 10 11"></path><path d="M10.5 16.5 13 14"></path><path d="m18 3-4 4h6l-4 4"></path>',
  'plus': '<path d="M5 12h14"></path><path d="M12 5v14"></path>',
  'pointer': '<path d="M22 14a8 8 0 0 1-8 8"></path><path d="M18 11v-1a2 2 0 0 0-2-2a2 2 0 0 0-2 2"></path><path d="M14 10V9a2 2 0 0 0-2-2a2 2 0 0 0-2 2v1"></path><path d="M10 9.5V4a2 2 0 0 0-2-2a2 2 0 0 0-2 2v10"></path><path d="M18 11a2 2 0 1 1 4 0v3a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15"></path>',
  'power-off': '<path d="M18.36 6.64A9 9 0 0 1 20.77 15"></path><path d="M6.16 6.16a9 9 0 1 0 12.68 12.68"></path><path d="M12 2v4"></path><path d="m2 2 20 20"></path>',
  'radio': '<path d="M16.247 7.761a6 6 0 0 1 0 8.478"></path><path d="M19.075 4.933a10 10 0 0 1 0 14.134"></path><path d="M4.925 19.067a10 10 0 0 1 0-14.134"></path><path d="M7.753 16.239a6 6 0 0 1 0-8.478"></path><circle cx="12" cy="12" r="2"></circle>',
  'refresh-cw': '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"></path><path d="M21 3v5h-5"></path><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"></path><path d="M8 16H3v5"></path>',
  'rotate-cw': '<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"></path><path d="M21 3v5h-5"></path>',
  'rows': '<rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="M3 12h18"></path>',
  'scan': '<path d="M3 7V5a2 2 0 0 1 2-2h2"></path><path d="M17 3h2a2 2 0 0 1 2 2v2"></path><path d="M21 17v2a2 2 0 0 1-2 2h-2"></path><path d="M7 21H5a2 2 0 0 1-2-2v-2"></path>',
  'scan-search': '<path d="M3 7V5a2 2 0 0 1 2-2h2"></path><path d="M17 3h2a2 2 0 0 1 2 2v2"></path><path d="M21 17v2a2 2 0 0 1-2 2h-2"></path><path d="M7 21H5a2 2 0 0 1-2-2v-2"></path><circle cx="12" cy="12" r="3"></circle><path d="m16 16-1.9-1.9"></path>',
  'scroll': '<path d="M19 17V5a2 2 0 0 0-2-2H4"></path><path d="M8 21h12a2 2 0 0 0 2-2v-1a1 1 0 0 0-1-1H11a1 1 0 0 0-1 1v1a2 2 0 1 1-4 0V5a2 2 0 1 0-4 0v2a1 1 0 0 0 1 1h3"></path>',
  'scroll-text': '<path d="M15 12h-5"></path><path d="M15 8h-5"></path><path d="M19 17V5a2 2 0 0 0-2-2H4"></path><path d="M8 21h12a2 2 0 0 0 2-2v-1a1 1 0 0 0-1-1H11a1 1 0 0 0-1 1v1a2 2 0 1 1-4 0V5a2 2 0 1 0-4 0v2a1 1 0 0 0 1 1h3"></path>',
  'search': '<path d="m21 21-4.34-4.34"></path><circle cx="11" cy="11" r="8"></circle>',
  'server': '<rect width="20" height="8" x="2" y="2" rx="2" ry="2"></rect><rect width="20" height="8" x="2" y="14" rx="2" ry="2"></rect><line x1="6" x2="6.01" y1="6" y2="6"></line><line x1="6" x2="6.01" y1="18" y2="18"></line>',
  'settings': '<path d="M9.671 4.136a2.34 2.34 0 0 1 4.659 0 2.34 2.34 0 0 0 3.319 1.915 2.34 2.34 0 0 1 2.33 4.033 2.34 2.34 0 0 0 0 3.831 2.34 2.34 0 0 1-2.33 4.033 2.34 2.34 0 0 0-3.319 1.915 2.34 2.34 0 0 1-4.659 0 2.34 2.34 0 0 0-3.32-1.915 2.34 2.34 0 0 1-2.33-4.033 2.34 2.34 0 0 0 0-3.831A2.34 2.34 0 0 1 6.35 6.051a2.34 2.34 0 0 0 3.319-1.915"></path><circle cx="12" cy="12" r="3"></circle>',
  'share-2': '<circle cx="18" cy="5" r="3"></circle><circle cx="6" cy="12" r="3"></circle><circle cx="18" cy="19" r="3"></circle><line x1="8.59" x2="15.42" y1="13.51" y2="17.49"></line><line x1="15.41" x2="8.59" y1="6.51" y2="10.49"></line>',
  'shield': '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"></path>',
  'shield-alert': '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"></path><path d="M12 8v4"></path><path d="M12 16h.01"></path>',
  'shield-check': '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"></path><path d="m9 12 2 2 4-4"></path>',
  'sidebar': '<rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="M9 3v18"></path>',
  'square': '<rect width="18" height="18" x="3" y="3" rx="2"></rect>',
  'square-check': '<rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="m16 9-5.5 5.5L8 12"></path>',
  'square-terminal': '<path d="m7 11 2-2-2-2"></path><path d="M11 13h4"></path><rect width="18" height="18" x="3" y="3" rx="2" ry="2"></rect>',
  'summary': '<path d="M15 4H7"></path><path d="m18 16 3 3-3 3"></path><path d="M3 4v13a2 2 0 0 0 2 2h16"></path><path d="M7 14h7"></path><path d="M7 9h12"></path>',
  'sun': '<circle cx="12" cy="12" r="4"></circle><path d="M12 2v2"></path><path d="M12 20v2"></path><path d="m4.93 4.93 1.41 1.41"></path><path d="m17.66 17.66 1.41 1.41"></path><path d="M2 12h2"></path><path d="M20 12h2"></path><path d="m6.34 17.66-1.41 1.41"></path><path d="m19.07 4.93-1.41 1.41"></path>',
  'table': '<path d="M12 3v18"></path><rect width="18" height="18" x="3" y="3" rx="2"></rect><path d="M3 9h18"></path><path d="M3 15h18"></path>',
  'tag': '<path d="M12.586 2.586A2 2 0 0 0 11.172 2H4a2 2 0 0 0-2 2v7.172a2 2 0 0 0 .586 1.414l8.704 8.704a2.426 2.426 0 0 0 3.42 0l6.58-6.58a2.426 2.426 0 0 0 0-3.42z"></path><circle cx="7.5" cy="7.5" r=".5" fill="currentColor"></circle>',
  'tags': '<path d="M13.172 2a2 2 0 0 1 1.414.586l6.71 6.71a2.4 2.4 0 0 1 0 3.408l-4.592 4.592a2.4 2.4 0 0 1-3.408 0l-6.71-6.71A2 2 0 0 1 6 9.172V3a1 1 0 0 1 1-1z"></path><path d="M2 7v6.172a2 2 0 0 0 .586 1.414l6.71 6.71a2.4 2.4 0 0 0 3.191.193"></path><circle cx="10.5" cy="6.5" r=".5" fill="currentColor"></circle>',
  'target': '<circle cx="12" cy="12" r="10"></circle><circle cx="12" cy="12" r="6"></circle><circle cx="12" cy="12" r="2"></circle>',
  'terminal': '<path d="M12 19h8"></path><path d="m4 17 6-6-6-6"></path>',
  'terminal-square': '<path d="m7 11 2-2-2-2"></path><path d="M11 13h4"></path><rect width="18" height="18" x="3" y="3" rx="2" ry="2"></rect>',
  'text': '<path d="M21 5H3"></path><path d="M15 12H3"></path><path d="M17 19H3"></path>',
  'timeline': '<path d="M4 12h.01"></path><path d="M4 16h.01"></path><path d="M4 20h.01"></path><path d="M4 4h.01"></path><path d="M4 8h.01"></path><path d="M9.414 13.414a2 2 0 0 0 1.414.586H19a1 1 0 0 0 1-1v-2a1 1 0 0 0-1-1h-8.172a2 2 0 0 0-1.414.586L8 12z"></path><path d="M9.414 21.414a2 2 0 0 0 1.414.586H19a1 1 0 0 0 1-1v-2a1 1 0 0 0-1-1h-8.172a2 2 0 0 0-1.414.586L8 20z"></path><path d="M9.414 5.414A2 2 0 0 0 10.828 6H19a1 1 0 0 0 1-1V3a1 1 0 0 0-1-1h-8.172a2 2 0 0 0-1.414.586L8 4z"></path>',
  'trash-2': '<path d="M10 11v6"></path><path d="M14 11v6"></path><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"></path><path d="M3 6h18"></path><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>',
  'triangle-alert': '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"></path><path d="M12 9v4"></path><path d="M12 17h.01"></path>',
  'type': '<path d="M12 4v16"></path><path d="M4 7V5a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v2"></path><path d="M9 20h6"></path>',
  'undo-2': '<path d="M9 14 4 9l5-5"></path><path d="M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11"></path>',
  'unplug': '<path d="m19 5 3-3"></path><path d="m2 22 3-3"></path><path d="M6.3 20.3a2.4 2.4 0 0 0 3.4 0L12 18l-6-6-2.3 2.3a2.4 2.4 0 0 0 0 3.4Z"></path><path d="M7.5 13.5 10 11"></path><path d="M10.5 16.5 13 14"></path><path d="m12 6 6 6 2.3-2.3a2.4 2.4 0 0 0 0-3.4l-2.6-2.6a2.4 2.4 0 0 0-3.4 0Z"></path>',
  'users': '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"></path><path d="M16 3.128a4 4 0 0 1 0 7.744"></path><path d="M22 21v-2a4 4 0 0 0-3-3.87"></path><circle cx="9" cy="7" r="4"></circle>',
  'vault': '<rect width="18" height="18" x="3" y="3" rx="2"></rect><circle cx="7.5" cy="7.5" r=".5" fill="currentColor"></circle><path d="m7.9 7.9 2.7 2.7"></path><circle cx="16.5" cy="7.5" r=".5" fill="currentColor"></circle><path d="m13.4 10.6 2.7-2.7"></path><circle cx="7.5" cy="16.5" r=".5" fill="currentColor"></circle><path d="m7.9 16.1 2.7-2.7"></path><circle cx="16.5" cy="16.5" r=".5" fill="currentColor"></circle><path d="m13.4 13.4 2.7 2.7"></path><circle cx="12" cy="12" r="2"></circle>',
  'volume': '<path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"></path>',
  'wifi-off': '<path d="M12 20h.01"></path><path d="M8.5 16.429a5 5 0 0 1 7 0"></path><path d="M5 12.859a10 10 0 0 1 5.17-2.69"></path><path d="M19 12.859a10 10 0 0 0-2.007-1.523"></path><path d="M2 8.82a15 15 0 0 1 4.177-2.643"></path><path d="M22 8.82a15 15 0 0 0-11.288-3.764"></path><path d="m2 2 20 20"></path>',
  'wrap-text': '<path d="m16 16-3 3 3 3"></path><path d="M3 12h14.5a1 1 0 0 1 0 7H13"></path><path d="M3 19h6"></path><path d="M3 5h18"></path>',
  'x': '<path d="M18 6 6 18"></path><path d="m6 6 12 12"></path>'
};
const ICON_NAMES = Object.keys(ICON_GLYPHS);
function Icon({
  name,
  size = 16,
  stroke = 1.75,
  className,
  style
}) {
  const inner = ICON_GLYPHS[name];
  const hostStyle = {
    display: "inline-flex",
    alignItems: "center",
    justifyContent: "center",
    lineHeight: 0,
    ...style
  };
  if (inner === undefined) return /*#__PURE__*/React.createElement("span", {
    className: className,
    style: hostStyle,
    "data-icon-missing": name
  });
  return /*#__PURE__*/React.createElement("span", {
    className: className,
    style: hostStyle
  }, /*#__PURE__*/React.createElement("svg", {
    xmlns: "http://www.w3.org/2000/svg",
    width: size,
    height: size,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: stroke,
    strokeLinecap: "round",
    strokeLinejoin: "round",
    dangerouslySetInnerHTML: {
      __html: inner
    }
  }));
}

// ---- components/src/common.jsx ----
/* Runhold Design System — common.jsx
   First written in the console's common.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Shared primitives for the Runhold console */

const PILL_MAP = {
  synced: {
    v: "ok",
    label: "Synced"
  },
  running: {
    v: "ok",
    label: "Running"
  },
  ready: {
    v: "ok",
    label: "Ready"
  },
  ok: {
    v: "ok",
    label: "OK"
  },
  drift: {
    v: "warn",
    label: "Drift"
  },
  degraded: {
    v: "warn",
    label: "Degraded"
  },
  warn: {
    v: "warn",
    label: "Attention"
  },
  failed: {
    v: "danger",
    label: "Failed"
  },
  unreachable: {
    v: "danger",
    label: "Unreachable"
  },
  updating: {
    v: "info",
    label: "Updating"
  },
  pending: {
    v: "info",
    label: "Pending"
  },
  release: {
    v: "release",
    label: "New release"
  },
  stopped: {
    v: "neutral",
    label: "Stopped"
  }
};
function Pill({
  variant = "neutral",
  children,
  pulse
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "pill " + variant
  }, /*#__PURE__*/React.createElement("span", {
    className: "d" + (pulse ? " pulse" : "")
  }), children);
}
function StatusPill({
  status,
  pulse
}) {
  const m = PILL_MAP[status] || {
    v: "neutral",
    label: status
  };
  return /*#__PURE__*/React.createElement(Pill, {
    variant: m.v,
    pulse: pulse
  }, m.label);
}

/* Status badge — runtime state, ALWAYS icon + text (never colour alone).
   Glyph vocabulary per accessibility.md (● Running / ✕ Failed / ⏸ Paused / … Pending).
   `paused` = intentionally paused (docker pause) — neutral, no failure implied.
   `update-paused` = a Swarm update/rollback stopped mid-flight (failure ratio
   hit) — warn, because it needs operator attention. Keep the two distinct. */
const STATUS_BADGE = {
  running: {
    cls: "ok",
    icon: "circle-check",
    label: "Running"
  },
  synced: {
    cls: "ok",
    icon: "circle-check",
    label: "Running"
  },
  healthy: {
    cls: "ok",
    icon: "circle-check",
    label: "Healthy"
  },
  complete: {
    cls: "neutral",
    icon: "check",
    label: "Complete"
  },
  failed: {
    cls: "danger",
    icon: "circle-x",
    label: "Failed"
  },
  exited: {
    cls: "danger",
    icon: "circle-x",
    label: "Exited"
  },
  rejected: {
    cls: "danger",
    icon: "circle-x",
    label: "Rejected"
  },
  paused: {
    cls: "neutral",
    icon: "pause",
    label: "Paused"
  },
  "update-paused": {
    cls: "warn",
    icon: "pause",
    label: "Update paused"
  },
  updating: {
    cls: "info",
    icon: "loader",
    label: "Updating"
  },
  starting: {
    cls: "info",
    icon: "loader",
    label: "Starting"
  },
  pending: {
    cls: "info",
    icon: "loader",
    label: "Pending"
  },
  restarting: {
    cls: "warn",
    icon: "rotate-cw",
    label: "Restarting"
  },
  stopped: {
    cls: "neutral",
    icon: "square",
    label: "Stopped"
  }
};

/* A container's badge status, read in containers.md's fixed order, where a failure outranks every
   neutral reading: a dead container, a created one with an engine error or a non-zero exit, an
   OOM kill, and a failed or rejected Swarm task are Failed; exit 0 is Complete, a normal end state;
   exit 137 or 143 (docker stop, Runhold's Stop, compose stop) is Stopped; any other exit, or none
   reported, is Failed, because unknown is not success. Every other state reads as itself. */
function containerStatusOf(c) {
  const exit = c.exitCode;
  if (c.state === "dead") return "failed";
  if (c.state === "created") return c.taskErr || exit != null && exit !== 0 ? "failed" : "pending";
  if (c.oomKilled) return "failed";
  if (c.state === "failed" || c.state === "rejected") return "failed";
  if (c.state !== "exited") return c.state;
  if (exit === 0) return "complete";
  if ((exit === 137 || exit === 143) && !c.taskErr) return "stopped";
  return "failed";
}
function StatusBadge({
  status,
  pulse
}) {
  const m = STATUS_BADGE[status] || {
    cls: "neutral",
    icon: "circle",
    label: status
  };
  return /*#__PURE__*/React.createElement("span", {
    className: "sbadge " + m.cls,
    role: "status"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: m.icon,
    size: 13,
    className: pulse && m.cls === "ok" ? "livedot" : ""
  }), m.label);
}

/* Update badge — image/update policy outcome. Never bare "Update available";
   the tooltip always discloses the policy outcome (actions-and-edge-cases.md). */
const UPDATE_BADGE = {
  current: {
    cls: "u-current",
    icon: "check",
    label: "Current",
    tip: "Running digest matches the declared reference."
  },
  available: {
    cls: "u-avail",
    icon: "arrow-down-circle",
    label: "Update available",
    tip: "Digest refresh available · same reference, new digest. Runhold can apply this."
  },
  major: {
    cls: "u-major",
    icon: "arrow-up-circle",
    label: "Major available",
    tip: "Informational only: automatic major upgrades are disabled. Update your IaC to adopt."
  },
  pinned: {
    cls: "u-pinned",
    icon: "pin",
    label: "Pinned",
    tip: "Semver-pinned tag; automatic refresh disabled by policy."
  },
  monitor: {
    cls: "u-monitor",
    icon: "eye",
    label: "Monitor only",
    tip: "Runhold observes this workload but will not act on it."
  },
  "registry-auth": {
    cls: "u-auth",
    icon: "lock",
    label: "Registry auth failed",
    short: "Auth failed",
    tip: "Could not authenticate to the registry to check for updates."
  }
};

/* `compact` holds the badge to one line in a dense table (the Images tab): the
   version range moves to the tooltip, since the Release pill beside it names the
   newer version, and a label that names its context takes its short form, since
   the Failure column beside it names the registry's failure. */
function UpdateBadge({
  update,
  from,
  to,
  stale,
  compact
}) {
  const m = UPDATE_BADGE[update];
  if (!m) return null;
  const range = update === "major" && from && to ? ` — ${from} → ${to}` : "";
  const label = compact ? m.short || m.label : m.label + range;
  const own = compact ? m.tip + range : m.tip;
  // When the owning agent is offline the update signal is registry-derived and
  // can't be reconciled against live runtime — grey it out and say so (3.1).
  const tip = stale ? own + " Agent offline — this is registry data and may be stale." : own;
  return /*#__PURE__*/React.createElement("span", {
    className: "ubadge " + m.cls + (stale ? " is-stale" : ""),
    title: tip
  }, /*#__PURE__*/React.createElement(Icon, {
    name: m.icon,
    size: 12
  }), label);
}

/* Release badge — the repository publishes a newer version TAG than the one
   running. Informational only (principles.md § 2.4): Runhold never re-tags, so
   this wears the violet --release family and never amber, and it sits BESIDE
   the update badge rather than replacing it — `update` is what Runhold may do
   to the declared reference, `release` is only what upstream published. */
/* Shape is the API's ReleaseInfo (api/openapi.yaml): { status, runningTag,
   latestPatch, latestMinor, latestMajor, candidates[], policySource, … }. The
   three *-available statuses are the only ones that name a newer version; every
   other status (none, scheme-not-understood, check-failed, digest-pinned,
   disabled) is an answer the detail panel explains, not a badge. */
const RELEASE_BADGE = {
  "patch-available": {
    label: "Patch",
    tip: "newer patch release",
    pick: r => r.latestPatch
  },
  "minor-available": {
    label: "Minor",
    tip: "newer minor release",
    pick: r => r.latestMinor || r.latestPatch
  },
  "major-available": {
    label: "Major",
    tip: "newer major release",
    pick: r => r.latestMajor || r.latestMinor || r.latestPatch
  }
};

/* Single predicate behind the "New releases" quick filter — one definition so
   the list count, the badge, and the Dashboard tile can never disagree. */
function hasNewRelease(w) {
  return !!w && !!w.release && Object.prototype.hasOwnProperty.call(RELEASE_BADGE, w.release.status);
}

/* A release check that could not answer says so in the workload's Image &
   update section; nothing newer, a digest pin or detection turned off say
   nothing there, since the update state already covers them. */
const RELEASE_UNANSWERED = {
  "check-failed": "Release check failed — Runhold could not list this repository's tags, so it does not know whether a newer version exists.",
  "scheme-not-understood": "Version scheme not read — the running tag is not a version Runhold reads, so nothing was compared."
};

/* The newest tag this status names, read from the field that status refers to
   rather than from a single "latest" — the API reports one per kind. */
function releaseLatest(release) {
  const m = release && RELEASE_BADGE[release.status];
  return m ? m.pick(release) || null : null;
}
function ReleaseBadge({
  release
}) {
  const m = release && RELEASE_BADGE[release.status];
  if (!m) return null;
  const latest = releaseLatest(release);
  return /*#__PURE__*/React.createElement("span", {
    className: "relbadge",
    title: "Upstream " + m.tip + (latest ? " (" + latest + ")" : "") + " is published. Informational only — adopt it in your IaC; Runhold will not change the tag."
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "arrow-up-circle",
    size: 12
  }), m.label, latest && /*#__PURE__*/React.createElement("span", {
    className: "v"
  }, latest));
}

/* Release pill for the Images tab — every ReleaseInfo status, not only the three
   that name a newer version, because that column has to answer for a reference
   Runhold could not check as well as one it could. Violet --release only when a
   newer version actually exists; every explanatory answer (nothing newer, a tag
   scheme this does not read, a failed check, a digest-pinned reference, detection
   turned off) is neutral — the colour means "there is something newer", never
   "something is wrong" (principles.md § 2.4). */
const RELEASE_STATUS_LABEL = {
  "none": "Current",
  // The kind alone: the column header already says Release ("Major · 17.0").
  "patch-available": "Patch",
  "minor-available": "Minor",
  "major-available": "Major",
  "scheme-not-understood": "Not versioned",
  "check-failed": "Check failed",
  "digest-pinned": "Digest-pinned",
  "disabled": "Detection off"
};
function ReleasePill({
  release
}) {
  if (!release || !RELEASE_STATUS_LABEL[release.status]) return /*#__PURE__*/React.createElement("span", {
    className: "subtle"
  }, "\u2014");
  const newer = hasNewRelease({
    release: release
  });
  const latest = releaseLatest(release);
  return /*#__PURE__*/React.createElement("span", {
    className: "pill " + (newer ? "release" : "neutral"),
    title: newer ? "Upstream published " + latest + " — informational; adopt it in your IaC. Runhold will not change the tag." : release.failureDetail || "Release detection is informational only; Runhold never re-tags."
  }, /*#__PURE__*/React.createElement("span", {
    className: "d"
  }), RELEASE_STATUS_LABEL[release.status], newer && latest ? " · " + latest : "");
}

/* Canonical project of a workload — the Compose project, else the Swarm stack
   namespace. Standalone containers belong to no project. */
function projectOf(w) {
  return w && (w.compose || w.stack) || null;
}

/* Canonical workload-type label — ONE form per type across the list, the detail
   header, and the Containers owner column (workloads.md § Workload types). */
function typeLabel(t) {
  return t === "Swarm" ? "Swarm" : t === "Compose" ? "Compose" : t === "Standalone" ? "Standalone" : t;
}

/* Workload / owner type chip — one label form per type, everywhere it appears
   (list, detail header, owner column). `lg` is the detail-header size. */
function TypeChip({
  lg,
  children
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "typechip" + (lg ? " lg" : "")
  }, children);
}

/* Node agent connectivity — online / degraded / offline.
   Offline stays in the amber family (a lost heartbeat is "attention", not a
   workload failure) and is told apart from degraded by a HOLLOW dot + label. */
const AGENT_MAP = {
  online: {
    v: "ok",
    label: "Online"
  },
  degraded: {
    v: "warn",
    label: "Degraded"
  },
  offline: {
    v: "offline",
    label: "Offline"
  }
};
function AgentPill({
  status,
  pulse
}) {
  const m = AGENT_MAP[status] || AGENT_MAP.offline;
  return /*#__PURE__*/React.createElement("span", {
    className: "pill " + m.v
  }, /*#__PURE__*/React.createElement("span", {
    className: "d" + (pulse && status === "online" ? " heartbeat" : "")
  }), m.label);
}

/* The API's audit result vocabulary, named and coloured as the console does
   (useAuditResultLabel, ActivityRow): a result is never colour alone, and
   "indeterminate" — the mutation may or may not have taken effect — cannot
   be guessed from a swatch. Anything unrecognised reads as a warning. */
const AUDIT_RESULT_LABEL = {
  success: "Succeeded",
  failure: "Failed",
  partial: "Partially applied",
  indeterminate: "Outcome unknown"
};
function auditResultLabel(result) {
  return AUDIT_RESULT_LABEL[result] || "Unrecognised result";
}
function auditResultKind(result) {
  return result === "success" ? "ok" : result === "failure" ? "danger" : result === "indeterminate" ? "muted" : "warn";
}

/* Runtime condition badges — the named operational vocabulary. A rounded pill in
   condensed caps with an icon and a readable label — same family as the status
   pill but lower-key: these describe a condition, they are not the headline
   status. Canonical CSS: components/styles/badges.css (.badge). */
const BADGE_MAP = {
  "disk-pressure": {
    cls: "agent",
    icon: "hard-drive",
    label: "Disk pressure",
    tip: "Used disk is at or above 85% — the disk-pressure threshold."
  },
  "image-digest-drift": {
    cls: "drift",
    icon: "git-compare",
    label: "Digest drift",
    tip: "Running digest differs from the declared reference."
  },
  "rollback-detected": {
    cls: "rollback",
    icon: "undo-2",
    label: "Rollback detected",
    tip: "An update was rolled back to the previous spec."
  },
  "unmanaged-resource": {
    cls: "unmanaged",
    icon: "circle-help",
    label: "Unmanaged",
    tip: "Not declared in IaC — Runhold observes but does not manage it."
  },
  "orphaned-compose-container": {
    cls: "orphaned",
    icon: "unplug",
    label: "Orphaned container",
    tip: "The container's configured Compose project no longer declares its service."
  },
  "agent-offline": {
    cls: "agent",
    icon: "wifi-off",
    label: "Agent offline",
    tip: "The node's agent is unreachable; state may be stale."
  }
  // "manual-runtime-action" removed — a past operator action is an Activity-log
  // event, not a current runtime condition (review 3.2 / 10.2).
};

/* Runtime condition badge — one badge vocabulary with the status family: same chip
   shape, same casing, readable labels (review 2.3, accessibility.md). */
function ConditionBadge({
  kind,
  title
}) {
  const m = BADGE_MAP[kind];
  if (!m) return null;
  return /*#__PURE__*/React.createElement("span", {
    className: "badge " + m.cls,
    title: title || m.tip
  }, /*#__PURE__*/React.createElement(Icon, {
    name: m.icon,
    size: 12
  }), m.label);
}

/* Overflow (⋯) menu — the canonical home for rare/destructive actions
   (workloads.md § Quick Actions). A real dropdown so ⋯ is never one hidden
   action; destructive items open the preflight, never run inline. */
/* `text` (with `icon`) makes a labelled trigger, such as Activity's Export menu;
   without it the trigger is the bare ⋯. */
function OverflowMenu({
  items,
  label,
  size = 15,
  btnClass = "iconact",
  text,
  icon
}) {
  const [open, setOpen] = React.useState(false);
  const [pos, setPos] = React.useState(null);
  const menuRef = React.useRef(null);
  const btnRef = React.useRef(null);
  const place = () => {
    const b = btnRef.current;
    if (!b) return;
    const r = b.getBoundingClientRect();
    setPos({
      top: Math.round(r.bottom + 6),
      right: Math.round(window.innerWidth - r.right)
    });
  };
  React.useEffect(() => {
    if (!open) return;
    place();
    const onDoc = e => {
      if (!(menuRef.current && menuRef.current.contains(e.target)) && !(btnRef.current && btnRef.current.contains(e.target))) setOpen(false);
    };
    const onEsc = e => {
      if (e.key === "Escape") setOpen(false);
    };
    const close = () => setOpen(false);
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onEsc, true);
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open]);
  const visible = (items || []).filter(Boolean);
  return /*#__PURE__*/React.createElement("span", {
    className: "ovf",
    onClick: e => e.stopPropagation()
  }, /*#__PURE__*/React.createElement("button", {
    ref: btnRef,
    className: btnClass,
    "aria-label": label || text || "More actions",
    "aria-haspopup": "menu",
    "aria-expanded": open,
    title: text ? undefined : "More actions",
    onClick: e => {
      e.stopPropagation();
      setOpen(o => !o);
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon || "more-horizontal",
    size: size
  }), text), open && pos && ReactDOM.createPortal(/*#__PURE__*/React.createElement("div", {
    ref: menuRef,
    className: "ovf-menu",
    role: "menu",
    style: {
      position: "fixed",
      top: pos.top,
      right: pos.right
    }
  }, visible.map((it, i) => it.divider ? /*#__PURE__*/React.createElement("div", {
    key: "d" + i,
    className: "ovf-sep",
    role: "separator"
  }) : /*#__PURE__*/React.createElement("button", {
    key: i,
    role: typeof it.checked === "boolean" ? "menuitemcheckbox" : "menuitem",
    "aria-checked": typeof it.checked === "boolean" ? it.checked : undefined,
    disabled: it.disabled,
    className: "ovf-item" + (it.danger ? " danger" : ""),
    title: it.disabled ? it.hint : undefined,
    onClick: e => {
      e.stopPropagation();
      if (it.disabled) return;
      if (!it.keepOpen) setOpen(false);
      it.onClick && it.onClick();
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: it.icon,
    size: 15
  }), it.label, it.disabled && it.hint && /*#__PURE__*/React.createElement("span", {
    className: "ovf-hint"
  }, it.hint), typeof it.checked === "boolean" && /*#__PURE__*/React.createElement("span", {
    className: "ovf-check"
  }, it.checked && /*#__PURE__*/React.createElement(Icon, {
    name: "check",
    size: 15
  }))))), document.body));
}

/* Filter chip with a value menu — the canonical filter-bar control for
   single-select facets (activity log and other audit surfaces). The chip shows
   the facet name while unset and the chosen value once set, and turns selected
   so an active filter is never invisible. Same popover vocabulary as ⋯. */
function MenuChip({
  chipClass,
  chipLabel,
  srLabel,
  menuLabel,
  icon,
  items,
  value,
  onChange
}) {
  const [open, setOpen] = React.useState(false);
  const [pos, setPos] = React.useState(null);
  const menuRef = React.useRef(null);
  const btnRef = React.useRef(null);
  React.useEffect(() => {
    if (!open) return;
    const b = btnRef.current;
    if (b) {
      const r = b.getBoundingClientRect();
      setPos({
        top: Math.round(r.bottom + 6),
        left: Math.round(r.left)
      });
    }
    const onDoc = e => {
      if (!(menuRef.current && menuRef.current.contains(e.target)) && !(btnRef.current && btnRef.current.contains(e.target))) setOpen(false);
    };
    const onEsc = e => {
      if (e.key === "Escape") setOpen(false);
    };
    const close = () => setOpen(false);
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onEsc, true);
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [open]);
  return /*#__PURE__*/React.createElement("span", {
    className: "ovf"
  }, /*#__PURE__*/React.createElement("button", {
    ref: btnRef,
    className: chipClass,
    "aria-haspopup": "menu",
    "aria-expanded": open,
    "aria-label": srLabel,
    onClick: () => setOpen(o => !o)
  }, icon && /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 13
  }), chipLabel, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-down",
    size: 13
  })), open && pos && /*#__PURE__*/React.createElement("div", {
    ref: menuRef,
    className: "ovf-menu fc-menu",
    role: "menu",
    "aria-label": menuLabel,
    style: {
      position: "fixed",
      top: pos.top,
      left: pos.left
    }
  }, items.map(o => /*#__PURE__*/React.createElement("button", {
    key: o.value,
    role: "menuitemradio",
    "aria-checked": o.value === value,
    className: "ovf-item",
    onClick: () => {
      setOpen(false);
      onChange && onChange(o.value);
    }
  }, o.label, typeof o.n === "number" && /*#__PURE__*/React.createElement("span", {
    className: "fc-n"
  }, o.n), /*#__PURE__*/React.createElement("span", {
    className: "ovf-check"
  }, o.value === value && /*#__PURE__*/React.createElement(Icon, {
    name: "check",
    size: 15
  }))))));
}
function FilterChip({
  label,
  value = "all",
  options,
  onChange,
  allLabel
}) {
  const items = [{
    value: "all",
    label: allLabel || label
  }].concat((options || []).filter(Boolean));
  const sel = items.find(o => o.value === value) || items[0];
  return /*#__PURE__*/React.createElement(MenuChip, {
    chipClass: "chip filter" + (value !== "all" ? " on" : ""),
    chipLabel: sel.label,
    srLabel: label + ": " + sel.label,
    menuLabel: label,
    items: items,
    value: value,
    onChange: onChange
  });
}

/* Sort chip — presentation ORDER, not narrowing. There is no "unsorted" state,
   so it never takes the .on treatment that marks an active filter, and it
   renders in the bar's tail rather than in the facet run. */
function SortChip({
  label = "Sort",
  value,
  options,
  onChange
}) {
  const items = (options || []).filter(Boolean);
  const sel = items.find(o => o.value === value) || items[0];
  return /*#__PURE__*/React.createElement(MenuChip, {
    chipClass: "chip sort",
    icon: "arrow-up-down",
    chipLabel: sel ? sel.label : label,
    srLabel: label + ": " + (sel ? sel.label : "default"),
    menuLabel: label,
    items: items,
    value: value,
    onChange: onChange
  });
}

/* ---- Filter bar ----------------------------------------------------------
   ONE bar shape for every list view, four control roles in a fixed order:
     1. <SearchInput>    free text
     2. <QuickFilters>   the ONE exclusive axis for the page — segmented and
                         counted, so "pick one of these" reads differently from
                         a facet menu
     3. <FilterChip>     single-select facet with many values (Type, Project…)
     4. .chip toggle     independent boolean narrowing ("Safe to remove")
   then Clear filters + the "X of Y" tally, pinned right. A page uses only the
   roles it needs, but never invents a fifth one. */
function QuickFilters({
  label = "Quick filter",
  value,
  onChange,
  options
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "fb-seg",
    role: "radiogroup",
    "aria-label": label
  }, (options || []).filter(Boolean).map(o => /*#__PURE__*/React.createElement("button", {
    key: o.value,
    type: "button",
    role: "radio",
    className: "seg",
    "aria-checked": value === o.value,
    onClick: () => onChange && onChange(o.value)
  }, o.icon && /*#__PURE__*/React.createElement(Icon, {
    name: o.icon,
    size: 13
  }), o.label, typeof o.n === "number" && /*#__PURE__*/React.createElement("span", {
    className: "n"
  }, o.n))));
}
function FilterBar({
  label,
  children,
  dirty,
  onClear,
  shown,
  total,
  unit,
  sort
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "filterbar",
    role: "group",
    "aria-label": label
  }, children, /*#__PURE__*/React.createElement("span", {
    className: "fb-tail"
  }, sort, dirty && onClear && /*#__PURE__*/React.createElement("button", {
    className: "btn ghost sm",
    onClick: onClear
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 14
  }), "Clear filters"), /*#__PURE__*/React.createElement("span", {
    className: "fb-count",
    "aria-live": "polite"
  }, shown, " of ", total, unit ? " " + unit : "")));
}

/* Force-refresh-against-policy eligibility — ONE definition, because the card
   overflow and the detail overflow must offer the same action for the same
   reasons (workloads.md § Progressive enrichment: "hidden until a Semver-pinned
   or Monitor state is present … digest-only pinned is not override-eligible").

   It was written as `update !== "available" && update !== "current"`, which also
   offered the override on states where forcing cannot do anything:
     - digest-pinned — the reference IS a digest, so there is no other digest to
       move to; overriding the policy changes nothing.
     - major — adopting a newer major is an IaC change, not a digest refresh.
     - registry-auth — the check itself failed to authenticate; forcing the
       dispatch cannot resolve a digest it was never able to read.
   Offering an override that provably no-ops is worse than hiding it: it invites
   an operator to bypass a policy for nothing. */
function forceRefreshEligible(w) {
  if (!w) return false;
  if (w.update === "monitor") return true;
  return w.update === "pinned" && w.pinKind !== "digest";
}

/* Stale-data marker — controller has not heard from the agent in-window. */
function Stale({
  since
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "stale",
    title: "Last contact " + (since || "unknown") + " — data may be stale"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "clock-alert",
    size: 12
  }), "stale");
}

/* Blocked action with an accessible reason (review 3.4). Renders aria-disabled
   (NOT disabled) so the control stays in the tab order: the reason tooltip
   shows on hover AND :focus-within, and is mirrored to assistive tech via
   aria-describedby. Use for every disabled-with-reason control. */
let _tipSeq = 0;
function BlockedBtn({
  className = "btn secondary",
  icon,
  iconSize = 15,
  label,
  ariaLabel,
  reason,
  tipEnd
}) {
  const idRef = React.useRef(null);
  if (!idRef.current) idRef.current = "blocked-tip-" + ++_tipSeq;
  return /*#__PURE__*/React.createElement("span", {
    className: "has-tip" + (tipEnd ? " tip-end" : "")
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: className,
    "aria-disabled": "true",
    "aria-describedby": reason ? idRef.current : undefined,
    "aria-label": ariaLabel,
    onClick: e => {
      e.preventDefault();
      e.stopPropagation();
    }
  }, icon && /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: iconSize
  }), label), reason && /*#__PURE__*/React.createElement("span", {
    className: "tip",
    role: "tooltip",
    id: idRef.current
  }, reason));
}

/* Copy affordance — a real button in the tab order (review 3.5): announced
   label, copies the FULL value (never a truncated display string — §7.2), and
   confirms with a glyph swap + polite live region. */
function Copyable({
  text,
  value,
  what
}) {
  const [copied, setCopied] = React.useState(false);
  const doCopy = () => {
    try {
      navigator.clipboard && navigator.clipboard.writeText(String(value != null ? value : text));
    } catch (e) {}
    setCopied(true);
    setTimeout(() => setCopied(false), 1400);
  };
  return /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, text, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "copybtn" + (copied ? " copied" : ""),
    "aria-label": "Copy " + (what || "value"),
    onClick: doCopy
  }, /*#__PURE__*/React.createElement(Icon, {
    name: copied ? "check" : "copy",
    size: 13
  })), /*#__PURE__*/React.createElement("span", {
    className: "sr-only",
    role: "status",
    "aria-live": "polite"
  }, copied ? "Copied " + (what || "value") : ""));
}

/* Relative timestamp — "4m ago" displayed, absolute on hover + a machine
   datetime (review 4.5). One component so the rel↔abs convention can't drift.
   Given only an age, it dates the age back from the dataset's clock, so every
   row time has its absolute form; mono={false} keeps an age in a sans cell. */
const DATASET_NOW = Date.parse("2026-06-03T14:05:00Z"); // web/src/demo/data.js DATA_NOW
const REL_UNIT_MS = {
  s: 1000,
  m: 60000,
  h: 3600000,
  d: 86400000,
  w: 604800000
};
function absFromRel(rel) {
  const s = String(rel || "").trim().toLowerCase();
  if (s === "now" || s === "just now") return new Date(DATASET_NOW);
  const m = /^(\d+)\s*([smhdw])[a-z]*\s+ago$/.exec(s);
  return m ? new Date(DATASET_NOW - Number(m[1]) * REL_UNIT_MS[m[2]]) : null;
}
function RelTime({
  rel,
  abs,
  dateTime,
  className,
  mono = true
}) {
  const dated = !abs && !dateTime ? absFromRel(rel) : null;
  return /*#__PURE__*/React.createElement("time", {
    className: "reltime" + (mono ? " mono" : "") + (className ? " " + className : ""),
    dateTime: dateTime || (dated ? dated.toISOString() : (abs || "").replace(" ", "T")),
    title: abs || (dated ? dated.toISOString().slice(0, 16).replace("T", " ") + " UTC" : undefined)
  }, rel || abs);
}

/* A run's instant in the viewer's zone, "YYYY-MM-DD HH:MM", as the console's LocalStamp prints
   every time a run happened (maintenance.md: run times read in the viewer's zone; only a cadence
   names the schedule's zone). The fixture writes run times in UTC, "YYYY-MM-DD HH:MM[:SS]". */
function utcDateOf(t) {
  const s = String(t || "").trim();
  if (!s) return null;
  const d = new Date(s.replace(" ", "T") + (/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? "" : "Z"));
  return Number.isNaN(d.getTime()) ? null : d;
}
function localStampOf(t) {
  const d = utcDateOf(t);
  if (!d) return "—";
  const p = n => String(n).padStart(2, "0");
  return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes());
}
function LocalStamp({
  at,
  className,
  mono = true
}) {
  const d = utcDateOf(at);
  if (!d) return /*#__PURE__*/React.createElement("span", {
    className: "reltime" + (className ? " " + className : "")
  }, "\u2014");
  return /*#__PURE__*/React.createElement("time", {
    className: "reltime" + (mono ? " mono" : "") + (className ? " " + className : ""),
    dateTime: d.toISOString(),
    title: d.toLocaleString(undefined, {
      year: "numeric",
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      timeZoneName: "short"
    })
  }, localStampOf(at));
}

/* Pagination footer — table variant (review 4.1): range label + prev/next.
   For stream-style lists use the .pager.stream / load-older pattern instead
   (see Activity in MiscViews.jsx). */
function Pager({
  page,
  pageSize,
  total,
  onPage,
  loading,
  stream = false,
  shown,
  endLabel,
  moreLabel = "Load older",
  onMore
}) {
  /* Stream mode (the Activity log): "1–N of M" plus a load-more button, or the
     end-of-log marker once everything is shown. */
  if (stream) {
    return /*#__PURE__*/React.createElement("div", {
      className: "pager stream",
      "aria-live": "polite"
    }, loading && /*#__PURE__*/React.createElement("div", {
      className: "progress-top",
      "aria-hidden": "true"
    }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
      className: "pg-range"
    }, "1\u2013", shown, " of ", total), endLabel ? /*#__PURE__*/React.createElement("span", {
      className: "pg-end"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "flag",
      size: 12
    }), endLabel) : /*#__PURE__*/React.createElement(Button, {
      variant: "ghost",
      size: "sm",
      icon: "history",
      disabled: loading,
      onClick: onMore
    }, moreLabel));
  }
  const start = total === 0 ? 0 : page * pageSize + 1;
  const end = Math.min(total, (page + 1) * pageSize);
  return /*#__PURE__*/React.createElement("div", {
    className: "pager"
  }, loading && /*#__PURE__*/React.createElement("div", {
    className: "progress-top",
    "aria-hidden": "true"
  }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
    className: "pg-range",
    "aria-live": "polite"
  }, start, "\u2013", end, " of ", total), /*#__PURE__*/React.createElement("span", {
    className: "pg-ctl"
  }, /*#__PURE__*/React.createElement("button", {
    className: "iconact",
    "aria-label": "Previous page",
    disabled: page === 0,
    onClick: () => onPage(page - 1)
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-left",
    size: 15
  })), /*#__PURE__*/React.createElement("button", {
    className: "iconact",
    "aria-label": "Next page",
    disabled: end >= total,
    onClick: () => onPage(page + 1)
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-right",
    size: 15
  }))));
}

/* Sortable column header (review 4.2) — aria-sort on the th, whole content is
   the toggle button. Cycle: unsorted → asc → desc → unsorted. */
function SortTh({
  label,
  k,
  sort,
  onSort,
  num,
  width
}) {
  const active = sort && sort.key === k;
  const dirWord = active ? sort.dir === 1 ? "ascending" : "descending" : "none";
  return /*#__PURE__*/React.createElement("th", {
    className: "sortable" + (num ? " num" : ""),
    "aria-sort": dirWord,
    style: width ? {
      width
    } : undefined
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "th-sort",
    onClick: () => onSort(k),
    title: active ? "Sorted " + dirWord + " — click to " + (sort.dir === 1 ? "reverse" : "clear") : "Sort by " + label
  }, label, /*#__PURE__*/React.createElement(Icon, {
    name: active ? sort.dir === 1 ? "arrow-up" : "arrow-down" : "arrow-up-down",
    size: 12
  })));
}

/* Reconnect countdown — honest about backoff (review §7.6): "retry in 4s ·
   attempt 3", mono/tabular. Backoff doubles per attempt, capped at 16s. */
function RetryCountdown({
  initial = 4,
  attempt: a0 = 3
}) {
  const [left, setLeft] = React.useState(initial);
  const [attempt, setAttempt] = React.useState(a0);
  const delayRef = React.useRef(initial);
  React.useEffect(() => {
    const id = setInterval(() => {
      setLeft(s => {
        if (s > 1) return s - 1;
        delayRef.current = Math.min(16, delayRef.current * 2);
        setAttempt(a => a + 1);
        return delayRef.current;
      });
    }, 1000);
    return () => clearInterval(id);
  }, []);
  return /*#__PURE__*/React.createElement("span", {
    className: "mono tnum"
  }, "retry in ", left, "s \xB7 attempt ", attempt);
}

/* Initial-load skeleton — matches the final table layout (shimmer rows). */
function Skeleton({
  rows = 6
}) {
  return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "page-head"
  }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 160,
      height: 26
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 280,
      height: 13,
      marginTop: "var(--space-2-5)"
    }
  }))), /*#__PURE__*/React.createElement("div", {
    className: "card",
    style: {
      overflow: "hidden"
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "skel-row"
  }, /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 28,
      height: 28,
      borderRadius: "var(--radius-sm)"
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 120,
      height: 13
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 220,
      height: 13
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 70,
      height: 18,
      marginLeft: "auto",
      borderRadius: "var(--radius-full)"
    }
  })), Array.from({
    length: rows
  }).map((_, i) => /*#__PURE__*/React.createElement("div", {
    className: "skel-row",
    key: i
  }, /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 28,
      height: 28,
      borderRadius: "var(--radius-sm)"
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 90 + i % 3 * 30,
      height: 13
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 200,
      height: 13
    }
  }), /*#__PURE__*/React.createElement("div", {
    className: "skel",
    style: {
      width: 64,
      height: 18,
      marginLeft: "auto",
      borderRadius: "var(--radius-full)"
    }
  })))));
}

/* Empty state — invites the next action, never implies Runhold authors IaC. */
function Empty({
  icon = "inbox",
  title,
  body,
  cta,
  ctaIcon,
  onCta,
  tone,
  plain = false,
  children
}) {
  /* `plain` drops the card (an empty state inside a panel that is already a
     surface, e.g. the logs / terminal panes); `tone` ("warn" | "danger") tints
     the glyph tile; `children` follow the body (a probe list, a recovery form). */
  const inner = /*#__PURE__*/React.createElement("div", {
    className: "empty"
  }, /*#__PURE__*/React.createElement("div", {
    className: "eg" + (tone ? " " + tone : "")
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 20
  })), /*#__PURE__*/React.createElement("div", {
    className: "et"
  }, title), body && /*#__PURE__*/React.createElement("div", {
    className: "em"
  }, body), children, cta && /*#__PURE__*/React.createElement(Button, {
    size: "sm",
    icon: ctaIcon,
    style: {
      marginTop: "var(--space-1)"
    },
    onClick: onCta
  }, cta));
  return plain ? inner : /*#__PURE__*/React.createElement("div", {
    className: "card"
  }, inner);
}

/* Shared filter-bar search input — one look for filtering every list view
   (Workloads / Containers / Resources / Nodes). Mirrors the Activity search. */
function SearchInput({
  value = "",
  onChange,
  placeholder,
  width = 240,
  disabled = false,
  meta
}) {
  /* `width` is the preferred width in px, or "fill" to take the toolbar's free space;
     `disabled` keeps the field visible but inert (logs a driver can't expose);
     `meta` is a trailing read-out such as a match count. */
  return /*#__PURE__*/React.createElement("div", {
    className: "logs-search filter-search",
    style: width === "fill" ? undefined : {
      flex: "1 1 " + width + "px",
      maxWidth: width
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "search",
    size: 14
  }), /*#__PURE__*/React.createElement("input", {
    placeholder: placeholder,
    value: value,
    disabled: disabled,
    onChange: e => onChange && onChange(e.target.value),
    "aria-label": placeholder
  }), meta, value && !disabled && /*#__PURE__*/React.createElement("button", {
    className: "search-clear",
    "aria-label": "Clear search",
    onClick: () => onChange("")
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 13
  })));
}
// ---- components/src/Button.jsx ----
function _extends() { return _extends = Object.assign ? Object.assign.bind() : function (n) { for (var e = 1; e < arguments.length; e++) { var t = arguments[e]; for (var r in t) ({}).hasOwnProperty.call(t, r) && (n[r] = t[r]); } return n; }, _extends.apply(null, arguments); }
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

/* Runhold Design System — Button.jsx
   The one definition of button markup (`.btn` + variant + size, buttons.css).
   Prop names match the BitGauge system's Button. Runhold additions: `iconSize`
   (the console sizes its glyphs per place) and the `back` variant. */

const _BTN_ICON = {
  sm: 14,
  md: 15,
  lg: 16
};
let _btnTip = 0;

/* Button — verb-first actions. One primary per view.
   <Button variant="primary" size="sm" icon="refresh-cw">Refresh digest</Button>
   <Button variant="back" onClick={onBack}>Workloads</Button> */
function Button({
  variant = "secondary",
  size,
  icon,
  iconAfter,
  iconSize,
  iconOnly = false,
  block = false,
  disabled = false,
  disabledReason,
  tipAlign = "center",
  children,
  className,
  ...rest
}) {
  const [tipId] = React.useState(() => "rh-btn-tip-" + ++_btnTip);
  const back = variant === "back";
  const sz = size || (back ? "sm" : "md");
  const soft = !!disabledReason && disabled;
  const cls = ["btn", back ? "ghost" : variant, sz !== "md" && sz, back && "back", iconOnly && "icon", block && "block", className].filter(Boolean).join(" ");
  const isz = iconSize || (back ? 15 : _BTN_ICON[sz] || 15);
  const lead = icon || (back ? "chevron-left" : null);
  const a11y = {
    "aria-disabled": soft ? "true" : undefined,
    "aria-describedby": soft ? tipId : undefined
  };
  const el = /*#__PURE__*/React.createElement("button", _extends({
    type: "button",
    className: cls,
    disabled: disabled && !soft
  }, a11y, rest), lead ? /*#__PURE__*/React.createElement(Icon, {
    name: lead,
    size: isz
  }) : null, iconOnly ? null : children, iconAfter ? /*#__PURE__*/React.createElement(Icon, {
    name: iconAfter,
    size: isz
  }) : null);
  if (!soft) return el;
  return /*#__PURE__*/React.createElement("span", {
    className: "has-tip" + (tipAlign === "end" ? " tip-end" : "")
  }, el, /*#__PURE__*/React.createElement("span", {
    className: "tip",
    role: "tooltip",
    id: tipId
  }, disabledReason));
}

/* JumpButton — the small arrow that jumps from a row to its audit entries or
   target (`.act-jump`). Name it with `label`; `title` defaults to the label. */
function JumpButton({
  label,
  title,
  icon = "arrow-up-right",
  onClick
}) {
  return /*#__PURE__*/React.createElement("button", {
    className: "act-jump",
    title: title || label,
    "aria-label": label,
    onClick: onClick
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 13
  }));
}

/* LinkButton — an inline text link that acts (`.dash-link`): "View all",
   "View audit entries". The trailing glyph says where it goes. */
function LinkButton({
  icon = "chevron-right",
  children,
  onClick,
  style
}) {
  return /*#__PURE__*/React.createElement("button", {
    className: "dash-link",
    onClick: onClick,
    style: style
  }, children, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 13
  }));
}

// ---- components/src/IconButton.jsx ----
function _extends() { return _extends = Object.assign ? Object.assign.bind() : function (n) { for (var e = 1; e < arguments.length; e++) { var t = arguments[e]; for (var r in t) ({}).hasOwnProperty.call(t, r) && (n[r] = t[r]); } return n; }, _extends.apply(null, arguments); }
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

/* Runhold Design System — IconButton.jsx
   Square, borderless top-bar / panel-header control (`.icon-btn`, polish.css). */

/* IconButton — an icon-only control with an accessible name.
   <IconButton icon="x" label="Close panel" onClick={onClose} /> */
function IconButton({
  icon,
  size = 16,
  iconClassName,
  label,
  className,
  children,
  ...rest
}) {
  return /*#__PURE__*/React.createElement("button", _extends({
    className: "icon-btn" + (className ? " " + className : ""),
    "aria-label": label
  }, rest), icon ? /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: size,
    className: iconClassName
  }) : null, children);
}

// ---- components/src/Card.jsx ----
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

/* Runhold Design System — Card.jsx
   The surface panel (`.card`, surfaces.css) with its optional header row.
   Prop names match the BitGauge system's Card. Runhold additions: `meta` (muted
   caption at the header's right edge) and `compact` (tighter body padding). */

/* Card — surface-2, hairline border, radius-lg.
   <Card title="Recent runs" icon="history" padded={false}>…table…</Card> */
function Card({
  title,
  icon,
  actions,
  meta,
  children,
  padded = true,
  compact = false,
  clip = true,
  as = "div",
  headingLevel,
  label,
  labelledBy,
  titleId,
  className,
  style
}) {
  const T = as;
  const H = headingLevel ? "h" + Math.min(6, Math.max(1, headingLevel)) : "span";
  return /*#__PURE__*/React.createElement(T, {
    className: "card" + (clip ? " clip" : "") + (className ? " " + className : ""),
    "aria-label": label,
    "aria-labelledby": labelledBy,
    style: style
  }, title ? /*#__PURE__*/React.createElement("div", {
    className: "card-h"
  }, icon ? /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  })) : null, /*#__PURE__*/React.createElement(H, {
    className: "t",
    id: titleId
  }, title), meta != null ? /*#__PURE__*/React.createElement("span", {
    className: "right subtle meta"
  }, meta) : null, actions ? /*#__PURE__*/React.createElement("span", {
    className: "right"
  }, actions) : null) : null, padded ? /*#__PURE__*/React.createElement("div", {
    className: "card-b" + (compact ? " compact" : "")
  }, children) : children);
}

/* CardNote — the muted info line under a settings table (`.card-b.scope`).
   <CardNote>Tokens are stored as cluster secrets…</CardNote> */
function CardNote({
  icon = "info",
  children,
  style
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "card-b scope",
    style: style
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 14
  }), /*#__PURE__*/React.createElement("span", null, children));
}

// ---- components/src/PageHead.jsx ----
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

/* Runhold Design System — PageHead.jsx
   The title block at the top of every list screen (`.page-head`, shell.css). */

/* PageHead — h1, one-line subtitle, optional right-hand actions.
   <PageHead title="Maintenance" sub="Scheduled jobs" actions={<Button icon="plus">New job</Button>} /> */
function PageHead({
  title,
  sub,
  actions
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "page-head"
  }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, title), sub ? /*#__PURE__*/React.createElement("div", {
    className: "sub"
  }, sub) : null), actions ? /*#__PURE__*/React.createElement("div", {
    className: "actions"
  }, actions) : null);
}

// ---- components/src/Table.jsx ----
function _extends() { return _extends = Object.assign ? Object.assign.bind() : function (n) { for (var e = 1; e < arguments.length; e++) { var t = arguments[e]; for (var r in t) ({}).hasOwnProperty.call(t, r) && (n[r] = t[r]); } return n; }, _extends.apply(null, arguments); }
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

/* Runhold Design System — Table.jsx
   The one definition of `.tbl` markup (tables.css; flip + pinned actions in
   screens.css / responsive.css). Prop names match the BitGauge system's Table.
   Runhold addition: `wrap` puts the table in its horizontal-scroll `.tbl-wrap`
   (the console pins the actions column inside it). */

/* TableWrap — the horizontal-scroll container a wide table sits in. */
function TableWrap({
  children,
  style,
  className
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "tbl-wrap" + (className ? " " + className : ""),
    style: style
  }, children);
}

/* Table — columns + rows; the consumer provides data and cell content.
   <Table flip columns={[{ key: "when", label: "When" }, { key: "dur", label: "Duration", num: true }]} rows={runs} /> */
function Table({
  columns,
  rows = [],
  groups,
  selected = [],
  onRowClick,
  onSort,
  flip = false,
  label,
  fixed = false,
  wrap = false,
  wrapStyle,
  className,
  style,
  rowProps,
  after
}) {
  const cls = "tbl" + (flip ? " flip" : "") + (className ? " " + className : "");
  const tStyle = fixed ? Object.assign({
    tableLayout: "fixed"
  }, style) : style;
  const head = /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, columns.map((c, j) => {
    const hp = c.headProps || {};
    const st = c.width ? Object.assign({
      width: c.width
    }, hp.style) : hp.style;
    const text = c.head !== undefined ? c.head : c.label;
    if (c.sort) {
      // Sortable header (`.sortable` + `.th-sort`, tables.css): ascending → descending → off.
      const on = c.sort === "ascending" || c.sort === "descending";
      return /*#__PURE__*/React.createElement("th", {
        key: c.key != null ? c.key : j,
        className: "sortable" + (c.num ? " num" : ""),
        "aria-sort": c.sort,
        style: st
      }, /*#__PURE__*/React.createElement("button", {
        type: "button",
        className: "th-sort",
        onClick: onSort ? () => onSort(c) : undefined,
        title: on ? "Sorted " + c.sort + " — click to " + (c.sort === "ascending" ? "reverse" : "clear") : "Sort by " + text
      }, text, /*#__PURE__*/React.createElement(Icon, {
        name: on ? c.sort === "ascending" ? "arrow-up" : "arrow-down" : "arrow-up-down",
        size: 12
      })));
    }
    return /*#__PURE__*/React.createElement("th", _extends({
      key: c.key != null ? c.key : j
    }, hp, {
      className: c.num ? "num" : hp.className,
      style: st
    }), text);
  })));
  const row = (r, i) => {
    const rp = rowProps ? rowProps(r, i) || {} : {};
    const id = r && r.id !== undefined ? r.id : i;
    const rc = [rp.className, onRowClick ? "rowlink" : "", selected.includes(id) ? "sel" : ""].filter(Boolean).join(" ");
    const {
      key: rk,
      ...rpRest
    } = rp;
    return /*#__PURE__*/React.createElement(React.Fragment, {
      key: rk != null ? rk : id
    }, /*#__PURE__*/React.createElement("tr", _extends({}, rpRest, {
      className: rc || undefined,
      onClick: onRowClick ? () => onRowClick(r) : rp.onClick
    }), columns.map((c, j) => {
      const cp = c.cellProps ? c.cellProps(r, i) || {} : {};
      const content = c.render ? c.render(r, i) : r[c.key];
      if (c.rowHeader) return /*#__PURE__*/React.createElement("th", _extends({
        key: c.key != null ? c.key : j,
        scope: "row"
      }, cp), content);
      return /*#__PURE__*/React.createElement("td", _extends({
        key: c.key != null ? c.key : j,
        "data-label": typeof c.label === "string" ? c.label : undefined
      }, cp, {
        className: c.num ? "num" + (cp.className ? " " + cp.className : "") : cp.className
      }), content);
    })), after ? after(r, i) : null);
  };
  const bodies = groups ? groups.map((g, gi) => /*#__PURE__*/React.createElement("tbody", {
    key: g.key != null ? g.key : gi
  }, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", _extends({
    colSpan: columns.length,
    scope: "rowgroup"
  }, g.headProps || {}), g.label)), (g.rows || []).map(row))) : /*#__PURE__*/React.createElement("tbody", null, rows.map(row));
  const table = /*#__PURE__*/React.createElement("table", {
    className: cls,
    "aria-label": label,
    style: tStyle
  }, head, bodies);
  return wrap ? /*#__PURE__*/React.createElement(TableWrap, {
    style: wrapStyle
  }, table) : table;
}

// ---- components/src/Modal.jsx ----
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

/* Runhold Design System — Modal.jsx
   A centred overlay on a scrim (`.modal-wrap` + `.scrim`, dialog.css) that makes
   its content modal while `active`: the rest of the page is inert, focus moves
   inside and Tab wraps; on close focus returns to the invoking control.
   Prop names match the BitGauge system's Modal (`as`, `active`, `onOutside`);
   unlike BitGauge's it carries the scrim, because every Runhold overlay has one. */

const _MODAL_FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]):not([type="hidden"]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';
const _MODAL_SKIP = /^(SCRIPT|STYLE|LINK|META|TEMPLATE|NOSCRIPT)$/;
function useModal(ref, active = true) {
  React.useEffect(() => {
    const el = ref.current;
    if (!active || !el) return undefined;
    const prev = document.activeElement,
      hidden = [];
    for (let n = el; n.parentElement && n !== document.body; n = n.parentElement) {
      for (const s of n.parentElement.children) {
        if (s === n || _MODAL_SKIP.test(s.tagName) || s.inert || s.hasAttribute("data-modal-exempt")) continue;
        s.inert = true;
        hidden.push(s);
      }
    }
    const tabbables = () => [...el.querySelectorAll(_MODAL_FOCUSABLE)].filter(x => x.getClientRects().length);
    if (!el.contains(document.activeElement)) {
      const t = tabbables();
      if (t[0]) t[0].focus({
        preventScroll: true
      });
    }
    const key = e => {
      if (e.key !== "Tab" || e.defaultPrevented) return;
      const t = tabbables();
      if (!t.length) return;
      const a = document.activeElement;
      if (e.shiftKey && a === t[0]) {
        e.preventDefault();
        t[t.length - 1].focus();
      } else if (!e.shiftKey && a === t[t.length - 1]) {
        e.preventDefault();
        t[0].focus();
      }
    };
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("keydown", key, true);
      hidden.forEach(s => {
        s.inert = false;
      });
      if (prev && prev.isConnected && prev.focus) prev.focus({
        preventScroll: true
      });
    };
  }, [active]);
}

/* Modal — <Modal onOutside={onClose}><div className="palette" role="dialog" aria-label="…">…</div></Modal> */
function Modal({
  as = "div",
  active = true,
  onOutside,
  children,
  className,
  ...rest
}) {
  const ref = React.useRef(null);
  useModal(ref, active);
  return React.createElement(as, Object.assign({
    ref,
    className: "modal-wrap" + (className ? " " + className : "")
  }, rest), /*#__PURE__*/React.createElement("div", {
    className: "scrim",
    onClick: onOutside
  }), children);
}

// ---- components/src/NodeChip.jsx ----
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

/* Runhold Design System — NodeChip.jsx
   The node-name chip used wherever a resource names the node it runs on
   (`.nodechip`, `.nodechips`, detail.css). */

/* NodeChip — a node name; a button that opens the node when `onClick` is given.
   `offline` adds the agent-offline glyph. */
function NodeChip({
  node,
  onClick,
  offline = false
}) {
  if (!onClick) return /*#__PURE__*/React.createElement("span", {
    className: "nodechip"
  }, node);
  return /*#__PURE__*/React.createElement("button", {
    className: "nodechip clickable",
    onClick: onClick
  }, node, offline && /*#__PURE__*/React.createElement(Icon, {
    name: "wifi-off",
    size: 11,
    style: {
      color: "var(--warn-fg)",
      marginLeft: 4
    }
  }));
}

/* NodeChips — a wrapped row of clickable node chips.
   <NodeChips nodes={w.nodes} offline={["helios"]} onOpen={onOpenNode} /> */
function NodeChips({
  nodes = [],
  offline = [],
  onOpen
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "nodechips"
  }, nodes.map(n => /*#__PURE__*/React.createElement(NodeChip, {
    key: n,
    node: n,
    offline: offline.includes(n),
    onClick: () => onOpen && onOpen(n)
  })));
}

// ---- components/src/SpecEmpty.jsx ----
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

/* Runhold Design System — SpecEmpty.jsx
   The one-line "nothing here" inside a detail section (`.spec-empty`, detail.css). */

/* SpecEmpty — <SpecEmpty>No runs recorded for this job.</SpecEmpty> */
function SpecEmpty({
  children,
  style
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty",
    style: style
  }, children);
}

// ---- components/src/DetailParts.jsx ----
/* Runhold Design System — DetailParts.jsx
   First written in the console's DetailParts.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* DetailParts — shared building blocks for the Workload Detail and Container
   Detail screens (single-scroll, sectioned layout). These are the reusable
   components introduced by the detail redesign; both screens compose them so
   spec sections, state signals, and the canonical action bar read identically.

   Exports (window):
     <DetailActionBar>   sticky canonical action bar (safe actions + ⋯)
     <ActionBtn>         one action; disabled-with-reason tooltip variant
     <Section>           titled card section (icon · title · right slot · body)
     <KV>                label/value spec grid (values may be nodes)
     <CopyableId>        monospace id + copy affordance
     <Signal>            state-specific troubleshooting banner (4 variants)
     <PortsTable> <MountsTable> <NetworksTable>   compact spec tables
     <ChipList>          env-name / label chips (with redaction note)
     <LogsSupport>       logging-driver / API-read support block
     <SiblingList>       sibling-instance link row
     ownerType()         "Swarm" | "Compose" | "Standalone" from owner string */

/* Canonical action bar. Common safe actions stay visible; destructive/rare
   actions live in the ⋯ menu and open the preflight (actions-and-edge-cases.md).
   Sticky so it stays reachable while the operator scrolls a long detail page. */
function DetailActionBar({
  label,
  children
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "detail-actionbar",
    role: "toolbar",
    "aria-label": label
  }, children);
}

/* One action button. `disabled` + `reason` renders the greyed button with a
   tooltip that explains why (agent offline, already current, policy…) — shown
   on hover AND keyboard focus, mirrored via aria-describedby (review 3.4). */
function ActionBtn({
  icon,
  label,
  onClick,
  primary,
  danger,
  disabled,
  reason,
  tipSide
}) {
  const cls = "btn " + (primary ? "primary" : danger ? "danger" : "secondary");
  if (disabled) {
    return /*#__PURE__*/React.createElement(BlockedBtn, {
      className: cls,
      icon: icon,
      label: label,
      reason: reason,
      tipEnd: tipSide === "end"
    });
  }
  return /*#__PURE__*/React.createElement("button", {
    className: cls,
    onClick: onClick
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 15
  }), label);
}

/* Inline action progress (states.md): [Run now] → [Running…] → [Done ✓].
   Routine job/action progress is NEVER a modal; the button itself carries the
   state. The caller owns the state machine ("idle" | "running" | "done") and
   resets to idle after ~3s. Supports the disabled-with-reason tooltip like
   <ActionBtn>. Added by the Maintenance pass — the only DetailParts extension. */
function ProgressBtn({
  icon,
  label,
  runningLabel = "Running…",
  doneLabel = "Done",
  state = "idle",
  onClick,
  primary = true,
  sm,
  disabled,
  reason
}) {
  const base = "btn " + (primary ? "primary" : "secondary") + (sm ? " sm" : "");
  const isz = sm ? 13 : 15;
  if (state === "running") {
    return /*#__PURE__*/React.createElement("button", {
      className: base + " is-running",
      disabled: true,
      "aria-live": "polite"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "loader",
      size: isz,
      className: "m-spin"
    }), runningLabel);
  }
  if (state === "done") {
    return /*#__PURE__*/React.createElement("button", {
      className: base + " is-done",
      disabled: true,
      "aria-live": "polite"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "check",
      size: isz
    }), doneLabel, " \u2713");
  }
  if (disabled) {
    return /*#__PURE__*/React.createElement(BlockedBtn, {
      className: base,
      icon: icon,
      iconSize: isz,
      label: label,
      reason: reason
    });
  }
  return /*#__PURE__*/React.createElement("button", {
    className: base,
    onClick: onClick
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: isz
  }), label);
}

/* Titled section — same card vocabulary as the rest of the console. */
function Section({
  icon,
  title,
  right,
  children,
  count,
  pad = true,
  className
}) {
  return /*#__PURE__*/React.createElement("section", {
    className: "card" + (className ? " " + className : ""),
    style: {
      overflow: "hidden"
    }
  }, title && /*#__PURE__*/React.createElement("div", {
    className: "card-h"
  }, icon && /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "t"
  }, title), count != null && /*#__PURE__*/React.createElement("span", {
    className: "faint mono",
    style: {
      fontSize: "var(--text-caption)"
    }
  }, count), right && /*#__PURE__*/React.createElement("span", {
    className: "right"
  }, right)), pad ? /*#__PURE__*/React.createElement("div", {
    className: "card-b"
  }, children) : children);
}

/* Spec grid — label : value. rows = [{ k, v, mono, full, copy }]. `v` may be a
   React node. `full` spans the value across both columns (long refs). Fields
   that are unknown ("—") render muted, never guessed. */
function KV({
  rows
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "kv"
  }, rows.filter(Boolean).map((r, i) => /*#__PURE__*/React.createElement(React.Fragment, {
    key: i
  }, /*#__PURE__*/React.createElement("span", {
    className: "k"
  }, r.k), /*#__PURE__*/React.createElement("span", {
    className: "v" + (r.mono ? " mono" : "") + (r.v === "—" || r.muted ? " muted" : "")
  }, r.v == null || r.v === "" ? "—" : r.v))));
}

/* Copyable monospace identifier (container/service/task ID). */
function CopyableId({
  value,
  short,
  onCopy,
  what
}) {
  if (!value || value === "—") return /*#__PURE__*/React.createElement("span", {
    className: "faint mono"
  }, "\u2014");
  return /*#__PURE__*/React.createElement("button", {
    className: "idline",
    onClick: () => onCopy && onCopy(value, what || "ID"),
    title: "Copy " + (what || "ID")
  }, /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, short || value), /*#__PURE__*/React.createElement(Icon, {
    name: "copy",
    size: 13
  }));
}

/* State-specific troubleshooting signal. Variants: danger / warn / info / ok.
   icon + title + body + optional action — color is never the only signal. */
function Signal({
  variant = "info",
  icon,
  title,
  children,
  action
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "signal " + variant,
    role: variant === "danger" ? "alert" : "status"
  }, /*#__PURE__*/React.createElement("span", {
    className: "si"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon || (variant === "danger" ? "circle-x" : variant === "warn" ? "triangle-alert" : variant === "ok" ? "circle-check" : "info"),
    size: 17
  })), /*#__PURE__*/React.createElement("div", {
    className: "body"
  }, title && /*#__PURE__*/React.createElement("div", {
    className: "st"
  }, title), children && /*#__PURE__*/React.createElement("div", {
    className: "sb"
  }, children)), action && /*#__PURE__*/React.createElement("div", {
    className: "sa"
  }, action));
}
function PortsTable({
  ports
}) {
  if (!ports || ports.length === 0) return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty"
  }, "No published ports.");
  return /*#__PURE__*/React.createElement("table", {
    className: "spectbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Published"), /*#__PURE__*/React.createElement("th", null, "Target"), /*#__PURE__*/React.createElement("th", null, "Proto"))), /*#__PURE__*/React.createElement("tbody", null, ports.map((p, i) => /*#__PURE__*/React.createElement("tr", {
    key: i
  }, /*#__PURE__*/React.createElement("td", {
    className: "mono"
  }, p.published), /*#__PURE__*/React.createElement("td", {
    className: "mono"
  }, p.target), /*#__PURE__*/React.createElement("td", {
    className: "mono"
  }, p.proto)))));
}

/* The IP column is always there: "—" says the address is unknown (a Swarm
   service's spec names its networks but not its tasks' addresses), which an
   absent column would hide. */
function NetworksTable({
  networks
}) {
  if (!networks || networks.length === 0) return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty"
  }, "No attached networks.");
  return /*#__PURE__*/React.createElement("table", {
    className: "spectbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Network"), /*#__PURE__*/React.createElement("th", null, "IP"))), /*#__PURE__*/React.createElement("tbody", null, networks.map((n, i) => /*#__PURE__*/React.createElement("tr", {
    key: i
  }, /*#__PURE__*/React.createElement("td", null, n.name || n), /*#__PURE__*/React.createElement("td", {
    className: "mono ip"
  }, n.ip || "—")))));
}
function MountsTable({
  mounts
}) {
  if (!mounts || mounts.length === 0) return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty"
  }, "No mounts.");
  return /*#__PURE__*/React.createElement("table", {
    className: "spectbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Type"), /*#__PURE__*/React.createElement("th", null, "Source"), /*#__PURE__*/React.createElement("th", null, "Destination"), /*#__PURE__*/React.createElement("th", null, "Mode"))), /*#__PURE__*/React.createElement("tbody", null, mounts.map((m, i) => /*#__PURE__*/React.createElement("tr", {
    key: i
  }, /*#__PURE__*/React.createElement("td", null, m.type), /*#__PURE__*/React.createElement("td", {
    className: "mono wrap"
  }, m.src), /*#__PURE__*/React.createElement("td", {
    className: "mono wrap"
  }, m.dest), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
    className: "rwflag " + (m.ro ? "ro" : "rw")
  }, m.ro ? "ro" : "rw"))))));
}

/* Chip list — environment-variable NAMES (values redacted) or label entries.
   Spec rule: env values and secret values are never shown. */
function ChipList({
  items,
  redacted,
  empty,
  kind,
  mono = false
}) {
  if (!items || (Array.isArray(items) ? items.length === 0 : Object.keys(items).length === 0)) return /*#__PURE__*/React.createElement(SpecEmpty, null, empty || "None.");
  // Array items are names, or { k, icon } for a chip with a leading glyph (configs, secrets).
  const entries = Array.isArray(items) ? items.map(x => x && typeof x === "object" ? [x.k, null, x.icon] : [x, null]) : Object.entries(items);
  return /*#__PURE__*/React.createElement("div", {
    className: "chiplist"
  }, entries.map(([k, v, icon], i) => /*#__PURE__*/React.createElement("span", {
    className: "speckip" + (kind === "label" ? " label" : ""),
    key: i
  }, icon && /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 12
  }), /*#__PURE__*/React.createElement("span", {
    className: "ck" + (mono ? " mono" : "")
  }, k), !redacted && v != null && /*#__PURE__*/React.createElement("span", {
    className: "cv mono"
  }, v))));
}

/* Logging driver / API-read support. Renders a clear unsupported-driver state
   rather than implying logs simply don't exist (containers.md state handling). */
function LogsSupport({
  driver,
  available,
  onOpenLogs,
  blocked
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "logsupport" + (available ? " ok" : " warn")
  }, /*#__PURE__*/React.createElement("div", {
    className: "ls-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "ls-k"
  }, "Logging driver"), /*#__PURE__*/React.createElement("span", {
    className: "ls-v mono"
  }, driver || "json-file")), /*#__PURE__*/React.createElement("div", {
    className: "ls-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "ls-k"
  }, "Docker API log reads"), /*#__PURE__*/React.createElement("span", {
    className: "ls-v"
  }, available ? /*#__PURE__*/React.createElement("span", {
    className: "ls-yes"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "check",
    size: 13
  }), "Supported") : /*#__PURE__*/React.createElement("span", {
    className: "ls-no"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "file-x",
    size: 13
  }), "Not supported by this driver"))), !available && /*#__PURE__*/React.createElement("div", {
    className: "ls-note"
  }, "The ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, driver), " driver doesn\u2019t expose container logs to the Docker API. Historical lines may be rotated or shipped elsewhere \u2014 switch the driver in your IaC to read logs here. This is not a Runhold failure."), available && onOpenLogs && /*#__PURE__*/React.createElement(ActionBtn, {
    icon: "scroll-text",
    label: "Open logs",
    onClick: onOpenLogs,
    disabled: blocked,
    reason: "Agent offline \u2014 log stream unavailable"
  }));
}

/* Sibling instances — other containers/tasks of the same parent workload. */
function SiblingList({
  siblings,
  currentId,
  onOpen,
  onOpenTask
}) {
  if (!siblings || siblings.length === 0) return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty"
  }, "This is the only instance of its workload.");
  return /*#__PURE__*/React.createElement("div", {
    className: "sib-list"
  }, siblings.map(s => {
    const isCur = s.id === currentId;
    const failedPre = s.kind === "task" && !s.containerId;
    return /*#__PURE__*/React.createElement("button", {
      key: s.id,
      className: "sib" + (isCur ? " current" : ""),
      disabled: isCur,
      onClick: () => isCur ? null : failedPre ? onOpenTask && onOpenTask(s) : onOpen && onOpen(s.id),
      "aria-current": isCur ? "true" : undefined
    }, /*#__PURE__*/React.createElement(StatusBadge, {
      status: s.state
    }), /*#__PURE__*/React.createElement("span", {
      className: "sib-id mono"
    }, s.label || s.id), /*#__PURE__*/React.createElement("span", {
      className: "nodechip"
    }, s.node), isCur ? /*#__PURE__*/React.createElement("span", {
      className: "sib-tag"
    }, "this instance") : failedPre ? /*#__PURE__*/React.createElement("span", {
      className: "sib-go"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "file-json",
      size: 13
    }), "task") : /*#__PURE__*/React.createElement("span", {
      className: "sib-go"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "arrow-right",
      size: 13
    })));
  }));
}

// ---- components/src/Banners.jsx ----
/* Runhold Design System — connectivity banners.
   First written in the console's App.jsx and NodeDetail.jsx; the console
   consumes them from the bundle.

     <ConnLostBanner>      controller unreachable — danger strip under the top bar (assertive)
     <AgentOfflineBanner>  an agent is offline — warn strip under the top bar (assertive)
     <NodeOfflineBlock>    node detail: this node's agent is unreachable */

/* Connection-lost banner (assertive) — cached data stays; mutations disabled. */
function ConnLostBanner() {
  return /*#__PURE__*/React.createElement("div", {
    className: "conn-lost",
    role: "alert"
  }, /*#__PURE__*/React.createElement("span", {
    className: "x"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "cloud-off",
    size: 15
  })), /*#__PURE__*/React.createElement("span", null, "Lost connection to the controller. Reconnecting\u2026"), /*#__PURE__*/React.createElement(RetryCountdown, null), /*#__PURE__*/React.createElement("span", {
    className: "mono",
    style: {
      marginLeft: "auto",
      fontSize: "var(--text-caption)"
    }
  }, "cached data shown \xB7 mutating actions disabled"));
}

/* Agent-offline cluster banner (assertive) — mandated whenever an agent is offline. */
function AgentOfflineBanner({
  node,
  onView
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "agent-banner",
    role: "alert"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "triangle-alert",
    size: 16,
    className: "x"
  }), /*#__PURE__*/React.createElement("span", {
    className: "msg"
  }, "Agent on ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, node.id), " is offline. Some actions are unavailable.", /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, " Last contact: ", node.lastSeen, ".")), /*#__PURE__*/React.createElement("button", {
    className: "ba-link",
    onClick: onView
  }, "View node", /*#__PURE__*/React.createElement(Icon, {
    name: "arrow-right",
    size: 14
  })));
}

/* Node detail — explicit read-only block while the node's agent is offline. */
function NodeOfflineBlock({
  lastSeen
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "block",
    style: {
      marginBottom: "var(--space-4)"
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "h"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "wifi-off",
    size: 16
  }), "This node\u2019s agent is unreachable."), /*#__PURE__*/React.createElement("div", {
    className: "b"
  }, "Last contact ", /*#__PURE__*/React.createElement("b", null, lastSeen), ". Read-only inventory is shown below and may be stale \u2014 logs, terminal, prune, restart, and remove are unavailable on this node."));
}

// ---- components/src/WorkloadParts.jsx ----
/* Runhold Design System — Workload & Container Detail parts.
   First written in the console (WorkloadDetail.jsx, ContainerDetail.jsx,
   common.jsx); the console consumes them from the bundle.

     fmtDigest()            canonical short digest (sha256:9 hex…4 hex)
     <ImagePanel>           Image & update panel (declared / running / remote digests)
     <RefreshHistoryTable>  one row per digest-refresh attempt
     instancesOf()          a workload's instances (Swarm tasks, else containers)
     <InstancesTable>       workload instances (tasks / containers)
     workloadSignals()      Workload Detail state signals
     containerSignals()     Container Detail ownership note + state signals */

/* Canonical digest display — one truncation rule everywhere (cross-cutting 12.1):
   always sha256:<first 9>…<last 4>. Inputs may arrive pre-truncated or full. */
function fmtDigest(d) {
  if (!d || d === "—") return "—";
  let s = String(d);
  if (!s.startsWith("sha256:")) s = "sha256:" + s;
  const hex = s.slice(7);
  if (hex.includes("…")) return s; // already in canonical short form
  if (hex.length <= 13) return s; // short enough, leave as-is
  return "sha256:" + hex.slice(0, 9) + "…" + hex.slice(-4);
}

/* Refresh history — one row per digest-refresh attempt (manual or scheduled).
   Outcome reuses the maintenance RunOutcome vocabulary; digests only appear
   when a refresh actually applied. Sample rows unless the workload carries its own. */
/* A timeout is the absence of knowledge, not a degraded outcome, so it stays
   neutral; partial is a degradation Runhold observed (amber). */
const REFRESH_OUTCOME = {
  applied: "ok",
  skipped: "skip",
  failed: "fail",
  partial: "warn",
  timeout: "skip"
};
function refreshHistoryOf(w) {
  if (w.refreshHistory) return w.refreshHistory;
  return [{
    started: "10/6/2026, 5:54:37 PM",
    outcome: "applied",
    actor: "admin",
    oldDigest: "sha256:aaaa1111",
    newDigest: "sha256:bbbb2222"
  }, {
    started: "10/6/2026, 4:54:37 PM",
    outcome: "skipped",
    actor: "scheduler"
  }, {
    started: "10/6/2026, 3:54:37 PM",
    outcome: "failed",
    actor: "admin",
    detail: "dial tcp: connect: connection refused"
  }];
}
function RefreshHistoryTable({
  rows
}) {
  const dash = /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, "\u2014");
  const dig = d => d ? /*#__PURE__*/React.createElement("span", {
    className: "mono rht-dig"
  }, d) : dash;
  return /*#__PURE__*/React.createElement("div", {
    className: "tbl-wrap rht-wrap"
  }, /*#__PURE__*/React.createElement("table", {
    className: "tbl flip rht-tbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Started"), /*#__PURE__*/React.createElement("th", null, "Outcome"), /*#__PURE__*/React.createElement("th", null, "Actor"), /*#__PURE__*/React.createElement("th", null, "Old digest"), /*#__PURE__*/React.createElement("th", null, "New digest"), /*#__PURE__*/React.createElement("th", null, "Detail"))), /*#__PURE__*/React.createElement("tbody", null, rows.map((r, i) => /*#__PURE__*/React.createElement("tr", {
    key: i
  }, /*#__PURE__*/React.createElement("th", {
    scope: "row",
    className: "rowhead mono rht-started"
  }, r.started), /*#__PURE__*/React.createElement("td", {
    "data-label": "Outcome"
  }, /*#__PURE__*/React.createElement("span", {
    className: "outcome-chip outcome--" + r.outcome
  }, r.outcome)), /*#__PURE__*/React.createElement("td", {
    "data-label": "Actor",
    className: r.actor === "scheduler" ? "subtle" : ""
  }, r.actor), /*#__PURE__*/React.createElement("td", {
    "data-label": "Old digest"
  }, dig(r.oldDigest)), /*#__PURE__*/React.createElement("td", {
    "data-label": "New digest"
  }, dig(r.newDigest)), /*#__PURE__*/React.createElement("td", {
    "data-label": "Detail"
  }, r.detail ? /*#__PURE__*/React.createElement("span", {
    className: "mono rht-detail" + (r.outcome === "failed" ? " err-text" : " subtle")
  }, r.detail) : dash))))));
}

/* Image & update — why an image can or cannot update is first-class
   (workloads.md § Image and Update + actions-and-edge-cases § Update framing). */
/* The server's sentence for why a digest refresh is unavailable on this
   workload (workloads.md § Per-type section rendering), or null. */
function refreshUnavailableOf(w) {
  if (w.stale) return "Digest refresh is unavailable: an agent backing this workload is offline.";
  if (w.type === "Standalone") return "Digest refresh is unavailable: digest refresh is not available for this workload type.";
  return null;
}
function ImagePanel({
  w,
  onRefresh,
  blocked,
  inFlight
}) {
  const U = UPDATE_BADGE[w.update];
  const unavailable = refreshUnavailableOf(w);
  const digestPinned = w.update === "pinned" && w.pinKind === "digest";
  return /*#__PURE__*/React.createElement("div", {
    className: "digest"
  }, /*#__PURE__*/React.createElement("div", {
    className: "digline"
  }, /*#__PURE__*/React.createElement("span", {
    className: "tag"
  }, "Declared"), /*#__PURE__*/React.createElement("span", {
    className: "hash declared"
  }, w.declared === "—" && w.type !== "Standalone" ? "— (no declared reference)" : w.image)), /*#__PURE__*/React.createElement("div", {
    className: "digline"
  }, /*#__PURE__*/React.createElement("span", {
    className: "tag"
  }, "Running"), /*#__PURE__*/React.createElement("span", {
    className: "hash same"
  }, w.running)), w.remote && w.update === "available" && /*#__PURE__*/React.createElement("div", {
    className: "digline"
  }, /*#__PURE__*/React.createElement("span", {
    className: "tag"
  }, "Remote"), /*#__PURE__*/React.createElement("span", {
    className: "arrow"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "arrow-right",
    size: 14
  })), /*#__PURE__*/React.createElement("span", {
    className: "hash diff"
  }, w.remote)), /*#__PURE__*/React.createElement("div", {
    className: "updnote"
  }, /*#__PURE__*/React.createElement("div", {
    className: "us"
  }, /*#__PURE__*/React.createElement(UpdateBadge, {
    update: w.update,
    from: w.major && w.major[0],
    to: w.major && w.major[1],
    stale: w.stale
  })), /*#__PURE__*/React.createElement("div", {
    className: "um"
  }, digestPinned ? "Immutable digest-pinned image — there is no same-reference digest to refresh to. Change the pinned digest in your IaC to move it." : w.update === "registry-auth" ? w.registryError || "Couldn’t authenticate to the registry to check for updates." : w.update === "available" && unavailable ? "Same reference, new digest published." : U ? U.tip : ""), w.update === "major" && /*#__PURE__*/React.createElement("div", {
    className: "rel-list"
  }, /*#__PURE__*/React.createElement("span", {
    className: "rel-chip"
  }, w.major[1], " available \u2014 major upgrade needs an IaC change")), w.update !== "major" && hasNewRelease(w) && /*#__PURE__*/React.createElement("div", {
    className: "rel-list"
  }, /*#__PURE__*/React.createElement(ReleaseBadge, {
    release: w.release
  }), /*#__PURE__*/React.createElement("span", {
    className: "rel-text"
  }, "Upstream published ", releaseLatest(w.release), " \xB7 running ", w.release.runningTag || "—", " \u2014 informational; adopt it in your IaC."), (w.release.candidates || []).length > 1 && /*#__PURE__*/React.createElement("div", {
    className: "rel-all"
  }, /*#__PURE__*/React.createElement("span", {
    className: "rel-text"
  }, "Newer releases visible (informational \u2014 adopt via IaC):"), w.release.candidates.map(c => /*#__PURE__*/React.createElement("span", {
    key: c.tag,
    className: "rel-chip"
  }, c.kind === "major" ? c.tag + " major" : c.tag)))), w.update !== "major" && w.release && RELEASE_UNANSWERED[w.release.status] && /*#__PURE__*/React.createElement("div", {
    className: "rel-list rel-text"
  }, RELEASE_UNANSWERED[w.release.status])), w.update === "available" && !unavailable && /*#__PURE__*/React.createElement(ActionBtn, {
    icon: "refresh-cw",
    label: "Refresh digest",
    primary: true,
    onClick: () => onRefresh(w),
    disabled: blocked || inFlight,
    reason: blocked ? "Agent offline — runtime actions disabled" : "Update in progress — let it settle first"
  }), unavailable && /*#__PURE__*/React.createElement("p", {
    className: "spec-note"
  }, unavailable));
}

/* Unified instance rows for the workload — Swarm tasks when present, otherwise
   the backing containers. ≤6 columns (workloads.md § Instances). */
function instancesOf(w, data) {
  if (w.type === "Swarm" && data.tasks[w.id]) {
    return data.tasks[w.id].map(t => ({
      kind: "task",
      label: t.slot,
      node: t.node,
      state: t.state,
      desired: t.desired,
      err: t.err,
      exitCode: t.exitCode,
      age: t.since,
      digest: t.digest,
      containerId: t.containerId,
      taskId: t.taskId
    }));
  }
  const cs = data.containers.filter(c => c.workload === w.id);
  if (cs.length) return cs.map(c => ({
    kind: "container",
    label: c.name || c.id,
    node: c.node,
    state: c.state,
    desired: c.desiredState,
    err: c.taskErr,
    exitCode: c.exitCode,
    age: c.since,
    health: c.health,
    digest: (c.repoDigests[0] || "").split("@")[1] || c.imageId,
    containerId: c.id
  }));
  return Array.from({
    length: w.replicas[1]
  }, (_, i) => ({
    kind: "task",
    label: w.id + "." + (i + 1),
    node: w.nodes[i % w.nodes.length],
    state: i < w.replicas[0] ? "running" : "failed",
    age: "—",
    digest: w.running || "—",
    containerId: null
  }));
}

/* Workload instances — compact, ≤6 columns; a row opens Container Detail, or
   task inspect for a Swarm task that never got a container (inst-tag "task").
   instances = [{ kind, label, node, state, desired, err, exitCode, health, age,
   digest, containerId }].
   A container-backed workload (Compose, standalone) passes `actions`
   ({ onAll(action), onLogs(t), onTerminal(t), onAct(t, action) }): the table
   then carries an "All instances" bar and an Actions column, and the instance
   name is the button that opens Container Detail (workloads.md § Instances). */
const INSTANCE_ACTS = [{
  key: "restart",
  icon: "rotate-cw",
  one: "Restart this instance",
  all: "Restart all"
}, {
  key: "stop",
  icon: "square",
  one: "Stop this instance",
  all: "Stop all"
}, {
  key: "remove",
  icon: "trash-2",
  one: "Remove this instance",
  all: "Remove all",
  danger: true
}];
function InstancesTable({
  instances,
  onOpen,
  actions,
  blocked
}) {
  const offline = blocked ? "Agent offline — action unavailable" : null;
  const notRunning = t => t.state !== "running" ? "Container is not running" : null;
  const reasonOf = (t, key) => offline || (key === "stop" || key === "terminal" ? notRunning(t) : null);
  const Act = ({
    icon,
    label,
    reason,
    danger,
    onClick
  }) => /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "iact" + (danger ? " iact--danger" : ""),
    disabled: !!reason,
    title: reason || label,
    "aria-label": label,
    onClick: e => {
      e.stopPropagation();
      onClick();
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 14
  }));
  return /*#__PURE__*/React.createElement(React.Fragment, null, actions && /*#__PURE__*/React.createElement("div", {
    className: "allbar"
  }, /*#__PURE__*/React.createElement("span", {
    className: "allbar-label"
  }, "All instances"), INSTANCE_ACTS.map(a => /*#__PURE__*/React.createElement("button", {
    key: a.key,
    type: "button",
    className: "allbtn" + (a.danger ? " allbtn--danger" : ""),
    disabled: !!offline || !instances.length,
    title: offline || undefined,
    onClick: () => actions.onAll && actions.onAll(a.key)
  }, a.all))), /*#__PURE__*/React.createElement("table", {
    className: "tbl flip instances-tbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Instance"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "State"), /*#__PURE__*/React.createElement("th", null, "Health / error"), /*#__PURE__*/React.createElement("th", {
    className: "num"
  }, "Age"), /*#__PURE__*/React.createElement("th", null, "Digest"), actions && /*#__PURE__*/React.createElement("th", {
    className: "acts-h col-actions"
  }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, instances.map(t => {
    const openable = !!t.containerId || t.kind === "task";
    const go = () => onOpen && onOpen(t);
    const rowOpens = openable && !actions;
    const desiredDiff = t.desired && t.desired !== t.state && !(t.state === "running" && t.desired === "running");
    return /*#__PURE__*/React.createElement("tr", {
      key: t.label,
      className: rowOpens ? "rowlink" : "",
      tabIndex: rowOpens ? 0 : undefined,
      role: rowOpens ? "button" : undefined,
      "aria-label": rowOpens ? t.containerId ? "Open container detail for " + t.label : "Open task details for " + t.label : undefined,
      onClick: rowOpens ? go : undefined,
      onKeyDown: rowOpens ? e => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          go();
        }
      } : undefined
    }, /*#__PURE__*/React.createElement("th", {
      scope: "row",
      className: "rowhead mono",
      style: {
        fontSize: "var(--text-sm)"
      }
    }, actions && openable ? /*#__PURE__*/React.createElement("button", {
      type: "button",
      className: "inst-link",
      onClick: go
    }, t.label) : t.label, !t.containerId && t.kind === "task" && /*#__PURE__*/React.createElement("span", {
      className: "inst-tag",
      title: "No container exists yet \u2014 opens task inspect"
    }, "task")), /*#__PURE__*/React.createElement("td", {
      "data-label": "Node"
    }, /*#__PURE__*/React.createElement("span", {
      className: "nodechip"
    }, t.node)), /*#__PURE__*/React.createElement("td", {
      "data-label": "State"
    }, /*#__PURE__*/React.createElement(StatusBadge, {
      status: t.state,
      pulse: t.state === "running"
    }), desiredDiff && /*#__PURE__*/React.createElement("span", {
      className: "desired-diff",
      title: "Desired state: " + t.desired
    }, "\u2192 ", t.desired)), /*#__PURE__*/React.createElement("td", {
      "data-label": "Health / error"
    }, t.err ? /*#__PURE__*/React.createElement("span", {
      className: "mono err-text"
    }, t.err) : t.exitCode != null ? /*#__PURE__*/React.createElement("span", {
      className: "mono"
    }, "exit ", t.exitCode) : t.health ? /*#__PURE__*/React.createElement("span", {
      className: "subtle",
      style: {
        fontSize: "var(--text-caption)"
      }
    }, t.health) : /*#__PURE__*/React.createElement("span", {
      className: "faint"
    }, "\u2014")), /*#__PURE__*/React.createElement("td", {
      "data-label": "Age",
      className: "num"
    }, t.age), /*#__PURE__*/React.createElement("td", {
      "data-label": "Digest",
      className: "mono",
      style: {
        fontSize: "var(--text-caption)",
        color: "var(--fg-muted)"
      }
    }, fmtDigest(t.digest)), actions && /*#__PURE__*/React.createElement("td", {
      className: "acts col-actions",
      "data-label": "Actions"
    }, /*#__PURE__*/React.createElement(Act, {
      icon: "scroll-text",
      label: "Logs",
      reason: offline,
      onClick: () => actions.onLogs && actions.onLogs(t)
    }), /*#__PURE__*/React.createElement(Act, {
      icon: "terminal-square",
      label: "Terminal",
      reason: reasonOf(t, "terminal"),
      onClick: () => actions.onTerminal && actions.onTerminal(t)
    }), INSTANCE_ACTS.map(a => /*#__PURE__*/React.createElement(Act, {
      key: a.key,
      icon: a.icon,
      label: a.one,
      danger: a.danger,
      reason: reasonOf(t, a.key),
      onClick: () => actions.onAct && actions.onAct(t, a.key)
    }))));
  }))));
}

/* Workload Detail — state-specific troubleshooting signals, most-urgent first.
   Returns [{ v, icon, title, body, action }] for <Signal>. */
function workloadSignals(w, {
  blocked,
  onOpenNode
} = {}) {
  const signals = [];
  if (blocked) signals.push({
    v: "warn",
    icon: "wifi-off",
    title: "This workload runs on a node whose agent is unreachable.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "Last contact ", /*#__PURE__*/React.createElement("b", null, w.lastSeen), ". The state below is last-known and may be stale \u2014 logs, terminal, restart, refresh, stop, and remove are unavailable until the agent reconnects. Read-only inventory stays visible."),
    action: /*#__PURE__*/React.createElement(ActionBtn, {
      icon: "server",
      label: "View node",
      onClick: () => onOpenNode && onOpenNode(w.nodes[0])
    })
  });
  if (w.status === "failed") signals.push({
    v: "danger",
    icon: "circle-x",
    title: "Workload is failed.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, w.health || "One or more tasks are not running.", " Review the failed instances and the timeline below to diagnose without opening raw JSON.")
  });
  if (w.status === "updating") signals.push({
    v: "info",
    icon: "loader",
    title: "Update in progress.",
    body: "A rolling task recreation is underway. Avoid triggering another restart or refresh until it settles — runtime mutating actions are paused below."
  });
  if (w.forensics && w.forensics.rollback) signals.push({
    v: w.forensics.rollbackPhase === "completed" ? "warn" : "danger",
    icon: "undo-2",
    title: "Rollback " + (w.forensics.rollbackPhase || "detected") + ".",
    body: w.forensics.updateMsg
  });
  if (w.update === "registry-auth") signals.push({
    v: "danger",
    icon: "lock",
    title: "Image check failed — registry authentication.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, w.registryError || "Couldn’t authenticate to the registry.", " Runhold can\u2019t determine whether an update exists, so the update state is shown as ", /*#__PURE__*/React.createElement("b", null, "registry auth failed"), " rather than a misleading \u201Ccurrent\u201D.")
  });
  if (w.mode === "job" && w.status === "complete") signals.push({
    v: "info",
    icon: "square-check",
    title: "Job completed.",
    body: "This is a Swarm job (run-to-completion). Runhold will not automatically restart or update it; re-running is an explicit action."
  });
  if (w.noShell) signals.push({
    v: "info",
    icon: "terminal",
    title: "Distroless image — no interactive shell.",
    body: "Terminal cannot attach because the image ships no shell (distroless). This is expected, not a Runhold failure."
  });
  if (w.logsAvailable === false) signals.push({
    v: "warn",
    icon: "file-x",
    title: "Unsupported logging driver.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "The ", /*#__PURE__*/React.createElement("span", {
      className: "mono"
    }, w.logDriver), " driver doesn\u2019t expose logs to the Docker API. Opening Logs explains this rather than showing an empty stream.")
  });
  return signals;
}

/* Container Detail — the ownership-aware action note plus state signals
   (most-urgent first). Returns { ownNote, signals } of { v, icon, title, body, action }. */
function containerSignals(c, {
  owner,
  node,
  parent,
  offline,
  degraded,
  onOpenNode,
  onOpenWorkload
} = {}) {
  // Ownership-aware action note (actions-and-edge-cases.md § Ownership-aware).
  const ownNote = owner === "Swarm" ? {
    v: "warn",
    icon: "git-branch",
    title: "Swarm-managed container.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "Restart / stop / remove on a single task is usually ", /*#__PURE__*/React.createElement("b", null, "not"), " the right action \u2014 Swarm will recreate it to reconcile the service. Prefer the service-level action on the parent workload."),
    action: parent && /*#__PURE__*/React.createElement(ActionBtn, {
      icon: "boxes",
      label: "Open " + c.workload,
      onClick: () => onOpenWorkload(c.workload)
    })
  } : owner === "Compose" ? {
    v: "info",
    icon: "layers",
    title: "Compose-managed container.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "Direct restart / stop / remove is acceptable, but Compose / IaC may recreate this container on the next apply. Your declared definition is untouched.")
  } : {
    v: "info",
    icon: "box",
    title: "Standalone container.",
    body: "No Swarm or Compose ownership metadata — actions apply directly to this container and nothing reconciles it back."
  };

  // State signals (most-urgent first).
  const signals = [];
  if (offline) signals.push({
    v: "warn",
    icon: "wifi-off",
    title: "This node’s agent is unreachable.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "Last contact ", /*#__PURE__*/React.createElement("b", null, node.lastSeen), ". The runtime state below is last-known and may be stale \u2014 logs, terminal, restart, stop, and remove are unavailable until ", /*#__PURE__*/React.createElement("span", {
      className: "mono"
    }, c.node), " reconnects."),
    action: /*#__PURE__*/React.createElement(ActionBtn, {
      icon: "server",
      label: "Open node",
      onClick: () => onOpenNode(c.node)
    })
  });else if (degraded) signals.push({
    v: "warn",
    icon: "plug-zap",
    title: "Agent cannot reach the Docker daemon on this node.",
    body: "The agent is connected, but its local Docker daemon is unreachable, so the runtime state below is last-known and may be stale. Logs, terminal, restart, stop, and remove are unavailable until the daemon is reachable again."
  });
  if (c.state === "failed" || c.state === "exited") signals.push({
    v: "danger",
    icon: "circle-x",
    title: "Container " + (c.state === "exited" ? "exited" : "failed") + ".",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, c.taskErr || "The container is no longer running.", c.exitCode != null && /*#__PURE__*/React.createElement(React.Fragment, null, " Exit code ", /*#__PURE__*/React.createElement("b", null, c.exitCode), "."), c.finished && /*#__PURE__*/React.createElement(React.Fragment, null, " Finished ", /*#__PURE__*/React.createElement("b", null, c.finished), "."), " Parent workload context and the timeline are below.")
  });
  if (c.state === "starting" || c.state === "created") signals.push({
    v: "info",
    icon: "loader",
    title: "Container is " + c.state + ".",
    body: "Logs, health, and terminal may not be available yet until it finishes starting."
  });
  if (c.desiredState && c.desiredState !== c.state && !(c.state === "running" && c.desiredState === "running")) signals.push({
    v: "info",
    icon: "git-compare-arrows",
    title: "Desired state differs from current.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "Swarm wants this task ", /*#__PURE__*/React.createElement("b", null, c.desiredState), " but it is currently ", /*#__PURE__*/React.createElement("b", null, c.state), ". Reconciliation is in progress or blocked \u2014 check the parent service.")
  });
  if (c.noShell) signals.push({
    v: "info",
    icon: "terminal",
    title: "Distroless image — no interactive shell.",
    body: "Terminal cannot attach because the image ships no shell. This is expected, not a Runhold failure."
  });
  if (c.logsAvailable === false) signals.push({
    v: "warn",
    icon: "file-x",
    title: "Unsupported logging driver.",
    body: /*#__PURE__*/React.createElement(React.Fragment, null, "The ", /*#__PURE__*/React.createElement("span", {
      className: "mono"
    }, c.logDriver), " driver doesn\u2019t expose logs to the Docker API. Opening Logs explains this rather than showing an empty stream.")
  });
  return {
    ownNote,
    signals
  };
}

// ---- components/src/Settings.jsx ----
/* Runhold Design System — Settings.jsx
   First written in the console's Settings.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* Section header: title + description on the left, optional action on the right. */
function SecHead({
  title,
  desc,
  action
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "set-sechead"
  }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "h"
  }, title), desc && /*#__PURE__*/React.createElement("div", {
    className: "d"
  }, desc)), action && /*#__PURE__*/React.createElement("div", {
    className: "right"
  }, action));
}

/* A single labelled control row (label + help on the left, control on the right). */
function SetRow({
  label,
  help,
  children
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "set-row"
  }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "set-label"
  }, label), help && /*#__PURE__*/React.createElement("div", {
    className: "set-help"
  }, help)), children);
}
function Seg({
  options,
  value,
  onChange,
  ariaLabel,
  size,
  style
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "seg" + (size === "sm" ? " seg-sm" : ""),
    role: "radiogroup",
    "aria-label": ariaLabel,
    style: style
  }, options.map(([v, lbl, ic]) => /*#__PURE__*/React.createElement("button", {
    key: v,
    role: "radio",
    "aria-checked": value === v,
    className: "seg-btn" + (value === v ? " on" : ""),
    onClick: () => onChange(v)
  }, ic && /*#__PURE__*/React.createElement(Icon, {
    name: ic,
    size: 14
  }), lbl)));
}
function Switch({
  checked,
  onChange,
  label
}) {
  return /*#__PURE__*/React.createElement("button", {
    role: "switch",
    "aria-checked": checked,
    "aria-label": label,
    className: "switch" + (checked ? " on" : ""),
    onClick: () => onChange(!checked)
  }, /*#__PURE__*/React.createElement("span", {
    className: "knob"
  }));
}

/* ---- In-panel empty state ------------------------------------------------- */
function SetEmpty({
  icon,
  title,
  body,
  cta
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "set-empty"
  }, /*#__PURE__*/React.createElement("div", {
    className: "eg"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 20
  })), /*#__PURE__*/React.createElement("div", {
    className: "et"
  }, title), body && /*#__PURE__*/React.createElement("div", {
    className: "em"
  }, body), cta && /*#__PURE__*/React.createElement("button", {
    className: "btn secondary sm",
    style: {
      marginTop: "var(--space-1)"
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "plus",
    size: 14
  }), cta));
}

// ---- components/src/Resources.jsx ----
/* Runhold Design System — Resources.jsx
   First written in the console's Resources.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Resources — non-primary Docker objects (resources.md): networks, volumes,
   configs, secrets, images. Observation and actions stay together. Removal of
   networks/volumes/configs/secrets routes through the dangerous-action
   preflight (handled by App's onMore/confirm).

   These stay tables on desktop/tablet: they are genuine reference data — rows of
   parallel boolean/metadata columns you scan and compare, where alignment reads
   better than cards. Below the mobile breakpoint each `.tbl.flip` row reflows
   into a stacked card (label : value pairs from data-label) so nothing
   h-scrolls (viewports.md). */
const {
  useState: _useStateRes,
  useEffect: _useEffectRes
} = React;

/* Three states, not two. `safe` and `in-use` are decided answers; `unknown` means the consumer
   inventory needed to decide was stale, incomplete, or from an offline or degraded agent. It must
   never be rendered as either of the other two — showing it as "safe" is precisely the falsely-safe
   answer the consumer model exists to prevent. Pass `state` as "safe" | "in-use" | "unknown". */
function SafeCell({
  state
}) {
  if (state === "safe") {
    return /*#__PURE__*/React.createElement("span", {
      className: "safe yes"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "check",
      size: 13
    }), "Safe to remove");
  }
  if (state === "in-use") {
    return /*#__PURE__*/React.createElement("span", {
      className: "safe no"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "lock",
      size: 13
    }), "In use");
  }
  if (state === "protected") {
    return /*#__PURE__*/React.createElement("span", {
      className: "safe no"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "shield",
      size: 13
    }), "Protected");
  }
  return /*#__PURE__*/React.createElement("span", {
    className: "safe unknown"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "circle-help",
    size: 13
  }), "Unknown");
}

/* ReclaimBadge — marks a resource a prune would reclaim (volumes tab). */
function ReclaimBadge({
  label = "candidate"
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "ubadge u-avail"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "trash-2",
    size: 12
  }), label);
}
function Bool({
  v
}) {
  return /*#__PURE__*/React.createElement("span", {
    className: "subtle"
  }, v ? "Yes" : "No");
}

/* Per-image update re-check. A check is monitor-only — it reads the registry and
   mutates nothing — so it needs no confirmation; progress is INLINE on the
   button (states.md: idle → checking… → done ✓), never a modal. A failed check
   returns to idle so it can be retried, and reports why via toast. */
function CheckBtn({
  state,
  onClick,
  title
}) {
  if (state === "running") {
    return /*#__PURE__*/React.createElement("button", {
      className: "iconact is-running",
      disabled: true,
      "aria-live": "polite",
      title: "Checking registry\u2026",
      "aria-label": "Checking registry"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "loader",
      size: 15,
      className: "m-spin"
    }));
  }
  if (state === "done") {
    return /*#__PURE__*/React.createElement("button", {
      className: "iconact is-done",
      disabled: true,
      title: "Check complete",
      "aria-label": "Check complete"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "check",
      size: 15
    }));
  }
  return /*#__PURE__*/React.createElement("button", {
    className: "iconact",
    onClick: onClick,
    title: title,
    "aria-label": "Re-check for updates"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "refresh-cw",
    size: 15
  }));
}

// ---- components/src/Overlays.jsx ----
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
const {
  useState: _useStateOv,
  useEffect: _useEffectOv,
  useRef: _useRefOv
} = React;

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
function ConfirmModal({
  config,
  onCancel,
  onConfirm
}) {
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
    const h = e => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onCancel();
      }
    };
    window.addEventListener("keydown", h, true);
    return () => window.removeEventListener("keydown", h, true);
  }, []);
  return /*#__PURE__*/React.createElement("div", {
    className: "modal-wrap"
  }, /*#__PURE__*/React.createElement("div", {
    className: "scrim",
    onClick: onCancel
  }), /*#__PURE__*/React.createElement("div", {
    className: "modal" + (c.wide ? " wide" : ""),
    role: danger ? "alertdialog" : "dialog",
    "aria-modal": "true",
    "aria-label": c.title
  }, /*#__PURE__*/React.createElement("div", {
    className: "mh"
  }, /*#__PURE__*/React.createElement("div", {
    className: "mi " + (c.kind || "primary")
  }, /*#__PURE__*/React.createElement(Icon, {
    name: c.icon,
    size: 19
  })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h2", {
    className: "mt"
  }, c.title), /*#__PURE__*/React.createElement("div", {
    className: "md",
    dangerouslySetInnerHTML: {
      __html: c.body
    }
  }))), c.preflight && /*#__PURE__*/React.createElement("div", {
    className: "preflight"
  }, /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "Used by"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v"
  }, c.usedBy)), /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "Protected labels"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v mono"
  }, c.protectedLabels)), /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "Last seen used"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v"
  }, c.lastSeen)), c.diff ? /*#__PURE__*/React.createElement("div", {
    className: "pf-diff"
  }, /*#__PURE__*/React.createElement("div", {
    className: "digline"
  }, /*#__PURE__*/React.createElement("span", {
    className: "tag"
  }, "Running"), /*#__PURE__*/React.createElement("span", {
    className: "hash declared"
  }, c.diff.from)), /*#__PURE__*/React.createElement("div", {
    className: "digline"
  }, /*#__PURE__*/React.createElement("span", {
    className: "tag"
  }, "Resolved", /*#__PURE__*/React.createElement("span", {
    className: "arrow"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "arrow-right",
    size: 14
  }))), /*#__PURE__*/React.createElement("span", {
    className: "hash diff"
  }, c.diff.to)), c.diff.ref && /*#__PURE__*/React.createElement("div", {
    className: "pf-diff-ref"
  }, "reference ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, c.diff.ref), " \u2014 unchanged")) : c.newDigest && /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "New digest"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v mono"
  }, c.newDigest)), /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "What will happen"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v"
  }, c.willHappen)), c.blocked ? /*#__PURE__*/React.createElement("div", {
    className: "pf-row" + (blocked ? " is-blocked" : "")
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "Blocked?"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v " + (blocked ? "bad" : "ok")
  }, blocked ? "Yes — " + c.blocked.reason : "Overridden for this action — allowed with confirmation", blocked && c.blocked.remedy && /*#__PURE__*/React.createElement("span", {
    className: "pf-remedy"
  }, c.blocked.remedy))) : /*#__PURE__*/React.createElement("div", {
    className: "pf-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "pf-k"
  }, "Blocked?"), /*#__PURE__*/React.createElement("span", {
    className: "pf-v ok"
  }, "No \u2014 allowed with confirmation")), canOverride && /*#__PURE__*/React.createElement("label", {
    className: "pf-override"
  }, /*#__PURE__*/React.createElement("input", {
    type: "checkbox",
    checked: overridden,
    onChange: e => setOverridden(e.target.checked)
  }), /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("b", null, c.override.label), /*#__PURE__*/React.createElement("span", {
    className: "pf-audit"
  }, c.override.detail || "Admin only · recorded in the audit log")))), c.steps && /*#__PURE__*/React.createElement("div", {
    className: "md-steps"
  }, /*#__PURE__*/React.createElement("div", {
    className: "md-steps-k"
  }, c.stepsTitle || "What will happen"), /*#__PURE__*/React.createElement("ul", null, c.steps.map((s, i) => /*#__PURE__*/React.createElement("li", {
    key: i,
    dangerouslySetInnerHTML: {
      __html: s
    }
  })))), c.note && /*#__PURE__*/React.createElement("div", {
    className: "md-note" + (c.noteKind === "warn" ? " warn" : "")
  }, /*#__PURE__*/React.createElement(Icon, {
    name: c.noteKind === "warn" ? "triangle-alert" : "info",
    size: 14
  }), /*#__PURE__*/React.createElement("span", {
    dangerouslySetInnerHTML: {
      __html: c.note
    }
  })), /*#__PURE__*/React.createElement("div", {
    className: "scope"
  }, /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "shield-check",
    size: 14
  })), c.scope || SCOPE_RUNTIME), /*#__PURE__*/React.createElement("div", {
    className: "mf"
  }, blocked && /*#__PURE__*/React.createElement("span", {
    className: "mf-hint",
    id: "mf-why"
  }, canOverride ? "Blocked — an admin can override above." : "Blocked — resolve the verdict above to continue."), /*#__PURE__*/React.createElement("button", {
    className: "btn secondary",
    onClick: onCancel,
    autoFocus: danger
  }, "Cancel"), /*#__PURE__*/React.createElement("button", {
    className: "btn " + (danger ? "danger-solid" : "primary"),
    autoFocus: !danger,
    "aria-disabled": blocked || undefined,
    "aria-describedby": blocked ? "mf-why" : undefined,
    onClick: () => {
      if (!blocked) onConfirm();
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: c.confirmIcon || c.icon,
    size: 14
  }), c.confirmLabel))));
}
function Toasts({
  toasts,
  onDismiss
}) {
  return (
    /*#__PURE__*/
    /* Polite live region — toast confirmations (incl. "Copied …") are announced
       to assistive tech, not just flashed visually (review 3.5). */
    React.createElement("div", {
      className: "toasts",
      role: "status",
      "aria-live": "polite"
    }, toasts.map(t => /*#__PURE__*/React.createElement("div", {
      key: t.id,
      className: "toast " + (t.kind || "ok")
    }, /*#__PURE__*/React.createElement("span", {
      className: "i"
    }, /*#__PURE__*/React.createElement(Icon, {
      name: t.icon || "circle-check",
      size: 16
    })), /*#__PURE__*/React.createElement("div", {
      style: {
        flex: 1
      }
    }, /*#__PURE__*/React.createElement("div", {
      className: "t"
    }, t.title), t.msg && /*#__PURE__*/React.createElement("div", {
      className: "m",
      dangerouslySetInnerHTML: {
        __html: t.msg
      }
    }), t.actions && /*#__PURE__*/React.createElement("div", {
      style: {
        display: "flex",
        gap: "var(--space-2)",
        marginTop: "var(--space-2-5)"
      }
    }, t.actions.map((a, i) => /*#__PURE__*/React.createElement("button", {
      key: i,
      className: "btn sm " + (i === 0 ? "secondary" : "ghost"),
      onClick: () => {
        a.onClick && a.onClick();
        onDismiss(t.id);
      }
    }, a.icon && /*#__PURE__*/React.createElement(Icon, {
      name: a.icon,
      size: 13
    }), a.label)))), /*#__PURE__*/React.createElement("button", {
      className: "copybtn",
      onClick: () => onDismiss(t.id),
      style: {
        color: "var(--fg-faint)"
      }
    }, /*#__PURE__*/React.createElement(Icon, {
      name: "x",
      size: 14
    })))))
  );
}

// ---- components/src/Dialogs.jsx ----
/* Runhold Design System — confirmation copy.
   The <ConfirmModal> config for each confirmable action, first written in
   the console's App.jsx. Each builder returns the config without its
   onConfirm; the console spreads it and adds the handler:
     setConfirm({ ...refreshDigestDialog(w), onConfirm: () => … })
   One source for the copy, so the spec cards and the product can't disagree. */

const SCOPE_RUNHOLD = "Runhold-side change — your Compose files, IaC and running workloads are not touched.";

/* What owns a container — drives ownership-aware copy (actions-and-edge-cases.md
   § Ownership-aware): Swarm recreates, Compose may recreate, standalone applies directly. */
function containerOwner(c) {
  return (c.owner || "").indexOf("Swarm") === 0 ? "Swarm" : (c.owner || "").indexOf("Compose") === 0 ? "Compose" : "Standalone";
}
function recreateLine(c) {
  const o = containerOwner(c);
  return o === "Swarm" ? "Swarm will immediately reconcile the service and recreate this task." : o === "Compose" ? "Compose / IaC may recreate this container on the next apply." : "Nothing reconciles a standalone container — the action applies directly.";
}
function refreshDigestDialog(w) {
  return {
    kind: "primary",
    icon: "refresh-cw",
    preflight: true,
    title: `Refresh digest for ${w.id}?`,
    body: `The reference <b>${w.image}</b> resolves to a newer digest. This is a same-reference digest refresh, <b>not</b> a version upgrade.`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: {
      ref: w.image,
      from: fmtDigest(w.running),
      to: fmtDigest(w.remote || w.declared)
    },
    willHappen: `Runhold pulls the new digest and performs a rolling restart of ${w.replicas[1]}/${w.replicas[1]} task(s).`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Refresh digest"
  };
}
function restartWorkloadDialog(w) {
  return {
    kind: "primary",
    icon: "rotate-cw",
    title: `Restart ${w.id}?`,
    body: `This will force a <b>rolling task recreation</b> using the existing service definition. It does not change the declared image, replicas, mounts, labels, or networks.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Restart"
  };
}
function removeWorkloadDialog(w) {
  return {
    kind: "danger",
    icon: "trash-2",
    preflight: true,
    title: `Remove ${w.id}?`,
    usedBy: `${w.nodes.length} node(s) · ${w.replicas[1]} task(s)`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction || "active now",
    willHappen: w.type === "Swarm" ? "The service is removed and its tasks stop. Swarm will not recreate a removed service — but your IaC may recreate it on the next apply." : "The container is removed. Compose/IaC may recreate it on the next apply.",
    body: `Removing <b>${w.id}</b> affects running state. Review what depends on it before continuing.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove",
    confirmIcon: "trash-2"
  };
}
function deleteJobDialog(m) {
  return {
    kind: "danger",
    icon: "trash-2",
    title: `Delete job “${m.name}”?`,
    body: `The schedule is removed and future runs stop — <b>1 job</b> is deleted. This cannot be undone. Past runs and their audit entries are kept.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Delete job",
    confirmIcon: "trash-2"
  };
}
function revokeAgentDialog(a) {
  return {
    kind: "danger",
    icon: "key-round",
    wide: true,
    title: "Revoke this agent's credential?",
    body: `<b>${a.hostname}</b> will no longer be able to connect to this controller.`,
    steps: ["The agent's session ends immediately and its token stops working. Logs, terminals and node-local actions on that host become unavailable.", "What the agent last reported stays listed but stops being updated, so it ages like any other agent that has gone away.", "<b>Nothing on the host is changed.</b> Its containers and services keep running exactly as declared; only the controller's trust in what it reports is withdrawn.", "Enrolling the same hostname again reuses this agent and issues a new token, so its history stays attached.", "The revocation is recorded in the audit log."],
    note: `<b>Node-scoped:</b> this revokes the credential held by <span class="mono">${a.hostname}</span> only. Other nodes' agents are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Revoke credential",
    confirmIcon: "key-round"
  };
}
function endSessionDialog(t) {
  return {
    kind: "danger",
    icon: "log-out",
    wide: true,
    title: "End this terminal session?",
    body: `Runhold stops managing <b>${t.owner}</b>'s session in <span class="mono">${t.container}</span> on <b>${t.node}</b> and asks its node agent to detach.`,
    steps: ["Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.", "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.", `The end is recorded in the audit log against you, and the session's own end is recorded against its owner, <b>${t.owner}</b>.`],
    note: `<b>Session-scoped:</b> this ends session <span class="mono">${t.id}</span> only. Other sessions on <span class="mono">${t.container}</span> are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "End session",
    confirmIcon: "log-out"
  };
}
function removeResourceDialog(r) {
  return {
    kind: "danger",
    icon: "trash-2",
    preflight: true,
    title: `Remove ${r.kind} “${r.name}”?`,
    usedBy: "no active consumers",
    protectedLabels: r.protected ? "runhold.prune.protect=true" : "—",
    lastSeen: "not in use",
    blocked: r.protected ? {
      protect: true,
      reason: "protected by runhold.prune.protect=true",
      remedy: "Remove the label in your IaC, or override it for this removal as an admin."
    } : undefined,
    override: r.protected ? {
      label: `Override the protect label and remove “${r.name}”`,
      detail: "Admin only · recorded in the audit log as prune.protect_override"
    } : undefined,
    willHappen: `The ${r.kind} is deleted. This cannot be undone.`,
    body: `Removing the ${r.kind} <b>${r.name}</b>. Runhold verified it has no active consumers.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove",
    confirmIcon: "trash-2"
  };
}
function restartContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "primary",
    icon: "rotate-cw",
    title: `Restart ${c.name || c.id}?`,
    body: o === "Swarm" ? `Swarm recreates the task to reconcile the service <b>${c.workload}</b>.` : o === "Compose" ? `This restarts the container directly. <b>Compose / IaC may recreate it</b> later, but your declared definition is unchanged.` : `This restarts the container directly. Nothing will reconcile it back — it is standalone.`,
    note: o === "Swarm" ? `<b>Usually not the right action.</b> Restart the service <b>${c.workload}</b> instead — it rolls every task in order.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Restart container"
  };
}
function stopContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "danger",
    icon: "square",
    preflight: true,
    title: `Stop ${c.name || c.id}?`,
    usedBy: `${c.workload} · node ${c.node}`,
    protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
    lastSeen: "running now",
    willHappen: o === "Swarm" ? "The task is stopped, then Swarm recreates it to keep the service at its desired replica count. Prefer a service-level action." : o === "Compose" ? "The container is stopped. Compose / IaC may recreate it on the next apply." : "The standalone container is stopped. It is not removed and can be started again.",
    body: o === "Swarm" ? `Stopping a task of <b>${c.workload}</b> halts this one container.` : `Stopping <b>${c.name || c.id}</b> halts the container.`,
    note: o === "Swarm" ? `<b>Discouraged.</b> Swarm recreates the task immediately to keep <b>${c.workload}</b> at its desired replica count. Scale or stop the service instead.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Stop",
    confirmIcon: "square"
  };
}
function removeContainerDialog(c) {
  const o = containerOwner(c);
  return {
    kind: "danger",
    icon: "trash-2",
    preflight: true,
    title: `Remove ${c.name || c.id}?`,
    usedBy: `${c.workload} · node ${c.node}`,
    protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
    lastSeen: c.state === "running" ? "running now" : c.finished || "stopped",
    willHappen: recreateLine(c),
    body: o === "Swarm" ? `Removing <b>${c.name || c.id}</b> deletes this task's container.` : `Removing <b>${c.name || c.id}</b> deletes the container.`,
    note: o === "Swarm" ? `<b>Rarely useful.</b> Swarm recreates the task immediately. Remove the service from Workload Detail if you mean to stop it permanently.` : undefined,
    noteKind: "warn",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove",
    confirmIcon: "trash-2"
  };
}
function forceRefreshDialog(w) {
  return {
    kind: "danger",
    icon: "refresh-cw",
    preflight: true,
    title: `Force refresh ${w.id} against policy?`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.update === "pinned" ? "policy: pinned tag" : w.update === "monitor" ? "policy: monitor-only" : "policy: do-not-auto-update",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: {
      ref: w.image,
      from: fmtDigest(w.running || w.declared),
      to: fmtDigest(w.remote || w.running || w.declared)
    },
    willHappen: `Runhold pulls the latest digest and rolls ${w.replicas[1]}/${w.replicas[1]} task(s), overriding the policy for this run only.`,
    body: `<b>${w.id}</b> is governed by a policy that normally blocks automatic refresh. Forcing it overrides that policy <b>this one time</b>.`,
    note: "<b>This run only:</b> the standing policy is not changed — the next scheduled check behaves exactly as before.",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Force refresh",
    confirmIcon: "refresh-cw"
  };
}
function stopWorkloadDialog(w) {
  const compose = w.type === "Compose";
  return {
    kind: "danger",
    icon: "square",
    preflight: true,
    title: `Stop ${w.id}?`,
    usedBy: `${w.replicas[1]} container(s) on ${w.nodes.join(", ")}`,
    protectedLabels: compose ? "com.docker.compose.project" : "—",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    willHappen: compose ? "The backing container(s) are stopped. Compose / IaC may recreate them on the next apply." : "The standalone container is stopped. It is not removed and can be started again.",
    body: compose ? `Stopping <b>${w.id}</b> halts its container(s). <b>Compose / IaC may recreate</b> them later, but your declared definition is unchanged.` : `Stopping <b>${w.id}</b> halts the container. Nothing will reconcile it back — it is standalone.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Stop",
    confirmIcon: "square"
  };
}
function runPruneJobDialog(m) {
  return {
    kind: "danger",
    icon: "trash-2",
    preflight: true,
    title: `Run “${m.name}” now?`,
    usedBy: m.scope,
    protectedLabels: "running containers, named volumes, tagged images",
    lastSeen: "scheduled " + m.next,
    willHappen: "Stopped containers, dangling images, and build cache matching the policy are deleted on every reachable node. Deletion is permanent — this cannot be undone.",
    body: `Prune deletes runtime objects per the job policy (<b>until=${m.policy && m.policy.until || "168h"}</b>, <b>volumes=${String(!!(m.policy && m.policy.volumes))}</b>). Run a dry run first to see exactly what would be deleted.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run prune",
    confirmIcon: "trash-2"
  };
}
function runRefreshJobDialog(m) {
  return {
    kind: "primary",
    icon: "play",
    title: `Run “${m.name}” now?`,
    body: `Checks ${m.scope.toLowerCase()} and refreshes any whose declared reference resolves to a new digest — a <b>same-reference refresh</b>, never a version upgrade. Affected tasks are rolled.`,
    note: "Pinned and monitor-only workloads are skipped.",
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run now",
    confirmIcon: "play"
  };
}
function nodePruneDialog(n) {
  return {
    kind: "danger",
    icon: "trash-2",
    preflight: true,
    title: `Run prune on ${n.id}?`,
    usedBy: `node ${n.id}`,
    protectedLabels: "running containers, named volumes",
    lastSeen: "agent " + n.lastSeen,
    willHappen: `Reclaims ${n.disk.reclaimable} — stopped containers, dangling images, build cache. Running resources are never touched.`,
    body: `Prune reclaims <b>${n.disk.reclaimable}</b> on <b>${n.id}</b>.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run prune",
    confirmIcon: "trash-2"
  };
}

/* Runtime panel → Terminal: end your own session on this task. */
function endOwnSessionDialog(task, node) {
  return {
    kind: "danger",
    icon: "log-out",
    wide: true,
    title: "End this terminal session?",
    body: `Runhold stops managing your session in <span class="mono">${task}</span> on <b>${node}</b> and asks its node agent to detach.`,
    steps: ["Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.", "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.", "The end is recorded in the audit log."],
    note: `<b>Session-scoped:</b> this ends your session on <span class="mono">${task}</span> only. Other sessions are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "End session",
    confirmIcon: "log-out"
  };
}

// ---- components/src/Maintenance.jsx ----
/* Runhold Design System — Maintenance.jsx
   First written in the console's Maintenance.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* Maintenance — list view (maintenance.md). Jobs are runtime-only scheduled
   actions: digest refresh (same-reference only), monitor-only scans, and prune.
   The page keeps the three-group structure; each .maint-row opens the job's
   detail page (MaintenanceDetail.jsx). Run now shows INLINE progress
   (Run now → Running… → Done ✓, states.md) — never a modal. Empty groups
   invite creating a job; they never imply Runhold edits IaC. */

/* Run outcome vocabulary — shared by the list, the detail run history, and the
   dry-run result. Icon + label always; never colour alone. "would" is the
   dry-run prediction kind (label set per job type: Would refresh / Would delete). */
const RUN_OUTCOME = {
  ok: {
    icon: "circle-check",
    cls: "ok",
    label: "OK"
  },
  warn: {
    icon: "triangle-alert",
    cls: "warn",
    label: "Partial"
  },
  skip: {
    icon: "minus-circle",
    cls: "muted",
    label: "Skipped"
  },
  fail: {
    icon: "circle-x",
    cls: "danger",
    label: "Failed"
  },
  would: {
    icon: "circle-dashed",
    cls: "info",
    label: "Would change"
  }
};
function RunOutcome({
  outcome,
  label
}) {
  const o = RUN_OUTCOME[outcome] || RUN_OUTCOME.ok;
  return /*#__PURE__*/React.createElement("span", {
    className: "run-outcome " + o.cls
  }, /*#__PURE__*/React.createElement(Icon, {
    name: o.icon,
    size: 13
  }), label || o.label);
}

/* Per-target run results — Target · Node · Result · Detail, monospace.
   Used by the last-run section, expanded history rows, and the dry-run sheet. */
function TargetResults({
  rows,
  more,
  wouldLabel
}) {
  if ((!rows || rows.length === 0) && !more) return /*#__PURE__*/React.createElement("div", {
    className: "spec-empty"
  }, "No per-target results recorded.");
  return /*#__PURE__*/React.createElement("div", {
    className: "tgt-wrap"
  }, /*#__PURE__*/React.createElement("table", {
    className: "tgt-tbl"
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Target"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "Result"), /*#__PURE__*/React.createElement("th", null, "Detail"))), /*#__PURE__*/React.createElement("tbody", null, (rows || []).map((r, i) => /*#__PURE__*/React.createElement("tr", {
    key: i
  }, /*#__PURE__*/React.createElement("td", {
    className: "mono tg"
  }, r.target), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
    className: "nodechip"
  }, r.node)), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement(RunOutcome, {
    outcome: r.result,
    label: r.result === "would" ? wouldLabel || "Would change" : undefined
  })), /*#__PURE__*/React.createElement("td", {
    className: "mono dt"
  }, r.detail))))), more && /*#__PURE__*/React.createElement("div", {
    className: "tgt-more mono"
  }, more));
}

/* ---- Job list (first written in the console's Maintenance.jsx) -------- */

const MAINT_GROUPS = [{
  cat: "digest-refresh",
  title: "Image digest refresh jobs",
  icon: "git-compare",
  empty: "No digest refresh jobs configured. Create one to refresh workloads whose declared reference resolves to a new digest — same reference only, never a version upgrade."
}, {
  cat: "scan",
  title: "Image scan / monitor-only jobs",
  icon: "scan-search",
  empty: "No scan jobs configured. Create one to check registries on a schedule and report what it finds — a scan never changes anything."
}, {
  cat: "prune",
  title: "Prune jobs",
  icon: "trash-2",
  empty: "No prune jobs configured. Create one to reclaim disk from stopped containers, dangling images, and build cache. Running resources are never touched."
}];
const JOB_TYPE_LABEL = {
  "digest-refresh": "Digest refresh",
  scan: "Image scan",
  prune: "Prune"
};
const JOB_TYPE_ICON = {
  "digest-refresh": "git-compare",
  scan: "scan-search",
  prune: "trash-2"
};

/* The targeted nodes a run cannot reach: an offline agent, or an agent whose Docker daemon is
   unreachable (degraded) — drives the per-row marker and the detail signal. A scan checks
   registries from the controller and dispatches to no node, so it has none. The job stays
   runnable while ANY targeted node is reachable; unreachable targets are skipped and reported,
   never silently hidden. */
function offlineTargets(m, data) {
  if (m.category === "scan") return [];
  const nodes = m.nodes || [];
  return data.nodes.filter(n => nodes.includes(n.id) && n.agent !== "online");
}

/* The cadence a cron expression reads as (`0 2 * * *` → "Daily · 02:00 UTC"): a cadence's time
   of day is the schedule's zone's, so it names that zone (maintenance.md). An expression it does
   not recognise reads as itself. */
function cadenceOf(cron, zone) {
  const f = String(cron || "").trim().split(/\s+/);
  if (f.length !== 5) return cron || "";
  const [min, hour, dom, month, dow] = f;
  const num = s => /^\d+$/.test(s);
  const time = hour.padStart(2, "0") + ":" + min.padStart(2, "0");
  const clock = zone ? time + " " + zone : time;
  if (dom === "*" && month === "*" && dow === "*") {
    if (num(min) && num(hour)) return "Daily · " + clock;
    if (min.startsWith("*/") && hour === "*") return "Every " + min.slice(2) + " minutes";
    if (min === "0" && hour.startsWith("*/")) return "Every " + hour.slice(2) + "h";
  }
  if (num(min) && num(hour) && dom === "*" && month === "*" && num(dow)) {
    return "Weekly · " + (["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][Number(dow)] || dow) + " " + clock;
  }
  return cron;
}

/* A run's at-a-glance counts: what it changed and what failed, and what it skipped only when
   nothing else happened ("2 refreshed · 1 failed"); null when there is nothing to count. The
   fixture writes a run's summary as its four counts, "42 checked · 2 refreshed · …". */
function countsLine(run, category) {
  const n = word => {
    const hit = new RegExp("(\\d+) " + word).exec(run && run.summary || "");
    return hit ? Number(hit[1]) : 0;
  };
  const dry = !!(run && run.dryRun);
  const verb = category === "prune" ? dry ? "would prune" : "pruned" : dry ? "would refresh" : "refreshed";
  const changed = n(category === "prune" ? "(?:would prune|pruned)" : "(?:would refresh|refreshed)"),
    failed = n("failed"),
    skipped = n("skipped");
  const parts = [];
  if (changed > 0) parts.push(changed + " " + verb);
  if (failed > 0) parts.push(failed + " failed");
  if (skipped > 0 && parts.length === 0) parts.push(skipped + " skipped");
  return parts.length ? parts.join(" · ") : null;
}
function MaintRow({
  m,
  data,
  runState,
  onOpen,
  onRun,
  onDryRun
}) {
  const last = m.history && m.history[0];
  const o = last && (RUN_OUTCOME[last.outcome] || RUN_OUTCOME.ok);
  const offline = offlineTargets(m, data);
  const allOffline = (m.nodes || []).length > 0 && offline.length === (m.nodes || []).length;
  const counts = last && countsLine(last, m.category);
  /* maintenance.timezone, which the API sends as the job's timezone; the fixture carries none, and
     the server's default is UTC. */
  const zone = m.timezone || "UTC";
  const open = () => onOpen(m.id);
  // Schedule state and last-run outcome stay distinct (review 9.1): the pill is
  // the schedule state; the result line is the run's terminal outcome.
  return /*#__PURE__*/React.createElement("div", {
    className: "maint-row rowlink",
    role: "button",
    tabIndex: 0,
    "aria-label": "Open job " + m.name,
    onClick: open,
    onKeyDown: e => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        open();
      }
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "mic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: JOB_TYPE_ICON[m.category] || "calendar-clock",
    size: 17
  })), /*#__PURE__*/React.createElement("div", {
    className: "m-id"
  }, /*#__PURE__*/React.createElement("div", {
    className: "nm"
  }, m.name), /*#__PURE__*/React.createElement("div", {
    className: "sc"
  }, m.cron ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, m.cron, " \xB7 "), cadenceOf(m.cron, zone)) : m.schedule)), m.enabled ? /*#__PURE__*/React.createElement(Pill, {
    variant: "ok"
  }, "Enabled") : /*#__PURE__*/React.createElement(Pill, {
    variant: "neutral"
  }, "Disabled"), offline.length > 0 && /*#__PURE__*/React.createElement("span", {
    className: "m-off",
    title: "Unreachable: " + offline.map(n => n.id).join(", ") + " — " + (allOffline ? "the job cannot run" : "unreachable targets are skipped and reported")
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "wifi-off",
    size: 12
  }), offline.length, " ", offline.length === 1 ? "target" : "targets", " offline"), /*#__PURE__*/React.createElement("div", {
    className: "res",
    style: {
      flex: 1
    },
    title: last ? (RUN_OUTCOME[last.outcome] ? RUN_OUTCOME[last.outcome].label : last.outcome) + " · last run " + localStampOf(last.at) + (counts ? " · " + counts : "") : undefined
  }, last ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(RunOutcome, {
    outcome: last.outcome
  }), /*#__PURE__*/React.createElement("span", {
    className: "res-dt"
  }, /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, " last run ", /*#__PURE__*/React.createElement(LocalStamp, {
    at: last.at
  })), counts && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, " \xB7 "), counts))) : /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, "No runs yet \u2014 first run ", m.next, ".")), /*#__PURE__*/React.createElement("div", {
    className: "next"
  }, m.enabled ? /*#__PURE__*/React.createElement(React.Fragment, null, "next ", /*#__PURE__*/React.createElement(RelTime, {
    rel: m.next,
    abs: m.nextAt,
    dateTime: m.nextAt ? m.nextAt.replace(" UTC", "Z").replace(" ", "T") : undefined
  })) : "paused"), /*#__PURE__*/React.createElement("div", {
    className: "qa",
    role: "toolbar",
    "aria-label": "Actions for " + m.name,
    onClick: e => e.stopPropagation()
  }, /*#__PURE__*/React.createElement(ProgressBtn, {
    icon: "play",
    label: "Run now",
    runningLabel: "Running\u2026",
    doneLabel: "Done",
    sm: true,
    state: runState,
    onClick: () => onRun(m),
    disabled: allOffline,
    reason: "All targeted agents are offline \u2014 nothing to run against"
  }), m.dryRun ? /*#__PURE__*/React.createElement("button", {
    className: "btn secondary sm",
    onClick: () => onDryRun(m)
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "flask-conical",
    size: 13
  }), "Dry run") : /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "btn secondary sm",
    icon: "flask-conical",
    iconSize: 13,
    label: "Dry run",
    reason: "Monitor-only \u2014 every scan run is already non-mutating"
  })), /*#__PURE__*/React.createElement("span", {
    className: "m-chev",
    "aria-hidden": "true"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-right",
    size: 15
  })));
}

/* One job-category group on the Maintenance page: header with count, then a
   MaintRow per job — or an empty state that invites creating one. */
function MaintGroup({
  group: g,
  jobs,
  data,
  runStates = {},
  onOpenJob,
  onRunJob,
  onDryRun,
  onNewJob
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "card",
    style: {
      overflow: "hidden",
      marginBottom: "var(--space-4)"
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "card-h"
  }, /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: g.icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "t"
  }, g.title), jobs.length > 0 && /*#__PURE__*/React.createElement("span", {
    className: "faint mono",
    style: {
      fontSize: "var(--text-caption)"
    }
  }, jobs.length)), jobs.length === 0 ?
  /*#__PURE__*/
  /* Empty group — invites creating a job; Runhold never edits IaC. */
  React.createElement("div", {
    className: "maint-empty"
  }, /*#__PURE__*/React.createElement("span", {
    className: "me-ic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: g.icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "me-msg"
  }, g.empty), /*#__PURE__*/React.createElement("button", {
    className: "btn secondary sm",
    onClick: () => onNewJob(g.cat)
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "plus",
    size: 13
  }), "New ", JOB_TYPE_LABEL[g.cat].toLowerCase(), " job")) : jobs.map(m => /*#__PURE__*/React.createElement(MaintRow, {
    key: m.id,
    m: m,
    data: data,
    runState: runStates[m.id] || "idle",
    onOpen: onOpenJob,
    onRun: onRunJob,
    onDryRun: onDryRun
  })));
}
// ---- components/src/MaintenanceOverlays.jsx ----
/* Runhold Design System — first written in the console's MaintenanceOverlays.jsx;
   the console consumes it from the bundle. */
/* Maintenance overlays — the dry-run result sheet and the job creation /
   edit-schedule flow.

   Dry run is the maintenance preflight: it names the blast radius precisely
   BEFORE anything runs (per-target, monospace), states what policy skips and
   what is unreachable, and always closes with the IaC reassurance. "Run now"
   from the sheet routes through the same confirmation as the action-bar button
   — a dry run itself never mutates anything.

   The job editor is runtime-only framing throughout: a digest refresh job is a
   same-reference refresh, never a version upgrade; nothing here reads as
   deployment authoring. */
const {
  useState: _useStateMo,
  useEffect: _useEffectMo
} = React;
function DryRunSheet({
  job,
  data,
  onClose,
  onRunNow
}) {
  // Brief simulated check so the sheet reads as "computed against live state",
  // then the result. Esc closes (panels-and-overlays.md).
  const [phase, setPhase] = _useStateMo("running");
  _useEffectMo(() => {
    const t = setTimeout(() => setPhase("done"), 900);
    const h = e => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", h);
    return () => {
      clearTimeout(t);
      window.removeEventListener("keydown", h);
    };
  }, []);
  const dr = job.dryRun;
  if (!dr) return null;
  const offline = offlineTargets(job, data);
  return /*#__PURE__*/React.createElement("div", {
    className: "modal-wrap"
  }, /*#__PURE__*/React.createElement("div", {
    className: "scrim",
    onClick: onClose
  }), /*#__PURE__*/React.createElement("div", {
    className: "modal dryrun",
    role: "dialog",
    "aria-modal": "true",
    "aria-label": "Dry run — " + job.name
  }, /*#__PURE__*/React.createElement("div", {
    className: "dr-head"
  }, /*#__PURE__*/React.createElement("span", {
    className: "dr-ic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "flask-conical",
    size: 18
  })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "mt"
  }, "Dry run \u2014 ", job.name), /*#__PURE__*/React.createElement("div", {
    className: "dr-sub"
  }, "Preview only \xB7 nothing has run \xB7 nothing will change until you confirm")), /*#__PURE__*/React.createElement("button", {
    className: "icon-btn",
    onClick: onClose,
    "aria-label": "Close",
    style: {
      marginLeft: "auto"
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 16
  }))), phase === "running" ? /*#__PURE__*/React.createElement("div", {
    className: "dr-running",
    role: "status"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dr-bar",
    "aria-hidden": "true"
  }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
    className: "subtle"
  }, "Computing against live runtime state \xB7 ", (job.nodes || []).length, " nodes", offline.length > 0 ? /*#__PURE__*/React.createElement("span", null, " \xB7 ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, offline.map(n => n.id).join(", ")), " unreachable") : null, "\u2026")) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
    className: "dr-blast",
    role: "status"
  }, /*#__PURE__*/React.createElement("span", {
    className: "dr-blast-ic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "crosshair",
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "dr-blast-t"
  }, dr.summary)), job.policy && /*#__PURE__*/React.createElement("div", {
    className: "dr-policy"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "funnel",
    size: 13
  }), "Policy: only objects unused \u2265 ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, job.policy.until), " \xB7 named volumes ", job.policy.volumes ? "included" : "excluded", " \xB7 ", job.policy.allImages ? "all unused images" : "dangling images only"), /*#__PURE__*/React.createElement("div", {
    className: "dr-body"
  }, /*#__PURE__*/React.createElement(TargetResults, {
    rows: dr.rows,
    more: dr.more,
    wouldLabel: dr.wouldLabel
  }), dr.notes && /*#__PURE__*/React.createElement("ul", {
    className: "dr-notes"
  }, dr.notes.map((n, i) => /*#__PURE__*/React.createElement("li", {
    key: i
  }, /*#__PURE__*/React.createElement(Icon, {
    name: /IaC/.test(n) ? "shield-check" : "info",
    size: 13
  }), n)))), /*#__PURE__*/React.createElement("div", {
    className: "mf"
  }, /*#__PURE__*/React.createElement("span", {
    className: "scope",
    style: {
      margin: 0,
      flex: 1
    }
  }, /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "shield-check",
    size: 14
  })), "Runtime only \u2014 your declared IaC is the source of truth and is not edited."), /*#__PURE__*/React.createElement("button", {
    className: "btn secondary",
    onClick: onClose
  }, "Close"), /*#__PURE__*/React.createElement("button", {
    className: "btn " + (job.category === "prune" ? "danger-solid" : "primary"),
    onClick: onRunNow
  }, /*#__PURE__*/React.createElement(Icon, {
    name: job.category === "prune" ? "trash-2" : "play",
    size: 14
  }), "Run now\u2026")))));
}

/* ---- Job creation / edit-schedule ---------------------------------------- */

const JOB_TYPE_CARDS = [{
  cat: "digest-refresh",
  icon: "git-compare",
  title: "Image digest refresh",
  body: "Re-resolves each declared reference and refreshes workloads whose tag points at a new digest. Same reference only — never a version upgrade."
}, {
  cat: "scan",
  icon: "scan-search",
  title: "Image scan",
  body: "Checks registries on a schedule and reports new digests and releases. Monitor-only — a scan never changes anything."
}, {
  cat: "prune",
  icon: "trash-2",
  title: "Prune",
  body: "Removes stopped containers, dangling images, and build cache on a schedule. Running resources are never touched."
}];
const JE_DEFAULT_NAME = {
  "digest-refresh": "Nightly digest refresh",
  scan: "Daily image scan",
  prune: "Weekly prune"
};

/* Cron form of the editor's cadence — always shown next to the human form
   (§7.5: cron literacy varies across operators). */
const JE_DOW = {
  Mon: 1,
  Tue: 2,
  Wed: 3,
  Thu: 4,
  Fri: 5,
  Sat: 6,
  Sun: 0
};
function cronOf(cadence, day, time) {
  const parts = (time || "02:00").split(":");
  return String(+parts[1]) + " " + String(+parts[0]) + " * * " + (cadence === "weekly" ? JE_DOW[day] : "*");
}

/* mode: "new" (two steps — pick type, then configure) or "edit" (schedule only). */
function JobEditor({
  mode,
  category: presetCat,
  job,
  onClose,
  onCreate,
  onSave
}) {
  const editing = mode === "edit";
  const [cat, setCat] = _useStateMo(presetCat || (editing ? job.category : null));
  const [name, setName] = _useStateMo(editing ? job.name : "");
  const [cadence, setCadence] = _useStateMo(editing && /Weekly/.test(job.schedule) ? "weekly" : "daily");
  const [day, setDay] = _useStateMo("Sun");
  const [time, setTime] = _useStateMo(editing ? (job.schedule.match(/(\d{2}:\d{2})/) || [])[1] || "02:00" : "02:00");
  const [scopeAll, setScopeAll] = _useStateMo(true);
  const [pruneVolumes, setPruneVolumes] = _useStateMo(false);
  const [until, setUntil] = _useStateMo("168");
  _useEffectMo(() => {
    const h = e => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);
  const scheduleStr = (cadence === "weekly" ? "Weekly · " + day + " " : "Daily · ") + time + " UTC";
  const cronStr = cronOf(cadence, day, time);
  /* Input validation contract (review 4.3): invalid border + danger ring on
     the field, a .fmsg caption linked via aria-describedby — never colour alone. */
  const untilNum = parseInt(until, 10);
  const untilBad = cat === "prune" && (until === "" || isNaN(untilNum) || untilNum < 24);
  const create = () => onCreate({
    category: cat,
    name: name.trim() || JE_DEFAULT_NAME[cat],
    schedule: scheduleStr,
    cron: cronStr,
    scope: cat === "prune" ? scopeAll ? "All nodes" : "Selected nodes" : scopeAll ? "All workloads" : "Selected workloads",
    policy: cat === "prune" ? {
      until: until + "h",
      volumes: pruneVolumes,
      allImages: false
    } : undefined
  });
  return /*#__PURE__*/React.createElement("div", {
    className: "modal-wrap"
  }, /*#__PURE__*/React.createElement("div", {
    className: "scrim",
    onClick: onClose
  }), /*#__PURE__*/React.createElement("div", {
    className: "modal jobedit",
    role: "dialog",
    "aria-modal": "true",
    "aria-label": editing ? "Edit schedule" : "New maintenance job"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dr-head"
  }, /*#__PURE__*/React.createElement("span", {
    className: "dr-ic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: editing ? "calendar-cog" : "plus",
    size: 18
  })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
    className: "mt"
  }, editing ? "Edit schedule — " + job.name : "New maintenance job"), /*#__PURE__*/React.createElement("div", {
    className: "dr-sub"
  }, editing ? "Changes apply from the next scheduled run" : "Schedules a runtime action — Runhold never edits your IaC")), /*#__PURE__*/React.createElement("button", {
    className: "icon-btn",
    onClick: onClose,
    "aria-label": "Close",
    style: {
      marginLeft: "auto"
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 16
  }))), /*#__PURE__*/React.createElement("div", {
    className: "je-body"
  }, !editing && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
    className: "je-label"
  }, "Job type"), /*#__PURE__*/React.createElement("div", {
    className: "je-types",
    role: "radiogroup",
    "aria-label": "Job type"
  }, JOB_TYPE_CARDS.map(t => /*#__PURE__*/React.createElement("button", {
    key: t.cat,
    className: "je-type" + (cat === t.cat ? " on" : ""),
    role: "radio",
    "aria-checked": cat === t.cat,
    onClick: () => setCat(t.cat)
  }, /*#__PURE__*/React.createElement("span", {
    className: "jt-ic"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: t.icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "jt-t"
  }, t.title), /*#__PURE__*/React.createElement("span", {
    className: "jt-b"
  }, t.body))))), (cat || editing) && /*#__PURE__*/React.createElement(React.Fragment, null, !editing && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
    className: "je-label"
  }, "Name"), /*#__PURE__*/React.createElement("input", {
    className: "je-input",
    value: name,
    placeholder: JE_DEFAULT_NAME[cat],
    onChange: e => setName(e.target.value),
    "aria-label": "Job name"
  }), /*#__PURE__*/React.createElement("div", {
    className: "je-label"
  }, "Scope"), /*#__PURE__*/React.createElement("div", {
    className: "seg",
    role: "group",
    "aria-label": "Scope"
  }, /*#__PURE__*/React.createElement("button", {
    className: "seg-btn" + (scopeAll ? " on" : ""),
    "aria-pressed": scopeAll,
    onClick: () => setScopeAll(true)
  }, cat === "prune" ? "All nodes" : "All workloads"), /*#__PURE__*/React.createElement("button", {
    className: "seg-btn" + (!scopeAll ? " on" : ""),
    "aria-pressed": !scopeAll,
    onClick: () => setScopeAll(false)
  }, cat === "prune" ? "Select nodes" : "Select workloads"))), /*#__PURE__*/React.createElement("div", {
    className: "je-label"
  }, "Schedule"), /*#__PURE__*/React.createElement("div", {
    className: "je-row"
  }, /*#__PURE__*/React.createElement("select", {
    className: "je-input",
    value: cadence,
    onChange: e => setCadence(e.target.value),
    "aria-label": "Cadence"
  }, /*#__PURE__*/React.createElement("option", {
    value: "daily"
  }, "Daily"), /*#__PURE__*/React.createElement("option", {
    value: "weekly"
  }, "Weekly")), cadence === "weekly" && /*#__PURE__*/React.createElement("select", {
    className: "je-input",
    value: day,
    onChange: e => setDay(e.target.value),
    "aria-label": "Day of week"
  }, ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map(d => /*#__PURE__*/React.createElement("option", {
    key: d,
    value: d
  }, d))), /*#__PURE__*/React.createElement("input", {
    className: "je-input",
    type: "time",
    value: time,
    onChange: e => setTime(e.target.value),
    "aria-label": "Time (UTC)"
  }), /*#__PURE__*/React.createElement("span", {
    className: "subtle",
    style: {
      fontSize: "var(--text-caption)"
    }
  }, "UTC")), /*#__PURE__*/React.createElement("div", {
    className: "je-hint"
  }, /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, cronStr), /*#__PURE__*/React.createElement("span", {
    className: "subtle"
  }, " \u2014 ", scheduleStr)), !editing && cat === "prune" && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
    className: "je-label"
  }, "Prune policy"), /*#__PURE__*/React.createElement("div", {
    className: "je-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "subtle",
    style: {
      fontSize: "var(--text-sm)"
    }
  }, "Only objects unused for"), /*#__PURE__*/React.createElement("input", {
    className: "je-input je-num" + (untilBad ? " invalid" : ""),
    type: "number",
    min: "24",
    step: "24",
    value: until,
    onChange: e => setUntil(e.target.value),
    "aria-label": "Age filter in hours",
    "aria-invalid": untilBad || undefined,
    "aria-describedby": untilBad ? "je-until-msg" : undefined
  }), /*#__PURE__*/React.createElement("span", {
    className: "subtle",
    style: {
      fontSize: "var(--text-sm)"
    }
  }, "hours")), untilBad && /*#__PURE__*/React.createElement("div", {
    className: "fmsg",
    id: "je-until-msg",
    role: "alert"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "circle-alert",
    size: 12
  }), "Minimum age filter is 24 hours \u2014 shorter windows risk pruning objects that are only briefly unused."), /*#__PURE__*/React.createElement("label", {
    className: "je-check"
  }, /*#__PURE__*/React.createElement("input", {
    type: "checkbox",
    checked: pruneVolumes,
    onChange: e => setPruneVolumes(e.target.checked)
  }), /*#__PURE__*/React.createElement("span", null, "Also prune unused named volumes ", /*#__PURE__*/React.createElement("span", {
    className: "je-warn"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "triangle-alert",
    size: 12
  }), "deletes data permanently \u2014 off by default")))), !editing && cat === "digest-refresh" && /*#__PURE__*/React.createElement("div", {
    className: "je-note"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "info",
    size: 13
  }), "Update policies always apply: pinned and monitor-only workloads are skipped, and majors are never adopted \u2014 they stay informational."), !editing && cat === "scan" && /*#__PURE__*/React.createElement("div", {
    className: "je-note"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "info",
    size: 13
  }), "Scans read registries and report. They take no action of any kind."))), /*#__PURE__*/React.createElement("div", {
    className: "mf"
  }, /*#__PURE__*/React.createElement("span", {
    className: "scope",
    style: {
      margin: 0,
      flex: 1
    }
  }, /*#__PURE__*/React.createElement("span", {
    className: "ico"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "shield-check",
    size: 14
  })), "Runtime only \u2014 this never edits Compose files, service definitions, or image tags."), /*#__PURE__*/React.createElement("button", {
    className: "btn secondary",
    onClick: onClose
  }, "Cancel"), editing ? /*#__PURE__*/React.createElement("button", {
    className: "btn primary",
    onClick: () => onSave({
      schedule: scheduleStr,
      cron: cronStr
    })
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "check",
    size: 14
  }), "Save schedule") : /*#__PURE__*/React.createElement("button", {
    className: "btn primary",
    disabled: !cat || untilBad,
    onClick: create
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "plus",
    size: 14
  }), "Create job"))));
}

// ---- components/src/DatePicker.jsx ----
/* Runhold Design System — DatePicker.jsx
   First written in the console's DatePicker.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* ============================================================================
   <Calendar> + <DatePicker> — Runhold design-system date components
   Calendar is the reusable month grid (keyboard-navigable, ARIA grid roles).
   DatePicker wraps it with a parsing text input + popover/inline presentation,
   validation states, min/max + disabledDate constraints, and clearing.
   Controlled (value) or uncontrolled (defaultValue). Exports to window.
   ============================================================================ */
const {
  useState: _dpState,
  useEffect: _dpEffect,
  useRef: _dpRef,
  useMemo: _dpMemo,
  useCallback: _dpCb
} = React;
const _P = () => window.DLPick;

/* ---- Calendar — the month grid ------------------------------------------ */
function Calendar({
  month,
  onMonthChange,
  selected,
  onSelect,
  min,
  max,
  disabledDate,
  firstDayOfWeek = 0,
  showWeekNumbers = false,
  locale,
  today = new Date(),
  autoFocus = false,
  rangePreview = null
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
  const isDisabled = _dpCb(d => {
    const sd = P.startOfDay(d);
    if (minD && sd < minD) return true;
    if (maxD && sd > maxD) return true;
    if (disabledDate && disabledDate(d)) return true;
    return false;
  }, [minD && minD.getTime(), maxD && maxD.getTime(), disabledDate]);
  const weeks = P.monthGrid(month, firstDayOfWeek);
  const dow = Array.from({
    length: 7
  }, (_, i) => L.daysNarrow[(i + firstDayOfWeek) % 7]);
  const dowFull = Array.from({
    length: 7
  }, (_, i) => L.days[(i + firstDayOfWeek) % 7]);
  const moveFocus = next => {
    if (next.getMonth() !== month.getMonth() || next.getFullYear() !== month.getFullYear()) {
      onMonthChange(new Date(next.getFullYear(), next.getMonth(), 1));
    }
    setFocusDate(next);
    requestAnimationFrame(() => {
      const el = gridRef.current && gridRef.current.querySelector('[data-focus="1"]');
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
        next = P.addDays(d, 6 - (d.getDay() - firstDayOfWeek + 7) % 7);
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
  const years = Array.from({
    length: 12
  }, (_, i) => baseYear - 5 + i);
  return /*#__PURE__*/React.createElement("div", {
    className: "dl-cal",
    role: "group",
    "aria-label": "Calendar"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-cal-head"
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-cal-nav",
    "aria-label": "Previous month",
    onClick: () => onMonthChange(P.addMonths(month, -1))
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-left",
    size: 16
  })), /*#__PURE__*/React.createElement("div", {
    className: "dl-cal-title"
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-cal-mtitle",
    "aria-label": "Choose month",
    onClick: () => setPicking(picking === "month" ? null : "month")
  }, L.months[month.getMonth()]), /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-cal-mtitle",
    "aria-label": "Choose year",
    onClick: () => setPicking(picking === "year" ? null : "year")
  }, month.getFullYear())), /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-cal-nav",
    "aria-label": "Next month",
    onClick: () => onMonthChange(P.addMonths(month, 1))
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-right",
    size: 16
  }))), picking === "month" ? /*#__PURE__*/React.createElement("div", {
    className: "dl-cal-quick",
    role: "listbox",
    "aria-label": "Month"
  }, L.monthsShort.map((m, i) => /*#__PURE__*/React.createElement("button", {
    type: "button",
    key: m,
    role: "option",
    "aria-selected": i === month.getMonth(),
    className: "dl-quick-cell" + (i === month.getMonth() ? " sel" : ""),
    onClick: () => {
      onMonthChange(new Date(month.getFullYear(), i, 1));
      setPicking(null);
    }
  }, m))) : picking === "year" ? /*#__PURE__*/React.createElement("div", {
    className: "dl-cal-quick",
    role: "listbox",
    "aria-label": "Year"
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-quick-cell nav",
    "aria-label": "Earlier years",
    onClick: () => onMonthChange(P.addMonths(month, -12 * 12))
  }, "\xAB"), years.map(y => /*#__PURE__*/React.createElement("button", {
    type: "button",
    key: y,
    role: "option",
    "aria-selected": y === month.getFullYear(),
    className: "dl-quick-cell" + (y === month.getFullYear() ? " sel" : ""),
    onClick: () => {
      onMonthChange(new Date(y, month.getMonth(), 1));
      setPicking(null);
    }
  }, y)), /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-quick-cell nav",
    "aria-label": "Later years",
    onClick: () => onMonthChange(P.addMonths(month, 12 * 12))
  }, "\xBB")) : /*#__PURE__*/React.createElement("table", {
    className: "dl-cal-grid",
    role: "grid",
    ref: gridRef
  }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", {
    role: "row"
  }, showWeekNumbers && /*#__PURE__*/React.createElement("th", {
    className: "dl-wk",
    "aria-label": "Week number"
  }, "Wk"), dow.map((d, i) => /*#__PURE__*/React.createElement("th", {
    key: i,
    scope: "col",
    abbr: dowFull[i]
  }, d)))), /*#__PURE__*/React.createElement("tbody", null, weeks.map((row, wi) => /*#__PURE__*/React.createElement("tr", {
    role: "row",
    key: wi
  }, showWeekNumbers && /*#__PURE__*/React.createElement("td", {
    className: "dl-wk",
    role: "rowheader"
  }, P.isoWeek(row[0])), row.map(d => {
    const out = d.getMonth() !== month.getMonth();
    const dis = isDisabled(d);
    const sel = P.isSameDay(d, selected);
    const isToday = P.isSameDay(d, today);
    const isFocus = P.isSameDay(d, focusDate);
    let inRange = false,
      isEnd = false;
    if (rangePreview && rangePreview.from && rangePreview.to) {
      const sd = P.startOfDay(d).getTime();
      inRange = sd >= P.startOfDay(rangePreview.from).getTime() && sd <= P.startOfDay(rangePreview.to).getTime();
      isEnd = P.isSameDay(d, rangePreview.from) || P.isSameDay(d, rangePreview.to);
    }
    return /*#__PURE__*/React.createElement("td", {
      role: "gridcell",
      key: d.getTime(),
      "aria-selected": sel,
      className: "dl-day-cell" + (inRange ? " in-range" : "") + (isEnd ? " range-end" : "")
    }, /*#__PURE__*/React.createElement("button", {
      type: "button",
      className: "dl-day" + (sel ? " sel" : "") + (out ? " out" : "") + (isToday ? " today" : ""),
      "data-focus": isFocus ? "1" : undefined,
      tabIndex: isFocus ? 0 : -1,
      disabled: dis,
      "aria-disabled": dis,
      "aria-label": P.formatDate(d, "dddd, MMMM D, YYYY", locale) + (isToday ? " (today)" : ""),
      "aria-current": isToday ? "date" : undefined,
      onKeyDown: e => onKey(e, d),
      onClick: () => !dis && onSelect(d)
    }, /*#__PURE__*/React.createElement("span", null, d.getDate())));
  }))))), /*#__PURE__*/React.createElement("div", {
    className: "dl-cal-foot"
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-cal-today",
    disabled: isDisabled(today),
    onClick: () => {
      onMonthChange(new Date(today.getFullYear(), today.getMonth(), 1));
      if (!isDisabled(today)) onSelect(today);
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "calendar-check",
    size: 13
  }), "Today")));
}

/* ---- DatePicker --------------------------------------------------------- */
function DatePicker({
  value,
  defaultValue,
  onChange,
  displayFormat = "MMM D, YYYY",
  valueFormat = "YYYY-MM-DD",
  min,
  max,
  disabledDate,
  firstDayOfWeek = 0,
  showWeekNumbers = false,
  locale,
  clearable = true,
  placeholder = "Select date…",
  state,
  readOnly = false,
  disabled = false,
  presentation = "popover",
  label,
  hint,
  calendarIcon = true,
  id,
  name,
  autoFocus,
  onOpenChange,
  align = "start"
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
  const effState = disabled ? "disabled" : parseErr ? "error" : state;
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
    const onDoc = e => {
      if (rootRef.current && !rootRef.current.contains(e.target)) setOpen(false);
    };
    const onEsc = e => {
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
  const commit = d => {
    const clamped = d ? P.clampDate(d, P.toDate(min), P.toDate(max)) : null;
    if (!controlled) setInnerVal(clamped);
    setParseErr(false);
    onChange && onChange(clamped, clamped ? P.formatDate(clamped, valueFormat, locale) : "");
  };
  const onPick = d => {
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
  const clear = e => {
    e.stopPropagation();
    commit(null);
    setText("");
    setTyping(false);
    inputRef.current && inputRef.current.focus();
  };
  const inputEl = /*#__PURE__*/React.createElement("div", {
    className: "dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : ""),
    onClick: () => {
      if (!disabled && !isReadOnly && presentation !== "inline") {
        setOpen(true);
        inputRef.current && inputRef.current.focus();
      }
    }
  }, calendarIcon && /*#__PURE__*/React.createElement(Icon, {
    name: "calendar",
    size: 15
  }), /*#__PURE__*/React.createElement("input", {
    ref: inputRef,
    id: id,
    name: name,
    type: "text",
    inputMode: "numeric",
    value: text,
    placeholder: placeholder,
    disabled: disabled,
    readOnly: isReadOnly,
    autoComplete: "off",
    role: "combobox",
    "aria-expanded": open,
    "aria-haspopup": "dialog",
    "aria-label": label || "Date",
    "aria-invalid": effState === "error",
    onFocus: e => {
      if (presentation !== "inline" && !isReadOnly) setOpen(true);
    },
    onChange: e => {
      setTyping(true);
      setText(e.target.value);
      setParseErr(false);
    },
    onBlur: onBlur,
    onKeyDown: e => {
      if (e.key === "Enter") {
        e.preventDefault();
        onBlur();
      }
      if (e.key === "ArrowDown" && !open) setOpen(true);
    }
  }), clearable && selected && !disabled && !isReadOnly && /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-pick-clear",
    "aria-label": "Clear date",
    onMouseDown: e => e.preventDefault(),
    onClick: clear
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 13
  })), effState === "error" && /*#__PURE__*/React.createElement(Icon, {
    name: "alert-circle",
    size: 15,
    className: "dl-state-ic err"
  }), effState === "warning" && /*#__PURE__*/React.createElement(Icon, {
    name: "alert-triangle",
    size: 15,
    className: "dl-state-ic warn"
  }), effState === "success" && /*#__PURE__*/React.createElement(Icon, {
    name: "check-circle",
    size: 15,
    className: "dl-state-ic ok"
  }));
  const cal = /*#__PURE__*/React.createElement(Calendar, {
    month: view,
    onMonthChange: setView,
    selected: selected,
    onSelect: onPick,
    min: min,
    max: max,
    disabledDate: disabledDate,
    firstDayOfWeek: firstDayOfWeek,
    showWeekNumbers: showWeekNumbers,
    locale: locale
  });
  return /*#__PURE__*/React.createElement("div", {
    className: "dl-field dl-datepicker" + (disabled ? " is-disabled" : ""),
    ref: rootRef
  }, label && /*#__PURE__*/React.createElement("label", {
    className: "dl-field-label",
    htmlFor: id
  }, label), presentation === "inline" ? /*#__PURE__*/React.createElement("div", {
    className: "dl-pop dl-pop-inline",
    role: "dialog",
    "aria-label": "Calendar"
  }, cal) : /*#__PURE__*/React.createElement("div", {
    className: "dl-pick-anchor"
  }, inputEl, open && /*#__PURE__*/React.createElement("div", {
    className: "dl-pop dl-pop-" + align,
    role: "dialog",
    "aria-label": "Choose date"
  }, cal)), hint && !parseErr && /*#__PURE__*/React.createElement("div", {
    className: "dl-field-hint"
  }, hint), parseErr && /*#__PURE__*/React.createElement("div", {
    className: "dl-field-hint err"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "alert-circle",
    size: 12
  }), "Unrecognised date \u2014 try \u201C", P.formatDate(new Date(), displayFormat, locale), "\u201D."));
}

// ---- components/src/TimePicker.jsx ----
/* Runhold Design System — TimePicker.jsx
   First written in the console's TimePicker.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* ============================================================================
   <TimePicker> — Runhold design-system time component
   Parsing text input + column picker (hour / minute / optional second / AM·PM).
   24h or 12h, configurable granularity (minuteStep, showSeconds), min/max +
   disabledTime constraints, quick presets, clearing, validation states.
   Value is { h, m, s } (24h internal) — controlled or uncontrolled.
   ============================================================================ */
const {
  useState: _tpState,
  useEffect: _tpEffect,
  useRef: _tpRef,
  useMemo: _tpMemo
} = React;
function _normTime(v) {
  if (v == null || v === "") return null;
  if (typeof v === "object" && "h" in v) return {
    h: v.h,
    m: v.m || 0,
    s: v.s || 0
  };
  if (v instanceof Date) return {
    h: v.getHours(),
    m: v.getMinutes(),
    s: v.getSeconds()
  };
  // string "HH:mm[:ss]"
  const p = window.DLPick.parseTime(String(v), "24h");
  return p;
}
function TimePicker({
  value,
  defaultValue,
  onChange,
  format = "24h",
  minuteStep = 1,
  secondStep = 1,
  showSeconds = false,
  min,
  max,
  disabledTime,
  separator = ":",
  padHours = true,
  clearable = true,
  placeholder,
  state,
  readOnly = false,
  disabled = false,
  label,
  hint,
  timezone,
  presets = ["now", "sod", "eod"],
  id,
  name,
  align = "start",
  onOpenChange
}) {
  const P = window.DLPick;
  const controlled = value !== undefined;
  const [innerVal, setInnerVal] = _tpState(() => _normTime(defaultValue));
  const sel = controlled ? _normTime(value) : innerVal;
  const [open, setOpen] = _tpState(false);
  const [text, setText] = _tpState(sel ? P.formatTime(sel, {
    format,
    showSeconds,
    separator,
    pad: padHours
  }) : "");
  const [typing, setTyping] = _tpState(false);
  const [parseErr, setParseErr] = _tpState(false);
  const rootRef = _tpRef(null);
  const inputRef = _tpRef(null);
  const colRefs = {
    h: _tpRef(null),
    m: _tpRef(null),
    s: _tpRef(null)
  };
  const effState = disabled ? "disabled" : parseErr ? "error" : state;
  const isReadOnly = readOnly || effState === "readonly";
  const ph = placeholder || (format === "12h" ? showSeconds ? "hh:mm:ss AM" : "hh:mm AM" : showSeconds ? "HH:mm:ss" : "HH:mm");
  const minT = _normTime(min),
    maxT = _normTime(max);
  const outOfBounds = t => {
    const v = P.minutesOfDay(t);
    if (minT && v < P.minutesOfDay(minT)) return true;
    if (maxT && v > P.minutesOfDay(maxT)) return true;
    if (disabledTime && disabledTime(t)) return true;
    return false;
  };
  _tpEffect(() => {
    if (!typing) setText(sel ? P.formatTime(sel, {
      format,
      showSeconds,
      separator,
      pad: padHours
    }) : "");
  }, [sel && sel.h * 3600 + sel.m * 60 + sel.s, format, showSeconds]);
  _tpEffect(() => {
    onOpenChange && onOpenChange(open);
  }, [open]);
  _tpEffect(() => {
    if (!open) return;
    const onDoc = e => {
      if (rootRef.current && !rootRef.current.contains(e.target)) setOpen(false);
    };
    const onEsc = e => {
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
      Object.values(colRefs).forEach(r => {
        const col = r.current;
        const el = col && col.querySelector('[aria-selected="true"]');
        if (el) col.scrollTop = el.offsetTop - col.clientHeight / 2 + el.offsetHeight / 2;
      });
    }, 50);
    return () => {
      document.removeEventListener("mousedown", onDoc);
      document.removeEventListener("keydown", onEsc, true);
      clearTimeout(_sc);
    };
  }, [open]);
  const commit = t => {
    if (!controlled) setInnerVal(t);
    setParseErr(false);
    onChange && onChange(t, t ? P.formatTime(t, {
      format: "24h",
      showSeconds: true
    }) : "");
  };
  const setPart = (part, val) => {
    const base = sel || {
      h: 0,
      m: 0,
      s: 0
    };
    const next = {
      ...base,
      [part]: val
    };
    commit(next);
    setTyping(false);
    setText(P.formatTime(next, {
      format,
      showSeconds,
      separator,
      pad: padHours
    }));
  };
  const onBlur = () => {
    setTyping(false);
    if (!text.trim()) {
      commit(null);
      return;
    }
    const parsed = P.parseTime(text, format);
    if (parsed) {
      const t = {
        h: parsed.h,
        m: parsed.m,
        s: showSeconds ? parsed.s : 0
      };
      commit(t);
      setText(P.formatTime(t, {
        format,
        showSeconds,
        separator,
        pad: padHours
      }));
    } else setParseErr(true);
  };
  const clear = e => {
    e.stopPropagation();
    commit(null);
    setText("");
    setTyping(false);
    inputRef.current && inputRef.current.focus();
  };
  const applyPreset = k => {
    const now = new Date();
    const map = {
      now: {
        h: now.getHours(),
        m: now.getMinutes(),
        s: now.getSeconds()
      },
      sod: {
        h: 0,
        m: 0,
        s: 0
      },
      eod: {
        h: 23,
        m: 59,
        s: 59
      }
    };
    const t = map[k];
    commit(t);
    setTyping(false);
    setText(P.formatTime(t, {
      format,
      showSeconds,
      separator,
      pad: padHours
    }));
  };
  const PRESET_LABEL = {
    now: "Now",
    sod: "Start of day",
    eod: "End of day"
  };

  // columns
  const hours = format === "12h" ? Array.from({
    length: 12
  }, (_, i) => i + 1) : Array.from({
    length: 24
  }, (_, i) => i);
  const minutes = Array.from({
    length: Math.ceil(60 / minuteStep)
  }, (_, i) => i * minuteStep);
  const seconds = Array.from({
    length: Math.ceil(60 / secondStep)
  }, (_, i) => i * secondStep);
  const cur = sel || {
    h: 0,
    m: 0,
    s: 0
  };
  const ampm = cur.h < 12 ? "AM" : "PM";
  const selHour12 = cur.h % 12 === 0 ? 12 : cur.h % 12;
  const setHour = h => {
    if (format === "12h") {
      const base = ampm === "PM" ? h % 12 + 12 : h % 12;
      setPart("h", base);
    } else setPart("h", h);
  };
  const setAmPm = ap => {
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
  const Column = ({
    list,
    selVal,
    onSet,
    label: cl,
    colRef,
    fmt
  }) => /*#__PURE__*/React.createElement("div", {
    className: "dl-tcol",
    role: "listbox",
    "aria-label": cl,
    ref: colRef
  }, list.map((v, i) => {
    const isSel = v === selVal;
    const probe = cl === "Hour" ? format === "12h" ? {
      h: ampm === "PM" ? v % 12 + 12 : v % 12,
      m: cur.m,
      s: cur.s
    } : {
      ...cur,
      h: v
    } : cl === "Minute" ? {
      ...cur,
      m: v
    } : {
      ...cur,
      s: v
    };
    const dis = cl !== "Period" && outOfBounds(probe);
    return /*#__PURE__*/React.createElement("button", {
      type: "button",
      key: v,
      role: "option",
      "aria-selected": isSel,
      disabled: dis,
      className: "dl-tcell" + (isSel ? " sel" : ""),
      tabIndex: isSel ? 0 : -1,
      onKeyDown: e => colKeyNav(e, list, selVal, onSet, i),
      onClick: () => onSet(v)
    }, fmt ? fmt(v) : P.pad(v));
  }));
  return /*#__PURE__*/React.createElement("div", {
    className: "dl-field dl-timepicker" + (disabled ? " is-disabled" : ""),
    ref: rootRef
  }, label && /*#__PURE__*/React.createElement("label", {
    className: "dl-field-label",
    htmlFor: id
  }, label), /*#__PURE__*/React.createElement("div", {
    className: "dl-pick-anchor"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : ""),
    onClick: () => {
      if (!disabled && !isReadOnly) {
        setOpen(true);
        inputRef.current && inputRef.current.focus();
      }
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "clock",
    size: 15
  }), /*#__PURE__*/React.createElement("input", {
    ref: inputRef,
    id: id,
    name: name,
    type: "text",
    inputMode: "numeric",
    value: text,
    placeholder: ph,
    disabled: disabled,
    readOnly: isReadOnly,
    autoComplete: "off",
    role: "combobox",
    "aria-expanded": open,
    "aria-haspopup": "dialog",
    "aria-label": label || "Time",
    "aria-invalid": effState === "error",
    onFocus: () => {
      if (!isReadOnly) setOpen(true);
    },
    onChange: e => {
      setTyping(true);
      setText(e.target.value);
      setParseErr(false);
    },
    onBlur: onBlur,
    onKeyDown: e => {
      if (e.key === "Enter") {
        e.preventDefault();
        onBlur();
      }
      if (e.key === "ArrowDown" && !open) setOpen(true);
    }
  }), timezone && /*#__PURE__*/React.createElement("span", {
    className: "dl-tz",
    title: "Timezone"
  }, timezone), clearable && sel && !disabled && !isReadOnly && /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "dl-pick-clear",
    "aria-label": "Clear time",
    onMouseDown: e => e.preventDefault(),
    onClick: clear
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "x",
    size: 13
  })), effState === "error" && /*#__PURE__*/React.createElement(Icon, {
    name: "alert-circle",
    size: 15,
    className: "dl-state-ic err"
  }), effState === "warning" && /*#__PURE__*/React.createElement(Icon, {
    name: "alert-triangle",
    size: 15,
    className: "dl-state-ic warn"
  }), effState === "success" && /*#__PURE__*/React.createElement(Icon, {
    name: "check-circle",
    size: 15,
    className: "dl-state-ic ok"
  })), open && /*#__PURE__*/React.createElement("div", {
    className: "dl-pop dl-pop-" + align + " dl-time-pop",
    role: "dialog",
    "aria-label": "Choose time"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-tcols"
  }, /*#__PURE__*/React.createElement(Column, {
    list: hours,
    selVal: format === "12h" ? selHour12 : cur.h,
    onSet: setHour,
    label: "Hour",
    colRef: colRefs.h,
    fmt: v => padHours ? P.pad(v) : String(v)
  }), /*#__PURE__*/React.createElement("span", {
    className: "dl-tsep"
  }, separator), /*#__PURE__*/React.createElement(Column, {
    list: minutes,
    selVal: cur.m,
    onSet: v => setPart("m", v),
    label: "Minute",
    colRef: colRefs.m
  }), showSeconds && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
    className: "dl-tsep"
  }, separator), /*#__PURE__*/React.createElement(Column, {
    list: seconds,
    selVal: cur.s,
    onSet: v => setPart("s", v),
    label: "Second",
    colRef: colRefs.s
  })), format === "12h" && /*#__PURE__*/React.createElement("div", {
    className: "dl-tcol dl-tcol-ap",
    role: "listbox",
    "aria-label": "Period"
  }, ["AM", "PM"].map(ap => /*#__PURE__*/React.createElement("button", {
    type: "button",
    key: ap,
    role: "option",
    "aria-selected": ampm === ap,
    className: "dl-tcell" + (ampm === ap ? " sel" : ""),
    onClick: () => setAmPm(ap)
  }, ap)))), presets && presets.length > 0 && /*#__PURE__*/React.createElement("div", {
    className: "dl-time-presets"
  }, presets.map(k => /*#__PURE__*/React.createElement("button", {
    type: "button",
    key: k,
    className: "dl-time-preset",
    onClick: () => applyPreset(k)
  }, PRESET_LABEL[k] || k))))), hint && !parseErr && /*#__PURE__*/React.createElement("div", {
    className: "dl-field-hint"
  }, hint), parseErr && /*#__PURE__*/React.createElement("div", {
    className: "dl-field-hint err"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "alert-circle",
    size: 12
  }), "Unrecognised time \u2014 try \u201C", ph, "\u201D."));
}

// ---- components/src/RangePicker.jsx ----
/* Runhold Design System — RangePicker.jsx
   First written in the console's RangePicker.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
   Only the reusable components and the helpers they need are here. */

/* ============================================================================
   <RangePicker> — Runhold design-system range component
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
const {
  useState: _rpState,
  useEffect: _rpEffect,
  useRef: _rpRef,
  useMemo: _rpMemo,
  useCallback: _rpCb
} = React;
const _RP_BUILTINS = {
  "15m": {
    label: "Last 15 minutes",
    ms: 15 * 60e3
  },
  "1h": {
    label: "Last 1 hour",
    ms: 60 * 60e3
  },
  "6h": {
    label: "Last 6 hours",
    ms: 6 * 3600e3
  },
  "24h": {
    label: "Last 24 hours",
    ms: 24 * 3600e3
  },
  "7d": {
    label: "Last 7 days",
    ms: 7 * 24 * 3600e3
  },
  "30d": {
    label: "Last 30 days",
    ms: 30 * 24 * 3600e3
  }
};
function _resolvePreset(p) {
  if (typeof p === "string") {
    if (_RP_BUILTINS[p]) {
      const b = _RP_BUILTINS[p];
      return {
        key: p,
        label: b.label,
        getRange: () => ({
          from: new Date(Date.now() - b.ms),
          to: new Date()
        })
      };
    }
    if (p === "today") return {
      key: p,
      label: "Today",
      getRange: () => ({
        from: window.DLPick.startOfDay(new Date()),
        to: new Date()
      })
    };
    if (p === "yesterday") return {
      key: p,
      label: "Yesterday",
      getRange: () => {
        const y = window.DLPick.addDays(new Date(), -1);
        return {
          from: window.DLPick.startOfDay(y),
          to: window.DLPick.endOfDay(y)
        };
      }
    };
    return {
      key: p,
      label: p,
      getRange: () => ({
        from: null,
        to: null
      })
    };
  }
  return p;
}
function RangePicker({
  value,
  defaultValue,
  onChange,
  mode = "datetime",
  presets = ["15m", "1h", "6h", "24h", "7d"],
  defaultPreset,
  min,
  max,
  minDurationMs,
  maxDurationMs,
  firstDayOfWeek = 0,
  locale,
  format12h = false,
  minuteStep = 1,
  showSeconds = false,
  clearable = true,
  autoApply = false,
  dynamicEnd = false,
  placeholder = "Select range…",
  label,
  hint,
  timezone,
  align = "end",
  triggerClassName,
  onOpenChange
}) {
  const P = window.DLPick;
  const controlled = value !== undefined;
  const norm = r => r ? {
    from: P.toDate(r.from),
    to: P.toDate(r.to)
  } : null;
  const _seedPreset = !controlled && defaultValue === undefined && defaultPreset ? _resolvePreset(defaultPreset) : null;
  const [innerVal, setInnerVal] = _rpState(() => _seedPreset ? _seedPreset.getRange() : norm(defaultValue));
  const committed = controlled ? norm(value) : innerVal;
  const [open, setOpen] = _rpState(false);
  const [draft, setDraft] = _rpState(committed || {
    from: null,
    to: null
  });
  const [activePreset, setActivePreset] = _rpState(_seedPreset ? _seedPreset.key : null);
  const [committedPreset, setCommittedPreset] = _rpState(_seedPreset ? _seedPreset.key : null);
  const [view, setView] = _rpState(() => committed && committed.from || new Date());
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
      const pr = resolved.find(p => p.key === committedPreset);
      if (pr) seed = pr.getRange();
    }
    setActivePreset(committedPreset);
    setDraft(seed || {
      from: null,
      to: null
    });
    setView(seed && seed.from || new Date());
    setTouched(false);
    setOpen(true);
  };
  _rpEffect(() => {
    if (!open) return;
    const onDoc = e => {
      if (popRef.current && popRef.current.contains(e.target) || triggerRef.current && triggerRef.current.contains(e.target)) return;
      cancel();
    };
    const onEsc = e => {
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
  const minD = P.toDate(min),
    maxD = P.toDate(max);
  const validate = r => {
    if (!r || !r.from || !r.to) return {
      ok: false,
      msg: r && (r.from || r.to) ? "Select both a start and an end." : null,
      partial: true
    };
    if (r.from > r.to) return {
      ok: false,
      msg: "Start must be on or before end."
    };
    if (minD && r.from < minD) return {
      ok: false,
      msg: "Start is before the earliest allowed date."
    };
    if (maxD && r.to > maxD) return {
      ok: false,
      msg: "End is after the latest allowed date."
    };
    const dur = r.to - r.from;
    if (minDurationMs && dur < minDurationMs) return {
      ok: false,
      msg: "Range is shorter than the minimum duration."
    };
    if (maxDurationMs && dur > maxDurationMs) return {
      ok: false,
      msg: "Range exceeds the maximum duration."
    };
    return {
      ok: true,
      msg: null
    };
  };
  const valid = validate(draft);

  // ---- mutate draft ------------------------------------------------------
  const setFrom = d => {
    setTouched(true);
    setActivePreset(null);
    setDraft(dr => ({
      ...dr,
      from: d
    }));
  };
  const setTo = d => {
    setTouched(true);
    setActivePreset(null);
    setDraft(dr => ({
      ...dr,
      to: d
    }));
  };

  // calendar click: alternate from → to, swap if needed
  const onCalPick = day => {
    setTouched(true);
    setActivePreset(null);
    const applyTimeOf = (base, src, fallbackEnd) => {
      const t = src || (mode === "date" ? null : null);
      const h = src ? src.getHours() : fallbackEnd ? 23 : 0;
      const m = src ? src.getMinutes() : fallbackEnd ? 59 : 0;
      const s = src ? src.getSeconds() : fallbackEnd ? 59 : 0;
      return new Date(day.getFullYear(), day.getMonth(), day.getDate(), h, m, s, 0);
    };
    setDraft(dr => {
      if (!dr.from || dr.from && dr.to) {
        return {
          from: applyTimeOf(day, dr.from, false),
          to: null
        };
      }
      const cand = applyTimeOf(day, dr.to, true);
      if (cand < dr.from) return {
        from: applyTimeOf(day, dr.from, false),
        to: dr.from
      };
      return {
        ...dr,
        to: cand
      };
    });
  };
  const onPreset = p => {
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
    const out = {
      from: r.from,
      to: dynamicEnd ? new Date() : r.to
    };
    if (!controlled) setInnerVal(out);
    setCommittedPreset(presetKey);
    onChange && onChange(out, presetKey);
    setOpen(false);
    triggerRef.current && triggerRef.current.focus();
  };
  const cancel = () => {
    setDraft(committed || {
      from: null,
      to: null
    });
    setActivePreset(committedPreset);
    setOpen(false);
  };
  const clearAll = () => {
    setDraft({
      from: null,
      to: null
    });
    setActivePreset(null);
    setCommittedPreset(null);
    setTouched(true);
    if (!controlled) setInnerVal(null);
    onChange && onChange(null, null);
  };

  // The popover is portalled to <body>, so position:fixed is genuinely
  // viewport-relative (no transformed ancestor). Plain clamp keeps it on-screen.
  const placePop = () => {
    const b = triggerRef.current,
      pop = popRef.current;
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
    setCoords({
      position: "fixed",
      top: Math.round(top),
      left: Math.round(left),
      right: "auto",
      zIndex: 70
    });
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
      const pr = resolved.find(p => p.key === committedPreset);
      if (pr) return pr.label;
    }
    if (committed && committed.from && committed.to) {
      // does it match a preset?
      const match = resolved.find(p => {
        const r = p.getRange();
        return r.from && r.to && Math.abs(r.from - committed.from) < 60e3 && Math.abs(r.to - committed.to) < 60e3;
      });
      if (match) return match.label;
      return P.formatDate(committed.from, fmt, locale) + "  →  " + P.formatDate(committed.to, fmt, locale);
    }
    return null;
  }, [committed && committed.from && committed.from.getTime(), committed && committed.to && committed.to.getTime(), committedPreset, fmt]);
  const timeOf = d => d ? {
    h: d.getHours(),
    m: d.getMinutes(),
    s: d.getSeconds()
  } : null;
  const withTime = (date, t) => date ? new Date(date.getFullYear(), date.getMonth(), date.getDate(), t ? t.h : 0, t ? t.m : 0, t ? t.s : 0, 0) : null;
  return /*#__PURE__*/React.createElement("div", {
    className: "dl-field dl-rangepicker",
    ref: rootRef
  }, label && /*#__PURE__*/React.createElement("label", {
    className: "dl-field-label"
  }, label), /*#__PURE__*/React.createElement("div", {
    className: "dl-pick-anchor"
  }, /*#__PURE__*/React.createElement("button", {
    type: "button",
    ref: triggerRef,
    className: "dl-range-trigger" + (open ? " is-open" : "") + (triggerClassName ? " " + triggerClassName : ""),
    "aria-haspopup": "dialog",
    "aria-expanded": open,
    onClick: () => open ? cancel() : openPicker()
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "calendar-range",
    size: 15
  }), /*#__PURE__*/React.createElement("span", {
    className: "dl-range-label" + (triggerLabel ? "" : " ph")
  }, triggerLabel || placeholder), /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-down",
    size: 14,
    className: "dl-range-caret"
  })), open && ReactDOM.createPortal(/*#__PURE__*/React.createElement("div", {
    ref: popRef,
    style: coords || {
      visibility: "hidden"
    },
    className: "dl-pop dl-range-pop",
    role: "dialog",
    "aria-label": "Custom range"
  }, resolved.length > 0 && /*#__PURE__*/React.createElement("div", {
    className: "dl-range-rail",
    role: "group",
    "aria-label": "Presets"
  }, resolved.map(p => /*#__PURE__*/React.createElement("button", {
    type: "button",
    key: p.key,
    className: "dl-range-presetrow" + (activePreset === p.key ? " active" : ""),
    "aria-pressed": activePreset === p.key,
    disabled: p.disabled,
    onClick: () => onPreset(p)
  }, p.label, activePreset === p.key && /*#__PURE__*/React.createElement(Icon, {
    name: "check",
    size: 14
  })))), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-main"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-range-fields"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-range-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "dl-range-collbl"
  }, "From"), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-inputs"
  }, mode !== "time" && /*#__PURE__*/React.createElement(DatePicker, {
    value: draft.from,
    onChange: d => setFrom(withTime(d, timeOf(draft.from))),
    max: draft.to || maxD,
    min: minD,
    locale: locale,
    firstDayOfWeek: firstDayOfWeek,
    clearable: false,
    placeholder: "Start date",
    align: "start"
  }), mode !== "date" && /*#__PURE__*/React.createElement(TimePicker, {
    value: timeOf(draft.from),
    onChange: t => setFrom(withTime(draft.from || draft.to || new Date(), t)),
    format: format12h ? "12h" : "24h",
    minuteStep: minuteStep,
    showSeconds: showSeconds,
    clearable: false,
    placeholder: "Start time",
    timezone: timezone,
    align: "start"
  }))), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-row"
  }, /*#__PURE__*/React.createElement("span", {
    className: "dl-range-collbl"
  }, "To"), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-inputs"
  }, mode !== "time" && /*#__PURE__*/React.createElement(DatePicker, {
    value: draft.to,
    onChange: d => setTo(withTime(d, timeOf(draft.to) || {
      h: 23,
      m: 59,
      s: 59
    })),
    min: draft.from || minD,
    max: maxD,
    locale: locale,
    firstDayOfWeek: firstDayOfWeek,
    clearable: false,
    placeholder: "End date",
    align: "start"
  }), mode !== "date" && /*#__PURE__*/React.createElement(TimePicker, {
    value: timeOf(draft.to),
    onChange: t => setTo(withTime(draft.to || draft.from || new Date(), t)),
    format: format12h ? "12h" : "24h",
    minuteStep: minuteStep,
    showSeconds: showSeconds,
    clearable: false,
    placeholder: "End time",
    timezone: timezone,
    align: "start"
  })))), mode !== "time" && /*#__PURE__*/React.createElement(Calendar, {
    month: view,
    onMonthChange: setView,
    selected: null,
    onSelect: onCalPick,
    min: min,
    max: max,
    firstDayOfWeek: firstDayOfWeek,
    locale: locale,
    rangePreview: draft.from && draft.to ? draft : null
  }), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-foot"
  }, /*#__PURE__*/React.createElement("div", {
    className: "dl-range-msg" + (touched && valid.msg ? " err" : "")
  }, touched && valid.msg ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(Icon, {
    name: "alert-circle",
    size: 13
  }), valid.msg) : valid.ok ? /*#__PURE__*/React.createElement("span", {
    className: "dl-range-dur"
  }, _humanDur(draft.to - draft.from)) : null), /*#__PURE__*/React.createElement("div", {
    className: "dl-range-actions"
  }, clearable && (committed || draft.from) && /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "btn ghost sm",
    onClick: clearAll
  }, "Clear"), /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "btn secondary sm",
    onClick: cancel
  }, "Cancel"), !autoApply && /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "btn primary sm",
    disabled: !valid.ok,
    onClick: () => commit()
  }, "Apply"))))), document.body)), hint && /*#__PURE__*/React.createElement("div", {
    className: "dl-field-hint"
  }, hint));
}
function _humanDur(ms) {
  if (ms == null || ms < 0) return "";
  const mins = Math.round(ms / 60e3);
  if (mins < 60) return mins + " min range";
  const hrs = Math.floor(mins / 60),
    rm = mins % 60;
  if (hrs < 48) return hrs + "h" + (rm ? " " + rm + "m" : "") + " range";
  const days = Math.floor(hrs / 24),
    rh = hrs % 24;
  return days + "d" + (rh ? " " + rh + "h" : "") + " range";
}

// ---- components/src/Workloads.jsx ----
function _extends() { return _extends = Object.assign ? Object.assign.bind() : function (n) { for (var e = 1; e < arguments.length; e++) { var t = arguments[e]; for (var r in t) ({}).hasOwnProperty.call(t, r) && (n[r] = t[r]); } return n; }, _extends.apply(null, arguments); }
/* Runhold Design System — Workloads.jsx
   First written in the console's Workloads.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Workloads — the most-used screen (workloads.md). A workload is a
   user-recognisable runtime unit (Swarm service / Compose service / standalone
   container).

   Card grid (not a row table): a workload carries status + condition badges, an
   image reference, an update-policy outcome, replica/placement info, and a
   quick-action bar — too much for one scannable row, and it would otherwise
   horizontally scroll on tablet/phone. As a card it shows everything without a
   width limit and the grid reflows from many columns to one across viewports
   (viewports.md § Tables → Cards). */
const {
  useState: _useStateWl
} = React;

/* Canonical quick-action set. Logs / Restart / Refresh digest inline; the rest
   (Inspect, Terminal, destructive) fold into the ⋯ overflow. Disabled with a
   reason when the workload's node agent is offline. Touch-friendly (≥44px) on
   the card footer. */
function CardActions({
  w,
  onOpen,
  onLogs,
  onTerminal,
  onInspect,
  onRestart,
  onRefresh,
  onMore,
  onForceRefresh,
  onStop,
  onCopy
}) {
  const blocked = !!w.stale;
  /* An update or rollback in flight refuses Restart and Refresh digest here as
     the detail page does (workloads.md refresh matrix). */
  const inFlight = w.status === "updating" || w.status === "update-paused";
  /* A workload-level action needs one target (workloads.md § Per-type section rendering): a
     Compose or standalone workload's Logs, Terminal, Inspect, Restart and Remove act on its sole
     container, and with several each is acted on from its instance row. */
  const many = w.type !== "Swarm" && w.replicas && w.replicas[1] > 1;
  const manyReason = many ? "Open this from an instance in the Instances section" : undefined;
  const Btn = ({
    icon,
    label,
    on,
    reason
  }) => blocked || reason ? /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "cardact",
    icon: icon,
    iconSize: 16,
    ariaLabel: label,
    reason: blocked ? "Agent offline — action unavailable" : reason
  }) : /*#__PURE__*/React.createElement("button", {
    className: "cardact",
    title: label,
    "aria-label": label,
    onClick: e => {
      e.stopPropagation();
      on();
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  }));
  return /*#__PURE__*/React.createElement("div", {
    className: "wcard-foot",
    onClick: e => e.stopPropagation()
  }, /*#__PURE__*/React.createElement("div", {
    className: "qa",
    role: "toolbar",
    "aria-label": "Actions for " + w.id
  }, /*#__PURE__*/React.createElement(Btn, {
    icon: "scroll-text",
    label: "Logs",
    on: () => onLogs(w),
    reason: manyReason
  }), /*#__PURE__*/React.createElement(Btn, {
    icon: "rotate-cw",
    label: "Restart",
    on: () => onRestart(w),
    reason: manyReason || (inFlight ? "Update in progress — wait for completion" : undefined)
  }), /*#__PURE__*/React.createElement(OverflowMenu, {
    label: "More actions for " + w.id,
    btnClass: "cardact",
    size: 16,
    items: [{
      icon: "file-json",
      label: "Inspect",
      disabled: blocked || many,
      hint: blocked ? "Agent offline" : manyReason,
      onClick: () => onInspect(w)
    }, {
      icon: "terminal-square",
      label: "Terminal",
      disabled: blocked || many,
      hint: blocked ? "Agent offline" : manyReason,
      onClick: () => onTerminal && onTerminal(w)
    }, {
      icon: "copy",
      label: "Copy workload ID",
      onClick: () => onCopy && onCopy(w.id, "workload ID")
    }, forceRefreshEligible(w) && {
      icon: "refresh-cw",
      label: "Force refresh against policy",
      disabled: blocked,
      hint: blocked ? "Agent offline" : undefined,
      onClick: () => onForceRefresh && onForceRefresh(w)
    }, w.type === "Standalone" && {
      icon: "square",
      label: "Stop",
      disabled: blocked,
      hint: blocked ? "Agent offline" : undefined,
      onClick: () => onStop && onStop(w)
    }, {
      divider: true
    }, {
      icon: "trash-2",
      label: "Remove",
      danger: true,
      disabled: blocked || many,
      hint: blocked ? "Agent offline — disabled" : manyReason,
      onClick: () => onMore(w)
    }]
  })), w.update === "available" && (blocked || inFlight ? /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "btn primary sm",
    icon: "refresh-cw",
    iconSize: 14,
    label: "Refresh digest",
    reason: blocked ? "Agent offline — action unavailable" : "Update in progress — wait for completion"
  }) : /*#__PURE__*/React.createElement("button", {
    className: "btn primary sm",
    onClick: e => {
      e.stopPropagation();
      onRefresh(w);
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "refresh-cw",
    size: 14
  }), "Refresh digest")));
}
function WorkloadCard({
  w,
  onOpenWorkload,
  ...handlers
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "wcard",
    tabIndex: 0,
    role: "button",
    "aria-label": "Open " + w.id,
    onClick: () => onOpenWorkload(w.id),
    onKeyDown: e => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onOpenWorkload(w.id);
      }
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "wcard-h"
  }, /*#__PURE__*/React.createElement("span", {
    className: "si"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: w.type === "Standalone" ? "container" : "box",
    size: 17
  })), /*#__PURE__*/React.createElement("div", {
    className: "wcard-id"
  }, /*#__PURE__*/React.createElement("div", {
    className: "nm"
  }, projectOf(w) && /*#__PURE__*/React.createElement("span", {
    className: "proj",
    title: projectOf(w)
  }, projectOf(w), /*#__PURE__*/React.createElement("span", {
    className: "psep",
    "aria-hidden": "true"
  }, "/")), /*#__PURE__*/React.createElement("span", {
    className: "nmt"
  }, w.id)), /*#__PURE__*/React.createElement("div", {
    className: "faint mono sub"
  }, w.replicas[0], "/", w.replicas[1], " replicas")), /*#__PURE__*/React.createElement(TypeChip, null, typeLabel(w.type))), /*#__PURE__*/React.createElement("div", {
    className: "wcard-status"
  }, /*#__PURE__*/React.createElement(StatusBadge, {
    status: w.status,
    pulse: true
  }), w.labels && w.labels["runhold.group"] && /*#__PURE__*/React.createElement("span", {
    className: "wcard-group",
    title: w.labels["runhold.group"]
  }, w.labels["runhold.group"]), w.stale && !(w.flags || []).includes("agent-offline") && /*#__PURE__*/React.createElement(ConditionBadge, {
    kind: "agent-offline"
  }), (w.flags || []).map(b => /*#__PURE__*/React.createElement(ConditionBadge, {
    key: b,
    kind: b
  }))), /*#__PURE__*/React.createElement("div", {
    className: "wcard-fields"
  }, /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Image"), /*#__PURE__*/React.createElement("span", {
    className: "fv mono img"
  }, w.image), /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Update"), /*#__PURE__*/React.createElement("span", {
    className: "fv badge-row"
  }, /*#__PURE__*/React.createElement(UpdateBadge, {
    update: w.update,
    from: w.major && w.major[0],
    to: w.major && w.major[1],
    stale: w.stale
  }), w.update !== "major" && /*#__PURE__*/React.createElement(ReleaseBadge, {
    release: w.release
  })), /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Node(s)"), /*#__PURE__*/React.createElement("span", {
    className: "fv"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nodechips"
  }, w.nodes.map(n => /*#__PURE__*/React.createElement("span", {
    key: n,
    className: "nodechip"
  }, n))))), /*#__PURE__*/React.createElement(CardActions, _extends({
    w: w,
    onOpen: onOpenWorkload
  }, handlers)));
}
// ---- components/src/Dashboard.jsx ----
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

/* Runhold Design System — Dashboard.jsx
   The exception-first dashboard's building blocks (dashboard.css): the
   inventory strip, a titled section, a problem row and a maintenance
   opportunity row. Data comes from the consumer. */

/* InventoryStrip — orientation tiles that double as entry points.
   items: [{ label, value, icon, hint, onClick }] */
function InventoryStrip({
  items = [],
  label = "Inventory"
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "inv-strip",
    "aria-label": label
  }, items.map(it => /*#__PURE__*/React.createElement("button", {
    type: "button",
    className: "inv-item",
    key: it.label,
    onClick: it.onClick,
    "aria-label": it.label + ": " + it.value + " · " + it.hint,
    title: it.hint
  }, /*#__PURE__*/React.createElement("span", {
    className: "ik"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: it.icon,
    size: 13,
    className: "faint"
  }), it.label, /*#__PURE__*/React.createElement(Icon, {
    name: "arrow-right",
    size: 12,
    className: "inv-go"
  })), /*#__PURE__*/React.createElement("span", {
    className: "iv"
  }, it.value))));
}

/* DashSection — a titled dashboard region; `count` shows next to the title,
   `moreLabel` + `onMore` add the "View all" link. */
function DashSection({
  icon,
  title,
  count,
  moreLabel,
  onMore,
  label,
  children
}) {
  return /*#__PURE__*/React.createElement("section", {
    className: "dash-section",
    "aria-label": label || title
  }, /*#__PURE__*/React.createElement("div", {
    className: "dash-h"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 15
  }), /*#__PURE__*/React.createElement("span", {
    className: "t"
  }, title), count !== undefined && /*#__PURE__*/React.createElement("span", {
    className: "count"
  }, count), onMore && /*#__PURE__*/React.createElement(LinkButton, {
    onClick: onMore
  }, moreLabel || "View all")), children);
}

/* ProblemRow — one actionable problem; the whole row navigates.
   sev: "danger" | "warn" */
function ProblemRow({
  icon,
  sev,
  title,
  detail,
  tag,
  onClick
}) {
  return /*#__PURE__*/React.createElement("button", {
    className: "prob-row",
    onClick: onClick
  }, /*#__PURE__*/React.createElement("span", {
    className: "prob-ic " + sev
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "prob-main"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nm"
  }, title), /*#__PURE__*/React.createElement("span", {
    className: "dt"
  }, detail)), /*#__PURE__*/React.createElement("span", {
    className: "prob-tag " + sev
  }, tag), /*#__PURE__*/React.createElement(Icon, {
    name: "chevron-right",
    size: 16,
    className: "faint"
  }));
}

/* MaintOpportunity — an available maintenance action (not a problem).
   tone: "info" | "neutral"; actions: the row's Button. */
function MaintOpportunity({
  icon,
  tone = "neutral",
  title,
  detail,
  actions
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "maint-opp"
  }, /*#__PURE__*/React.createElement("span", {
    className: "mo-ic " + tone
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  })), /*#__PURE__*/React.createElement("span", {
    className: "mo-main"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nm"
  }, title), /*#__PURE__*/React.createElement("span", {
    className: "dt"
  }, detail)), actions);
}

// ---- components/src/NodeDetail.jsx ----
/* Runhold Design System — NodeDetail.jsx
   First written in the console's NodeDetail.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Node detail (agent status + prune preview) and the Swarm Task view */
const {
  useState: _useStateNode
} = React;
function DisabledAction({
  label,
  icon,
  reason
}) {
  return /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "btn secondary",
    icon: icon,
    label: label,
    reason: reason
  });
}

/* Containers view — instance-scoped escape hatch behind Workloads. Card grid:
   the desktop table here ran to eight columns and h-scrolled on anything below a
   laptop. As cards each instance keeps its id, owning workload, node, status and
   image without truncation, and the grid reflows to one column on phones. */
function ContainerCard({
  c,
  wl,
  stale,
  onOpenContainer,
  onLogs,
  onTerminal,
  onRestart
}) {
  const target = {
    id: c.name || c.id,
    image: c.image,
    type: "Standalone",
    replicas: [1, 1],
    nodes: [c.node],
    logsAvailable: wl ? wl.logsAvailable !== false : true,
    logDriver: wl ? wl.logDriver : "json-file"
  };
  const Act = ({
    icon,
    label,
    on,
    reason
  }) => stale || reason ? /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "cardact",
    icon: icon,
    iconSize: 16,
    ariaLabel: label,
    reason: stale ? "Agent offline — action unavailable" : reason
  }) : /*#__PURE__*/React.createElement("button", {
    className: "cardact",
    title: label,
    "aria-label": label,
    onClick: e => {
      e.stopPropagation();
      on && on();
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: icon,
    size: 16
  }));
  return /*#__PURE__*/React.createElement("div", {
    className: "ccard",
    tabIndex: 0,
    role: "button",
    "aria-label": "Open container detail for " + (c.name || c.id),
    onClick: () => onOpenContainer(c.id),
    onKeyDown: e => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onOpenContainer(c.id);
      }
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "ccard-h"
  }, /*#__PURE__*/React.createElement("div", {
    className: "ccard-id"
  }, /*#__PURE__*/React.createElement("div", {
    className: "nm mono"
  }, c.name || c.id), /*#__PURE__*/React.createElement("div", {
    className: "sub"
  }, c.workload, " \xB7 Uptime ", /*#__PURE__*/React.createElement("span", {
    className: "mono"
  }, c.since))), /*#__PURE__*/React.createElement(TypeChip, null, wl ? typeLabel(wl.type) : c.owner)), /*#__PURE__*/React.createElement("div", {
    className: "ccard-status"
  }, /*#__PURE__*/React.createElement(StatusBadge, {
    status: containerStatusOf(c)
  }), stale && /*#__PURE__*/React.createElement(ConditionBadge, {
    kind: "agent-offline"
  })), /*#__PURE__*/React.createElement("div", {
    className: "wcard-fields"
  }, /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Image"), /*#__PURE__*/React.createElement("span", {
    className: "fv mono img"
  }, c.image), /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Update"), /*#__PURE__*/React.createElement("span", {
    className: "fv"
  }, wl ? /*#__PURE__*/React.createElement(UpdateBadge, {
    update: wl.update,
    from: wl.major && wl.major[0],
    to: wl.major && wl.major[1],
    stale: stale
  }) : /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, "\u2014")), /*#__PURE__*/React.createElement("span", {
    className: "fk"
  }, "Node"), /*#__PURE__*/React.createElement("span", {
    className: "fv"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nodechips"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nodechip"
  }, c.node)))), /*#__PURE__*/React.createElement("div", {
    className: "ccard-foot",
    onClick: e => e.stopPropagation()
  }, /*#__PURE__*/React.createElement("div", {
    className: "qa",
    role: "toolbar",
    "aria-label": "Actions for " + (c.name || c.id)
  }, /*#__PURE__*/React.createElement(Act, {
    icon: "scroll-text",
    label: "Logs",
    on: () => onLogs && onLogs(target)
  }), /*#__PURE__*/React.createElement(Act, {
    icon: "terminal-square",
    label: "Terminal",
    on: () => onTerminal && onTerminal(target),
    reason: c.state !== "running" ? "Container is not running" : undefined
  }), /*#__PURE__*/React.createElement(Act, {
    icon: "rotate-cw",
    label: "Restart",
    on: () => onRestart && onRestart(c)
  }), /*#__PURE__*/React.createElement(Act, {
    icon: "file-json",
    label: "Inspect",
    on: () => onOpenContainer(c.id)
  }))));
}
// ---- components/src/MiscViews.jsx ----
/* Runhold Design System — MiscViews.jsx
   First written in the console's MiscViews.jsx; this file is now the source of truth (the console runs on the Runhold prototype canvas).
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

/* Nodes and Activity views (Maintenance moved to Maintenance.jsx /
   MaintenanceDetail.jsx in the maintenance design pass) */

/* Node as a card: agent health, role, a disk-usage gauge with the reclaimable
   amount, and service/container counts. The grid reflows from a 3-up wall on
   desktop to a single column on phones (viewports.md). */
function NodeCard({
  n,
  onOpenNode,
  onInspect
}) {
  const offline = n.agent === "offline";
  // Disk gauge — used vs total when known; greyed/empty while the agent is offline.
  const usedPct = !offline && n.disk.total && n.disk.used && n.disk.used !== "—" ? Math.min(100, Math.round(parseFloat(n.disk.used) / parseFloat(n.disk.total) * 100)) : 0;
  const reclaimPct = !offline && n.disk.total && n.disk.reclaimable && n.disk.reclaimable !== "—" ? Math.min(100 - usedPct, Math.round(parseFloat(n.disk.reclaimable) / parseFloat(n.disk.total) * 100)) : 0;
  const pressure = !offline && nodePressure(n);
  return /*#__PURE__*/React.createElement("div", {
    className: "ncard node-card",
    tabIndex: 0,
    role: "button",
    "aria-label": "Open node " + n.id,
    onClick: () => onOpenNode(n.id),
    onKeyDown: e => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onOpenNode(n.id);
      }
    }
  }, /*#__PURE__*/React.createElement("div", {
    className: "ncard-h"
  }, /*#__PURE__*/React.createElement("span", {
    className: "si"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "server",
    size: 17
  })), /*#__PURE__*/React.createElement("div", {
    className: "ncard-id"
  }, /*#__PURE__*/React.createElement("div", {
    className: "nm"
  }, n.id, n.leader && /*#__PURE__*/React.createElement("span", {
    className: "leadtag"
  }, "leader")), /*#__PURE__*/React.createElement("div", {
    className: "faint mono sub"
  }, n.addr, " \xB7 ", n.role)), /*#__PURE__*/React.createElement(AgentPill, {
    status: n.agent,
    pulse: true
  })), /*#__PURE__*/React.createElement("div", {
    className: "ncard-disk"
  }, /*#__PURE__*/React.createElement("div", {
    className: "bar-row"
  }, /*#__PURE__*/React.createElement("div", {
    className: "lab"
  }, /*#__PURE__*/React.createElement("span", null, "Disk", pressure && /*#__PURE__*/React.createElement("span", {
    className: "pressure-tag",
    title: "Used disk at or above " + DISK_PRESSURE_PCT + "% — the disk-pressure threshold"
  }, "pressure")), /*#__PURE__*/React.createElement("span", {
    className: "mono",
    title: offline ? undefined : parseFloat(n.disk.used) + " / " + n.disk.total
  }, offline ? "unknown" : usedPct + "% used")), /*#__PURE__*/React.createElement("div", {
    className: "gauge",
    "aria-hidden": "true"
  }, /*#__PURE__*/React.createElement("i", {
    style: {
      width: usedPct + "%",
      background: "var(--fg-subtle)"
    }
  }), /*#__PURE__*/React.createElement("i", {
    style: {
      width: reclaimPct + "%",
      background: pressure ? "var(--warn)" : "var(--fg-faint)"
    }
  })), /*#__PURE__*/React.createElement("div", {
    className: "lab"
  }, /*#__PURE__*/React.createElement("span", {
    className: "faint"
  }, offline ? "agent offline · stale" : "reclaimable"), /*#__PURE__*/React.createElement("span", {
    className: "mono",
    style: {
      color: offline ? "var(--fg-faint)" : pressure ? "var(--warn-fg)" : "var(--fg)"
    }
  }, n.disk.reclaimable)))), /*#__PURE__*/React.createElement("div", {
    className: "ncard-stats"
  }, /*#__PURE__*/React.createElement("span", {
    className: "nstat"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "boxes",
    size: 14,
    className: "faint"
  }), /*#__PURE__*/React.createElement("b", {
    className: "mono"
  }, n.services), " services"), /*#__PURE__*/React.createElement("span", {
    className: "nstat"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "container",
    size: 14,
    className: "faint"
  }), /*#__PURE__*/React.createElement("b", {
    className: "mono"
  }, n.containers), " containers"), /*#__PURE__*/React.createElement("span", {
    className: "nstat"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "cpu",
    size: 14,
    className: "faint"
  }), /*#__PURE__*/React.createElement("b", {
    className: "mono"
  }, n.cpus), " vCPU"), /*#__PURE__*/React.createElement("span", {
    className: "nstat"
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "memory-stick",
    size: 14,
    className: "faint"
  }), /*#__PURE__*/React.createElement("b", {
    className: "mono"
  }, n.memTotal), " RAM")), /*#__PURE__*/React.createElement("div", {
    className: "ncard-foot",
    onClick: e => e.stopPropagation()
  }, /*#__PURE__*/React.createElement("div", {
    className: "qa",
    role: "toolbar",
    "aria-label": "Actions for " + n.id
  }, /*#__PURE__*/React.createElement("button", {
    className: "cardact",
    title: "Inspect",
    "aria-label": "Inspect " + n.id,
    onClick: e => {
      e.stopPropagation();
      onInspect(n);
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "file-json",
    size: 16
  })), offline ? /*#__PURE__*/React.createElement(BlockedBtn, {
    className: "cardact",
    icon: "trash-2",
    iconSize: 16,
    ariaLabel: "Prune",
    reason: "Agent offline \u2014 prune disabled"
  }) : /*#__PURE__*/React.createElement("button", {
    className: "cardact",
    title: "Prune",
    "aria-label": "Prune",
    onClick: e => {
      e.stopPropagation();
      onOpenNode(n.id);
    }
  }, /*#__PURE__*/React.createElement(Icon, {
    name: "trash-2",
    size: 16
  })))));
}

/* Nodes are few, so ordering matters less here than consistency with the other
   grids — but an offline agent should still never sit below a healthy node.
   Disk pressure is the same used-share verdict NodeCard renders. */
/* The pressure tier reads the SAME verdict NodeCard's pressure tag renders, so
   a card's position always agrees with the badge it shows. Both are the
   fixture stand-in for the controller's `node_disk_pressure` projection
   (nodes.md § Disk section) — they must not drift into two thresholds. */
/* Pressure is the used share reaching 85%; reclaimable space is never evidence of it. */
const DISK_PRESSURE_PCT = 85;
const diskUsedPct = n => n.disk && n.disk.total && n.disk.used && n.disk.used !== "—" ? parseFloat(n.disk.used) / parseFloat(n.disk.total) * 100 : null;
const nodePressure = n => {
  const p = diskUsedPct(n);
  return p != null && p >= DISK_PRESSURE_PCT;
};

/* Activity action_type → glyph. */
const ACT_ICON = {
  image_digest_refresh: "refresh-cw",
  service_restart: "rotate-cw",
  node_prune: "trash-2",
  container_remove: "trash-2",
  terminal_session: "terminal-square",
  image_scan: "scan-search"
};

/* ActivityRows — the shared audit/event rows, used by the Dashboard stream and the full Activity log.
   Carries a column header so the stream reads like the Recent-runs table.
   The trailing arrow opens the row's subject: on the Dashboard it jumps to the
   full log; on the Activity log it opens the affected resource, and is omitted
   when the target has no detail route (review: no dead affordances). */
function ActivityRows({
  rows,
  compact,
  onNav,
  onOpenTarget,
  resolveTarget
}) {
  return /*#__PURE__*/React.createElement("div", {
    className: "act-list"
  }, /*#__PURE__*/React.createElement("div", {
    className: "act-head",
    "aria-hidden": "true"
  }, /*#__PURE__*/React.createElement("span", null, "When"), /*#__PURE__*/React.createElement("span", null), /*#__PURE__*/React.createElement("span", null, "Actor"), /*#__PURE__*/React.createElement("span", null, "Action"), /*#__PURE__*/React.createElement("span", null, "Target"), /*#__PURE__*/React.createElement("span", null, "Detail"), !compact && /*#__PURE__*/React.createElement("span", null)), rows.map((a, i) => {
    const dest = !compact && resolveTarget ? resolveTarget(a) : null;
    return /*#__PURE__*/React.createElement("div", {
      key: i,
      className: "act-row"
    }, /*#__PURE__*/React.createElement(RelTime, {
      className: "act-t",
      rel: a.rel,
      abs: a.t + " UTC",
      dateTime: a.t.replace(" ", "T") + "Z"
    }), /*#__PURE__*/React.createElement("span", {
      className: "act-ic " + auditResultKind(a.result),
      role: "img",
      "aria-label": auditResultLabel(a.result)
    }, /*#__PURE__*/React.createElement(Icon, {
      name: ACT_ICON[a.action] || "dot",
      size: 14
    })), /*#__PURE__*/React.createElement("span", {
      className: "act-actor"
    }, a.actor), /*#__PURE__*/React.createElement("span", {
      className: "act-action mono"
    }, a.action), /*#__PURE__*/React.createElement("span", {
      className: "act-target"
    }, a.target), /*#__PURE__*/React.createElement("span", {
      className: "act-detail"
    }, a.detail), !compact && (dest ? /*#__PURE__*/React.createElement(JumpButton, {
      label: dest.label,
      onClick: () => onOpenTarget && onOpenTarget(dest)
    }) : /*#__PURE__*/React.createElement("span", null)));
  }));
}

// ---- components/src/Slot.jsx ----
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

/* Runhold Design System — Slot.jsx (from the BitGauge system, same behaviour). */
// Slot — fills a component's element prop from markup, for surfaces that write components as markup (a Design canvas's
// x-import), where a prop cannot hold an element:
//   <x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Card" title="Server">
//     <x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Slot" name="actions">…buttons…</x-import>
//     …body…
//   </x-import>
// Card gets `actions` = the slot's content and `children` = the rest. A prop given directly wins over a slot of the
// same name. In JSX, pass the element as the prop instead; Slot renders nothing on its own.
function Slot() {
  return null;
}
const _slotIsFrag = c => React.isValidElement(c) && c.type === React.Fragment;
const _slotIsHost = c => React.isValidElement(c) && c.type === 'div' && c.props && /\bsc-host-x\b/.test(c.props.className || '');
function _slotIsEmpty(c) {
  if (c == null || c === false || c === true || c === '') return true;
  if (Array.isArray(c)) return c.every(_slotIsEmpty);
  if (_slotIsFrag(c)) return _slotIsEmpty(c.props.children);
  return false;
}
function _slotHasSlot(c, depth) {
  if (depth > 8 || c == null) return false;
  if (Array.isArray(c)) return c.some(x => _slotHasSlot(x, depth));
  if (!React.isValidElement(c)) return false;
  if (c.type === Slot) return true;
  return (_slotIsFrag(c) || _slotIsHost(c)) && _slotHasSlot(c.props.children, depth + 1);
}
// Markup children arrive as an array of fragments and host wrappers; a slot may sit inside either.
function _slotTake(children) {
  const slots = {},
    rest = [];
  (function walk(ch, depth) {
    React.Children.toArray(ch).forEach(c => {
      if (React.isValidElement(c) && c.type === Slot) {
        const n = c.props.name || 'children';
        (slots[n] = slots[n] || []).push(c.props.children);
        return;
      }
      if ((_slotIsFrag(c) || _slotIsHost(c)) && depth < 8 && _slotHasSlot(c.props.children, depth + 1)) {
        walk(c.props.children, depth + 1);
        return;
      }
      rest.push(c);
    });
  })(children, 0);
  return {
    slots,
    rest
  };
}
const _slotOne = list => {
  const l = React.Children.toArray(list).filter(x => !_slotIsEmpty(x));
  return l.length === 0 ? undefined : l.length === 1 ? l[0] : l;
};
// A slot holding one component gives that component itself, not its markup wrapper, so a parent that clones it
// (Menu and Popover add aria-haspopup / aria-expanded and onClick to their trigger) reaches the real element.
const _slotBare = x => {
  let c = x;
  for (let i = 0; i < 4 && _slotIsHost(c); i++) {
    const k = _slotOne([c.props.children]);
    if (!React.isValidElement(k)) break;
    c = k;
  }
  return c;
};
// Markup-shaped children: an array holding fragments or host wrappers (what x-import passes).
const _slotMarkupShaped = ch => Array.isArray(ch) && ch.some(c => _slotIsFrag(c) || _slotIsHost(c));

// applySlots — run once by the bundle after every component is registered: each component accepts Slot children,
// and markup children that hold nothing (a false branch, an empty list) count as no children. JSX callers are
// passed straight through.
function applySlots(NS) {
  Object.keys(NS).forEach(k => {
    const C = NS[k];
    if (typeof C !== 'function' || !/^[A-Z]/.test(k) || C === Slot || C.__rhSlots) return;
    const W = function (p) {
      if (p && _slotMarkupShaped(p.children)) {
        const np = Object.assign({}, p);
        if (_slotHasSlot(p.children, 0)) {
          const {
            slots,
            rest
          } = _slotTake(p.children);
          Object.keys(slots).forEach(n => {
            if (np[n] == null) np[n] = _slotBare(_slotOne(slots[n]));
          });
          np.children = _slotOne(rest);
        } else np.children = _slotOne(p.children);
        return C.call(this, np);
      }
      return C.apply(this, arguments);
    };
    Object.keys(C).forEach(s => {
      W[s] = C[s];
    });
    W.displayName = C.displayName || C.name || k;
    W.__rhSlots = true;
    NS[k] = W;
  });
}

Object.assign(__ns, { ICON_GLYPHS, ICON_NAMES, Icon, PILL_MAP, Pill, StatusPill, STATUS_BADGE, StatusBadge, UPDATE_BADGE, UpdateBadge, RELEASE_BADGE, hasNewRelease, RELEASE_UNANSWERED, releaseLatest, ReleaseBadge, RELEASE_STATUS_LABEL, ReleasePill, projectOf, typeLabel, TypeChip, AGENT_MAP, AgentPill, AUDIT_RESULT_LABEL, auditResultLabel, auditResultKind, BADGE_MAP, ConditionBadge, OverflowMenu, MenuChip, FilterChip, SortChip, QuickFilters, FilterBar, forceRefreshEligible, Stale, _tipSeq, BlockedBtn, Copyable, RelTime, Pager, SortTh, RetryCountdown, Skeleton, Empty, SearchInput, _BTN_ICON, _btnTip, Button, JumpButton, LinkButton, IconButton, Card, CardNote, PageHead, TableWrap, Table, _MODAL_FOCUSABLE, _MODAL_SKIP, useModal, Modal, NodeChip, NodeChips, SpecEmpty, DetailActionBar, ActionBtn, ProgressBtn, Section, KV, CopyableId, Signal, PortsTable, NetworksTable, MountsTable, ChipList, LogsSupport, SiblingList, ConnLostBanner, AgentOfflineBanner, NodeOfflineBlock, fmtDigest, REFRESH_OUTCOME, refreshHistoryOf, RefreshHistoryTable, refreshUnavailableOf, ImagePanel, instancesOf, InstancesTable, workloadSignals, containerSignals, SecHead, SetRow, Seg, Switch, SetEmpty, SafeCell, ReclaimBadge, Bool, CheckBtn, SCOPE_RUNTIME, ConfirmModal, Toasts, SCOPE_RUNHOLD, containerOwner, recreateLine, refreshDigestDialog, restartWorkloadDialog, removeWorkloadDialog, deleteJobDialog, revokeAgentDialog, endSessionDialog, removeResourceDialog, restartContainerDialog, stopContainerDialog, removeContainerDialog, forceRefreshDialog, stopWorkloadDialog, runPruneJobDialog, runRefreshJobDialog, nodePruneDialog, endOwnSessionDialog, RUN_OUTCOME, RunOutcome, TargetResults, MAINT_GROUPS, JOB_TYPE_LABEL, JOB_TYPE_ICON, offlineTargets, MaintRow, MaintGroup, DryRunSheet, JOB_TYPE_CARDS, JE_DEFAULT_NAME, JE_DOW, cronOf, JobEditor, _P, Calendar, DatePicker, _normTime, TimePicker, _RP_BUILTINS, _resolvePreset, RangePicker, _humanDur, CardActions, WorkloadCard, InventoryStrip, DashSection, ProblemRow, MaintOpportunity, DisabledAction, ContainerCard, NodeCard, DISK_PRESSURE_PCT, diskUsedPct, nodePressure, ACT_ICON, ActivityRows, Slot, _slotIsFrag, _slotIsHost, _slotIsEmpty, _slotHasSlot, _slotTake, _slotOne, _slotBare, _slotMarkupShaped, applySlots, containerStatusOf, localStampOf, LocalStamp, cadenceOf, countsLine, DLPick: window.DLPick });
// Every component accepts Slot children (element props from markup); run once, after registration.
if (typeof __ns.applySlots === 'function') __ns.applySlots(__ns);
})();

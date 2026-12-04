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
function InventoryStrip({ items = [], label = "Inventory" }) {
  return (
      <div className="inv-strip" aria-label={label}>
        {items.map((it) => (
            <button type="button" className="inv-item" key={it.label} onClick={it.onClick} aria-label={it.label + ": " + it.value + " · " + it.hint} title={it.hint}>
              <span className="ik"><Icon name={it.icon} size={13} className="faint" />{it.label}<Icon name="arrow-right" size={12} className="inv-go" /></span>
              <span className="iv">{it.value}</span>
            </button>
        ))}
      </div>
  );
}

/* DashSection — a titled dashboard region; `count` shows next to the title,
   `moreLabel` + `onMore` add the "View all" link. */
function DashSection({ icon, title, count, moreLabel, onMore, label, children }) {
  return (
      <section className="dash-section" aria-label={label || title}>
        <div className="dash-h">
          <Icon name={icon} size={15} />
          <span className="t">{title}</span>
          {count !== undefined && <span className="count">{count}</span>}
          {onMore && <LinkButton onClick={onMore}>{moreLabel || "View all"}</LinkButton>}
        </div>
        {children}
      </section>
  );
}

/* ProblemRow — one actionable problem; the whole row navigates.
   sev: "danger" | "warn" */
function ProblemRow({ icon, sev, title, detail, tag, onClick }) {
  return (
      <button className="prob-row" onClick={onClick}>
        <span className={"prob-ic " + sev}><Icon name={icon} size={16} /></span>
        <span className="prob-main">
          <span className="nm">{title}</span>
          <span className="dt">{detail}</span>
        </span>
        <span className={"prob-tag " + sev}>{tag}</span>
        <Icon name="chevron-right" size={16} className="faint" />
      </button>
  );
}

/* MaintOpportunity — an available maintenance action (not a problem).
   tone: "info" | "neutral"; actions: the row's Button. */
function MaintOpportunity({ icon, tone = "neutral", title, detail, actions }) {
  return (
      <div className="maint-opp">
        <span className={"mo-ic " + tone}><Icon name={icon} size={16} /></span>
        <span className="mo-main">
          <span className="nm">{title}</span>
          <span className="dt">{detail}</span>
        </span>
        {actions}
      </div>
  );
}

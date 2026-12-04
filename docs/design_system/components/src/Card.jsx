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
function Card({ title, icon, actions, meta, children, padded = true, compact = false, clip = true, as = "div",
                headingLevel, label, labelledBy, titleId, className, style }) {
  const T = as;
  const H = headingLevel ? "h" + Math.min(6, Math.max(1, headingLevel)) : "span";
  return (
      <T className={"card" + (clip ? " clip" : "") + (className ? " " + className : "")} aria-label={label} aria-labelledby={labelledBy} style={style}>
        {title ? (
            <div className="card-h">
              {icon ? <span className="ico"><Icon name={icon} size={16} /></span> : null}
              <H className="t" id={titleId}>{title}</H>
              {meta != null ? <span className="right subtle meta">{meta}</span> : null}
              {actions ? <span className="right">{actions}</span> : null}
            </div>
        ) : null}
        {padded ? <div className={"card-b" + (compact ? " compact" : "")}>{children}</div> : children}
      </T>
  );
}

/* CardNote — the muted info line under a settings table (`.card-b.scope`).
   <CardNote>Tokens are stored as cluster secrets…</CardNote> */
function CardNote({ icon = "info", children, style }) {
  return (
      <div className="card-b scope" style={style}>
        <Icon name={icon} size={14} />
        <span>{children}</span>
      </div>
  );
}

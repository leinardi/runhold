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
function TableWrap({ children, style, className }) {
  return <div className={"tbl-wrap" + (className ? " " + className : "")} style={style}>{children}</div>;
}

/* Table — columns + rows; the consumer provides data and cell content.
   <Table flip columns={[{ key: "when", label: "When" }, { key: "dur", label: "Duration", num: true }]} rows={runs} /> */
function Table({ columns, rows = [], groups, selected = [], onRowClick, onSort, flip = false, label, fixed = false, wrap = false,
                 wrapStyle, className, style, rowProps, after }) {
  const cls = "tbl" + (flip ? " flip" : "") + (className ? " " + className : "");
  const tStyle = fixed ? Object.assign({ tableLayout: "fixed" }, style) : style;
  const head = (
      <thead><tr>{columns.map((c, j) => {
        const hp = c.headProps || {};
        const st = c.width ? Object.assign({ width: c.width }, hp.style) : hp.style;
        const text = c.head !== undefined ? c.head : c.label;
        if (c.sort) {
          // Sortable header (`.sortable` + `.th-sort`, tables.css): ascending → descending → off.
          const on = c.sort === "ascending" || c.sort === "descending";
          return (
              <th key={c.key != null ? c.key : j} className={"sortable" + (c.num ? " num" : "")} aria-sort={c.sort} style={st}>
                <button type="button" className="th-sort" onClick={onSort ? () => onSort(c) : undefined}
                        title={on ? "Sorted " + c.sort + " — click to " + (c.sort === "ascending" ? "reverse" : "clear") : "Sort by " + text}>
                  {text}
                  <Icon name={on ? (c.sort === "ascending" ? "arrow-up" : "arrow-down") : "arrow-up-down"} size={12} />
                </button>
              </th>
          );
        }
        return <th key={c.key != null ? c.key : j} {...hp} className={c.num ? "num" : hp.className} style={st}>{text}</th>;
      })}</tr></thead>
  );
  const row = (r, i) => {
    const rp = rowProps ? rowProps(r, i) || {} : {};
    const id = r && r.id !== undefined ? r.id : i;
    const rc = [rp.className, onRowClick ? "rowlink" : "", selected.includes(id) ? "sel" : ""].filter(Boolean).join(" ");
    const { key: rk, ...rpRest } = rp;
    return (
        <React.Fragment key={rk != null ? rk : id}>
          <tr {...rpRest} className={rc || undefined} onClick={onRowClick ? () => onRowClick(r) : rp.onClick}>
            {columns.map((c, j) => {
              const cp = c.cellProps ? c.cellProps(r, i) || {} : {};
              const content = c.render ? c.render(r, i) : r[c.key];
              if (c.rowHeader) return <th key={c.key != null ? c.key : j} scope="row" {...cp}>{content}</th>;
              return <td key={c.key != null ? c.key : j} data-label={typeof c.label === "string" ? c.label : undefined} {...cp}
                         className={c.num ? "num" + (cp.className ? " " + cp.className : "") : cp.className}>{content}</td>;
            })}
          </tr>
          {after ? after(r, i) : null}
        </React.Fragment>
    );
  };
  const bodies = groups
      ? groups.map((g, gi) => <tbody key={g.key != null ? g.key : gi}><tr><th colSpan={columns.length} scope="rowgroup" {...(g.headProps || {})}>{g.label}</th></tr>{(g.rows || []).map(row)}</tbody>)
      : <tbody>{rows.map(row)}</tbody>;
  const table = <table className={cls} aria-label={label} style={tStyle}>{head}{bodies}</table>;
  return wrap ? <TableWrap style={wrapStyle}>{table}</TableWrap> : table;
}

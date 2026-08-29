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
const { useState: _useStateRes } = React;

const RES_TABS = [
  { id: "networks", label: "Networks", icon: "network" },
  { id: "volumes", label: "Volumes", icon: "hard-drive" },
  { id: "configs", label: "Configs", icon: "file-cog" },
  { id: "secrets", label: "Secrets", icon: "key-round" },
  { id: "images", label: "Images", icon: "layers" }
];

/* Three states, not two. `safe` and `in-use` are decided answers; `unknown` means the consumer
   inventory needed to decide was stale, incomplete, or from an offline or degraded agent. It must
   never be rendered as either of the other two — showing it as "safe" is precisely the falsely-safe
   answer the consumer model exists to prevent. Pass `state` as "safe" | "in-use" | "unknown". */
function SafeCell({ state }) {
  if (state === "safe") {
    return <span className="safe yes"><Icon name="check" size={13} />Safe to remove</span>;
  }
  if (state === "in-use") {
    return <span className="safe no"><Icon name="lock" size={13} />In use</span>;
  }
  return <span className="safe unknown"><Icon name="circle-help" size={13} />Unknown</span>;
}

function Bool({ v }) {
  return <span className="subtle">{v ? "Yes" : "No"}</span>;
}

/* Observation + actions stay together (resources.md). Inspect and Show consumers
   are always available; Remove is gated on “safe to remove” and routes through
   the dangerous-action preflight. */
function ResActions({ removable, onRemove }) {
  return (
      <div className="qa" role="toolbar" aria-label="Resource actions">
        <button className="iconact" title="Inspect" aria-label="Inspect"><Icon name="file-json" size={15} /></button>
        <button className="iconact" title="Show consumers" aria-label="Show consumers"><Icon name="share-2" size={15} /></button>
        {removable
            ? <button className="iconact" title="Remove" aria-label="Remove" onClick={onRemove}><Icon name="trash-2" size={15} /></button>
            : <BlockedBtn className="iconact" icon="trash-2" iconSize={15} ariaLabel="Remove" reason="In use — removal blocked" />}
      </div>
  );
}

function Resources({ data, onPreflight }) {
  const [tab, setTab] = _useStateRes("networks");
  const [q, setQ] = _useStateRes("");
  const [safeOnly, setSafeOnly] = _useStateRes(false);
  // Sortable headers (review 4.2): unsorted → asc → desc → unsorted.
  const [sort, setSort] = _useStateRes({ key: null, dir: 1 });
  const onSort = (k) => setSort((s) => s.key !== k ? { key: k, dir: 1 } : s.dir === 1 ? { key: k, dir: -1 } : { key: null, dir: 1 });
  const r = data.resources;

  const ql = q.trim().toLowerCase();
  const nameOf = (x) => x.name || x.ref || "";
  const isRemovable = (t, x) =>
      t === "volumes" ? (x.reclaim && !x.protected) : (t === "images" ? false : !!x.removable);
  const filterRows = (t, arr) => arr.filter((x) =>
      (!ql || (nameOf(x) + " " + (x.driver || "") + " " + (x.scope || "") + " " + (x.platform || "") + " " + (x.policy || "")).toLowerCase().includes(ql))
      && (!safeOnly || isRemovable(t, x)));

  const rows = sortRows(filterRows(tab, r[tab]), sort);
  const isEmpty = rows.length === 0;
  const supportsSafe = tab !== "images";
  const changeTab = (id) => {
    setTab(id);
    setSafeOnly(false);
    setSort({ key: null, dir: 1 });
  };
  const clearAll = () => {
    setQ("");
    setSafeOnly(false);
  };

  return (
      <div>
        <div className="page-head">
          <div><h1>Resources</h1>
            <div className="sub">Networks, volumes, configs, secrets, and images · observation and actions together</div>
          </div>
        </div>

        <div className="tabs scroll-x" style={{ marginBottom: "var(--space-3-5)" }}>
          {RES_TABS.map((t) => (
              <button key={t.id} className={"tab" + (tab === t.id ? " active" : "")} onClick={() => changeTab(t.id)}>
                <Icon name={t.icon} size={15} />{t.label}<span className="faint mono"
                                                               style={{ marginLeft: "var(--space-0-5)" }}>{r[t.id].length}</span>
              </button>
          ))}
        </div>

        <div className="filterbar" role="group" aria-label={"Filter " + tab}>
          <SearchInput value={q} onChange={setQ} placeholder={"Filter " + tab + " by name…"} />
          {supportsSafe && (
              <button className={"chip" + (safeOnly ? " on" : "")} aria-pressed={safeOnly} onClick={() => setSafeOnly((v) => !v)}>
                <Icon name="check" size={13} />Safe to remove
                <span className="n">{r[tab].filter((x) => isRemovable(tab, x)).length}</span>
              </button>
          )}
          <span className="fb-count">{rows.length} of {r[tab].length}</span>
        </div>

        {isEmpty ? (
            <Empty icon="filter-x" title={"No " + tab + " match this filter."} cta="Clear filters" onCta={clearAll} />
        ) : (
            <div className="card" style={{ overflow: "hidden" }}>
              <div className="tbl-wrap">
                {tab === "networks" && (
                    <table className="tbl flip">
                      <thead>
                      <tr><SortTh label="Name" k="name" sort={sort} onSort={onSort} /><SortTh label="Driver" k="driver" sort={sort} onSort={onSort} />
                        <th>Scope</th>
                        <th>Attachable</th>
                        <th>Internal</th>
                        <SortTh label="Used by" k="usedBy" num sort={sort} onSort={onSort} />
                        <th>Safe to remove?</th>
                        <th className="col-actions" style={{ width: 132 }}>Actions</th>
                      </tr>
                      </thead>
                      <tbody>{rows.map((n) => (
                          <tr key={n.name}>
                            <th scope="row" className="rowhead">{n.name}</th>
                            <td data-label="Driver" className="subtle">{n.driver}</td>
                            <td data-label="Scope" className="subtle">{n.scope}</td>
                            <td data-label="Attachable"><Bool v={n.attachable} /></td>
                            <td data-label="Internal"><Bool v={n.internal} /></td>
                            <td data-label="Used by" className="num">{n.usedBy}</td>
                            <td data-label="Safe to remove?"><SafeCell state={n.removable ? "safe" : "in-use"} /></td>
                            <td className="col-actions"><ResActions removable={n.removable}
                                                                    onRemove={() => onPreflight({ kind: "network", name: n.name })} /></td>
                          </tr>
                      ))}</tbody>
                    </table>
                )}
                {tab === "volumes" && (
                    <table className="tbl flip">
                      <thead>
                      <tr><SortTh label="Name" k="name" sort={sort} onSort={onSort} />
                        <th>Driver</th>
                        <th>Mountpoint</th>
                        <SortTh label="Used by" k="usedBy" num sort={sort} onSort={onSort} />
                        <th>Last seen used</th>
                        <th>Protected?</th>
                        <th>Reclaim candidate?</th>
                        <th className="col-actions" style={{ width: 132 }}>Actions</th>
                      </tr>
                      </thead>
                      <tbody>{rows.map((v) => (
                          <tr key={v.name}>
                            <th scope="row" className="rowhead">{v.name}</th>
                            <td data-label="Driver" className="subtle">{v.driver}</td>
                            <td data-label="Mountpoint" className="subtle mono" style={{ fontSize: "var(--text-caption)" }}>{v.mountpoint || "—"}</td>
                            <td data-label="Used by" className="num">{v.usedBy}</td>
                            <td data-label="Last seen used" className="subtle mono" style={{ fontSize: "var(--text-caption)" }}>{v.lastUsed}</td>
                            <td data-label="Protected?">{v.protected ? <span className="safe no"><Icon name="shield" size={13} />Protected</span> :
                                <span className="subtle">—</span>}</td>
                            <td data-label="Reclaim candidate?">{v.reclaim ?
                                <span className="ubadge u-avail"><Icon name="trash-2" size={12} />candidate</span> :
                                <span className="subtle">—</span>}</td>
                            <td className="col-actions"><ResActions removable={v.reclaim && !v.protected}
                                                                    onRemove={() => onPreflight({ kind: "volume", name: v.name })} /></td>
                          </tr>
                      ))}</tbody>
                    </table>
                )}
                {tab === "configs" && (
                    <table className="tbl flip">
                      <thead>
                      <tr><SortTh label="Name" k="name" sort={sort} onSort={onSort} />
                        <th>Created</th>
                        <SortTh label="Used by services" k="usedBy" num sort={sort} onSort={onSort} />
                        <th>Labels</th>
                        <th>Safe to remove?</th>
                        <th className="col-actions" style={{ width: 132 }}>Actions</th>
                      </tr>
                      </thead>
                      <tbody>{rows.map((c) => (
                          <tr key={c.name}>
                            <th scope="row" className="rowhead">{c.name}</th>
                            <td data-label="Created" className="subtle">{c.created}</td>
                            <td data-label="Used by services" className="num">{c.usedBy}</td>
                            <td data-label="Labels">{c.labels && c.labels.length ? c.labels.map((l) => <span key={l}
                                                                                                             className="label-chip mono">{l}</span>) :
                                <span className="subtle">—</span>}</td>
                            <td data-label="Safe to remove?"><SafeCell state={c.removable ? "safe" : "in-use"} /></td>
                            <td className="col-actions"><ResActions removable={c.removable}
                                                                    onRemove={() => onPreflight({ kind: "config", name: c.name })} /></td>
                          </tr>
                      ))}</tbody>
                    </table>
                )}
                {tab === "secrets" && (
                    <React.Fragment>
                      <div className="res-note"><Icon name="eye-off" size={14} />Metadata only — secret values are never shown.</div>
                      <table className="tbl flip">
                        <thead>
                        <tr><SortTh label="Name" k="name" sort={sort} onSort={onSort} />
                          <th>Created</th>
                          <SortTh label="Used by services" k="usedBy" num sort={sort} onSort={onSort} />
                          <th>Labels</th>
                          <th>Safe to remove?</th>
                          <th className="col-actions" style={{ width: 132 }}>Actions</th>
                        </tr>
                        </thead>
                        <tbody>{rows.map((s) => (
                            <tr key={s.name}>
                              <th scope="row" className="rowhead">{s.name}</th>
                              <td data-label="Created" className="subtle">{s.created}</td>
                              <td data-label="Used by services" className="num">{s.usedBy}</td>
                              <td data-label="Labels"><span className="subtle">—</span></td>
                              <td data-label="Safe to remove?"><SafeCell state={s.removable ? "safe" : "in-use"} /></td>
                              <td className="col-actions"><ResActions removable={s.removable}
                                                                      onRemove={() => onPreflight({ kind: "secret", name: s.name })} /></td>
                            </tr>
                        ))}</tbody>
                      </table>
                    </React.Fragment>
                )}
                {tab === "images" && (
                    <table className="tbl flip">
                      <thead>
                      <tr><SortTh label="Reference" k="ref" sort={sort} onSort={onSort} />
                        <th>Digest</th>
                        <th>Platform</th>
                        <SortTh label="Size" k="size" num sort={sort} onSort={onSort} /><SortTh label="Used by" k="usedBy" num sort={sort}
                                                                                                onSort={onSort} />
                        <th>Policy</th>
                        <th>Update</th>
                      </tr>
                      </thead>
                      <tbody>{rows.map((im) => (
                          <tr key={im.ref}>
                            <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)" }}>{im.ref}</th>
                            <td data-label="Digest" className="mono subtle" style={{ fontSize: "var(--text-caption)" }}>{fmtDigest(im.digest)}</td>
                            <td data-label="Platform" className="subtle mono" style={{ fontSize: "var(--text-caption)" }}>{im.platform || "—"}</td>
                            <td data-label="Size" className="num">{im.size}</td>
                            <td data-label="Used by" className="num">{im.usedBy}</td>
                            <td data-label="Policy" className="subtle">{im.policy || "—"}</td>
                            <td data-label="Update"><UpdateBadge update={im.update} from={im.from} to={im.to} /></td>
                          </tr>
                      ))}</tbody>
                    </table>
                )}
              </div>
            </div>
        )}
      </div>
  );
}

Object.assign(window, { Resources });

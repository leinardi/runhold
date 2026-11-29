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
const { useState: _useStateRes, useEffect: _useEffectRes } = React;

// A failure class in words, as the Failure chip reads it; a class this prototype does not know reads
// verbatim.
const FAILURE_LABEL = {
  auth: "Auth failed", forbidden: "Forbidden", not_found: "Not found", rate_limited: "Rate limited",
  tls: "TLS error", manifest_mismatch: "Manifest mismatch", transport: "Unreachable",
  no_credential: "No credential",
};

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
   are the same pair on every tab — both open the runtime panel in resource mode (Consumers |
   Inspect), both read-only; Remove is gated on “safe to remove” and routes
   through the dangerous-action preflight. */
function ResActions({ removable, onRemove, onOpen, label, safety, consumers }) {
  /* A decided "in use" blocks here and names the consumers: a preflight could only say no.
     "Unknown" means the evidence never arrived, so Remove opens the preflight, whose verdict
     says why it refuses (resources.md). */
  const names = consumers || [];
  const shown = names.slice(0, 3).join(", ") + (names.length > 3 ? " +" + (names.length - 3) + " more" : "");
  const blockedReason = names.length ? "In use by " + shown + " — removal blocked" : "In use — removal blocked";
  const canRemove = removable || safety === "unknown";
  return (
      <div className="qa" role="toolbar" aria-label={"Actions for " + label}>
        <button className="iconact" title="Inspect" aria-label="Inspect" onClick={() => onOpen("inspect")}><Icon name="file-json"
                                                                                                                           size={15} /></button>
        <button className="iconact" title="Show consumers" aria-label="Show consumers" onClick={() => onOpen("consumers")}><Icon name="share-2"
                                                                                                                                 size={15} /></button>
        {canRemove
            ? <button className="iconact" title="Remove" aria-label="Remove" onClick={onRemove}><Icon name="trash-2" size={15} /></button>
            : <BlockedBtn className="iconact" icon="trash-2" iconSize={15} ariaLabel="Remove" reason={blockedReason} />}
      </div>
  );
}

/* Per-image update re-check. A check is monitor-only — it reads the registry and
   mutates nothing — so it needs no confirmation; progress is INLINE on the
   button (states.md: idle → checking… → done ✓), never a modal. A failed check
   returns to idle so it can be retried, and reports why via toast. */
function CheckBtn({ state, onClick, title }) {
  if (state === "running") {
    return <button className="iconact is-running" disabled aria-live="polite" title="Checking registry…" aria-label="Checking registry"><Icon
        name="loader" size={15} className="m-spin" /></button>;
  }
  if (state === "done") {
    return <button className="iconact is-done" disabled title="Check complete" aria-label="Check complete"><Icon name="check" size={15} /></button>;
  }
  return <button className="iconact" onClick={onClick} title={title} aria-label="Re-check for updates"><Icon name="refresh-cw" size={15} /></button>;
}

/* Remote digest cell — the evidence behind the Update verdict. Same-as-running
   is deliberately quiet; a differing digest carries the warn tone the forensics
   vocabulary uses (forensics.css .hash.diff), and “no answer” (policy skipped
   the check, or it failed) reads as absent rather than as “same”. */
/* The last check's age as a <time>, "failed " before it when the check failed;
   "not checked" has no time to give. */
function CheckAge({ text }) {
  if (!text) return "—";
  const failed = text.startsWith("failed ");
  const age = failed ? text.slice("failed ".length) : text;
  if (!/ago$|^just now$/.test(age)) return text;
  return <React.Fragment>{failed && "failed "}<RelTime rel={age} /></React.Fragment>;
}

function RemoteDigest({ im }) {
  const none = !im.remote || im.remote === "—";
  if (none) {
    return <span className="dg none" title={im.checkError ? "No answer — " + im.checkError : im.checkNote || "Not resolved"}>—</span>;
  }
  const diff = fmtDigest(im.remote) !== fmtDigest(im.running);
  return (
      <span className={"dg" + (diff ? " diff" : "")}
            title={diff ? "Registry resolves this reference to a different digest — a refresh would move to it." : "Registry resolves to the digest already running."}>
      {diff ? fmtDigest(im.remote) : "same"}
    </span>
  );
}

function Resources({ data, onPreflight, onToast, onNav, onOpenResource }) {
  const [tab, setTab] = _useStateRes("networks");
  const [q, setQ] = _useStateRes("");
  const [safeOnly, setSafeOnly] = _useStateRes(false);
  const [failedOnly, setFailedOnly] = _useStateRes(false);
  // Re-check state machine + the per-row result it writes back.
  const [checks, setChecks] = _useStateRes({});
  const [rechecked, setRechecked] = _useStateRes({});
  // Sortable headers (review 4.2): unsorted → asc → desc → unsorted.
  const [sort, setSort] = _useStateRes({ key: null, dir: 1 });
  const onSort = (k) => setSort((s) => s.key !== k ? { key: k, dir: 1 } : s.dir === 1 ? { key: k, dir: -1 } : { key: null, dir: 1 });
  const r = data.resources;

  /* The images table is the first Resources table wide enough to overflow, so the
     pinned-Actions edge shadow must be re-evaluated when the tab changes (App's
     scan only re-runs per view). One post-commit resize tick is all the existing
     handler needs — without it the pinned column clips digits with no affordance. */
  _useEffectRes(() => {
    const raf = requestAnimationFrame(() => window.dispatchEvent(new Event("resize")));
    return () => cancelAnimationFrame(raf);
  }, [tab, q, safeOnly, failedOnly]);

  const runCheck = (im) => {
    if (checks[im.ref]) return;
    setChecks((s) => ({ ...s, [im.ref]: "running" }));
    setTimeout(() => {
      const failed = !!im.failureClass;
      setRechecked((s) => ({
        ...s, [im.ref]: failed
            ? { lastChecked: "failed just now", checkedAgo: 0 }
            : { lastChecked: "just now", checkedAgo: 0, checkNote: null, remote: im.remote && im.remote !== "—" ? im.remote : im.running }
      }));
      if (failed) {
        setChecks((s) => {
          const n = { ...s };
          delete n[im.ref];
          return n;
        });
        onToast && onToast({
          kind: "danger", icon: "lock", title: "Check failed for " + im.ref,
          msg: (im.checkError || "Registry authentication failed") + " — Runhold can’t see whether an update exists.",
          actions: onNav ? [{ label: "Registry settings", icon: "arrow-up-right", onClick: () => onNav("settings") }] : undefined
        });
      } else {
        setChecks((s) => ({ ...s, [im.ref]: "done" }));
        setTimeout(() => setChecks((s) => {
          const n = { ...s };
          delete n[im.ref];
          return n;
        }), 2600);
      }
    }, 1100);
  };

  const open = (kind, obj) => (mode) => onOpenResource && onOpenResource(kind, obj, mode);

  const ql = q.trim().toLowerCase();
  const nameOf = (x) => x.name || x.ref || "";
  /* A volume counts as safe when nothing uses it (resources.md), protected or not: the protect
     label blocks inside the remove preflight, not here. */
  const isRemovable = (t, x) =>
      t === "volumes" ? x.usedBy === 0 : (t === "images" ? false : !!x.removable);
  const filterRows = (t, arr) => arr.filter((x) =>
      (!ql || (nameOf(x) + " " + (x.driver || "") + " " + (x.scope || "") + " " + (x.registry || "") + " " + (x.platform || "") + " " + (x.policy || "")).toLowerCase().includes(ql))
      && (!safeOnly || isRemovable(t, x))
      && (!failedOnly || t !== "images" || !!x.failureClass));

  // Re-check results are merged before filter + sort so “Last checked” sorts on
  // what the row actually shows.
  const source = tab === "images" ? r.images.map((im) => ({ ...im, ...(rechecked[im.ref] || {}) })) : r[tab];
  const rows = sortRows(filterRows(tab, source), sort);
  const isEmpty = rows.length === 0;
  const supportsSafe = tab !== "images";
  const failedCount = r.images.filter((im) => !!im.failureClass).length;
  const changeTab = (id) => {
    setTab(id);
    setSafeOnly(false);
    setFailedOnly(false);
    setSort({ key: null, dir: 1 });
  };
  const clearAll = () => {
    setQ("");
    setSafeOnly(false);
    setFailedOnly(false);
  };

  // Narrowing only; drives both Clear filters and which empty state an empty tab shows.
  const dirty = q !== "" || safeOnly || failedOnly;

  return (
      <div>
        <div className="page-head">
          <div><h1>Resources</h1>
            <div className="sub">Networks, volumes, configs, secrets, and images · observation and actions together</div>
          </div>
        </div>

        <div className="tabs scroll-x" role="tablist" aria-label="Resource types" style={{ marginBottom: "var(--space-3-5)" }}>
          {RES_TABS.map((t) => (
              <button key={t.id} type="button" role="tab" aria-selected={tab === t.id}
                      className={"tab" + (tab === t.id ? " active" : "")} onClick={() => changeTab(t.id)}>
                <Icon name={t.icon} size={15} />{t.label}<span className="faint mono"
                                                               style={{ marginLeft: "var(--space-0-5)" }}>{r[t.id].length}</span>
              </button>
          ))}
        </div>

        <FilterBar label={"Filter " + tab} shown={rows.length} total={r[tab].length}
                   dirty={dirty} onClear={clearAll}>
          <SearchInput value={q} onChange={setQ} placeholder={"Filter " + tab + " by name…"} />
          {/* Independent boolean narrowing — these are not one axis, so they stay
            loose .chip toggles rather than a segmented group. */}
          {supportsSafe && (
              <button className={"chip" + (safeOnly ? " on" : "")} aria-pressed={safeOnly} onClick={() => setSafeOnly((v) => !v)}>
                <Icon name="check" size={13} />Safe to remove
                <span className="n">{r[tab].filter((x) => isRemovable(tab, x)).length}</span>
              </button>
          )}
          {/* Check failures are a state of the update check, not a parallel column:
            the Update badge names them per row, and this chip is how you find
            them immediately across a long list (review 4.2 filter pattern). */}
          {tab === "images" && failedCount > 0 && (
              <button className={"chip" + (failedOnly ? " on" : "")} aria-pressed={failedOnly} onClick={() => setFailedOnly((v) => !v)}>
                <Icon name="lock" size={13} />Check failed
                <span className="n">{failedCount}</span>
              </button>
          )}
        </FilterBar>

        {isEmpty ? (
            dirty
                ? <Empty icon="filter-x" title={"No " + tab + " match this filter."} cta="Clear filters" onCta={clearAll} />
                : tab === "images"
                    ? <Empty icon="layers" title="No tracked images yet."
                             body="Images appear here once services or containers are discovered and image checks run." />
                    : <Empty icon={(RES_TABS.find((t) => t.id === tab) || {}).icon} title={"No " + tab + " reported."} />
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
                            <td data-label="Used by" className="num">{n.usedBy == null ? <span className="subtle">—</span> : n.usedBy}</td>
                            <td data-label="Safe to remove?"><SafeCell state={n.safety} /></td>
                            <td className="col-actions"><ResActions label={n.name} safety={n.safety} consumers={data.consumersOf("network", n.name).map((x) => x.w.id)} removable={n.removable}
                                                                    onOpen={open("network", n)}
                                                                    onRemove={() => onPreflight({ kind: "network", name: n.name, unknown: n.safety === "unknown" })} /></td>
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
                            <td data-label="Last seen used" className="subtle mono" style={{ fontSize: "var(--text-caption)" }}><RelTime rel={v.lastUsed} /></td>
                            <td data-label="Protected?">{v.protected ? <span className="safe no"><Icon name="shield" size={13} />Protected</span> :
                                <span className="subtle">—</span>}</td>
                            <td data-label="Reclaim candidate?">{v.reclaim ?
                                <span className="ubadge u-avail"><Icon name="trash-2" size={12} />candidate</span> :
                                <span className="subtle">—</span>}</td>
                            <td className="col-actions"><ResActions label={v.name} safety={v.safety} consumers={data.consumersOf("volume", v.name).map((x) => x.w.id)} removable={v.reclaim || v.protectedRemovable}
                                                                    onOpen={open("volume", v)}
                                                                    onRemove={() => onPreflight({
                                                                      kind: "volume",
                                                                      name: v.name,
                                                                      protected: v.protected
                                                                    })} /></td>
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
                            <td data-label="Safe to remove?"><SafeCell state={c.safety} /></td>
                            <td className="col-actions"><ResActions label={c.name} safety={c.safety} consumers={data.consumersOf("config", c.name).map((x) => x.w.id)} removable={c.removable}
                                                                    onOpen={open("config", c)}
                                                                    onRemove={() => onPreflight({ kind: "config", name: c.name, unknown: c.safety === "unknown" })} /></td>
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
                              <td data-label="Used by services" className="num">{s.usedBy == null ? <span className="subtle">?</span> : s.usedBy}</td>
                              <td data-label="Labels">{s.labels && s.labels.length ? s.labels.map((l) => <span key={l}
                                                                                                               className="label-chip mono">{l}</span>) :
                                  <span className="subtle">—</span>}</td>
                              <td data-label="Safe to remove?"><SafeCell state={s.safety} /></td>
                              <td className="col-actions"><ResActions label={s.name} safety={s.safety} consumers={data.consumersOf("secret", s.name).map((x) => x.w.id)} removable={s.removable}
                                                                      onOpen={open("secret", s)}
                                                                      onRemove={() => onPreflight({ kind: "secret", name: s.name, unknown: s.safety === "unknown" })} /></td>
                            </tr>
                        ))}</tbody>
                      </table>
                    </React.Fragment>
                )}
                {/* Column order follows how the page is read: identity (reference,
            registry) → verdict (update, last checked — a verdict without its
            freshness is unqualified) → evidence (running → remote digest, left
            to right like the forensics diff) → governance and blast radius
            (policy, used by) → inert metadata (size, platform) → actions. */}
                {/* Column order is the product contract in ui/resources.md: identity
            (reference, registry) → verdict (update state, release) → weight and
            failure (size, failure) → governance (policy source) → evidence
            (running → remote digest, left to right like the forensics diff) →
            freshness (last checked) → blast radius (used by) → actions.
            Release and Update state stay separate columns on purpose: the update
            state says whether the tag already running has moved, the release
            state whether a newer version exists behind a different tag, and only
            the first is something Runhold can act on. */}
                {tab === "images" && (
                    <React.Fragment>
                      <div className="res-note"><Icon name="eye" size={14} />Checks are monitor-only — re-checking reads the registry and never
                        changes what is running.
                      </div>
                      <table className="tbl flip imgtbl">
                        <thead>
                        <tr><SortTh label="Reference" k="ref" sort={sort} onSort={onSort} /><SortTh label="Registry" k="registry" sort={sort}
                                                                                                    onSort={onSort} />
                          <SortTh label="Update state" k="update" sort={sort} onSort={onSort} />
                          <SortTh label="Release" k="releaseStatus" sort={sort} onSort={onSort} />
                          <SortTh label="Size" k="size" num sort={sort} onSort={onSort} />
                          <SortTh label="Failure" k="failureClass" sort={sort} onSort={onSort} />
                          <SortTh label="Policy source" k="policySource" sort={sort} onSort={onSort} />
                          {/* A digest is a hash: its order means nothing, so the two digest columns do not sort. */}
                          <th>Running digest</th>
                          <th>Remote digest</th>
                          <SortTh label="Last checked" k="checkedAgo" sort={sort} onSort={onSort} /><SortTh label="Used by" k="usedBy" num sort={sort}
                                                                                                            onSort={onSort} />
                          <th className="col-actions" style={{ width: 132 }}>Actions</th>
                        </tr>
                        </thead>
                        <tbody>{rows.map((im) => (
                            <tr key={im.ref}>
                              {/* Platform is surfaced through the multi-arch row expansion (resources.md § Images), not printed beside the reference. */}
                              <th scope="row" className="rowhead mono" style={{ fontSize: "var(--text-sm)", overflowWrap: "anywhere" }}>{im.ref}</th>
                              <td data-label="Registry" className="subtle mono" style={{ fontSize: "var(--text-caption)" }}>{im.registry || "—"}</td>
                              <td data-label="Update state"><UpdateBadge update={im.update} from={im.from} to={im.to} /></td>
                              <td data-label="Release"><ReleasePill release={im.release} /></td>
                              <td data-label="Size" className="num">{im.size}</td>
                              {/* The failure CLASS, not a second verdict: the Update badge already
                            names the state, this says which kind of registry answer produced
                            it, and the "Check failed" chip is how you find them across a long
                            list. */}
                              <td data-label="Failure">{im.failureClass
                                  ?
                                  <span className="failure-chip mono" title={(im.release && im.release.failureDetail) || im.checkError || undefined}>
                                    {FAILURE_LABEL[im.failureClass] || im.failureClass}</span>
                                  : <span className="subtle">—</span>}</td>
                              <td data-label="Policy source" className="subtle">{im.policySource || "—"}</td>
                              <td data-label="Running digest"><span className="dg">{fmtDigest(im.running)}</span></td>
                              <td data-label="Remote digest"><RemoteDigest im={im} /></td>
                              <td data-label="Last checked">
                                {checks[im.ref] === "running"
                                    ? <span className="lc checking" aria-live="polite"><Icon name="loader" size={12}
                                                                                             className="m-spin" />checking…</span>
                                    : <span className={"lc" + (im.checkError ? " fail" : "") + (im.checkedAgo == null ? " none" : "")}
                                            title={im.checkError || im.checkNote || undefined}><CheckAge text={im.lastChecked} /></span>}
                              </td>
                              <td data-label="Used by" className="num">{im.usedBy}</td>
                              <td className="col-actions">
                                <div className="qa" role="toolbar" aria-label={"Actions for " + im.ref}>
                                  <CheckBtn state={checks[im.ref]} onClick={() => runCheck(im)}
                                            title={im.update === "pinned" ? "Re-check for updates — policy skips this tag; a check still reports what it resolves to" : "Re-check for updates"} />
                                  <button className="iconact" title="Inspect" aria-label="Inspect"
                                          onClick={() => open("image", im)("inspect")}><Icon name="file-json" size={15} /></button>
                                  <button className="iconact" title="Show consumers" aria-label="Show consumers"
                                          onClick={() => open("image", im)("consumers")}><Icon name="share-2" size={15} /></button>
                                </div>
                              </td>
                            </tr>
                        ))}</tbody>
                      </table>
                    </React.Fragment>
                )}
              </div>
            </div>
        )}
      </div>
  );
}

Object.assign(window, { Resources });

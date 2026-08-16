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
const { useState: _useStateWl } = React;

/* Canonical quick-action set. Logs / Restart / Refresh digest inline; the rest
   (Inspect, Terminal, destructive) fold into the ⋯ overflow. Disabled with a
   reason when the workload's node agent is offline. Touch-friendly (≥44px) on
   the card footer. */
function CardActions({ w, onOpen, onLogs, onTerminal, onInspect, onRestart, onRefresh, onMore, onForceRefresh, onStop, onCopy }) {
  const blocked = !!w.stale;
  const Btn = ({ icon, label, on }) => (
      blocked
          ? <BlockedBtn className="cardact" icon={icon} iconSize={16} ariaLabel={label} reason="Agent offline — action unavailable" />
          : <button className="cardact" title={label} aria-label={label} onClick={(e) => {
            e.stopPropagation();
            on();
          }}><Icon name={icon} size={16} /></button>
  );
  return (
      <div className="wcard-foot" onClick={(e) => e.stopPropagation()}>
        <div className="qa" role="toolbar" aria-label={"Actions for " + w.id}>
          <Btn icon="scroll-text" label="Logs" on={() => onLogs(w)} />
          <Btn icon="rotate-cw" label="Restart" on={() => onRestart(w)} />
          <OverflowMenu label={"More actions for " + w.id} btnClass="cardact" size={16} items={[
            { icon: "file-json", label: "Inspect", onClick: () => onInspect(w) },
            {
              icon: "terminal-square",
              label: "Terminal",
              disabled: blocked,
              hint: blocked ? "Agent offline" : undefined,
              onClick: () => onTerminal && onTerminal(w)
            },
            { icon: "copy", label: "Copy workload ID", onClick: () => onCopy && onCopy(w.id, "workload ID") },
            (w.update !== "available" && w.update !== "current") && {
              icon: "refresh-cw",
              label: "Force refresh against policy",
              disabled: blocked,
              hint: blocked ? "Agent offline" : undefined,
              onClick: () => onForceRefresh && onForceRefresh(w)
            },
            (w.type === "Standalone") && {
              icon: "square",
              label: "Stop",
              disabled: blocked,
              hint: blocked ? "Agent offline" : undefined,
              onClick: () => onStop && onStop(w)
            },
            { divider: true },
            {
              icon: "trash-2",
              label: "Remove",
              danger: true,
              disabled: blocked,
              hint: blocked ? "Agent offline — disabled" : undefined,
              onClick: () => onMore(w)
            }
          ]} />
        </div>
        {w.update === "available" && (
            blocked
                ? <BlockedBtn className="btn primary sm" icon="refresh-cw" iconSize={14} label="Refresh digest"
                              reason="Agent offline — action unavailable" />
                : <button className="btn primary sm" onClick={(e) => {
                  e.stopPropagation();
                  onRefresh(w);
                }}><Icon name="refresh-cw" size={14} />Refresh digest</button>
        )}
      </div>
  );
}

function WorkloadCard({ w, onOpenWorkload, ...handlers }) {
  return (
      <div className="wcard" tabIndex={0} role="button" aria-label={"Open " + w.id}
           onClick={() => onOpenWorkload(w.id)}
           onKeyDown={(e) => {
             if (e.key === "Enter" || e.key === " ") {
               e.preventDefault();
               onOpenWorkload(w.id);
             }
           }}>
        <div className="wcard-h">
          <span className="si"><Icon name={w.type === "Standalone" ? "container" : "box"} size={17} /></span>
          <div className="wcard-id">
            <div className="nm">{w.id}</div>
            <div className="faint mono sub">{w.replicas[0]}/{w.replicas[1]} · {w.cpu ? (w.cpu * 100).toFixed(1) + "% cpu" : "—"}</div>
          </div>
          <span className="typechip">{typeLabel(w.type)}</span>
        </div>

        <div className="wcard-status">
          <StatusBadge status={w.status} pulse />
          {w.stale && !(w.flags || []).includes("agent-offline") && <ConditionBadge kind="agent-offline" />}
          {(w.flags || []).map((b) => <ConditionBadge key={b} kind={b} />)}
        </div>

        <div className="wcard-fields">
          <span className="fk">Image</span>
          <span className="fv mono img">{w.image}</span>
          <span className="fk">Update</span>
          <span className="fv"><UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} /></span>
          <span className="fk">Node(s)</span>
          <span className="fv"><span className="nodechips">{w.nodes.map((n) => <span key={n} className="nodechip">{n}</span>)}</span></span>
        </div>

        <CardActions w={w} onOpen={onOpenWorkload} {...handlers} />
      </div>
  );
}

function hasActiveRollback(w) {
  const phase = w.forensics && w.forensics.rollbackPhase;
  return (w.flags || []).includes("rollback-detected") && (phase === "started" || phase === "paused");
}

function Workloads({ data, onOpenWorkload, onLogs, onTerminal, onInspect, onRestart, onRefresh, onMore, onForceRefresh, onStop, onCopy }) {
  const [filter, setFilter] = _useStateWl("all");
  const [q, setQ] = _useStateWl("");
  const counts = {
    all: data.workloads.length,
    attention: data.workloads.filter((w) => w.status === "failed" || hasActiveRollback(w)).length,
    updates: data.workloads.filter((w) => w.update === "available" || w.update === "major").length
  };
  const ql = q.trim().toLowerCase();
  const shown = data.workloads.filter((w) => {
    const byChip = filter === "all" ? true
        : filter === "attention" ? (w.status === "failed" || hasActiveRollback(w))
            : (w.update === "available" || w.update === "major");
    const byQuery = !ql || (w.id + " " + w.image + " " + w.type + " " + w.nodes.join(" ")).toLowerCase().includes(ql);
    return byChip && byQuery;
  });
  const clearAll = () => {
    setFilter("all");
    setQ("");
  };

  return (
      <div>
        <div className="page-head">
          <div>
            <h1>Workloads</h1>
            <div className="sub">Applications running across the cluster · grouped from Swarm services, Compose services, and standalone containers
            </div>
          </div>
        </div>

        <div className="filterbar" role="group" aria-label="Filter workloads">
          <SearchInput value={q} onChange={setQ} placeholder="Filter by name, image, node…" />
          {[["all", "All"], ["attention", "Needs attention"], ["updates", "Updates available"]].map(([k, lbl]) => (
              <button key={k} className={"chip" + (filter === k ? " on" : "")} aria-pressed={filter === k} onClick={() => setFilter(k)}>
                {lbl}<span className="n">{counts[k]}</span>
              </button>
          ))}
          <span className="fb-count">{shown.length} of {data.workloads.length}</span>
        </div>

        {shown.length === 0 ? (
            <Empty icon="filter-x" title="No workloads match this filter." cta="Clear filters" onCta={clearAll} />
        ) : (
            <div className="cardgrid" role="list" aria-label="Workloads">
              {shown.map((w) => (
                  <WorkloadCard key={w.id} w={w} onOpenWorkload={onOpenWorkload}
                                onLogs={onLogs} onTerminal={onTerminal} onInspect={onInspect} onRestart={onRestart} onRefresh={onRefresh}
                                onMore={onMore} onForceRefresh={onForceRefresh} onStop={onStop} onCopy={onCopy} />
              ))}
            </div>
        )}
      </div>
  );
}

Object.assign(window, { Workloads });

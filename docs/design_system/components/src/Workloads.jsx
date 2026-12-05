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
const { useState: _useStateWl } = React;

/* Canonical quick-action set. Logs / Restart / Refresh digest inline; the rest
   (Inspect, Terminal, destructive) fold into the ⋯ overflow. Disabled with a
   reason when the workload's node agent is offline. Touch-friendly (≥44px) on
   the card footer. */
function CardActions({ w, onOpen, onLogs, onTerminal, onInspect, onRestart, onRefresh, onMore, onForceRefresh, onStop, onCopy }) {
  const blocked = !!w.stale;
  /* An update or rollback in flight refuses Restart and Refresh digest here as
     the detail page does (workloads.md refresh matrix). */
  const inFlight = w.status === "updating" || w.status === "update-paused";
  /* A workload-level action needs one target (workloads.md § Per-type section rendering): a
     Compose or standalone workload's Logs, Terminal, Inspect, Restart and Remove act on its sole
     container, and with several each is acted on from its instance row. */
  const many = w.type !== "Swarm" && w.replicas && w.replicas[1] > 1;
  const manyReason = many ? "Open this from an instance in the Instances section" : undefined;
  const Btn = ({ icon, label, on, reason }) => (
      blocked || reason
          ? <BlockedBtn className="cardact" icon={icon} iconSize={16} ariaLabel={label} reason={blocked ? "Agent offline — action unavailable" : reason} />
          : <button className="cardact" title={label} aria-label={label} onClick={(e) => {
            e.stopPropagation();
            on();
          }}><Icon name={icon} size={16} /></button>
  );
  return (
      <div className="wcard-foot" onClick={(e) => e.stopPropagation()}>
        <div className="qa" role="toolbar" aria-label={"Actions for " + w.id}>
          <Btn icon="scroll-text" label="Logs" on={() => onLogs(w)} reason={manyReason} />
          <Btn icon="rotate-cw" label="Restart" on={() => onRestart(w)} reason={manyReason || (inFlight ? "Update in progress — wait for completion" : undefined)} />
          <OverflowMenu label={"More actions for " + w.id} btnClass="cardact" size={16} items={[
            {
              icon: "file-json",
              label: "Inspect",
              disabled: blocked || many,
              hint: blocked ? "Agent offline" : manyReason,
              onClick: () => onInspect(w)
            },
            {
              icon: "terminal-square",
              label: "Terminal",
              disabled: blocked || many,
              hint: blocked ? "Agent offline" : manyReason,
              onClick: () => onTerminal && onTerminal(w)
            },
            { icon: "copy", label: "Copy workload ID", onClick: () => onCopy && onCopy(w.id, "workload ID") },
            forceRefreshEligible(w) && {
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
              disabled: blocked || many,
              hint: blocked ? "Agent offline — disabled" : manyReason,
              onClick: () => onMore(w)
            }
          ]} />
        </div>
        {w.update === "available" && (
            blocked || inFlight
                ? <BlockedBtn className="btn primary sm" icon="refresh-cw" iconSize={14} label="Refresh digest"
                              reason={blocked ? "Agent offline — action unavailable" : "Update in progress — wait for completion"} />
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
            {/* Project is the unit people reason in ("is `edge` healthy?"), and a bare
                workload name doesn't carry it. Breadcrumbed onto the name line rather
                than folded into .typechip, which is shared vocabulary with container
                cards where no project exists. The group is not a breadcrumb: it
                cross-cuts projects, so it rides the status row as a tag. */}
            <div className="nm">
              {projectOf(w) && <span className="proj" title={projectOf(w)}>{projectOf(w)}<span className="psep" aria-hidden="true">/</span></span>}
              <span className="nmt">{w.id}</span>
            </div>
            {/* Replicas only. The CPU figure that used to sit here is "not
                planned" for the card (workloads.md § Progressive enrichment):
                CPU/Mem is sampled on demand from the open detail page, so on
                real data this token was a permanent —. Replicas come off the
                service spec and are always real. */}
            <div className="faint mono sub">{w.replicas[0]}/{w.replicas[1]} replicas</div>
          </div>
          <TypeChip>{typeLabel(w.type)}</TypeChip>
        </div>

        <div className="wcard-status">
          <StatusBadge status={w.status} pulse />
          {/* The runhold.group label (workloads.md § Status row): an identity of
              the workload, not a runtime reading, on the row that already wraps. */}
          {w.labels && w.labels["runhold.group"] && <span className="wcard-group" title={w.labels["runhold.group"]}>{w.labels["runhold.group"]}</span>}
          {w.stale && !(w.flags || []).includes("agent-offline") && <ConditionBadge kind="agent-offline" />}
          {(w.flags || []).map((b) => <ConditionBadge key={b} kind={b} />)}
        </div>

        <div className="wcard-fields">
          <span className="fk">Image</span>
          <span className="fv mono img">{w.image}</span>
          <span className="fk">Update</span>
          <span className="fv badge-row">
          <UpdateBadge update={w.update} from={w.major && w.major[0]} to={w.major && w.major[1]} stale={w.stale} />
            {/* The "major" update badge already names the newer tag — don't say it twice. */}
            {w.update !== "major" && <ReleaseBadge release={w.release} />}
        </span>
          <span className="fk">Node(s)</span>
          <span className="fv"><span className="nodechips">{w.nodes.map((n) => <span key={n} className="nodechip">{n}</span>)}</span></span>
        </div>

        <CardActions w={w} onOpen={onOpenWorkload} {...handlers} />
      </div>
  );
}

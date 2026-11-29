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
  // Logs and Restart address a Swarm service, or the one container a Compose or standalone workload
  // runs, which its detail page acts on; with several, each is acted on from its instance row there.
  // The agent first, then the instance, then a rollout in flight — a paused one never completes on
  // its own, so it says what has to happen to it instead.
  const offline = blocked ? "Agent offline — action unavailable" : null;
  const instanceOnly = w.type !== "Swarm" && w.replicas[1] !== 1 ? "Open this from an instance in the Instances section" : null;
  const rollbackPaused = !!(w.forensics && w.forensics.rollbackPhase === "paused");
  const hold = (verb) => w.status === "updating" ? "Update in progress — wait for completion"
      : w.status !== "update-paused" ? null
          : rollbackPaused ? "Rollback paused — resolve it before " + verb
              : "Update paused — resume or roll back the service before " + verb;
  const inFlight = hold("refreshing");
  const Btn = ({ icon, label, on, reason }) => (
      reason
          ? <BlockedBtn className="cardact" icon={icon} iconSize={16} ariaLabel={label} reason={reason} />
          : <button className="cardact" title={label} aria-label={label} onClick={(e) => {
            e.stopPropagation();
            on();
          }}><Icon name={icon} size={16} /></button>
  );
  return (
      <div className="wcard-foot" onClick={(e) => e.stopPropagation()}>
        <div className="qa" role="toolbar" aria-label={"Actions for " + w.id}>
          <Btn icon="scroll-text" label={"Logs for " + w.id} on={() => onLogs(w)} reason={offline || instanceOnly} />
          <Btn icon="rotate-cw" label={"Restart " + w.id} on={() => onRestart(w)} reason={offline || instanceOnly || hold("restarting")} />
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
              disabled: blocked,
              hint: blocked ? "Agent offline — disabled" : undefined,
              onClick: () => onMore(w)
            }
          ]} />
        </div>
        {w.update === "available" && (
            blocked || inFlight
                ? <BlockedBtn className="btn primary sm" icon="refresh-cw" iconSize={14} label="Refresh digest"
                              reason={offline || inFlight} tipEnd />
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
                cards where no project exists. Group stays off the card: it is sparse,
                opaque to Runhold, and cross-cuts projects (labels.md). */}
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
          <span className="typechip">{typeLabel(w.type)}</span>
        </div>

        <div className="wcard-status">
          <StatusBadge status={w.status} pulse />
          <HealthPill health={workloadHealth(w)} />
          {/* The runhold.group label (workloads.md § Status row), quieter than the badges beside it. */}
          {w.labels && w.labels["runhold.group"] && <span className="wcard-group">{w.labels["runhold.group"]}</span>}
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

function hasActiveRollback(w) {
  const phase = w.forensics && w.forensics.rollbackPhase;
  return (w.flags || []).includes("rollback-detected") && (phase === "started" || phase === "paused");
}

/* Quick-filter axis for this page. "Updates available" is now strictly what
   Runhold CAN apply (a same-reference digest refresh); a newer published tag is
   its own axis value, because adopting one is an IaC change, not an action
   (principles.md § 2.4). */
const WL_STATE = {
  all: () => true,
  attention: (w) => w.status === "failed" || workloadHealth(w) === "unhealthy" || hasActiveRollback(w),
  updates: (w) => w.update === "available",
  releases: (w) => hasNewRelease(w)
};

/* Attention tiers for the default order — coarse buckets, not a ranking
   (common.jsx § presentation order).

   The rule this has to satisfy: a card's position must agree with the badges
   the card visibly shows. Any entry in `flags` renders as a warn-coloured
   ConditionBadge, so a flagged workload can never sort as steady — that held a
   rollback-detected workload below eight Running ones when the rollback phase
   was no longer live. Hence a tier for standing conditions, separate from the
   live-rollback tier above it. `failed` is the most severe value in the status
   vocabulary and gets tier 0 alone. */
const WL_TIER = (w) => {
  if (w.status === "failed") return 0;
  if (hasActiveRollback(w)) return 1;
  /* Runhold cannot clear these by itself — they wait on a human. */
  if (w.status === "update-paused" || w.update === "registry-auth") return 2;
  /* Standing conditions: drift, a past rollback, unmanaged, offline agent, an unhealthy check.
     Above in-flight work because `updating` is transient and self-resolving
     while these persist until someone looks. */
  if ((w.flags || []).length || w.stale || workloadHealth(w) === "unhealthy") return 3;
  if (w.status === "updating") return 4;
  return 5;
};

/* Type is deliberately absent: it is three buckets and already a facet, and
   raw status alphabetical orders nothing — "attention first" is the useful
   version of sorting by status. CPU and memory are absent for a harder reason:
   they are sampled on demand from the open detail page, not carried per
   workload on the list payload (workloads.md § Progressive enrichment), so the
   server cannot order by them — same reason Containers has no such option. The
   card's fixture CPU figure is not evidence that it could. */
const WL_SORT = {
  attention: { label: "Attention first", tier: WL_TIER },
  name: { label: "Name A\u2013Z" },
  project: { label: "Project", key: (w) => projectOf(w) || "\uffff" },
  action: { label: "Last action", key: (w) => agoMinutes(w.lastAction) }
};

function Workloads({ data, onOpenWorkload, onLogs, onTerminal, onInspect, onRestart, onRefresh, onMore, onForceRefresh, onStop, onCopy }) {
  const [state, setState] = _useStateWl("all");
  const [type, setType] = _useStateWl("all");
  const [project, setProject] = _useStateWl("all");
  const [group, setGroup] = _useStateWl("all");
  const [q, setQ] = _useStateWl("");
  const [sort, setSort] = _useStateWl("attention");
  const all = data.workloads;

  const ql = q.trim().toLowerCase();
  const byQuery = (w) => !ql || (w.id + " " + w.image + " " + w.type + " " + (projectOf(w) || "") + " " + w.nodes.join(" ")).toLowerCase().includes(ql);
  const byType = (w) => type === "all" || w.type === type;
  const byProject = (w) => project === "all" || (project === "none" ? !projectOf(w) : projectOf(w) === project);
  /* runhold.group is a catalog label read exactly — it is opaque to Runhold, which
     never writes one (labels.md). A group can span projects and workload kinds,
     which is the point of having it, so it filters independently of both. */
  const groupOf = (w) => (w.labels && w.labels["runhold.group"]) || null;
  const byGroup = (w) => group === "all" || groupOf(w) === group;

  /* Facet counts are computed against the OTHER active filters, so a menu never
     offers a value that would return an empty list from where you stand. */
  const forState = all.filter((w) => byType(w) && byProject(w) && byGroup(w) && byQuery(w));
  const forFacets = all.filter((w) => WL_STATE[state](w) && byQuery(w));
  const count = (rows, pred) => rows.filter(pred).length;
  const stateOptions = [
    { value: "all", label: "All", n: forState.length },
    { value: "attention", label: "Needs attention", n: count(forState, WL_STATE.attention) },
    { value: "updates", label: "Updates available", n: count(forState, WL_STATE.updates) },
    { value: "releases", label: "New releases", n: count(forState, WL_STATE.releases) }
  ];
  const typeOptions = ["Swarm", "Compose", "Standalone"]
      .map((t) => ({ value: t, label: typeLabel(t), n: count(forFacets.filter(byProject).filter(byGroup), (w) => w.type === t) }))
      .filter((o) => o.n > 0);
  const projectRows = forFacets.filter(byType).filter(byGroup);
  const projectOptions = facetOptions(projectRows, projectOf)
      .concat(count(projectRows, (w) => !projectOf(w)) ? [{
        value: "none",
        label: "No project · standalone",
        n: count(projectRows, (w) => !projectOf(w))
      }] : []);
  /* Absent entirely when nothing declares a group: an empty picker filters nothing. */
  const groupOptions = facetOptions(forFacets.filter(byType).filter(byProject), groupOf);

  const shown = sortCards(all.filter((w) => WL_STATE[state](w) && byType(w) && byProject(w) && byGroup(w) && byQuery(w)), WL_SORT[sort], (w) => w.id);
  /* `dirty` covers narrowing only — Clear filters restores the full set without
     also throwing away the order the user chose. */
  const dirty = state !== "all" || type !== "all" || project !== "all" || group !== "all" || q !== "";
  const clearAll = () => {
    setState("all");
    setType("all");
    setProject("all");
    setGroup("all");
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

        <FilterBar label="Filter workloads" shown={shown.length} total={all.length} dirty={dirty} onClear={clearAll}
                   sort={<SortChip label="Sort workloads" value={sort} onChange={setSort} options={sortOptions(WL_SORT)} />}>
          <SearchInput value={q} onChange={setQ} placeholder="Filter by name, image, node…" />
          <QuickFilters label="Workload state" value={state} onChange={setState} options={stateOptions} />
          <span className="fb-sep" aria-hidden="true" />
          <FilterChip label="Type" allLabel="All types" value={type} onChange={setType} options={typeOptions} />
          <FilterChip label="Project" allLabel="All projects" value={project} onChange={setProject} options={projectOptions} />
          {groupOptions.length > 0 &&
              <FilterChip label="Group" allLabel="All groups" value={group} onChange={setGroup} options={groupOptions} />}
        </FilterBar>

        {shown.length === 0 ? (
            dirty
                ? <Empty icon="filter-x" title="No workloads match these filters." cta="Clear filters" onCta={clearAll} />
                : <Empty icon="boxes" title="No workloads yet." body="Workloads appear when services, Compose stacks, or standalone containers are running." />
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

Object.assign(window, { Workloads, hasActiveRollback });

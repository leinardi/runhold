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
  ok: { icon: "circle-check", cls: "ok", label: "OK" },
  warn: { icon: "triangle-alert", cls: "warn", label: "Partial" },
  skip: { icon: "minus-circle", cls: "muted", label: "Skipped" },
  fail: { icon: "circle-x", cls: "danger", label: "Failed" },
  would: { icon: "circle-dashed", cls: "info", label: "Would change" }
};

function RunOutcome({ outcome, label }) {
  const o = RUN_OUTCOME[outcome] || RUN_OUTCOME.ok;
  return <span className={"run-outcome " + o.cls}><Icon name={o.icon} size={13} />{label || o.label}</span>;
}

const MAINT_GROUPS = [
  {
    cat: "digest-refresh", title: "Image digest refresh jobs", icon: "git-compare",
    empty: "No digest refresh jobs configured. Create one to refresh workloads whose declared reference resolves to a new digest — same reference only, never a version upgrade."
  },
  {
    cat: "scan", title: "Image scan / monitor-only jobs", icon: "scan-search",
    empty: "No scan jobs configured. Create one to check registries on a schedule and report what it finds — a scan never changes anything."
  },
  {
    cat: "prune", title: "Prune jobs", icon: "trash-2",
    empty: "No prune jobs configured. Create one to reclaim disk from stopped containers, dangling images, and build cache. Running resources are never touched."
  }
];
const JOB_TYPE_LABEL = { "digest-refresh": "Digest refresh", scan: "Image scan", prune: "Prune" };
const JOB_TYPE_ICON = { "digest-refresh": "git-compare", scan: "scan-search", prune: "trash-2" };

/* Nodes this job targets that cannot run it — an agent that is offline, or one
   whose Docker daemon is unreachable — drives the per-row marker and the detail
   signal. The job stays runnable while ANY targeted node is online; offline
   targets are skipped and reported, never silently hidden. A scan job targets no
   node at all: it runs on the controller and never dispatches. */
function offlineTargets(m, data) {
  if (m.category === "scan") return [];
  const nodes = m.nodes || [];
  return data.nodes.filter((n) => nodes.includes(n.id) && n.agent !== "online");
}

/* The cadence the job card and the job page header can state: the API carries the
   cron and nothing about the server's maintenance.timezone, so neither names a zone. */
const cadenceOf = (m) => m.schedule.replace(/ UTC$/, "");

/* A run's at-a-glance line from its counts ("2 refreshed · 1 failed"), the same
   line Recent runs shows: the changed count, then the failed, and the skipped
   only when nothing else happened. */
function countsLine(summary) {
  const counts = {};
  (summary || "").split(" · ").forEach((part) => {
    const m = part.match(/^(\d+) (.+)$/);
    if (m) counts[m[2]] = Number(m[1]);
  });
  const parts = Object.entries(counts)
      .filter(([k, n]) => n > 0 && k !== "checked" && k !== "skipped" && k !== "failed")
      .map(([k, n]) => n + " " + k);
  if (counts.failed > 0) parts.push(counts.failed + " failed");
  if (parts.length === 0 && counts.skipped > 0) parts.push(counts.skipped + " skipped");
  return parts.join(" · ");
}

/* Per-target run results — Target · Node · Result · Detail, monospace.
   Used by the last-run section, expanded history rows, and the dry-run sheet. */
function TargetResults({ rows, more, wouldLabel }) {
  if ((!rows || rows.length === 0) && !more) return <div className="spec-empty">No per-target results recorded.</div>;
  return (
      <div className="tgt-wrap">
        <table className="tgt-tbl">
          <thead>
          <tr>
            <th>Target</th>
            <th>Node</th>
            <th>Result</th>
            <th>Detail</th>
          </tr>
          </thead>
          <tbody>
          {(rows || []).map((r, i) => (
              <tr key={i}>
                <td className="mono tg">{r.target}</td>
                <td><span className="nodechip">{r.node}</span></td>
                <td><RunOutcome outcome={r.result} label={r.result === "would" ? (wouldLabel || "Would change") : undefined} /></td>
                <td className="mono dt">{r.detail}</td>
              </tr>
          ))}
          </tbody>
        </table>
        {more && <div className="tgt-more mono">{more}</div>}
      </div>
  );
}

function MaintRow({ m, data, runState, onOpen, onRun, onDryRun }) {
  const last = m.history && m.history[0];
  const o = last && (RUN_OUTCOME[last.outcome] || RUN_OUTCOME.ok);
  const offline = offlineTargets(m, data);
  const allOffline = (m.nodes || []).length > 0 && offline.length === (m.nodes || []).length;
  const open = () => onOpen(m.id);
  // Schedule state and last-run outcome stay distinct (review 9.1): the pill is
  // the schedule state; the result line is the run's terminal outcome.
  return (
      <div className="maint-row rowlink" role="button" tabIndex={0} aria-label={"Open job " + m.name}
           onClick={open} onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          open();
        }
      }}>
        <div className="mic"><Icon name={JOB_TYPE_ICON[m.category] || "calendar-clock"} size={17} /></div>
        <div className="m-id">
          <div className="nm">{m.name}</div>
          <div className="sc">{m.cron &&
              <span className="mono" title={"Cron expression — " + cadenceOf(m)}>{m.cron} · </span>}{cadenceOf(m)}</div>
        </div>
        {m.enabled ? <Pill variant="ok">Enabled</Pill> : <Pill variant="neutral">Disabled</Pill>}
        {offline.length > 0 && (
            <span className="m-off"
                  title={offline.map((n) => n.id).join(", ") + " unreachable — " + (allOffline ? "the job cannot run" : "offline targets are skipped and reported")}>
          <Icon name="wifi-off" size={12} />{offline.length} {offline.length === 1 ? "target" : "targets"} offline
        </span>
        )}
        <div className="res" style={{ flex: 1 }}
             title={last ? ((RUN_OUTCOME[last.outcome] ? RUN_OUTCOME[last.outcome].label : last.outcome) + " · last run " + last.at + " · " + countsLine(last.summary)) : undefined}>
          {last ? (
              <React.Fragment>
                <RunOutcome outcome={last.outcome} />
                <span className="res-dt"><span className="faint">last run <RelTime abs={last.at} /> · </span>{countsLine(last.summary)}</span>
              </React.Fragment>
          ) : (
              <span className="faint">No runs yet — first run {m.next}.</span>
          )}
        </div>
        <div className="next">{m.enabled ? <React.Fragment>next <RelTime rel={m.next} abs={m.nextAt} dateTime={m.nextAt.replace(" UTC", "Z").replace(" ", "T")} /></React.Fragment> : "paused"}</div>
        {/* Canonical quick actions; everything else lives on the job detail page. */}
        <div className="qa" role="toolbar" aria-label={"Actions for " + m.name} onClick={(e) => e.stopPropagation()}>
          <ProgressBtn icon="play" label="Run now" runningLabel="Running…" doneLabel="Done"
                       sm state={runState} onClick={() => onRun(m)}
                       disabled={allOffline} reason="All targeted agents are offline — nothing to run against" tipEnd />
          {m.dryRun
              ? <button className="btn secondary sm" onClick={() => onDryRun(m)}><Icon name="flask-conical" size={13} />Dry run</button>
              : <BlockedBtn className="btn secondary sm" icon="flask-conical" iconSize={13} label="Dry run"
                            reason="Monitor-only — every scan run is already non-mutating" tipEnd />}
        </div>
        <span className="m-chev" aria-hidden="true"><Icon name="chevron-right" size={15} /></span>
      </div>
  );
}

function Maintenance({ data, runStates, onOpenJob, onRunJob, onDryRun, onNewJob, onNav }) {
  const runs = data.maintenanceRuns || [];
  return (
      <div>
        <div className="page-head">
          <div><h1>Maintenance</h1>
            <div className="sub">Scheduled image digest refresh, image scans, and prune · runtime-only, auditable jobs</div>
          </div>
          <div className="actions">
            {/* Jobs are configured in the config file: Runhold ships no UI job authoring. */}
            <BlockedBtn className="btn secondary" icon="plus" iconSize={15} label="New job" reason="Configured by file — UI editing disabled" tipEnd />
          </div>
        </div>

        {MAINT_GROUPS.map((g) => {
          const jobs = data.maintenance.filter((m) => m.category === g.cat);
          return (
              <div key={g.cat} className="card" style={{ overflow: "hidden", marginBottom: "var(--space-4)" }}>
                <div className="card-h">
                  <span className="ico"><Icon name={g.icon} size={16} /></span>
                  <span className="t">{g.title}</span>
                  {jobs.length > 0 && <span className="faint mono" style={{ fontSize: "var(--text-caption)" }}>{jobs.length}</span>}
                </div>
                {jobs.length === 0 ? (
                    /* Empty group — invites creating a job; Runhold never edits IaC. */
                    <div className="maint-empty">
                      <span className="me-ic"><Icon name={g.icon} size={16} /></span>
                      <span className="me-msg">{g.empty}</span>
                      <button className="btn secondary sm" onClick={() => onNewJob(g.cat)}><Icon name="plus"
                                                                                                 size={13} />New {JOB_TYPE_LABEL[g.cat].toLowerCase()} job
                      </button>
                    </div>
                ) : (
                    jobs.map((m) => (
                        <MaintRow key={m.id} m={m} data={data} runState={runStates[m.id] || "idle"}
                                  onOpen={onOpenJob} onRun={onRunJob} onDryRun={onDryRun} />
                    ))
                )}
              </div>
          );
        })}

        {/* Recent runs — cross-job execution history. A row opens its job's detail;
          the jump arrow opens the run's audit entries in Activity. */}
        <div className="card" style={{ overflow: "hidden" }}>
          <div className="card-h">
            <span className="ico"><Icon name="history" size={16} /></span>
            <span className="t">Recent runs</span>
            <span className="tz-badge" style={{ marginLeft: "auto" }}>UTC</span>
          </div>
          <div className="tbl-wrap">
            <table className="tbl flip">
              <thead>
              <tr>
                <th>When</th>
                <th>Job</th>
                <th>Result</th>
                <th>Detail</th>
                <th className="num">Duration</th>
                <th aria-label="Links"></th>
              </tr>
              </thead>
              <tbody>
              {runs.map((rn, i) => (
                  <tr key={i} className={rn.jobId ? "rowlink" : ""} tabIndex={rn.jobId ? 0 : undefined}
                      role={rn.jobId ? "button" : undefined} aria-label={rn.jobId ? "Open job " + rn.job : undefined}
                      onClick={rn.jobId ? () => onOpenJob(rn.jobId) : undefined}
                      onKeyDown={rn.jobId ? (e) => {
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          onOpenJob(rn.jobId);
                        }
                      } : undefined}>
                    <td data-label="When" className="mono subtle" style={{ fontSize: "var(--text-caption)" }}><RelTime abs={rn.t} /></td>
                    <td data-label="Job" style={{ fontWeight: "var(--weight-semibold)" }}>{rn.job}</td>
                    <td data-label="Result"><RunOutcome outcome={rn.outcome} /></td>
                    <td data-label="Detail" className="subtle">{rn.detail}</td>
                    <td data-label="Duration" className="num mono">{rn.duration}</td>
                    <td data-label="" className="num" onClick={(e) => e.stopPropagation()}>
                      <button className="act-jump" title="View audit entries in Activity" aria-label={"View audit entries for this run of " + rn.job}
                              onClick={() => onNav("activity")}><Icon name="arrow-up-right" size={13} /></button>
                    </td>
                  </tr>
              ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { Maintenance, MaintRow, TargetResults, RunOutcome, RUN_OUTCOME, MAINT_GROUPS, JOB_TYPE_LABEL, JOB_TYPE_ICON, offlineTargets, cadenceOf });

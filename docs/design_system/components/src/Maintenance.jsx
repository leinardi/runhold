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
  ok:    { icon: "circle-check",   cls: "ok",     label: "OK" },
  warn:  { icon: "triangle-alert", cls: "warn",   label: "Partial" },
  skip:  { icon: "minus-circle",   cls: "muted",  label: "Skipped" },
  fail:  { icon: "circle-x",       cls: "danger", label: "Failed" },
  would: { icon: "circle-dashed",  cls: "info",   label: "Would change" },
};

function RunOutcome({ outcome, label }) {
  const o = RUN_OUTCOME[outcome] || RUN_OUTCOME.ok;
  return <span className={"run-outcome " + o.cls}><Icon name={o.icon} size={13} />{label || o.label}</span>;
}

/* Per-target run results — Target · Node · Result · Detail, monospace.
   Used by the last-run section, expanded history rows, and the dry-run sheet. */
function TargetResults({ rows, more, wouldLabel }) {
  if ((!rows || rows.length === 0) && !more) return <div className="spec-empty">No per-target results recorded.</div>;
  return (
    <div className="tgt-wrap">
      <table className="tgt-tbl">
        <thead><tr><th>Target</th><th>Node</th><th>Result</th><th>Detail</th></tr></thead>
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

/* ---- Job list (first written in the console's Maintenance.jsx) -------- */

const MAINT_GROUPS = [
  { cat: "digest-refresh", title: "Image digest refresh jobs", icon: "git-compare",
    empty: "No digest refresh jobs configured. Create one to refresh workloads whose declared reference resolves to a new digest — same reference only, never a version upgrade." },
  { cat: "scan", title: "Image scan / monitor-only jobs", icon: "scan-search",
    empty: "No scan jobs configured. Create one to check registries on a schedule and report what it finds — a scan never changes anything." },
  { cat: "prune", title: "Prune jobs", icon: "trash-2",
    empty: "No prune jobs configured. Create one to reclaim disk from stopped containers, dangling images, and build cache. Running resources are never touched." },
];

const JOB_TYPE_LABEL = { "digest-refresh": "Digest refresh", scan: "Image scan", prune: "Prune" };

const JOB_TYPE_ICON = { "digest-refresh": "git-compare", scan: "scan-search", prune: "trash-2" };

/* Nodes this job targets whose agent is offline — drives the per-row marker and
   the detail signal. The job stays runnable while ANY targeted node is online;
   offline targets are skipped and reported, never silently hidden. */
function offlineTargets(m, data) {
  const nodes = m.nodes || [];
  return data.nodes.filter((n) => nodes.includes(n.id) && n.agent === "offline");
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
      onClick={open} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } }}>
      <div className="mic"><Icon name={JOB_TYPE_ICON[m.category] || "calendar-clock"} size={17} /></div>
      <div className="m-id">
        <div className="nm">{m.name}</div>
        <div className="sc">{m.cron && <span className="mono" title={"Cron expression — " + m.schedule}>{m.cron} · </span>}{m.schedule} · {m.scope}</div>
      </div>
      {m.enabled ? <Pill variant="ok">Enabled</Pill> : <Pill variant="neutral">Disabled</Pill>}
      {offline.length > 0 && (
        <span className="m-off" title={offline.map((n) => n.id).join(", ") + " unreachable — " + (allOffline ? "the job cannot run" : "offline targets are skipped and reported")}>
          <Icon name="wifi-off" size={12} />{offline.length} {offline.length === 1 ? "target" : "targets"} offline
        </span>
      )}
      <div className="res" style={{ flex: 1 }}
        title={last ? ((RUN_OUTCOME[last.outcome] ? RUN_OUTCOME[last.outcome].label : last.outcome) + " · last run " + last.at + " · " + last.detail) : undefined}>
        {last ? (
          <React.Fragment>
            <RunOutcome outcome={last.outcome} />
            <span className="res-dt"><span className="faint">last run {last.at} · </span>{last.detail}</span>
          </React.Fragment>
        ) : (
          <span className="faint">No runs yet — first run {m.next}.</span>
        )}
      </div>
      <div className="next">{m.enabled ? "next " + m.next : "paused"}</div>
      {/* Canonical quick actions; everything else lives on the job detail page. */}
      <div className="qa" role="toolbar" aria-label={"Actions for " + m.name} onClick={(e) => e.stopPropagation()}>
        <ProgressBtn icon="play" label="Run now" runningLabel="Running…" doneLabel="Done"
          sm state={runState} onClick={() => onRun(m)}
          disabled={allOffline} reason="All targeted agents are offline — nothing to run against" />
        {m.dryRun
          ? <button className="btn secondary sm" onClick={() => onDryRun(m)}><Icon name="flask-conical" size={13} />Dry run</button>
          : <BlockedBtn className="btn secondary sm" icon="flask-conical" iconSize={13} label="Dry run" reason="Monitor-only — every scan run is already non-mutating" />}
      </div>
      <span className="m-chev" aria-hidden="true"><Icon name="chevron-right" size={15} /></span>
    </div>
  );
}

/* One job-category group on the Maintenance page: header with count, then a
   MaintRow per job — or an empty state that invites creating one. */
function MaintGroup({ group: g, jobs, data, runStates = {}, onOpenJob, onRunJob, onDryRun, onNewJob }) {
  return (
    <div className="card" style={{ overflow: "hidden", marginBottom: "var(--space-4)" }}>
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
          <button className="btn secondary sm" onClick={() => onNewJob(g.cat)}><Icon name="plus" size={13} />New {JOB_TYPE_LABEL[g.cat].toLowerCase()} job</button>
        </div>
      ) : (
        jobs.map((m) => (
          <MaintRow key={m.id} m={m} data={data} runState={runStates[m.id] || "idle"}
            onOpen={onOpenJob} onRun={onRunJob} onDryRun={onDryRun} />
        ))
      )}
    </div>
  );
}

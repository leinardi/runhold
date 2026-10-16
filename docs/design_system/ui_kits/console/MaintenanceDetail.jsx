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

/* MaintenanceDetail — the job-level detail page (maintenance.md § Job detail).
   Adopts the detail-redesign pattern (REDESIGN-NOTES.md): a single scrollable
   page — sticky identity + canonical action band, state signals most-urgent
   first, then grouped sections (Scope & targets · Schedule · Last run · Run
   history). Composes the shared DetailParts; per-target run results are
   monospace via <TargetResults>. */
const { useState: _useStateMd } = React;

/* Plain-language gloss for the prune policy keys — the raw key stays mono. */
function PrunePolicyRows({ policy }) {
  return [
    {
      k: "Age filter",
      v: <span><span className="mono">until={policy.until}</span><span className="subtle"> — only objects unused for 7+ days</span></span>
    },
    {
      k: "Volumes",
      v: <span><span className="mono">volumes={String(policy.volumes)}</span><span
          className="subtle"> — named volumes are never pruned by this job</span></span>
    },
    {
      k: "Images",
      v: <span><span className="mono">all_images={String(policy.allImages)}</span><span
          className="subtle"> — dangling only; tagged images are kept</span></span>
    }
  ];
}

/* A run's trigger as a labelled value, in sentence case ("Scheduled", "Manual · roberto"). */
const triggerLabel = (trigger) => trigger.charAt(0).toUpperCase() + trigger.slice(1);

/* One run-history row — collapsed line, expandable to per-target results. */
function RunHistoryRow({ run, wouldLabel, onNav }) {
  const [open, setOpen] = _useStateMd(false);
  const hasTargets = (run.targets && run.targets.length > 0) || run.more;
  return (
      <React.Fragment>
        <tr className={hasTargets ? "rowlink rh-row" : "rh-row"} tabIndex={hasTargets ? 0 : undefined}
            role={hasTargets ? "button" : undefined} aria-expanded={hasTargets ? open : undefined}
            aria-label={hasTargets ? (open ? "Collapse" : "Expand") + " per-target results for the run at " + run.at : undefined}
            onClick={hasTargets ? () => setOpen((v) => !v) : undefined}
            onKeyDown={hasTargets ? (e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                setOpen((v) => !v);
              }
            } : undefined}>
          <td data-label="When" className="mono subtle" style={{ fontSize: "var(--text-caption)" }}><RelTime abs={run.at} /></td>
          <td data-label="Trigger" className="subtle">{triggerLabel(run.trigger)}</td>
          <td data-label="Result"><RunOutcome outcome={run.outcome} /></td>
          <td data-label="Summary" className="mono rh-sum">{run.summary}</td>
          <td data-label="Duration" className="num mono">{run.duration}</td>
          <td data-label="" className="num" onClick={(e) => e.stopPropagation()}>
          <span className="rh-links">
            <button className="act-jump" title="View audit entries in Activity" aria-label={"View audit entries for the run at " + run.at}
                    onClick={() => onNav("activity")}><Icon name="arrow-up-right" size={13} /></button>
            {hasTargets && <span className="rh-chev" aria-hidden="true"><Icon name={open ? "chevron-up" : "chevron-down"} size={14} /></span>}
          </span>
          </td>
        </tr>
        {open && hasTargets && (
            <tr className="rh-expand">
              <td colSpan={6}>
                <TargetResults rows={run.targets} more={run.more} wouldLabel={wouldLabel} />
              </td>
            </tr>
        )}
      </React.Fragment>
  );
}

function MaintenanceDetail({
                             job: m,
                             data,
                             runState,
                             onBack,
                             onRun,
                             onDryRun,
                             onToggleEnabled,
                             onEditSchedule,
                             onDelete,
                             onCopy,
                             onNav,
                             onOpenNode
                           }) {
  // Run-history pagination (review 4.1): range label + prev/next in a footer.
  const HIST_PAGE = 3;
  const [histPage, setHistPage] = _useStateMd(0);
  const last = m.history && m.history[0];
  const offline = offlineTargets(m, data);
  const allOffline = (m.nodes || []).length > 0 && offline.length === (m.nodes || []).length;
  const fileManaged = m.source === "file";
  const fileReason = "Configured by file — UI editing disabled";
  const isScan = m.category === "scan";

  /* State signals, most-urgent first: failed run → registry auth → offline
     target → disabled schedule. Icon + title + body, never colour alone. */
  const signals = [];
  if (last && last.outcome === "fail") signals.push({
    v: "danger", icon: "circle-x", title: "Last run failed.",
    body: <React.Fragment>The run at <span className="mono">{last.at}</span> finished with failures — {last.detail}. Per-target results are in the
      last-run outcome below.</React.Fragment>
  });
  if (m.registryAuth) signals.push({
    v: "danger", icon: "lock", title: "Registry authentication is failing.",
    body: <React.Fragment>Runhold can’t authenticate to <span className="mono">{m.registryAuth.registry}</span> ({m.registryAuth.error}), so <span
        className="mono">{m.registryAuth.target}</span> can’t be checked or refreshed. Runs will keep reporting it as failed until the token is
      rotated in Settings → Registries.</React.Fragment>
  });
  if (offline.length > 0) signals.push({
    v: "warn", icon: "wifi-off", title: (allOffline ? "All targeted nodes are unreachable." : "A targeted node is unreachable."),
    body: <React.Fragment>{offline.map((n, i) => <React.Fragment key={n.id}>{i > 0 && ", "}<span className="mono">{n.id}</span> — last
      contact {n.lastSeen}
    </React.Fragment>)}. {allOffline ? "The job has nothing to run against until an agent reconnects." : "Offline targets are skipped on the next run and reported in the run result — never silently hidden."}</React.Fragment>,
    action: <ActionBtn icon="server" label="View node" onClick={() => onOpenNode && onOpenNode(offline[0].id)} />
  });
  if (!m.enabled) signals.push({
    v: "info", icon: "pause", title: "This job is disabled.",
    body: "Scheduled runs are paused. Run now and Dry run still work; enabling resumes the schedule."
  });

  /* The workloads a run evaluates. A digest refresh takes every Swarm service and Compose workload — a
     standalone container is no refresh target — and a scan checks every workload, standalone ones
     included. Counted from the dataset, as the controller counts its own. */
  const workloadCount = isScan
      ? data.workloads.length
      : data.workloads.filter((w) => w.type !== "Standalone").length;

  const scopeRows = m.category === "prune"
      ? [
        { k: "Targets", v: m.scope },
        {
          k: "Nodes", v: <span className="nodechips">{(m.nodes || []).map((n) => {
            const off = offline.some((o) => o.id === n);
            return (
                <button key={n} className="nodechip clickable" onClick={() => onOpenNode && onOpenNode(n)}>
                  {n}{off && <Icon name="wifi-off" size={11} style={{ color: "var(--warn-fg)", marginLeft: 4 }} />}
                </button>
            );
          })}</span>
        },
        ...PrunePolicyRows({ policy: m.policy || { until: "—", volumes: false, allImages: false } }),
        { k: "Never touched", v: "Running containers, named volumes, tagged images" }
      ]
      : [
        { k: "Scope", v: m.scope },
        { k: "Workloads", v: <span className="mono">{workloadCount} across {(m.nodes || []).length} node{(m.nodes || []).length === 1 ? "" : "s"}</span> },
        {
          k: "Nodes", v: <span className="nodechips">{(m.nodes || []).map((n) => {
            const off = offline.some((o) => o.id === n);
            return (
                <button key={n} className="nodechip clickable" onClick={() => onOpenNode && onOpenNode(n)}>
                  {n}{off && <Icon name="wifi-off" size={11} style={{ color: "var(--warn-fg)", marginLeft: 4 }} />}
                </button>
            );
          })}</span>
        },
        {
          k: "Policy exclusions",
          v: isScan ? "None — a scan only reads registries and reports" : "Pinned and monitor-only workloads are skipped"
        },
        {
          k: isScan ? "What a run does" : "What a refresh is", v: isScan
              ? "Checks each declared reference against its registry and records what it finds. A scan never changes runtime state."
              : "Pulls the new digest for the same declared reference and rolls affected tasks. Never a version upgrade — majors are informational and adopted via IaC."
        }
      ];

  const schedRows = [
    /* Cron + human form together — cron literacy varies across operators (§7.5). */
    {
      k: "Cadence", v: m.cron
          ? <span><span className="mono">{m.cron}</span><span className="subtle"> — {cadenceOf(m)}</span></span>
          : cadenceOf(m), mono: !m.cron
    },
    { k: "Next run", v: m.enabled ? (m.nextAt || m.next) : "paused — job disabled", mono: m.enabled },
    { k: "Overlap", v: "Skip if the previous run is still active" },
    { k: "On failure", v: "Notify and record in Activity" },
    {
      k: "Config source", v: fileManaged
          ? <span><CopyableId value={m.configKey} onCopy={onCopy} what="config key" /><span className="subtle" style={{
            display: "block",
            marginTop: "var(--space-1)"
          }}>UI editing disabled — this file is the source of truth.</span></span>
          : <span>Created in Runhold{m.createdBy ? <span> by <span className="mono">{m.createdBy}</span></span> : null}{m.created ?
              <span className="mono"> · {m.created}</span> : null}</span>
    }
  ];

  return (
      <div className="detail-page">
        {/* Sticky identity + canonical action band */}
        <div className="detail-band">
          <button className="btn ghost sm" onClick={onBack} style={{ marginBottom: "var(--space-2)", paddingLeft: "var(--space-1-5)" }}>
            <Icon name="chevron-left" size={15} />Maintenance
          </button>
          <div className="detail-head">
            <div className="dh-main">
              <h1>
                {m.name}
                <span className="typechip lg">{JOB_TYPE_LABEL[m.category] || "Job"}</span>
              </h1>
              <div className="wl-substatus">
                {m.enabled ? <Pill variant="ok">Enabled</Pill> : <Pill variant="neutral">Disabled</Pill>}
                <span className="faint">·</span>
                <span className="mono">{cadenceOf(m)}</span>
                <span className="faint">·</span>
                <span className="mono">{m.enabled ? "next " + m.next : "schedule paused"}</span>
                {last && (
                    <React.Fragment>
                      <span className="faint">·</span>
                      <RunOutcome outcome={last.outcome} />
                      <span className="faint mono" style={{ fontSize: "var(--text-caption)" }}>last run <RelTime abs={last.at} /></span>
                    </React.Fragment>
                )}
              </div>
            </div>
            {/* Canonical action bar: Run now / Dry run / Enable–Disable / Edit schedule / ⋯ (Delete) */}
            <DetailActionBar label={"Actions for " + m.name}>
              <ProgressBtn icon="play" label="Run now" runningLabel="Running…" doneLabel="Done"
                           state={runState} onClick={() => onRun(m)}
                           disabled={allOffline} reason="All targeted agents are offline — nothing to run against" />
              <ActionBtn icon="flask-conical" label="Dry run" onClick={() => onDryRun(m)}
                         disabled={isScan || allOffline}
                         reason={isScan ? "Monitor-only — every scan run is already non-mutating" : "All targeted agents are offline — nothing to preview against"} />
              <ActionBtn icon={m.enabled ? "pause" : "play"} label={m.enabled ? "Disable" : "Enable"}
                         onClick={() => onToggleEnabled(m)} disabled={fileManaged} reason={fileReason} />
              <ActionBtn icon="calendar-cog" label="Edit schedule" onClick={() => onEditSchedule(m)}
                         disabled={fileManaged} reason={fileReason} />
              <OverflowMenu label={"More actions for " + m.name} btnClass="btn secondary icon" items={[
                { icon: "copy", label: "Copy job ID", onClick: () => onCopy && onCopy(m.id, "job ID") },
                { divider: true },
                {
                  icon: "trash-2", label: "Delete job", danger: true, disabled: fileManaged,
                  hint: fileManaged ? "Configured by file" : undefined, onClick: () => onDelete(m)
                }
              ]} />
            </DetailActionBar>
          </div>
        </div>

        {/* State signals */}
        {signals.length > 0 && (
            <div className="signal-stack">
              {signals.map((s, i) => <Signal key={i} variant={s.v} icon={s.icon} title={s.title} action={s.action}>{s.body}</Signal>)}
            </div>
        )}

        {/* Grouped sections */}
        <div className="wd-grid">
          <div className="col-8">
            <Section icon="crosshair" title="Scope & targets">
              <KV rows={scopeRows} />
            </Section>
          </div>
          <div className="col-4">
            <Section icon="calendar-clock" title="Schedule">
              <KV rows={schedRows} />
            </Section>
          </div>

          <div className="col-12">
            <Section icon="clipboard-check" title="Last run outcome"
                     right={last && <span className="lr-meta"><RunOutcome outcome={last.outcome} /><span className="faint mono"
                                                                                                         style={{ fontSize: "var(--text-caption)" }}>{last.at} · {triggerLabel(last.trigger)} · {last.duration}</span></span>}>
              {last ? (
                  <React.Fragment>
                    <div className="lr-summary mono">{last.summary}</div>
                    <TargetResults rows={last.targets} more={last.more} />
                    <div className="lr-foot">
                      <span className="subtle" style={{ fontSize: "var(--text-caption)" }}>Every run writes audit entries with actor, target, and result.</span>
                      <button className="dash-link" onClick={() => onNav("activity")}>View audit entries<Icon name="arrow-up-right" size={13} />
                      </button>
                    </div>
                  </React.Fragment>
              ) : (
                  <div className="spec-empty">This job hasn’t run yet. Run it now, or wait for the schedule ({m.next}).</div>
              )}
            </Section>
          </div>

          <div className="col-12">
            <Section icon="history" title="Run history" count={(m.history || []).length} pad={false}>
              {(m.history || []).length === 0 ? (
                  <div className="card-b">
                    <div className="spec-empty">No runs recorded for this job.</div>
                  </div>
              ) : (
                  <React.Fragment>
                    <div className="tbl-wrap">
                      <table className="tbl flip runhist-tbl">
                        <thead>
                        <tr>
                          <th>When</th>
                          <th>Trigger</th>
                          <th>Result</th>
                          <th>Summary</th>
                          <th className="num">Duration</th>
                          <th aria-label="Links"></th>
                        </tr>
                        </thead>
                        <tbody>
                        {m.history.slice(histPage * HIST_PAGE, histPage * HIST_PAGE + HIST_PAGE).map((run, i) => (
                            <RunHistoryRow key={histPage * HIST_PAGE + i} run={run} onNav={onNav} wouldLabel={m.dryRun && m.dryRun.wouldLabel} />
                        ))}
                        </tbody>
                      </table>
                    </div>
                    {m.history.length > HIST_PAGE && (
                        <Pager page={histPage} pageSize={HIST_PAGE} total={m.history.length} onPage={setHistPage} />
                    )}
                  </React.Fragment>
              )}
            </Section>
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { MaintenanceDetail });

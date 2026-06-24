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

/* Maintenance overlays — the dry-run result sheet and the job creation /
   edit-schedule flow.

   Dry run is the maintenance preflight: it names the blast radius precisely
   BEFORE anything runs (per-target, monospace), states what policy skips and
   what is unreachable, and always closes with the IaC reassurance. "Run now"
   from the sheet routes through the same confirmation as the action-bar button
   — a dry run itself never mutates anything.

   The job editor is runtime-only framing throughout: a digest refresh job is a
   same-reference refresh, never a version upgrade; nothing here reads as
   deployment authoring. */
const { useState: _useStateMo, useEffect: _useEffectMo } = React;

function DryRunSheet({ job, data, onClose, onRunNow }) {
  // Brief simulated check so the sheet reads as "computed against live state",
  // then the result. Esc closes (panels-and-overlays.md).
  const [phase, setPhase] = _useStateMo("running");
  _useEffectMo(() => {
    const t = setTimeout(() => setPhase("done"), 900);
    const h = (e) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", h);
    return () => {
      clearTimeout(t);
      window.removeEventListener("keydown", h);
    };
  }, []);
  const dr = job.dryRun;
  if (!dr) return null;
  const offline = offlineTargets(job, data);
  return (
      <div className="modal-wrap">
        <div className="scrim" onClick={onClose} />
        <div className="modal dryrun" role="dialog" aria-modal="true" aria-label={"Dry run — " + job.name}>
          <div className="dr-head">
            <span className="dr-ic"><Icon name="flask-conical" size={18} /></span>
            <div>
              <div className="mt">Dry run — {job.name}</div>
              <div className="dr-sub">Preview only · nothing has run · nothing will change until you confirm</div>
            </div>
            <button className="icon-btn" onClick={onClose} aria-label="Close" style={{ marginLeft: "auto" }}><Icon name="x" size={16} /></button>
          </div>

          {phase === "running" ? (
              <div className="dr-running" role="status">
                <div className="dr-bar" aria-hidden="true"><i /></div>
                <span className="subtle">Computing against live runtime state · {(job.nodes || []).length} nodes{offline.length > 0 ?
                    <span> · <span className="mono">{offline.map((n) => n.id).join(", ")}</span> unreachable</span> : null}…</span>
              </div>
          ) : (
              <React.Fragment>
                {/* Blast radius — the headline, named precisely before anything runs. */}
                <div className="dr-blast" role="status">
                  <span className="dr-blast-ic"><Icon name="crosshair" size={16} /></span>
                  <span className="dr-blast-t">{dr.summary}</span>
                </div>
                {/* The policy that produced these numbers — operators audit the filter,
               not just the outcome (review §7.1). */}
                {job.policy && (
                    <div className="dr-policy">
                      <Icon name="funnel" size={13} />
                      Policy: only objects unused ≥ <span className="mono">{job.policy.until}</span> · named
                      volumes {job.policy.volumes ? "included" : "excluded"} · {job.policy.allImages ? "all unused images" : "dangling images only"}
                    </div>
                )}
                <div className="dr-body">
                  <TargetResults rows={dr.rows} more={dr.more} wouldLabel={dr.wouldLabel} />
                  {dr.notes && (
                      <ul className="dr-notes">
                        {dr.notes.map((n, i) => (
                            <li key={i}><Icon name={/IaC/.test(n) ? "shield-check" : "info"} size={13} />{n}</li>
                        ))}
                      </ul>
                  )}
                </div>
                <div className="mf">
              <span className="scope" style={{ margin: 0, flex: 1 }}>
                <span className="ico"><Icon name="shield-check" size={14} /></span>
                Runtime only — your declared IaC is the source of truth and is not edited.
              </span>
                  <button className="btn secondary" onClick={onClose}>Close</button>
                  <button className={"btn " + (job.category === "prune" ? "danger-solid" : "primary")} onClick={onRunNow}>
                    <Icon name={job.category === "prune" ? "trash-2" : "play"} size={14} />Run now…
                  </button>
                </div>
              </React.Fragment>
          )}
        </div>
      </div>
  );
}

/* ---- Job creation / edit-schedule ---------------------------------------- */

const JOB_TYPE_CARDS = [
  {
    cat: "digest-refresh", icon: "git-compare", title: "Image digest refresh",
    body: "Re-resolves each declared reference and refreshes workloads whose tag points at a new digest. Same reference only — never a version upgrade."
  },
  {
    cat: "scan", icon: "scan-search", title: "Image scan",
    body: "Checks registries on a schedule and reports new digests and releases. Monitor-only — a scan never changes anything."
  },
  {
    cat: "prune", icon: "trash-2", title: "Prune",
    body: "Removes stopped containers, dangling images, and build cache on a schedule. Running resources are never touched."
  }
];
const JE_DEFAULT_NAME = { "digest-refresh": "Nightly digest refresh", scan: "Daily image scan", prune: "Weekly prune" };

/* Cron form of the editor's cadence — always shown next to the human form
   (§7.5: cron literacy varies across operators). */
const JE_DOW = { Mon: 1, Tue: 2, Wed: 3, Thu: 4, Fri: 5, Sat: 6, Sun: 0 };

function cronOf(cadence, day, time) {
  const parts = (time || "02:00").split(":");
  return String(+parts[1]) + " " + String(+parts[0]) + " * * " + (cadence === "weekly" ? JE_DOW[day] : "*");
}

/* mode: "new" (two steps — pick type, then configure) or "edit" (schedule only). */
function JobEditor({ mode, category: presetCat, job, onClose, onCreate, onSave }) {
  const editing = mode === "edit";
  const [cat, setCat] = _useStateMo(presetCat || (editing ? job.category : null));
  const [name, setName] = _useStateMo(editing ? job.name : "");
  const [cadence, setCadence] = _useStateMo(editing && /Weekly/.test(job.schedule) ? "weekly" : "daily");
  const [day, setDay] = _useStateMo("Sun");
  const [time, setTime] = _useStateMo(editing ? ((job.schedule.match(/(\d{2}:\d{2})/) || [])[1] || "02:00") : "02:00");
  const [scopeAll, setScopeAll] = _useStateMo(true);
  const [pruneVolumes, setPruneVolumes] = _useStateMo(false);
  const [until, setUntil] = _useStateMo("168");

  _useEffectMo(() => {
    const h = (e) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);

  const scheduleStr = (cadence === "weekly" ? "Weekly · " + day + " " : "Daily · ") + time + " UTC";
  const cronStr = cronOf(cadence, day, time);
  /* Input validation contract (review 4.3): invalid border + danger ring on
     the field, a .fmsg caption linked via aria-describedby — never colour alone. */
  const untilNum = parseInt(until, 10);
  const untilBad = cat === "prune" && (until === "" || isNaN(untilNum) || untilNum < 24);
  const create = () => onCreate({
    category: cat,
    name: (name.trim() || JE_DEFAULT_NAME[cat]),
    schedule: scheduleStr,
    cron: cronStr,
    scope: cat === "prune" ? (scopeAll ? "All nodes" : "Selected nodes") : (scopeAll ? "All workloads" : "Selected workloads"),
    policy: cat === "prune" ? { until: until + "h", volumes: pruneVolumes, allImages: false } : undefined
  });

  return (
      <div className="modal-wrap">
        <div className="scrim" onClick={onClose} />
        <div className="modal jobedit" role="dialog" aria-modal="true" aria-label={editing ? "Edit schedule" : "New maintenance job"}>
          <div className="dr-head">
            <span className="dr-ic"><Icon name={editing ? "calendar-cog" : "plus"} size={18} /></span>
            <div>
              <div className="mt">{editing ? "Edit schedule — " + job.name : "New maintenance job"}</div>
              <div
                  className="dr-sub">{editing ? "Changes apply from the next scheduled run" : "Schedules a runtime action — Runhold never edits your IaC"}</div>
            </div>
            <button className="icon-btn" onClick={onClose} aria-label="Close" style={{ marginLeft: "auto" }}><Icon name="x" size={16} /></button>
          </div>

          <div className="je-body">
            {!editing && (
                <React.Fragment>
                  <div className="je-label">Job type</div>
                  <div className="je-types" role="radiogroup" aria-label="Job type">
                    {JOB_TYPE_CARDS.map((t) => (
                        <button key={t.cat} className={"je-type" + (cat === t.cat ? " on" : "")} role="radio" aria-checked={cat === t.cat}
                                onClick={() => setCat(t.cat)}>
                          <span className="jt-ic"><Icon name={t.icon} size={16} /></span>
                          <span className="jt-t">{t.title}</span>
                          <span className="jt-b">{t.body}</span>
                        </button>
                    ))}
                  </div>
                </React.Fragment>
            )}

            {(cat || editing) && (
                <React.Fragment>
                  {!editing && (
                      <React.Fragment>
                        <div className="je-label">Name</div>
                        <input className="je-input" value={name} placeholder={JE_DEFAULT_NAME[cat]} onChange={(e) => setName(e.target.value)}
                               aria-label="Job name" />

                        <div className="je-label">Scope</div>
                        <div className="seg" role="group" aria-label="Scope">
                          <button className={"seg-btn" + (scopeAll ? " on" : "")} aria-pressed={scopeAll} onClick={() => setScopeAll(true)}>
                            {cat === "prune" ? "All nodes" : "All workloads"}
                          </button>
                          <button className={"seg-btn" + (!scopeAll ? " on" : "")} aria-pressed={!scopeAll} onClick={() => setScopeAll(false)}>
                            {cat === "prune" ? "Select nodes" : "Select workloads"}
                          </button>
                        </div>
                      </React.Fragment>
                  )}

                  <div className="je-label">Schedule</div>
                  <div className="je-row">
                    <select className="je-input" value={cadence} onChange={(e) => setCadence(e.target.value)} aria-label="Cadence">
                      <option value="daily">Daily</option>
                      <option value="weekly">Weekly</option>
                    </select>
                    {cadence === "weekly" && (
                        <select className="je-input" value={day} onChange={(e) => setDay(e.target.value)} aria-label="Day of week">
                          {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((d) => <option key={d} value={d}>{d}</option>)}
                        </select>
                    )}
                    <input className="je-input" type="time" value={time} onChange={(e) => setTime(e.target.value)} aria-label="Time (UTC)" />
                    <span className="subtle" style={{ fontSize: "var(--text-caption)" }}>UTC</span>
                  </div>
                  <div className="je-hint"><span className="mono">{cronStr}</span><span className="subtle"> — {scheduleStr}</span></div>

                  {!editing && cat === "prune" && (
                      <React.Fragment>
                        <div className="je-label">Prune policy</div>
                        <div className="je-row">
                          <span className="subtle" style={{ fontSize: "var(--text-sm)" }}>Only objects unused for</span>
                          <input className={"je-input je-num" + (untilBad ? " invalid" : "")} type="number" min="24" step="24" value={until}
                                 onChange={(e) => setUntil(e.target.value)} aria-label="Age filter in hours"
                                 aria-invalid={untilBad || undefined} aria-describedby={untilBad ? "je-until-msg" : undefined} />
                          <span className="subtle" style={{ fontSize: "var(--text-sm)" }}>hours</span>
                        </div>
                        {untilBad && (
                            <div className="fmsg" id="je-until-msg" role="alert">
                              <Icon name="circle-alert" size={12} />Minimum age filter is 24 hours — shorter windows risk pruning objects that are
                              only briefly unused.
                            </div>
                        )}
                        <label className="je-check">
                          <input type="checkbox" checked={pruneVolumes} onChange={(e) => setPruneVolumes(e.target.checked)} />
                          <span>Also prune unused named volumes <span className="je-warn"><Icon name="triangle-alert" size={12} />deletes data permanently — off by default</span></span>
                        </label>
                      </React.Fragment>
                  )}

                  {!editing && cat === "digest-refresh" && (
                      <div className="je-note">
                        <Icon name="info" size={13} />
                        Update policies always apply: pinned and monitor-only workloads are skipped, and majors are never adopted — they stay
                        informational.
                      </div>
                  )}
                  {!editing && cat === "scan" && (
                      <div className="je-note">
                        <Icon name="info" size={13} />
                        Scans read registries and report. They take no action of any kind.
                      </div>
                  )}
                </React.Fragment>
            )}
          </div>

          <div className="mf">
          <span className="scope" style={{ margin: 0, flex: 1 }}>
            <span className="ico"><Icon name="shield-check" size={14} /></span>
            Runtime only — this never edits Compose files, service definitions, or image tags.
          </span>
            <button className="btn secondary" onClick={onClose}>Cancel</button>
            {editing
                ? <button className="btn primary" onClick={() => onSave({ schedule: scheduleStr, cron: cronStr })}><Icon name="check" size={14} />Save
                  schedule</button>
                : <button className="btn primary" disabled={!cat || untilBad} onClick={create}><Icon name="plus" size={14} />Create job</button>}
          </div>
        </div>
      </div>
  );
}

Object.assign(window, { DryRunSheet, JobEditor });

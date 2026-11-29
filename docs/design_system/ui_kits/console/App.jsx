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

/* App — orchestrates views, navigation, confirmations, the bottom runtime panel & toasts.
   Nav taxonomy + chord shortcuts are canonical (navigation.md / keyboard-shortcuts.md). */
const { useState, useEffect, useCallback, useRef } = React;

function App() {
  const [theme, setTheme] = useState("system");
  // Starts from, and follows, the OS preference (accessibility.md: honour prefers-reduced-motion);
  // the Settings switch overrides it for this session.
  const [reducedMotion, setReducedMotion] = useState(() => matchMedia("(prefers-reduced-motion: reduce)").matches);
  // Stored per browser under the same key the console uses, so a reload keeps it.
  const [density, setDensity] = useState(() => localStorage.getItem("runhold.density") === "compact" ? "compact" : "comfortable");
  const [view, setView] = useState("dashboard");
  // Which Settings section a navigation lands on; a plain nav to Settings opens Appearance.
  const [settingsSection, setSettingsSection] = useState("appearance");
  const [selectedId, setSelectedId] = useState(null);
  const [selectedNodeId, setSelectedNodeId] = useState(null);
  const [selectedContainerId, setSelectedContainerId] = useState(null);
  const [workloads, setWorkloads] = useState(() => DL.workloads.map((w) => ({ ...w })));
  // Maintenance jobs are mutable app state: create / enable-disable / edit
  // schedule / delete are UI-managed runtime actions (never IaC authoring).
  const [maintJobs, setMaintJobs] = useState(() => DL.maintenance.map((m) => ({ ...m })));
  const [selectedJobId, setSelectedJobId] = useState(null);
  // Per-job inline run progress (states.md): idle → running → done → idle.
  const [jobRuns, setJobRuns] = useState({});
  const [dryRunJob, setDryRunJob] = useState(null);     // job shown in the dry-run sheet
  const [jobEditor, setJobEditor] = useState(null);     // { mode: "new"|"edit", category?, job? }
  const [confirm, setConfirm] = useState(null);
  const [panel, setPanel] = useState(null);
  const [toasts, setToasts] = useState([]);
  const [loading, setLoading] = useState(true);
  const [connLost, setConnLost] = useState(false);
  /* DEBUG ONLY — which outcome the terminal's automatic shell probe renders
     ("auto" | "fallback" | "none"). Driven by the sidebar Demo state switch. */
  const [shellMode, setShellMode] = useState("auto");
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [navOpen, setNavOpen] = useState(false);
  // Manual backend re-sync: refreshing state + last-success timestamp, plus a
  // slow clock so the topbar freshness label stays roughly current without
  // re-rendering the whole tree on every tick.
  const [refreshing, setRefreshing] = useState(false);
  const [lastRefresh, setLastRefresh] = useState(() => Date.now());
  const [clock, setClock] = useState(() => Date.now());
  const mainRef = useRef(null);
  // The workspace box the page and the bottom runtime panel share. The panel
  // measures it to clamp its own height (panels-and-overlays.md § Runtime panel).
  const wsRef = useRef(null);

  const data = { ...DL, workloads, maintenance: maintJobs };
  const selectedWorkload = workloads.find((w) => w.id === selectedId);
  const selectedNode = DL.nodes.find((n) => n.id === selectedNodeId);
  const selectedContainer = DL.containers.find((c) => c.id === selectedContainerId);
  const selectedJob = maintJobs.find((m) => m.id === selectedJobId);
  const offlineNode = DL.nodes.find((n) => n.agent === "offline");
  // Sidebar attention badges (navigation.md § Attention-count badges): exception-first counts on
  // the three items that carry one, warn by default and error when a counted item is.
  const problems = computeProblems(data);
  const attentionWorkloads = workloads.filter((w) => w.status === "failed" || workloadHealth(w) === "unhealthy" || hasActiveRollback(w)).length;
  const attentionJobs = maintJobs.filter((m) => m.history && m.history[0] && ["fail", "warn"].includes(m.history[0].outcome));
  const attention = {
    dashboard: { count: problems.length, error: problems.some((p) => p.sev === "danger") },
    workloads: { count: attentionWorkloads, error: attentionWorkloads > 0 },
    maintenance: { count: attentionJobs.length, error: attentionJobs.some((m) => m.history[0].outcome === "fail") }
  };

  // System (default) follows prefers-color-scheme live; Light/Dark are explicit
  // overrides (theming-and-i18n.md · review 11.1).
  useEffect(() => {
    const mql = window.matchMedia("(prefers-color-scheme: light)");
    const apply = () => {
      const resolved = theme === "system" ? (mql.matches ? "light" : "dark") : theme;
      document.documentElement.setAttribute("data-theme", resolved);
    };
    apply();
    if (theme === "system") {
      mql.addEventListener("change", apply);
      return () => mql.removeEventListener("change", apply);
    }
  }, [theme]);
  useEffect(() => {
    const mql = matchMedia("(prefers-reduced-motion: reduce)");
    const follow = (e) => setReducedMotion(e.matches);
    mql.addEventListener("change", follow);
    return () => mql.removeEventListener("change", follow);
  }, []);
  useEffect(() => {
    document.documentElement.toggleAttribute("data-reduce-motion", reducedMotion);
  }, [reducedMotion]);
  // Density (Comfortable / Compact) — list surfaces consume the --density-*
  // tokens scoped under [data-density="compact"] (theming-and-i18n.md § Density).
  useEffect(() => {
    if (density === "compact") document.documentElement.setAttribute("data-density", "compact");
    else document.documentElement.removeAttribute("data-density");
    localStorage.setItem("runhold.density", density);
  }, [density]);
  useEffect(() => {
    const t = setTimeout(() => setLoading(false), 950);
    return () => clearTimeout(t);
  }, []);
  useEffect(() => {
    const t = setInterval(() => setClock(Date.now()), 20000);
    return () => clearInterval(t);
  }, []);

  // The pinned Actions column shows an edge gradient ONLY while its table can
  // still scroll right (hidden when there's no overflow or it's scrolled to the
  // end). Re-scans whenever the view or loading state changes.
  useEffect(() => {
    const root = mainRef.current;
    if (!root) return;
    const upd = (w) => {
      const scrollable = w.scrollWidth - w.clientWidth > 1;
      const atRight = w.scrollLeft + w.clientWidth >= w.scrollWidth - 1;
      w.classList.toggle("show-pin-shadow", scrollable && !atRight);
    };
    let wraps = [];
    // Re-queries the wraps each pass, so tables swapped in by an in-view tab
    // change (Resources) are picked up too, not just view changes.
    const scan = () => {
      wraps = [...root.querySelectorAll(".tbl-wrap")];
      wraps.forEach((w) => {
        if (!w.__upd) {
          w.__upd = () => upd(w);
          w.addEventListener("scroll", w.__upd, { passive: true });
        }
        upd(w);
      });
    };
    const raf = requestAnimationFrame(scan);
    window.addEventListener("resize", scan);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", scan);
      wraps.forEach((w) => {
        if (w.__upd) {
          w.removeEventListener("scroll", w.__upd);
          w.__upd = null;
        }
      });
    };
  }, [view, loading]);

  // The sticky detail band carries the page's top padding while at rest; once
  // pinned that padding reads as dead space, so `.stuck` tightens it. Driven
  // off the .main scroll port (a sentinel can't be styled from CSS alone).
  useEffect(() => {
    // The scroll port moves: .main normally, .content while the bottom runtime
    // panel is docked. Find whichever ancestor-or-self actually scrolls.
    const port = (() => {
      let n = mainRef.current;
      while (n) {
        const o = getComputedStyle(n).overflowY;
        if (o === "auto" || o === "scroll") return n;
        n = n.parentElement;
      }
      return null;
    })();
    if (!port) return;
    let band = null;
    const upd = () => {
      band = band && band.isConnected ? band : port.querySelector(".detail-band");
      if (!band) return;
      band.classList.toggle("stuck", band.getBoundingClientRect().top - port.getBoundingClientRect().top < 2);
    };
    const raf = requestAnimationFrame(upd);
    port.addEventListener("scroll", upd, { passive: true });
    window.addEventListener("resize", upd);
    return () => {
      cancelAnimationFrame(raf);
      port.removeEventListener("scroll", upd);
      window.removeEventListener("resize", upd);
    };
  }, [view, loading, !!panel]);

  const pushToast = useCallback((t) => {
    const id = Math.random().toString(36).slice(2);
    setToasts((ts) => [...ts, { ...t, id }]);
    if (!t.sticky) setTimeout(() => setToasts((ts) => ts.filter((x) => x.id !== id)), 4000);
  }, []);

  // Quick theme cycle from the top bar: System → Light → Dark → System.
  // Mirrors the explicit selector under Settings → Appearance (same state).
  const cycleTheme = useCallback(() => setTheme((t) => t === "system" ? "light" : t === "light" ? "dark" : "system"), []);

  // Manual backend re-sync (navigation.md § Top Bar — operator-initiated refresh).
  // Read-only: pulls the latest controller state, never mutates declared/IaC.
  // Disabled while the controller is unreachable (nothing to pull) or a refresh
  // is already in flight. The 900ms settle simulates the round-trip in this kit.
  const refreshData = useCallback(() => {
    if (connLost || refreshing) return;
    setRefreshing(true);
    setTimeout(() => {
      setRefreshing(false);
      const t = Date.now();
      setLastRefresh(t);
      setClock(t);
      pushToast({ kind: "ok", icon: "circle-check", title: "Data refreshed", msg: "In sync with the controller." });
    }, 900);
  }, [connLost, refreshing, pushToast]);

  const nav = useCallback((v, section) => {
    setView(v);
    if (v === "settings") setSettingsSection(section || "appearance");
    setSelectedId(null);
    setSelectedNodeId(null);
    setSelectedContainerId(null);
    setSelectedJobId(null);
  }, []);
  const openWorkload = (id) => {
    setSelectedId(id);
    setView("workload");
  };
  const openNode = (id) => {
    setSelectedNodeId(id);
    setView("node");
  };
  const openContainer = (id) => {
    setSelectedContainerId(id);
    setView("container");
  };
  const openJob = (id) => {
    setSelectedJobId(id);
    setView("maintjob");
  };

  /* ---- Global keyboard: g-chord nav, /, Ctrl/Cmd+K, Esc (keyboard-shortcuts.md) ---- */
  useEffect(() => {
    let chord = false, timer = null;
    const inField = (el) => el && (/(input|textarea|select)/i.test(el.tagName) || el.isContentEditable);
    const onKey = (e) => {
      if ((e.key === "k" || e.key === "K") && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        setPaletteOpen(true);
        return;
      }
      if (inField(e.target)) return;
      if (e.key === "Escape") {
        // The runtime panel owns Esc while it is open (full screen → docked →
        // closed), so the global handler must not close it out from under that
        // sequence — keyboard-shortcuts.md § Panel control.
        setPaletteOpen(false);
        setConfirm(null);
        setNavOpen(false);
        return;
      }
      if (e.key === "/") {
        e.preventDefault();
        setPaletteOpen(true);
        return;
      }
      if (chord) {
        const dest = (NAV.find((n) => n.chord === e.key.toLowerCase()) || {}).id;
        if (dest) {
          nav(dest);
        }
        chord = false;
        clearTimeout(timer);
        return;
      }
      if (e.key === "g") {
        chord = true;
        timer = setTimeout(() => (chord = false), 1000);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [nav]);

  /* ---- Confirmations / preflight ---- */
  // Refresh digest replaces running runtime state, so it gets the dangerous-action
  // preflight (actions-and-edge-cases.md · review 4.2): the new digest target and
  // the rolling-restart cost are surfaced before the user commits.
  const doRefresh = (w) => setConfirm({
    kind: "primary", icon: "refresh-cw", preflight: true, title: `Refresh digest for ${w.id}?`,
    body: `The reference <b>${w.image}</b> resolves to a newer digest. This is a same-reference digest refresh, <b>not</b> a version upgrade.`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: { ref: w.image, from: fmtDigest(w.running), to: fmtDigest(w.remote || w.declared) },
    willHappen: `Runhold pulls the new digest and performs a rolling restart of ${w.replicas[1]}/${w.replicas[1]} task(s).`,
    scope: w.type === "Swarm" ? SCOPE_SWARM : SCOPE_RUNTIME,
    confirmLabel: "Refresh digest",
    onConfirm: () => {
      setWorkloads((arr) => arr.map((x) => x.id === w.id ? {
        ...x,
        update: "current",
        running: x.remote || x.declared,
        lastAction: "digest refreshed just now"
      } : x));
      setConfirm(null);
      pushToast({
        kind: "ok", icon: "circle-check", title: `Refreshed digest for ${w.id}`, msg: `Now runs the declared digest.`,
        actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
      });
    }
  });

  const doCopy = (text, what) => {
    try {
      navigator.clipboard && navigator.clipboard.writeText(text);
    } catch (e) {
    }
    pushToast({ kind: "ok", icon: "copy", title: `Copied ${what || "to clipboard"}`, msg: `<span class="mono">${text}</span>` });
  };

  // Force refresh against policy (overflow → preflight). Overrides a pinned /
  // monitor-only policy for one run; IaC and the standing policy are untouched.
  const doForceRefresh = (w) => setConfirm({
    kind: "danger", icon: "refresh-cw", preflight: true, title: `Force refresh ${w.id} against policy?`,
    usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    policy: w.update === "pinned" ? "pinned tag" : w.update === "monitor" ? "monitor-only" : "do-not-auto-update",
    lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
    diff: { ref: w.image, from: fmtDigest(w.running || w.declared), to: fmtDigest(w.remote || w.running || w.declared) },
    willHappen: `Runhold pulls the latest digest and rolls ${w.replicas[1]}/${w.replicas[1]} task(s), overriding the policy for this run only.`,
    body: `<b>${w.id}</b> is governed by a policy that normally blocks automatic refresh. Forcing it overrides that policy <b>this one time</b>.`,
    note: "<b>This run only:</b> the standing policy is not changed — the next scheduled check behaves exactly as before.",
    scope: w.type === "Swarm" ? SCOPE_SWARM : SCOPE_RUNTIME,
    confirmLabel: "Force refresh", confirmIcon: "refresh-cw",
    onConfirm: () => {
      setConfirm(null);
      pushToast({
        kind: "ok", icon: "circle-check", title: `Forced refresh for ${w.id}`, msg: "Policy overridden for this run.",
        actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
      });
    }
  });

  // Stop (standalone only) → preflight.
  const doStop = (w) => {
    const compose = w.type === "Compose";
    setConfirm({
      kind: "danger", icon: "square", preflight: true, title: `Stop ${w.id}?`,
      usedBy: `${w.replicas[1]} container(s) on ${w.nodes.join(", ")}`,
      protectedLabels: compose ? "com.docker.compose.project" : "—",
      lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
      willHappen: compose
          ? "The backing container(s) are stopped. Compose / IaC may recreate them on the next apply."
          : "The standalone container is stopped. It is not removed and can be started again.",
      body: compose
          ? `Stopping <b>${w.id}</b> halts its container(s). <b>Compose / IaC may recreate</b> them later, but your declared definition is unchanged.`
          : `Stopping <b>${w.id}</b> halts the container. Nothing will reconcile it back — it is standalone.`,
      scope: SCOPE_RUNTIME,
      confirmLabel: "Stop", confirmIcon: "square",
      onConfirm: () => {
        setConfirm(null);
        pushToast({
          kind: "info", icon: "loader", title: `Stopping ${w.id}…`,
          msg: compose ? "Compose / IaC may recreate the container(s) on the next apply." : undefined
        });
      }
    });
  };

  // Restart-is-technically-an-update: keep the label "Restart" but spell it out.
  const doRestart = (w) => setConfirm({
    kind: "primary", icon: "rotate-cw", title: `Restart ${w.id}?`,
    body: `This will force a <b>rolling task recreation</b> using the existing service definition. It does not change the declared image, replicas, mounts, labels, or networks.`,
    scope: w.type === "Swarm" ? SCOPE_SWARM : SCOPE_RUNTIME,
    confirmLabel: "Restart",
    onConfirm: () => {
      setConfirm(null);
      pushToast({
        kind: "ok", icon: "circle-check", title: `Restarted ${w.id}`, msg: `Rolling · ${w.replicas[1]} task(s)`,
        actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
      });
    }
  });

  // Overflow (⋯) → dangerous-action preflight for a workload (Remove / Force refresh).
  const doMore = (w) => setConfirm({
    kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${w.id}?`,
    usedBy: `${w.nodes.length} node(s) · ${w.replicas[1]} task(s)`,
    protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
    lastSeen: w.lastAction || "active now",
    willHappen: w.type === "Swarm"
        ? "The service is removed and its tasks stop. Swarm will not recreate a removed service — but your IaC may recreate it on the next apply."
        : "The container is removed. Compose/IaC may recreate it on the next apply.",
    body: `Removing <b>${w.id}</b> affects running state. Review what depends on it before continuing.`,
    scope: w.type === "Swarm" ? SCOPE_SWARM : SCOPE_RUNTIME,
    confirmLabel: "Remove", confirmIcon: "trash-2",
    onConfirm: () => {
      setConfirm(null);
      pushToast({ kind: "info", icon: "loader", title: `Removing ${w.id}…` });
    }
  });

  /* ---- Maintenance jobs ---------------------------------------------------
     Run now: scans run immediately (monitor-only — nothing to confirm); digest
     refresh confirms (it rolls tasks); prune gets the danger preflight. The run
     itself is INLINE button progress (Run now → Running… → Done ✓), never a
     modal. Completion reports via toast + a View-in-activity affordance. */
  const startJobRun = (m) => {
    setJobRuns((r) => ({ ...r, [m.id]: "running" }));
    setTimeout(() => {
      setJobRuns((r) => ({ ...r, [m.id]: "done" }));
      const t = m.runToast || { kind: "ok", icon: "circle-check", title: m.name + " finished" };
      pushToast({ ...t, actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }] });
      setTimeout(() => setJobRuns((r) => ({ ...r, [m.id]: "idle" })), 3000);
    }, 2400);
  };

  const doRunJob = (m) => {
    if (m.category === "scan") {
      startJobRun(m);
      return;
    }   // monitor-only — nothing mutates
    if (m.category === "prune") {
      setConfirm({
        kind: "danger", icon: "trash-2", preflight: true, title: `Run “${m.name}” now?`,
        usedBy: m.scope, protectedLabels: "running containers, named volumes, tagged images", lastSeen: "scheduled " + m.next,
        willHappen: "Stopped containers, dangling images, and build cache matching the policy are deleted on every reachable node. Deletion is permanent — this cannot be undone.",
        body: `Prune deletes runtime objects per the job policy (<b>until=${(m.policy && m.policy.until) || "168h"}</b>, <b>volumes=${String(!!(m.policy && m.policy.volumes))}</b>). Run a dry run first to see exactly what would be deleted.`,
        scope: SCOPE_RUNTIME,
        confirmLabel: "Run prune", confirmIcon: "trash-2",
        onConfirm: () => {
          setConfirm(null);
          startJobRun(m);
        }
      });
      return;
    }
    setConfirm({
      kind: "primary", icon: "play", title: `Run “${m.name}” now?`,
      body: `Checks ${m.scope.toLowerCase()} and refreshes any whose declared reference resolves to a new digest — a <b>same-reference refresh</b>, never a version upgrade. Affected tasks are rolled.`,
      note: "Pinned and monitor-only workloads are skipped.",
      scope: SCOPE_RUNTIME,
      confirmLabel: "Run now", confirmIcon: "play",
      onConfirm: () => {
        setConfirm(null);
        startJobRun(m);
      }
    });
  };

  const doDryRun = (m) => {
    if (m.dryRun) setDryRunJob(m);
  };

  const doToggleJob = (m) => {
    const enabling = !m.enabled;
    setMaintJobs((arr) => arr.map((x) => x.id === m.id ? { ...x, enabled: enabling } : x));
    pushToast(enabling
        ? { kind: "ok", icon: "circle-check", title: `Enabled “${m.name}”`, msg: `Next run ${m.next}. Recorded in audit log.` }
        : {
          kind: "info",
          icon: "pause",
          title: `Disabled “${m.name}”`,
          msg: "Scheduled runs are paused — Run now still works. Recorded in audit log."
        });
  };

  const doEditSchedule = (m) => setJobEditor({ mode: "edit", job: m });
  const doNewJob = (category) => setJobEditor({ mode: "new", category });

  const doDeleteJob = (m) => setConfirm({
    kind: "danger", icon: "trash-2", title: `Delete job “${m.name}”?`,
    body: `The schedule is removed and future runs stop — <b>1 job</b> is deleted. This cannot be undone. Past runs and their audit entries are kept.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Delete job", confirmIcon: "trash-2",
    onConfirm: () => {
      setConfirm(null);
      setMaintJobs((arr) => arr.filter((x) => x.id !== m.id));
      nav("maintenance");
      pushToast({ kind: "ok", icon: "circle-check", title: `Deleted “${m.name}”`, msg: "Run history remains in the audit log." });
    }
  });

  const createJob = (draft) => {
    const id = (draft.name || "job").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") + "-" + Math.random().toString(36).slice(2, 6);
    const job = {
      id, category: draft.category, name: draft.name, schedule: draft.schedule, scope: draft.scope,
      nodes: DL.nodes.map((n) => n.id), enabled: true, next: "per schedule", nextAt: draft.schedule,
      source: "ui", createdBy: "you", created: "2026-06-03",
      policy: draft.policy, history: [],
      runToast: { kind: "ok", icon: "circle-check", title: draft.name + " finished", msg: "First run complete. Recorded in audit log." }
    };
    setMaintJobs((arr) => [...arr, job]);
    setJobEditor(null);
    openJob(id);
    pushToast({
      kind: "ok",
      icon: "circle-check",
      title: `Created “${draft.name}”`,
      msg: `${draft.schedule} · ${draft.scope}. Recorded in audit log.`
    });
  };

  const saveJobSchedule = (m, patch) => {
    setMaintJobs((arr) => arr.map((x) => x.id === m.id ? { ...x, ...patch, nextAt: patch.schedule, next: "per schedule" } : x));
    setJobEditor(null);
    pushToast({
      kind: "ok",
      icon: "circle-check",
      title: `Schedule updated for “${m.name}”`,
      msg: `${patch.schedule}. Applies from the next run. Recorded in audit log.`
    });
  };

  const doRunPrune = (n) => setConfirm({
    kind: "danger", icon: "trash-2", preflight: true, title: `Run prune on ${n.id}?`,
    usedBy: `node ${n.id}`, protectedLabels: "running containers, named volumes", lastSeen: "agent " + n.lastSeen,
    willHappen: `Reclaims ${n.disk.reclaimable} — stopped containers, dangling images, build cache. Running resources are never touched.`,
    body: `Prune reclaims <b>${n.disk.reclaimable}</b> on <b>${n.id}</b>.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Run prune", confirmIcon: "trash-2",
    onConfirm: () => {
      setConfirm(null);
      pushToast({
        kind: "info",
        icon: "loader",
        title: `Prune started on ${n.id}`,
        msg: `Reclaiming up to <span class="mono">${n.disk.reclaimable}</span>`
      });
    }
  });

  // Revoke an agent's credential (Settings → Agents). Withdraws trust only —
  // nothing on the host changes; re-enrolling the hostname reuses the record.
  const doRevokeAgent = (a, onDone) => setConfirm({
    kind: "danger", icon: "key-round", wide: true, title: "Revoke this agent's credential?",
    body: `<b>${a.hostname}</b> will no longer be able to connect to this controller.`,
    steps: [
      "The agent's session ends immediately and its token stops working. Logs, terminals and node-local actions on that host become unavailable.",
      "What the agent last reported stays listed but stops being updated, so it ages like any other agent that has gone away.",
      "<b>Nothing on the host is changed.</b> Its containers and services keep running exactly as declared; only the controller's trust in what it reports is withdrawn.",
      "Enrolling the same hostname again reuses this agent and issues a new token, so its history stays attached.",
      "The revocation is recorded in the audit log."
    ],
    note: `<b>Node-scoped:</b> this revokes the credential held by <span class="mono">${a.hostname}</span> only. Other nodes' agents are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "Revoke credential", confirmIcon: "key-round",
    onConfirm: () => {
      setConfirm(null);
      onDone && onDone();
      pushToast({
        kind: "ok", icon: "circle-check", title: `Revoked credential for ${a.hostname}`, msg: "Recorded in audit log.",
        actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
      });
    }
  });

  // End a terminal session (Settings → Terminal). The node agent ends its shell: end-of-input, then a
  // hangup to whatever the session still runs — except in an image with no sh, where a foreground program may keep running.
  const doEndSession = (t, onDone) => setConfirm({
    kind: "danger", icon: "log-out", wide: true, title: "End this terminal session?",
    body: `Runhold ends <b>${t.owner}</b>'s session in <span class="mono">${t.container}</span> on <b>${t.node}</b>, and its node agent ends the shell.`,
    steps: [
      "<b>The Runhold session ends, and so does its shell.</b> The shell gets end-of-input, then a hangup goes to whatever the session still runs. An image with no sh cannot be sent the hangup, so a program there may keep running.",
      "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.",
      `The end is recorded in the audit log against you, and the session's own end is recorded against its owner, <b>${t.owner}</b>.`
    ],
    note: `<b>Session-scoped:</b> this ends session <span class="mono">${t.id}</span> only. Other sessions on <span class="mono">${t.container}</span> are unaffected.`,
    scope: SCOPE_RUNHOLD,
    confirmLabel: "End session", confirmIcon: "log-out",
    onConfirm: () => {
      setConfirm(null);
      onDone && onDone();
      pushToast({
        kind: "ok", icon: "circle-check", title: `Ended session on ${t.container}`, msg: "Recorded in audit log.",
        actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
      });
    }
  });

  const doPreflight = (r) => setConfirm({
    kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${r.kind} “${r.name}”?`,
    usedBy: r.unknown ? "unknown — consumer inventory incomplete" : "no active consumers",
    protectedLabels: r.protected ? "runhold.prune.protect=true" : "—", lastSeen: r.unknown ? "unknown" : "not in use",
    /* Unknown consumers refuse inside the preflight, with no override: Runhold cannot tell what
       uses the resource, so there is nothing an admin could knowingly accept (resources.md). */
    blocked: r.unknown ? {
      reason: "Consumer inventory incomplete — Runhold can't tell what uses this",
      remedy: "Wait for the agent that owns it to report, then try again."
    } : r.protected ? {
      reason: "protected by runhold.prune.protect=true",
      remedy: "Remove the label in your IaC, or override it for this removal as an admin."
    } : undefined,
    override: r.protected && !r.unknown ? {
      label: `Override the protect label and remove “${r.name}”`,
      detail: "Admin only · recorded in the audit log as prune.protect_override"
    } : undefined,
    willHappen: `The ${r.kind} is deleted. This cannot be undone.`,
    body: `Removing the ${r.kind} <b>${r.name}</b>. Runhold verified it has no active consumers.`,
    scope: SCOPE_RUNTIME,
    confirmLabel: "Remove", confirmIcon: "trash-2",
    onConfirm: () => {
      setConfirm(null);
      pushToast({ kind: "ok", icon: "circle-check", title: `Removed ${r.name}` });
    }
  });

  // Informational “new release available” toast (release variant — never an
  // action; adoption happens through IaC). Surfaced from the dashboard.
  const doReleaseInfo = (w) => pushToast({
    kind: "release", icon: "arrow-up-circle",
    title: "New release available · informational",
    msg: `<span class="mono">${w.id}</span> ${w.major[1]} was published. Runhold won’t upgrade — update your IaC to adopt it.`
  });

  // Action-failed demonstration handled via the offline-node toast on recheck (palette command).
  const doRecheck = () => {
    if (offlineNode) {
      pushToast({
        kind: "danger", icon: "circle-x", title: "Image check incomplete", sticky: true,
        msg: `Couldn’t reach <span class="mono">${offlineNode.id}</span> — agent offline. Workloads on that node were skipped.`,
        actions: [
          { label: "Retry", icon: "refresh-cw", onClick: () => pushToast({ kind: "info", icon: "loader", title: "Retrying image check…" }) },
          { label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }
        ]
      });
    } else {
      pushToast({ kind: "info", icon: "loader", title: "Re-checking images…", msg: "All workloads across the cluster" });
    }
  };

  const openLogs = (w) => setPanel({ service: w, mode: "logs" });
  const openTerminal = (w) => setPanel({ service: w, mode: "terminal" });
  const openInspect = (w) => setPanel({ service: w, mode: "inspect" });

  /* Resources actions — Inspect and Show consumers open the SAME panel as the
     workload actions, in resource mode (Consumers | Inspect). Both are read-only. */
  const openResource = (kind, obj, mode) => setPanel({ resource: { kind: kind, obj: obj }, mode: mode || "consumers" });

  /* ---- Container-level actions (ownership-aware) -------------------------
     Available actions, confirmation copy, and post-action expectation reflect
     what owns the container (actions-and-edge-cases.md § Ownership-aware).
     Swarm task actions are discouraged in favour of the service-level action;
     Compose actions carry a recreation hint; standalone applies directly. */
  const ownerOf = (c) => (c.owner || "").indexOf("Swarm") === 0 ? "Swarm" : (c.owner || "").indexOf("Compose") === 0 ? "Compose" : "Standalone";
  const recreateLine = (c) => {
    const o = ownerOf(c);
    return o === "Swarm" ? "Swarm will immediately reconcile the service and recreate this task."
        : o === "Compose" ? "Compose / IaC may recreate this container on the next apply."
            : "Nothing reconciles a standalone container — the action applies directly.";
  };

  const doContainerRestart = (c) => {
    const o = ownerOf(c);
    setConfirm({
      kind: "primary", icon: "rotate-cw", title: `Restart ${c.name || c.id}?`,
      body: o === "Swarm"
          ? `Swarm recreates the task to reconcile the service <b>${c.workload}</b>.`
          : o === "Compose"
              ? `This restarts the container directly. <b>Compose / IaC may recreate it</b> later, but your declared definition is unchanged.`
              : `This restarts the container directly. Nothing will reconcile it back — it is standalone.`,
      note: o === "Swarm" ? `<b>Usually not the right action.</b> Restart the service <b>${c.workload}</b> instead — it rolls every task in order.` : undefined,
      noteKind: "warn",
      scope: SCOPE_RUNTIME,
      confirmLabel: "Restart container",
      onConfirm: () => {
        setConfirm(null);
        pushToast({
          kind: "ok", icon: "circle-check", title: `Restarted ${c.name || c.id}`, msg: recreateLine(c),
          actions: [{ label: "View in activity", icon: "arrow-up-right", onClick: () => nav("activity") }]
        });
      }
    });
  };

  const doContainerStop = (c) => {
    const o = ownerOf(c);
    setConfirm({
      kind: "danger", icon: "square", preflight: true, title: `Stop ${c.name || c.id}?`,
      usedBy: `${c.workload} · node ${c.node}`,
      protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
      lastSeen: "running now",
      willHappen: o === "Swarm"
          ? "The task is stopped, then Swarm recreates it to keep the service at its desired replica count. Prefer a service-level action."
          : o === "Compose" ? "The container is stopped. Compose / IaC may recreate it on the next apply."
              : "The standalone container is stopped. It is not removed and can be started again.",
      body: o === "Swarm"
          ? `Stopping a task of <b>${c.workload}</b> halts this one container.`
          : `Stopping <b>${c.name || c.id}</b> halts the container.`,
      note: o === "Swarm" ? `<b>Discouraged.</b> Swarm recreates the task immediately to keep <b>${c.workload}</b> at its desired replica count. Scale or stop the service instead.` : undefined,
      noteKind: "warn",
      scope: SCOPE_RUNTIME,
      confirmLabel: "Stop", confirmIcon: "square",
      onConfirm: () => {
        setConfirm(null);
        pushToast({ kind: "info", icon: "loader", title: `Stopping ${c.name || c.id}…`, msg: recreateLine(c) });
      }
    });
  };

  const doContainerRemove = (c) => {
    const o = ownerOf(c);
    setConfirm({
      kind: "danger", icon: "trash-2", preflight: true, title: `Remove ${c.name || c.id}?`,
      usedBy: `${c.workload} · node ${c.node}`,
      protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
      lastSeen: c.state === "running" ? "running now" : (c.finished || "stopped"),
      willHappen: recreateLine(c),
      body: o === "Swarm"
          ? `Removing <b>${c.name || c.id}</b> deletes this task's container.`
          : `Removing <b>${c.name || c.id}</b> deletes the container.`,
      note: o === "Swarm" ? `<b>Rarely useful.</b> Swarm recreates the task immediately. Remove the service from Workload Detail if you mean to stop it permanently.` : undefined,
      noteKind: "warn",
      scope: SCOPE_RUNTIME,
      confirmLabel: "Remove", confirmIcon: "trash-2",
      onConfirm: () => {
        setConfirm(null);
        pushToast({ kind: "info", icon: "loader", title: `Removing ${c.name || c.id}…`, msg: recreateLine(c) });
      }
    });
  };

  // A Swarm task that failed before a container existed has no Container Detail —
  // open task inspect on the parent workload instead (workloads.md § Instances).
  const openTaskInspect = (w, t) => {
    if (!w) return;
    setPanel({ service: w, mode: "inspect" });
    pushToast({
      kind: "info",
      icon: "file-json",
      title: `No container for ${t.label || t.slot}`,
      msg: "This task failed before a container existed — opened task inspect."
    });
  };

  /* Node-scoped panels — one shape for both tabs, so "Inspect" and
     "View agent logs" open the SAME panel on different tabs rather than two
     unrelated surfaces. `_node` is what tells the panel this is a host. */
  const nodePanel = (n, mode) => setPanel({
    service: {
      id: n.id + " · agent",
      image: "runhold-agent",
      logsAvailable: true,
      replicas: [1, 1],
      nodes: [n.id],
      _node: n
    }, mode
  });
  const openAgentLogs = (n) => nodePanel(n, "logs");
  const openNodeInspect = (n) => nodePanel(n, "inspect");

  const agentOffline = !!offlineNode;

  // Agent roll-up for the health-pill diagnostics dropdown. Counted from enrolled agents, not
  // nodes: an agent bound to no node still counts.
  const agentSummary = (() => {
    const a = DL.agents;
    const by = (s) => a.filter((x) => x.status === s).length;
    return [by("online") + " online", by("degraded") + " degraded", by("offline") + " offline"].join(" · ") + " of " + a.length;
  })();

  // Compact freshness label for the topbar refresh control.
  const freshness = (() => {
    const s = Math.max(0, Math.round((clock - lastRefresh) / 1000));
    if (s < 45) return "just now";
    const m = Math.round(s / 60);
    if (m < 60) return m + "m ago";
    return Math.round(m / 60) + "h ago";
  })();
  // Refresh lives in the top bar on every screen EXCEPT Settings (nothing to
  // re-sync) and while the runtime panel is open (logs / terminal / inspect own
  // their own streaming refresh).
  const showRefresh = view !== "settings" && !panel;

  return (
      <div className={"app" + (navOpen ? " nav-open" : "")}>
        <a href="#dl-main" className="skip-link">Skip to content</a>
        {navOpen && <div className="nav-scrim" onClick={() => setNavOpen(false)} />}
        <Sidebar view={view} onNav={nav} attention={attention} navOpen={navOpen} onClose={() => setNavOpen(false)}
                 connLost={connLost} onToggleConn={() => setConnLost((v) => !v)}
                 shellMode={shellMode} onSetShellMode={setShellMode} />
        <div className={"main" + (panel ? " ws" : "")}>
          <Topbar connLost={connLost} agentOffline={agentOffline} theme={theme} onCycleTheme={cycleTheme}
                  onToggleConn={() => setConnLost((v) => !v)} onOpenPalette={() => setPaletteOpen(true)} onNav={nav}
                  onOpenNav={() => setNavOpen(true)}
                  showRefresh={showRefresh} refreshing={refreshing} freshness={freshness} agentSummary={agentSummary} onRefreshData={refreshData} />

          {/* Connection-lost banner (assertive) — cached data stays; mutations disabled. */}
          {connLost && (
              <div className="conn-lost" role="alert">
                <span className="x"><Icon name="cloud-off" size={15} /></span>
                <span>Lost connection to the controller. Reconnecting…</span>
                <RetryCountdown />
                <span className="mono"
                      style={{ marginLeft: "auto", fontSize: "var(--text-caption)" }}>cached data shown · mutating actions disabled</span>
              </div>
          )}

          {/* Agent-offline cluster banner (assertive) — mandated whenever an agent is offline. */}
          {agentOffline && !connLost && (
              <div className="agent-banner" role="alert">
                <Icon name="triangle-alert" size={16} className="x" />
                <span className="msg">
              Agent on <span className="mono">{offlineNode.id}</span> is offline. Some actions are unavailable.
              <span className="faint"> Last contact: {offlineNode.lastSeen}.</span>
            </span>
                <button className="ba-link" onClick={() => openNode(offlineNode.id)}>View node<Icon name="arrow-right" size={14} /></button>
              </div>
          )}

          {/* Workspace: the page and the docked runtime panel. With a panel open
              .main stops scrolling, the top bar and banners stay put, and the
              page scrolls inside .content above the panel (push, not overlay). */}
          <div className="ws-body" ref={wsRef}>
            <main className="content" id="dl-main" role="main" ref={mainRef} tabIndex={-1}>
              {loading ? (
                  <Skeleton rows={view === "nodes" ? 3 : 6} />
              ) : (
                  <React.Fragment>
                    {view === "dashboard" &&
                        <Dashboard data={data} onOpenWorkload={openWorkload} onOpenNode={openNode} onOpenJob={openJob} onRefresh={doRefresh} onNav={nav}
                                   onReleaseInfo={doReleaseInfo} />}
                    {view === "workloads" &&
                        <Workloads data={data} onOpenWorkload={openWorkload} onLogs={openLogs} onTerminal={openTerminal} onInspect={openInspect}
                                   onRestart={doRestart} onRefresh={doRefresh} onMore={doMore} onForceRefresh={doForceRefresh} onStop={doStop}
                                   onCopy={doCopy} />}
                    {view === "workload" && selectedWorkload && (
                        <WorkloadDetail workload={selectedWorkload} data={data} onBack={() => nav("workloads")}
                                        onRefresh={doRefresh} onRestart={doRestart} onOpenLogs={openLogs} onOpenTerminal={openTerminal}
                                        onInspect={openInspect} onMore={doMore}
                                        onForceRefresh={doForceRefresh} onStop={doStop} onCopy={doCopy}
                                        onOpenContainer={openContainer} onOpenTask={openTaskInspect} onOpenNode={openNode}
                                        onContainerRestart={doContainerRestart} onContainerStop={doContainerStop}
                                        onContainerRemove={doContainerRemove} />
                    )}
                    {view === "container" && selectedContainer && (
                        <ContainerDetail container={selectedContainer} data={data} onBack={() => nav("containers")}
                                         onOpenWorkload={openWorkload} onOpenNode={openNode} onOpenContainer={openContainer}
                                         onOpenTask={openTaskInspect}
                                         onLogs={openLogs} onTerminal={openTerminal} onInspect={openInspect}
                                         onRestart={doContainerRestart} onStop={doContainerStop} onRemove={doContainerRemove} onCopy={doCopy} />
                    )}
                    {view === "containers" && <Containers data={data} onOpenContainer={openContainer} onOpenWorkload={openWorkload} onLogs={openLogs}
                                                          onTerminal={openTerminal} onRestart={doContainerRestart} />}
                    {view === "resources" &&
                        <Resources data={data} onPreflight={doPreflight} onToast={pushToast} onNav={nav} onOpenResource={openResource} />}
                    {view === "nodes" && <Nodes data={data} onOpenNode={openNode} onInspect={openNodeInspect} />}
                    {view === "node" && selectedNode && (
                        <NodeDetail node={selectedNode} data={data} onBack={() => nav("nodes")}
                                    onRunPrune={doRunPrune} onViewContainers={() => nav("containers")} onOpenAgentLogs={openAgentLogs}
                                    onOpenWorkload={openWorkload} onInspect={openNodeInspect} />
                    )}
                    {view === "maintenance" && (
                        <Maintenance data={data} runStates={jobRuns} onOpenJob={openJob} onRunJob={doRunJob}
                                     onDryRun={doDryRun} onNewJob={doNewJob} onNav={nav} />
                    )}
                    {view === "maintjob" && selectedJob && (
                        <MaintenanceDetail job={selectedJob} data={data} runState={jobRuns[selectedJob.id] || "idle"}
                                           onBack={() => nav("maintenance")} onRun={doRunJob} onDryRun={doDryRun}
                                           onToggleEnabled={doToggleJob} onEditSchedule={doEditSchedule} onDelete={doDeleteJob}
                                           onCopy={doCopy} onNav={nav} onOpenNode={openNode} />
                    )}
                    {view === "activity" &&
                        <Activity data={data} onOpenWorkload={openWorkload} onOpenNode={openNode} onOpenContainer={openContainer}
                                  onOpenJob={openJob} />}
                    {view === "settings" &&
                        <Settings key={settingsSection} data={data} initialSection={settingsSection} theme={theme} onTheme={setTheme}
                                  reducedMotion={reducedMotion} onReducedMotion={setReducedMotion} density={density}
                                  onDensity={setDensity} onRevokeAgent={doRevokeAgent} onEndSession={doEndSession}
                                  onOpenContainer={openContainer} onNav={nav} />}
                  </React.Fragment>
              )}
            </main>
            {panel && <RuntimePanel panel={panel} data={data} onClose={() => setPanel(null)} onOpenWorkload={(w) => openWorkload(w.id)}
                                    probeMode={shellMode} boundsRef={wsRef} />}
          </div>
        </div>

        {paletteOpen && <CommandPalette data={data} onClose={() => setPaletteOpen(false)}
                                        onNav={nav} onOpenWorkload={openWorkload} onOpenNode={openNode}
                                        onRestart={doRestart} onRefresh={doRefresh} onRecheck={doRecheck} onRunPrune={doRunPrune} />}
        {confirm && <ConfirmModal config={confirm} onCancel={() => setConfirm(null)} onConfirm={confirm.onConfirm} />}
        {dryRunJob && !confirm && (
            <DryRunSheet job={dryRunJob} data={data} onClose={() => setDryRunJob(null)}
                         onRunNow={() => {
                           const j = dryRunJob;
                           setDryRunJob(null);
                           doRunJob(j);
                         }} />
        )}
        {jobEditor && !confirm && (
            <JobEditor mode={jobEditor.mode} category={jobEditor.category} job={jobEditor.job}
                       onClose={() => setJobEditor(null)} onCreate={createJob}
                       onSave={(patch) => saveJobSchedule(jobEditor.job, patch)} />
        )}
        <Toasts toasts={toasts} onDismiss={(id) => setToasts((ts) => ts.filter((x) => x.id !== id))} />
      </div>
  );
}

ReactDOM.createRoot(document.getElementById("root")).render(<App />);

/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

/* @ds-bundle: {"format":3,"namespace":"DriftLockDesignSystem_2aa18d","components":[],"sourceHashes":{"ui_kits/console/App.jsx":"ba4fe665c75e","ui_kits/console/Dashboard.jsx":"075e86d33435","ui_kits/console/DatePicker.jsx":"30ab318b101d","ui_kits/console/MiscViews.jsx":"c8d98daea4e0","ui_kits/console/NodeDetail.jsx":"6736e4c42ccf","ui_kits/console/Overlays.jsx":"72164b96009d","ui_kits/console/RangePicker.jsx":"4e98691296d5","ui_kits/console/Resources.jsx":"1570ef8da8a8","ui_kits/console/Settings.jsx":"66b6a04f5d5d","ui_kits/console/Shell.jsx":"85a543c73560","ui_kits/console/TimePicker.jsx":"f0157daf0140","ui_kits/console/WorkloadDetail.jsx":"49ace354da55","ui_kits/console/Workloads.jsx":"583d40987f31","ui_kits/console/common.jsx":"966d4a40df68","ui_kits/console/data.js":"f8e1360999bd","ui_kits/console/icons.jsx":"1d0c09e674df","ui_kits/console/pickers-utils.js":"eade578905d9","ui_kits/web/Landing.jsx":"bc70a9004f4e"},"inlinedExternals":[],"unexposedExports":[]} */

(() => {

  const __ds_ns = (window.DriftLockDesignSystem_2aa18d = window.DriftLockDesignSystem_2aa18d || {});

  const __ds_scope = {};

  (__ds_ns.__errors = __ds_ns.__errors || []);

// ui_kits/console/App.jsx
  try {
    (() => {
      /* App — orchestrates views, navigation, confirmations, drawer & toasts.
   Nav taxonomy + chord shortcuts are canonical (navigation.md / keyboard-shortcuts.md). */
      const {
        useState,
        useEffect,
        useCallback,
        useRef
      } = React;

      function App() {
        const [theme, setTheme] = useState("system");
        const [reducedMotion, setReducedMotion] = useState(false);
        const [view, setView] = useState("dashboard");
        const [selectedId, setSelectedId] = useState(null);
        const [selectedNodeId, setSelectedNodeId] = useState(null);
        const [workloads, setWorkloads] = useState(() => DL.workloads.map(w => ({
          ...w
        })));
        const [confirm, setConfirm] = useState(null);
        const [panel, setPanel] = useState(null);
        const [toasts, setToasts] = useState([]);
        const [loading, setLoading] = useState(true);
        const [connLost, setConnLost] = useState(false);
        const [paletteOpen, setPaletteOpen] = useState(false);
        const [navOpen, setNavOpen] = useState(false);
        // Manual backend re-sync: refreshing state + last-success timestamp, plus a
        // slow clock so the topbar freshness label stays roughly current without
        // re-rendering the whole tree on every tick.
        const [refreshing, setRefreshing] = useState(false);
        const [lastRefresh, setLastRefresh] = useState(() => Date.now());
        const [clock, setClock] = useState(() => Date.now());
        const mainRef = useRef(null);
        const data = {
          ...DL,
          workloads
        };
        const selectedWorkload = workloads.find(w => w.id === selectedId);
        const selectedNode = DL.nodes.find(n => n.id === selectedNodeId);
        const offlineNode = DL.nodes.find(n => n.agent === "offline");
        const problemCount = computeProblems(data).length;

        // System (default) follows prefers-color-scheme live; Light/Dark are explicit
        // overrides (theming-and-i18n.md · review 11.1).
        useEffect(() => {
          const mql = window.matchMedia("(prefers-color-scheme: light)");
          const apply = () => {
            const resolved = theme === "system" ? mql.matches ? "light" : "dark" : theme;
            document.documentElement.setAttribute("data-theme", resolved);
          };
          apply();
          if (theme === "system") {
            mql.addEventListener("change", apply);
            return () => mql.removeEventListener("change", apply);
          }
        }, [theme]);
        useEffect(() => {
          document.documentElement.toggleAttribute("data-reduce-motion", reducedMotion);
        }, [reducedMotion]);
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
          let wraps = [];
          const raf = requestAnimationFrame(() => {
            wraps = [...root.querySelectorAll(".tbl-wrap")];
            const upd = w => {
              const scrollable = w.scrollWidth - w.clientWidth > 1;
              const atRight = w.scrollLeft + w.clientWidth >= w.scrollWidth - 1;
              w.classList.toggle("show-pin-shadow", scrollable && !atRight);
            };
            wraps.forEach(w => {
              w.__upd = () => upd(w);
              upd(w);
              w.addEventListener("scroll", w.__upd, {
                passive: true
              });
            });
          });
          const onResize = () => wraps.forEach(w => w.__upd && w.__upd());
          window.addEventListener("resize", onResize);
          return () => {
            cancelAnimationFrame(raf);
            window.removeEventListener("resize", onResize);
            wraps.forEach(w => w.__upd && w.removeEventListener("scroll", w.__upd));
          };
        }, [view, loading]);
        const pushToast = useCallback(t => {
          const id = Math.random().toString(36).slice(2);
          setToasts(ts => [...ts, {
            ...t,
            id
          }]);
          if (!t.sticky) setTimeout(() => setToasts(ts => ts.filter(x => x.id !== id)), 4000);
        }, []);

        // Quick theme cycle from the top bar: System → Light → Dark → System.
        // Mirrors the explicit selector under Settings → Appearance (same state).
        const cycleTheme = useCallback(() => setTheme(t => t === "system" ? "light" : t === "light" ? "dark" : "system"), []);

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
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: "Data refreshed",
              msg: "In sync with the controller."
            });
          }, 900);
        }, [connLost, refreshing, pushToast]);
        const nav = useCallback(v => {
          setView(v);
          setSelectedId(null);
          setSelectedNodeId(null);
        }, []);
        const openWorkload = id => {
          setSelectedId(id);
          setView("workload");
        };
        const openNode = id => {
          setSelectedNodeId(id);
          setView("node");
        };

        /* ---- Global keyboard: g-chord nav, /, Ctrl/Cmd+K, Esc (keyboard-shortcuts.md) ---- */
        useEffect(() => {
          let chord = false,
              timer = null;
          const inField = el => el && (/(input|textarea|select)/i.test(el.tagName) || el.isContentEditable);
          const onKey = e => {
            if ((e.key === "k" || e.key === "K") && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              setPaletteOpen(true);
              return;
            }
            if (inField(e.target)) return;
            if (e.key === "Escape") {
              setPaletteOpen(false);
              setConfirm(null);
              setPanel(null);
              setNavOpen(false);
              return;
            }
            if (e.key === "/") {
              e.preventDefault();
              setPaletteOpen(true);
              return;
            }
            if (chord) {
              const dest = (NAV.find(n => n.chord === e.key.toLowerCase()) || {}).id;
              if (dest) {
                nav(dest);
              }
              chord = false;
              clearTimeout(timer);
              return;
            }
            if (e.key === "g") {
              chord = true;
              timer = setTimeout(() => chord = false, 1000);
            }
          };
          window.addEventListener("keydown", onKey);
          return () => window.removeEventListener("keydown", onKey);
        }, [nav]);

        /* ---- Confirmations / preflight ---- */
        // Refresh digest replaces running runtime state, so it gets the dangerous-action
        // preflight (actions-and-edge-cases.md · review 4.2): the new digest target and
        // the rolling-restart cost are surfaced before the user commits.
        const doRefresh = w => setConfirm({
          kind: "primary",
          icon: "refresh-cw",
          preflight: true,
          title: `Refresh digest for ${w.id}?`,
          body: `The reference <b>${w.image}</b> resolves to a newer digest. This is a same-reference digest refresh, <b>not</b> a version upgrade.`,
          usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
          protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
          lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
          newDigest: fmtDigest(w.remote || w.declared),
          willHappen: `DriftLock pulls the new digest and performs a rolling restart of ${w.replicas[1]}/${w.replicas[1]} task(s).`,
          scope: "Infrastructure as Code will not be changed.",
          confirmLabel: "Refresh digest",
          onConfirm: () => {
            setWorkloads(arr => arr.map(x => x.id === w.id ? {
              ...x,
              update: "current",
              running: x.remote || x.declared,
              lastAction: "digest refreshed just now"
            } : x));
            setConfirm(null);
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Refreshed digest for ${w.id}`,
              msg: `Now runs the declared digest.`,
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          }
        });
        const doCopy = (text, what) => {
          try {
            navigator.clipboard && navigator.clipboard.writeText(text);
          } catch (e) {
          }
          pushToast({
            kind: "ok",
            icon: "copy",
            title: `Copied ${what || "to clipboard"}`,
            msg: `<span class="mono">${text}</span>`
          });
        };

        // Force refresh against policy (overflow → preflight). Overrides a pinned /
        // monitor-only policy for one run; IaC and the standing policy are untouched.
        const doForceRefresh = w => setConfirm({
          kind: "danger",
          icon: "refresh-cw",
          preflight: true,
          title: `Force refresh ${w.id} against policy?`,
          usedBy: `${w.replicas[1]} task(s) on ${w.nodes.join(", ")}`,
          protectedLabels: w.update === "pinned" ? "policy: pinned tag" : w.update === "monitor" ? "policy: monitor-only" : "policy: do-not-auto-update",
          lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
          newDigest: fmtDigest(w.remote || w.running || w.declared),
          willHappen: `DriftLock pulls the latest digest and rolls ${w.replicas[1]}/${w.replicas[1]} task(s), overriding the policy for this run only.`,
          body: `<b>${w.id}</b> is governed by a policy that normally blocks automatic refresh. Forcing it overrides that policy <b>this one time</b>.`,
          scope: "Runtime action — your declared IaC and the standing policy are not changed.",
          confirmLabel: "Force refresh",
          confirmIcon: "refresh-cw",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Forced refresh for ${w.id}`,
              msg: "Policy overridden for this run.",
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          }
        });

        // Stop (standalone only) → preflight.
        const doStop = w => setConfirm({
          kind: "danger",
          icon: "square",
          preflight: true,
          title: `Stop ${w.id}?`,
          usedBy: `${w.replicas[1]} container(s) on ${w.nodes.join(", ")}`,
          protectedLabels: "—",
          lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
          willHappen: "The standalone container is stopped. It is not removed and can be started again.",
          body: `Stopping <b>${w.id}</b> halts the container. Nothing will reconcile it back — it is standalone.`,
          scope: "Runtime only — your declared IaC is not edited.",
          confirmLabel: "Stop",
          confirmIcon: "square",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "info",
              icon: "loader",
              title: `Stopping ${w.id}…`
            });
          }
        });

        // Restart-is-technically-an-update: keep the label "Restart" but spell it out.
        const doRestart = w => setConfirm({
          kind: "primary",
          icon: "rotate-cw",
          title: `Restart ${w.id}?`,
          body: `This will force a <b>rolling task recreation</b> using the existing service definition. It does not change the declared image, replicas, mounts, labels, or networks.`,
          scope: "Runtime only — your declared state is untouched.",
          confirmLabel: "Restart",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Restarted ${w.id}`,
              msg: `Rolling · ${w.replicas[1]} task(s)`,
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          }
        });

        // Overflow (⋯) → dangerous-action preflight for a workload (Remove / Force refresh).
        const doMore = w => setConfirm({
          kind: "danger",
          icon: "alert-triangle",
          preflight: true,
          title: `Remove ${w.id}?`,
          usedBy: `${w.nodes.length} node(s) · ${w.replicas[1]} task(s)`,
          protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
          lastSeen: w.lastAction || "active now",
          willHappen: w.type === "Swarm" ? "Swarm will immediately attempt to reconcile this service back to its declared state." : "The container is removed. Compose/IaC may recreate it on the next apply.",
          body: `Removing <b>${w.id}</b> affects running state. Review what depends on it before continuing.`,
          scope: "This is a runtime action. Your declared IaC is the source of truth and is not edited.",
          confirmLabel: "Remove",
          confirmIcon: "trash-2",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "info",
              icon: "loader",
              title: `Removing ${w.id}…`
            });
          }
        });
        const doRun = m => setConfirm({
          kind: m.id === "prune" ? "danger" : "primary",
          icon: m.id === "prune" ? "trash-2" : "play",
          preflight: m.id === "prune",
          title: `Run “${m.name}” now?`,
          usedBy: m.scope,
          protectedLabels: "running resources (never touched)",
          lastSeen: "scheduled " + m.next,
          willHappen: m.id === "prune" ? "Stopped containers, dangling images, and build cache are removed across the cluster." : "The job runs immediately, outside its schedule.",
          body: m.id === "prune" ? `Prune removes <b>stopped containers and dangling images</b> across the cluster. Running resources are never touched.` : `Runs the job immediately against <b>${m.scope}</b> outside its schedule.`,
          scope: "Declared workloads and IaC are never affected.",
          confirmLabel: m.id === "prune" ? "Run prune" : "Run now",
          confirmIcon: m.id === "prune" ? "trash-2" : "play",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "info",
              icon: "loader",
              title: `${m.name} started`,
              msg: m.scope
            });
          }
        });
        const doRunPrune = n => setConfirm({
          kind: "danger",
          icon: "trash-2",
          preflight: true,
          title: `Run prune on ${n.id}?`,
          usedBy: `node ${n.id}`,
          protectedLabels: "running containers, named volumes",
          lastSeen: "agent " + n.lastSeen,
          willHappen: `Reclaims ${n.disk.reclaimable} — stopped containers, dangling images, build cache. Running resources are never touched.`,
          body: `Prune reclaims <b>${n.disk.reclaimable}</b> on <b>${n.id}</b>.`,
          scope: "Runtime only — declared workloads and IaC are never affected.",
          confirmLabel: "Run prune",
          confirmIcon: "trash-2",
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
        const doPreflight = r => setConfirm({
          kind: "danger",
          icon: "alert-triangle",
          preflight: true,
          title: `Remove ${r.kind} “${r.name}”?`,
          usedBy: "no active consumers",
          protectedLabels: "—",
          lastSeen: "not in use",
          willHappen: `The ${r.kind} is deleted. This cannot be undone.`,
          body: `Removing the ${r.kind} <b>${r.name}</b>. DriftLock verified it has no active consumers.`,
          scope: "Runtime resource removal — your declared IaC is not edited.",
          confirmLabel: "Remove",
          confirmIcon: "trash-2",
          onConfirm: () => {
            setConfirm(null);
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Removed ${r.name}`
            });
          }
        });

        // Informational “new release available” toast (release variant — never an
        // action; adoption happens through IaC). Surfaced from the dashboard.
        const doReleaseInfo = w => pushToast({
          kind: "release",
          icon: "arrow-up-circle",
          title: "New release available · informational",
          msg: `<span class="mono">${w.id}</span> ${w.major[1]} was published. DriftLock won’t upgrade — update your IaC to adopt it.`
        });

        // Action-failed demonstration handled via the offline-node toast on recheck (palette command).
        const doRecheck = () => {
          if (offlineNode) {
            pushToast({
              kind: "danger",
              icon: "circle-x",
              title: "Image check incomplete",
              sticky: true,
              msg: `Couldn’t reach <span class="mono">${offlineNode.id}</span> — agent offline. Workloads on that node were skipped.`,
              actions: [{
                label: "Retry",
                icon: "refresh-cw",
                onClick: () => pushToast({
                  kind: "info",
                  icon: "loader",
                  title: "Retrying image check…"
                })
              }, {
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          } else {
            pushToast({
              kind: "info",
              icon: "loader",
              title: "Re-checking images…",
              msg: "All workloads across the cluster"
            });
          }
        };
        const openLogs = w => setPanel({
          service: w,
          mode: "logs"
        });
        const openTerminal = w => setPanel({
          service: w,
          mode: "terminal"
        });
        const openInspect = w => setPanel({
          service: w,
          mode: "inspect"
        });
        const openAgentLogs = n => setPanel({
          service: {
            id: n.id + " · agent",
            image: "driftlock-agent",
            logsAvailable: true,
            replicas: [1, 1],
            nodes: [n.id]
          },
          mode: "logs"
        });
        const agentOffline = !!offlineNode;

        // Compact freshness label for the topbar refresh control.
        const freshness = (() => {
          const s = Math.max(0, Math.round((clock - lastRefresh) / 1000));
          if (s < 45) return "just now";
          const m = Math.round(s / 60);
          if (m < 60) return m + "m ago";
          return Math.round(m / 60) + "h ago";
        })();
        // Refresh lives in the top bar on every screen EXCEPT Settings (nothing to
        // re-sync) and while a drawer is open (logs / terminal / inspect own their
        // own streaming refresh).
        const showRefresh = view !== "settings" && !panel;
        return /*#__PURE__*/React.createElement("div", {
          className: "app" + (navOpen ? " nav-open" : "")
        }, /*#__PURE__*/React.createElement("a", {
          href: "#dl-main",
          className: "skip-link"
        }, "Skip to content"), navOpen && /*#__PURE__*/React.createElement("div", {
          className: "nav-scrim",
          onClick: () => setNavOpen(false)
        }), /*#__PURE__*/React.createElement(Sidebar, {
          view: view,
          onNav: nav,
          problemCount: problemCount,
          navOpen: navOpen,
          onClose: () => setNavOpen(false)
        }), /*#__PURE__*/React.createElement("div", {
          className: "main"
        }, /*#__PURE__*/React.createElement(Topbar, {
          connLost: connLost,
          agentOffline: agentOffline,
          theme: theme,
          onCycleTheme: cycleTheme,
          onToggleConn: () => setConnLost(v => !v),
          onOpenPalette: () => setPaletteOpen(true),
          onNav: nav,
          onOpenNav: () => setNavOpen(true),
          showRefresh: showRefresh,
          refreshing: refreshing,
          freshness: freshness,
          onRefreshData: refreshData
        }), connLost && /*#__PURE__*/React.createElement("div", {
          className: "conn-lost",
          role: "alert"
        }, /*#__PURE__*/React.createElement("span", {
          className: "x"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "cloud-off",
          size: 15
        })), /*#__PURE__*/React.createElement("span", null, "Lost connection to the controller. Reconnecting\u2026"), /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            marginLeft: "auto",
            fontSize: "var(--text-caption)"
          }
        }, "cached data shown \xB7 mutating actions disabled")), agentOffline && !connLost && /*#__PURE__*/React.createElement("div", {
          className: "agent-banner",
          role: "alert"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "triangle-alert",
          size: 16,
          className: "x"
        }), /*#__PURE__*/React.createElement("span", {
          className: "msg"
        }, "Agent on ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, offlineNode.id), " is offline. Some actions are unavailable.", /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, " Last contact: ", offlineNode.lastSeen, ".")), /*#__PURE__*/React.createElement("button", {
          className: "ba-link",
          onClick: () => openNode(offlineNode.id)
        }, "View node", /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-right",
          size: 14
        }))), /*#__PURE__*/React.createElement("main", {
          className: "content",
          id: "dl-main",
          role: "main",
          ref: mainRef,
          tabIndex: -1
        }, loading ? /*#__PURE__*/React.createElement(Skeleton, {
          rows: view === "nodes" ? 3 : 6
        }) : /*#__PURE__*/React.createElement(React.Fragment, null, view === "dashboard" && /*#__PURE__*/React.createElement(Dashboard, {
          data: data,
          onOpenWorkload: openWorkload,
          onOpenNode: openNode,
          onRefresh: doRefresh,
          onNav: nav,
          onReleaseInfo: doReleaseInfo
        }), view === "workloads" && /*#__PURE__*/React.createElement(Workloads, {
          data: data,
          onOpenWorkload: openWorkload,
          onLogs: openLogs,
          onTerminal: openTerminal,
          onInspect: openInspect,
          onRestart: doRestart,
          onRefresh: doRefresh,
          onMore: doMore,
          onForceRefresh: doForceRefresh,
          onStop: doStop,
          onCopy: doCopy
        }), view === "workload" && selectedWorkload && /*#__PURE__*/React.createElement(WorkloadDetail, {
          workload: selectedWorkload,
          data: data,
          onBack: () => nav("workloads"),
          onRefresh: doRefresh,
          onRestart: doRestart,
          onOpenLogs: openLogs,
          onOpenTerminal: openTerminal,
          onInspect: openInspect,
          onMore: doMore,
          onForceRefresh: doForceRefresh,
          onStop: doStop,
          onCopy: doCopy
        }), view === "containers" && /*#__PURE__*/React.createElement(Containers, {
          data: data,
          onOpenWorkload: openWorkload,
          onLogs: openLogs,
          onTerminal: openTerminal,
          onRestart: doRestart
        }), view === "resources" && /*#__PURE__*/React.createElement(Resources, {
          data: data,
          onPreflight: doPreflight
        }), view === "nodes" && /*#__PURE__*/React.createElement(Nodes, {
          data: data,
          onOpenNode: openNode
        }), view === "node" && selectedNode && /*#__PURE__*/React.createElement(NodeDetail, {
          node: selectedNode,
          data: data,
          onBack: () => nav("nodes"),
          onRunPrune: doRunPrune,
          onViewContainers: () => nav("containers"),
          onOpenAgentLogs: openAgentLogs
        }), view === "maintenance" && /*#__PURE__*/React.createElement(Maintenance, {
          data: data,
          onRun: doRun
        }), view === "activity" && /*#__PURE__*/React.createElement(Activity, {
          data: data
        }), view === "settings" && /*#__PURE__*/React.createElement(Settings, {
          theme: theme,
          onTheme: setTheme,
          reducedMotion: reducedMotion,
          onReducedMotion: setReducedMotion
        })))), paletteOpen && /*#__PURE__*/React.createElement(CommandPalette, {
          data: data,
          onClose: () => setPaletteOpen(false),
          onNav: nav,
          onOpenWorkload: openWorkload,
          onOpenNode: openNode,
          onRestart: doRestart,
          onRefresh: doRefresh,
          onRecheck: doRecheck,
          onRunPrune: doRunPrune
        }), confirm && /*#__PURE__*/React.createElement(ConfirmModal, {
          config: confirm,
          onCancel: () => setConfirm(null),
          onConfirm: confirm.onConfirm
        }), panel && /*#__PURE__*/React.createElement(LogsDrawer, {
          panel: panel,
          data: data,
          onClose: () => setPanel(null)
        }), /*#__PURE__*/React.createElement(Toasts, {
          toasts: toasts,
          onDismiss: id => setToasts(ts => ts.filter(x => x.id !== id))
        }));
      }

      ReactDOM.createRoot(document.getElementById("root")).render(/*#__PURE__*/React.createElement(App, null));
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/App.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Dashboard.jsx
  try {
    (() => {
      /* Dashboard — exception-first (dashboard.md). Answers "what needs my attention?"
   A small inventory strip for orientation; everything else serves exceptions:
   Problems (clickable rows) → Available maintenance → Recent activity. */

      /* Compute the actionable problem set from runtime state. */
      function computeProblems(data) {
        const out = [];
        data.workloads.forEach(w => {
          if (w.status === "failed") out.push({
            kind: "failed-task",
            icon: "circle-x",
            sev: "danger",
            title: w.id,
            detail: w.health || "task failed",
            view: "workload",
            id: w.id
          });
          if (w.flags && w.flags.includes("rollback-detected")) out.push({
            kind: "rolled-back",
            icon: "undo-2",
            sev: "danger",
            title: w.id,
            detail: "rolled back from a newer spec",
            view: "workload",
            id: w.id
          });
        });
        data.nodes.forEach(n => {
          if (n.agent === "offline") out.push({
            kind: "agent-offline",
            icon: "wifi-off",
            sev: "warn",
            title: n.id,
            detail: "agent offline · last contact " + n.lastSeen,
            view: "node",
            id: n.id
          });
          if (n.agent !== "offline" && n.disk && parseFloat(n.disk.reclaimable) > 5) out.push({
            kind: "disk-pressure",
            icon: "hard-drive",
            sev: "warn",
            title: n.id,
            detail: n.disk.reclaimable + " reclaimable",
            view: "node",
            id: n.id
          });
        });
        return out;
      }

      function InventoryStrip({
                                data
                              }) {
        const running = data.containers.filter(c => c.state === "running").length;
        const total = data.containers.length;
        const onlineAgents = data.nodes.filter(n => n.agent !== "offline").length;
        const items = [["Nodes", data.nodes.length, "server"], ["Workloads", data.workloads.length, "boxes"],
          // Exception-first: surface healthy/total, not a bare running count (review 2.4).
          ["Containers", running + " / " + total, "container"], ["Agents", onlineAgents + " / " + data.nodes.length, "radio"]];
        return /*#__PURE__*/React.createElement("div", {
          className: "inv-strip",
          "aria-label": "Inventory"
        }, items.map(([k, v, ic]) => /*#__PURE__*/React.createElement("div", {
          className: "inv-item",
          key: k
        }, /*#__PURE__*/React.createElement("span", {
          className: "ik"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: ic,
          size: 13,
          className: "faint"
        }), k), /*#__PURE__*/React.createElement("span", {
          className: "iv"
        }, v))));
      }

      function Dashboard({
                           data,
                           onOpenWorkload,
                           onOpenNode,
                           onRefresh,
                           onNav,
                           onReleaseInfo
                         }) {
        const problems = computeProblems(data);
        const digestRefreshes = data.workloads.filter(w => w.update === "available");
        const majors = data.workloads.filter(w => w.update === "major");
        const reclaimable = data.nodes.filter(n => n.prune).reduce((a, n) => a + parseFloat(n.disk.reclaimable || 0), 0);
        const go = p => p.view === "node" ? onOpenNode(p.id) : onOpenWorkload(p.id);
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Dashboard"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "What needs your attention \xB7 last checked 4m ago"))), /*#__PURE__*/React.createElement(InventoryStrip, {
          data: data
        }), /*#__PURE__*/React.createElement("section", {
          className: "dash-section",
          "aria-label": "Problems"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dash-h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "triangle-alert",
          size: 15
        }), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Problems"), /*#__PURE__*/React.createElement("span", {
          className: "count"
        }, problems.length)), problems.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "shield-check",
          title: "Nothing needs your attention.",
          body: "No failed tasks, rollbacks, offline agents, or disk pressure across the cluster."
        }) : /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, problems.map((p, i) => /*#__PURE__*/React.createElement("button", {
          key: i,
          className: "prob-row",
          onClick: () => go(p)
        }, /*#__PURE__*/React.createElement("span", {
          className: "prob-ic " + p.sev
        }, /*#__PURE__*/React.createElement(Icon, {
          name: p.icon,
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "prob-main"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, p.title), /*#__PURE__*/React.createElement("span", {
          className: "dt"
        }, p.detail)), /*#__PURE__*/React.createElement("span", {
          className: "prob-tag " + p.sev
        }, p.kind.replace(/-/g, " ")), /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 16,
          className: "faint"
        }))))), /*#__PURE__*/React.createElement("section", {
          className: "dash-section",
          "aria-label": "Available maintenance"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dash-h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "calendar-clock",
          size: 15
        }), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Available maintenance")), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, digestRefreshes.map(w => /*#__PURE__*/React.createElement("div", {
          key: w.id,
          className: "maint-opp"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mo-ic info"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-down-circle",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "mo-main"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, w.id, " \xB7 Digest refresh available"), /*#__PURE__*/React.createElement("span", {
          className: "dt"
        }, "Same reference, new digest \u2014 DriftLock can apply this.")), /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          onClick: () => onRefresh(w)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 14
        }), "Refresh digest"))), majors.map(w => /*#__PURE__*/React.createElement("div", {
          key: w.id,
          className: "maint-opp"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mo-ic neutral"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-circle",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "mo-main"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, w.id, " \xB7 New major available \u2014 ", w.major[0], " \u2192 ", w.major[1]), /*#__PURE__*/React.createElement("span", {
          className: "dt"
        }, "Informational only: DriftLock will not upgrade. Update your IaC to adopt.")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => onReleaseInfo ? onReleaseInfo(w) : onOpenWorkload(w.id)
        }, "How to adopt", /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-circle",
          size: 14
        })))), /*#__PURE__*/React.createElement("div", {
          className: "maint-opp"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mo-ic neutral"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "mo-main"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, "Prune reclaimable space \u2014 ~", reclaimable.toFixed(1), " GB cluster-wide"), /*#__PURE__*/React.createElement("span", {
          className: "dt"
        }, "Stopped containers, dangling images, and build cache. Running resources are never touched.")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => onNav("maintenance")
        }, "Preview & run prune", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 14
        }))))), /*#__PURE__*/React.createElement("section", {
          className: "dash-section",
          "aria-label": "Recent activity"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dash-h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 15
        }), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Recent activity"), /*#__PURE__*/React.createElement("button", {
          className: "dash-link",
          onClick: () => onNav("activity")
        }, "View all", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 13
        }))), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement(ActivityRows, {
          rows: data.activity.slice(0, 5),
          compact: true,
          onNav: onNav
        }))));
      }

      Object.assign(window, {
        Dashboard,
        computeProblems
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Dashboard.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/DatePicker.jsx
  try {
    (() => {
      /* ============================================================================
   <Calendar> + <DatePicker> — DriftLock design-system date components
   Calendar is the reusable month grid (keyboard-navigable, ARIA grid roles).
   DatePicker wraps it with a parsing text input + popover/inline presentation,
   validation states, min/max + disabledDate constraints, and clearing.
   Controlled (value) or uncontrolled (defaultValue). Exports to window.
   ============================================================================ */
      const {
        useState: _dpState,
        useEffect: _dpEffect,
        useRef: _dpRef,
        useMemo: _dpMemo,
        useCallback: _dpCb
      } = React;
      const _P = () => window.DLPick;

      /* ---- Calendar — the month grid ------------------------------------------ */
      function Calendar({
                          month,
                          onMonthChange,
                          selected,
                          onSelect,
                          min,
                          max,
                          disabledDate,
                          firstDayOfWeek = 0,
                          showWeekNumbers = false,
                          locale,
                          today = new Date(),
                          autoFocus = false,
                          rangePreview = null
                        }) {
        const P = _P();
        const L = P.localeLabels(locale);
        const [focusDate, setFocusDate] = _dpState(() => selected || P.clampDate(today, P.toDate(min), P.toDate(max)));
        const [picking, setPicking] = _dpState(null); // null | "month" | "year"
        const gridRef = _dpRef(null);
        const minD = P.toDate(min) && P.startOfDay(P.toDate(min));
        const maxD = P.toDate(max) && P.startOfDay(P.toDate(max));
        _dpEffect(() => {
          if (selected) setFocusDate(selected);
        }, [selected && selected.getTime()]);
        const isDisabled = _dpCb(d => {
          const sd = P.startOfDay(d);
          if (minD && sd < minD) return true;
          if (maxD && sd > maxD) return true;
          if (disabledDate && disabledDate(d)) return true;
          return false;
        }, [minD && minD.getTime(), maxD && maxD.getTime(), disabledDate]);
        const weeks = P.monthGrid(month, firstDayOfWeek);
        const dow = Array.from({
          length: 7
        }, (_, i) => L.daysNarrow[(i + firstDayOfWeek) % 7]);
        const dowFull = Array.from({
          length: 7
        }, (_, i) => L.days[(i + firstDayOfWeek) % 7]);
        const moveFocus = next => {
          if (next.getMonth() !== month.getMonth() || next.getFullYear() !== month.getFullYear()) {
            onMonthChange(new Date(next.getFullYear(), next.getMonth(), 1));
          }
          setFocusDate(next);
          requestAnimationFrame(() => {
            const el = gridRef.current && gridRef.current.querySelector("[data-focus=\"1\"]");
            if (el) el.focus();
          });
        };
        const onKey = (e, d) => {
          let next = null;
          switch (e.key) {
            case "ArrowLeft":
              next = P.addDays(d, -1);
              break;
            case "ArrowRight":
              next = P.addDays(d, 1);
              break;
            case "ArrowUp":
              next = P.addDays(d, -7);
              break;
            case "ArrowDown":
              next = P.addDays(d, 7);
              break;
            case "PageUp":
              next = P.addMonths(d, e.shiftKey ? -12 : -1);
              break;
            case "PageDown":
              next = P.addMonths(d, e.shiftKey ? 12 : 1);
              break;
            case "Home":
              next = P.addDays(d, -((d.getDay() - firstDayOfWeek + 7) % 7));
              break;
            case "End":
              next = P.addDays(d, 6 - (d.getDay() - firstDayOfWeek + 7) % 7);
              break;
            case "Enter":
            case " ":
              e.preventDefault();
              if (!isDisabled(d)) onSelect(d);
              return;
            default:
              return;
          }
          e.preventDefault();
          next = P.clampDate(next, minD, maxD);
          moveFocus(next);
        };

        // Year selector range (12 years centred on view)
        const baseYear = month.getFullYear();
        const years = Array.from({
          length: 12
        }, (_, i) => baseYear - 5 + i);
        return /*#__PURE__*/React.createElement("div", {
          className: "dl-cal",
          role: "group",
          "aria-label": "Calendar"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-cal-head"
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-cal-nav",
          "aria-label": "Previous month",
          onClick: () => onMonthChange(P.addMonths(month, -1))
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 16
        })), /*#__PURE__*/React.createElement("div", {
          className: "dl-cal-title"
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-cal-mtitle",
          "aria-label": "Choose month",
          onClick: () => setPicking(picking === "month" ? null : "month")
        }, L.months[month.getMonth()]), /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-cal-mtitle",
          "aria-label": "Choose year",
          onClick: () => setPicking(picking === "year" ? null : "year")
        }, month.getFullYear())), /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-cal-nav",
          "aria-label": "Next month",
          onClick: () => onMonthChange(P.addMonths(month, 1))
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 16
        }))), picking === "month" ? /*#__PURE__*/React.createElement("div", {
          className: "dl-cal-quick",
          role: "listbox",
          "aria-label": "Month"
        }, L.monthsShort.map((m, i) => /*#__PURE__*/React.createElement("button", {
          type: "button",
          key: m,
          role: "option",
          "aria-selected": i === month.getMonth(),
          className: "dl-quick-cell" + (i === month.getMonth() ? " sel" : ""),
          onClick: () => {
            onMonthChange(new Date(month.getFullYear(), i, 1));
            setPicking(null);
          }
        }, m))) : picking === "year" ? /*#__PURE__*/React.createElement("div", {
          className: "dl-cal-quick",
          role: "listbox",
          "aria-label": "Year"
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-quick-cell nav",
          "aria-label": "Earlier years",
          onClick: () => onMonthChange(P.addMonths(month, -12 * 12))
        }, "\xAB"), years.map(y => /*#__PURE__*/React.createElement("button", {
          type: "button",
          key: y,
          role: "option",
          "aria-selected": y === month.getFullYear(),
          className: "dl-quick-cell" + (y === month.getFullYear() ? " sel" : ""),
          onClick: () => {
            onMonthChange(new Date(y, month.getMonth(), 1));
            setPicking(null);
          }
        }, y)), /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-quick-cell nav",
          "aria-label": "Later years",
          onClick: () => onMonthChange(P.addMonths(month, 12 * 12))
        }, "\xBB")) : /*#__PURE__*/React.createElement("table", {
          className: "dl-cal-grid",
          role: "grid",
          ref: gridRef
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", {
          role: "row"
        }, showWeekNumbers && /*#__PURE__*/React.createElement("th", {
          className: "dl-wk",
          "aria-label": "Week number"
        }, "Wk"), dow.map((d, i) => /*#__PURE__*/React.createElement("th", {
          key: i,
          scope: "col",
          abbr: dowFull[i]
        }, d)))), /*#__PURE__*/React.createElement("tbody", null, weeks.map((row, wi) => /*#__PURE__*/React.createElement("tr", {
          role: "row",
          key: wi
        }, showWeekNumbers && /*#__PURE__*/React.createElement("td", {
          className: "dl-wk",
          role: "rowheader"
        }, P.isoWeek(row[0])), row.map(d => {
          const out = d.getMonth() !== month.getMonth();
          const dis = isDisabled(d);
          const sel = P.isSameDay(d, selected);
          const isToday = P.isSameDay(d, today);
          const isFocus = P.isSameDay(d, focusDate);
          let inRange = false,
              isEnd = false;
          if (rangePreview && rangePreview.from && rangePreview.to) {
            const sd = P.startOfDay(d).getTime();
            inRange = sd >= P.startOfDay(rangePreview.from).getTime() && sd <= P.startOfDay(rangePreview.to).getTime();
            isEnd = P.isSameDay(d, rangePreview.from) || P.isSameDay(d, rangePreview.to);
          }
          return /*#__PURE__*/React.createElement("td", {
            role: "gridcell",
            key: d.getTime(),
            "aria-selected": sel,
            className: "dl-day-cell" + (inRange ? " in-range" : "") + (isEnd ? " range-end" : "")
          }, /*#__PURE__*/React.createElement("button", {
            type: "button",
            className: "dl-day" + (sel ? " sel" : "") + (out ? " out" : "") + (isToday ? " today" : ""),
            "data-focus": isFocus ? "1" : undefined,
            tabIndex: isFocus ? 0 : -1,
            disabled: dis,
            "aria-disabled": dis,
            "aria-label": P.formatDate(d, "dddd, MMMM D, YYYY", locale) + (isToday ? " (today)" : ""),
            "aria-current": isToday ? "date" : undefined,
            onKeyDown: e => onKey(e, d),
            onClick: () => !dis && onSelect(d)
          }, /*#__PURE__*/React.createElement("span", null, d.getDate())));
        }))))), /*#__PURE__*/React.createElement("div", {
          className: "dl-cal-foot"
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-cal-today",
          disabled: isDisabled(today),
          onClick: () => {
            onMonthChange(new Date(today.getFullYear(), today.getMonth(), 1));
            if (!isDisabled(today)) onSelect(today);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "calendar-check",
          size: 13
        }), "Today")));
      }

      /* ---- DatePicker --------------------------------------------------------- */
      function DatePicker({
                            value,
                            defaultValue,
                            onChange,
                            displayFormat = "MMM D, YYYY",
                            valueFormat = "YYYY-MM-DD",
                            min,
                            max,
                            disabledDate,
                            firstDayOfWeek = 0,
                            showWeekNumbers = false,
                            locale,
                            clearable = true,
                            placeholder = "Select date…",
                            state,
                            readOnly = false,
                            disabled = false,
                            presentation = "popover",
                            label,
                            hint,
                            calendarIcon = true,
                            id,
                            name,
                            autoFocus,
                            onOpenChange,
                            align = "start"
                          }) {
        const P = _P();
        const controlled = value !== undefined;
        const initial = P.toDate(controlled ? value : defaultValue);
        const [innerVal, setInnerVal] = _dpState(initial);
        const selected = controlled ? P.toDate(value) : innerVal;
        const [open, setOpen] = _dpState(presentation === "inline");
        const [view, setView] = _dpState(() => selected || P.clampDate(new Date(), P.toDate(min), P.toDate(max)));
        const [text, setText] = _dpState(selected ? P.formatDate(selected, displayFormat, locale) : "");
        const [typing, setTyping] = _dpState(false);
        const [parseErr, setParseErr] = _dpState(false);
        const rootRef = _dpRef(null);
        const inputRef = _dpRef(null);
        const effState = disabled ? "disabled" : parseErr ? "error" : state;
        const isReadOnly = readOnly || effState === "readonly";
        _dpEffect(() => {
          if (!typing) setText(selected ? P.formatDate(selected, displayFormat, locale) : "");
        }, [selected && selected.getTime(), displayFormat]);
        _dpEffect(() => {
          if (open && selected) setView(new Date(selected.getFullYear(), selected.getMonth(), 1));
        }, [open]);
        _dpEffect(() => {
          onOpenChange && onOpenChange(open);
        }, [open]);

        // outside-click + Escape
        _dpEffect(() => {
          if (!open || presentation === "inline") return;
          const onDoc = e => {
            if (rootRef.current && !rootRef.current.contains(e.target)) setOpen(false);
          };
          const onEsc = e => {
            if (e.key === "Escape") {
              setOpen(false);
              inputRef.current && inputRef.current.focus();
            }
          };
          document.addEventListener("mousedown", onDoc);
          document.addEventListener("keydown", onEsc, true);
          return () => {
            document.removeEventListener("mousedown", onDoc);
            document.removeEventListener("keydown", onEsc, true);
          };
        }, [open, presentation]);
        const commit = d => {
          const clamped = d ? P.clampDate(d, P.toDate(min), P.toDate(max)) : null;
          if (!controlled) setInnerVal(clamped);
          setParseErr(false);
          onChange && onChange(clamped, clamped ? P.formatDate(clamped, valueFormat, locale) : "");
        };
        const onPick = d => {
          commit(d);
          setTyping(false);
          setText(P.formatDate(d, displayFormat, locale));
          if (presentation !== "inline") {
            setOpen(false);
            inputRef.current && inputRef.current.focus();
          }
        };
        const onBlur = () => {
          setTyping(false);
          if (!text.trim()) {
            commit(null);
            return;
          }
          const parsed = P.parseDate(text, displayFormat, locale);
          if (parsed) {
            commit(parsed);
            setText(P.formatDate(parsed, displayFormat, locale));
            setView(new Date(parsed.getFullYear(), parsed.getMonth(), 1));
          } else {
            setParseErr(true);
          }
        };
        const clear = e => {
          e.stopPropagation();
          commit(null);
          setText("");
          setTyping(false);
          inputRef.current && inputRef.current.focus();
        };
        const inputEl = /*#__PURE__*/React.createElement("div", {
          className: "dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : ""),
          onClick: () => {
            if (!disabled && !isReadOnly && presentation !== "inline") {
              setOpen(true);
              inputRef.current && inputRef.current.focus();
            }
          }
        }, calendarIcon && /*#__PURE__*/React.createElement(Icon, {
          name: "calendar",
          size: 15
        }), /*#__PURE__*/React.createElement("input", {
          ref: inputRef,
          id: id,
          name: name,
          type: "text",
          inputMode: "numeric",
          value: text,
          placeholder: placeholder,
          disabled: disabled,
          readOnly: isReadOnly,
          autoComplete: "off",
          role: "combobox",
          "aria-expanded": open,
          "aria-haspopup": "dialog",
          "aria-label": label || "Date",
          "aria-invalid": effState === "error",
          onFocus: e => {
            if (presentation !== "inline" && !isReadOnly) setOpen(true);
          },
          onChange: e => {
            setTyping(true);
            setText(e.target.value);
            setParseErr(false);
          },
          onBlur: onBlur,
          onKeyDown: e => {
            if (e.key === "Enter") {
              e.preventDefault();
              onBlur();
            }
            if (e.key === "ArrowDown" && !open) setOpen(true);
          }
        }), clearable && selected && !disabled && !isReadOnly && /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-pick-clear",
          "aria-label": "Clear date",
          onMouseDown: e => e.preventDefault(),
          onClick: clear
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 13
        })), effState === "error" && /*#__PURE__*/React.createElement(Icon, {
          name: "alert-circle",
          size: 15,
          className: "dl-state-ic err"
        }), effState === "warning" && /*#__PURE__*/React.createElement(Icon, {
          name: "alert-triangle",
          size: 15,
          className: "dl-state-ic warn"
        }), effState === "success" && /*#__PURE__*/React.createElement(Icon, {
          name: "check-circle",
          size: 15,
          className: "dl-state-ic ok"
        }));
        const cal = /*#__PURE__*/React.createElement(Calendar, {
          month: view,
          onMonthChange: setView,
          selected: selected,
          onSelect: onPick,
          min: min,
          max: max,
          disabledDate: disabledDate,
          firstDayOfWeek: firstDayOfWeek,
          showWeekNumbers: showWeekNumbers,
          locale: locale
        });
        return /*#__PURE__*/React.createElement("div", {
          className: "dl-field dl-datepicker" + (disabled ? " is-disabled" : ""),
          ref: rootRef
        }, label && /*#__PURE__*/React.createElement("label", {
          className: "dl-field-label",
          htmlFor: id
        }, label), presentation === "inline" ? /*#__PURE__*/React.createElement("div", {
          className: "dl-pop dl-pop-inline",
          role: "dialog",
          "aria-label": "Calendar"
        }, cal) : /*#__PURE__*/React.createElement("div", {
          className: "dl-pick-anchor"
        }, inputEl, open && /*#__PURE__*/React.createElement("div", {
          className: "dl-pop dl-pop-" + align,
          role: "dialog",
          "aria-label": "Choose date"
        }, cal)), hint && !parseErr && /*#__PURE__*/React.createElement("div", {
          className: "dl-field-hint"
        }, hint), parseErr && /*#__PURE__*/React.createElement("div", {
          className: "dl-field-hint err"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "alert-circle",
          size: 12
        }), "Unrecognised date \u2014 try \u201C", P.formatDate(new Date(), displayFormat, locale), "\u201D."));
      }

      Object.assign(window, {
        Calendar,
        DatePicker
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/DatePicker.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/MiscViews.jsx
  try {
    (() => {
      /* Nodes, Maintenance, Activity views */

      /* Node as a card: agent health, role, a disk-usage gauge with the reclaimable
   amount, and service/container counts. The grid reflows from a 3-up wall on
   desktop to a single column on phones (viewports.md). */
      function NodeCard({
                          n,
                          onOpenNode
                        }) {
        const offline = n.agent === "offline";
        // Disk gauge — used vs total when known; greyed/empty while the agent is offline.
        const usedPct = !offline && n.disk.total && n.disk.used && n.disk.used !== "—" ? Math.min(100, Math.round(parseFloat(n.disk.used) / parseFloat(n.disk.total) * 100)) : 0;
        const reclaimPct = !offline && n.disk.total && n.disk.reclaimable && n.disk.reclaimable !== "—" ? Math.min(100 - usedPct, Math.round(parseFloat(n.disk.reclaimable) / parseFloat(n.disk.total) * 100)) : 0;
        const pressure = !offline && n.disk && parseFloat(n.disk.reclaimable) > 5;
        return /*#__PURE__*/React.createElement("div", {
          className: "ncard node-card",
          tabIndex: 0,
          role: "button",
          "aria-label": "Open node " + n.id,
          onClick: () => onOpenNode(n.id),
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenNode(n.id);
            }
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "ncard-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "si"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "server",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "ncard-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm"
        }, n.id, n.leader && /*#__PURE__*/React.createElement("span", {
          className: "leadtag"
        }, "leader")), /*#__PURE__*/React.createElement("div", {
          className: "faint mono sub"
        }, n.addr, " \xB7 ", n.role)), /*#__PURE__*/React.createElement(AgentPill, {
          status: n.agent,
          pulse: true
        })), /*#__PURE__*/React.createElement("div", {
          className: "ncard-disk"
        }, /*#__PURE__*/React.createElement("div", {
          className: "bar-row"
        }, /*#__PURE__*/React.createElement("div", {
          className: "lab"
        }, /*#__PURE__*/React.createElement("span", null, "Disk", pressure && /*#__PURE__*/React.createElement("span", {
          className: "pressure-tag",
          title: "Above the disk-pressure threshold"
        }, "pressure")), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, offline ? "unknown" : parseFloat(n.disk.used) + " / " + n.disk.total)), /*#__PURE__*/React.createElement("div", {
          className: "gauge",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("i", {
          style: {
            width: usedPct + "%",
            background: "var(--fg-subtle)"
          }
        }), /*#__PURE__*/React.createElement("i", {
          style: {
            width: reclaimPct + "%",
            background: pressure ? "var(--warn)" : "var(--fg-faint)"
          }
        })), /*#__PURE__*/React.createElement("div", {
          className: "lab"
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, offline ? "agent offline · stale" : "reclaimable"), /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            color: offline ? "var(--fg-faint)" : pressure ? "var(--warn-fg)" : "var(--fg)"
          }
        }, n.disk.reclaimable)))), /*#__PURE__*/React.createElement("div", {
          className: "ncard-stats"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nstat"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "boxes",
          size: 14,
          className: "faint"
        }), /*#__PURE__*/React.createElement("b", {
          className: "mono"
        }, n.services), " services"), /*#__PURE__*/React.createElement("span", {
          className: "nstat"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "container",
          size: 14,
          className: "faint"
        }), /*#__PURE__*/React.createElement("b", {
          className: "mono"
        }, n.containers), " containers"), /*#__PURE__*/React.createElement("span", {
          className: "nstat"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "cpu",
          size: 14,
          className: "faint"
        }), /*#__PURE__*/React.createElement("b", {
          className: "mono"
        }, offline ? "—" : Math.round(n.cpu * 100) + "%"), " cpu")), /*#__PURE__*/React.createElement("div", {
          className: "ncard-foot",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + n.id
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Inspect",
          "aria-label": "Inspect",
          onClick: e => {
            e.stopPropagation();
            onOpenNode(n.id);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 16
        })), offline ? /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          disabled: true,
          "aria-label": "Prune"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, "Agent offline \u2014 prune disabled")) : /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Prune",
          "aria-label": "Prune",
          onClick: e => {
            e.stopPropagation();
            onOpenNode(n.id);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 16
        })))));
      }

      function Nodes({
                       data,
                       onOpenNode
                     }) {
        const [agent, setAgent] = React.useState("all");
        const [q, setQ] = React.useState("");
        const counts = {
          all: data.nodes.length,
          online: data.nodes.filter(n => n.agent === "online").length,
          offline: data.nodes.filter(n => n.agent !== "online").length
        };
        const ql = q.trim().toLowerCase();
        const shown = data.nodes.filter(n => {
          const byChip = agent === "all" ? true : agent === "online" ? n.agent === "online" : n.agent !== "online";
          const byQuery = !ql || (n.id + " " + n.addr + " " + n.role + (n.leader ? " leader" : "")).toLowerCase().includes(ql);
          return byChip && byQuery;
        });
        const clearAll = () => {
          setAgent("all");
          setQ("");
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Nodes"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Swarm node health & agent connectivity \xB7 multi-node is first-class"))), /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": "Filter nodes"
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by node, address, role\u2026"
        }), [["all", "All"], ["online", "Online"], ["offline", "Offline / degraded"]].map(([k, lbl]) => /*#__PURE__*/React.createElement("button", {
          key: k,
          className: "chip" + (agent === k ? " on" : ""),
          "aria-pressed": agent === k,
          onClick: () => setAgent(k)
        }, lbl, /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, counts[k]))), /*#__PURE__*/React.createElement("span", {
          className: "fb-count"
        }, shown.length, " of ", data.nodes.length)), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No nodes match this filter.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement("div", {
          className: "cardgrid narrow",
          role: "list",
          "aria-label": "Nodes"
        }, shown.map(n => /*#__PURE__*/React.createElement(NodeCard, {
          key: n.id,
          n: n,
          onOpenNode: onOpenNode
        }))));
      }

      const RUN_OUTCOME = {
        ok: {
          icon: "circle-check",
          cls: "ok",
          label: "OK"
        },
        warn: {
          icon: "triangle-alert",
          cls: "warn",
          label: "Warning"
        },
        skip: {
          icon: "minus-circle",
          cls: "muted",
          label: "Skipped"
        },
        fail: {
          icon: "circle-x",
          cls: "danger",
          label: "Failed"
        }
      };
      const MAINT_GROUPS = [{
        cat: "digest-refresh",
        title: "Image digest refresh jobs",
        icon: "git-compare"
      }, {
        cat: "scan",
        title: "Image scan / monitor-only jobs",
        icon: "scan-search"
      }, {
        cat: "prune",
        title: "Prune jobs",
        icon: "trash-2"
      }];

      function MaintRow({
                          m,
                          onRun
                        }) {
        const o = RUN_OUTCOME[m.lastRun.outcome] || RUN_OUTCOME.ok;
        // Schedule state and last-run outcome are distinct (review 9.1): the pill shows
        // the schedule state; the last-run line carries the run's terminal result.
        return /*#__PURE__*/React.createElement("div", {
          className: "maint-row"
        }, /*#__PURE__*/React.createElement("div", {
          className: "mic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: m.category === "prune" ? "trash-2" : m.category === "scan" ? "scan-search" : "git-compare",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          style: {
            width: 230
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm"
        }, m.name), /*#__PURE__*/React.createElement("div", {
          className: "sc"
        }, m.schedule, " \xB7 ", m.scope)), /*#__PURE__*/React.createElement(Pill, {
          variant: "ok"
        }, "Enabled"), /*#__PURE__*/React.createElement("div", {
          className: "res",
          style: {
            flex: 1
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "run-outcome " + o.cls
        }, /*#__PURE__*/React.createElement(Icon, {
          name: o.icon,
          size: 13
        }), o.label), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, " \xB7 last run ", m.lastRun.at, " \xB7 "), m.lastRun.detail), /*#__PURE__*/React.createElement("div", {
          className: "next"
        }, m.next), /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + m.name
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          onClick: () => onRun(m)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "play",
          size: 14
        }), "Run now"), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Dry run",
          "aria-label": "Dry run"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "View history",
          "aria-label": "View history"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "View config",
          "aria-label": "View config"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-cog",
          size: 15
        }))));
      }

      function Maintenance({
                             data,
                             onRun
                           }) {
        const runs = data.maintenanceRuns || [];
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Maintenance"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Scheduled image digest refresh, image scans, and prune \xB7 safe, auditable jobs")), /*#__PURE__*/React.createElement("div", {
          className: "actions"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "plus",
          size: 15
        }), "New job"))), MAINT_GROUPS.map(g => {
          const jobs = data.maintenance.filter(m => m.category === g.cat);
          if (jobs.length === 0) return null;
          return /*#__PURE__*/React.createElement("div", {
            key: g.cat,
            className: "card",
            style: {
              overflow: "hidden",
              marginBottom: "var(--space-4)"
            }
          }, /*#__PURE__*/React.createElement("div", {
            className: "card-h"
          }, /*#__PURE__*/React.createElement("span", {
            className: "ico"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: g.icon,
            size: 16
          })), /*#__PURE__*/React.createElement("span", {
            className: "t"
          }, g.title)), jobs.map(m => /*#__PURE__*/React.createElement(MaintRow, {
            key: m.id,
            m: m,
            onRun: onRun
          })));
        }), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Recent runs")), /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap"
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "When"), /*#__PURE__*/React.createElement("th", null, "Job"), /*#__PURE__*/React.createElement("th", null, "Result"), /*#__PURE__*/React.createElement("th", null, "Detail"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Duration"))), /*#__PURE__*/React.createElement("tbody", null, runs.map((rn, i) => {
          const o = RUN_OUTCOME[rn.outcome] || RUN_OUTCOME.ok;
          return /*#__PURE__*/React.createElement("tr", {
            key: i,
            style: {
              cursor: "default"
            }
          }, /*#__PURE__*/React.createElement("td", {
            "data-label": "When",
            className: "mono subtle",
            style: {
              fontSize: "var(--text-caption)"
            }
          }, rn.t), /*#__PURE__*/React.createElement("td", {
            "data-label": "Job",
            style: {
              fontWeight: "var(--weight-semibold)"
            }
          }, rn.job), /*#__PURE__*/React.createElement("td", {
            "data-label": "Result"
          }, /*#__PURE__*/React.createElement("span", {
            className: "run-outcome " + o.cls
          }, /*#__PURE__*/React.createElement(Icon, {
            name: o.icon,
            size: 13
          }), o.label)), /*#__PURE__*/React.createElement("td", {
            "data-label": "Detail",
            className: "subtle"
          }, rn.detail), /*#__PURE__*/React.createElement("td", {
            "data-label": "Duration",
            className: "num mono"
          }, rn.duration));
        }))))));
      }

      /* Activity action_type → glyph. */
      const ACT_ICON = {
        image_digest_refresh: "refresh-cw",
        service_restart: "rotate-cw",
        node_prune: "trash-2",
        container_remove: "trash-2",
        terminal_session: "terminal-square",
        image_scan: "scan-search"
      };

      /* Shared activity rows — used by the Dashboard stream and the full Activity log.
   Carries a column header so the stream reads like the Recent-runs table. */
      function ActivityRows({
                              rows,
                              compact,
                              onNav
                            }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "act-list"
        }, /*#__PURE__*/React.createElement("div", {
          className: "act-head",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("span", null, "When"), /*#__PURE__*/React.createElement("span", null), /*#__PURE__*/React.createElement("span", null, "Actor"), /*#__PURE__*/React.createElement("span", null, "Action"), /*#__PURE__*/React.createElement("span", null, "Target"), /*#__PURE__*/React.createElement("span", null, "Detail"), !compact && /*#__PURE__*/React.createElement("span", null)), rows.map((a, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          className: "act-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "act-t mono"
        }, a.t), /*#__PURE__*/React.createElement("span", {
          className: "act-ic " + (a.result === "ok" ? "ok" : a.result === "warn" ? "warn" : a.result === "skip" ? "muted" : "info")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: ACT_ICON[a.action] || "dot",
          size: 14
        })), /*#__PURE__*/React.createElement("span", {
          className: "act-actor"
        }, a.actor), /*#__PURE__*/React.createElement("span", {
          className: "act-action mono"
        }, a.action), /*#__PURE__*/React.createElement("span", {
          className: "act-target"
        }, a.target), /*#__PURE__*/React.createElement("span", {
          className: "act-detail"
        }, a.detail), !compact && /*#__PURE__*/React.createElement("button", {
          className: "act-jump",
          title: "View in activity",
          onClick: () => onNav && onNav("activity")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-right",
          size: 13
        })))));
      }

      function Activity({
                          data
                        }) {
        const [q, setQ] = React.useState("");
        const rows = data.activity.filter(a => !q || (a.actor + a.action + a.target + a.detail).toLowerCase().includes(q.toLowerCase()));
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Activity"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "The audit/event log \u2014 who did what, when, and the result. DriftLock has privileged access to Docker, so every action lands here.")), /*#__PURE__*/React.createElement("div", {
          className: "actions"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "download",
          size: 15
        }), "Export"))), /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": "Filter activity"
        }, /*#__PURE__*/React.createElement("div", {
          className: "logs-search",
          style: {
            maxWidth: 260
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 14
        }), /*#__PURE__*/React.createElement("input", {
          placeholder: "Filter by actor, action, target\u2026",
          value: q,
          onChange: e => setQ(e.target.value),
          "aria-label": "Filter activity"
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "All resources", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "All nodes", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "All action types", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "All results", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "All triggers", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), /*#__PURE__*/React.createElement("button", {
          className: "chip filter"
        }, "Last 24h", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        }))), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, rows.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "history",
          title: "No activity in this range.",
          cta: "Clear filter",
          onCta: () => setQ("")
        }) : /*#__PURE__*/React.createElement(ActivityRows, {
          rows: rows,
          onNav: () => {
          }
        })));
      }

      Object.assign(window, {
        Nodes,
        Maintenance,
        Activity,
        ActivityRows
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/MiscViews.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/NodeDetail.jsx
  try {
    (() => {
      /* Node detail (agent status + prune preview) and the Swarm Task view */
      const {
        useState: _useStateNode
      } = React;

      function DisabledAction({
                                label,
                                icon,
                                reason
                              }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          disabled: true
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 15
        }), label), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, reason));
      }

      function PrunePreview({
                              node
                            }) {
        if (node.agent === "offline" || !node.prune) {
          return /*#__PURE__*/React.createElement("div", {
            className: "card-b"
          }, /*#__PURE__*/React.createElement("div", {
            className: "subtle",
            style: {
              fontSize: "var(--text-sm)",
              display: "flex",
              gap: "var(--space-2)",
              alignItems: "center"
            }
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "wifi-off",
            size: 15
          }), "Prune preview is unavailable while ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, node.id), "\u2019s agent is offline."));
        }
        const p = node.prune;
        // docker system prune excludes volumes by default; the maintenance prune policy
        // is volumes=false too (review 8.3). Volumes are shown as an opt-in extra and
        // are NOT counted in the default reclaimable total.
        const cats = [["Containers", p.containers, "box", false], ["Images", p.images, "layers", false], ["Build cache", p.buildcache, "database", false], ["Networks", p.networks, "network", false], ["Volumes", p.volumes, "hard-drive", true]];
        const defaultTotal = cats.filter(([, , , optIn]) => !optIn).reduce((a, [, v]) => a + (parseFloat(v[1]) || 0), 0);
        return /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)",
            marginBottom: "var(--space-3)",
            lineHeight: 1.5
          }
        }, "Dry-run of ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, "docker system prune"), " on ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.id), ". Running resources are never touched. Review before you run."), /*#__PURE__*/React.createElement("div", {
          className: "prune"
        }, cats.map(([k, v, ic, optIn]) => /*#__PURE__*/React.createElement("div", {
          key: k,
          className: "pc" + (optIn ? " optin" : ""),
          title: optIn ? "Excluded by default — volumes=false. Opt in explicitly to reclaim." : undefined
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, k, optIn && /*#__PURE__*/React.createElement("span", {
          className: "pc-opt"
        }, "opt-in")), /*#__PURE__*/React.createElement("div", {
          className: "n"
        }, v[0]), /*#__PURE__*/React.createElement("div", {
          className: "b"
        }, v[1])))), /*#__PURE__*/React.createElement("div", {
          className: "prune-foot"
        }, /*#__PURE__*/React.createElement("span", {
          className: "total"
        }, "Reclaimable: ", /*#__PURE__*/React.createElement("b", null, defaultTotal.toFixed(1), " GB")), /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, "\xB7 volumes excluded by default \xB7 dry-run estimate")));
      }

      function NodeDetail({
                            node,
                            data,
                            onBack,
                            onRunPrune,
                            onViewContainers,
                            onOpenAgentLogs
                          }) {
        const [showPrune, setShowPrune] = _useStateNode(node.agent !== "offline");
        const offline = node.agent === "offline";
        // Disk pressure is the same condition the Dashboard Problems list flags (review 8.2):
        // surface it as a header badge, not only via the reclaimable tile colour.
        const pressure = !offline && node.disk && parseFloat(node.disk.reclaimable) > 5;
        const locals = data.workloads.filter(s => s.nodes.includes(node.id));
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: onBack,
          style: {
            marginBottom: "var(--space-2-5)",
            paddingLeft: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        }), "Nodes"), /*#__PURE__*/React.createElement("div", {
          className: "nd-head"
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            flex: 1
          }
        }, /*#__PURE__*/React.createElement("h1", {
          style: {
            display: "flex",
            alignItems: "center",
            gap: "var(--space-3)",
            margin: 0,
            fontSize: "var(--text-3xl)",
            fontWeight: "var(--weight-semibold)",
            flexWrap: "wrap"
          }
        }, node.id, /*#__PURE__*/React.createElement(AgentPill, {
          status: node.agent,
          pulse: true
        }), node.leader && /*#__PURE__*/React.createElement(Pill, {
          variant: "neutral"
        }, "leader"), pressure && /*#__PURE__*/React.createElement("span", {
          className: "badge agent",
          title: node.disk.reclaimable + " reclaimable of " + node.disk.total + " — above the disk-pressure threshold"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "hard-drive",
          size: 12
        }), "Disk pressure")), /*#__PURE__*/React.createElement("div", {
          className: "meta"
        }, /*#__PURE__*/React.createElement("span", null, node.role === "manager" ? "Swarm manager" : "Swarm worker"), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", null, "Docker ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.engine)), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.disk.reclaimable), " reclaimable"), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", null, "heartbeat ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.lastSeen))))), offline && /*#__PURE__*/React.createElement("div", {
          className: "block",
          style: {
            marginBottom: "var(--space-4)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "wifi-off",
          size: 16
        }), "This node\u2019s agent is unreachable."), /*#__PURE__*/React.createElement("div", {
          className: "b"
        }, "Last contact ", /*#__PURE__*/React.createElement("b", null, node.lastSeen), ". Read-only inventory is shown below and may be stale \u2014 logs, terminal, prune, restart, and remove are unavailable on this node.")), /*#__PURE__*/React.createElement("div", {
          className: "actions",
          style: {
            display: "flex",
            gap: "var(--space-2-5)",
            marginBottom: "var(--space-4-5)",
            flexWrap: "wrap"
          }
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        }), "Inspect"), offline ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(DisabledAction, {
          label: "Prune preview",
          icon: "search",
          reason: "Agent offline \u2014 cannot reach the Docker engine"
        }), /*#__PURE__*/React.createElement(DisabledAction, {
          label: "Run prune",
          icon: "trash-2",
          reason: "Agent offline \u2014 actions are disabled on this node"
        })) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => setShowPrune(v => !v)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 15
        }), "Prune preview"), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => onRunPrune(node)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 15
        }), "Run prune")), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => onViewContainers(node)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "box",
          size: 15
        }), "View containers"), offline ? /*#__PURE__*/React.createElement(DisabledAction, {
          label: "View agent logs",
          icon: "scroll-text",
          reason: "Agent offline \u2014 no live log stream"
        }) : /*#__PURE__*/React.createElement("button", {
          className: "btn ghost",
          onClick: () => onOpenAgentLogs(node)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "scroll-text",
          size: 15
        }), "View agent logs")), /*#__PURE__*/React.createElement("div", {
          className: "nd-grid"
        }, /*#__PURE__*/React.createElement("div", {
          className: "sumcard"
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, "Agent"), /*#__PURE__*/React.createElement("div", {
          className: "v"
        }, /*#__PURE__*/React.createElement(AgentPill, {
          status: node.agent,
          pulse: true
        })), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "last seen ", node.lastSeen)), /*#__PURE__*/React.createElement("div", {
          className: "sumcard"
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, "Docker engine"), /*#__PURE__*/React.createElement("div", {
          className: "v mono",
          style: {
            fontSize: "var(--text-base)"
          }
        }, node.engine), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, node.addr)), /*#__PURE__*/React.createElement("div", {
          className: "sumcard"
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, "Swarm role"), /*#__PURE__*/React.createElement("div", {
          className: "v"
        }, node.role === "manager" ? "Manager" : "Worker", node.leader ? " · leader" : ""), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "availability active")), /*#__PURE__*/React.createElement("div", {
          className: "sumcard"
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, "Disk reclaimable"), /*#__PURE__*/React.createElement("div", {
          className: "v mono",
          style: {
            fontSize: "var(--text-base)",
            color: offline ? "var(--fg-faint)" : "var(--warn-fg)"
          }
        }, node.disk.reclaimable), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, offline ? "unknown · stale" : "of " + node.disk.total))), /*#__PURE__*/React.createElement("div", {
          className: "detail-grid",
          style: {
            gridTemplateColumns: "1fr 320px"
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            display: "flex",
            flexDirection: "column",
            gap: "var(--space-4)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "boxes",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Workloads on this node"), /*#__PURE__*/React.createElement("span", {
          className: "right subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, locals.length, " workloads \xB7 ", node.containers, " containers")), /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Workload"), /*#__PURE__*/React.createElement("th", null, "Image"), /*#__PURE__*/React.createElement("th", null, "State"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Replicas"))), /*#__PURE__*/React.createElement("tbody", null, locals.map(s => /*#__PURE__*/React.createElement("tr", {
          key: s.id,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("td", {
          "data-label": "Workload",
          style: {
            fontWeight: "var(--weight-semibold)"
          }
        }, s.id), /*#__PURE__*/React.createElement("td", {
          "data-label": "Image",
          className: "img"
        }, s.image), /*#__PURE__*/React.createElement("td", {
          "data-label": "State"
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            display: "inline-flex",
            gap: "var(--space-2)",
            alignItems: "center"
          }
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: s.status
        }), offline && /*#__PURE__*/React.createElement(Stale, {
          since: node.lastSeen
        }))), /*#__PURE__*/React.createElement("td", {
          "data-label": "Replicas",
          className: "num"
        }, s.replicas[0], " / ", s.replicas[1])))))), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Prune preview"), !offline && /*#__PURE__*/React.createElement("span", {
          className: "right"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => setShowPrune(v => !v)
        }, showPrune ? "Hide" : "Show", /*#__PURE__*/React.createElement(Icon, {
          name: showPrune ? "chevron-up" : "chevron-down",
          size: 14
        })))), (showPrune || offline) && /*#__PURE__*/React.createElement(PrunePreview, {
          node: node
        }))), /*#__PURE__*/React.createElement("div", {
          className: "card"
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Recent node events")), /*#__PURE__*/React.createElement("div", {
          className: "card-b",
          style: {
            paddingTop: "var(--space-1-5)",
            paddingBottom: "var(--space-1-5)"
          }
        }, offline ? /*#__PURE__*/React.createElement("div", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)",
            padding: "var(--space-1-5) 0",
            lineHeight: 1.5
          }
        }, "No events since the agent went offline at ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.lastSeen), ".") : /*#__PURE__*/React.createElement("div", {
          className: "timeline"
        }, [{
          t: "13:58",
          kind: "ok",
          text: "Health probe ok · all containers reporting"
        }, {
          t: "11:20",
          kind: "info",
          text: "Prune completed · reclaimed 1.84 GB"
        }, {
          t: "09:02",
          kind: "info",
          text: "Image pull " + node.id + " · 2 layers"
        }].map((e, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          className: "tl-row " + e.kind
        }, /*#__PURE__*/React.createElement("span", {
          className: "tm"
        }, e.t), /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), /*#__PURE__*/React.createElement("span", {
          className: "tx"
        }, e.text))))))));
      }

      /* Containers view — instance-scoped escape hatch behind Workloads. Card grid:
   the desktop table here ran to eight columns and h-scrolled on anything below a
   laptop. As cards each instance keeps its id, owning workload, node, status and
   image without truncation, and the grid reflows to one column on phones. */
      function ContainerCard({
                               c,
                               wl,
                               stale,
                               onOpenWorkload,
                               onLogs,
                               onTerminal,
                               onRestart
                             }) {
        const Act = ({
                       icon,
                       label,
                       on
                     }) => stale ? /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          disabled: true,
          "aria-label": label
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, "Agent offline \u2014 action unavailable")) : /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: label,
          "aria-label": label,
          onClick: e => {
            e.stopPropagation();
            on && on();
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 16
        }));
        return /*#__PURE__*/React.createElement("div", {
          className: "ccard",
          tabIndex: 0,
          role: "button",
          "aria-label": "Open workload " + c.workload,
          onClick: () => onOpenWorkload(c.workload),
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenWorkload(c.workload);
            }
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "ccard-h"
        }, /*#__PURE__*/React.createElement("div", {
          className: "ccard-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm mono"
        }, c.id), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, c.workload, " \xB7 Uptime ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, c.since))), /*#__PURE__*/React.createElement("span", {
          className: "typechip"
        }, wl ? typeLabel(wl.type) : c.owner)), /*#__PURE__*/React.createElement("div", {
          className: "ccard-status"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: c.state
        }), stale && /*#__PURE__*/React.createElement(DriftBadge, {
          kind: "agent-offline"
        })), /*#__PURE__*/React.createElement("div", {
          className: "wcard-fields"
        }, /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Image"), /*#__PURE__*/React.createElement("span", {
          className: "fv mono img"
        }, c.image), /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Update"), /*#__PURE__*/React.createElement("span", {
          className: "fv"
        }, wl ? /*#__PURE__*/React.createElement(UpdateBadge, {
          update: wl.update,
          from: wl.major && wl.major[0],
          to: wl.major && wl.major[1],
          stale: stale
        }) : /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\u2014")), /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Node"), /*#__PURE__*/React.createElement("span", {
          className: "fv"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nodechips"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nodechip"
        }, c.node)))), /*#__PURE__*/React.createElement("div", {
          className: "ccard-foot",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + c.id
        }, /*#__PURE__*/React.createElement(Act, {
          icon: "scroll-text",
          label: "Logs",
          on: () => wl && onLogs && onLogs(wl)
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "terminal-square",
          label: "Terminal",
          on: () => wl && onTerminal && onTerminal(wl)
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "rotate-cw",
          label: "Restart",
          on: () => wl && onRestart && onRestart(wl)
        }), /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Inspect",
          "aria-label": "Inspect",
          onClick: e => {
            e.stopPropagation();
            onOpenWorkload(c.workload);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 16
        })))));
      }

      function Containers({
                            data,
                            onOpenWorkload,
                            onLogs,
                            onTerminal,
                            onRestart
                          }) {
        const [status, setStatus] = React.useState("all");
        const [q, setQ] = React.useState("");
        const offlineNodes = new Set(data.nodes.filter(n => n.agent === "offline").map(n => n.id));
        const wlOf = id => data.workloads.find(w => w.id === id);
        const counts = {
          all: data.containers.length,
          running: data.containers.filter(c => c.state === "running").length,
          failed: data.containers.filter(c => c.state !== "running").length
        };
        const ql = q.trim().toLowerCase();
        const shown = data.containers.filter(c => {
          const byChip = status === "all" ? true : status === "running" ? c.state === "running" : c.state !== "running";
          const byQuery = !ql || (c.id + " " + c.workload + " " + c.image + " " + c.node + " " + c.owner).toLowerCase().includes(ql);
          return byChip && byQuery;
        });
        const clearAll = () => {
          setStatus("all");
          setQ("");
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Containers"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Raw runtime instances behind the workloads \xB7 reach for this when an instance-level concern surfaces"))), /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": "Filter containers"
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by container, workload, node, image\u2026"
        }), [["all", "All"], ["running", "Running"], ["failed", "Not running"]].map(([k, lbl]) => /*#__PURE__*/React.createElement("button", {
          key: k,
          className: "chip" + (status === k ? " on" : ""),
          "aria-pressed": status === k,
          onClick: () => setStatus(k)
        }, lbl, /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, counts[k]))), /*#__PURE__*/React.createElement("span", {
          className: "fb-count"
        }, shown.length, " of ", data.containers.length)), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No containers match this filter.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement("div", {
          className: "cardgrid",
          role: "list",
          "aria-label": "Containers"
        }, shown.map(c => /*#__PURE__*/React.createElement(ContainerCard, {
          key: c.id,
          c: c,
          wl: wlOf(c.workload),
          stale: offlineNodes.has(c.node),
          onOpenWorkload: onOpenWorkload,
          onLogs: onLogs,
          onTerminal: onTerminal,
          onRestart: onRestart
        }))));
      }

      Object.assign(window, {
        NodeDetail,
        Containers
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/NodeDetail.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Overlays.jsx
  try {
    (() => {
      /* Overlays: confirmation modal, logs/terminal drawer, toasts */
      const {
        useState: _useStateOv,
        useEffect: _useEffectOv,
        useRef: _useRefOv
      } = React;

      function ConfirmModal({
                              config,
                              onCancel,
                              onConfirm
                            }) {
        if (!config) return null;
        const c = config;
        _useEffectOv(() => {
          const h = e => {
            if (e.key === "Escape") onCancel();
          };
          window.addEventListener("keydown", h);
          return () => window.removeEventListener("keydown", h);
        }, []);
        return /*#__PURE__*/React.createElement("div", {
          className: "modal-wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onCancel
        }), /*#__PURE__*/React.createElement("div", {
          className: "modal",
          role: "dialog",
          "aria-modal": "true",
          "aria-label": c.title
        }, /*#__PURE__*/React.createElement("div", {
          className: "mh"
        }, /*#__PURE__*/React.createElement("div", {
          className: "mi " + (c.kind || "primary")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: c.icon,
          size: 19
        })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "mt"
        }, c.title), /*#__PURE__*/React.createElement("div", {
          className: "md",
          dangerouslySetInnerHTML: {
            __html: c.body
          }
        }))), c.preflight && /*#__PURE__*/React.createElement("div", {
          className: "preflight"
        }, /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Used by"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v"
        }, c.usedBy)), /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Protected labels"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v mono"
        }, c.protectedLabels)), /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Last seen used"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v"
        }, c.lastSeen)), c.newDigest && /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "New digest"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v mono"
        }, c.newDigest)), /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "What will happen"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v"
        }, c.willHappen)), /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Blocked?"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v ok"
        }, "No \u2014 allowed with confirmation"))), c.scope && /*#__PURE__*/React.createElement("div", {
          className: "scope"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield-check",
          size: 14
        })), c.scope), /*#__PURE__*/React.createElement("div", {
          className: "mf"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: onCancel
        }, "Cancel"), /*#__PURE__*/React.createElement("button", {
          className: "btn " + (c.kind === "danger" ? "danger-solid" : "primary"),
          onClick: onConfirm,
          autoFocus: true
        }, /*#__PURE__*/React.createElement(Icon, {
          name: c.confirmIcon || c.icon,
          size: 14
        }), c.confirmLabel))));
      }

      /* Command palette (command-search.md). Destructive commands NEVER execute on
   Enter — they navigate to the same confirmation/preflight surface as the
   action-bar buttons. */
      function CommandPalette({
                                data,
                                onClose,
                                onNav,
                                onOpenWorkload,
                                onOpenNode,
                                onRestart,
                                onRefresh,
                                onRecheck,
                                onRunPrune
                              }) {
        const [q, setQ] = _useStateOv("");
        const [sel, setSel] = _useStateOv(0);
        const inputRef = _useRefOv(null);
        _useEffectOv(() => {
          inputRef.current && inputRef.current.focus();
        }, []);

        // Build candidate commands + navigable objects.
        const cmds = [];
        NAV.forEach(n => cmds.push({
          group: "Go to",
          icon: n.icon,
          label: "Go to " + n.label,
          run: () => onNav(n.id)
        }));
        cmds.push({
          group: "Actions",
          icon: "refresh-cw",
          label: "Refresh images (re-check all)",
          run: () => onRecheck()
        });
        data.workloads.forEach(w => {
          cmds.push({
            group: "Workloads",
            icon: "box",
            label: w.id,
            hint: w.image,
            run: () => onOpenWorkload(w.id)
          });
          cmds.push({
            group: "Actions",
            icon: "scroll-text",
            label: `${w.id} logs`,
            run: () => onOpenWorkload(w.id)
          });
          if (!w.stale) cmds.push({
            group: "Actions",
            icon: "rotate-cw",
            label: `restart ${w.id}`,
            danger: true,
            run: () => onRestart(w)
          });
          if (w.update === "available") cmds.push({
            group: "Actions",
            icon: "refresh-cw",
            label: `refresh digest ${w.id}`,
            danger: true,
            run: () => onRefresh(w)
          });
        });
        data.nodes.forEach(n => {
          cmds.push({
            group: "Nodes",
            icon: "server",
            label: n.id,
            hint: n.addr,
            run: () => onOpenNode(n.id)
          });
          if (n.agent !== "offline") cmds.push({
            group: "Actions",
            icon: "trash-2",
            label: `prune preview ${n.id}`,
            danger: true,
            run: () => onRunPrune(n)
          });
        });
        const filtered = cmds.filter(c => !q || c.label.toLowerCase().includes(q.toLowerCase()) || (c.hint || "").toLowerCase().includes(q.toLowerCase())).slice(0, 9);
        const groups = filtered.reduce((acc, c) => {
          (acc[c.group] = acc[c.group] || []).push(c);
          return acc;
        }, {});
        const flat = Object.values(groups).flat();
        const fire = c => {
          onClose();
          setTimeout(() => c.run(), 0);
        };
        const onKey = e => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setSel(s => Math.min(s + 1, flat.length - 1));
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            setSel(s => Math.max(s - 1, 0));
          } else if (e.key === "Enter" && flat[sel]) {
            e.preventDefault();
            fire(flat[sel]);
          }
        };
        let idx = -1;
        return /*#__PURE__*/React.createElement("div", {
          className: "modal-wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onClose
        }), /*#__PURE__*/React.createElement("div", {
          className: "palette",
          role: "combobox",
          "aria-expanded": "true",
          "aria-haspopup": "listbox"
        }, /*#__PURE__*/React.createElement("div", {
          className: "pal-input"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 17,
          className: "faint"
        }), /*#__PURE__*/React.createElement("input", {
          ref: inputRef,
          value: q,
          onChange: e => {
            setQ(e.target.value);
            setSel(0);
          },
          onKeyDown: onKey,
          placeholder: "Search workloads, nodes, resources \xB7 or type a command\u2026",
          "aria-label": "Command palette",
          "aria-controls": "pal-list"
        }), /*#__PURE__*/React.createElement("span", {
          className: "kbd"
        }, "esc")), /*#__PURE__*/React.createElement("div", {
          className: "pal-list",
          id: "pal-list",
          role: "listbox"
        }, flat.length === 0 && /*#__PURE__*/React.createElement("div", {
          className: "pal-empty"
        }, "No matches for \u201C", q, "\u201D"), Object.entries(groups).map(([g, items]) => /*#__PURE__*/React.createElement("div", {
          key: g,
          className: "pal-group"
        }, /*#__PURE__*/React.createElement("div", {
          className: "pal-gh"
        }, g), items.map(c => {
          idx++;
          const active = idx === sel;
          return /*#__PURE__*/React.createElement("button", {
            key: c.label,
            role: "option",
            "aria-selected": active,
            className: "pal-item" + (active ? " active" : ""),
            onClick: () => fire(c)
          }, /*#__PURE__*/React.createElement(Icon, {
            name: c.icon,
            size: 15,
            className: "faint"
          }), /*#__PURE__*/React.createElement("span", {
            className: "pl"
          }, c.label), c.hint && /*#__PURE__*/React.createElement("span", {
            className: "ph mono"
          }, c.hint), c.danger && /*#__PURE__*/React.createElement("span", {
            className: "pd",
            title: "Opens a confirmation before running"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "shield-alert",
            size: 13
          }), "confirm"));
        })))), /*#__PURE__*/React.createElement("div", {
          className: "pal-foot"
        }, /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("kbd", null, "\u2191"), /*#__PURE__*/React.createElement("kbd", null, "\u2193"), " navigate"), /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("kbd", null, "\u21B5"), " select"), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "Destructive commands open a confirmation \u2014 they never run on Enter."))));
      }

      function highlight(text, q) {
        if (!q) return text;
        const idx = text.toLowerCase().indexOf(q.toLowerCase());
        if (idx === -1) return text;
        return /*#__PURE__*/React.createElement(React.Fragment, null, text.slice(0, idx), /*#__PURE__*/React.createElement("span", {
          className: "hl"
        }, text.slice(idx, idx + q.length)), text.slice(idx + q.length));
      }

      /* Tasks for a workload — same resolution the detail view uses, so Logs,
   Terminal and Inspect all agree on the instance list. */
      function resolveTasks(w, data) {
        return data.tasks && data.tasks[w.id] || Array.from({
          length: w.replicas[1]
        }, (_, i) => ({
          slot: w.id + "." + (i + 1),
          node: w.nodes[i % w.nodes.length],
          state: i < w.replicas[0] ? "running" : "failed",
          since: "—",
          digest: w.running || "—"
        }));
      }

      function LogsView({
                          service,
                          data
                        }) {
        const [q, setQ] = _useStateOv("");
        // Single "Live tail" control: streams new lines and sticks the view to the
        // bottom. Replaces the ambiguous Follow + Tail pair (review 4.3).
        const [live, setLive] = _useStateOv(true);
        const [limit, setLimit] = _useStateOv("1000"); // line cap retrieved
        const [showTs, setShowTs] = _useStateOv(true); // display timestamps
        const [wrap, setWrap] = _useStateOv(false); // wrap long lines
        // Time window retrieved — driven by the composed <RangePicker> DS component.
        // It owns its own draft/commit/validation; LogsView only stores the committed
        // result + a label for the stream header. Default = Last 15 minutes.
        const _shortDT = d => d ? new Date(d).toLocaleString([], {
          month: "short",
          day: "numeric",
          hour: "2-digit",
          minute: "2-digit"
        }) : "—";
        const [rangeLabel, setRangeLabel] = _useStateOv("Last 15 minutes");
        const onRangeChange = (val, presetKey) => {
          if (!val || !val.from || !val.to) {
            setRangeLabel("All time");
            return;
          }
          const presetLabels = {
            "15m": "Last 15 minutes",
            "1h": "Last 1 hour",
            "6h": "Last 6 hours",
            "24h": "Last 24 hours",
            "7d": "Last 7 days"
          };
          setRangeLabel(presetKey && presetLabels[presetKey] ? presetLabels[presetKey] : `${_shortDT(val.from)} → ${_shortDT(val.to)}`);
        };
        // Logs are task-scoped — the same instance list the Terminal tab exposes, so
        // an operator can read the stream from one specific replica (review note).
        const tasks = resolveTasks(service, data);
        const [task, setTask] = _useStateOv(tasks[0] && tasks[0].slot || service.id + ".1");
        if (service.logsAvailable === false) {
          return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
            className: "logs-bar"
          }, /*#__PURE__*/React.createElement("div", {
            className: "logs-search"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "search",
            size: 14
          }), /*#__PURE__*/React.createElement("span", null, "Search disabled"))), /*#__PURE__*/React.createElement("div", {
            className: "term",
            style: {
              alignItems: "center",
              justifyContent: "center",
              display: "flex"
            }
          }, /*#__PURE__*/React.createElement("div", {
            className: "empty",
            style: {
              padding: "var(--space-10) var(--space-6)"
            }
          }, /*#__PURE__*/React.createElement("div", {
            className: "eg",
            style: {
              color: "var(--warn-fg)",
              background: "var(--warn-bg)",
              borderColor: "var(--warn-border)"
            }
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "file-x",
            size: 20
          })), /*#__PURE__*/React.createElement("div", {
            className: "et"
          }, "Logs unavailable for this workload"), /*#__PURE__*/React.createElement("div", {
            className: "em"
          }, "The Docker logging driver is ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, service.logDriver || "non-default"), ", which doesn\u2019t expose container logs to the API. Historical logs may have been rotated or discarded. Switch the driver in your IaC to capture logs here."))));
        }
        const lines = data.logLines.filter(l => !q || l.msg.toLowerCase().includes(q.toLowerCase()));
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "logs-bar"
        }, tasks.length > 1 && /*#__PURE__*/React.createElement("label", {
          className: "logs-task"
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "task"), /*#__PURE__*/React.createElement("select", {
          value: task,
          onChange: e => setTask(e.target.value),
          "aria-label": "Log source task"
        }, tasks.map(t => /*#__PURE__*/React.createElement("option", {
          key: t.slot,
          value: t.slot
        }, t.slot)))), /*#__PURE__*/React.createElement("div", {
          className: "logs-search"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 14
        }), /*#__PURE__*/React.createElement("input", {
          placeholder: "Filter log lines\u2026",
          value: q,
          onChange: e => setQ(e.target.value)
        }), q && /*#__PURE__*/React.createElement("span", {
          className: "faint mono",
          style: {
            fontSize: "var(--text-micro)"
          }
        }, lines.length, " match")), /*#__PURE__*/React.createElement("button", {
          className: "toggle" + (live ? " on" : ""),
          onClick: () => setLive(v => !v),
          title: "Stream new lines and stick to the bottom"
        }, /*#__PURE__*/React.createElement("span", {
          className: "led"
        }), "Live tail"), /*#__PURE__*/React.createElement("div", {
          className: "logs-range"
        }, /*#__PURE__*/React.createElement(RangePicker, {
          mode: "datetime",
          align: "end",
          defaultPreset: "15m",
          presets: ["15m", "1h", "6h", "24h", "7d"],
          max: new Date(),
          minuteStep: 1,
          triggerClassName: "logs-rangepick",
          onChange: onRangeChange
        })), /*#__PURE__*/React.createElement("label", {
          className: "logs-task",
          title: "Line limit \u2014 how many entries to retrieve"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "list",
          size: 13,
          className: "faint"
        }), /*#__PURE__*/React.createElement("select", {
          value: limit,
          onChange: e => setLimit(e.target.value),
          "aria-label": "Line limit"
        }, /*#__PURE__*/React.createElement("option", {
          value: "100"
        }, "100 lines"), /*#__PURE__*/React.createElement("option", {
          value: "500"
        }, "500 lines"), /*#__PURE__*/React.createElement("option", {
          value: "1000"
        }, "1000 lines"), /*#__PURE__*/React.createElement("option", {
          value: "5000"
        }, "5000 lines"), /*#__PURE__*/React.createElement("option", {
          value: "all"
        }, "All available"))), /*#__PURE__*/React.createElement(OverflowMenu, {
          label: "Log display options",
          btnClass: "btn ghost sm logs-ovf",
          size: 16,
          items: [{
            icon: "clock",
            label: "Show timestamps",
            checked: showTs,
            keepOpen: true,
            onClick: () => setShowTs(v => !v)
          }, {
            icon: "wrap-text",
            label: "Wrap lines",
            checked: wrap,
            keepOpen: true,
            onClick: () => setWrap(v => !v)
          }, {
            divider: true
          }, {
            icon: "download",
            label: "Download logs",
            onClick: () => {
            }
          }]
        })), /*#__PURE__*/React.createElement("div", {
          className: "term" + (wrap ? " wrap" : "")
        }, lines.length === 0 ? /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "No lines match \u201C", q, "\u201D.")) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "# streaming ", task, " on ", (tasks.find(t => t.slot === task) || {}).node || service.nodes[0], " \xB7 ", rangeLabel, " \xB7 ", limit === "all" ? "all lines" : limit + " line cap")), lines.map((l, i) => /*#__PURE__*/React.createElement("div", {
          className: "ln",
          key: i
        }, showTs && /*#__PURE__*/React.createElement("span", {
          className: "ts"
        }, l.t), /*#__PURE__*/React.createElement("span", {
          className: "lv " + l.lvl
        }, l.lvl), /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, highlight(l.msg, q))))), live && lines.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, showTs && /*#__PURE__*/React.createElement("span", {
          className: "ts"
        }, " "), /*#__PURE__*/React.createElement("span", {
          className: "lv"
        }), /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, /*#__PURE__*/React.createElement("span", {
          className: "caret",
          style: {
            display: "inline-block"
          }
        })))));
      }

      function TerminalView({
                              service,
                              data
                            }) {
        const replicas = service.replicas[1];
        const [shell, setShell] = _useStateOv(data.shells && data.shells[0] || "/bin/sh");
        const [task, setTask] = _useStateOv(service.id + ".1");
        const [killed, setKilled] = _useStateOv(false);
        const taskOpts = Array.from({
          length: replicas
        }, (_, i) => service.id + "." + (i + 1));
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "sess-bar"
        }, replicas > 1 && /*#__PURE__*/React.createElement("label", {
          style: {
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "task"), /*#__PURE__*/React.createElement("select", {
          value: task,
          onChange: e => setTask(e.target.value)
        }, taskOpts.map(t => /*#__PURE__*/React.createElement("option", {
          key: t,
          value: t
        }, t)))), /*#__PURE__*/React.createElement("label", {
          style: {
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "shell"), /*#__PURE__*/React.createElement("select", {
          value: shell,
          onChange: e => setShell(e.target.value)
        }, (data.shells || ["/bin/sh"]).map(s => /*#__PURE__*/React.createElement("option", {
          key: s,
          value: s
        }, s)))), /*#__PURE__*/React.createElement("span", {
          className: "faint",
          style: {
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "clock",
          size: 13
        }), "idle timeout 30m \xB7 resumable"), !killed ? /*#__PURE__*/React.createElement("span", {
          className: "live"
        }, /*#__PURE__*/React.createElement("span", {
          className: "led"
        }), "session live") : /*#__PURE__*/React.createElement("span", {
          className: "warn-fg",
          style: {
            color: "var(--warn-fg)"
          }
        }, "session closed"), /*#__PURE__*/React.createElement("button", {
          className: "btn danger sm kill",
          onClick: () => setKilled(true),
          disabled: killed
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "square",
          size: 13
        }), "Kill session")), killed ? /*#__PURE__*/React.createElement("div", {
          className: "term",
          style: {
            display: "flex",
            alignItems: "center",
            justifyContent: "center"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "empty",
          style: {
            padding: "var(--space-10) var(--space-6)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "eg"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "power-off",
          size: 20
        })), /*#__PURE__*/React.createElement("div", {
          className: "et"
        }, "Session closed"), /*#__PURE__*/React.createElement("div", {
          className: "em"
        }, "The PTY was terminated and recorded in the audit log (start, attach, close). Reopen the terminal to start a new session."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary sm",
          style: {
            marginTop: "var(--space-1)"
          },
          onClick: () => setKilled(false)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "terminal-square",
          size: 14
        }), "New session"))) : /*#__PURE__*/React.createElement("div", {
          className: "term"
        }, /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "# attached to ", task, " on ", service.nodes[0], " \xB7 ", shell)), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            color: "var(--ok)"
          }
        }, "operator@", task), ":/app$ ps aux")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "PID  USER   %CPU  COMMAND")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "1    root   0.4   /sbin/tini -- node server.js")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "14   node   12.1  node server.js")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            color: "var(--ok)"
          }
        }, "operator@", task), ":/app$ cat /etc/hostname")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, task.replace(".", "-"), "-9f2a1c")), /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            color: "var(--ok)"
          }
        }, "operator@", task), ":/app$ ", /*#__PURE__*/React.createElement("span", {
          className: "caret",
          style: {
            display: "inline-block",
            verticalAlign: "text-bottom"
          }
        })))));
      }

      /* ---- Inspect (JSON) ----------------------------------------------------- */

      /* Deterministic pseudo-IDs so the same object always inspects to the same
   digest/UUID across opens — these are mock fixtures, not live API reads. */
      function _fnv(str) {
        let h = 0x811c9dc5;
        for (let i = 0; i < str.length; i++) {
          h ^= str.charCodeAt(i);
          h = Math.imul(h, 0x01000193) >>> 0;
        }
        return h >>> 0;
      }

      function _hex(seed, len) {
        let h = _fnv(seed),
            out = "";
        while (out.length < len) {
          out += h.toString(16).padStart(8, "0");
          h = _fnv(out);
        }
        return out.slice(0, len);
      }

      function _uuid(seed) {
        const h = _hex(seed, 32);
        return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20, 32)}`;
      }

      function buildServiceInspect(w) {
        const standalone = w.type === "Standalone";
        const digest = w.running && w.running !== "—" ? w.running : w.declared;
        const labels = w.compose ? {
          "com.docker.compose.project": w.compose,
          "com.docker.stack.namespace": w.compose
        } : w.type === "Swarm" ? {
          "com.docker.stack.namespace": w.id
        } : {};
        const obj = {
          ID: _uuid(w.id),
          Version: {
            Index: 1200 + _fnv(w.id) % 800
          },
          CreatedAt: "2026-05-31T13:46:02.118934201Z",
          UpdatedAt: w.lastAction && w.lastAction !== "—" ? "2026-06-03T14:01:11.402188340Z" : "2026-05-31T13:46:02.118934201Z",
          Spec: {
            Name: w.id,
            Labels: labels,
            TaskTemplate: {
              ContainerSpec: {
                Image: w.image + "@" + digest,
                Isolation: "default"
              },
              RestartPolicy: {
                Condition: "on-failure",
                Delay: 5000000000,
                MaxAttempts: 0
              },
              Placement: {
                Constraints: w.nodes.map(n => "node.hostname==" + n)
              },
              Runtime: "container",
              ForceUpdate: 0
            },
            Mode: standalone ? {
              Standalone: {}
            } : {
              Replicated: {
                Replicas: w.replicas[1]
              }
            },
            UpdateConfig: {
              Parallelism: 1,
              FailureAction: "rollback",
              Order: "stop-first"
            }
          },
          Endpoint: {
            Spec: {
              Mode: "vip"
            }
          },
          UpdateStatus: {
            State: w.forensics ? "rollback_completed" : w.status === "failed" ? "paused" : "completed",
            Message: w.forensics ? "rolled back to previous spec after task failures" : w.status === "failed" ? "update paused due to failure" : "update completed"
          }
        };
        return obj;
      }

      function buildTaskInspect(w, t, idx) {
        const failed = t.state === "failed";
        return {
          ID: _uuid(t.slot),
          Version: {
            Index: 1300 + idx
          },
          CreatedAt: "2026-05-31T13:46:02.200431900Z",
          UpdatedAt: failed ? "2026-06-03T14:00:11.880210400Z" : "2026-05-31T13:46:05.640771200Z",
          Slot: idx + 1,
          ServiceID: _uuid(w.id),
          NodeID: _uuid(t.node),
          Spec: {
            ContainerSpec: {
              Image: w.image + "@" + (t.digest && t.digest !== "—" ? t.digest : w.running)
            },
            RestartPolicy: {
              Condition: "on-failure",
              MaxAttempts: 0
            }
          },
          Status: {
            Timestamp: failed ? "2026-06-03T14:00:11.870002100Z" : "2026-05-31T13:46:05.610884300Z",
            State: failed ? "failed" : "running",
            Message: failed ? "started" : "started",
            Err: failed ? t.err || "task: non-zero exit (137)" : undefined,
            ContainerStatus: {
              ContainerID: _hex(t.slot, 64),
              PID: failed ? 0 : 14,
              ExitCode: failed ? 137 : 0
            },
            PortStatus: {}
          },
          DesiredState: failed ? "shutdown" : "running",
          NodeHostname: t.node
        };
      }

      /* Syntax highlight a JSON string into theme-aware token spans. */
      function highlightJSON(text) {
        const esc = text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
        return esc.replace(/("(?:\\u[a-zA-Z0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(?:true|false)\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+\-]?\d+)?)/g, m => {
          let cls = "j-num";
          if (/^"/.test(m)) cls = /:\s*$/.test(m) ? "j-key" : "j-str"; else if (/true|false/.test(m)) cls = "j-bool"; else if (/null/.test(m)) cls = "j-null";
          return "<span class=\"" + cls + "\">" + m + "</span>";
        });
      }

      function InspectView({
                             service,
                             data
                           }) {
        const w = service;
        const standalone = w.type === "Standalone";
        const tasks = resolveTasks(w, data);
        const targets = standalone ? [{
          key: "service",
          label: "Container",
          obj: buildServiceInspect(w)
        }] : [{
          key: "service",
          label: "Service",
          obj: buildServiceInspect(w)
        }, ...tasks.map((t, i) => ({
          key: t.slot,
          label: t.slot,
          obj: buildTaskInspect(w, t, i)
        }))];
        const [target, setTarget] = _useStateOv(targets[0].key);
        const [pretty, setPretty] = _useStateOv(true);
        const [copied, setCopied] = _useStateOv(false);
        const cur = targets.find(x => x.key === target) || targets[0];
        const text = pretty ? JSON.stringify(cur.obj, null, 2) : JSON.stringify(cur.obj);
        const copy = () => {
          try {
            navigator.clipboard && navigator.clipboard.writeText(text);
          } catch (e) {
          }
          setCopied(true);
          setTimeout(() => setCopied(false), 1400);
        };
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "logs-bar inspect-bar"
        }, /*#__PURE__*/React.createElement("label", {
          className: "logs-task"
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "inspect"), /*#__PURE__*/React.createElement("select", {
          value: target,
          onChange: e => setTarget(e.target.value),
          "aria-label": "Inspect target"
        }, targets.map(t => /*#__PURE__*/React.createElement("option", {
          key: t.key,
          value: t.key
        }, t.label)))), /*#__PURE__*/React.createElement("div", {
          className: "seg seg-sm",
          role: "group",
          "aria-label": "JSON format"
        }, /*#__PURE__*/React.createElement("button", {
          className: "seg-btn" + (pretty ? " on" : ""),
          "aria-pressed": pretty,
          onClick: () => setPretty(true)
        }, "Pretty"), /*#__PURE__*/React.createElement("button", {
          className: "seg-btn" + (!pretty ? " on" : ""),
          "aria-pressed": !pretty,
          onClick: () => setPretty(false)
        }, "Raw")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: copy,
          style: {
            marginLeft: "auto"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: copied ? "check" : "copy",
          size: 14
        }), copied ? "Copied" : "Copy JSON")), /*#__PURE__*/React.createElement("div", {
          className: "json-view" + (pretty ? "" : " raw")
        }, /*#__PURE__*/React.createElement("pre", {
          dangerouslySetInnerHTML: {
            __html: highlightJSON(text)
          }
        })));
      }

      function LogsDrawer({
                            panel,
                            data,
                            onClose
                          }) {
        if (!panel) return null;
        const [tab, setTab] = _useStateOv(panel.mode || "logs");
        const [full, setFull] = _useStateOv(false);
        _useEffectOv(() => {
          setTab(panel.mode || "logs");
        }, [panel]);
        _useEffectOv(() => {
          const h = e => {
            if (e.key === "Escape") {
              if (full) {
                setFull(false);
              } else {
                onClose();
              }
            }
          };
          window.addEventListener("keydown", h);
          return () => window.removeEventListener("keydown", h);
        }, [full]);
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onClose
        }), /*#__PURE__*/React.createElement("div", {
          className: "drawer" + (full ? " full" : ""),
          role: "dialog",
          "aria-modal": "true"
        }, /*#__PURE__*/React.createElement("div", {
          className: "drawer-h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: tab === "logs" ? "scroll-text" : tab === "terminal" ? "terminal-square" : "file-json",
          size: 17,
          className: "subtle"
        }), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "t"
        }, panel.service.id), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, panel.service.image)), /*#__PURE__*/React.createElement("div", {
          style: {
            marginLeft: "auto",
            display: "flex",
            gap: "var(--space-0-5)"
          }
        }, /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "logs" ? " active" : ""),
          onClick: () => setTab("logs"),
          style: {
            height: 32
          }
        }, "Logs"), /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "terminal" ? " active" : ""),
          onClick: () => setTab("terminal"),
          style: {
            height: 32
          }
        }, "Terminal"), /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "inspect" ? " active" : ""),
          onClick: () => setTab("inspect"),
          style: {
            height: 32
          }
        }, "Inspect"), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: () => setFull(f => !f),
          title: full ? "Exit full screen" : "Full screen",
          "aria-label": full ? "Exit full screen" : "Full screen",
          "aria-pressed": full,
          style: {
            marginLeft: "var(--space-2)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: full ? "minimize-2" : "maximize-2",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: onClose,
          "aria-label": "Close"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 16
        })))), tab === "logs" ? /*#__PURE__*/React.createElement(LogsView, {
          service: panel.service,
          data: data
        }) : tab === "terminal" ? /*#__PURE__*/React.createElement(TerminalView, {
          service: panel.service,
          data: data
        }) : /*#__PURE__*/React.createElement(InspectView, {
          service: panel.service,
          data: data
        })));
      }

      function Toasts({
                        toasts,
                        onDismiss
                      }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "toasts"
        }, toasts.map(t => /*#__PURE__*/React.createElement("div", {
          key: t.id,
          className: "toast " + (t.kind || "ok")
        }, /*#__PURE__*/React.createElement("span", {
          className: "i"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: t.icon || "circle-check",
          size: 16
        })), /*#__PURE__*/React.createElement("div", {
          style: {
            flex: 1
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "t"
        }, t.title), t.msg && /*#__PURE__*/React.createElement("div", {
          className: "m",
          dangerouslySetInnerHTML: {
            __html: t.msg
          }
        }), t.actions && /*#__PURE__*/React.createElement("div", {
          style: {
            display: "flex",
            gap: "var(--space-2)",
            marginTop: "var(--space-2-5)"
          }
        }, t.actions.map((a, i) => /*#__PURE__*/React.createElement("button", {
          key: i,
          className: "btn sm " + (i === 0 ? "secondary" : "ghost"),
          onClick: () => {
            a.onClick && a.onClick();
            onDismiss(t.id);
          }
        }, a.icon && /*#__PURE__*/React.createElement(Icon, {
          name: a.icon,
          size: 13
        }), a.label)))), /*#__PURE__*/React.createElement("button", {
          className: "copybtn",
          onClick: () => onDismiss(t.id),
          style: {
            color: "var(--fg-faint)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 14
        })))));
      }

      Object.assign(window, {
        ConfirmModal,
        CommandPalette,
        LogsDrawer,
        Toasts
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Overlays.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/RangePicker.jsx
  try {
    (() => {
      /* ============================================================================
   <RangePicker> — DriftLock design-system range component
   COMPOSES <Calendar>, <DatePicker>, and <TimePicker> — it owns range rules,
   presets, draft/commit state, and validation, but delegates all date/time
   entry to those components rather than reimplementing them.

   Modes: "datetime" (default) · "date" · "time".
   Presets: built-in keys ("15m","1h","6h","24h","7d","today","yesterday") or
   objects { key, label, getRange() } — getRange() is re-evaluated on open and
   on click so relative presets ("Last 15m") always resolve to *now*.
   Trigger → popover with preset rail + From/To fields + shared calendar +
   Apply / Cancel / Clear. Cancel restores the last committed value.
   ============================================================================ */
      const {
        useState: _rpState,
        useEffect: _rpEffect,
        useRef: _rpRef,
        useMemo: _rpMemo,
        useCallback: _rpCb
      } = React;
      const _RP_BUILTINS = {
        "15m": {
          label: "Last 15 minutes",
          ms: 15 * 60e3
        },
        "1h": {
          label: "Last 1 hour",
          ms: 60 * 60e3
        },
        "6h": {
          label: "Last 6 hours",
          ms: 6 * 3600e3
        },
        "24h": {
          label: "Last 24 hours",
          ms: 24 * 3600e3
        },
        "7d": {
          label: "Last 7 days",
          ms: 7 * 24 * 3600e3
        },
        "30d": {
          label: "Last 30 days",
          ms: 30 * 24 * 3600e3
        }
      };

      function _resolvePreset(p) {
        if (typeof p === "string") {
          if (_RP_BUILTINS[p]) {
            const b = _RP_BUILTINS[p];
            return {
              key: p,
              label: b.label,
              getRange: () => ({
                from: new Date(Date.now() - b.ms),
                to: new Date()
              })
            };
          }
          if (p === "today") return {
            key: p,
            label: "Today",
            getRange: () => ({
              from: window.DLPick.startOfDay(new Date()),
              to: new Date()
            })
          };
          if (p === "yesterday") return {
            key: p,
            label: "Yesterday",
            getRange: () => {
              const y = window.DLPick.addDays(new Date(), -1);
              return {
                from: window.DLPick.startOfDay(y),
                to: window.DLPick.endOfDay(y)
              };
            }
          };
          return {
            key: p,
            label: p,
            getRange: () => ({
              from: null,
              to: null
            })
          };
        }
        return p;
      }

      function RangePicker({
                             value,
                             defaultValue,
                             onChange,
                             mode = "datetime",
                             presets = ["15m", "1h", "6h", "24h", "7d"],
                             defaultPreset,
                             min,
                             max,
                             minDurationMs,
                             maxDurationMs,
                             firstDayOfWeek = 0,
                             locale,
                             format12h = false,
                             minuteStep = 1,
                             showSeconds = false,
                             clearable = true,
                             autoApply = false,
                             dynamicEnd = false,
                             placeholder = "Select range…",
                             label,
                             hint,
                             timezone,
                             align = "end",
                             triggerClassName,
                             onOpenChange
                           }) {
        const P = window.DLPick;
        const controlled = value !== undefined;
        const norm = r => r ? {
          from: P.toDate(r.from),
          to: P.toDate(r.to)
        } : null;
        const _seedPreset = !controlled && defaultValue === undefined && defaultPreset ? _resolvePreset(defaultPreset) : null;
        const [innerVal, setInnerVal] = _rpState(() => _seedPreset ? _seedPreset.getRange() : norm(defaultValue));
        const committed = controlled ? norm(value) : innerVal;
        const [open, setOpen] = _rpState(false);
        const [draft, setDraft] = _rpState(committed || {
          from: null,
          to: null
        });
        const [activePreset, setActivePreset] = _rpState(_seedPreset ? _seedPreset.key : null);
        const [committedPreset, setCommittedPreset] = _rpState(_seedPreset ? _seedPreset.key : null);
        const [view, setView] = _rpState(() => committed && committed.from || new Date());
        const [touched, setTouched] = _rpState(false);
        const rootRef = _rpRef(null);
        const triggerRef = _rpRef(null);
        const popRef = _rpRef(null);
        const [coords, setCoords] = _rpState(null);
        const resolved = _rpMemo(() => (presets || []).map(_resolvePreset), [presets]);
        const fmt = mode === "date" ? "MMM D, YYYY" : "MMM D, YYYY · " + (format12h ? "hh:mm A" : "HH:mm");
        _rpEffect(() => {
          onOpenChange && onOpenChange(open);
        }, [open]);

        // On open: seed the draft from the committed value (relative presets re-resolve
        // if the committed value WAS a preset), and mirror the committed preset into the
        // rail's draft highlight.
        const openPicker = () => {
          let seed = committed;
          if (committedPreset) {
            const pr = resolved.find(p => p.key === committedPreset);
            if (pr) seed = pr.getRange();
          }
          setActivePreset(committedPreset);
          setDraft(seed || {
            from: null,
            to: null
          });
          setView(seed && seed.from || new Date());
          setTouched(false);
          setOpen(true);
        };
        _rpEffect(() => {
          if (!open) return;
          const onDoc = e => {
            if (popRef.current && popRef.current.contains(e.target) || triggerRef.current && triggerRef.current.contains(e.target)) return;
            cancel();
          };
          const onEsc = e => {
            if (e.key === "Escape") {
              cancel();
              triggerRef.current && triggerRef.current.focus();
            }
          };
          document.addEventListener("mousedown", onDoc);
          document.addEventListener("keydown", onEsc, true);
          return () => {
            document.removeEventListener("mousedown", onDoc);
            document.removeEventListener("keydown", onEsc, true);
          };
        }, [open, committed]);

        // ---- validation --------------------------------------------------------
        const minD = P.toDate(min),
            maxD = P.toDate(max);
        const validate = r => {
          if (!r || !r.from || !r.to) return {
            ok: false,
            msg: r && (r.from || r.to) ? "Select both a start and an end." : null,
            partial: true
          };
          if (r.from > r.to) return {
            ok: false,
            msg: "Start must be on or before end."
          };
          if (minD && r.from < minD) return {
            ok: false,
            msg: "Start is before the earliest allowed date."
          };
          if (maxD && r.to > maxD) return {
            ok: false,
            msg: "End is after the latest allowed date."
          };
          const dur = r.to - r.from;
          if (minDurationMs && dur < minDurationMs) return {
            ok: false,
            msg: "Range is shorter than the minimum duration."
          };
          if (maxDurationMs && dur > maxDurationMs) return {
            ok: false,
            msg: "Range exceeds the maximum duration."
          };
          return {
            ok: true,
            msg: null
          };
        };
        const valid = validate(draft);

        // ---- mutate draft ------------------------------------------------------
        const setFrom = d => {
          setTouched(true);
          setActivePreset(null);
          setDraft(dr => ({
            ...dr,
            from: d
          }));
        };
        const setTo = d => {
          setTouched(true);
          setActivePreset(null);
          setDraft(dr => ({
            ...dr,
            to: d
          }));
        };

        // calendar click: alternate from → to, swap if needed
        const onCalPick = day => {
          setTouched(true);
          setActivePreset(null);
          const applyTimeOf = (base, src, fallbackEnd) => {
            const t = src || (mode === "date" ? null : null);
            const h = src ? src.getHours() : fallbackEnd ? 23 : 0;
            const m = src ? src.getMinutes() : fallbackEnd ? 59 : 0;
            const s = src ? src.getSeconds() : fallbackEnd ? 59 : 0;
            return new Date(day.getFullYear(), day.getMonth(), day.getDate(), h, m, s, 0);
          };
          setDraft(dr => {
            if (!dr.from || dr.from && dr.to) {
              return {
                from: applyTimeOf(day, dr.from, false),
                to: null
              };
            }
            const cand = applyTimeOf(day, dr.to, true);
            if (cand < dr.from) return {
              from: applyTimeOf(day, dr.from, false),
              to: dr.from
            };
            return {
              ...dr,
              to: cand
            };
          });
        };
        const onPreset = p => {
          const r = p.getRange();
          setActivePreset(p.key);
          setTouched(true);
          setDraft(r);
          setView(r.from || new Date());
          if (autoApply) commit(r, p.key);
        };
        const commit = (r = draft, presetKey = activePreset) => {
          const v = validate(r);
          if (!v.ok) return;
          const out = {
            from: r.from,
            to: dynamicEnd ? new Date() : r.to
          };
          if (!controlled) setInnerVal(out);
          setCommittedPreset(presetKey);
          onChange && onChange(out, presetKey);
          setOpen(false);
          triggerRef.current && triggerRef.current.focus();
        };
        const cancel = () => {
          setDraft(committed || {
            from: null,
            to: null
          });
          setActivePreset(committedPreset);
          setOpen(false);
        };
        const clearAll = () => {
          setDraft({
            from: null,
            to: null
          });
          setActivePreset(null);
          setCommittedPreset(null);
          setTouched(true);
          if (!controlled) setInnerVal(null);
          onChange && onChange(null, null);
        };

        // The popover is portalled to <body>, so position:fixed is genuinely
        // viewport-relative (no transformed ancestor). Plain clamp keeps it on-screen.
        const placePop = () => {
          const b = triggerRef.current,
              pop = popRef.current;
          if (!b || !pop) return;
          const tr = b.getBoundingClientRect();
          const pad = 10;
          const popW = pop.offsetWidth || 470;
          const popH = pop.offsetHeight || 420;
          let left = align === "end" ? tr.right - popW : tr.left;
          left = Math.max(pad, Math.min(left, window.innerWidth - popW - pad));
          let top = tr.bottom + 6;
          if (top + popH > window.innerHeight - pad) {
            const above = tr.top - 6 - popH;
            top = above > pad ? above : Math.max(pad, window.innerHeight - popH - pad);
          }
          setCoords({
            position: "fixed",
            top: Math.round(top),
            left: Math.round(left),
            right: "auto",
            zIndex: 70
          });
        };
        React.useLayoutEffect(() => {
          if (!open) {
            setCoords(null);
            return;
          }
          placePop();
          const id = requestAnimationFrame(placePop);
          const onWin = () => placePop();
          window.addEventListener("resize", onWin);
          window.addEventListener("scroll", onWin, true);
          return () => {
            cancelAnimationFrame(id);
            window.removeEventListener("resize", onWin);
            window.removeEventListener("scroll", onWin, true);
          };
        }, [open]);

        // ---- trigger label -----------------------------------------------------
        const triggerLabel = _rpMemo(() => {
          if (committedPreset) {
            const pr = resolved.find(p => p.key === committedPreset);
            if (pr) return pr.label;
          }
          if (committed && committed.from && committed.to) {
            // does it match a preset?
            const match = resolved.find(p => {
              const r = p.getRange();
              return r.from && r.to && Math.abs(r.from - committed.from) < 60e3 && Math.abs(r.to - committed.to) < 60e3;
            });
            if (match) return match.label;
            return P.formatDate(committed.from, fmt, locale) + "  →  " + P.formatDate(committed.to, fmt, locale);
          }
          return null;
        }, [committed && committed.from && committed.from.getTime(), committed && committed.to && committed.to.getTime(), committedPreset, fmt]);
        const timeOf = d => d ? {
          h: d.getHours(),
          m: d.getMinutes(),
          s: d.getSeconds()
        } : null;
        const withTime = (date, t) => date ? new Date(date.getFullYear(), date.getMonth(), date.getDate(), t ? t.h : 0, t ? t.m : 0, t ? t.s : 0, 0) : null;
        return /*#__PURE__*/React.createElement("div", {
          className: "dl-field dl-rangepicker",
          ref: rootRef
        }, label && /*#__PURE__*/React.createElement("label", {
          className: "dl-field-label"
        }, label), /*#__PURE__*/React.createElement("div", {
          className: "dl-pick-anchor"
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          ref: triggerRef,
          className: "dl-range-trigger" + (open ? " is-open" : "") + (triggerClassName ? " " + triggerClassName : ""),
          "aria-haspopup": "dialog",
          "aria-expanded": open,
          onClick: () => open ? cancel() : openPicker()
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "calendar-range",
          size: 15
        }), /*#__PURE__*/React.createElement("span", {
          className: "dl-range-label" + (triggerLabel ? "" : " ph")
        }, triggerLabel || placeholder), /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 14,
          className: "dl-range-caret"
        })), open && ReactDOM.createPortal(/*#__PURE__*/React.createElement("div", {
          ref: popRef,
          style: coords || {
            visibility: "hidden"
          },
          className: "dl-pop dl-range-pop",
          role: "dialog",
          "aria-label": "Custom range"
        }, resolved.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "dl-range-rail",
          role: "group",
          "aria-label": "Presets"
        }, resolved.map(p => /*#__PURE__*/React.createElement("button", {
          type: "button",
          key: p.key,
          className: "dl-range-presetrow" + (activePreset === p.key ? " active" : ""),
          "aria-pressed": activePreset === p.key,
          disabled: p.disabled,
          onClick: () => onPreset(p)
        }, p.label, activePreset === p.key && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 14
        })))), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-main"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-range-fields"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-range-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dl-range-collbl"
        }, "From"), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-inputs"
        }, mode !== "time" && /*#__PURE__*/React.createElement(DatePicker, {
          value: draft.from,
          onChange: d => setFrom(withTime(d, timeOf(draft.from))),
          max: draft.to || maxD,
          min: minD,
          locale: locale,
          firstDayOfWeek: firstDayOfWeek,
          clearable: false,
          placeholder: "Start date",
          align: "start"
        }), mode !== "date" && /*#__PURE__*/React.createElement(TimePicker, {
          value: timeOf(draft.from),
          onChange: t => setFrom(withTime(draft.from || draft.to || new Date(), t)),
          format: format12h ? "12h" : "24h",
          minuteStep: minuteStep,
          showSeconds: showSeconds,
          clearable: false,
          placeholder: "Start time",
          timezone: timezone,
          align: "start"
        }))), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dl-range-collbl"
        }, "To"), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-inputs"
        }, mode !== "time" && /*#__PURE__*/React.createElement(DatePicker, {
          value: draft.to,
          onChange: d => setTo(withTime(d, timeOf(draft.to) || {
            h: 23,
            m: 59,
            s: 59
          })),
          min: draft.from || minD,
          max: maxD,
          locale: locale,
          firstDayOfWeek: firstDayOfWeek,
          clearable: false,
          placeholder: "End date",
          align: "start"
        }), mode !== "date" && /*#__PURE__*/React.createElement(TimePicker, {
          value: timeOf(draft.to),
          onChange: t => setTo(withTime(draft.to || draft.from || new Date(), t)),
          format: format12h ? "12h" : "24h",
          minuteStep: minuteStep,
          showSeconds: showSeconds,
          clearable: false,
          placeholder: "End time",
          timezone: timezone,
          align: "start"
        })))), mode !== "time" && /*#__PURE__*/React.createElement(Calendar, {
          month: view,
          onMonthChange: setView,
          selected: null,
          onSelect: onCalPick,
          min: min,
          max: max,
          firstDayOfWeek: firstDayOfWeek,
          locale: locale,
          rangePreview: draft.from && draft.to ? draft : null
        }), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-foot"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-range-msg" + (touched && valid.msg ? " err" : "")
        }, touched && valid.msg ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(Icon, {
          name: "alert-circle",
          size: 13
        }), valid.msg) : valid.ok ? /*#__PURE__*/React.createElement("span", {
          className: "dl-range-dur"
        }, _humanDur(draft.to - draft.from)) : null), /*#__PURE__*/React.createElement("div", {
          className: "dl-range-actions"
        }, clearable && (committed || draft.from) && /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "btn ghost sm",
          onClick: clearAll
        }, "Clear"), /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "btn secondary sm",
          onClick: cancel
        }, "Cancel"), !autoApply && /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "btn primary sm",
          disabled: !valid.ok,
          onClick: () => commit()
        }, "Apply"))))), document.body)), hint && /*#__PURE__*/React.createElement("div", {
          className: "dl-field-hint"
        }, hint));
      }

      function _humanDur(ms) {
        if (ms == null || ms < 0) return "";
        const mins = Math.round(ms / 60e3);
        if (mins < 60) return mins + " min range";
        const hrs = Math.floor(mins / 60),
            rm = mins % 60;
        if (hrs < 48) return hrs + "h" + (rm ? " " + rm + "m" : "") + " range";
        const days = Math.floor(hrs / 24),
            rh = hrs % 24;
        return days + "d" + (rh ? " " + rh + "h" : "") + " range";
      }

      Object.assign(window, {
        RangePicker
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/RangePicker.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Resources.jsx
  try {
    (() => {
      /* Resources — non-primary Docker objects (resources.md): networks, volumes,
   configs, secrets, images. Observation and actions stay together. Removal of
   networks/volumes/configs/secrets routes through the dangerous-action
   preflight (handled by App's onMore/confirm).

   These stay tables on desktop/tablet: they are genuine reference data — rows of
   parallel boolean/metadata columns you scan and compare, where alignment reads
   better than cards. Below the mobile breakpoint each `.tbl.flip` row reflows
   into a stacked card (label : value pairs from data-label) so nothing
   h-scrolls (viewports.md). */
      const {
        useState: _useStateRes
      } = React;
      const RES_TABS = [{
        id: "networks",
        label: "Networks",
        icon: "network"
      }, {
        id: "volumes",
        label: "Volumes",
        icon: "hard-drive"
      }, {
        id: "configs",
        label: "Configs",
        icon: "file-cog"
      }, {
        id: "secrets",
        label: "Secrets",
        icon: "key-round"
      }, {
        id: "images",
        label: "Images",
        icon: "layers"
      }];

      function SafeCell({
                          ok
                        }) {
        return ok ? /*#__PURE__*/React.createElement("span", {
          className: "safe yes"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 13
        }), "Safe to remove") : /*#__PURE__*/React.createElement("span", {
          className: "safe no"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "lock",
          size: 13
        }), "In use");
      }

      function Bool({
                      v
                    }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, v ? "Yes" : "No");
      }

      /* Observation + actions stay together (resources.md). Inspect and Show consumers
   are always available; Remove is gated on “safe to remove” and routes through
   the dangerous-action preflight. */
      function ResActions({
                            removable,
                            onRemove
                          }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Resource actions"
        }, /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Inspect",
          "aria-label": "Inspect"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Show consumers",
          "aria-label": "Show consumers"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "share-2",
          size: 15
        })), removable ? /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Remove",
          "aria-label": "Remove",
          onClick: onRemove
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 15
        })) : /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          disabled: true,
          "aria-label": "Remove"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 15
        })), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, "In use \u2014 removal blocked")));
      }

      function Resources({
                           data,
                           onPreflight
                         }) {
        const [tab, setTab] = _useStateRes("networks");
        const [q, setQ] = _useStateRes("");
        const [safeOnly, setSafeOnly] = _useStateRes(false);
        const r = data.resources;
        const ql = q.trim().toLowerCase();
        const nameOf = x => x.name || x.ref || "";
        const isRemovable = (t, x) => t === "volumes" ? x.reclaim && !x.protected : t === "images" ? false : !!x.removable;
        const filterRows = (t, arr) => arr.filter(x => (!ql || (nameOf(x) + " " + (x.driver || "") + " " + (x.scope || "") + " " + (x.platform || "") + " " + (x.policy || "")).toLowerCase().includes(ql)) && (!safeOnly || isRemovable(t, x)));
        const rows = filterRows(tab, r[tab]);
        const isEmpty = rows.length === 0;
        const supportsSafe = tab !== "images";
        const changeTab = id => {
          setTab(id);
          setSafeOnly(false);
        };
        const clearAll = () => {
          setQ("");
          setSafeOnly(false);
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Resources"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Networks, volumes, configs, secrets, and images \xB7 observation and actions together"))), /*#__PURE__*/React.createElement("div", {
          className: "tabs scroll-x",
          style: {
            marginBottom: "var(--space-3-5)"
          }
        }, RES_TABS.map(t => /*#__PURE__*/React.createElement("button", {
          key: t.id,
          className: "tab" + (tab === t.id ? " active" : ""),
          onClick: () => changeTab(t.id)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: t.icon,
          size: 15
        }), t.label, /*#__PURE__*/React.createElement("span", {
          className: "faint mono",
          style: {
            marginLeft: "var(--space-0-5)"
          }
        }, r[t.id].length)))), /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": "Filter " + tab
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter " + tab + " by name…"
        }), supportsSafe && /*#__PURE__*/React.createElement("button", {
          className: "chip" + (safeOnly ? " on" : ""),
          "aria-pressed": safeOnly,
          onClick: () => setSafeOnly(v => !v)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 13
        }), "Safe to remove", /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, r[tab].filter(x => isRemovable(tab, x)).length)), /*#__PURE__*/React.createElement("span", {
          className: "fb-count"
        }, rows.length, " of ", r[tab].length)), isEmpty ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No " + tab + " match this filter.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap"
        }, tab === "networks" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Name"), /*#__PURE__*/React.createElement("th", null, "Driver"), /*#__PURE__*/React.createElement("th", null, "Scope"), /*#__PURE__*/React.createElement("th", null, "Attachable"), /*#__PURE__*/React.createElement("th", null, "Internal"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Used by"), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(n => /*#__PURE__*/React.createElement("tr", {
          key: n.name,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, n.name), /*#__PURE__*/React.createElement("td", {
          "data-label": "Driver",
          className: "subtle"
        }, n.driver), /*#__PURE__*/React.createElement("td", {
          "data-label": "Scope",
          className: "subtle"
        }, n.scope), /*#__PURE__*/React.createElement("td", {
          "data-label": "Attachable"
        }, /*#__PURE__*/React.createElement(Bool, {
          v: n.attachable
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Internal"
        }, /*#__PURE__*/React.createElement(Bool, {
          v: n.internal
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by",
          className: "num"
        }, n.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Safe to remove?"
        }, /*#__PURE__*/React.createElement(SafeCell, {
          ok: n.removable
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          removable: n.removable,
          onRemove: () => onPreflight({
            kind: "network",
            name: n.name
          })
        })))))), tab === "volumes" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Name"), /*#__PURE__*/React.createElement("th", null, "Driver"), /*#__PURE__*/React.createElement("th", null, "Mountpoint"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Used by"), /*#__PURE__*/React.createElement("th", null, "Last seen used"), /*#__PURE__*/React.createElement("th", null, "Protected?"), /*#__PURE__*/React.createElement("th", null, "Reclaim candidate?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(v => /*#__PURE__*/React.createElement("tr", {
          key: v.name,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, v.name), /*#__PURE__*/React.createElement("td", {
          "data-label": "Driver",
          className: "subtle"
        }, v.driver), /*#__PURE__*/React.createElement("td", {
          "data-label": "Mountpoint",
          className: "subtle mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, v.mountpoint || "—"), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by",
          className: "num"
        }, v.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Last seen used",
          className: "subtle mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, v.lastUsed), /*#__PURE__*/React.createElement("td", {
          "data-label": "Protected?"
        }, v.protected ? /*#__PURE__*/React.createElement("span", {
          className: "safe no"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield",
          size: 13
        }), "Protected") : /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Reclaim candidate?"
        }, v.reclaim ? /*#__PURE__*/React.createElement("span", {
          className: "ubadge u-avail"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "trash-2",
          size: 12
        }), "candidate") : /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          removable: v.reclaim && !v.protected,
          onRemove: () => onPreflight({
            kind: "volume",
            name: v.name
          })
        })))))), tab === "configs" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Name"), /*#__PURE__*/React.createElement("th", null, "Created"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Used by services"), /*#__PURE__*/React.createElement("th", null, "Labels"), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(c => /*#__PURE__*/React.createElement("tr", {
          key: c.name,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, c.name), /*#__PURE__*/React.createElement("td", {
          "data-label": "Created",
          className: "subtle"
        }, c.created), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by services",
          className: "num"
        }, c.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Labels"
        }, c.labels && c.labels.length ? c.labels.map(l => /*#__PURE__*/React.createElement("span", {
          key: l,
          className: "label-chip mono"
        }, l)) : /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Safe to remove?"
        }, /*#__PURE__*/React.createElement(SafeCell, {
          ok: c.removable
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          removable: c.removable,
          onRemove: () => onPreflight({
            kind: "config",
            name: c.name
          })
        })))))), tab === "secrets" && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "res-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "eye-off",
          size: 14
        }), "Metadata only \u2014 secret values are never shown."), /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Name"), /*#__PURE__*/React.createElement("th", null, "Created"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Used by services"), /*#__PURE__*/React.createElement("th", null, "Labels"), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(s => /*#__PURE__*/React.createElement("tr", {
          key: s.name,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, s.name), /*#__PURE__*/React.createElement("td", {
          "data-label": "Created",
          className: "subtle"
        }, s.created), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by services",
          className: "num"
        }, s.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Labels"
        }, /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Safe to remove?"
        }, /*#__PURE__*/React.createElement(SafeCell, {
          ok: s.removable
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          removable: s.removable,
          onRemove: () => onPreflight({
            kind: "secret",
            name: s.name
          })
        }))))))), tab === "images" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Reference"), /*#__PURE__*/React.createElement("th", null, "Digest"), /*#__PURE__*/React.createElement("th", null, "Platform"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Size"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Used by"), /*#__PURE__*/React.createElement("th", null, "Policy"), /*#__PURE__*/React.createElement("th", null, "Update"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(im => /*#__PURE__*/React.createElement("tr", {
          key: im.ref,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead mono",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, im.ref), /*#__PURE__*/React.createElement("td", {
          "data-label": "Digest",
          className: "mono subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, fmtDigest(im.digest)), /*#__PURE__*/React.createElement("td", {
          "data-label": "Platform",
          className: "subtle mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, im.platform || "—"), /*#__PURE__*/React.createElement("td", {
          "data-label": "Size",
          className: "num"
        }, im.size), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by",
          className: "num"
        }, im.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Policy",
          className: "subtle"
        }, im.policy || "—"), /*#__PURE__*/React.createElement("td", {
          "data-label": "Update"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: im.update,
          from: im.from,
          to: im.to
        })))))))));
      }

      Object.assign(window, {
        Resources
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Resources.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Settings.jsx
  try {
    (() => {
      /* Settings — "boring and not used daily" (activity-settings.md). Sections:
   Authentication / RBAC / Agents / Registries / Notifications / Maintenance
   config source / Terminal policy / Audit sinks / Appearance. Appearance owns
   the theme selector (theming-and-i18n.md → "lives under Settings → Appearance"). */
      const SETTINGS_SECTIONS = [{
        id: "authentication",
        label: "Authentication",
        icon: "shield"
      }, {
        id: "rbac",
        label: "RBAC",
        icon: "users"
      }, {
        id: "agents",
        label: "Agents",
        icon: "radio"
      }, {
        id: "registries",
        label: "Registries",
        icon: "package"
      }, {
        id: "notifications",
        label: "Notifications",
        icon: "bell"
      }, {
        id: "maintenance",
        label: "Maintenance config source",
        icon: "git-branch"
      }, {
        id: "terminal",
        label: "Terminal policy",
        icon: "terminal-square"
      }, {
        id: "audit",
        label: "Audit sinks",
        icon: "archive"
      }, {
        id: "appearance",
        label: "Appearance",
        icon: "palette"
      }];

      function Settings({
                          theme,
                          onTheme,
                          reducedMotion,
                          onReducedMotion
                        }) {
        const [section, setSection] = React.useState("appearance");
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Settings"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Cluster-wide configuration \xB7 most operators rarely need to be here"))), /*#__PURE__*/React.createElement("div", {
          className: "settings-grid"
        }, /*#__PURE__*/React.createElement("nav", {
          className: "settings-nav",
          "aria-label": "Settings sections"
        }, SETTINGS_SECTIONS.map(s => /*#__PURE__*/React.createElement("button", {
          key: s.id,
          className: "set-item" + (section === s.id ? " active" : ""),
          "aria-current": section === s.id ? "true" : undefined,
          onClick: () => setSection(s.id)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: s.icon,
          size: 16
        }), s.label))), /*#__PURE__*/React.createElement("div", {
          className: "card settings-panel"
        }, section === "appearance" ? /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "set-row"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "set-label"
        }, "Theme"), /*#__PURE__*/React.createElement("div", {
          className: "set-help"
        }, "System follows your device appearance; Light and Dark override it.")), /*#__PURE__*/React.createElement("div", {
          className: "seg",
          role: "radiogroup",
          "aria-label": "Theme"
        }, [["system", "System", "monitor"], ["light", "Light", "sun"], ["dark", "Dark", "moon"]].map(([v, lbl, ic]) => /*#__PURE__*/React.createElement("button", {
          key: v,
          role: "radio",
          "aria-checked": theme === v,
          className: "seg-btn" + (theme === v ? " on" : ""),
          onClick: () => onTheme(v)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: ic,
          size: 14
        }), lbl)))), /*#__PURE__*/React.createElement("div", {
          className: "set-row"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "set-label"
        }, "Reduce motion"), /*#__PURE__*/React.createElement("div", {
          className: "set-help"
        }, "Skeleton shimmer and transitions degrade to fades; drawers appear instantly. Defaults to your system preference.")), /*#__PURE__*/React.createElement("button", {
          role: "switch",
          "aria-checked": reducedMotion,
          className: "switch" + (reducedMotion ? " on" : ""),
          onClick: () => onReducedMotion(!reducedMotion)
        }, /*#__PURE__*/React.createElement("span", {
          className: "knob"
        }))), /*#__PURE__*/React.createElement("div", {
          className: "set-row"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "set-label"
        }, "Density"), /*#__PURE__*/React.createElement("div", {
          className: "set-help"
        }, "Comfortable spacing suits most operators; compact fits more rows on screen.")), /*#__PURE__*/React.createElement("div", {
          className: "seg",
          role: "radiogroup",
          "aria-label": "Density"
        }, /*#__PURE__*/React.createElement("button", {
          role: "radio",
          "aria-checked": "true",
          className: "seg-btn on"
        }, "Comfortable"), /*#__PURE__*/React.createElement("button", {
          role: "radio",
          "aria-checked": "false",
          className: "seg-btn"
        }, "Compact")))) : /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement(Empty, {
          icon: SETTINGS_SECTIONS.find(s => s.id === section).icon,
          title: SETTINGS_SECTIONS.find(s => s.id === section).label,
          body: "This section is part of the settings information architecture from the spec. Appearance is wired up in this kit; the rest are placeholders for the real configuration surfaces."
        })))));
      }

      Object.assign(window, {
        Settings
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Settings.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Shell.jsx
  try {
    (() => {
      /* Sidebar + Topbar for the DriftLock console.
   Navigation taxonomy is canonical per navigation.md (Main Navigation):
   Dashboard / Workloads / Containers / Resources / Nodes / Maintenance /
   Activity / Settings. navigation.md orders Resources BEFORE Nodes (both in the
   nav list and the layout diagram), so that is what ships here. Docs is NOT a
   nav item — docs are link targets from empty-state CTAs only. */
      const NAV = [{
        id: "dashboard",
        label: "Dashboard",
        icon: "layout-dashboard",
        chord: "d"
      }, {
        id: "workloads",
        label: "Workloads",
        icon: "boxes",
        chord: "w"
      }, {
        id: "containers",
        label: "Containers",
        icon: "container",
        chord: "c"
      }, {
        id: "resources",
        label: "Resources",
        icon: "network",
        chord: "r"
      }, {
        id: "nodes",
        label: "Nodes",
        icon: "server",
        chord: "n"
      }, {
        id: "maintenance",
        label: "Maintenance",
        icon: "calendar-clock",
        chord: "m"
      }, {
        id: "activity",
        label: "Activity",
        icon: "history",
        chord: "a"
      }, {
        id: "settings",
        label: "Settings",
        icon: "settings",
        chord: "s"
      }];

      /* Which top-level nav item a detail view belongs to. */
      const VIEW_PARENT = {
        workload: "workloads",
        node: "nodes",
        container: "containers"
      };

      function Sidebar({
                         view,
                         onNav,
                         problemCount,
                         navOpen,
                         onClose
                       }) {
        const parent = VIEW_PARENT[view] || view;
        return /*#__PURE__*/React.createElement("nav", {
          className: "sidebar" + (navOpen ? " open" : ""),
          role: "navigation",
          "aria-label": "Main"
        }, /*#__PURE__*/React.createElement("div", {
          className: "brand"
        }, /*#__PURE__*/React.createElement("img", {
          src: "../../assets/logomark.svg",
          alt: "DriftLock"
        }), /*#__PURE__*/React.createElement("span", {
          className: "wm"
        }, "Drift", /*#__PURE__*/React.createElement("b", null, "Lock")), /*#__PURE__*/React.createElement("button", {
          className: "nav-close",
          "aria-label": "Close navigation",
          onClick: onClose
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 18
        }))), /*#__PURE__*/React.createElement("ul", {
          className: "nav-list"
        }, NAV.map(n => {
          const active = parent === n.id;
          return /*#__PURE__*/React.createElement("li", {
            key: n.id
          }, /*#__PURE__*/React.createElement("button", {
            className: "nav-item" + (active ? " active" : ""),
            "aria-current": active ? "page" : undefined,
            title: n.label,
            onClick: () => {
              onNav(n.id);
              onClose && onClose();
            }
          }, /*#__PURE__*/React.createElement(Icon, {
            name: n.icon,
            size: 17
          }), /*#__PURE__*/React.createElement("span", {
            className: "lbl"
          }, n.label), n.id === "dashboard" && problemCount > 0 && /*#__PURE__*/React.createElement("span", {
            className: "warn-count",
            title: problemCount + " items need attention"
          }, problemCount)));
        })), /*#__PURE__*/React.createElement("div", {
          className: "spacer"
        }), /*#__PURE__*/React.createElement("div", {
          className: "side-hint"
        }, "Press ", /*#__PURE__*/React.createElement("kbd", null, "?"), " for shortcuts \xB7 ", /*#__PURE__*/React.createElement("kbd", null, "g"), " then a key to navigate"));
      }

      /* Top bar = global navigation chrome only (navigation.md § Top Bar):
   health indicator · global search · quick theme cycle · user/session.
   No per-page title (that lives in the page header), no notifications bell
   (undefined in the spec). The theme button is a fast cycle (System → Light →
   Dark) over the same state owned by the full selector in Settings → Appearance. */
      const THEME_META = {
        system: ["monitor", "System"],
        light: ["sun", "Light"],
        dark: ["moon", "Dark"]
      };

      function Topbar({
                        connLost,
                        agentOffline,
                        onToggleConn,
                        onOpenPalette,
                        onNav,
                        onOpenNav,
                        theme,
                        onCycleTheme,
                        showRefresh,
                        refreshing,
                        freshness,
                        onRefreshData
                      }) {
        const [themeIcon, themeLabel] = THEME_META[theme] || THEME_META.system;
        return /*#__PURE__*/React.createElement("header", {
          className: "topbar",
          role: "banner"
        }, /*#__PURE__*/React.createElement("button", {
          className: "nav-burger",
          "aria-label": "Open navigation",
          onClick: onOpenNav
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "menu",
          size: 20
        })), /*#__PURE__*/React.createElement("button", {
          className: "health" + (connLost ? " bad" : ""),
          onClick: onToggleConn,
          title: "Controller connectivity (click to simulate connection loss)",
          "aria-label": connLost ? "Controller unreachable" : "Controller connected"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), connLost ? "Controller unreachable" : "Connected"), /*#__PURE__*/React.createElement("div", {
          className: "spacer",
          style: {
            flex: 1
          }
        }), /*#__PURE__*/React.createElement("button", {
          className: "search",
          onClick: onOpenPalette,
          "aria-label": "Search or run a command"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 15
        }), /*#__PURE__*/React.createElement("span", null, "Search or run a command\u2026"), /*#__PURE__*/React.createElement("span", {
          className: "kbd-group"
        }, /*#__PURE__*/React.createElement("span", {
          className: "kbd"
        }, "/"), /*#__PURE__*/React.createElement("span", {
          className: "kbd"
        }, MOD_LABEL))), /*#__PURE__*/React.createElement("div", {
          className: "topbar-user"
        }, showRefresh && /*#__PURE__*/React.createElement("button", {
          className: "icon-btn refresh-btn",
          onClick: onRefreshData,
          disabled: connLost || refreshing,
          "aria-busy": refreshing,
          title: connLost ? "Controller unreachable — can’t refresh" : refreshing ? "Refreshing…" : "Refresh backend data (updated " + freshness + ")",
          "aria-label": refreshing ? "Refreshing data" : "Refresh backend data, last updated " + freshness
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 15,
          className: refreshing ? "spin" : ""
        })), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn theme-toggle",
          onClick: onCycleTheme,
          title: "Theme: " + themeLabel + " · click to switch",
          "aria-label": "Theme: " + themeLabel + ". Click to switch theme."
        }, /*#__PURE__*/React.createElement(Icon, {
          name: themeIcon,
          size: 16
        })), /*#__PURE__*/React.createElement("button", {
          className: "user-chip",
          "aria-label": "Account: roberto, Operator",
          title: "roberto \xB7 Operator"
        }, /*#__PURE__*/React.createElement("span", {
          className: "avatar"
        }, "ro"), /*#__PURE__*/React.createElement("span", {
          className: "who"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, "roberto"), /*#__PURE__*/React.createElement("span", {
          className: "ro"
        }, "Operator")), /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 14,
          className: "faint"
        }))));
      }

      Object.assign(window, {
        Sidebar,
        Topbar,
        NAV
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Shell.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/TimePicker.jsx
  try {
    (() => {
      /* ============================================================================
   <TimePicker> — DriftLock design-system time component
   Parsing text input + column picker (hour / minute / optional second / AM·PM).
   24h or 12h, configurable granularity (minuteStep, showSeconds), min/max +
   disabledTime constraints, quick presets, clearing, validation states.
   Value is { h, m, s } (24h internal) — controlled or uncontrolled.
   ============================================================================ */
      const {
        useState: _tpState,
        useEffect: _tpEffect,
        useRef: _tpRef,
        useMemo: _tpMemo
      } = React;

      function _normTime(v) {
        if (v == null || v === "") return null;
        if (typeof v === "object" && "h" in v) return {
          h: v.h,
          m: v.m || 0,
          s: v.s || 0
        };
        if (v instanceof Date) return {
          h: v.getHours(),
          m: v.getMinutes(),
          s: v.getSeconds()
        };
        // string "HH:mm[:ss]"
        const p = window.DLPick.parseTime(String(v), "24h");
        return p;
      }

      function TimePicker({
                            value,
                            defaultValue,
                            onChange,
                            format = "24h",
                            minuteStep = 1,
                            secondStep = 1,
                            showSeconds = false,
                            min,
                            max,
                            disabledTime,
                            separator = ":",
                            padHours = true,
                            clearable = true,
                            placeholder,
                            state,
                            readOnly = false,
                            disabled = false,
                            label,
                            hint,
                            timezone,
                            presets = ["now", "sod", "eod"],
                            id,
                            name,
                            align = "start",
                            onOpenChange
                          }) {
        const P = window.DLPick;
        const controlled = value !== undefined;
        const [innerVal, setInnerVal] = _tpState(() => _normTime(defaultValue));
        const sel = controlled ? _normTime(value) : innerVal;
        const [open, setOpen] = _tpState(false);
        const [text, setText] = _tpState(sel ? P.formatTime(sel, {
          format,
          showSeconds,
          separator,
          pad: padHours
        }) : "");
        const [typing, setTyping] = _tpState(false);
        const [parseErr, setParseErr] = _tpState(false);
        const rootRef = _tpRef(null);
        const inputRef = _tpRef(null);
        const colRefs = {
          h: _tpRef(null),
          m: _tpRef(null),
          s: _tpRef(null)
        };
        const effState = disabled ? "disabled" : parseErr ? "error" : state;
        const isReadOnly = readOnly || effState === "readonly";
        const ph = placeholder || (format === "12h" ? showSeconds ? "hh:mm:ss AM" : "hh:mm AM" : showSeconds ? "HH:mm:ss" : "HH:mm");
        const minT = _normTime(min),
            maxT = _normTime(max);
        const outOfBounds = t => {
          const v = P.minutesOfDay(t);
          if (minT && v < P.minutesOfDay(minT)) return true;
          if (maxT && v > P.minutesOfDay(maxT)) return true;
          if (disabledTime && disabledTime(t)) return true;
          return false;
        };
        _tpEffect(() => {
          if (!typing) setText(sel ? P.formatTime(sel, {
            format,
            showSeconds,
            separator,
            pad: padHours
          }) : "");
        }, [sel && sel.h * 3600 + sel.m * 60 + sel.s, format, showSeconds]);
        _tpEffect(() => {
          onOpenChange && onOpenChange(open);
        }, [open]);
        _tpEffect(() => {
          if (!open) return;
          const onDoc = e => {
            if (rootRef.current && !rootRef.current.contains(e.target)) setOpen(false);
          };
          const onEsc = e => {
            if (e.key === "Escape") {
              setOpen(false);
              inputRef.current && inputRef.current.focus();
            }
          };
          document.addEventListener("mousedown", onDoc);
          document.addEventListener("keydown", onEsc, true);
          // scroll selected into view (centred) in each column — slight delay so the
          // popover has laid out and offsetTop is real.
          const _sc = setTimeout(() => {
            Object.values(colRefs).forEach(r => {
              const col = r.current;
              const el = col && col.querySelector("[aria-selected=\"true\"]");
              if (el) col.scrollTop = el.offsetTop - col.clientHeight / 2 + el.offsetHeight / 2;
            });
          }, 50);
          return () => {
            document.removeEventListener("mousedown", onDoc);
            document.removeEventListener("keydown", onEsc, true);
            clearTimeout(_sc);
          };
        }, [open]);
        const commit = t => {
          if (!controlled) setInnerVal(t);
          setParseErr(false);
          onChange && onChange(t, t ? P.formatTime(t, {
            format: "24h",
            showSeconds: true
          }) : "");
        };
        const setPart = (part, val) => {
          const base = sel || {
            h: 0,
            m: 0,
            s: 0
          };
          const next = {
            ...base,
            [part]: val
          };
          commit(next);
          setTyping(false);
          setText(P.formatTime(next, {
            format,
            showSeconds,
            separator,
            pad: padHours
          }));
        };
        const onBlur = () => {
          setTyping(false);
          if (!text.trim()) {
            commit(null);
            return;
          }
          const parsed = P.parseTime(text, format);
          if (parsed) {
            const t = {
              h: parsed.h,
              m: parsed.m,
              s: showSeconds ? parsed.s : 0
            };
            commit(t);
            setText(P.formatTime(t, {
              format,
              showSeconds,
              separator,
              pad: padHours
            }));
          } else setParseErr(true);
        };
        const clear = e => {
          e.stopPropagation();
          commit(null);
          setText("");
          setTyping(false);
          inputRef.current && inputRef.current.focus();
        };
        const applyPreset = k => {
          const now = new Date();
          const map = {
            now: {
              h: now.getHours(),
              m: now.getMinutes(),
              s: now.getSeconds()
            },
            sod: {
              h: 0,
              m: 0,
              s: 0
            },
            eod: {
              h: 23,
              m: 59,
              s: 59
            }
          };
          const t = map[k];
          commit(t);
          setTyping(false);
          setText(P.formatTime(t, {
            format,
            showSeconds,
            separator,
            pad: padHours
          }));
        };
        const PRESET_LABEL = {
          now: "Now",
          sod: "Start of day",
          eod: "End of day"
        };

        // columns
        const hours = format === "12h" ? Array.from({
          length: 12
        }, (_, i) => i + 1) : Array.from({
          length: 24
        }, (_, i) => i);
        const minutes = Array.from({
          length: Math.ceil(60 / minuteStep)
        }, (_, i) => i * minuteStep);
        const seconds = Array.from({
          length: Math.ceil(60 / secondStep)
        }, (_, i) => i * secondStep);
        const cur = sel || {
          h: 0,
          m: 0,
          s: 0
        };
        const ampm = cur.h < 12 ? "AM" : "PM";
        const selHour12 = cur.h % 12 === 0 ? 12 : cur.h % 12;
        const setHour = h => {
          if (format === "12h") {
            const base = ampm === "PM" ? h % 12 + 12 : h % 12;
            setPart("h", base);
          } else setPart("h", h);
        };
        const setAmPm = ap => {
          let h = cur.h % 12;
          if (ap === "PM") h += 12;
          setPart("h", h);
        };
        const colKeyNav = (e, list, val, onSet, idx) => {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            const d = e.key === "ArrowDown" ? 1 : -1;
            const ni = Math.max(0, Math.min(list.length - 1, idx + d));
            onSet(list[ni]);
          }
        };
        const Column = ({
                          list,
                          selVal,
                          onSet,
                          label: cl,
                          colRef,
                          fmt
                        }) => /*#__PURE__*/React.createElement("div", {
          className: "dl-tcol",
          role: "listbox",
          "aria-label": cl,
          ref: colRef
        }, list.map((v, i) => {
          const isSel = v === selVal;
          const probe = cl === "Hour" ? format === "12h" ? {
            h: ampm === "PM" ? v % 12 + 12 : v % 12,
            m: cur.m,
            s: cur.s
          } : {
            ...cur,
            h: v
          } : cl === "Minute" ? {
            ...cur,
            m: v
          } : {
            ...cur,
            s: v
          };
          const dis = cl !== "Period" && outOfBounds(probe);
          return /*#__PURE__*/React.createElement("button", {
            type: "button",
            key: v,
            role: "option",
            "aria-selected": isSel,
            disabled: dis,
            className: "dl-tcell" + (isSel ? " sel" : ""),
            tabIndex: isSel ? 0 : -1,
            onKeyDown: e => colKeyNav(e, list, selVal, onSet, i),
            onClick: () => onSet(v)
          }, fmt ? fmt(v) : P.pad(v));
        }));
        return /*#__PURE__*/React.createElement("div", {
          className: "dl-field dl-timepicker" + (disabled ? " is-disabled" : ""),
          ref: rootRef
        }, label && /*#__PURE__*/React.createElement("label", {
          className: "dl-field-label",
          htmlFor: id
        }, label), /*#__PURE__*/React.createElement("div", {
          className: "dl-pick-anchor"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-pick-input" + (effState ? " is-" + effState : "") + (open ? " is-open" : ""),
          onClick: () => {
            if (!disabled && !isReadOnly) {
              setOpen(true);
              inputRef.current && inputRef.current.focus();
            }
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "clock",
          size: 15
        }), /*#__PURE__*/React.createElement("input", {
          ref: inputRef,
          id: id,
          name: name,
          type: "text",
          inputMode: "numeric",
          value: text,
          placeholder: ph,
          disabled: disabled,
          readOnly: isReadOnly,
          autoComplete: "off",
          role: "combobox",
          "aria-expanded": open,
          "aria-haspopup": "dialog",
          "aria-label": label || "Time",
          "aria-invalid": effState === "error",
          onFocus: () => {
            if (!isReadOnly) setOpen(true);
          },
          onChange: e => {
            setTyping(true);
            setText(e.target.value);
            setParseErr(false);
          },
          onBlur: onBlur,
          onKeyDown: e => {
            if (e.key === "Enter") {
              e.preventDefault();
              onBlur();
            }
            if (e.key === "ArrowDown" && !open) setOpen(true);
          }
        }), timezone && /*#__PURE__*/React.createElement("span", {
          className: "dl-tz",
          title: "Timezone"
        }, timezone), clearable && sel && !disabled && !isReadOnly && /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "dl-pick-clear",
          "aria-label": "Clear time",
          onMouseDown: e => e.preventDefault(),
          onClick: clear
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 13
        })), effState === "error" && /*#__PURE__*/React.createElement(Icon, {
          name: "alert-circle",
          size: 15,
          className: "dl-state-ic err"
        }), effState === "warning" && /*#__PURE__*/React.createElement(Icon, {
          name: "alert-triangle",
          size: 15,
          className: "dl-state-ic warn"
        }), effState === "success" && /*#__PURE__*/React.createElement(Icon, {
          name: "check-circle",
          size: 15,
          className: "dl-state-ic ok"
        })), open && /*#__PURE__*/React.createElement("div", {
          className: "dl-pop dl-pop-" + align + " dl-time-pop",
          role: "dialog",
          "aria-label": "Choose time"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dl-tcols"
        }, /*#__PURE__*/React.createElement(Column, {
          list: hours,
          selVal: format === "12h" ? selHour12 : cur.h,
          onSet: setHour,
          label: "Hour",
          colRef: colRefs.h,
          fmt: v => padHours ? P.pad(v) : String(v)
        }), /*#__PURE__*/React.createElement("span", {
          className: "dl-tsep"
        }, separator), /*#__PURE__*/React.createElement(Column, {
          list: minutes,
          selVal: cur.m,
          onSet: v => setPart("m", v),
          label: "Minute",
          colRef: colRefs.m
        }), showSeconds && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
          className: "dl-tsep"
        }, separator), /*#__PURE__*/React.createElement(Column, {
          list: seconds,
          selVal: cur.s,
          onSet: v => setPart("s", v),
          label: "Second",
          colRef: colRefs.s
        })), format === "12h" && /*#__PURE__*/React.createElement("div", {
          className: "dl-tcol dl-tcol-ap",
          role: "listbox",
          "aria-label": "Period"
        }, ["AM", "PM"].map(ap => /*#__PURE__*/React.createElement("button", {
          type: "button",
          key: ap,
          role: "option",
          "aria-selected": ampm === ap,
          className: "dl-tcell" + (ampm === ap ? " sel" : ""),
          onClick: () => setAmPm(ap)
        }, ap)))), presets && presets.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "dl-time-presets"
        }, presets.map(k => /*#__PURE__*/React.createElement("button", {
          type: "button",
          key: k,
          className: "dl-time-preset",
          onClick: () => applyPreset(k)
        }, PRESET_LABEL[k] || k))))), hint && !parseErr && /*#__PURE__*/React.createElement("div", {
          className: "dl-field-hint"
        }, hint), parseErr && /*#__PURE__*/React.createElement("div", {
          className: "dl-field-hint err"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "alert-circle",
          size: 12
        }), "Unrecognised time \u2014 try \u201C", ph, "\u201D."));
      }

      Object.assign(window, {
        TimePicker
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/TimePicker.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/WorkloadDetail.jsx
  try {
    (() => {
      /* Workload detail — the signature screen (workloads.md § Workload Detail).
   Top area always carries status, image, update state, and the canonical
   action bar. Common safe actions are never hidden; destructive actions live
   behind the ⋯ overflow and open the dangerous-action preflight. */
      const {
        useState: _useStateDet
      } = React;

      function typeLabel(t) {
        return t === "Swarm" ? "Swarm" : t === "Compose" ? "Compose" : "Standalone";
      }

      /* Image and Update panel — explanation of why an image can or cannot update is
   first-class (workloads.md § Image and Update Panel + actions-and-edge-cases
   § Update-Availability Framing). */
      function ImagePanel({
                            w,
                            onRefresh,
                            blocked
                          }) {
        const U = UPDATE_BADGE[w.update];
        return /*#__PURE__*/React.createElement("div", {
          className: "card"
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "layers",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Image & update"), /*#__PURE__*/React.createElement("span", {
          className: "right"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: w.update,
          from: w.major && w.major[0],
          to: w.major && w.major[1]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "digest"
        }, /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Declared ref"), /*#__PURE__*/React.createElement("span", {
          className: "hash declared"
        }, w.declared === "—" ? "— (unmanaged)" : w.image)), /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Running"), /*#__PURE__*/React.createElement("span", {
          className: "hash same"
        }, w.running)), w.remote && w.update === "available" && /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Remote"), /*#__PURE__*/React.createElement("span", {
          className: "arrow"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-right",
          size: 14
        })), /*#__PURE__*/React.createElement("span", {
          className: "hash diff"
        }, w.remote))), /*#__PURE__*/React.createElement("div", {
          className: "updnote"
        }, /*#__PURE__*/React.createElement("div", {
          className: "us"
        }, "Status: ", U ? U.label : "—"), /*#__PURE__*/React.createElement("div", {
          className: "um"
        }, U ? U.tip : ""), w.update === "pinned" && w.releases && /*#__PURE__*/React.createElement("div", {
          className: "rel-list"
        }, /*#__PURE__*/React.createElement("div", {
          className: "faint",
          style: {
            fontSize: "var(--text-micro)",
            marginBottom: "var(--space-1)"
          }
        }, "Newer releases visible:"), w.releases.map(r => /*#__PURE__*/React.createElement("span", {
          key: r,
          className: "rel-chip"
        }, r)))), w.update === "available" && /*#__PURE__*/React.createElement("button", {
          className: "btn primary",
          style: {
            marginTop: "var(--space-3-5)"
          },
          disabled: blocked,
          onClick: () => onRefresh(w)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 15
        }), "Refresh digest")));
      }

      function ForensicsPanel({
                                f
                              }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, f.rollback && /*#__PURE__*/React.createElement("div", {
          className: "badge-row",
          style: {
            marginBottom: "var(--space-3-5)"
          }
        }, /*#__PURE__*/React.createElement(DriftBadge, {
          kind: "rollback-detected"
        })), /*#__PURE__*/React.createElement("div", {
          className: "forensic"
        }, /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Requested ref"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, f.declaredRef), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Resolved digest"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, f.resolvedDigest), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Previous spec"), /*#__PURE__*/React.createElement("span", {
          className: "v mono muted"
        }, f.previousImage), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Update state"), /*#__PURE__*/React.createElement("span", {
          className: "v",
          style: {
            display: "flex",
            alignItems: "center",
            gap: "var(--space-2)"
          }
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: f.rollback ? "failed" : "running"
        }), /*#__PURE__*/React.createElement("span", null, f.updateState)), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Detail"), /*#__PURE__*/React.createElement("span", {
          className: "v muted"
        }, f.updateMsg), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Window"), /*#__PURE__*/React.createElement("span", {
          className: "v mono muted"
        }, f.lastStart, " \u2192 ", f.lastEnd)), f.failures && f.failures.length > 0 && /*#__PURE__*/React.createElement("div", {
          style: {
            marginTop: "var(--space-4)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Task failure timeline"), f.failures.map((x, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          style: {
            display: "flex",
            alignItems: "center",
            gap: "var(--space-2-5)",
            padding: "var(--space-2) 0",
            borderTop: i ? "1px solid var(--border-subtle)" : "none"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-x",
          size: 15,
          style: {
            color: "var(--danger)"
          }
        }), /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, x.task), /*#__PURE__*/React.createElement("span", {
          className: "nodechip"
        }, x.node), /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, x.reason)))), /*#__PURE__*/React.createElement("div", {
          className: "scope",
          style: {
            marginTop: "var(--space-4)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield-check",
          size: 14,
          style: {
            color: "var(--ok)",
            flex: "none",
            marginTop: 1
          }
        }), "Observability, not deployment authoring. DriftLock surfaces the update/rollback record \u2014 it exposes no arbitrary service-update controls and does not change your IaC."));
      }

      function WorkloadDetail({
                                workload: w,
                                data,
                                onBack,
                                onRefresh,
                                onRestart,
                                onOpenLogs,
                                onOpenTerminal,
                                onInspect,
                                onMore,
                                onForceRefresh,
                                onStop,
                                onCopy
                              }) {
        const [tab, setTab] = _useStateDet(w.forensics ? "forensics" : "instances");
        const blocked = !!w.stale;
        const tasks = data.tasks[w.id] || Array.from({
          length: w.replicas[1]
        }, (_, i) => ({
          slot: w.id + "." + (i + 1),
          node: w.nodes[i % w.nodes.length],
          state: i < w.replicas[0] ? "running" : "failed",
          since: "—",
          digest: w.running || "—"
        }));
        const tl = data.timeline[w.id];

        // Refresh digest is a canonical action on every workload type, incl. Compose
        // (review 5.1). It's enabled only for a same-reference digest refresh; for any
        // other policy outcome it stays visible but greyed, with the reason.
        const refreshTip = w.update === "available" ? "Agent offline — runtime actions disabled" : w.update === "current" ? "Already current — running the declared digest." : w.update === "pinned" ? "Refresh disabled by policy — semver-pinned tag." : w.update === "monitor" ? "Monitor-only — DriftLock will not act on this workload." : w.update === "major" ? "A major upgrade needs an IaC change — digest refresh won’t adopt it." : w.update === "registry-auth" ? "Can’t check — registry authentication failed." : "Digest refresh is unavailable.";
        const Act = ({
                       icon,
                       label,
                       on,
                       primary,
                       disabled,
                       reason
                     }) => {
          const off = blocked || disabled;
          const tip = blocked ? reason || "Agent offline — action unavailable" : reason;
          return off ? /*#__PURE__*/React.createElement("span", {
            className: "has-tip"
          }, /*#__PURE__*/React.createElement("button", {
            className: "btn " + (primary ? "primary" : "secondary"),
            disabled: true
          }, /*#__PURE__*/React.createElement(Icon, {
            name: icon,
            size: 15
          }), label), tip && /*#__PURE__*/React.createElement("span", {
            className: "tip"
          }, tip)) : /*#__PURE__*/React.createElement("button", {
            className: "btn " + (primary ? "primary" : "secondary"),
            onClick: () => on(w)
          }, /*#__PURE__*/React.createElement(Icon, {
            name: icon,
            size: 15
          }), label);
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: onBack,
          style: {
            marginBottom: "var(--space-2)",
            paddingLeft: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        }), "Workloads"), /*#__PURE__*/React.createElement("h1", {
          style: {
            display: "flex",
            alignItems: "center",
            gap: "var(--space-3)"
          }
        }, w.id, /*#__PURE__*/React.createElement("span", {
          className: "typechip lg"
        }, typeLabel(w.type))), /*#__PURE__*/React.createElement("div", {
          className: "wl-substatus"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: w.status,
          pulse: true
        }), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, w.replicas[0], "/", w.replicas[1]), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, w.image), /*#__PURE__*/React.createElement(UpdateBadge, {
          update: w.update,
          from: w.major && w.major[0],
          to: w.major && w.major[1],
          stale: w.stale
        }), w.stale && /*#__PURE__*/React.createElement(Stale, {
          since: w.lastSeen
        })), w.flags && w.flags.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "badge-row",
          style: {
            marginTop: "var(--space-2-5)"
          }
        }, w.flags.map(b => /*#__PURE__*/React.createElement(DriftBadge, {
          key: b,
          kind: b
        })))), /*#__PURE__*/React.createElement("div", {
          className: "actions",
          role: "toolbar",
          "aria-label": "Actions for " + w.id
        }, /*#__PURE__*/React.createElement(Act, {
          icon: "scroll-text",
          label: "Logs",
          on: onOpenLogs,
          reason: "Agent offline \u2014 log stream unavailable"
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "terminal-square",
          label: "Terminal",
          on: onOpenTerminal,
          reason: "Agent offline \u2014 terminal unavailable"
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "rotate-cw",
          label: "Restart",
          on: onRestart,
          reason: "Agent offline \u2014 runtime actions disabled"
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "refresh-cw",
          label: "Refresh digest",
          on: onRefresh,
          primary: true,
          disabled: w.update !== "available",
          reason: refreshTip
        }), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => onInspect(w)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        }), "Inspect"), /*#__PURE__*/React.createElement(OverflowMenu, {
          label: "More actions for " + w.id,
          btnClass: "btn secondary icon",
          items: [{
            icon: "copy",
            label: "Copy workload ID",
            onClick: () => onCopy && onCopy(w.id, "workload ID")
          }, w.update !== "available" && w.update !== "current" && {
            icon: "refresh-cw",
            label: "Force refresh against policy",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onForceRefresh && onForceRefresh(w)
          }, w.type === "Standalone" && {
            icon: "square",
            label: "Stop",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onStop && onStop(w)
          }, {
            divider: true
          }, {
            icon: "trash-2",
            label: "Remove",
            danger: true,
            disabled: blocked,
            hint: blocked ? "Agent offline — disabled" : undefined,
            onClick: () => onMore(w)
          }]
        }))), w.stale && /*#__PURE__*/React.createElement("div", {
          className: "banner warn",
          role: "status",
          style: {
            marginBottom: "var(--space-4-5)"
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "x"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "wifi-off",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "body"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, w.id), " runs on a node whose agent is unreachable (last contact ", /*#__PURE__*/React.createElement("b", null, w.lastSeen), "). The state below is last-known and may be stale \u2014 runtime actions, logs, and terminal are unavailable.")), /*#__PURE__*/React.createElement("div", {
          className: "detail-grid"
        }, /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "tabs",
          style: {
            padding: "0 var(--space-3)"
          }
        }, w.forensics && /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "forensics" ? " active" : ""),
          onClick: () => setTab("forensics")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "undo-2",
          size: 15
        }), "Update & rollback"), /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "instances" ? " active" : ""),
          onClick: () => setTab("instances")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "layers",
          size: 15
        }), "Instances ", /*#__PURE__*/React.createElement("span", {
          className: "faint mono"
        }, tasks.length)), /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === "history" ? " active" : ""),
          onClick: () => setTab("history")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 15
        }), "Timeline")), tab === "forensics" && w.forensics && /*#__PURE__*/React.createElement(ForensicsPanel, {
          f: w.forensics
        }), tab === "instances" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Instance"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "State"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Uptime"), /*#__PURE__*/React.createElement("th", null, "Digest"))), /*#__PURE__*/React.createElement("tbody", null, tasks.map(t => /*#__PURE__*/React.createElement("tr", {
          key: t.slot,
          style: {
            cursor: "default"
          }
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead mono",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, t.slot), /*#__PURE__*/React.createElement("td", {
          "data-label": "Node"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nodechip"
        }, t.node)), /*#__PURE__*/React.createElement("td", {
          "data-label": "State"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: t.state
        }), t.err && /*#__PURE__*/React.createElement("span", {
          className: "danger mono",
          style: {
            fontSize: "var(--text-micro)",
            marginLeft: "var(--space-2)",
            color: "var(--danger-fg)"
          }
        }, t.err)), /*#__PURE__*/React.createElement("td", {
          "data-label": "Uptime",
          className: "num"
        }, t.since), /*#__PURE__*/React.createElement("td", {
          "data-label": "Digest",
          className: "mono",
          style: {
            fontSize: "var(--text-caption)",
            color: "var(--fg-muted)"
          }
        }, fmtDigest(t.digest)))))), tab === "history" && /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, tl ? /*#__PURE__*/React.createElement("div", {
          className: "timeline"
        }, tl.map((e, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          className: "tl-row " + e.kind
        }, /*#__PURE__*/React.createElement("span", {
          className: "tm"
        }, e.t), /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), /*#__PURE__*/React.createElement("span", {
          className: "tx"
        }, e.text, e.src && /*#__PURE__*/React.createElement("span", {
          className: "src"
        }, e.src))))) : /*#__PURE__*/React.createElement("div", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)",
            padding: "var(--space-2) 0"
          }
        }, "No changes recorded in this window."))), /*#__PURE__*/React.createElement("div", {
          style: {
            display: "flex",
            flexDirection: "column",
            gap: "var(--space-4)"
          }
        }, /*#__PURE__*/React.createElement(ImagePanel, {
          w: w,
          onRefresh: onRefresh,
          blocked: blocked
        }), /*#__PURE__*/React.createElement("div", {
          className: "card"
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "activity",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, "Runtime & placement")), /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "kv"
        }, /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Replicas"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, w.replicas[0], " / ", w.replicas[1]), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Nodes"), /*#__PURE__*/React.createElement("span", {
          className: "v"
        }, w.nodes.join(", ")), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "CPU"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, w.cpu ? (w.cpu * 100).toFixed(1) + "%" : "—"), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Memory"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, w.mem), w.compose && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Compose project"), /*#__PURE__*/React.createElement("span", {
          className: "v mono"
        }, w.compose)), /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, "Last action"), /*#__PURE__*/React.createElement("span", {
          className: "v"
        }, w.lastAction || "—")))))));
      }

      Object.assign(window, {
        WorkloadDetail
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/WorkloadDetail.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Workloads.jsx
  try {
    (() => {
      function _extends() {
        return _extends = Object.assign ? Object.assign.bind() : function(n) {
          for (var e = 1; e < arguments.length; e++) {
            var t = arguments[e];
            for (var r in t) ({}).hasOwnProperty.call(t, r) && (n[r] = t[r]);
          }
          return n;
        }, _extends.apply(null, arguments);
      }

      /* Workloads — the most-used screen (workloads.md). A workload is a
   user-recognisable runtime unit (Swarm service / Compose service / standalone
   container).

   Card grid (not a row table): a workload carries status + drift badges, an
   image reference, an update-policy outcome, replica/placement info, and a
   quick-action bar — too much for one scannable row, and it would otherwise
   horizontally scroll on tablet/phone. As a card it shows everything without a
   width limit and the grid reflows from many columns to one across viewports
   (viewports.md § Tables → Cards). */
      const {
        useState: _useStateWl
      } = React;

      /* Canonical quick-action set. Logs / Restart / Refresh digest inline; the rest
   (Inspect, Terminal, destructive) fold into the ⋯ overflow. Disabled with a
   reason when the workload's node agent is offline. Touch-friendly (≥44px) on
   the card footer. */
      function CardActions({
                             w,
                             onOpen,
                             onLogs,
                             onTerminal,
                             onInspect,
                             onRestart,
                             onRefresh,
                             onMore,
                             onForceRefresh,
                             onStop,
                             onCopy
                           }) {
        const blocked = !!w.stale;
        const Btn = ({
                       icon,
                       label,
                       on
                     }) => blocked ? /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          disabled: true,
          "aria-label": label
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, "Agent offline \u2014 action unavailable")) : /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: label,
          "aria-label": label,
          onClick: e => {
            e.stopPropagation();
            on();
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 16
        }));
        return /*#__PURE__*/React.createElement("div", {
          className: "wcard-foot",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + w.id
        }, /*#__PURE__*/React.createElement(Btn, {
          icon: "scroll-text",
          label: "Logs",
          on: () => onLogs(w)
        }), /*#__PURE__*/React.createElement(Btn, {
          icon: "rotate-cw",
          label: "Restart",
          on: () => onRestart(w)
        }), /*#__PURE__*/React.createElement(OverflowMenu, {
          label: "More actions for " + w.id,
          btnClass: "cardact",
          size: 16,
          items: [{
            icon: "file-json",
            label: "Inspect",
            onClick: () => onInspect(w)
          }, {
            icon: "terminal-square",
            label: "Terminal",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onTerminal && onTerminal(w)
          }, {
            icon: "copy",
            label: "Copy workload ID",
            onClick: () => onCopy && onCopy(w.id, "workload ID")
          }, w.update !== "available" && w.update !== "current" && {
            icon: "refresh-cw",
            label: "Force refresh against policy",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onForceRefresh && onForceRefresh(w)
          }, w.type === "Standalone" && {
            icon: "square",
            label: "Stop",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onStop && onStop(w)
          }, {
            divider: true
          }, {
            icon: "trash-2",
            label: "Remove",
            danger: true,
            disabled: blocked,
            hint: blocked ? "Agent offline — disabled" : undefined,
            onClick: () => onMore(w)
          }]
        })), w.update === "available" && (blocked ? /*#__PURE__*/React.createElement("span", {
          className: "has-tip"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          disabled: true
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 14
        }), "Refresh digest"), /*#__PURE__*/React.createElement("span", {
          className: "tip"
        }, "Agent offline \u2014 action unavailable")) : /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          onClick: e => {
            e.stopPropagation();
            onRefresh(w);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 14
        }), "Refresh digest")));
      }

      function WorkloadCard({
                              w,
                              onOpenWorkload,
                              ...handlers
                            }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "wcard",
          tabIndex: 0,
          role: "button",
          "aria-label": "Open " + w.id,
          onClick: () => onOpenWorkload(w.id),
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenWorkload(w.id);
            }
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "wcard-h"
        }, /*#__PURE__*/React.createElement("span", {
          className: "si"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: w.type === "Standalone" ? "container" : "box",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "wcard-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm"
        }, w.id), /*#__PURE__*/React.createElement("div", {
          className: "faint mono sub"
        }, w.replicas[0], "/", w.replicas[1], " \xB7 ", w.cpu ? (w.cpu * 100).toFixed(1) + "% cpu" : "—")), /*#__PURE__*/React.createElement("span", {
          className: "typechip"
        }, typeLabel(w.type))), /*#__PURE__*/React.createElement("div", {
          className: "wcard-status"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: w.status,
          pulse: true
        }), w.stale && !(w.flags || []).includes("agent-offline") && /*#__PURE__*/React.createElement(DriftBadge, {
          kind: "agent-offline"
        }), (w.flags || []).map(b => /*#__PURE__*/React.createElement(DriftBadge, {
          key: b,
          kind: b
        }))), /*#__PURE__*/React.createElement("div", {
          className: "wcard-fields"
        }, /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Image"), /*#__PURE__*/React.createElement("span", {
          className: "fv mono img"
        }, w.image), /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Update"), /*#__PURE__*/React.createElement("span", {
          className: "fv"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: w.update,
          from: w.major && w.major[0],
          to: w.major && w.major[1],
          stale: w.stale
        })), /*#__PURE__*/React.createElement("span", {
          className: "fk"
        }, "Node(s)"), /*#__PURE__*/React.createElement("span", {
          className: "fv"
        }, /*#__PURE__*/React.createElement("span", {
          className: "nodechips"
        }, w.nodes.map(n => /*#__PURE__*/React.createElement("span", {
          key: n,
          className: "nodechip"
        }, n))))), /*#__PURE__*/React.createElement(CardActions, _extends({
          w: w,
          onOpen: onOpenWorkload
        }, handlers)));
      }

      function Workloads({
                           data,
                           onOpenWorkload,
                           onLogs,
                           onTerminal,
                           onInspect,
                           onRestart,
                           onRefresh,
                           onMore,
                           onForceRefresh,
                           onStop,
                           onCopy
                         }) {
        const [filter, setFilter] = _useStateWl("all");
        const [q, setQ] = _useStateWl("");
        const counts = {
          all: data.workloads.length,
          attention: data.workloads.filter(w => w.status === "failed" || (w.flags || []).includes("rollback-detected")).length,
          updates: data.workloads.filter(w => w.update === "available" || w.update === "major").length
        };
        const ql = q.trim().toLowerCase();
        const shown = data.workloads.filter(w => {
          const byChip = filter === "all" ? true : filter === "attention" ? w.status === "failed" || (w.flags || []).includes("rollback-detected") : w.update === "available" || w.update === "major";
          const byQuery = !ql || (w.id + " " + w.image + " " + w.type + " " + w.nodes.join(" ")).toLowerCase().includes(ql);
          return byChip && byQuery;
        });
        const clearAll = () => {
          setFilter("all");
          setQ("");
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Workloads"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Applications running across the cluster \xB7 grouped from Swarm services, Compose services, and standalone containers"))), /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": "Filter workloads"
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by name, image, node\u2026"
        }), [["all", "All"], ["attention", "Needs attention"], ["updates", "Updates available"]].map(([k, lbl]) => /*#__PURE__*/React.createElement("button", {
          key: k,
          className: "chip" + (filter === k ? " on" : ""),
          "aria-pressed": filter === k,
          onClick: () => setFilter(k)
        }, lbl, /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, counts[k]))), /*#__PURE__*/React.createElement("span", {
          className: "fb-count"
        }, shown.length, " of ", data.workloads.length)), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No workloads match this filter.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement("div", {
          className: "cardgrid",
          role: "list",
          "aria-label": "Workloads"
        }, shown.map(w => /*#__PURE__*/React.createElement(WorkloadCard, {
          key: w.id,
          w: w,
          onOpenWorkload: onOpenWorkload,
          onLogs: onLogs,
          onTerminal: onTerminal,
          onInspect: onInspect,
          onRestart: onRestart,
          onRefresh: onRefresh,
          onMore: onMore,
          onForceRefresh: onForceRefresh,
          onStop: onStop,
          onCopy: onCopy
        }))));
      }

      Object.assign(window, {
        Workloads
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Workloads.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/common.jsx
  try {
    (() => {
      /* Shared primitives for the DriftLock console kit */

      const PILL_MAP = {
        synced: {
          v: "ok",
          label: "Synced"
        },
        running: {
          v: "ok",
          label: "Running"
        },
        ready: {
          v: "ok",
          label: "Ready"
        },
        ok: {
          v: "ok",
          label: "OK"
        },
        drift: {
          v: "warn",
          label: "Drift"
        },
        degraded: {
          v: "warn",
          label: "Degraded"
        },
        warn: {
          v: "warn",
          label: "Attention"
        },
        failed: {
          v: "danger",
          label: "Failed"
        },
        unreachable: {
          v: "danger",
          label: "Unreachable"
        },
        updating: {
          v: "info",
          label: "Updating"
        },
        pending: {
          v: "info",
          label: "Pending"
        },
        release: {
          v: "release",
          label: "New release"
        },
        stopped: {
          v: "neutral",
          label: "Stopped"
        }
      };

      function Pill({
                      variant = "neutral",
                      children,
                      pulse
                    }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "pill " + variant
        }, /*#__PURE__*/React.createElement("span", {
          className: "d" + (pulse ? " pulse" : "")
        }), children);
      }

      function StatusPill({
                            status,
                            pulse
                          }) {
        const m = PILL_MAP[status] || {
          v: "neutral",
          label: status
        };
        return /*#__PURE__*/React.createElement(Pill, {
          variant: m.v,
          pulse: pulse
        }, m.label);
      }

      /* Status badge — runtime state, ALWAYS icon + text (never colour alone).
   Glyph vocabulary per accessibility.md (● Running / ✕ Failed / ⏸ Paused / … Pending). */
      const STATUS_BADGE = {
        running: {
          cls: "ok",
          icon: "circle-check",
          label: "Running"
        },
        synced: {
          cls: "ok",
          icon: "circle-check",
          label: "Running"
        },
        failed: {
          cls: "danger",
          icon: "circle-x",
          label: "Failed"
        },
        paused: {
          cls: "neutral",
          icon: "pause",
          label: "Paused"
        },
        pending: {
          cls: "info",
          icon: "loader",
          label: "Pending"
        },
        restarting: {
          cls: "warn",
          icon: "rotate-cw",
          label: "Restarting"
        }
      };

      function StatusBadge({
                             status,
                             pulse
                           }) {
        const m = STATUS_BADGE[status] || {
          cls: "neutral",
          icon: "circle",
          label: status
        };
        return /*#__PURE__*/React.createElement("span", {
          className: "sbadge " + m.cls,
          role: "status"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: m.icon,
          size: 13,
          className: pulse && m.cls === "ok" ? "livedot" : ""
        }), m.label);
      }

      /* Update badge — image/update policy outcome. Never bare "Update available";
   the tooltip always discloses the policy outcome (actions-and-edge-cases.md). */
      const UPDATE_BADGE = {
        current: {
          cls: "u-current",
          icon: "check",
          label: "Current",
          tip: "Running digest matches the declared reference."
        },
        available: {
          cls: "u-avail",
          icon: "arrow-down-circle",
          label: "Update available",
          tip: "Digest refresh available · same reference, new digest. DriftLock can apply this."
        },
        major: {
          cls: "u-major",
          icon: "arrow-up-circle",
          label: "Major available",
          tip: "Informational only: automatic major upgrades are disabled. Update your IaC to adopt."
        },
        pinned: {
          cls: "u-pinned",
          icon: "pin",
          label: "Pinned",
          tip: "Semver-pinned tag; automatic refresh disabled by policy."
        },
        monitor: {
          cls: "u-monitor",
          icon: "eye",
          label: "Monitor only",
          tip: "DriftLock observes this workload but will not act on it."
        },
        "registry-auth": {
          cls: "u-auth",
          icon: "lock",
          label: "Registry auth failed",
          tip: "Could not authenticate to the registry to check for updates."
        }
      };

      function UpdateBadge({
                             update,
                             from,
                             to,
                             stale
                           }) {
        const m = UPDATE_BADGE[update];
        if (!m) return null;
        const label = update === "major" && from && to ? `${m.label} — ${from} → ${to}` : m.label;
        // When the owning agent is offline the update signal is registry-derived and
        // can't be reconciled against live runtime — grey it out and say so (3.1).
        const tip = stale ? m.tip + " Agent offline — this is registry data and may be stale." : m.tip;
        return /*#__PURE__*/React.createElement("span", {
          className: "ubadge " + m.cls + (stale ? " is-stale" : ""),
          title: tip
        }, /*#__PURE__*/React.createElement(Icon, {
          name: m.icon,
          size: 12
        }), label);
      }

      /* Canonical workload-type label — ONE form per type across the list, the detail
   header, and the Containers owner column (workloads.md § Workload types). */
      function typeLabel(t) {
        return t === "Swarm" ? "Swarm" : t === "Compose" ? "Compose" : t === "Standalone" ? "Standalone" : t;
      }

      /* Canonical digest display — one truncation rule everywhere (cross-cutting 12.1):
   always sha256:<first 9>…<last 4>. Inputs may arrive pre-truncated or full. */
      function fmtDigest(d) {
        if (!d || d === "—") return "—";
        let s = String(d);
        if (!s.startsWith("sha256:")) s = "sha256:" + s;
        const hex = s.slice(7);
        if (hex.includes("…")) return s; // already in canonical short form
        if (hex.length <= 13) return s; // short enough, leave as-is
        return "sha256:" + hex.slice(0, 9) + "…" + hex.slice(-4);
      }

      /* OS-aware command-palette modifier (Ctrl+K, or ⌘K on macOS — keyboard-shortcuts.md).
   MOD_LABEL is the single-token hint shown in the top bar (never doubled). */
      const IS_MAC = typeof navigator !== "undefined" && /Mac|iP(hone|ad)/.test(navigator.platform || navigator.userAgent || "");
      const MOD_KEY = IS_MAC ? "⌘" : "Ctrl";
      const MOD_LABEL = IS_MAC ? "⌘K" : "Ctrl+K";

      /* Node agent connectivity — online / degraded / offline.
   Offline stays in the amber family (a lost heartbeat is "attention", not a
   workload failure) and is told apart from degraded by a HOLLOW dot + label. */
      const AGENT_MAP = {
        online: {
          v: "ok",
          label: "Online"
        },
        degraded: {
          v: "warn",
          label: "Degraded"
        },
        offline: {
          v: "offline",
          label: "Offline"
        }
      };

      function AgentPill({
                           status,
                           pulse
                         }) {
        const m = AGENT_MAP[status] || AGENT_MAP.offline;
        return /*#__PURE__*/React.createElement("span", {
          className: "pill " + m.v
        }, /*#__PURE__*/React.createElement("span", {
          className: "d" + (pulse && status === "online" ? " pulse" : "")
        }), m.label);
      }

      /* Runtime-drift badges — the named operational vocabulary. Rectangular,
   monospace, lower-key than a status pill: these describe a condition, they
   are not the headline status. */
      const BADGE_MAP = {
        "image-digest-drift": {
          cls: "drift",
          icon: "git-compare",
          label: "Digest drift",
          tip: "Running digest differs from the declared reference."
        },
        "rollback-detected": {
          cls: "rollback",
          icon: "undo-2",
          label: "Rollback detected",
          tip: "An update was rolled back to the previous spec."
        },
        "unmanaged-resource": {
          cls: "unmanaged",
          icon: "circle-help",
          label: "Unmanaged",
          tip: "Not declared in IaC — DriftLock observes but does not manage it."
        },
        "orphaned-compose-container": {
          cls: "orphaned",
          icon: "unplug",
          label: "Orphaned container",
          tip: "A Compose container whose project is no longer declared."
        },
        "agent-offline": {
          cls: "agent",
          icon: "wifi-off",
          label: "Agent offline",
          tip: "The node's agent is unreachable; state may be stale."
        }
        // "manual-runtime-action" removed — a past operator action is an Activity-log
        // event, not a current runtime-drift condition (review 3.2 / 10.2).
      };

      /* Runtime-drift badge — one badge vocabulary with the status family: same chip
   shape, same casing, readable labels (review 2.3, accessibility.md). */
      function DriftBadge({
                            kind
                          }) {
        const m = BADGE_MAP[kind];
        if (!m) return null;
        return /*#__PURE__*/React.createElement("span", {
          className: "badge " + m.cls,
          title: m.tip
        }, /*#__PURE__*/React.createElement(Icon, {
          name: m.icon,
          size: 12
        }), m.label);
      }

      /* Overflow (⋯) menu — the canonical home for rare/destructive actions
   (workloads.md § Quick Actions). A real dropdown so ⋯ is never one hidden
   action; destructive items open the preflight, never run inline. */
      function OverflowMenu({
                              items,
                              label,
                              size = 15,
                              btnClass = "iconact"
                            }) {
        const [open, setOpen] = React.useState(false);
        const [pos, setPos] = React.useState(null);
        const menuRef = React.useRef(null);
        const btnRef = React.useRef(null);
        const place = () => {
          const b = btnRef.current;
          if (!b) return;
          const r = b.getBoundingClientRect();
          setPos({
            top: Math.round(r.bottom + 6),
            right: Math.round(window.innerWidth - r.right)
          });
        };
        React.useEffect(() => {
          if (!open) return;
          place();
          const onDoc = e => {
            if (!(menuRef.current && menuRef.current.contains(e.target)) && !(btnRef.current && btnRef.current.contains(e.target))) setOpen(false);
          };
          const onEsc = e => {
            if (e.key === "Escape") setOpen(false);
          };
          const close = () => setOpen(false);
          document.addEventListener("mousedown", onDoc);
          document.addEventListener("keydown", onEsc, true);
          window.addEventListener("scroll", close, true);
          window.addEventListener("resize", close);
          return () => {
            document.removeEventListener("mousedown", onDoc);
            document.removeEventListener("keydown", onEsc, true);
            window.removeEventListener("scroll", close, true);
            window.removeEventListener("resize", close);
          };
        }, [open]);
        const visible = (items || []).filter(Boolean);
        return /*#__PURE__*/React.createElement("span", {
          className: "ovf",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("button", {
          ref: btnRef,
          className: btnClass,
          "aria-label": label || "More actions",
          "aria-haspopup": "menu",
          "aria-expanded": open,
          title: "More actions",
          onClick: e => {
            e.stopPropagation();
            setOpen(o => !o);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "more-horizontal",
          size: size
        })), open && pos && /*#__PURE__*/React.createElement("div", {
          ref: menuRef,
          className: "ovf-menu",
          role: "menu",
          style: {
            position: "fixed",
            top: pos.top,
            right: pos.right
          }
        }, visible.map((it, i) => it.divider ? /*#__PURE__*/React.createElement("div", {
          key: "d" + i,
          className: "ovf-sep",
          role: "separator"
        }) : /*#__PURE__*/React.createElement("button", {
          key: i,
          role: typeof it.checked === "boolean" ? "menuitemcheckbox" : "menuitem",
          "aria-checked": typeof it.checked === "boolean" ? it.checked : undefined,
          disabled: it.disabled,
          className: "ovf-item" + (it.danger ? " danger" : ""),
          title: it.disabled ? it.hint : undefined,
          onClick: e => {
            e.stopPropagation();
            if (it.disabled) return;
            if (!it.keepOpen) setOpen(false);
            it.onClick && it.onClick();
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: it.icon,
          size: 15
        }), it.label, it.disabled && it.hint && /*#__PURE__*/React.createElement("span", {
          className: "ovf-hint"
        }, it.hint), typeof it.checked === "boolean" && /*#__PURE__*/React.createElement("span", {
          className: "ovf-check"
        }, it.checked && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 15
        }))))));
      }

      /* Stale-data marker — controller has not heard from the agent in-window. */
      function Stale({
                       since
                     }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "stale",
          title: "Last contact " + (since || "unknown") + " — data may be stale"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "clock-alert",
          size: 12
        }), "stale");
      }

      /* tiny helper for copy affordance look */
      function Copyable({
                          text
                        }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, text, /*#__PURE__*/React.createElement("span", {
          className: "copybtn",
          title: "Copy"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "copy",
          size: 13
        })));
      }

      /* Initial-load skeleton — matches the final table layout (shimmer rows). */
      function Skeleton({
                          rows = 6
                        }) {
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 160,
            height: 26
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 280,
            height: 13,
            marginTop: "var(--space-2-5)"
          }
        }))), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "skel-row"
        }, /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 28,
            height: 28,
            borderRadius: 6
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 120,
            height: 13
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 220,
            height: 13
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 70,
            height: 18,
            marginLeft: "auto",
            borderRadius: 999
          }
        })), Array.from({
          length: rows
        }).map((_, i) => /*#__PURE__*/React.createElement("div", {
          className: "skel-row",
          key: i
        }, /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 28,
            height: 28,
            borderRadius: 6
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 90 + i % 3 * 30,
            height: 13
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 200,
            height: 13
          }
        }), /*#__PURE__*/React.createElement("div", {
          className: "skel",
          style: {
            width: 64,
            height: 18,
            marginLeft: "auto",
            borderRadius: 999
          }
        })))));
      }

      /* Empty state — invites the next action, never implies DriftLock authors IaC. */
      function Empty({
                       icon = "inbox",
                       title,
                       body,
                       cta,
                       onCta
                     }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "card"
        }, /*#__PURE__*/React.createElement("div", {
          className: "empty"
        }, /*#__PURE__*/React.createElement("div", {
          className: "eg"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 20
        })), /*#__PURE__*/React.createElement("div", {
          className: "et"
        }, title), body && /*#__PURE__*/React.createElement("div", {
          className: "em"
        }, body), cta && /*#__PURE__*/React.createElement("button", {
          className: "btn secondary sm",
          style: {
            marginTop: "var(--space-1)"
          },
          onClick: onCta
        }, cta)));
      }

      /* Shared filter-bar search input — one look for filtering every list view
   (Workloads / Containers / Resources / Nodes). Mirrors the Activity search. */
      function SearchInput({
                             value,
                             onChange,
                             placeholder,
                             width = 240
                           }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "logs-search filter-search",
          style: {
            flex: "1 1 " + width + "px",
            maxWidth: width
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 14
        }), /*#__PURE__*/React.createElement("input", {
          placeholder: placeholder,
          value: value,
          onChange: e => onChange(e.target.value),
          "aria-label": placeholder
        }), value && /*#__PURE__*/React.createElement("button", {
          className: "search-clear",
          "aria-label": "Clear search",
          onClick: () => onChange("")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 13
        })));
      }

      Object.assign(window, {
        Pill,
        StatusPill,
        StatusBadge,
        UpdateBadge,
        AgentPill,
        DriftBadge,
        Stale,
        Skeleton,
        Empty,
        SearchInput,
        Copyable,
        OverflowMenu,
        typeLabel,
        fmtDigest,
        PILL_MAP,
        AGENT_MAP,
        BADGE_MAP,
        STATUS_BADGE,
        UPDATE_BADGE,
        MOD_KEY,
        MOD_LABEL,
        IS_MAC
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/common.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/data.js
  try {
    (() => {
      /* DriftLock console — mock data (attached to window.DL)
   Aligned to the canonical UI specs (navigation / workloads / dashboard /
   activity / nodes / resources). "Workload" is the user-facing unit; it groups
   the underlying Swarm service / task / container observability objects. */
      window.DL = function() {
        const nodes = [{
          id: "castor",
          role: "manager",
          swarm: "ready",
          agent: "online",
          lastSeen: "now",
          cpu: 0.34,
          mem: 0.52,
          services: 4,
          containers: 9,
          leader: true,
          addr: "10.0.1.11",
          engine: "27.3",
          disk: {
            total: "120 GB",
            used: "64 GB",
            reclaimable: "8.2 GB"
          },
          prune: {
            containers: [6, "0.4 GB"],
            images: [21, "6.1 GB"],
            buildcache: [0, "1.4 GB"],
            networks: [3, "—"],
            volumes: [2, "0.3 GB"],
            total: "8.2 GB"
          }
        }, {
          id: "pollux",
          role: "worker",
          swarm: "ready",
          agent: "online",
          lastSeen: "now",
          cpu: 0.61,
          mem: 0.74,
          services: 3,
          containers: 7,
          leader: false,
          addr: "10.0.1.12",
          engine: "27.3",
          disk: {
            total: "120 GB",
            used: "88 GB",
            reclaimable: "2.1 GB"
          },
          prune: {
            containers: [3, "0.2 GB"],
            images: [8, "1.5 GB"],
            buildcache: [0, "0.3 GB"],
            networks: [1, "—"],
            volumes: [1, "0.1 GB"],
            total: "2.1 GB"
          }
        }, {
          id: "helios",
          role: "worker",
          swarm: "ready",
          agent: "offline",
          lastSeen: "6m ago",
          cpu: 0.18,
          mem: 0.40,
          services: 2,
          containers: 5,
          leader: false,
          addr: "10.0.1.13",
          engine: "27.3",
          note: "Agent unreachable — inventory below is last-known and may be stale",
          disk: {
            total: "120 GB",
            used: "—",
            reclaimable: "—"
          },
          prune: null
        }];

        /* Workloads. Fields:
       type   : Swarm | Compose | Standalone
       status : running | failed | paused | pending        (runtime state)
       update : current | available | major | pinned | monitor | registry-auth (image/update policy outcome)
       flags  : runtime-drift badge keys (rollback-detected, agent-offline, unmanaged…)
       major  : [from, to] when update === "major"            */
        const workloads = [{
          id: "traefik",
          type: "Swarm",
          status: "running",
          update: "available",
          image: "dhi.io/traefik:3",
          replicas: [2, 2],
          nodes: ["castor", "pollux"],
          declared: "sha256:8be4471aa…d9c2",
          running: "sha256:e21097bb4…44a8",
          remote: "sha256:7af3320dd…11ac",
          cpu: 0.143,
          mem: "98 MiB",
          lastAction: "restarted 14m ago",
          flags: ["rollback-detected"],
          logDriver: "json-file",
          logsAvailable: true,
          forensics: {
            declaredRef: "dhi.io/traefik:3",
            resolvedDigest: "sha256:e21097bb4…44a8",
            previousImage: "sha256:8be4471aa…d9c2",
            updateState: "rollback completed",
            updateMsg: "Update paused after task failures, then rolled back to the previous spec",
            lastStart: "2026-05-31 13:46:02 UTC",
            lastEnd: "2026-05-31 13:47:51 UTC",
            rollback: true,
            failures: [{
              task: "traefik.2",
              node: "pollux",
              reason: "task rejected · health check failed"
            }]
          }
        }, {
          id: "prometheus",
          type: "Compose",
          status: "running",
          update: "current",
          image: "prom/prometheus:v3",
          replicas: [1, 1],
          nodes: ["pollux"],
          declared: "sha256:5f0d7c93b…aa10",
          running: "sha256:5f0d7c93b…aa10",
          cpu: 0.052,
          mem: "612 MiB",
          lastAction: "—",
          flags: [],
          logDriver: "json-file",
          logsAvailable: true,
          compose: "monitoring"
        }, {
          id: "qbittorrent",
          type: "Swarm",
          status: "running",
          update: "pinned",
          image: "qbittorrent:5.1.4",
          replicas: [1, 1],
          nodes: ["castor"],
          declared: "sha256:9f2a1c7b4e…e4a0",
          running: "sha256:9f2a1c7b4e…e4a0",
          cpu: 0.124,
          mem: "218 MiB",
          lastAction: "—",
          flags: [],
          logDriver: "json-file",
          logsAvailable: true,
          releases: ["5.1.5 available", "5.2.0 available"]
        }, {
          id: "jellyfin",
          type: "Compose",
          status: "running",
          update: "current",
          image: "jellyfin/jellyfin:10.9",
          replicas: [1, 1],
          nodes: ["pollux"],
          declared: "sha256:7d10ba22c…91fe",
          running: "sha256:7d10ba22c…91fe",
          cpu: 0.087,
          mem: "164 MiB",
          lastAction: "shell opened 31m ago",
          flags: [],
          logDriver: "json-file",
          logsAvailable: true,
          compose: "media"
        }, {
          id: "postgres",
          type: "Swarm",
          status: "running",
          update: "current",
          image: "postgres:16.2",
          replicas: [1, 1],
          nodes: ["castor"],
          declared: "sha256:5f0d7c93b…aa10",
          running: "sha256:5f0d7c93b…aa10",
          cpu: 0.052,
          mem: "612 MiB",
          lastAction: "—",
          flags: [],
          logDriver: "json-file",
          logsAvailable: true
        }, {
          id: "redis-cache",
          type: "Swarm",
          status: "failed",
          update: "major",
          major: ["7.2", "7.4"],
          image: "redis:7.2",
          replicas: [0, 1],
          nodes: ["helios"],
          declared: "sha256:c4e8810ff…2a31",
          running: "—",
          cpu: 0,
          mem: "—",
          lastAction: "task failed 2m ago",
          flags: ["agent-offline"],
          stale: true,
          lastSeen: "6m ago",
          logDriver: "json-file",
          logsAvailable: true,
          health: "task exited · OOMKilled"
        }, {
          id: "rabbitmq",
          type: "Compose",
          status: "running",
          update: "current",
          image: "rabbitmq:3.13-management",
          replicas: [1, 1],
          nodes: ["helios"],
          declared: "sha256:2cc9f5e70…b8d4",
          running: "sha256:2cc9f5e70…b8d4",
          cpu: 0.061,
          mem: "276 MiB",
          lastAction: "—",
          stale: true,
          lastSeen: "6m ago",
          flags: [],
          logDriver: "syslog",
          logsAvailable: false,
          compose: "messaging"
        }, {
          id: "speedtest",
          type: "Standalone",
          status: "running",
          update: "monitor",
          image: "openspeedtest/latest",
          replicas: [1, 1],
          nodes: ["castor"],
          declared: "—",
          running: "sha256:1c0ab7711…77de",
          cpu: 0.004,
          mem: "32 MiB",
          lastAction: "—",
          flags: ["unmanaged"],
          logDriver: "json-file",
          logsAvailable: true
        }];
        const tasks = {
          traefik: [{
            slot: "traefik.1",
            node: "castor",
            state: "running",
            since: "14m",
            digest: "sha256:e21097bb4…44a8"
          }, {
            slot: "traefik.2",
            node: "pollux",
            state: "running",
            since: "14m",
            digest: "sha256:e21097bb4…44a8"
          }],
          "redis-cache": [{
            slot: "redis-cache.1",
            node: "helios",
            state: "failed",
            since: "2m",
            digest: "—",
            err: "exit 1 · OOMKilled"
          }]
        };

        /* Containers — instance-scoped, the escape hatch behind Workloads. */
        const containers = [{
          id: "traefik.1.x8d4f2",
          workload: "traefik",
          owner: "Swarm service",
          node: "castor",
          state: "running",
          image: "dhi.io/traefik:3",
          since: "14m"
        }, {
          id: "traefik.2.k1m9c7",
          workload: "traefik",
          owner: "Swarm service",
          node: "pollux",
          state: "running",
          image: "dhi.io/traefik:3",
          since: "14m"
        }, {
          id: "prometheus-server.1",
          workload: "prometheus",
          owner: "Compose service",
          node: "pollux",
          state: "running",
          image: "prom/prometheus:v3",
          since: "3h"
        }, {
          id: "jellyfin.1",
          workload: "jellyfin",
          owner: "Compose service",
          node: "pollux",
          state: "running",
          image: "jellyfin/jellyfin:10.9",
          since: "2d"
        }, {
          id: "redis-cache.1.b3f0aa",
          workload: "redis-cache",
          owner: "Swarm service",
          node: "helios",
          state: "failed",
          image: "redis:7.2",
          since: "—",
          err: "OOMKilled"
        }, {
          id: "open-speed-test",
          workload: "speedtest",
          owner: "Standalone container",
          node: "castor",
          state: "running",
          image: "openspeedtest/latest",
          since: "9d"
        }];

        /* Resources — non-primary Docker objects, grouped per resources.md. */
        const resources = {
          networks: [{
            name: "ingress",
            driver: "overlay",
            scope: "swarm",
            attachable: false,
            internal: false,
            usedBy: 4,
            removable: false
          }, {
            name: "media_default",
            driver: "bridge",
            scope: "local",
            attachable: true,
            internal: false,
            usedBy: 2,
            removable: false
          }, {
            name: "tmp_buildx",
            driver: "bridge",
            scope: "local",
            attachable: true,
            internal: false,
            usedBy: 0,
            removable: true
          }],
          volumes: [{
            name: "pg_data",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/pg_data/_data",
            usedBy: 1,
            lastUsed: "now",
            protected: true,
            reclaim: false
          }, {
            name: "jellyfin_config",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/jellyfin_config/_data",
            usedBy: 1,
            lastUsed: "now",
            protected: false,
            reclaim: false
          }, {
            name: "old_cache_2024",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/old_cache_2024/_data",
            usedBy: 0,
            lastUsed: "94d ago",
            protected: false,
            reclaim: true
          }],
          configs: [{
            name: "traefik_static",
            created: "12d ago",
            usedBy: 1,
            labels: ["com.docker.stack.namespace=edge"],
            removable: false
          }, {
            name: "promtail_legacy",
            created: "210d ago",
            usedBy: 0,
            labels: [],
            removable: true
          }],
          secrets: [{
            name: "registry_token",
            created: "30d ago",
            usedBy: 3,
            removable: false
          }, {
            name: "smtp_password",
            created: "30d ago",
            usedBy: 1,
            removable: false
          }],
          images: [{
            ref: "dhi.io/traefik:3",
            digest: "sha256:e21097bb4…44a8",
            size: "184 MB",
            platform: "linux/amd64",
            usedBy: 1,
            update: "available",
            policy: "Auto-refresh"
          }, {
            ref: "redis:7.2",
            digest: "sha256:c4e8810ff…2a31",
            size: "41 MB",
            platform: "linux/amd64",
            usedBy: 1,
            update: "major",
            from: "7.2",
            to: "7.4",
            policy: "Auto-refresh"
          }, {
            ref: "postgres:16.2",
            digest: "sha256:5f0d7c93b…aa10",
            size: "438 MB",
            platform: "linux/amd64",
            usedBy: 1,
            update: "current",
            policy: "Auto-refresh"
          }, {
            ref: "qbittorrent:5.1.4",
            digest: "sha256:9f2a1c7b4…e4a0",
            size: "122 MB",
            platform: "linux/amd64",
            usedBy: 1,
            update: "pinned",
            policy: "Pinned"
          }, {
            ref: "ghcr.io/acme/internal-api:2.4",
            digest: "—",
            size: "—",
            platform: "linux/arm64",
            usedBy: 1,
            update: "registry-auth",
            policy: "Auto-refresh"
          }]
        };

        /* Event timeline — merges Docker events, task state changes, DriftLock
     operations, notifications, and audit entries. `src` is the lane. */
        const timeline = {
          traefik: [{
            t: "13:47:51",
            kind: "ok",
            src: "task",
            text: "Rollback completed · 2 tasks healthy on previous spec"
          }, {
            t: "13:47:20",
            kind: "danger",
            src: "event",
            text: "Rollback started"
          }, {
            t: "13:47:02",
            kind: "danger",
            src: "task",
            text: "Task traefik.2 rejected on pollux · health check failed"
          }, {
            t: "13:46:40",
            kind: "warn",
            src: "event",
            text: "Update paused · max failure ratio exceeded"
          }, {
            t: "13:46:02",
            kind: "info",
            src: "op",
            text: "Manual restart by roberto (rolling · 2 tasks)"
          }, {
            t: "13:45:58",
            kind: "info",
            src: "audit",
            text: "service_restart recorded · actor roberto"
          }],
          "redis-cache": [{
            t: "14:00:11",
            kind: "danger",
            src: "task",
            text: "Task redis-cache.1 exited · OOMKilled"
          }, {
            t: "13:54:02",
            kind: "warn",
            src: "notify",
            text: "Agent on helios offline · state may be stale"
          }]
        };

        /* Maintenance jobs — grouped by category per maintenance.md (digest-refresh /
     scan / prune). Each job carries a schedule state and a last-run record;
     the run's outcome lives on lastRun, never conflated with the schedule state. */
        const maintenance = [{
          id: "image-check",
          category: "digest-refresh",
          name: "Nightly image digest refresh",
          schedule: "Daily · 02:00 UTC",
          scope: "All workloads",
          state: "enabled",
          next: "in 11h",
          configSource: "/config/driftlock.yaml",
          lastRun: {
            at: "2026-05-31 02:00",
            outcome: "ok",
            detail: "42 scanned · 1 digest refreshed · 1 new major · 1 pinned skipped"
          }
        }, {
          id: "image-scan",
          category: "scan",
          name: "Scan images (monitor-only)",
          schedule: "Daily · 08:30 UTC",
          scope: "All workloads",
          state: "enabled",
          next: "in 6h",
          configSource: "/config/driftlock.yaml",
          lastRun: {
            at: "2026-05-31 08:31",
            outcome: "warn",
            detail: "Partial — couldn’t reach helios · agent offline; 1 workload skipped"
          }
        }, {
          id: "prune",
          category: "prune",
          name: "Weekly prune",
          schedule: "Weekly · Sun 04:30 UTC",
          scope: "All nodes · volumes=false",
          state: "enabled",
          next: "in 4d",
          configSource: "/config/driftlock.yaml",
          lastRun: {
            at: "2026-05-25 04:30",
            outcome: "ok",
            detail: "Reclaimed 1.84 GB · 12 containers · 31 images"
          }
        }];

        /* Recent runs — the cross-job execution history (maintenance.md § Recent runs). */
        const maintenanceRuns = [{
          t: "2026-05-31 08:31",
          job: "Scan images (monitor-only)",
          outcome: "warn",
          detail: "Partial — helios unreachable; 1 workload skipped",
          duration: "0:12"
        }, {
          t: "2026-05-31 02:00",
          job: "Nightly image digest refresh",
          outcome: "ok",
          detail: "42 scanned · 1 refreshed · 1 pinned skipped",
          duration: "0:42"
        }, {
          t: "2026-05-30 08:30",
          job: "Scan images (monitor-only)",
          outcome: "ok",
          detail: "42 scanned · 0 changes (monitor-only)",
          duration: "0:11"
        }, {
          t: "2026-05-25 04:30",
          job: "Weekly prune",
          outcome: "ok",
          detail: "Reclaimed 1.84 GB across 3 nodes",
          duration: "1:07"
        }];

        /* Activity (audit/event log). Canonical format: YYYY-MM-DD HH:MM · actor ·
     action_type (snake_case) · target · result detail — the timestamp matches
     the Recent-runs table so the two surfaces read identically. Each row links
     to its entry. */
        const activity = [{
          t: "2026-06-03 14:01",
          actor: "roberto",
          action: "image_digest_refresh",
          target: "traefik",
          node: "castor",
          trigger: "manual",
          result: "ok",
          detail: "updated sha256:8be4… → sha256:e210…"
        }, {
          t: "2026-06-03 13:46",
          actor: "roberto",
          action: "service_restart",
          target: "traefik",
          node: "castor",
          trigger: "manual",
          result: "ok",
          detail: "rolling · 2 tasks"
        }, {
          t: "2026-06-03 11:20",
          actor: "scheduler",
          action: "node_prune",
          target: "pollux",
          node: "pollux",
          trigger: "scheduled",
          result: "ok",
          detail: "reclaimed 1.84 GB"
        }, {
          t: "2026-06-03 10:58",
          actor: "ada",
          action: "container_remove",
          target: "redis-cache.1",
          node: "helios",
          trigger: "manual",
          result: "ok",
          detail: "removed stopped container"
        }, {
          t: "2026-06-03 08:31",
          actor: "scheduler",
          action: "image_scan",
          target: "helios",
          node: "helios",
          trigger: "scheduled",
          result: "warn",
          detail: "partial · agent offline · 1 skipped"
        }, {
          t: "2026-06-03 03:30",
          actor: "roberto",
          action: "terminal_session",
          target: "jellyfin",
          node: "pollux",
          trigger: "manual",
          result: "ok",
          detail: "opened shell on pollux"
        }, {
          t: "2026-06-03 03:01",
          actor: "scheduler",
          action: "image_digest_refresh",
          target: "qbittorrent",
          node: "castor",
          trigger: "scheduled",
          result: "skip",
          detail: "skipped: pinned tag"
        }, {
          t: "2026-06-03 03:00",
          actor: "scheduler",
          action: "image_digest_refresh",
          target: "postgres",
          node: "castor",
          trigger: "scheduled",
          result: "ok",
          detail: "no change · digest current"
        }];
        const logLines = [{
          t: "14:02:11.402",
          lvl: "info",
          msg: "172.18.0.4 - \"GET /healthz\" 200 0.4ms"
        }, {
          t: "14:02:11.118",
          lvl: "info",
          msg: "172.18.0.9 - \"POST /v1/jobs\" 202 12.8ms"
        }, {
          t: "14:02:10.904",
          lvl: "warn",
          msg: "queue depth 1842 above soft limit 1500"
        }, {
          t: "14:02:10.551",
          lvl: "info",
          msg: "claimed batch id=8841 size=64"
        }, {
          t: "14:02:10.300",
          lvl: "info",
          msg: "172.18.0.4 - \"GET /metrics\" 200 1.1ms"
        }, {
          t: "14:02:09.873",
          lvl: "error",
          msg: "upstream cache: connection refused (redis:6379)"
        }, {
          t: "14:02:09.402",
          lvl: "info",
          msg: "worker.2 heartbeat ok · lag 0.2s"
        }, {
          t: "14:02:08.991",
          lvl: "info",
          msg: "claimed batch id=8840 size=64"
        }];
        const shells = ["/bin/sh", "/bin/bash", "/busybox/sh"];
        return {
          nodes,
          workloads,
          tasks,
          containers,
          resources,
          timeline,
          maintenance,
          maintenanceRuns,
          activity,
          logLines,
          shells
        };
      }();
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/data.js", error: String((e && e.message) || e) });
  }

// ui_kits/console/icons.jsx
  try {
    (() => {
      /* Icon — renders a Lucide glyph as an inline SVG, React-safe.
   Usage: <Icon name="refresh-cw" size={16} /> */
      const {
        useRef: _useRefIcon,
        useEffect: _useEffectIcon
      } = React;

      function _toPascal(name) {
        return name.split(/[-_]/).map(s => s.charAt(0).toUpperCase() + s.slice(1)).join("");
      }

      function Icon({
                      name,
                      size = 16,
                      stroke = 1.75,
                      className,
                      style
                    }) {
        const ref = _useRefIcon(null);
        _useEffectIcon(() => {
          const host = ref.current;
          if (!host || !window.lucide) return;
          const node = lucide.icons[_toPascal(name)];
          host.innerHTML = "";
          if (!node) return;
          const svg = lucide.createElement(node);
          svg.setAttribute("width", size);
          svg.setAttribute("height", size);
          svg.setAttribute("stroke-width", stroke);
          host.appendChild(svg);
        }, [name, size, stroke]);
        return /*#__PURE__*/React.createElement("span", {
          ref: ref,
          className: className,
          style: {
            display: "inline-flex",
            alignItems: "center",
            justifyContent: "center",
            lineHeight: 0,
            ...style
          }
        });
      }

      Object.assign(window, {
        Icon
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/icons.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/pickers-utils.js
  try {
    (() => {
      /* ============================================================================
   DriftLock pickers — shared date/time utilities
   Pure, framework-free helpers used by <DatePicker>, <TimePicker>, and the
   composing <RangePicker>. Locale-aware labels, configurable display vs. value
   formats, forgiving parsing, clamping, and range math live here so the three
   components share one source of truth.
   ============================================================================ */
      (function() {
        "use strict";

        const pad = (n, len = 2) => String(Math.abs(n)).padStart(len, "0");

        /* Locale month / weekday labels via Intl, with a stable English fallback so
     the kit renders identically offline. */
        function localeLabels(locale) {
          try {
            const m = [],
                ms = [],
                d = [],
                ds = [],
                dn = [];
            const fmtM = new Intl.DateTimeFormat(locale, {
              month: "long"
            });
            const fmtMs = new Intl.DateTimeFormat(locale, {
              month: "short"
            });
            const fmtD = new Intl.DateTimeFormat(locale, {
              weekday: "long"
            });
            const fmtDs = new Intl.DateTimeFormat(locale, {
              weekday: "short"
            });
            const fmtDn = new Intl.DateTimeFormat(locale, {
              weekday: "narrow"
            });
            for (let i = 0; i < 12; i++) {
              const dt = new Date(2021, i, 1);
              m.push(fmtM.format(dt));
              ms.push(fmtMs.format(dt));
            }
            for (let i = 0; i < 7; i++) {
              const dt = new Date(2021, 7, 1 + i);
              d.push(fmtD.format(dt));
              ds.push(fmtDs.format(dt));
              dn.push(fmtDn.format(dt));
            }
            // 2021-08-01 is a Sunday → arrays are Sun..Sat
            return {
              months: m,
              monthsShort: ms,
              days: d,
              daysShort: ds,
              daysNarrow: dn
            };
          } catch (e) {
            return {
              months: ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"],
              monthsShort: ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"],
              days: ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"],
              daysShort: ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"],
              daysNarrow: ["S", "M", "T", "W", "T", "F", "S"]
            };
          }
        }

        /* ---- Date formatting — token-based, configurable -----------------------
     Tokens: YYYY YY  MMMM MMM MM M  DD D  dddd ddd  HH H mm m ss s  A a       */
        function formatDate(date, fmt, locale) {
          if (!(date instanceof Date) || isNaN(date)) return "";
          const L = localeLabels(locale);
          const h24 = date.getHours();
          const h12 = h24 % 12 === 0 ? 12 : h24 % 12;
          const map = {
            YYYY: pad(date.getFullYear(), 4),
            YY: pad(date.getFullYear() % 100),
            MMMM: L.months[date.getMonth()],
            MMM: L.monthsShort[date.getMonth()],
            MM: pad(date.getMonth() + 1),
            M: String(date.getMonth() + 1),
            DD: pad(date.getDate()),
            D: String(date.getDate()),
            dddd: L.days[date.getDay()],
            ddd: L.daysShort[date.getDay()],
            HH: pad(h24),
            H: String(h24),
            hh: pad(h12),
            h: String(h12),
            mm: pad(date.getMinutes()),
            m: String(date.getMinutes()),
            ss: pad(date.getSeconds()),
            s: String(date.getSeconds()),
            A: h24 < 12 ? "AM" : "PM",
            a: h24 < 12 ? "am" : "pm"
          };
          return fmt.replace(/YYYY|YY|MMMM|MMM|MM|M|DD|D|dddd|ddd|HH|H|hh|h|mm|m|ss|s|A|a/g, t => map[t]);
        }

        /* ---- Forgiving date parsing --------------------------------------------
     1) token-aligned parse against the supplied format (handles MMM names);
     2) fall back to extracting numbers and ordering them by the format's field
        order; 3) finally native Date.parse. Returns a Date or null.            */
        function parseDate(str, fmt, locale) {
          if (str == null) return null;
          const s = String(str).trim();
          if (!s) return null;
          const L = localeLabels(locale);

          // Month-name aware: replace a recognised month name with its number.
          let work = s;
          const monIdx = L.months.concat(L.monthsShort).findIndex(nm => new RegExp("\\b" + nm.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\b", "i").test(s));
          let namedMonth = null;
          if (monIdx >= 0) {
            const nm = L.months.concat(L.monthsShort)[monIdx];
            namedMonth = monIdx % 12;
            work = s.replace(new RegExp(nm.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "i"), " ");
          }
          const nums = (work.match(/\d+/g) || []).map(Number);
          const order = (fmt.match(/YYYY|YY|MMMM|MMM|MM|M|DD|D/g) || []).filter(t => t[0] === "Y" || t[0] === "M" || t[0] === "D");
          let y, mo, da;
          if (namedMonth != null) {
            mo = namedMonth;
            const dayYear = nums.filter(n => n);
            // day is the 1–31 value, year is the 4-digit / >31 value
            da = dayYear.find(n => n >= 1 && n <= 31);
            y = dayYear.find(n => n > 31) || (dayYear.length > 1 ? dayYear[dayYear.length - 1] : new Date().getFullYear());
          } else if (nums.length >= 3) {
            // map by format field order
            const fields = {};
            let ni = 0;
            for (const tok of order) {
              const key = tok[0]; // Y / M / D
              if (fields[key] == null) {
                fields[key] = nums[ni++];
              }
            }
            y = fields.Y;
            mo = fields.M != null ? fields.M - 1 : undefined;
            da = fields.D;
            if (y == null || mo == null || da == null) {
              y = nums[0];
              mo = nums[1] - 1;
              da = nums[2];
            }
            if (y < 100) y += 2000;
          } else {
            const native = new Date(s);
            return isNaN(native) ? null : native;
          }
          if (y == null || mo == null || da == null || isNaN(y) || isNaN(mo) || isNaN(da)) {
            const native = new Date(s);
            return isNaN(native) ? null : native;
          }
          const d = new Date(y, mo, da, 0, 0, 0, 0);
          // reject overflow (e.g. Feb 31 → Mar 3)
          if (d.getFullYear() !== y || d.getMonth() !== mo || d.getDate() !== da) return null;
          return d;
        }

        /* ---- Time parsing (forgiving): "14:30", "2:30 pm", "0930", "9" --------- */
        function parseTime(str, format /* "12h"|"24h" */) {
          if (str == null) return null;
          const s = String(str).trim().toLowerCase();
          if (!s) return null;
          const pm = /p/.test(s),
              am = /a/.test(s);
          const nums = s.replace(/[^\d:]/g, "");
          let h,
              mi = 0,
              se = 0;
          if (nums.includes(":")) {
            const parts = nums.split(":").map(n => parseInt(n, 10));
            h = parts[0];
            mi = parts[1] || 0;
            se = parts[2] || 0;
          } else if (nums.length >= 3) {
            // 0930 / 093045
            h = parseInt(nums.slice(0, nums.length - (nums.length >= 5 ? 4 : 2)), 10);
            const rest = nums.slice(String(h).length);
            mi = parseInt(rest.slice(0, 2), 10) || 0;
            se = parseInt(rest.slice(2, 4), 10) || 0;
          } else {
            h = parseInt(nums, 10);
          }
          if (isNaN(h)) return null;
          if (pm && h < 12) h += 12;
          if (am && h === 12) h = 0;
          if (h > 23 || mi > 59 || se > 59) return null;
          return {
            h,
            m: mi,
            s: se
          };
        }

        function formatTime(t, {
          format = "24h",
          showSeconds = false,
          separator = ":",
          pad: doPad = true
        } = {}) {
          if (!t) return "";
          const p = n => doPad ? pad(n) : String(n);
          if (format === "12h") {
            const h12 = t.h % 12 === 0 ? 12 : t.h % 12;
            const ap = t.h < 12 ? "AM" : "PM";
            let out = (doPad ? pad(h12) : String(h12)) + separator + pad(t.m);
            if (showSeconds) out += separator + pad(t.s || 0);
            return out + " " + ap;
          }
          let out = p(t.h) + separator + pad(t.m);
          if (showSeconds) out += separator + pad(t.s || 0);
          return out;
        }

        /* ---- Calendar grid math ------------------------------------------------ */
        const startOfDay = d => new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, 0, 0, 0);
        const endOfDay = d => new Date(d.getFullYear(), d.getMonth(), d.getDate(), 23, 59, 59, 999);
        const addMonths = (d, n) => {
          const x = new Date(d);
          x.setDate(1);
          x.setMonth(x.getMonth() + n);
          return x;
        };
        const addDays = (d, n) => {
          const x = new Date(d);
          x.setDate(x.getDate() + n);
          return x;
        };
        const isSameDay = (a, b) => a && b && a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
        const toDate = v => v == null ? null : v instanceof Date ? v : isNaN(new Date(v)) ? null : new Date(v);

        // ISO week number
        function isoWeek(date) {
          const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()));
          const day = d.getUTCDay() || 7;
          d.setUTCDate(d.getUTCDate() + 4 - day);
          const yearStart = new Date(Date.UTC(d.getUTCFullYear(), 0, 1));
          return Math.ceil(((d - yearStart) / 86400000 + 1) / 7);
        }

        /* 6-week grid (42 cells) for a given month, honouring firstDayOfWeek. */
        function monthGrid(viewDate, firstDayOfWeek = 0) {
          const first = new Date(viewDate.getFullYear(), viewDate.getMonth(), 1);
          let lead = (first.getDay() - firstDayOfWeek + 7) % 7;
          const start = addDays(first, -lead);
          const weeks = [];
          for (let w = 0; w < 6; w++) {
            const row = [];
            for (let i = 0; i < 7; i++) row.push(addDays(start, w * 7 + i));
            weeks.push(row);
          }
          return weeks;
        }

        function clampDate(d, min, max) {
          if (!d) return d;
          if (min && d < min) return new Date(min);
          if (max && d > max) return new Date(max);
          return d;
        }

        const minutesOfDay = t => t.h * 60 + t.m + (t.s || 0) / 60;
        window.DLPick = {
          pad,
          localeLabels,
          formatDate,
          parseDate,
          parseTime,
          formatTime,
          startOfDay,
          endOfDay,
          addMonths,
          addDays,
          isSameDay,
          toDate,
          isoWeek,
          monthGrid,
          clampDate,
          minutesOfDay
        };
      })();
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/pickers-utils.js", error: String((e && e.message) || e) });
  }

// ui_kits/web/Landing.jsx
  try {
    (() => {
      /* DriftLock open-source site — single-file React landing */
      const {
        useRef,
        useEffect,
        useState
      } = React;

      function _toPascalW(n) {
        return n.split(/[-_]/).map(s => s[0].toUpperCase() + s.slice(1)).join("");
      }

      function Icon({
                      name,
                      size = 16,
                      stroke = 1.75,
                      style
                    }) {
        const ref = useRef(null);
        useEffect(() => {
          const h = ref.current;
          if (!h || !window.lucide) return;
          const node = lucide.icons[_toPascalW(name)];
          h.innerHTML = "";
          if (!node) return;
          const svg = lucide.createElement(node);
          svg.setAttribute("width", size);
          svg.setAttribute("height", size);
          svg.setAttribute("stroke-width", stroke);
          h.appendChild(svg);
        }, [name, size]);
        return /*#__PURE__*/React.createElement("span", {
          ref: ref,
          style: {
            display: "inline-flex",
            alignItems: "center",
            lineHeight: 0,
            ...style
          }
        });
      }

      function Nav() {
        return /*#__PURE__*/React.createElement("nav", {
          className: "nav"
        }, /*#__PURE__*/React.createElement("div", {
          className: "wrap inner"
        }, /*#__PURE__*/React.createElement("a", {
          className: "brand",
          href: "#top"
        }, /*#__PURE__*/React.createElement("img", {
          src: "../../assets/logomark.svg",
          alt: ""
        }), /*#__PURE__*/React.createElement("span", {
          className: "wm"
        }, "Drift", /*#__PURE__*/React.createElement("b", null, "Lock"))), /*#__PURE__*/React.createElement("div", {
          className: "links"
        }, /*#__PURE__*/React.createElement("a", {
          href: "#features"
        }, "Features"), /*#__PURE__*/React.createElement("a", {
          href: "#scope"
        }, "What it is"), /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "Docs"), /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "Changelog")), /*#__PURE__*/React.createElement("div", {
          className: "right"
        }, /*#__PURE__*/React.createElement("span", {
          className: "verbadge"
        }, "v0.4.2"), /*#__PURE__*/React.createElement("a", {
          className: "gh-star",
          href: "#"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "github",
          size: 15
        }), " Star ", /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, "2.1k")), /*#__PURE__*/React.createElement("a", {
          className: "btn primary sm",
          href: "#"
        }, "Read the docs"))));
      }

      function Hero() {
        const [copied, setCopied] = useState(false);
        const cmd = "docker run -d ghcr.io/driftlock/console";
        const copy = () => {
          navigator.clipboard?.writeText(cmd);
          setCopied(true);
          setTimeout(() => setCopied(false), 1600);
        };
        return /*#__PURE__*/React.createElement("header", {
          className: "hero wrap",
          id: "top"
        }, /*#__PURE__*/React.createElement("span", {
          className: "eyebrow"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "boxes",
          size: 14
        }), " Open source \xB7 Docker Swarm & Compose"), /*#__PURE__*/React.createElement("h1", null, "A calm ", /*#__PURE__*/React.createElement("span", {
          className: "accent"
        }, "control room"), " for container runtime ops"), /*#__PURE__*/React.createElement("p", {
          className: "lede"
        }, "DriftLock is an IaC-safe runtime console. Observe what's actually running across your swarm, catch digest drift, and take safe, auditable actions \u2014 without ever touching your declared state."), /*#__PURE__*/React.createElement("div", {
          className: "cta"
        }, /*#__PURE__*/React.createElement("a", {
          className: "btn primary",
          href: "#"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "book-open",
          size: 16
        }), " Get started"), /*#__PURE__*/React.createElement("a", {
          className: "btn ghost",
          href: "#"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "github",
          size: 16
        }), " View on GitHub")), /*#__PURE__*/React.createElement("div", {
          className: "install"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pr"
        }, "$"), /*#__PURE__*/React.createElement("span", {
          className: "cmd"
        }, cmd), /*#__PURE__*/React.createElement("button", {
          className: "copy",
          onClick: copy,
          title: "Copy"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: copied ? "check" : "copy",
          size: 15
        }))), /*#__PURE__*/React.createElement(ProductPreview, null));
      }

      function ProductPreview() {
        const rows = [{
          nm: "api",
          img: "nginx:1.27-alpine",
          drift: false
        }, {
          nm: "worker",
          img: "app/worker:2.4",
          drift: true
        }, {
          nm: "db",
          img: "postgres:16.2",
          drift: false
        }, {
          nm: "gateway",
          img: "traefik:3.0",
          drift: true
        }];
        return /*#__PURE__*/React.createElement("div", {
          className: "preview"
        }, /*#__PURE__*/React.createElement("div", {
          className: "chrome"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), /*#__PURE__*/React.createElement("span", {
          className: "url"
        }, "console.driftlock.local / workloads")), /*#__PURE__*/React.createElement("div", {
          className: "shotbox"
        }, /*#__PURE__*/React.createElement("div", {
          className: "cprev"
        }, /*#__PURE__*/React.createElement("div", {
          className: "side"
        }, /*#__PURE__*/React.createElement("div", {
          className: "b"
        }, /*#__PURE__*/React.createElement("img", {
          src: "../../assets/logomark.svg",
          alt: "",
          style: {
            width: 20,
            height: 20
          }
        }), "Drift", /*#__PURE__*/React.createElement("b", null, "Lock")), /*#__PURE__*/React.createElement("div", {
          className: "ni"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "layout-dashboard",
          size: 16
        }), "Dashboard"), /*#__PURE__*/React.createElement("div", {
          className: "ni on"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "boxes",
          size: 16
        }), "Workloads"), /*#__PURE__*/React.createElement("div", {
          className: "ni"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "box",
          size: 16
        }), "Containers"), /*#__PURE__*/React.createElement("div", {
          className: "ni"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "server",
          size: 16
        }), "Nodes"), /*#__PURE__*/React.createElement("div", {
          className: "ni"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "calendar-clock",
          size: 16
        }), "Maintenance"), /*#__PURE__*/React.createElement("div", {
          className: "ni"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 16
        }), "Activity")), /*#__PURE__*/React.createElement("div", {
          className: "body"
        }, /*#__PURE__*/React.createElement("h4", null, "Workloads"), rows.map(r => /*#__PURE__*/React.createElement("div", {
          className: "trow",
          key: r.nm
        }, /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, r.nm), /*#__PURE__*/React.createElement("span", {
          className: "img"
        }, r.img), /*#__PURE__*/React.createElement("span", {
          className: "st"
        }, /*#__PURE__*/React.createElement("span", {
          className: "sbadgep ok"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-check",
          size: 12
        }), "Running"), r.drift && /*#__PURE__*/React.createElement("span", {
          className: "driftp"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "git-compare",
          size: 12
        }), "Digest drift"))))))));
      }

      const FEATURES = [{
        icon: "server",
        t: "Observe across nodes",
        d: "Inspect services, tasks, and containers across every Swarm node from one calm view. Multi-node is first-class."
      }, {
        icon: "git-compare",
        t: "Digest-aware refresh",
        d: "Refresh an image only when the same declared reference resolves to a newer digest. A refresh, never a version upgrade."
      }, {
        icon: "shield-check",
        t: "Safe, auditable actions",
        d: "Restarts, removals, and prunes are explicit, scoped, and recorded. Every action names its blast radius first."
      }, {
        icon: "terminal-square",
        t: "Logs &amp; terminals in context",
        d: "Open a live log stream or a shell session for any task without leaving the service you're inspecting."
      }, {
        icon: "calendar-clock",
        t: "Scheduled maintenance",
        d: "Run image checks and Docker prune on a schedule, with run reports — or trigger them on demand."
      }, {
        icon: "arrow-up-circle",
        t: "Release awareness",
        d: "See when a newer major or minor version exists upstream. Informational only — you adopt it through your IaC."
      }];

      function Features() {
        return /*#__PURE__*/React.createElement("section", {
          className: "section",
          id: "features"
        }, /*#__PURE__*/React.createElement("div", {
          className: "wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "head"
        }, /*#__PURE__*/React.createElement("div", {
          className: "eyebrow2"
        }, "Built for operators"), /*#__PURE__*/React.createElement("h2", null, "Observability and safe actions, together"), /*#__PURE__*/React.createElement("p", null, "Most tools split \"look at it\" from \"do something about it.\" DriftLock blends them \u2014 so you understand runtime state and act on it from the same place.")), /*#__PURE__*/React.createElement("div", {
          className: "feat-grid"
        }, FEATURES.map(f => /*#__PURE__*/React.createElement("div", {
          className: "feat",
          key: f.t
        }, /*#__PURE__*/React.createElement("div", {
          className: "ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: f.icon,
          size: 19
        })), /*#__PURE__*/React.createElement("h3", {
          dangerouslySetInnerHTML: {
            __html: f.t
          }
        }), /*#__PURE__*/React.createElement("p", {
          dangerouslySetInnerHTML: {
            __html: f.d
          }
        }))))));
      }

      const IS = ["Observes the real runtime state of your cluster", "Restarts and removes runtime resources, safely", "Refreshes images to a newer digest of the same reference", "Surfaces drift, failures, and new-release awareness"];
      const ISNOT = ["Authors or edits your Compose files", "Creates or manages stacks and services", "Performs semantic version upgrades on its own", "Replaces your Infrastructure-as-Code pipeline"];

      function Scope() {
        return /*#__PURE__*/React.createElement("section", {
          className: "section alt",
          id: "scope"
        }, /*#__PURE__*/React.createElement("div", {
          className: "wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "head"
        }, /*#__PURE__*/React.createElement("div", {
          className: "eyebrow2"
        }, "Honest by design"), /*#__PURE__*/React.createElement("h2", null, "What DriftLock is \u2014 and isn't"), /*#__PURE__*/React.createElement("p", null, "Infrastructure as Code stays the source of truth. DriftLock manages runtime state; it never authors deployments.")), /*#__PURE__*/React.createElement("div", {
          className: "notlist"
        }, /*#__PURE__*/React.createElement("div", null, IS.map(t => /*#__PURE__*/React.createElement("div", {
          className: "notrow is",
          key: t
        }, /*#__PURE__*/React.createElement("span", {
          className: "x"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-check",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "t"
        }, t)))), /*#__PURE__*/React.createElement("div", null, ISNOT.map(t => /*#__PURE__*/React.createElement("div", {
          className: "notrow isnot",
          key: t
        }, /*#__PURE__*/React.createElement("span", {
          className: "x"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-x",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "t"
        }, t)))))));
      }

      function Footer() {
        return /*#__PURE__*/React.createElement("footer", {
          className: "footer"
        }, /*#__PURE__*/React.createElement("div", {
          className: "wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "row"
        }, /*#__PURE__*/React.createElement("a", {
          className: "brand",
          href: "#top"
        }, /*#__PURE__*/React.createElement("img", {
          src: "../../assets/logomark.svg",
          alt: ""
        }), /*#__PURE__*/React.createElement("span", {
          className: "wm"
        }, "Drift", /*#__PURE__*/React.createElement("b", null, "Lock"))), /*#__PURE__*/React.createElement("div", {
          className: "meta"
        }, /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "Docs"), /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "GitHub"), /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "Changelog"), /*#__PURE__*/React.createElement("a", {
          href: "#"
        }, "Community"))), /*#__PURE__*/React.createElement("div", {
          className: "legal"
        }, /*#__PURE__*/React.createElement("span", {
          className: "lic"
        }, "GPLv3"), /*#__PURE__*/React.createElement("span", null, "Open source \xB7 built for operators who run on Docker Swarm & Compose."))));
      }

      function Site() {
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "bg-wash"
        }), /*#__PURE__*/React.createElement("div", {
          className: "page"
        }, /*#__PURE__*/React.createElement(Nav, null), /*#__PURE__*/React.createElement(Hero, null), /*#__PURE__*/React.createElement(Features, null), /*#__PURE__*/React.createElement(Scope, null), /*#__PURE__*/React.createElement(Footer, null)));
      }

      ReactDOM.createRoot(document.getElementById("root")).render(/*#__PURE__*/React.createElement(Site, null));
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/web/Landing.jsx", error: String((e && e.message) || e) });
  }

})();

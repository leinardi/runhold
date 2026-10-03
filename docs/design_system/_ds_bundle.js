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

/* @ds-bundle: {"format":4,"namespace":"DriftLockDesignSystem_2aa18d","components":[{"name":"ConditionBadge","sourcePath":"components/core/ConditionBadge.jsx"},{"name":"Icon","sourcePath":"components/core/Icon.jsx"},{"name":"StatusBadge","sourcePath":"components/core/StatusBadge.jsx"},{"name":"StatusPill","sourcePath":"components/core/StatusPill.jsx"},{"name":"TypeChip","sourcePath":"components/core/TypeChip.jsx"},{"name":"UpdateBadge","sourcePath":"components/core/UpdateBadge.jsx"},{"name":"WorkloadCard","sourcePath":"components/core/WorkloadCard.jsx"}],"sourceHashes":{"components/core/ConditionBadge.jsx":"d30b646bf074","components/core/Icon.jsx":"d6d5fd49fbf5","components/core/StatusBadge.jsx":"507cbd9825e4","components/core/StatusPill.jsx":"4df96720ba11","components/core/TypeChip.jsx":"320ec207eef8","components/core/UpdateBadge.jsx":"b0637a5dbc8c","components/core/WorkloadCard.jsx":"47b48ccfd6de","explorations/design-canvas.jsx":"bd8746af6e58","explorations/drawer/DrawerExplorations.jsx":"42e838535b6f","ui_kits/console/App.jsx":"427d6a3af182","ui_kits/console/ContainerDetail.jsx":"1f16b6ff2b74","ui_kits/console/Dashboard.jsx":"27f7ce19960f","ui_kits/console/DatePicker.jsx":"4f4252923cbe","ui_kits/console/DetailParts.jsx":"60f6bb39ef9a","ui_kits/console/Maintenance.jsx":"8758aaf3b9f9","ui_kits/console/MaintenanceDetail.jsx":"81ed7730d51f","ui_kits/console/MaintenanceOverlays.jsx":"d7ddefc13f47","ui_kits/console/MiscViews.jsx":"bc85cafdaa5c","ui_kits/console/NodeDetail.jsx":"33873e63a7dd","ui_kits/console/Overlays.jsx":"056cc072a887","ui_kits/console/RangePicker.jsx":"81acfc7f1170","ui_kits/console/Resources.jsx":"5e0a09cc8b09","ui_kits/console/Settings.jsx":"184e06592fab","ui_kits/console/Shell.jsx":"e648eb962e00","ui_kits/console/TimePicker.jsx":"ff451c90d90a","ui_kits/console/WorkloadDetail.jsx":"bcd6d64ffe8c","ui_kits/console/Workloads.jsx":"be1ad8800cc0","ui_kits/console/common.jsx":"dce4937dbcca","ui_kits/console/data.js":"ba34f97020a1","ui_kits/console/icons.jsx":"1d0c09e674df","ui_kits/console/pickers-utils.js":"243a428b6b61","ui_kits/web/Landing.jsx":"e4d96425fad4"},"inlinedExternals":[],"unexposedExports":[]} */

(() => {

  const __ds_ns = (window.DriftLockDesignSystem_2aa18d = window.DriftLockDesignSystem_2aa18d || {});

  const __ds_scope = {};

  (__ds_ns.__errors = __ds_ns.__errors || []);

// components/core/Icon.jsx
  try {
    (() => {
      /* Icon — renders a Lucide glyph as an inline, self-contained SVG.
   The path data for the glyphs Runhold's status/badge vocabulary depends on is
   inlined here so the component renders identically with no CDN dependency
   (the console kit uses window.lucide; exported DS components must not assume
   it). Stroke 1.75, round joins — the Runhold iconography contract. */

      const RUNHOLD_GLYPHS = {
        // workload / object
        "box": "<path d=\"M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z\"/><path d=\"m3.3 7 8.7 5 8.7-5\"/><path d=\"M12 22V12\"/>",
        // status badge glyphs
        "circle-check": "<circle cx=\"12\" cy=\"12\" r=\"10\"/><path d=\"m9 12 2 2 4-4\"/>",
        "check": "<path d=\"M20 6 9 17l-5-5\"/>",
        "rotate-cw": "<path d=\"M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8\"/><path d=\"M21 3v5h-5\"/>",
        "refresh-cw": "<path d=\"M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8\"/><path d=\"M21 3v5h-5\"/><path d=\"M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16\"/><path d=\"M8 16H3v5\"/>",
        "ellipsis": "<circle cx=\"12\" cy=\"12\" r=\"1\"/><circle cx=\"19\" cy=\"12\" r=\"1\"/><circle cx=\"5\" cy=\"12\" r=\"1\"/>",
        "more-horizontal": "<circle cx=\"12\" cy=\"12\" r=\"1\"/><circle cx=\"19\" cy=\"12\" r=\"1\"/><circle cx=\"5\" cy=\"12\" r=\"1\"/>",
        "pause": "<rect x=\"14\" y=\"3\" width=\"5\" height=\"18\" rx=\"1\"/><rect x=\"5\" y=\"3\" width=\"5\" height=\"18\" rx=\"1\"/>",
        "x": "<path d=\"M18 6 6 18\"/><path d=\"m6 6 12 12\"/>",
        // condition badge glyphs
        "git-compare": "<circle cx=\"18\" cy=\"18\" r=\"3\"/><circle cx=\"6\" cy=\"6\" r=\"3\"/><path d=\"M13 6h3a2 2 0 0 1 2 2v7\"/><path d=\"M11 18H8a2 2 0 0 1-2-2V9\"/>",
        "undo-2": "<path d=\"M9 14 4 9l5-5\"/><path d=\"M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5 5.5 5.5 0 0 1-5.5 5.5H11\"/>",
        "circle-help": "<circle cx=\"12\" cy=\"12\" r=\"10\"/><path d=\"M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3\"/><path d=\"M12 17h.01\"/>",
        "unplug": "<path d=\"m19 5 3-3\"/><path d=\"m2 22 3-3\"/><path d=\"M6.3 20.3a2.4 2.4 0 0 0 3.4 0L12 18l-6-6-2.3 2.3a2.4 2.4 0 0 0 0 3.4Z\"/><path d=\"M7.5 13.5 10 11\"/><path d=\"M10.5 16.5 13 14\"/><path d=\"m12 6 6 6 2.3-2.3a2.4 2.4 0 0 0 0-3.4l-2.6-2.6a2.4 2.4 0 0 0-3.4 0Z\"/>",
        "wifi-off": "<path d=\"M12 20h.01\"/><path d=\"M8.5 16.429a5 5 0 0 1 7 0\"/><path d=\"M5 12.859a10 10 0 0 1 5.17-2.69\"/><path d=\"M19 12.859a10 10 0 0 0-2.007-1.523\"/><path d=\"M2 8.82a15 15 0 0 1 4.177-2.643\"/><path d=\"M22 8.82a15 15 0 0 0-11.288-3.764\"/><path d=\"m2 2 20 20\"/>",
        // update badge glyphs
        "arrow-down-circle": "<circle cx=\"12\" cy=\"12\" r=\"10\"/><path d=\"M12 8v8\"/><path d=\"m8 12 4 4 4-4\"/>",
        "circle-arrow-up": "<circle cx=\"12\" cy=\"12\" r=\"10\"/><path d=\"m16 12-4-4-4 4\"/><path d=\"M12 16V8\"/>",
        "pin": "<path d=\"M12 17v5\"/><path d=\"M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z\"/>",
        "eye": "<path d=\"M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0\"/><circle cx=\"12\" cy=\"12\" r=\"3\"/>",
        "triangle-alert": "<path d=\"m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3\"/><path d=\"M12 9v4\"/><path d=\"M12 17h.01\"/>",
        // quick actions
        "scroll-text": "<path d=\"M15 12h-5\"/><path d=\"M15 8h-5\"/><path d=\"M19 17V5a2 2 0 0 0-2-2H4\"/><path d=\"M8 21h12a2 2 0 0 0 2-2v-1a1 1 0 0 0-1-1H11a1 1 0 0 0-1 1v1a2 2 0 1 1-4 0V5a2 2 0 1 0-4 0v2a1 1 0 0 0 1 1h3\"/>",
        "copy": "<rect width=\"14\" height=\"14\" x=\"8\" y=\"8\" rx=\"2\" ry=\"2\"/><path d=\"M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2\"/>"
      };

      function Icon({
                      name,
                      size = 16,
                      stroke = 1.75,
                      className,
                      style
                    }) {
        const inner = RUNHOLD_GLYPHS[name] || "";
        return /*#__PURE__*/React.createElement("svg", {
          className: className,
          width: size,
          height: size,
          viewBox: "0 0 24 24",
          fill: "none",
          stroke: "currentColor",
          strokeWidth: stroke,
          strokeLinecap: "round",
          strokeLinejoin: "round",
          "aria-hidden": "true",
          style: {
            display: "block",
            flex: "none",
            ...style
          },
          dangerouslySetInnerHTML: {
            __html: inner
          }
        });
      }

      Object.assign(__ds_scope, { Icon });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/Icon.jsx", error: String((e && e.message) || e) });
  }

// components/core/ConditionBadge.jsx
  try {
    (() => {
      const RUNHOLD_CONDITION = {
        "image-digest-drift": {
          cls: "drift",
          icon: "git-compare",
          label: "Digest drift"
        },
        "rollback-detected": {
          cls: "rollback",
          icon: "undo-2",
          label: "Rollback detected"
        },
        "unmanaged-resource": {
          cls: "unmanaged",
          icon: "circle-help",
          label: "Unmanaged"
        },
        "orphaned-compose-container": {
          cls: "orphaned",
          icon: "unplug",
          label: "Orphaned container"
        },
        "agent-offline": {
          cls: "agent",
          icon: "wifi-off",
          label: "Agent offline"
        }
      };

      /* Runtime condition badge — a named operational tag describing a current
   condition (drift, rollback, unmanaged, orphaned, agent-offline). Lower-key
   than the headline status badge and appears alongside it, never instead.
   `condition` is the stable key; the readable label is rendered. */
      function ConditionBadge({
                                condition,
                                label
                              }) {
        const c = RUNHOLD_CONDITION[condition];
        if (!c) return null;
        return /*#__PURE__*/React.createElement("span", {
          className: "badge " + c.cls
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: c.icon,
          size: 12
        }), label != null ? label : c.label);
      }

      Object.assign(__ds_scope, { ConditionBadge });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/ConditionBadge.jsx", error: String((e && e.message) || e) });
  }

// components/core/StatusBadge.jsx
  try {
    (() => {
      const RUNHOLD_STATUS = {
        running: {
          cls: "ok",
          label: "Running",
          live: true
        },
        restarting: {
          cls: "warn",
          label: "Restarting",
          icon: "rotate-cw"
        },
        pending: {
          cls: "info",
          label: "Pending",
          icon: "ellipsis"
        },
        paused: {
          cls: "neutral",
          label: "Paused",
          icon: "pause"
        },
        "update-paused": {
          cls: "warn",
          label: "Update paused",
          icon: "pause"
        },
        failed: {
          cls: "danger",
          label: "Failed",
          icon: "x"
        }
      };

      /* Headline runtime state of a workload or container. Icon + text, never colour
   alone (accessibility contract). Running shows a softly-pulsing live dot. */
      function StatusBadge({
                             state = "running",
                             label
                           }) {
        const s = RUNHOLD_STATUS[state] || RUNHOLD_STATUS.running;
        return /*#__PURE__*/React.createElement("span", {
          className: "sbadge " + s.cls
        }, s.live ? /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "circle-check",
          className: "livedot",
          size: 13
        }) : /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: s.icon,
          size: 13
        }), label != null ? label : s.label);
      }

      Object.assign(__ds_scope, { StatusBadge });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/StatusBadge.jsx", error: String((e && e.message) || e) });
  }

// components/core/StatusPill.jsx
  try {
    (() => {
      /* Status pill — the compact dot + condensed-caps label form for glanceable
   contexts (node cards, sidebar). Colour is never the only signal; the label
   always accompanies it. Offline uses a HOLLOW dot to read apart from degraded
   without relying on hue (both sit in the amber family). */
      function StatusPill({
                            tone = "ok",
                            children,
                            label,
                            pulse
                          }) {
        const text = label != null ? label : children;
        const live = pulse != null ? pulse : tone === "ok";
        const dotCls = "d" + (live && tone !== "offline" && tone !== "neutral" ? " pulse" : "");
        return /*#__PURE__*/React.createElement("span", {
          className: "pill " + tone
        }, /*#__PURE__*/React.createElement("span", {
          className: dotCls
        }), text);
      }

      Object.assign(__ds_scope, { StatusPill });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/StatusPill.jsx", error: String((e && e.message) || e) });
  }

// components/core/TypeChip.jsx
  try {
    (() => {
      /* Workload type chip — one canonical type label per workload
   (Swarm / Compose / Standalone). Neutral, identical everywhere the workload
   appears (list, detail header, Containers owner column). `size="lg"` for the
   detail-header variant. */
      function TypeChip({
                          type = "Swarm",
                          size
                        }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "typechip" + (size === "lg" ? " lg" : "")
        }, type);
      }

      Object.assign(__ds_scope, { TypeChip });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/TypeChip.jsx", error: String((e && e.message) || e) });
  }

// components/core/UpdateBadge.jsx
  try {
    (() => {
      const RUNHOLD_UPDATE = {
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
          tip: "Same reference, new digest \u2014 Runhold can apply it."
        },
        major: {
          cls: "u-major",
          icon: "circle-arrow-up",
          label: "Major available",
          tip: "Newer major exists \u2014 informational; adopt via IaC."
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
          tip: "Policy: observe but never refresh."
        },
        auth: {
          cls: "u-auth",
          icon: "triangle-alert",
          label: "Registry auth failed",
          tip: "Cannot authenticate to registry; digest check skipped."
        }
      };

      /* Update badge — discloses the image/update POLICY OUTCOME, never a bare
   "update available". Carries a tooltip stating exactly what Runhold will (or
   won't) do. Greyed as an effect when the owning agent is offline (the signal
   is registry-derived and may be stale). Updates are same-reference digest
   refreshes only — never semantic upgrades. */
      function UpdateBadge({
                             outcome = "current",
                             stale = false,
                             label
                           }) {
        const u = RUNHOLD_UPDATE[outcome] || RUNHOLD_UPDATE.current;
        const tip = stale ? "Agent offline \u2014 this is registry data and may be stale." : u.tip;
        return /*#__PURE__*/React.createElement("span", {
          className: "ubadge " + u.cls + (stale ? " is-stale" : ""),
          title: tip
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: u.icon,
          size: 12
        }), label != null ? label : u.label);
      }

      Object.assign(__ds_scope, { UpdateBadge });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/UpdateBadge.jsx", error: String((e && e.message) || e) });
  }

// components/core/WorkloadCard.jsx
  try {
    (() => {
      /* Workload card — the primary unit on Runhold's most-used screen. A workload
   carries too much for one scannable table row (status + condition badges +
   image + update-policy outcome + placement + a quick-action bar), so it is a
   card that reflows in a grid everywhere (README "Tables -> Cards"). Composes
   the status / condition / update / type primitives; only the card layout is
   defined here, all token-driven. */

      const sx = {
        card: {
          display: "flex",
          flexDirection: "column",
          gap: "var(--space-3)",
          textAlign: "left",
          background: "var(--surface-2)",
          border: "1px solid var(--border-subtle)",
          borderRadius: "var(--radius-lg)",
          boxShadow: "var(--shadow-sm)",
          padding: "var(--space-3-5) var(--space-4) var(--space-3)",
          color: "var(--fg)",
          fontFamily: "var(--font-sans)"
        },
        head: {
          display: "flex",
          alignItems: "center",
          gap: "var(--space-3)"
        },
        si: {
          width: "32px",
          height: "32px",
          flex: "none",
          borderRadius: "var(--radius-md)",
          background: "var(--surface-3)",
          color: "var(--fg-subtle)",
          display: "flex",
          alignItems: "center",
          justifyContent: "center"
        },
        id: {
          flex: 1,
          minWidth: 0
        },
        nm: {
          fontWeight: "var(--weight-semibold)",
          fontSize: "var(--text-md)",
          display: "flex",
          alignItems: "center",
          gap: "var(--space-2)"
        },
        /* Project breadcrumb — recessive prefix, so the name stays the primary
     identifier. Capped and truncated so a long project can never squeeze it.
     Not folded into <TypeChip>: that chip is shared with container cards,
     where no project exists. */
        proj: {
          flex: "0 1 auto",
          minWidth: 0,
          maxWidth: "45%",
          color: "var(--fg-subtle)",
          fontWeight: "var(--weight-regular)",
          overflow: "hidden",
          textOverflow: "ellipsis",
          whiteSpace: "nowrap"
        },
        psep: {
          color: "var(--fg-faint)",
          marginLeft: "var(--space-1-5)"
        },
        nmt: {
          minWidth: 0,
          overflow: "hidden",
          textOverflow: "ellipsis",
          whiteSpace: "nowrap"
        },
        sub: {
          fontFamily: "var(--font-mono)",
          fontSize: "var(--text-caption)",
          color: "var(--fg-faint)",
          marginTop: "var(--space-0-5)"
        },
        status: {
          display: "flex",
          flexWrap: "wrap",
          alignItems: "center",
          gap: "var(--space-2)"
        },
        fields: {
          display: "grid",
          gridTemplateColumns: "auto 1fr",
          gap: "var(--space-2) var(--space-3-5)",
          alignItems: "center"
        },
        fk: {
          fontFamily: "var(--font-cond)",
          fontSize: "var(--text-nano)",
          textTransform: "uppercase",
          letterSpacing: "var(--tracking-caps-tight)",
          color: "var(--fg-faint)"
        },
        fvImg: {
          fontFamily: "var(--font-mono)",
          fontSize: "var(--text-caption)",
          color: "var(--fg-muted)"
        },
        nodechips: {
          display: "flex",
          gap: "var(--space-1-5)",
          flexWrap: "wrap"
        },
        nodechip: {
          fontFamily: "var(--font-mono)",
          fontSize: "var(--text-micro)",
          color: "var(--fg-muted)",
          background: "var(--surface-3)",
          border: "1px solid var(--border-subtle)",
          borderRadius: "var(--radius-xs)",
          padding: "0 var(--space-2)",
          height: "20px",
          display: "inline-flex",
          alignItems: "center"
        },
        foot: {
          display: "flex",
          alignItems: "center",
          gap: "var(--space-2)",
          marginTop: "auto",
          paddingTop: "var(--space-3)",
          borderTop: "1px solid var(--border-subtle)"
        },
        qa: {
          display: "flex",
          alignItems: "center",
          gap: "var(--space-1-5)"
        },
        refresh: {
          marginLeft: "auto",
          flex: "none",
          display: "inline-flex",
          alignItems: "center",
          gap: "var(--space-1-5)",
          height: "28px",
          padding: "0 var(--space-3)",
          whiteSpace: "nowrap",
          borderRadius: "var(--radius-md)",
          background: "var(--primary)",
          color: "var(--primary-fg)",
          fontFamily: "var(--font-sans)",
          fontSize: "var(--text-sm)",
          fontWeight: "var(--weight-semibold)",
          border: "none",
          cursor: "pointer"
        }
      };

      function WorkloadCard({
                              name,
                              project,
                              type = "Swarm",
                              status = "running",
                              conditions = [],
                              image,
                              update = "current",
                              updateStale = false,
                              nodes = [],
                              replicas,
                              refreshable = false,
                              onRefresh,
                              onLogs,
                              onRestart,
                              onMore,
                              style
                            }) {
        /* Replicas only — no CPU figure. CPU/Mem is sampled on the open detail page,
     never per card in a grid, so a figure here could only ever be a dash on
     real data (workloads.md § Progressive enrichment). */
        const sub = replicas ? replicas + " replicas" : null;
        return /*#__PURE__*/React.createElement("div", {
          style: {
            ...sx.card,
            ...style
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: sx.head
        }, /*#__PURE__*/React.createElement("span", {
          style: sx.si
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "box",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          style: sx.id
        }, /*#__PURE__*/React.createElement("div", {
          style: sx.nm
        }, project ? /*#__PURE__*/React.createElement("span", {
          style: sx.proj,
          title: project
        }, project, /*#__PURE__*/React.createElement("span", {
          style: sx.psep
        }, "/")) : null, /*#__PURE__*/React.createElement("span", {
          style: sx.nmt
        }, name)), sub ? /*#__PURE__*/React.createElement("div", {
          style: sx.sub
        }, sub) : null), /*#__PURE__*/React.createElement(__ds_scope.TypeChip, {
          type: type
        })), /*#__PURE__*/React.createElement("div", {
          style: sx.status
        }, /*#__PURE__*/React.createElement(__ds_scope.StatusBadge, {
          state: status
        }), conditions.map(c => /*#__PURE__*/React.createElement(__ds_scope.ConditionBadge, {
          key: c,
          condition: c
        }))), /*#__PURE__*/React.createElement("div", {
          style: sx.fields
        }, image ? /*#__PURE__*/React.createElement("span", {
          style: sx.fk
        }, "Image") : null, image ? /*#__PURE__*/React.createElement("span", {
          style: sx.fvImg
        }, image) : null, /*#__PURE__*/React.createElement("span", {
          style: sx.fk
        }, "Update"), /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement(__ds_scope.UpdateBadge, {
          outcome: update,
          stale: updateStale
        })), nodes.length ? /*#__PURE__*/React.createElement("span", {
          style: sx.fk
        }, "Node(s)") : null, nodes.length ? /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
          style: sx.nodechips
        }, nodes.map(n => /*#__PURE__*/React.createElement("span", {
          key: n,
          style: sx.nodechip
        }, n)))) : null), /*#__PURE__*/React.createElement("div", {
          style: sx.foot
        }, /*#__PURE__*/React.createElement("div", {
          style: sx.qa
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Logs",
          onClick: onLogs
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "scroll-text",
          size: 16
        })), /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Restart",
          onClick: onRestart
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "rotate-cw",
          size: 16
        })), /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "More actions",
          onClick: onMore
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "more-horizontal",
          size: 16
        }))), refreshable ? /*#__PURE__*/React.createElement("button", {
          style: sx.refresh,
          onClick: onRefresh
        }, /*#__PURE__*/React.createElement(__ds_scope.Icon, {
          name: "refresh-cw",
          size: 14
        }), "Refresh digest") : null));
      }

      Object.assign(__ds_scope, { WorkloadCard });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "components/core/WorkloadCard.jsx", error: String((e && e.message) || e) });
  }

// explorations/design-canvas.jsx
  try {
    (() => {
// @ds-adherence-ignore -- omelette starter scaffold (raw elements/hex/px by design)

      /* BEGIN USAGE */
// DesignCanvas.jsx — Figma-ish design canvas wrapper
// Warm gray grid bg + Sections + Artboards + PostIt notes.
// Exports (to window): DesignCanvas, DCSection, DCArtboard, DCPostIt.
// Artboards are reorderable (grip-drag), deletable, labels/titles are
// inline-editable, and any artboard can be opened in a fullscreen focus
// overlay (←/→/Esc). State persists to a .design-canvas.state.json sidecar
// via the host bridge. No assets, no deps.
//
// Usage:
//   <DesignCanvas>
//     <DCSection id="onboarding" title="Onboarding" subtitle="First-run variants">
//       <DCArtboard id="a" label="A · Dusk" width={260} height={480}>…</DCArtboard>
//       <DCArtboard id="b" label="B · Minimal" width={260} height={480}>…</DCArtboard>
//     </DCSection>
//   </DesignCanvas>
//
// Artboards are static design frames, not scroll regions — never use
// height: 100% + overflow: auto/scroll on inner elements; size each artboard
// to fit its content (explicit pixel height, or let it grow).
      /* END USAGE */

      const DC = {
        bg: "#f0eee9",
        grid: "rgba(0,0,0,0.06)",
        label: "rgba(60,50,40,0.7)",
        title: "rgba(40,30,20,0.85)",
        subtitle: "rgba(60,50,40,0.6)",
        postitBg: "#fef4a8",
        postitText: "#5a4a2a",
        font: "-apple-system, BlinkMacSystemFont, \"Segoe UI\", system-ui, sans-serif"
      };

// One-time CSS injection (classes are dc-prefixed so they don't collide with
// the hosted design's own styles).
      if (typeof document !== "undefined" && !document.getElementById("dc-styles")) {
        const s = document.createElement("style");
        s.id = "dc-styles";
        s.textContent = [".dc-editable{cursor:text;outline:none;white-space:nowrap;border-radius:3px;padding:0 2px;margin:0 -2px}", ".dc-editable:focus{background:#fff;box-shadow:0 0 0 1.5px #c96442}", "[data-dc-slot]{transition:transform .18s cubic-bezier(.2,.7,.3,1)}", "[data-dc-slot].dc-dragging{transition:none;z-index:10;pointer-events:none}", "[data-dc-slot].dc-dragging .dc-card{box-shadow:0 12px 40px rgba(0,0,0,.25),0 0 0 2px #c96442;transform:scale(1.02)}",
          // isolation:isolate contains artboard content's z-indexes so a
          // z-indexed child (sticky navbar etc.) can't paint over .dc-header or
          // the .dc-menu popover that drops into the top of the card.
          ".dc-card{isolation:isolate;transition:box-shadow .15s,transform .15s}", ".dc-card *{scrollbar-width:none}", ".dc-card *::-webkit-scrollbar{display:none}",
          // Per-artboard header: grip + label on the left, delete/expand on the
          // right. Single flex row; when the artboard's on-screen width is too
          // narrow for both the label yields (ellipsis, then hidden entirely below
          // ~4ch via the container query) and the buttons stay on the row.
          ".dc-header{position:absolute;bottom:100%;left:-4px;margin-bottom:calc(4px * var(--dc-inv-zoom,1));z-index:2;", "  display:flex;align-items:center;container-type:inline-size}", ".dc-labelrow{display:flex;align-items:center;gap:4px;height:24px;flex:1 1 auto;min-width:0}", ".dc-grip{flex:0 0 auto;cursor:grab;display:flex;align-items:center;padding:5px 4px;border-radius:4px;transition:background .12s,opacity .12s}", ".dc-grip:hover{background:rgba(0,0,0,.08)}", ".dc-grip:active{cursor:grabbing}", ".dc-labeltext{flex:1 1 auto;min-width:0;cursor:pointer;border-radius:4px;padding:3px 6px;", "  display:flex;align-items:center;transition:background .12s;overflow:hidden}",
          // Below ~4ch of label room: hide the label entirely, and drop the grip to
          // hover-only (same reveal rule as .dc-btns) so a narrow header is clean
          // until the card is moused.
          "@container (max-width: 110px){", "  .dc-labeltext{display:none}", "  .dc-grip{opacity:0}", "  [data-dc-slot]:hover .dc-grip{opacity:1}", "}", ".dc-labeltext:hover{background:rgba(0,0,0,.05)}", ".dc-labeltext .dc-editable{overflow:hidden;text-overflow:ellipsis;max-width:100%}", ".dc-labeltext .dc-editable:focus{overflow:visible;text-overflow:clip}", ".dc-btns{flex:0 0 auto;margin-left:auto;display:flex;gap:2px;opacity:0;transition:opacity .12s}", "[data-dc-slot]:hover .dc-btns,.dc-btns:has(.dc-menu){opacity:1}", ".dc-expand,.dc-kebab{width:22px;height:22px;border-radius:5px;border:none;cursor:pointer;padding:0;", "  background:transparent;color:rgba(60,50,40,.7);display:flex;align-items:center;justify-content:center;", "  font:inherit;transition:background .12s,color .12s}", ".dc-expand:hover,.dc-kebab:hover{background:rgba(0,0,0,.06);color:#2a251f}",
          // Slot hosting an open menu floats above later siblings (which otherwise
          // paint on top — same z-index:auto, later DOM order) so the popup isn't
          // clipped by the next card.
          "[data-dc-slot]:has(.dc-menu){z-index:10}", ".dc-menu{position:absolute;top:100%;right:0;margin-top:4px;background:#fff;border-radius:8px;", "  box-shadow:0 8px 28px rgba(0,0,0,.18),0 0 0 1px rgba(0,0,0,.05);padding:4px;min-width:160px;z-index:10}", ".dc-menu button{display:block;width:100%;padding:7px 10px;border:0;background:transparent;", "  border-radius:5px;font-family:inherit;font-size:13px;font-weight:500;line-height:1.2;", "  color:#29261b;cursor:pointer;text-align:left;transition:background .12s;white-space:nowrap}", ".dc-menu button:hover{background:rgba(0,0,0,.05)}", ".dc-menu hr{border:0;border-top:1px solid rgba(0,0,0,.08);margin:4px 2px}", ".dc-menu .dc-danger{color:#c96442}", ".dc-menu .dc-danger:hover{background:rgba(201,100,66,.1)}",
          // Chrome (titles / labels / buttons) counter-scales against the viewport
          // zoom so it stays a constant on-screen size. --dc-inv-zoom is set by
          // DCViewport on every transform update and inherits to all descendants —
          // any overlay inside the world (e.g. a TweaksPanel on an artboard) can use
          // it the same way.
          //
          // The header uses transform:scale (out-of-flow, so layout impact doesn't
          // matter) with its world-space width set to card-width / inv-zoom so that
          // after counter-scaling its on-screen width exactly matches the card's —
          // that's what lets the container query + text-overflow behave against the
          // card's visible edge at every zoom level.
          //
          // The section head uses CSS zoom instead of transform so its layout box
          // grows with the counter-scale, pushing the card row down — otherwise the
          // constant-screen-size title would overflow into the (shrinking) world-
          // space gap and overlap the artboard headers at low zoom.
          ".dc-header{width:calc((100% + 4px) / var(--dc-inv-zoom,1));", "  transform:scale(var(--dc-inv-zoom,1));transform-origin:bottom left}", ".dc-sectionhead{zoom:var(--dc-inv-zoom,1)}"].join("\n");
        document.head.appendChild(s);
      }
      const DCCtx = React.createContext(null);

// Recursively unwrap React.Fragment so <>…</> grouping doesn't hide
// DCSection/DCArtboard children from the type-based walks below.
      function dcFlatten(children) {
        const out = [];
        React.Children.forEach(children, c => {
          if (c && c.type === React.Fragment) out.push(...dcFlatten(c.props.children)); else out.push(c);
        });
        return out;
      }

// ─────────────────────────────────────────────────────────────
// DesignCanvas — stateful wrapper around the pan/zoom viewport.
// Owns runtime state (per-section order, renamed titles/labels, hidden
// artboards, focused artboard). Order/titles/labels/hidden persist to a
// .design-canvas.state.json
// sidecar next to the HTML. Reads go via plain fetch() so the saved
// arrangement is visible anywhere the HTML + sidecar are served together
// (omelette preview, direct link, downloaded zip). Writes go through the
// host's window.omelette bridge — editing requires the omelette runtime.
// Focus is ephemeral.
// ─────────────────────────────────────────────────────────────
      const DC_STATE_FILE = ".design-canvas.state.json";

      function DesignCanvas({
                              children,
                              minScale,
                              maxScale,
                              style
                            }) {
        const [state, setState] = React.useState({
          sections: {},
          focus: null
        });
        // Hold rendering until the sidecar read settles so the saved order/titles
        // appear on first paint (no source-order flash). didRead gates writes until
        // the read settles so the empty initial state can't clobber a slow read;
        // skipNextWrite suppresses the one echo-write that would otherwise follow
        // hydration.
        const [ready, setReady] = React.useState(false);
        const didRead = React.useRef(false);
        const skipNextWrite = React.useRef(false);
        React.useEffect(() => {
          let off = false;
          fetch("./" + DC_STATE_FILE).then(r => r.ok ? r.json() : null).then(saved => {
            if (off || !saved || !saved.sections) return;
            skipNextWrite.current = true;
            setState(s => ({
              ...s,
              sections: saved.sections
            }));
          }).catch(() => {
          }).finally(() => {
            didRead.current = true;
            if (!off) setReady(true);
          });
          const t = setTimeout(() => {
            if (!off) setReady(true);
          }, 150);
          return () => {
            off = true;
            clearTimeout(t);
          };
        }, []);
        React.useEffect(() => {
          if (!didRead.current) return;
          if (skipNextWrite.current) {
            skipNextWrite.current = false;
            return;
          }
          const t = setTimeout(() => {
            window.omelette?.writeFile(DC_STATE_FILE, JSON.stringify({
              sections: state.sections
            })).catch(() => {
            });
          }, 250);
          return () => clearTimeout(t);
        }, [state.sections]);

        // Build registries synchronously from children so FocusOverlay can read
        // them in the same render. Fragments are flattened; wrapping in other
        // elements still opts out of focus/reorder.
        const registry = {}; // slotId -> { sectionId, artboard }
        const sectionMeta = {}; // sectionId -> { title, subtitle, slotIds[] }
        const sectionOrder = [];
        dcFlatten(children).forEach(sec => {
          if (!sec || sec.type !== DCSection) return;
          const sid = sec.props.id ?? sec.props.title;
          if (!sid) return;
          sectionOrder.push(sid);
          const persisted = state.sections[sid] || {};
          const abs = [];
          dcFlatten(sec.props.children).forEach(ab => {
            if (!ab || ab.type !== DCArtboard) return;
            const aid = ab.props.id ?? ab.props.label;
            if (aid) abs.push([aid, ab]);
          });
          // hidden is scoped to one source revision — when the agent regenerates
          // (artboard-ID set changes), prior deletes don't apply to new content.
          const srcKey = abs.map(([k]) => k).join("\x1f");
          const hidden = persisted.srcKey === srcKey ? persisted.hidden || [] : [];
          const srcIds = [];
          abs.forEach(([aid, ab]) => {
            if (hidden.includes(aid)) return;
            registry[`${sid}/${aid}`] = {
              sectionId: sid,
              artboard: ab
            };
            srcIds.push(aid);
          });
          const kept = (persisted.order || []).filter(k => srcIds.includes(k));
          sectionMeta[sid] = {
            title: persisted.title ?? sec.props.title,
            subtitle: sec.props.subtitle,
            slotIds: [...kept, ...srcIds.filter(k => !kept.includes(k))]
          };
        });
        const api = React.useMemo(() => ({
          state,
          section: id => state.sections[id] || {},
          patchSection: (id, p) => setState(s => ({
            ...s,
            sections: {
              ...s.sections,
              [id]: {
                ...s.sections[id],
                ...(typeof p === "function" ? p(s.sections[id] || {}) : p)
              }
            }
          })),
          setFocus: slotId => setState(s => ({
            ...s,
            focus: slotId
          }))
        }), [state]);

        // Esc exits focus; any outside pointerdown commits an in-progress rename.
        React.useEffect(() => {
          const onKey = e => {
            if (e.key === "Escape") api.setFocus(null);
          };
          const onPd = e => {
            const ae = document.activeElement;
            if (ae && ae.isContentEditable && !ae.contains(e.target)) ae.blur();
          };
          document.addEventListener("keydown", onKey);
          document.addEventListener("pointerdown", onPd, true);
          return () => {
            document.removeEventListener("keydown", onKey);
            document.removeEventListener("pointerdown", onPd, true);
          };
        }, [api]);
        return /*#__PURE__*/React.createElement(DCCtx.Provider, {
          value: api
        }, /*#__PURE__*/React.createElement(DCViewport, {
          minScale: minScale,
          maxScale: maxScale,
          style: style
        }, ready && children), state.focus && registry[state.focus] && /*#__PURE__*/React.createElement(DCFocusOverlay, {
          entry: registry[state.focus],
          sectionMeta: sectionMeta,
          sectionOrder: sectionOrder
        }));
      }

// ─────────────────────────────────────────────────────────────
// DCViewport — transform-based pan/zoom (internal)
//
// Input mapping (Figma-style):
//   • trackpad pinch  → zoom   (ctrlKey wheel; Safari gesture* events)
//   • trackpad scroll → pan    (two-finger)
//   • mouse wheel     → zoom   (notched; distinguished from trackpad scroll)
//   • middle-drag / primary-drag-on-bg → pan
//
// Transform state lives in a ref and is written straight to the DOM
// (translate3d + will-change) so wheel ticks don't go through React —
// keeps pans at 60fps on dense canvases.
// ─────────────────────────────────────────────────────────────
      function DCViewport({
                            children,
                            minScale = 0.1,
                            maxScale = 8,
                            style = {}
                          }) {
        const vpRef = React.useRef(null);
        const worldRef = React.useRef(null);
        const tf = React.useRef({
          x: 0,
          y: 0,
          scale: 1
        });
        // Persist viewport across reloads so the user lands back where they were
        // after an agent edit or browser refresh. The sandbox origin is already
        // per-project; pathname keeps multiple canvas files in one project apart.
        const tfKey = "dc-viewport:" + location.pathname;
        const saveT = React.useRef(0);
        const lastPostedScale = React.useRef();
        const apply = React.useCallback(() => {
          const {
            x,
            y,
            scale
          } = tf.current;
          const el = worldRef.current;
          if (!el) return;
          el.style.transform = `translate3d(${x}px, ${y}px, 0) scale(${scale})`;
          // Exposed for zoom-invariant chrome (labels, buttons, TweaksPanel).
          el.style.setProperty("--dc-inv-zoom", String(1 / scale));
          // Keep the host toolbar's % readout in sync with the canvas scale. Pan
          // ticks leave scale unchanged — skip the cross-frame post for those.
          if (lastPostedScale.current !== scale) {
            lastPostedScale.current = scale;
            window.parent.postMessage({
              type: "__dc_zoom",
              scale
            }, "*");
          }
          clearTimeout(saveT.current);
          saveT.current = setTimeout(() => {
            try {
              localStorage.setItem(tfKey, JSON.stringify(tf.current));
            } catch {
            }
          }, 200);
        }, [tfKey]);
        React.useLayoutEffect(() => {
          const flush = () => {
            clearTimeout(saveT.current);
            try {
              localStorage.setItem(tfKey, JSON.stringify(tf.current));
            } catch {
            }
          };
          try {
            const s = JSON.parse(localStorage.getItem(tfKey) || "null");
            if (s && Number.isFinite(s.x) && Number.isFinite(s.y) && Number.isFinite(s.scale)) {
              tf.current = {
                x: s.x,
                y: s.y,
                scale: Math.min(maxScale, Math.max(minScale, s.scale))
              };
              apply();
            }
          } catch {
          }
          // Flush on pagehide and unmount so a reload within the 200ms debounce
          // window doesn't drop the last pan/zoom.
          window.addEventListener("pagehide", flush);
          return () => {
            window.removeEventListener("pagehide", flush);
            flush();
          };
        }, []);
        React.useEffect(() => {
          const vp = vpRef.current;
          if (!vp) return;
          const zoomAt = (cx, cy, factor) => {
            const r = vp.getBoundingClientRect();
            const px = cx - r.left,
                py = cy - r.top;
            const t = tf.current;
            const next = Math.min(maxScale, Math.max(minScale, t.scale * factor));
            const k = next / t.scale;
            // --dc-inv-zoom consumers (.dc-sectionhead's CSS zoom, each section's
            // marginBottom) reflow on every scale change, vertically shifting the
            // world layout — so a world point mathematically pinned under the cursor
            // drifts as you zoom (content creeps up on zoom-in, down on zoom-out).
            // Anchor the DOM element under the cursor instead: record its screen Y,
            // apply the transform + --dc-inv-zoom, then cancel whatever vertical
            // drift the reflow introduced so it stays put on screen.
            let marker = null,
                markerY0 = 0;
            if (k !== 1) {
              const hit = document.elementFromPoint(cx, cy);
              marker = hit && hit.closest ? hit.closest("[data-dc-slot],[data-dc-section]") : null;
              if (marker) markerY0 = marker.getBoundingClientRect().top;
            }
            // keep the world point under the cursor fixed
            t.x = px - (px - t.x) * k;
            t.y = py - (py - t.y) * k;
            t.scale = next;
            apply();
            if (marker) {
              // A pure zoom around (cx, cy) maps screen Y → cy + (Y - cy) * k. Any
              // departure after the --dc-inv-zoom reflow is the layout drift.
              const drift = marker.getBoundingClientRect().top - (cy + (markerY0 - cy) * k);
              if (Math.abs(drift) > 0.1) {
                t.y -= drift;
                apply();
              }
            }
          };

          // Mouse-wheel vs trackpad-scroll heuristic. A physical wheel sends
          // line-mode deltas (Firefox) or large integer pixel deltas with no X
          // component (Chrome/Safari, typically multiples of 100/120). Trackpad
          // two-finger scroll sends small/fractional pixel deltas, often with
          // non-zero deltaX. ctrlKey is set by the browser for trackpad pinch.
          const isMouseWheel = e => e.deltaMode !== 0 || e.deltaX === 0 && Number.isInteger(e.deltaY) && Math.abs(e.deltaY) >= 40;
          const onWheel = e => {
            e.preventDefault();
            if (isGesturing) return; // Safari: gesture* owns the pinch — discard concurrent wheels
            if ((e.ctrlKey || e.metaKey) && !isMouseWheel(e)) {
              // trackpad pinch, or ctrl/cmd + smooth-scroll mouse. Notched
              // wheels fall through to the fixed-step branch below.
              zoomAt(e.clientX, e.clientY, Math.exp(-e.deltaY * 0.01));
            } else if (isMouseWheel(e)) {
              // notched mouse wheel — fixed-ratio step per click
              zoomAt(e.clientX, e.clientY, Math.exp(-Math.sign(e.deltaY) * 0.18));
            } else {
              // trackpad two-finger scroll — pan
              tf.current.x -= e.deltaX;
              tf.current.y -= e.deltaY;
              apply();
            }
          };

          // Safari sends native gesture* events for trackpad pinch with a smooth
          // e.scale; preferring these over the ctrl+wheel fallback gives a much
          // better feel there. No-ops on other browsers. Safari also fires
          // ctrlKey wheel events during the same pinch — isGesturing makes
          // onWheel drop those entirely so they neither zoom nor pan.
          let gsBase = 1;
          let isGesturing = false;
          const onGestureStart = e => {
            e.preventDefault();
            isGesturing = true;
            gsBase = tf.current.scale;
          };
          const onGestureChange = e => {
            e.preventDefault();
            zoomAt(e.clientX, e.clientY, gsBase * e.scale / tf.current.scale);
          };
          const onGestureEnd = e => {
            e.preventDefault();
            isGesturing = false;
          };

          // Drag-pan: middle button anywhere, or primary button on canvas
          // background (anything that isn't an artboard or an inline editor).
          let drag = null;
          const onPointerDown = e => {
            const onBg = !e.target.closest("[data-dc-slot], .dc-editable");
            if (!(e.button === 1 || e.button === 0 && onBg)) return;
            e.preventDefault();
            vp.setPointerCapture(e.pointerId);
            drag = {
              id: e.pointerId,
              lx: e.clientX,
              ly: e.clientY
            };
            vp.style.cursor = "grabbing";
          };
          const onPointerMove = e => {
            if (!drag || e.pointerId !== drag.id) return;
            tf.current.x += e.clientX - drag.lx;
            tf.current.y += e.clientY - drag.ly;
            drag.lx = e.clientX;
            drag.ly = e.clientY;
            apply();
          };
          const onPointerUp = e => {
            if (!drag || e.pointerId !== drag.id) return;
            vp.releasePointerCapture(e.pointerId);
            drag = null;
            vp.style.cursor = "";
          };

          // Host-driven zoom (toolbar % menu). Zooms around viewport centre so the
          // visible midpoint stays fixed — matching the host's iframe-zoom feel.
          const onHostMsg = e => {
            const d = e.data;
            if (d && d.type === "__dc_set_zoom" && typeof d.scale === "number") {
              const r = vp.getBoundingClientRect();
              zoomAt(r.left + r.width / 2, r.top + r.height / 2, d.scale / tf.current.scale);
            } else if (d && d.type === "__dc_probe") {
              // Host's [readyGen] reset asks whether a canvas is present; it
              // fires on the iframe's native 'load', which for canvases with
              // images/fonts is after our mount-time announce, so re-announce.
              // Clear the pan-tick guard so apply() re-posts the current scale
              // even if it's unchanged — the host just reset dcScale to 1.
              window.parent.postMessage({
                type: "__dc_present"
              }, "*");
              lastPostedScale.current = undefined;
              apply();
            }
          };
          window.addEventListener("message", onHostMsg);
          // Announce canvas mode so the host toolbar proxies its % control here
          // instead of scaling the iframe element (which would just shrink the
          // viewport window of an infinite canvas). The apply() that follows emits
          // the initial __dc_zoom so the toolbar % is correct before first pinch.
          // lastPostedScale reset mirrors the __dc_probe handler: the layout
          // effect's restore-path apply() may already have posted the restored
          // scale (before __dc_present), so clear the guard to re-post it in order.
          window.parent.postMessage({
            type: "__dc_present"
          }, "*");
          lastPostedScale.current = undefined;
          apply();
          vp.addEventListener("wheel", onWheel, {
            passive: false
          });
          vp.addEventListener("gesturestart", onGestureStart, {
            passive: false
          });
          vp.addEventListener("gesturechange", onGestureChange, {
            passive: false
          });
          vp.addEventListener("gestureend", onGestureEnd, {
            passive: false
          });
          vp.addEventListener("pointerdown", onPointerDown);
          vp.addEventListener("pointermove", onPointerMove);
          vp.addEventListener("pointerup", onPointerUp);
          vp.addEventListener("pointercancel", onPointerUp);
          return () => {
            window.removeEventListener("message", onHostMsg);
            vp.removeEventListener("wheel", onWheel);
            vp.removeEventListener("gesturestart", onGestureStart);
            vp.removeEventListener("gesturechange", onGestureChange);
            vp.removeEventListener("gestureend", onGestureEnd);
            vp.removeEventListener("pointerdown", onPointerDown);
            vp.removeEventListener("pointermove", onPointerMove);
            vp.removeEventListener("pointerup", onPointerUp);
            vp.removeEventListener("pointercancel", onPointerUp);
          };
        }, [apply, minScale, maxScale]);
        const gridSvg = `url("data:image/svg+xml,%3Csvg width='120' height='120' xmlns='http://www.w3.org/2000/svg'%3E%3Cpath d='M120 0H0v120' fill='none' stroke='${encodeURIComponent(DC.grid)}' stroke-width='1'/%3E%3C/svg%3E")`;
        return /*#__PURE__*/React.createElement("div", {
          ref: vpRef,
          className: "design-canvas",
          style: {
            height: "100vh",
            width: "100vw",
            background: DC.bg,
            overflow: "hidden",
            overscrollBehavior: "none",
            touchAction: "none",
            position: "relative",
            fontFamily: DC.font,
            boxSizing: "border-box",
            ...style
          }
        }, /*#__PURE__*/React.createElement("div", {
          ref: worldRef,
          style: {
            position: "absolute",
            top: 0,
            left: 0,
            transformOrigin: "0 0",
            willChange: "transform",
            width: "max-content",
            minWidth: "100%",
            minHeight: "100%",
            padding: "60px 0 80px"
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            position: "absolute",
            inset: -6000,
            backgroundImage: gridSvg,
            backgroundSize: "120px 120px",
            pointerEvents: "none",
            zIndex: -1
          }
        }), children));
      }

// ─────────────────────────────────────────────────────────────
// DCSection — editable title + h-row of artboards in persisted order
// ─────────────────────────────────────────────────────────────
      function DCSection({
                           id,
                           title,
                           subtitle,
                           children,
                           gap = 48
                         }) {
        const ctx = React.useContext(DCCtx);
        const sid = id ?? title;
        const all = React.Children.toArray(dcFlatten(children));
        const artboards = all.filter(c => c && c.type === DCArtboard);
        const rest = all.filter(c => !(c && c.type === DCArtboard));
        const sec = ctx && sid && ctx.section(sid) || {};
        // Must match DesignCanvas's srcKey computation exactly (it filters falsy
        // IDs), or onDelete persists a srcKey that DesignCanvas never recognizes.
        const allIds = artboards.map(a => a.props.id ?? a.props.label).filter(Boolean);
        const srcKey = allIds.join("\x1f");
        const hidden = sec.srcKey === srcKey ? sec.hidden || [] : [];
        const srcOrder = allIds.filter(k => !hidden.includes(k));
        const order = React.useMemo(() => {
          const kept = (sec.order || []).filter(k => srcOrder.includes(k));
          return [...kept, ...srcOrder.filter(k => !kept.includes(k))];
        }, [sec.order, srcOrder.join("|")]);
        const byId = Object.fromEntries(artboards.map(a => [a.props.id ?? a.props.label, a]));

        // marginBottom counter-scales so the on-screen gap between sections stays
        // constant — otherwise at low zoom the (world-space) gap collapses while
        // the screen-constant sectionhead below it doesn't, and the title reads as
        // belonging to the section above. paddingBottom below is just enough for
        // the 24px artboard-header (abs-positioned above each card) plus ~8px, so
        // the title sits tight against its own row at every zoom.
        return /*#__PURE__*/React.createElement("div", {
          "data-dc-section": sid,
          style: {
            marginBottom: "calc(80px * var(--dc-inv-zoom, 1))",
            position: "relative"
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            padding: "0 60px"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "dc-sectionhead",
          style: {
            paddingBottom: 36
          }
        }, /*#__PURE__*/React.createElement(DCEditable, {
          tag: "div",
          value: sec.title ?? title,
          onChange: v => ctx && sid && ctx.patchSection(sid, {
            title: v
          }),
          style: {
            fontSize: 28,
            fontWeight: 600,
            color: DC.title,
            letterSpacing: -0.4,
            marginBottom: 6,
            display: "inline-block"
          }
        }), subtitle && /*#__PURE__*/React.createElement("div", {
          style: {
            fontSize: 16,
            color: DC.subtitle
          }
        }, subtitle))), /*#__PURE__*/React.createElement("div", {
          style: {
            display: "flex",
            gap,
            padding: "0 60px",
            alignItems: "flex-start",
            width: "max-content"
          }
        }, order.map(k => /*#__PURE__*/React.createElement(DCArtboardFrame, {
          key: k,
          sectionId: sid,
          artboard: byId[k],
          order: order,
          label: (sec.labels || {})[k] ?? byId[k].props.label,
          onRename: v => ctx && ctx.patchSection(sid, x => ({
            labels: {
              ...x.labels,
              [k]: v
            }
          })),
          onReorder: next => ctx && ctx.patchSection(sid, {
            order: next
          }),
          onDelete: () => ctx && ctx.patchSection(sid, x => ({
            hidden: [...(x.srcKey === srcKey ? x.hidden || [] : []), k],
            srcKey
          })),
          onFocus: () => ctx && ctx.setFocus(`${sid}/${k}`)
        }))), rest);
      }

// DCArtboard — marker; rendered by DCArtboardFrame via DCSection.
      function DCArtboard() {
        return null;
      }

// Per-artboard export (kind: 'png' | 'html'). Both paths share the same
// self-contained clone: computed styles baked in, @font-face / <img> /
// inline-style background-image urls inlined as data URIs. PNG wraps the
// clone in foreignObject→canvas at 3× the artboard's natural width×height
// (same pipeline the host uses for page captures); HTML wraps it in a
// minimal standalone document. Both are independent of viewport zoom.
      async function dcExport(node, w, h, name, kind) {
        try {
          await document.fonts.ready;
        } catch {
        }
        const toDataURL = url => fetch(url).then(r => r.blob()).then(b => new Promise(res => {
          const fr = new FileReader();
          fr.onload = () => res(fr.result);
          fr.onerror = () => res(url);
          fr.readAsDataURL(b);
        })).catch(() => url);

        // Collect @font-face rules. ss.cssRules throws SecurityError on
        // cross-origin sheets (e.g. fonts.googleapis.com) — in that case fetch
        // the CSS text directly (those endpoints send ACAO:*) and regex-extract
        // the blocks. @import and @media/@supports are walked so nested
        // @font-face rules aren't missed.
        const fontRules = [],
            pending = [],
            seen = new Set();
        const scrapeCss = href => {
          if (seen.has(href)) return;
          seen.add(href);
          pending.push(fetch(href).then(r => r.text()).then(css => {
            for (const m of css.match(/@font-face\s*{[^}]*}/g) || []) fontRules.push({
              css: m,
              base: href
            });
            for (const m of css.matchAll(/@import\s+(?:url\()?['"]?([^'")\s;]+)/g)) scrapeCss(new URL(m[1], href).href);
          }).catch(() => {
          }));
        };
        const walk = (rules, base) => {
          for (const r of rules) {
            if (r.type === CSSRule.FONT_FACE_RULE) fontRules.push({
              css: r.cssText,
              base
            }); else if (r.type === CSSRule.IMPORT_RULE && r.styleSheet) {
              const ibase = r.styleSheet.href || base;
              try {
                walk(r.styleSheet.cssRules, ibase);
              } catch {
                scrapeCss(ibase);
              }
            } else if (r.cssRules) walk(r.cssRules, base);
          }
        };
        for (const ss of document.styleSheets) {
          const base = ss.href || location.href;
          try {
            walk(ss.cssRules, base);
          } catch {
            if (ss.href) scrapeCss(ss.href);
          }
        }
        while (pending.length) await pending.shift();
        const fontCss = (await Promise.all(fontRules.map(async rule => {
          let out = rule.css,
              m;
          const re = /url\((['"]?)([^'")]+)\1\)/g;
          while (m = re.exec(rule.css)) {
            if (m[2].indexOf("data:") === 0) continue;
            let abs;
            try {
              abs = new URL(m[2], rule.base).href;
            } catch {
              continue;
            }
            out = out.split(m[0]).join("url(\"" + (await toDataURL(abs)) + "\")");
          }
          return out;
        }))).join("\n");
        const cloneStyled = src => {
          if (src.nodeType === 8 || src.nodeType === 1 && src.tagName === "SCRIPT") return document.createTextNode("");
          const dst = src.cloneNode(false);
          if (src.nodeType === 1) {
            const cs = getComputedStyle(src);
            let txt = "";
            for (let i = 0; i < cs.length; i++) txt += cs[i] + ":" + cs.getPropertyValue(cs[i]) + ";";
            dst.setAttribute("style", txt + "animation:none;transition:none;");
            if (src.tagName === "CANVAS") try {
              const im = document.createElement("img");
              im.src = src.toDataURL();
              im.setAttribute("style", txt);
              return im;
            } catch {
            }
          }
          for (let c = src.firstChild; c; c = c.nextSibling) dst.appendChild(cloneStyled(c));
          return dst;
        };
        const clone = cloneStyled(node);
        clone.setAttribute("xmlns", "http://www.w3.org/1999/xhtml");
        // Drop the card's own shadow/radius so the export is a flush w×h rect;
        // the artboard's own background (if any) is already in the computed style.
        clone.style.boxShadow = "none";
        clone.style.borderRadius = "0";
        const jobs = [];
        clone.querySelectorAll("img").forEach(el => {
          const s = el.getAttribute("src");
          if (s && s.indexOf("data:") !== 0) jobs.push(toDataURL(el.src).then(d => el.setAttribute("src", d)));
        });
        [clone, ...clone.querySelectorAll("*")].forEach(el => {
          const bg = el.style.backgroundImage;
          if (!bg) return;
          let m;
          const re = /url\(["']?([^"')]+)["']?\)/g;
          while (m = re.exec(bg)) {
            const tok = m[0],
                url = m[1];
            if (url.indexOf("data:") === 0) continue;
            jobs.push(toDataURL(url).then(d => {
              el.style.backgroundImage = el.style.backgroundImage.split(tok).join("url(\"" + d + "\")");
            }));
          }
        });
        await Promise.all(jobs);
        const xml = new XMLSerializer().serializeToString(clone);
        const save = (blob, ext) => {
          if (!blob) return;
          const a = document.createElement("a");
          a.href = URL.createObjectURL(blob);
          a.download = name + "." + ext;
          a.click();
          setTimeout(() => URL.revokeObjectURL(a.href), 1000);
        };
        if (kind === "html") {
          const html = "<!doctype html><html><head><meta charset=\"utf-8\"><title>" + name + "</title>" + (fontCss ? "<style>" + fontCss + "</style>" : "") + "</head><body style=\"margin:0\">" + xml + "</body></html>";
          return save(new Blob([html], {
            type: "text/html"
          }), "html");
        }

        // PNG: the SVG's own width/height must be the output resolution — an
        // <img>-loaded SVG rasterizes at its intrinsic size, so sizing it at 1×
        // and ctx.scale()-ing up would just upscale a 1× bitmap. viewBox maps the
        // w×h foreignObject onto the px·w × px·h SVG canvas so the browser renders
        // the HTML at full resolution.
        const px = 3;
        const svg = "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"" + w * px + "\" height=\"" + h * px + "\" viewBox=\"0 0 " + w + " " + h + "\"><foreignObject width=\"" + w + "\" height=\"" + h + "\">" + (fontCss ? "<style><![CDATA[" + fontCss + "]]></style>" : "") + xml + "</foreignObject></svg>";
        const img = new Image();
        await new Promise((res, rej) => {
          img.onload = res;
          img.onerror = () => rej(new Error("svg load failed"));
          img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
        });
        const cv = document.createElement("canvas");
        cv.width = w * px;
        cv.height = h * px;
        cv.getContext("2d").drawImage(img, 0, 0);
        cv.toBlob(blob => save(blob, "png"), "image/png");
      }

      function DCArtboardFrame({
                                 sectionId,
                                 artboard,
                                 label,
                                 order,
                                 onRename,
                                 onReorder,
                                 onFocus,
                                 onDelete
                               }) {
        const {
          id: rawId,
          label: rawLabel,
          width = 260,
          height = 480,
          children,
          style = {}
        } = artboard.props;
        const id = rawId ?? rawLabel;
        const ref = React.useRef(null);
        const cardRef = React.useRef(null);
        const menuRef = React.useRef(null);
        const [menuOpen, setMenuOpen] = React.useState(false);
        const [confirming, setConfirming] = React.useState(false);

        // ⋯ menu: close on any outside pointerdown. Two-click delete lives inside
        // the menu — first click arms the row, second commits; closing disarms.
        React.useEffect(() => {
          if (!menuOpen) {
            setConfirming(false);
            return;
          }
          const off = e => {
            if (!menuRef.current || !menuRef.current.contains(e.target)) setMenuOpen(false);
          };
          document.addEventListener("pointerdown", off, true);
          return () => document.removeEventListener("pointerdown", off, true);
        }, [menuOpen]);
        const doExport = kind => {
          setMenuOpen(false);
          if (!cardRef.current) return;
          const name = String(label || id || "artboard").replace(/[^\w\s.-]+/g, "_");
          dcExport(cardRef.current, width, height, name, kind).catch(e => console.error("[design-canvas] export failed:", e));
        };

        // Live drag-reorder: dragged card sticks to cursor; siblings slide into
        // their would-be slots in real time via transforms. DOM order only
        // changes on drop.
        const onGripDown = e => {
          e.preventDefault();
          e.stopPropagation();
          const me = ref.current;
          // translateX is applied in local (pre-scale) space but pointer deltas and
          // getBoundingClientRect().left are screen-space — divide by the viewport's
          // current scale so the dragged card tracks the cursor at any zoom level.
          const scale = me.getBoundingClientRect().width / me.offsetWidth || 1;
          const peers = Array.from(document.querySelectorAll(`[data-dc-section="${sectionId}"] [data-dc-slot]`));
          const homes = peers.map(el => ({
            el,
            id: el.dataset.dcSlot,
            x: el.getBoundingClientRect().left
          }));
          const slotXs = homes.map(h => h.x);
          const startIdx = order.indexOf(id);
          const startX = e.clientX;
          let liveOrder = order.slice();
          me.classList.add("dc-dragging");
          const layout = () => {
            for (const h of homes) {
              if (h.id === id) continue;
              const slot = liveOrder.indexOf(h.id);
              h.el.style.transform = `translateX(${(slotXs[slot] - h.x) / scale}px)`;
            }
          };
          const move = ev => {
            const dx = ev.clientX - startX;
            me.style.transform = `translateX(${dx / scale}px)`;
            const cur = homes[startIdx].x + dx;
            let nearest = 0,
                best = Infinity;
            for (let i = 0; i < slotXs.length; i++) {
              const d = Math.abs(slotXs[i] - cur);
              if (d < best) {
                best = d;
                nearest = i;
              }
            }
            if (liveOrder.indexOf(id) !== nearest) {
              liveOrder = order.filter(k => k !== id);
              liveOrder.splice(nearest, 0, id);
              layout();
            }
          };
          const up = () => {
            document.removeEventListener("pointermove", move);
            document.removeEventListener("pointerup", up);
            const finalSlot = liveOrder.indexOf(id);
            me.classList.remove("dc-dragging");
            me.style.transform = `translateX(${(slotXs[finalSlot] - homes[startIdx].x) / scale}px)`;
            // After the settle transition, kill transitions + clear transforms +
            // commit the reorder in the same frame so there's no visual snap-back.
            setTimeout(() => {
              for (const h of homes) {
                h.el.style.transition = "none";
                h.el.style.transform = "";
              }
              if (liveOrder.join("|") !== order.join("|")) onReorder(liveOrder);
              requestAnimationFrame(() => requestAnimationFrame(() => {
                for (const h of homes) h.el.style.transition = "";
              }));
            }, 180);
          };
          document.addEventListener("pointermove", move);
          document.addEventListener("pointerup", up);
        };
        return /*#__PURE__*/React.createElement("div", {
          ref: ref,
          "data-dc-slot": id,
          style: {
            position: "relative",
            flexShrink: 0
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "dc-header",
          "data-omelette-chrome": "",
          style: {
            color: DC.label
          },
          onPointerDown: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("div", {
          className: "dc-labelrow"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dc-grip",
          onPointerDown: onGripDown,
          title: "Drag to reorder"
        }, /*#__PURE__*/React.createElement("svg", {
          width: "9",
          height: "13",
          viewBox: "0 0 9 13",
          fill: "currentColor"
        }, /*#__PURE__*/React.createElement("circle", {
          cx: "2",
          cy: "2",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "7",
          cy: "2",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "2",
          cy: "6.5",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "7",
          cy: "6.5",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "2",
          cy: "11",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "7",
          cy: "11",
          r: "1.1"
        }))), /*#__PURE__*/React.createElement("div", {
          className: "dc-labeltext",
          onClick: onFocus,
          title: "Click to focus"
        }, /*#__PURE__*/React.createElement(DCEditable, {
          value: label,
          onChange: onRename,
          onClick: e => e.stopPropagation(),
          style: {
            fontSize: 15,
            fontWeight: 500,
            color: DC.label,
            lineHeight: 1
          }
        }))), /*#__PURE__*/React.createElement("div", {
          className: "dc-btns"
        }, /*#__PURE__*/React.createElement("div", {
          ref: menuRef,
          style: {
            position: "relative"
          }
        }, /*#__PURE__*/React.createElement("button", {
          className: "dc-kebab",
          title: "More",
          onClick: () => setMenuOpen(o => !o)
        }, /*#__PURE__*/React.createElement("svg", {
          width: "12",
          height: "12",
          viewBox: "0 0 12 12",
          fill: "currentColor"
        }, /*#__PURE__*/React.createElement("circle", {
          cx: "2.5",
          cy: "6",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "6",
          cy: "6",
          r: "1.1"
        }), /*#__PURE__*/React.createElement("circle", {
          cx: "9.5",
          cy: "6",
          r: "1.1"
        }))), menuOpen && /*#__PURE__*/React.createElement("div", {
          className: "dc-menu",
          onPointerDown: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("button", {
          onClick: () => doExport("png")
        }, "Download PNG"), /*#__PURE__*/React.createElement("button", {
          onClick: () => doExport("html")
        }, "Download HTML"), /*#__PURE__*/React.createElement("hr", null), /*#__PURE__*/React.createElement("button", {
          className: "dc-danger",
          onClick: () => {
            if (confirming) {
              setMenuOpen(false);
              onDelete();
            } else setConfirming(true);
          }
        }, confirming ? "Click again to delete" : "Delete"))), /*#__PURE__*/React.createElement("button", {
          className: "dc-expand",
          onClick: onFocus,
          title: "Focus"
        }, /*#__PURE__*/React.createElement("svg", {
          width: "12",
          height: "12",
          viewBox: "0 0 12 12",
          fill: "none",
          stroke: "currentColor",
          strokeWidth: "1.6",
          strokeLinecap: "round"
        }, /*#__PURE__*/React.createElement("path", {
          d: "M7 1h4v4M5 11H1V7M11 1L7.5 4.5M1 11l3.5-3.5"
        }))))), /*#__PURE__*/React.createElement("div", {
          ref: cardRef,
          className: "dc-card",
          style: {
            borderRadius: 2,
            boxShadow: "0 1px 3px rgba(0,0,0,.08),0 4px 16px rgba(0,0,0,.06)",
            overflow: "hidden",
            width,
            height,
            background: "#fff",
            ...style
          }
        }, children || /*#__PURE__*/React.createElement("div", {
          style: {
            height: "100%",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            color: "#bbb",
            fontSize: 13,
            fontFamily: DC.font
          }
        }, id)));
      }

// Inline rename — commits on blur or Enter.
      function DCEditable({
                            value,
                            onChange,
                            style,
                            tag = "span",
                            onClick
                          }) {
        const T = tag;
        return /*#__PURE__*/React.createElement(T, {
          className: "dc-editable",
          contentEditable: true,
          suppressContentEditableWarning: true,
          onClick: onClick,
          onPointerDown: e => e.stopPropagation(),
          onBlur: e => onChange && onChange(e.currentTarget.textContent),
          onKeyDown: e => {
            if (e.key === "Enter") {
              e.preventDefault();
              e.currentTarget.blur();
            }
          },
          style: style
        }, value);
      }

// ─────────────────────────────────────────────────────────────
// Focus mode — overlay one artboard; ←/→ within section, ↑/↓ across
// sections, Esc or backdrop click to exit.
// ─────────────────────────────────────────────────────────────
      function DCFocusOverlay({
                                entry,
                                sectionMeta,
                                sectionOrder
                              }) {
        const ctx = React.useContext(DCCtx);
        const {
          sectionId,
          artboard
        } = entry;
        const sec = ctx.section(sectionId);
        const meta = sectionMeta[sectionId];
        const peers = meta.slotIds;
        const aid = artboard.props.id ?? artboard.props.label;
        const idx = peers.indexOf(aid);
        const secIdx = sectionOrder.indexOf(sectionId);
        const go = d => {
          const n = peers[(idx + d + peers.length) % peers.length];
          if (n) ctx.setFocus(`${sectionId}/${n}`);
        };
        const goSection = d => {
          // Sections whose artboards are all deleted have slotIds:[] — step past
          // them to the next non-empty section so ↑/↓ doesn't dead-end.
          const n = sectionOrder.length;
          for (let i = 1; i < n; i++) {
            const ns = sectionOrder[((secIdx + d * i) % n + n) % n];
            const first = sectionMeta[ns] && sectionMeta[ns].slotIds[0];
            if (first) {
              ctx.setFocus(`${ns}/${first}`);
              return;
            }
          }
        };
        React.useEffect(() => {
          const k = e => {
            if (e.key === "ArrowLeft") {
              e.preventDefault();
              go(-1);
            }
            if (e.key === "ArrowRight") {
              e.preventDefault();
              go(1);
            }
            if (e.key === "ArrowUp") {
              e.preventDefault();
              goSection(-1);
            }
            if (e.key === "ArrowDown") {
              e.preventDefault();
              goSection(1);
            }
          };
          document.addEventListener("keydown", k);
          return () => document.removeEventListener("keydown", k);
        });
        const {
          width = 260,
          height = 480,
          children
        } = artboard.props;
        const [vp, setVp] = React.useState({
          w: window.innerWidth,
          h: window.innerHeight
        });
        React.useEffect(() => {
          const r = () => setVp({
            w: window.innerWidth,
            h: window.innerHeight
          });
          window.addEventListener("resize", r);
          return () => window.removeEventListener("resize", r);
        }, []);
        const scale = Math.max(0.1, Math.min((vp.w - 200) / width, (vp.h - 260) / height, 2));
        const [ddOpen, setDd] = React.useState(false);
        const Arrow = ({
                         dir,
                         onClick
                       }) => /*#__PURE__*/React.createElement("button", {
          onClick: e => {
            e.stopPropagation();
            onClick();
          },
          style: {
            position: "absolute",
            top: "50%",
            [dir]: 28,
            transform: "translateY(-50%)",
            border: "none",
            background: "rgba(255,255,255,.08)",
            color: "rgba(255,255,255,.9)",
            width: 44,
            height: 44,
            borderRadius: 22,
            fontSize: 18,
            cursor: "pointer",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            transition: "background .15s"
          },
          onMouseEnter: e => e.currentTarget.style.background = "rgba(255,255,255,.18)",
          onMouseLeave: e => e.currentTarget.style.background = "rgba(255,255,255,.08)"
        }, /*#__PURE__*/React.createElement("svg", {
          width: "18",
          height: "18",
          viewBox: "0 0 18 18",
          fill: "none",
          stroke: "currentColor",
          strokeWidth: "2",
          strokeLinecap: "round"
        }, /*#__PURE__*/React.createElement("path", {
          d: dir === "left" ? "M11 3L5 9l6 6" : "M7 3l6 6-6 6"
        })));

        // Portal to body so position:fixed is the real viewport regardless of any
        // transform on DesignCanvas's ancestors (including the canvas zoom itself).
        return ReactDOM.createPortal(/*#__PURE__*/React.createElement("div", {
          onClick: () => ctx.setFocus(null),
          onWheel: e => e.preventDefault(),
          style: {
            position: "fixed",
            inset: 0,
            zIndex: 100,
            background: "rgba(24,20,16,.6)",
            backdropFilter: "blur(14px)",
            fontFamily: DC.font,
            color: "#fff"
          }
        }, /*#__PURE__*/React.createElement("div", {
          onClick: e => e.stopPropagation(),
          style: {
            position: "absolute",
            top: 0,
            left: 0,
            right: 0,
            height: 72,
            display: "flex",
            alignItems: "flex-start",
            padding: "16px 20px 0",
            gap: 16
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            position: "relative"
          }
        }, /*#__PURE__*/React.createElement("button", {
          onClick: () => setDd(o => !o),
          style: {
            border: "none",
            background: "transparent",
            color: "#fff",
            cursor: "pointer",
            padding: "6px 8px",
            borderRadius: 6,
            textAlign: "left",
            fontFamily: "inherit"
          }
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            display: "flex",
            alignItems: "center",
            gap: 8
          }
        }, /*#__PURE__*/React.createElement("span", {
          style: {
            fontSize: 18,
            fontWeight: 600,
            letterSpacing: -0.3
          }
        }, meta.title), /*#__PURE__*/React.createElement("svg", {
          width: "11",
          height: "11",
          viewBox: "0 0 11 11",
          fill: "none",
          stroke: "currentColor",
          strokeWidth: "1.8",
          strokeLinecap: "round",
          style: {
            opacity: .7
          }
        }, /*#__PURE__*/React.createElement("path", {
          d: "M2 4l3.5 3.5L9 4"
        }))), meta.subtitle && /*#__PURE__*/React.createElement("span", {
          style: {
            display: "block",
            fontSize: 13,
            opacity: .6,
            fontWeight: 400,
            marginTop: 2
          }
        }, meta.subtitle)), ddOpen && /*#__PURE__*/React.createElement("div", {
          style: {
            position: "absolute",
            top: "100%",
            left: 0,
            marginTop: 4,
            background: "#2a251f",
            borderRadius: 8,
            boxShadow: "0 8px 32px rgba(0,0,0,.4)",
            padding: 4,
            minWidth: 200,
            zIndex: 10
          }
        }, sectionOrder.filter(sid => sectionMeta[sid].slotIds.length).map(sid => /*#__PURE__*/React.createElement("button", {
          key: sid,
          onClick: () => {
            setDd(false);
            const f = sectionMeta[sid].slotIds[0];
            if (f) ctx.setFocus(`${sid}/${f}`);
          },
          style: {
            display: "block",
            width: "100%",
            textAlign: "left",
            border: "none",
            cursor: "pointer",
            background: sid === sectionId ? "rgba(255,255,255,.1)" : "transparent",
            color: "#fff",
            padding: "8px 12px",
            borderRadius: 5,
            fontSize: 14,
            fontWeight: sid === sectionId ? 600 : 400,
            fontFamily: "inherit"
          }
        }, sectionMeta[sid].title)))), /*#__PURE__*/React.createElement("div", {
          style: {
            flex: 1
          }
        }), /*#__PURE__*/React.createElement("button", {
          onClick: () => ctx.setFocus(null),
          onMouseEnter: e => e.currentTarget.style.background = "rgba(255,255,255,.12)",
          onMouseLeave: e => e.currentTarget.style.background = "transparent",
          style: {
            border: "none",
            background: "transparent",
            color: "rgba(255,255,255,.7)",
            width: 32,
            height: 32,
            borderRadius: 16,
            fontSize: 20,
            cursor: "pointer",
            lineHeight: 1,
            transition: "background .12s"
          }
        }, "\xD7")), /*#__PURE__*/React.createElement("div", {
          style: {
            position: "absolute",
            top: 64,
            bottom: 56,
            left: 100,
            right: 100,
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            justifyContent: "center",
            gap: 16
          }
        }, /*#__PURE__*/React.createElement("div", {
          onClick: e => e.stopPropagation(),
          style: {
            width: width * scale,
            height: height * scale,
            position: "relative"
          }
        }, /*#__PURE__*/React.createElement("div", {
          style: {
            width,
            height,
            transform: `scale(${scale})`,
            transformOrigin: "top left",
            background: "#fff",
            borderRadius: 2,
            overflow: "hidden",
            boxShadow: "0 20px 80px rgba(0,0,0,.4)"
          }
        }, children || /*#__PURE__*/React.createElement("div", {
          style: {
            height: "100%",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            color: "#bbb"
          }
        }, aid))), /*#__PURE__*/React.createElement("div", {
          onClick: e => e.stopPropagation(),
          style: {
            fontSize: 14,
            fontWeight: 500,
            opacity: .85,
            textAlign: "center"
          }
        }, (sec.labels || {})[aid] ?? artboard.props.label, /*#__PURE__*/React.createElement("span", {
          style: {
            opacity: .5,
            marginLeft: 10,
            fontVariantNumeric: "tabular-nums"
          }
        }, idx + 1, " / ", peers.length))), /*#__PURE__*/React.createElement(Arrow, {
          dir: "left",
          onClick: () => go(-1)
        }), /*#__PURE__*/React.createElement(Arrow, {
          dir: "right",
          onClick: () => go(1)
        }), /*#__PURE__*/React.createElement("div", {
          onClick: e => e.stopPropagation(),
          style: {
            position: "absolute",
            bottom: 20,
            left: "50%",
            transform: "translateX(-50%)",
            display: "flex",
            gap: 8
          }
        }, peers.map((p, i) => /*#__PURE__*/React.createElement("button", {
          key: p,
          onClick: () => ctx.setFocus(`${sectionId}/${p}`),
          style: {
            border: "none",
            padding: 0,
            cursor: "pointer",
            width: 6,
            height: 6,
            borderRadius: 3,
            background: i === idx ? "#fff" : "rgba(255,255,255,.3)"
          }
        })))), document.body);
      }

// ─────────────────────────────────────────────────────────────
// Post-it — absolute-positioned sticky note
// ─────────────────────────────────────────────────────────────
      function DCPostIt({
                          children,
                          top,
                          left,
                          right,
                          bottom,
                          rotate = -2,
                          width = 180
                        }) {
        return /*#__PURE__*/React.createElement("div", {
          style: {
            position: "absolute",
            top,
            left,
            right,
            bottom,
            width,
            background: DC.postitBg,
            padding: "14px 16px",
            fontFamily: "\"Comic Sans MS\", \"Marker Felt\", \"Segoe Print\", cursive",
            fontSize: 14,
            lineHeight: 1.4,
            color: DC.postitText,
            boxShadow: "0 2px 8px rgba(0,0,0,0.12), 0 1px 2px rgba(0,0,0,0.08)",
            transform: `rotate(${rotate}deg)`,
            zIndex: 5
          }
        }, children);
      }

      Object.assign(window, {
        DesignCanvas,
        DCSection,
        DCArtboard,
        DCPostIt
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "explorations/design-canvas.jsx", error: String((e && e.message) || e) });
  }

// explorations/drawer/DrawerExplorations.jsx
  try {
    (() => {
      /* Drawer UX exploration — four placements for the logs / terminal / inspect
   panel, hardcoded to one WorkloadDetail screen. Content views are the real
   kit components (LogsView / TerminalView / InspectView). */
      const {
        useState: _uS,
        useEffect: _uE,
        useRef: _uR,
        useCallback: _uC
      } = React;
      const VARIANTS = [{
        id: "side-push",
        label: "Side · push",
        axis: "x",
        mode: "push",
        desc: "Docks on the right and the page reflows beside it. Drag the edge to rebalance; goes full screen automatically when the page would drop under 480px wide (panel min 440px)."
      }, {
        id: "side-over",
        label: "Side · overlay",
        axis: "x",
        mode: "over",
        desc: "Slides over the page, no scrim, no blur. The page stays live behind it; drag the edge to reveal more."
      }, {
        id: "bottom-push",
        label: "Bottom · push",
        axis: "y",
        mode: "push",
        desc: "Rises from the bottom like an IDE terminal; the page keeps its full width above. Drag the top edge; goes full screen automatically when the page would drop under 240px tall."
      }, {
        id: "bottom-over",
        label: "Bottom · overlay",
        axis: "y",
        mode: "over",
        desc: "Rises over the lower part of the page, no scrim. Full-width terminal lines; drag the top edge."
      }];
      const DEFAULT_SIZE = {
        x: 640,
        y: 380
      };
      const MIN_SIZE = {
        x: 440,
        y: 200
      };
      const KEEP_VISIBLE = {
        x: 480,
        y: 240
      }; // how much of the page must stay usable; below MIN+KEEP the panel goes full screen

      function XDrawer({
                         panel,
                         data,
                         variant,
                         size,
                         onSize,
                         full,
                         onFull,
                         onClose,
                         probeMode,
                         boundsRef
                       }) {
        const [tab, setTab] = _uS(panel.mode || "logs");
        const [dragging, setDragging] = _uS(false);
        const autoFullRef = _uR(false);
        _uE(() => setTab(panel.mode || "logs"), [panel]);
        _uE(() => {
          const h = e => {
            if (e.key === "Escape") {
              full && !autoFullRef.current ? onFull(false) : onClose();
            }
          };
          window.addEventListener("keydown", h);
          return () => window.removeEventListener("keydown", h);
        }, [full, onClose, onFull]);
        const isX = variant.axis === "x";
        // Clamp to the live workspace so the page never drops below KEEP_VISIBLE.
        const [bounds, setBounds] = _uS({
          width: 1200,
          height: 800
        });
        _uE(() => {
          const el = boundsRef.current;
          if (!el) return;
          const upd = () => {
            const r = el.getBoundingClientRect();
            setBounds({
              width: r.width,
              height: r.height
            });
          };
          upd();
          const ro = new ResizeObserver(upd);
          ro.observe(el);
          return () => ro.disconnect();
        }, [boundsRef]);
        const room = isX ? bounds.width : bounds.height;
        const autoFull = room < MIN_SIZE[variant.axis] + KEEP_VISIBLE[variant.axis];
        const isFull = full || autoFull;
        autoFullRef.current = autoFull;
        const maxSize = Math.max(MIN_SIZE[variant.axis], room - KEEP_VISIBLE[variant.axis]);
        const applied = Math.round(Math.min(size, maxSize));
        const startDrag = e => {
          e.preventDefault();
          const start = {
            p: isX ? e.clientX : e.clientY,
            s: applied
          };
          const max = maxSize;
          setDragging(true);
          const move = ev => {
            const cur = isX ? ev.clientX : ev.clientY;
            onSize(Math.round(Math.min(max, Math.max(MIN_SIZE[variant.axis], start.s + (start.p - cur)))));
          };
          const up = () => {
            setDragging(false);
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", up);
          };
          window.addEventListener("pointermove", move);
          window.addEventListener("pointerup", up);
        };
        const style = isFull ? {} : isX ? {
          width: applied
        } : {
          height: applied
        };
        const cls = "xdrawer " + (isX ? "side" : "bottom") + " " + variant.mode + (isFull ? " full" : "") + (dragging ? " dragging" : "");
        const Tab = ({
                       id,
                       label
                     }) => /*#__PURE__*/React.createElement("button", {
          className: "tab" + (tab === id ? " active" : ""),
          onClick: () => setTab(id),
          style: {
            height: 32
          }
        }, label);
        return /*#__PURE__*/React.createElement("div", {
          className: cls,
          style: style,
          role: "dialog",
          "aria-label": panel.service.id + " panel"
        }, !isFull && /*#__PURE__*/React.createElement("div", {
          className: "xd-handle " + variant.axis,
          onPointerDown: startDrag,
          onDoubleClick: () => onSize(DEFAULT_SIZE[variant.axis]),
          title: "Drag to resize \xB7 double-click to reset"
        }, /*#__PURE__*/React.createElement("span", {
          className: "xd-grip"
        })), /*#__PURE__*/React.createElement("div", {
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
            gap: "var(--space-0-5)",
            alignItems: "center",
            flex: "none"
          }
        }, /*#__PURE__*/React.createElement(Tab, {
          id: "logs",
          label: "Logs"
        }), /*#__PURE__*/React.createElement(Tab, {
          id: "terminal",
          label: "Terminal"
        }), /*#__PURE__*/React.createElement(Tab, {
          id: "inspect",
          label: "Inspect"
        }), !isFull && /*#__PURE__*/React.createElement("span", {
          className: "xd-size"
        }, isX ? applied + "px wide" : applied + "px tall"), autoFull && /*#__PURE__*/React.createElement("span", {
          className: "xd-size",
          title: "Not enough room to show the page and the panel side by side"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "maximize-2",
          size: 12
        }), " auto full screen \u2014 window too small for split"), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: () => onFull(!full),
          disabled: autoFull,
          title: autoFull ? "Window too small for a split view" : full ? "Exit full screen" : "Full screen",
          "aria-label": isFull ? "Exit full screen" : "Full screen",
          "aria-pressed": isFull
        }, /*#__PURE__*/React.createElement(Icon, {
          name: isFull ? "minimize-2" : "maximize-2",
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
          data: data,
          probeMode: probeMode
        }) : /*#__PURE__*/React.createElement(InspectView, {
          service: panel.service,
          data: data
        }));
      }

      function XApp() {
        const [vid, setVid] = _uS("bottom-push");
        const variant = VARIANTS.find(v => v.id === vid);
        const [sizes, setSizes] = _uS({
          x: DEFAULT_SIZE.x,
          y: DEFAULT_SIZE.y
        });
        const [panel, setPanel] = _uS(null);
        const [full, setFull] = _uS(false);
        const [shellMode, setShellMode] = _uS("auto");
        const [theme, setTheme] = _uS("dark");
        const bodyRef = _uR(null);
        _uE(() => {
          document.documentElement.setAttribute("data-theme", theme);
        }, [theme]);
        const data = DL;
        const w = DL.workloads.find(x => x.id === "traefik");
        const open = mode => svc => {
          setPanel({
            service: svc,
            mode
          });
        };
        const close = _uC(() => {
          setPanel(null);
          setFull(false);
        }, []);
        const noop = () => {
        };
        const agentSummary = (() => {
          const a = DL.agents,
              by = s => a.filter(x => x.status === s).length;
          return [by("online") + " online", by("degraded") + " degraded", by("offline") + " offline"].join(" · ") + " of " + a.length;
        })();
        const drawer = panel && /*#__PURE__*/React.createElement(XDrawer, {
          key: vid,
          panel: panel,
          data: data,
          variant: variant,
          size: sizes[variant.axis],
          onSize: s => setSizes(p => ({
            ...p,
            [variant.axis]: s
          })),
          full: full,
          onFull: setFull,
          onClose: close,
          probeMode: shellMode,
          boundsRef: bodyRef
        });
        return /*#__PURE__*/React.createElement("div", {
          className: "xp"
        }, /*#__PURE__*/React.createElement("div", {
          className: "xp-bar"
        }, /*#__PURE__*/React.createElement("span", {
          className: "lbl"
        }, "Drawer"), /*#__PURE__*/React.createElement("div", {
          className: "xp-seg",
          role: "tablist"
        }, VARIANTS.map(v => /*#__PURE__*/React.createElement("button", {
          key: v.id,
          role: "tab",
          "aria-selected": vid === v.id,
          className: "tab" + (vid === v.id ? " active" : ""),
          style: {
            height: 30
          },
          onClick: () => {
            setVid(v.id);
            setFull(false);
          }
        }, v.label))), /*#__PURE__*/React.createElement("span", {
          className: "desc"
        }, variant.desc), /*#__PURE__*/React.createElement("span", {
          className: "hint"
        }, "terminal button opens it \xB7 esc closes \xB7 \u2922 full screen")), /*#__PURE__*/React.createElement("div", {
          className: "app"
        }, /*#__PURE__*/React.createElement(Sidebar, {
          view: "workload",
          onNav: noop,
          problemCount: 2,
          navOpen: false,
          onClose: noop,
          connLost: false,
          onToggleConn: noop,
          shellMode: shellMode,
          onSetShellMode: setShellMode
        }), /*#__PURE__*/React.createElement("div", {
          className: "main ws"
        }, /*#__PURE__*/React.createElement(Topbar, {
          connLost: false,
          agentOffline: false,
          theme: theme,
          onCycleTheme: () => setTheme(t => t === "dark" ? "light" : "dark"),
          onToggleConn: noop,
          onOpenPalette: noop,
          onNav: noop,
          onOpenNav: noop,
          showRefresh: !panel,
          refreshing: false,
          freshness: "just now",
          agentSummary: agentSummary,
          onRefreshData: noop
        }), /*#__PURE__*/React.createElement("div", {
          className: "ws-body " + (variant.axis === "x" ? "row" : "col"),
          ref: bodyRef
        }, /*#__PURE__*/React.createElement("main", {
          className: "content",
          id: "dl-main",
          role: "main"
        }, /*#__PURE__*/React.createElement(WorkloadDetail, {
          workload: w,
          data: data,
          onBack: noop,
          onRefresh: noop,
          onRestart: noop,
          onOpenLogs: open("logs"),
          onOpenTerminal: open("terminal"),
          onInspect: open("inspect"),
          onMore: noop,
          onForceRefresh: noop,
          onStop: noop,
          onCopy: noop,
          onOpenContainer: noop,
          onOpenTask: noop,
          onOpenNode: noop
        })), drawer))));
      }

      ReactDOM.createRoot(document.getElementById("root")).render(/*#__PURE__*/React.createElement(XApp, null));
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "explorations/drawer/DrawerExplorations.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/App.jsx
  try {
    (() => {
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
      const {
        useState,
        useEffect,
        useCallback,
        useRef
      } = React;

      function App() {
        const [theme, setTheme] = useState("system");
        const [reducedMotion, setReducedMotion] = useState(false);
        const [density, setDensity] = useState("comfortable");
        const [view, setView] = useState("dashboard");
        // Which Settings section a navigation lands on; a plain nav to Settings opens Appearance.
        const [settingsSection, setSettingsSection] = useState("appearance");
        const [selectedId, setSelectedId] = useState(null);
        const [selectedNodeId, setSelectedNodeId] = useState(null);
        const [selectedContainerId, setSelectedContainerId] = useState(null);
        const [workloads, setWorkloads] = useState(() => DL.workloads.map(w => ({
          ...w
        })));
        // Maintenance jobs are mutable app state: create / enable-disable / edit
        // schedule / delete are UI-managed runtime actions (never IaC authoring).
        const [maintJobs, setMaintJobs] = useState(() => DL.maintenance.map(m => ({
          ...m
        })));
        const [selectedJobId, setSelectedJobId] = useState(null);
        // Per-job inline run progress (states.md): idle → running → done → idle.
        const [jobRuns, setJobRuns] = useState({});
        const [dryRunJob, setDryRunJob] = useState(null); // job shown in the dry-run sheet
        const [jobEditor, setJobEditor] = useState(null); // { mode: "new"|"edit", category?, job? }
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
        const data = {
          ...DL,
          workloads,
          maintenance: maintJobs
        };
        const selectedWorkload = workloads.find(w => w.id === selectedId);
        const selectedNode = DL.nodes.find(n => n.id === selectedNodeId);
        const selectedContainer = DL.containers.find(c => c.id === selectedContainerId);
        const selectedJob = maintJobs.find(m => m.id === selectedJobId);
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
        // Density (Comfortable / Compact) — list surfaces consume the --density-*
        // tokens scoped under [data-density="compact"] (theming-and-i18n.md § Density).
        useEffect(() => {
          if (density === "compact") document.documentElement.setAttribute("data-density", "compact"); else document.documentElement.removeAttribute("data-density");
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
          const upd = w => {
            const scrollable = w.scrollWidth - w.clientWidth > 1;
            const atRight = w.scrollLeft + w.clientWidth >= w.scrollWidth - 1;
            w.classList.toggle("show-pin-shadow", scrollable && !atRight);
          };
          let wraps = [];
          // Re-queries the wraps each pass, so tables swapped in by an in-view tab
          // change (Resources) are picked up too, not just view changes.
          const scan = () => {
            wraps = [...root.querySelectorAll(".tbl-wrap")];
            wraps.forEach(w => {
              if (!w.__upd) {
                w.__upd = () => upd(w);
                w.addEventListener("scroll", w.__upd, {
                  passive: true
                });
              }
              upd(w);
            });
          };
          const raf = requestAnimationFrame(scan);
          window.addEventListener("resize", scan);
          return () => {
            cancelAnimationFrame(raf);
            window.removeEventListener("resize", scan);
            wraps.forEach(w => {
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
          port.addEventListener("scroll", upd, {
            passive: true
          });
          window.addEventListener("resize", upd);
          return () => {
            cancelAnimationFrame(raf);
            port.removeEventListener("scroll", upd);
            window.removeEventListener("resize", upd);
          };
        }, [view, loading, !!panel]);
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
        const nav = useCallback((v, section) => {
          setView(v);
          if (v === "settings") setSettingsSection(section || "appearance");
          setSelectedId(null);
          setSelectedNodeId(null);
          setSelectedContainerId(null);
          setSelectedJobId(null);
        }, []);
        const openWorkload = id => {
          setSelectedId(id);
          setView("workload");
        };
        const openNode = id => {
          setSelectedNodeId(id);
          setView("node");
        };
        const openContainer = id => {
          setSelectedContainerId(id);
          setView("container");
        };
        const openJob = id => {
          setSelectedJobId(id);
          setView("maintjob");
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
          diff: {
            ref: w.image,
            from: fmtDigest(w.running),
            to: fmtDigest(w.remote || w.declared)
          },
          willHappen: `Runhold pulls the new digest and performs a rolling restart of ${w.replicas[1]}/${w.replicas[1]} task(s).`,
          scope: SCOPE_RUNTIME,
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
          diff: {
            ref: w.image,
            from: fmtDigest(w.running || w.declared),
            to: fmtDigest(w.remote || w.running || w.declared)
          },
          willHappen: `Runhold pulls the latest digest and rolls ${w.replicas[1]}/${w.replicas[1]} task(s), overriding the policy for this run only.`,
          body: `<b>${w.id}</b> is governed by a policy that normally blocks automatic refresh. Forcing it overrides that policy <b>this one time</b>.`,
          note: "<b>This run only:</b> the standing policy is not changed — the next scheduled check behaves exactly as before.",
          scope: SCOPE_RUNTIME,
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
        const doStop = w => {
          const compose = w.type === "Compose";
          setConfirm({
            kind: "danger",
            icon: "square",
            preflight: true,
            title: `Stop ${w.id}?`,
            usedBy: `${w.replicas[1]} container(s) on ${w.nodes.join(", ")}`,
            protectedLabels: compose ? "com.docker.compose.project" : "—",
            lastSeen: w.lastAction && w.lastAction !== "—" ? w.lastAction : "running now",
            willHappen: compose ? "The backing container(s) are stopped. Compose / IaC may recreate them on the next apply." : "The standalone container is stopped. It is not removed and can be started again.",
            body: compose ? `Stopping <b>${w.id}</b> halts its container(s). <b>Compose / IaC may recreate</b> them later, but your declared definition is unchanged.` : `Stopping <b>${w.id}</b> halts the container. Nothing will reconcile it back — it is standalone.`,
            scope: SCOPE_RUNTIME,
            confirmLabel: "Stop",
            confirmIcon: "square",
            onConfirm: () => {
              setConfirm(null);
              pushToast({
                kind: "info",
                icon: "loader",
                title: `Stopping ${w.id}…`,
                msg: compose ? "Compose / IaC may recreate the container(s) on the next apply." : undefined
              });
            }
          });
        };

        // Restart-is-technically-an-update: keep the label "Restart" but spell it out.
        const doRestart = w => setConfirm({
          kind: "primary",
          icon: "rotate-cw",
          title: `Restart ${w.id}?`,
          body: `This will force a <b>rolling task recreation</b> using the existing service definition. It does not change the declared image, replicas, mounts, labels, or networks.`,
          scope: SCOPE_RUNTIME,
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
          icon: "trash-2",
          preflight: true,
          title: `Remove ${w.id}?`,
          usedBy: `${w.nodes.length} node(s) · ${w.replicas[1]} task(s)`,
          protectedLabels: w.type === "Swarm" ? "com.docker.stack.namespace" : "—",
          lastSeen: w.lastAction || "active now",
          willHappen: w.type === "Swarm" ? "The service is removed and its tasks stop. Swarm will not recreate a removed service — but your IaC may recreate it on the next apply." : "The container is removed. Compose/IaC may recreate it on the next apply.",
          body: `Removing <b>${w.id}</b> affects running state. Review what depends on it before continuing.`,
          scope: SCOPE_RUNTIME,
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

        /* ---- Maintenance jobs ---------------------------------------------------
     Run now: scans run immediately (monitor-only — nothing to confirm); digest
     refresh confirms (it rolls tasks); prune gets the danger preflight. The run
     itself is INLINE button progress (Run now → Running… → Done ✓), never a
     modal. Completion reports via toast + a View-in-activity affordance. */
        const startJobRun = m => {
          setJobRuns(r => ({
            ...r,
            [m.id]: "running"
          }));
          setTimeout(() => {
            setJobRuns(r => ({
              ...r,
              [m.id]: "done"
            }));
            const t = m.runToast || {
              kind: "ok",
              icon: "circle-check",
              title: m.name + " finished"
            };
            pushToast({
              ...t,
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
            setTimeout(() => setJobRuns(r => ({
              ...r,
              [m.id]: "idle"
            })), 3000);
          }, 2400);
        };
        const doRunJob = m => {
          if (m.category === "scan") {
            startJobRun(m);
            return;
          } // monitor-only — nothing mutates
          if (m.category === "prune") {
            setConfirm({
              kind: "danger",
              icon: "trash-2",
              preflight: true,
              title: `Run “${m.name}” now?`,
              usedBy: m.scope,
              protectedLabels: "running containers, named volumes, tagged images",
              lastSeen: "scheduled " + m.next,
              willHappen: "Stopped containers, dangling images, and build cache matching the policy are deleted on every reachable node. Deletion is permanent — this cannot be undone.",
              body: `Prune deletes runtime objects per the job policy (<b>until=${m.policy && m.policy.until || "168h"}</b>, <b>volumes=${String(!!(m.policy && m.policy.volumes))}</b>). Run a dry run first to see exactly what would be deleted.`,
              scope: SCOPE_RUNTIME,
              confirmLabel: "Run prune",
              confirmIcon: "trash-2",
              onConfirm: () => {
                setConfirm(null);
                startJobRun(m);
              }
            });
            return;
          }
          setConfirm({
            kind: "primary",
            icon: "play",
            title: `Run “${m.name}” now?`,
            body: `Checks ${m.scope.toLowerCase()} and refreshes any whose declared reference resolves to a new digest — a <b>same-reference refresh</b>, never a version upgrade. Affected tasks are rolled.`,
            note: "Pinned and monitor-only workloads are skipped.",
            scope: SCOPE_RUNTIME,
            confirmLabel: "Run now",
            confirmIcon: "play",
            onConfirm: () => {
              setConfirm(null);
              startJobRun(m);
            }
          });
        };
        const doDryRun = m => {
          if (m.dryRun) setDryRunJob(m);
        };
        const doToggleJob = m => {
          const enabling = !m.enabled;
          setMaintJobs(arr => arr.map(x => x.id === m.id ? {
            ...x,
            enabled: enabling
          } : x));
          pushToast(enabling ? {
            kind: "ok",
            icon: "circle-check",
            title: `Enabled “${m.name}”`,
            msg: `Next run ${m.next}. Recorded in audit log.`
          } : {
            kind: "info",
            icon: "pause",
            title: `Disabled “${m.name}”`,
            msg: "Scheduled runs are paused — Run now still works. Recorded in audit log."
          });
        };
        const doEditSchedule = m => setJobEditor({
          mode: "edit",
          job: m
        });
        const doNewJob = category => setJobEditor({
          mode: "new",
          category
        });
        const doDeleteJob = m => setConfirm({
          kind: "danger",
          icon: "trash-2",
          title: `Delete job “${m.name}”?`,
          body: `The schedule is removed and future runs stop — <b>1 job</b> is deleted. This cannot be undone. Past runs and their audit entries are kept.`,
          scope: SCOPE_RUNHOLD,
          confirmLabel: "Delete job",
          confirmIcon: "trash-2",
          onConfirm: () => {
            setConfirm(null);
            setMaintJobs(arr => arr.filter(x => x.id !== m.id));
            nav("maintenance");
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Deleted “${m.name}”`,
              msg: "Run history remains in the audit log."
            });
          }
        });
        const createJob = draft => {
          const id = (draft.name || "job").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") + "-" + Math.random().toString(36).slice(2, 6);
          const job = {
            id,
            category: draft.category,
            name: draft.name,
            schedule: draft.schedule,
            scope: draft.scope,
            nodes: DL.nodes.map(n => n.id),
            enabled: true,
            next: "per schedule",
            nextAt: draft.schedule,
            source: "ui",
            createdBy: "you",
            created: "2026-06-03",
            policy: draft.policy,
            history: [],
            runToast: {
              kind: "ok",
              icon: "circle-check",
              title: draft.name + " finished",
              msg: "First run complete. Recorded in audit log."
            }
          };
          setMaintJobs(arr => [...arr, job]);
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
          setMaintJobs(arr => arr.map(x => x.id === m.id ? {
            ...x,
            ...patch,
            nextAt: patch.schedule,
            next: "per schedule"
          } : x));
          setJobEditor(null);
          pushToast({
            kind: "ok",
            icon: "circle-check",
            title: `Schedule updated for “${m.name}”`,
            msg: `${patch.schedule}. Applies from the next run. Recorded in audit log.`
          });
        };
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
          scope: SCOPE_RUNTIME,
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

        // Revoke an agent's credential (Settings → Agents). Withdraws trust only —
        // nothing on the host changes; re-enrolling the hostname reuses the record.
        const doRevokeAgent = (a, onDone) => setConfirm({
          kind: "danger",
          icon: "key-round",
          wide: true,
          title: "Revoke this agent's credential?",
          body: `<b>${a.hostname}</b> will no longer be able to connect to this controller.`,
          steps: ["The agent's session ends immediately and its token stops working. Logs, terminals and node-local actions on that host become unavailable.", "What the agent last reported stays listed but stops being updated, so it ages like any other agent that has gone away.", "<b>Nothing on the host is changed.</b> Its containers and services keep running exactly as declared; only the controller's trust in what it reports is withdrawn.", "Enrolling the same hostname again reuses this agent and issues a new token, so its history stays attached.", "The revocation is recorded in the audit log."],
          note: `<b>Node-scoped:</b> this revokes the credential held by <span class="mono">${a.hostname}</span> only. Other nodes' agents are unaffected.`,
          scope: SCOPE_RUNHOLD,
          confirmLabel: "Revoke credential",
          confirmIcon: "key-round",
          onConfirm: () => {
            setConfirm(null);
            onDone && onDone();
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Revoked credential for ${a.hostname}`,
              msg: "Recorded in audit log.",
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          }
        });

        // End a terminal session (Settings → Terminal). Runhold stops managing it and asks the node
        // agent to detach — Docker doesn't terminate an exec on detach, so never claim the process exited.
        const doEndSession = (t, onDone) => setConfirm({
          kind: "danger",
          icon: "log-out",
          wide: true,
          title: "End this terminal session?",
          body: `Runhold stops managing <b>${t.owner}</b>'s session in <span class="mono">${t.container}</span> on <b>${t.node}</b> and asks its node agent to detach.`,
          steps: ["Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.", "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.", `The end is recorded in the audit log against you, and the session's own end is recorded against its owner, <b>${t.owner}</b>.`],
          note: `<b>Session-scoped:</b> this ends session <span class="mono">${t.id}</span> only. Other sessions on <span class="mono">${t.container}</span> are unaffected.`,
          scope: SCOPE_RUNHOLD,
          confirmLabel: "End session",
          confirmIcon: "log-out",
          onConfirm: () => {
            setConfirm(null);
            onDone && onDone();
            pushToast({
              kind: "ok",
              icon: "circle-check",
              title: `Ended session on ${t.container}`,
              msg: "Recorded in audit log.",
              actions: [{
                label: "View in activity",
                icon: "arrow-up-right",
                onClick: () => nav("activity")
              }]
            });
          }
        });
        const doPreflight = r => setConfirm({
          kind: "danger",
          icon: "trash-2",
          preflight: true,
          title: `Remove ${r.kind} “${r.name}”?`,
          usedBy: "no active consumers",
          protectedLabels: r.protected ? "runhold.prune.protect=true" : "—",
          lastSeen: "not in use",
          blocked: r.protected ? {
            reason: "protected by runhold.prune.protect=true",
            remedy: "Remove the label in your IaC, or override it for this removal as an admin."
          } : undefined,
          override: r.protected ? {
            label: `Override the protect label and remove “${r.name}”`,
            detail: "Admin only · recorded in the audit log as prune.protect_override"
          } : undefined,
          willHappen: `The ${r.kind} is deleted. This cannot be undone.`,
          body: `Removing the ${r.kind} <b>${r.name}</b>. Runhold verified it has no active consumers.`,
          scope: SCOPE_RUNTIME,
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
          msg: `<span class="mono">${w.id}</span> ${w.major[1]} was published. Runhold won’t upgrade — update your IaC to adopt it.`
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

        /* Resources actions — Inspect and Show consumers open the SAME panel as the
     workload actions, in resource mode (Consumers | Inspect). Both are read-only. */
        const openResource = (kind, obj, mode) => setPanel({
          resource: {
            kind: kind,
            obj: obj
          },
          mode: mode || "consumers"
        });

        /* ---- Container-level actions (ownership-aware) -------------------------
     Available actions, confirmation copy, and post-action expectation reflect
     what owns the container (actions-and-edge-cases.md § Ownership-aware).
     Swarm task actions are discouraged in favour of the service-level action;
     Compose actions carry a recreation hint; standalone applies directly. */
        const ownerOf = c => (c.owner || "").indexOf("Swarm") === 0 ? "Swarm" : (c.owner || "").indexOf("Compose") === 0 ? "Compose" : "Standalone";
        const recreateLine = c => {
          const o = ownerOf(c);
          return o === "Swarm" ? "Swarm will immediately reconcile the service and recreate this task." : o === "Compose" ? "Compose / IaC may recreate this container on the next apply." : "Nothing reconciles a standalone container — the action applies directly.";
        };
        const doContainerRestart = c => {
          const o = ownerOf(c);
          setConfirm({
            kind: "primary",
            icon: "rotate-cw",
            title: `Restart ${c.name || c.id}?`,
            body: o === "Swarm" ? `Swarm recreates the task to reconcile the service <b>${c.workload}</b>.` : o === "Compose" ? `This restarts the container directly. <b>Compose / IaC may recreate it</b> later, but your declared definition is unchanged.` : `This restarts the container directly. Nothing will reconcile it back — it is standalone.`,
            note: o === "Swarm" ? `<b>Usually not the right action.</b> Restart the service <b>${c.workload}</b> instead — it rolls every task in order.` : undefined,
            noteKind: "warn",
            scope: SCOPE_RUNTIME,
            confirmLabel: "Restart container",
            onConfirm: () => {
              setConfirm(null);
              pushToast({
                kind: "ok",
                icon: "circle-check",
                title: `Restarted ${c.name || c.id}`,
                msg: recreateLine(c),
                actions: [{
                  label: "View in activity",
                  icon: "arrow-up-right",
                  onClick: () => nav("activity")
                }]
              });
            }
          });
        };
        const doContainerStop = c => {
          const o = ownerOf(c);
          setConfirm({
            kind: "danger",
            icon: "square",
            preflight: true,
            title: `Stop ${c.name || c.id}?`,
            usedBy: `${c.workload} · node ${c.node}`,
            protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
            lastSeen: "running now",
            willHappen: o === "Swarm" ? "The task is stopped, then Swarm recreates it to keep the service at its desired replica count. Prefer a service-level action." : o === "Compose" ? "The container is stopped. Compose / IaC may recreate it on the next apply." : "The standalone container is stopped. It is not removed and can be started again.",
            body: o === "Swarm" ? `Stopping a task of <b>${c.workload}</b> halts this one container.` : `Stopping <b>${c.name || c.id}</b> halts the container.`,
            note: o === "Swarm" ? `<b>Discouraged.</b> Swarm recreates the task immediately to keep <b>${c.workload}</b> at its desired replica count. Scale or stop the service instead.` : undefined,
            noteKind: "warn",
            scope: SCOPE_RUNTIME,
            confirmLabel: "Stop",
            confirmIcon: "square",
            onConfirm: () => {
              setConfirm(null);
              pushToast({
                kind: "info",
                icon: "loader",
                title: `Stopping ${c.name || c.id}…`,
                msg: recreateLine(c)
              });
            }
          });
        };
        const doContainerRemove = c => {
          const o = ownerOf(c);
          setConfirm({
            kind: "danger",
            icon: "trash-2",
            preflight: true,
            title: `Remove ${c.name || c.id}?`,
            usedBy: `${c.workload} · node ${c.node}`,
            protectedLabels: o === "Swarm" ? "com.docker.swarm.service.name" : o === "Compose" ? "com.docker.compose.project" : "—",
            lastSeen: c.state === "running" ? "running now" : c.finished || "stopped",
            willHappen: recreateLine(c),
            body: o === "Swarm" ? `Removing <b>${c.name || c.id}</b> deletes this task's container.` : `Removing <b>${c.name || c.id}</b> deletes the container.`,
            note: o === "Swarm" ? `<b>Rarely useful.</b> Swarm recreates the task immediately. Remove the service from Workload Detail if you mean to stop it permanently.` : undefined,
            noteKind: "warn",
            scope: SCOPE_RUNTIME,
            confirmLabel: "Remove",
            confirmIcon: "trash-2",
            onConfirm: () => {
              setConfirm(null);
              pushToast({
                kind: "info",
                icon: "loader",
                title: `Removing ${c.name || c.id}…`,
                msg: recreateLine(c)
              });
            }
          });
        };

        // A Swarm task that failed before a container existed has no Container Detail —
        // open task inspect on the parent workload instead (workloads.md § Instances).
        const openTaskInspect = (w, t) => {
          if (!w) return;
          setPanel({
            service: w,
            mode: "inspect"
          });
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
          },
          mode
        });
        const openAgentLogs = n => nodePanel(n, "logs");
        const openNodeInspect = n => nodePanel(n, "inspect");
        const agentOffline = !!offlineNode;

        // Agent roll-up for the health-pill diagnostics dropdown. Counted from enrolled agents, not
        // nodes: an agent bound to no node still counts.
        const agentSummary = (() => {
          const a = DL.agents;
          const by = s => a.filter(x => x.status === s).length;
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
          onClose: () => setNavOpen(false),
          connLost: connLost,
          onToggleConn: () => setConnLost(v => !v),
          shellMode: shellMode,
          onSetShellMode: setShellMode
        }), /*#__PURE__*/React.createElement("div", {
          className: "main" + (panel ? " ws" : "")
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
          agentSummary: agentSummary,
          onRefreshData: refreshData
        }), connLost && /*#__PURE__*/React.createElement("div", {
          className: "conn-lost",
          role: "alert"
        }, /*#__PURE__*/React.createElement("span", {
          className: "x"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "cloud-off",
          size: 15
        })), /*#__PURE__*/React.createElement("span", null, "Lost connection to the controller. Reconnecting\u2026"), /*#__PURE__*/React.createElement(RetryCountdown, null), /*#__PURE__*/React.createElement("span", {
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
        }))), /*#__PURE__*/React.createElement("div", {
          className: "ws-body",
          ref: wsRef
        }, /*#__PURE__*/React.createElement("main", {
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
          onCopy: doCopy,
          onOpenContainer: openContainer,
          onOpenTask: openTaskInspect,
          onOpenNode: openNode
        }), view === "container" && selectedContainer && /*#__PURE__*/React.createElement(ContainerDetail, {
          container: selectedContainer,
          data: data,
          onBack: () => nav("containers"),
          onOpenWorkload: openWorkload,
          onOpenNode: openNode,
          onOpenContainer: openContainer,
          onOpenTask: openTaskInspect,
          onLogs: openLogs,
          onTerminal: openTerminal,
          onInspect: openInspect,
          onRestart: doContainerRestart,
          onStop: doContainerStop,
          onRemove: doContainerRemove,
          onCopy: doCopy
        }), view === "containers" && /*#__PURE__*/React.createElement(Containers, {
          data: data,
          onOpenContainer: openContainer,
          onOpenWorkload: openWorkload,
          onLogs: openLogs,
          onTerminal: openTerminal,
          onRestart: doContainerRestart
        }), view === "resources" && /*#__PURE__*/React.createElement(Resources, {
          data: data,
          onPreflight: doPreflight,
          onToast: pushToast,
          onNav: nav,
          onOpenResource: openResource
        }), view === "nodes" && /*#__PURE__*/React.createElement(Nodes, {
          data: data,
          onOpenNode: openNode,
          onInspect: openNodeInspect
        }), view === "node" && selectedNode && /*#__PURE__*/React.createElement(NodeDetail, {
          node: selectedNode,
          data: data,
          onBack: () => nav("nodes"),
          onRunPrune: doRunPrune,
          onViewContainers: () => nav("containers"),
          onOpenAgentLogs: openAgentLogs,
          onOpenWorkload: openWorkload,
          onInspect: openNodeInspect
        }), view === "maintenance" && /*#__PURE__*/React.createElement(Maintenance, {
          data: data,
          runStates: jobRuns,
          onOpenJob: openJob,
          onRunJob: doRunJob,
          onDryRun: doDryRun,
          onNewJob: doNewJob,
          onNav: nav
        }), view === "maintjob" && selectedJob && /*#__PURE__*/React.createElement(MaintenanceDetail, {
          job: selectedJob,
          data: data,
          runState: jobRuns[selectedJob.id] || "idle",
          onBack: () => nav("maintenance"),
          onRun: doRunJob,
          onDryRun: doDryRun,
          onToggleEnabled: doToggleJob,
          onEditSchedule: doEditSchedule,
          onDelete: doDeleteJob,
          onCopy: doCopy,
          onNav: nav,
          onOpenNode: openNode
        }), view === "activity" && /*#__PURE__*/React.createElement(Activity, {
          data: data,
          onOpenWorkload: openWorkload,
          onOpenNode: openNode,
          onOpenContainer: openContainer
        }), view === "settings" && /*#__PURE__*/React.createElement(Settings, {
          key: settingsSection,
          data: data,
          initialSection: settingsSection,
          theme: theme,
          onTheme: setTheme,
          reducedMotion: reducedMotion,
          onReducedMotion: setReducedMotion,
          density: density,
          onDensity: setDensity,
          onRevokeAgent: doRevokeAgent,
          onEndSession: doEndSession
        }))), panel && /*#__PURE__*/React.createElement(RuntimePanel, {
          panel: panel,
          data: data,
          onClose: () => setPanel(null),
          onOpenWorkload: w => openWorkload(w.id),
          probeMode: shellMode,
          boundsRef: wsRef
        }))), paletteOpen && /*#__PURE__*/React.createElement(CommandPalette, {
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
        }), dryRunJob && !confirm && /*#__PURE__*/React.createElement(DryRunSheet, {
          job: dryRunJob,
          data: data,
          onClose: () => setDryRunJob(null),
          onRunNow: () => {
            const j = dryRunJob;
            setDryRunJob(null);
            doRunJob(j);
          }
        }), jobEditor && !confirm && /*#__PURE__*/React.createElement(JobEditor, {
          mode: jobEditor.mode,
          category: jobEditor.category,
          job: jobEditor.job,
          onClose: () => setJobEditor(null),
          onCreate: createJob,
          onSave: patch => saveJobSchedule(jobEditor.job, patch)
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

// ui_kits/console/ContainerDetail.jsx
  try {
    (() => {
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

      /* Container Detail — the instance-level runtime/debug screen (containers.md §
   Container Detail). Single scrollable page that mirrors Workload Detail's
   structure one level down: a sticky identity + action band, ownership- and
   state-aware signals, then the full instance field set (identity · ownership ·
   node · runtime · timing · image · network · storage · process · limits ·
   metadata · logs support · siblings · activity).

   Product rules honoured: always links back to the parent workload when
   ownership can be derived; exposes sibling instances; actions are
   ownership-aware (Swarm task → discouraged, prefer service action; Compose →
   recreation hint; Standalone → direct); runtime actions disabled on an offline or
   degraded agent with read-only inventory still visible. */
      const {
        useState: _useStateC
      } = React;

      /* Build the panel target for a container so Logs / Terminal / Inspect open
   scoped to this single instance (replicas [1,1] → no task selector). */
      function containerDrawerTarget(c) {
        return {
          id: c.name || c.id,
          image: c.image,
          type: "Standalone",
          replicas: [1, 1],
          nodes: [c.node],
          logsAvailable: c.logsAvailable !== false,
          logDriver: c.logDriver,
          _container: c // real container → container-shaped Inspect
        };
      }

      function ContainerDetail({
                                 container: c,
                                 data,
                                 onBack,
                                 onOpenWorkload,
                                 onOpenNode,
                                 onOpenContainer,
                                 onOpenTask,
                                 onLogs,
                                 onTerminal,
                                 onInspect,
                                 onRestart,
                                 onStop,
                                 onRemove,
                                 onCopy
                               }) {
        const parent = data.workloads.find(w => w.id === c.workload);
        const owner = ownerType(c.owner); // Swarm | Compose | Standalone
        const node = data.nodes.find(n => n.id === c.node) || {
          agent: "online",
          lastSeen: "now",
          engine: c.engine
        };
        const offline = node.agent === "offline";
        const degraded = node.agent === "degraded";
        const blocked = offline || degraded;
        const blockedReason = offline ? "Agent offline" : "Docker daemon unreachable";
        const running = c.state === "running";
        const drawerTarget = containerDrawerTarget(c);

        // Sibling instances of the same parent workload (other containers + any Swarm
        // task that failed before a container existed).
        const siblings = [];
        data.containers.filter(x => x.workload === c.workload).forEach(x => siblings.push({
          id: x.id,
          label: x.name || x.id,
          state: x.state,
          node: x.node,
          kind: "container"
        }));
        if (owner === "Swarm" && data.tasks[c.workload]) {
          data.tasks[c.workload].filter(t => !t.containerId).forEach(t => siblings.push({
            id: t.slot,
            label: t.slot,
            state: t.state,
            node: t.node,
            kind: "task",
            containerId: null
          }));
        }
        const acts = data.activity.filter(a => a.target === c.workload || a.target === c.slot || c.name && a.target === c.name).slice(0, 5);

        // Ownership-aware action note (actions-and-edge-cases.md § Ownership-aware).
        const ownNote = owner === "Swarm" ? {
          v: "warn",
          icon: "git-branch",
          title: "Swarm-managed container.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Restart / stop / remove on a single task is usually ", /*#__PURE__*/React.createElement("b", null, "not"), " the right action \u2014 Swarm will recreate it to reconcile the service. Prefer the service-level action on the parent workload."),
          action: parent && /*#__PURE__*/React.createElement(ActionBtn, {
            icon: "boxes",
            label: "Open " + c.workload,
            onClick: () => onOpenWorkload(c.workload)
          })
        } : owner === "Compose" ? {
          v: "info",
          icon: "layers",
          title: "Compose-managed container.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Direct restart / stop / remove is acceptable, but Compose / IaC may recreate this container on the next apply. Your declared definition is untouched.")
        } : {
          v: "info",
          icon: "box",
          title: "Standalone container.",
          body: "No Swarm or Compose ownership metadata — actions apply directly to this container and nothing reconciles it back."
        };

        // State signals (most-urgent first).
        const signals = [];
        if (offline) signals.push({
          v: "warn",
          icon: "wifi-off",
          title: "This node’s agent is unreachable.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Last contact ", /*#__PURE__*/React.createElement("b", null, node.lastSeen), ". The runtime state below is last-known and may be stale \u2014 logs, terminal, restart, stop, and remove are unavailable until ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, c.node), " reconnects."),
          action: /*#__PURE__*/React.createElement(ActionBtn, {
            icon: "server",
            label: "Open node",
            onClick: () => onOpenNode(c.node)
          })
        }); else if (degraded) signals.push({
          v: "warn",
          icon: "plug-zap",
          title: "Agent cannot reach the Docker daemon on this node.",
          body: "The agent is connected, but its local Docker daemon is unreachable, so the runtime state below is last-known and may be stale. Logs, terminal, restart, stop, and remove are unavailable until the daemon is reachable again."
        });
        if (c.state === "failed" || c.state === "exited") signals.push({
          v: "danger",
          icon: "circle-x",
          title: "Container " + (c.state === "exited" ? "exited" : "failed") + ".",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, c.taskErr || "The container is no longer running.", c.exitCode != null && /*#__PURE__*/React.createElement(React.Fragment, null, " Exit code ", /*#__PURE__*/React.createElement("b", null, c.exitCode), "."), c.finished && /*#__PURE__*/React.createElement(React.Fragment, null, " Finished ", /*#__PURE__*/React.createElement("b", null, c.finished), "."), " Parent workload context and the timeline are below.")
        });
        if (c.state === "starting" || c.state === "created") signals.push({
          v: "info",
          icon: "loader",
          title: "Container is " + c.state + ".",
          body: "Logs, health, and terminal may not be available yet until it finishes starting."
        });
        if (c.desiredState && c.desiredState !== c.state && !(c.state === "running" && c.desiredState === "running")) signals.push({
          v: "info",
          icon: "git-compare-arrows",
          title: "Desired state differs from current.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Swarm wants this task ", /*#__PURE__*/React.createElement("b", null, c.desiredState), " but it is currently ", /*#__PURE__*/React.createElement("b", null, c.state), ". Reconciliation is in progress or blocked \u2014 check the parent service.")
        });
        if (c.noShell) signals.push({
          v: "info",
          icon: "terminal",
          title: "Distroless image — no interactive shell.",
          body: "Terminal cannot attach because the image ships no shell. This is expected, not a Runhold failure."
        });
        if (c.logsAvailable === false) signals.push({
          v: "warn",
          icon: "file-x",
          title: "Unsupported logging driver.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "The ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, c.logDriver), " driver doesn\u2019t expose logs to the Docker API. Opening Logs explains this rather than showing an empty stream.")
        });
        const backLabel = parent ? c.workload : "Containers";
        return /*#__PURE__*/React.createElement("div", {
          className: "detail-page"
        }, /*#__PURE__*/React.createElement("div", {
          className: "detail-band"
        }, /*#__PURE__*/React.createElement("div", {
          className: "crumbs"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => onBack(),
          style: {
            paddingLeft: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        }), "Containers"), parent && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
          className: "crumb-sep"
        }, "/"), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm crumb-parent",
          onClick: () => onOpenWorkload(c.workload)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "boxes",
          size: 14
        }), c.workload))), /*#__PURE__*/React.createElement("div", {
          className: "detail-head"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dh-main"
        }, /*#__PURE__*/React.createElement("h1", {
          className: "mono ctr-title"
        }, c.name || c.id, /*#__PURE__*/React.createElement("span", {
          className: "typechip lg"
        }, owner, owner === "Swarm" ? " task" : " container")), /*#__PURE__*/React.createElement("div", {
          className: "wl-substatus"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: c.state,
          pulse: running
        }), c.health && c.health !== "stale" && /*#__PURE__*/React.createElement("span", {
          className: "health-pill " + (c.health === "healthy" ? "ok" : c.health === "starting" ? "info" : "warn")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: c.health === "healthy" ? "heart-pulse" : "loader",
          size: 12
        }), c.health), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement(CopyableId, {
          value: c.fullId,
          short: c.shortId,
          onCopy: onCopy,
          what: "container ID"
        }), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("button", {
          className: "nodechip clickable",
          onClick: () => onOpenNode(c.node)
        }, c.node), /*#__PURE__*/React.createElement(AgentPill, {
          status: node.agent,
          pulse: node.agent === "online"
        }), (offline || c.health === "stale") && /*#__PURE__*/React.createElement(Stale, {
          since: node.lastSeen
        }))), /*#__PURE__*/React.createElement(DetailActionBar, {
          label: "Actions for " + (c.name || c.id)
        }, /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "scroll-text",
          label: "Logs",
          onClick: () => onLogs(drawerTarget),
          disabled: blocked,
          reason: blockedReason + " — log stream unavailable"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "terminal-square",
          label: "Terminal",
          onClick: () => onTerminal(drawerTarget),
          disabled: blocked || !running || c.noShell,
          reason: blocked ? blockedReason + " — terminal unavailable" : c.noShell ? "Distroless image — no shell to attach" : "Container is not running"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "rotate-cw",
          label: "Restart",
          onClick: () => onRestart(c),
          disabled: blocked,
          reason: blockedReason + " — runtime actions disabled"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "square",
          label: "Stop",
          onClick: () => onStop(c),
          disabled: blocked || !running,
          reason: blocked ? blockedReason + " — runtime actions disabled" : "Container is not running"
        }), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => onInspect(drawerTarget)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        }), "Inspect"), /*#__PURE__*/React.createElement(OverflowMenu, {
          label: "More actions for " + (c.name || c.id),
          btnClass: "btn secondary icon",
          items: [{
            icon: "copy",
            label: "Copy container ID",
            onClick: () => onCopy && onCopy(c.fullId, "container ID")
          }, parent && {
            icon: "boxes",
            label: "Open parent workload",
            onClick: () => onOpenWorkload(c.workload)
          }, {
            icon: "server",
            label: "Open node",
            onClick: () => onOpenNode(c.node)
          }, {
            divider: true
          }, {
            icon: "trash-2",
            label: "Remove container",
            danger: true,
            disabled: blocked,
            hint: blocked ? blockedReason + " — disabled" : undefined,
            onClick: () => onRemove(c)
          }]
        })))), /*#__PURE__*/React.createElement("div", {
          className: "signal-stack"
        }, /*#__PURE__*/React.createElement(Signal, {
          variant: ownNote.v,
          icon: ownNote.icon,
          title: ownNote.title,
          action: ownNote.action
        }, ownNote.body), signals.map((s, i) => /*#__PURE__*/React.createElement(Signal, {
          key: i,
          variant: s.v,
          icon: s.icon,
          title: s.title,
          action: s.action
        }, s.body))), /*#__PURE__*/React.createElement("div", {
          className: "wd-grid"
        }, /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "id-card",
          title: "Identity"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Name",
            v: c.name || c.id,
            mono: true
          }, {
            k: "Short ID",
            v: /*#__PURE__*/React.createElement(CopyableId, {
              value: c.fullId,
              short: c.shortId,
              onCopy: onCopy,
              what: "container ID"
            }),
            mono: true
          }, {
            k: "Full ID",
            v: /*#__PURE__*/React.createElement(CopyableId, {
              value: c.fullId,
              short: c.fullId.slice(0, 24) + "…",
              onCopy: onCopy,
              what: "full container ID"
            }),
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "git-branch",
          title: "Ownership / source"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Owner",
            v: /*#__PURE__*/React.createElement("span", {
              className: "typechip"
            }, owner)
          }, parent && {
            k: "Parent workload",
            v: /*#__PURE__*/React.createElement("button", {
              className: "link-btn",
              onClick: () => onOpenWorkload(c.workload)
            }, c.workload, /*#__PURE__*/React.createElement(Icon, {
              name: "arrow-up-right",
              size: 13
            }))
          }, owner === "Swarm" && {
            k: "Task ID",
            v: /*#__PURE__*/React.createElement(CopyableId, {
              value: c.taskId,
              onCopy: onCopy,
              what: "task ID"
            }),
            mono: true
          }, owner === "Swarm" && {
            k: "Slot",
            v: c.slot,
            mono: true
          }, owner === "Compose" && {
            k: "Compose project",
            v: c.composeProject,
            mono: true
          }, owner === "Compose" && {
            k: "Compose service",
            v: c.composeService,
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "server",
          title: "Node context"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Node",
            v: /*#__PURE__*/React.createElement("button", {
              className: "link-btn",
              onClick: () => onOpenNode(c.node)
            }, c.node, /*#__PURE__*/React.createElement(Icon, {
              name: "arrow-up-right",
              size: 13
            }))
          }, {
            k: "Agent",
            v: /*#__PURE__*/React.createElement(AgentPill, {
              status: node.agent,
              pulse: node.agent === "online"
            })
          }, {
            k: "Last contact",
            v: node.lastSeen,
            mono: true
          }, {
            k: "Docker engine",
            v: c.engine || node.engine,
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "activity",
          title: "Runtime status"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "State",
            v: /*#__PURE__*/React.createElement(StatusBadge, {
              status: c.state,
              pulse: running
            })
          }, {
            k: "Health",
            v: c.health || "—"
          }, {
            k: "Restart count",
            v: String(c.restartCount),
            mono: true
          }, owner === "Swarm" && {
            k: "Desired state",
            v: c.desiredState,
            mono: true
          }, owner === "Swarm" && {
            k: "Current state",
            v: c.state,
            mono: true
          }, c.exitCode != null && {
            k: "Exit code",
            v: String(c.exitCode),
            mono: true,
            muted: c.exitCode === 0
          }, c.taskErr && {
            k: "Task error",
            v: /*#__PURE__*/React.createElement("span", {
              className: "err-text mono"
            }, c.taskErr)
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "clock",
          title: "Timing"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Created",
            v: c.created,
            mono: true
          }, {
            k: "Started",
            v: c.started,
            mono: true
          }, {
            k: c.finished ? "Finished" : "Uptime",
            v: c.finished || c.since,
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "layers",
          title: "Image"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Reference",
            v: c.image,
            mono: true
          }, {
            k: "Image ID",
            v: c.imageId,
            mono: true
          }, {
            k: "Platform",
            v: c.platform,
            mono: true
          }]
        }), c.repoDigests && c.repoDigests.length > 0 && /*#__PURE__*/React.createElement("div", {
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Repo digests"), /*#__PURE__*/React.createElement("div", {
          className: "chiplist"
        }, c.repoDigests.map(d => /*#__PURE__*/React.createElement("span", {
          key: d,
          className: "speckip"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ck mono"
        }, d))))))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "network",
          title: "Network"
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Networks"), /*#__PURE__*/React.createElement(NetworksTable, {
          networks: c.networks
        }), c.exposedPorts && c.exposedPorts.length > 0 && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "section-title",
          style: {
            marginTop: "var(--space-3)"
          }
        }, "Exposed ports"), /*#__PURE__*/React.createElement("div", {
          className: "chiplist"
        }, c.exposedPorts.map(p => /*#__PURE__*/React.createElement("span", {
          key: p,
          className: "speckip"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ck mono"
        }, p))))), /*#__PURE__*/React.createElement("div", {
          className: "section-title",
          style: {
            marginTop: "var(--space-3)"
          }
        }, "Published bindings"), /*#__PURE__*/React.createElement(PortsTable, {
          ports: c.publishedPorts
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "hard-drive",
          title: "Storage"
        }, /*#__PURE__*/React.createElement(MountsTable, {
          mounts: c.mounts
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "square-terminal",
          title: "Process"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Entrypoint",
            v: c.entrypoint,
            mono: true
          }, {
            k: "Command",
            v: c.command,
            mono: true
          }, {
            k: "Working dir",
            v: c.workdir,
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "gauge",
          title: "Resource limits"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "CPU limit",
            v: c.cpuLimit,
            mono: true
          }, {
            k: "Memory limit",
            v: c.memLimit,
            mono: true
          }, {
            k: "CPU reservation",
            v: c.cpuReservation,
            mono: true
          }, {
            k: "Mem reservation",
            v: c.memReservation,
            mono: true
          }]
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "scroll-text",
          title: "Logs support"
        }, /*#__PURE__*/React.createElement(LogsSupport, {
          driver: c.logDriver,
          available: c.logsAvailable !== false,
          onOpenLogs: () => onLogs(drawerTarget),
          blocked: blocked
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "copy",
          title: "Sibling instances",
          count: siblings.length
        }, /*#__PURE__*/React.createElement(SiblingList, {
          siblings: siblings,
          currentId: c.id,
          onOpen: onOpenContainer,
          onOpenTask: s => onOpenTask && onOpenTask(parent, s)
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "tags",
          title: "Metadata"
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Labels"), /*#__PURE__*/React.createElement(ChipList, {
          items: c.labels,
          kind: "label",
          empty: "No labels."
        }), /*#__PURE__*/React.createElement("div", {
          className: "section-title",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, "Environment variables ", /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7 values redacted")), /*#__PURE__*/React.createElement(ChipList, {
          items: c.envNames,
          redacted: true,
          empty: "No environment variables."
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "history",
          title: "Recent activity"
        }, acts.length > 0 ? /*#__PURE__*/React.createElement("div", {
          className: "act-mini"
        }, acts.map((a, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          className: "am-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "am-dot " + (a.result === "ok" ? "ok" : a.result === "warn" ? "warn" : a.result === "fail" ? "danger" : "info")
        }), /*#__PURE__*/React.createElement("span", {
          className: "am-t mono"
        }, a.t.slice(11)), /*#__PURE__*/React.createElement("span", {
          className: "am-action mono"
        }, a.action), /*#__PURE__*/React.createElement("span", {
          className: "am-detail subtle"
        }, a.detail)))) : /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No container/task events or Runhold actions recorded for this instance yet.")))));
      }

      Object.assign(window, {
        ContainerDetail
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/ContainerDetail.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Dashboard.jsx
  try {
    (() => {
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

      /* Dashboard — exception-first (dashboard.md). Answers "what needs my attention?"
   A small inventory strip for orientation; everything else serves exceptions:
   Problems (clickable rows) → Available maintenance → Recent activity. */

      /* Compute the actionable problem set from runtime state. */
      function computeProblems(data) {
        const out = [];
        data.workloads.forEach(w => {
          const isJob = w.mode === "job" || w.mode === "replicated-job" || w.mode === "global-job";
          const hasDeficit = !isJob && w.replicas && w.replicas[1] > 0 && w.replicas[0] < w.replicas[1];
          const rollbackPhase = w.forensics && w.forensics.rollbackPhase;
          const hasActiveRollback = w.flags && w.flags.includes("rollback-detected") && (rollbackPhase === "started" || rollbackPhase === "paused");
          if (hasActiveRollback) {
            out.push({
              kind: "rollback-" + rollbackPhase,
              icon: "undo-2",
              sev: "danger",
              title: w.id,
              detail: "rollback " + rollbackPhase + (hasDeficit ? ` · ${w.replicas[0]}/${w.replicas[1]} replicas running` : ""),
              view: "workload",
              id: w.id
            });
            return;
          }
          if (hasDeficit) out.push({
            kind: "replica-deficit",
            icon: "circle-x",
            sev: "danger",
            title: w.id,
            detail: `${w.replicas[0]}/${w.replicas[1]} replicas running${w.health ? ` · ${w.health}` : ""}`,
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
        });
        // Degraded agents are their own row, after offline (offline means no transport at all). Read from
        // enrolled agents, not nodes: an agent that never bound to a node has no node row but is still a
        // problem, and it routes to Settings > Agents instead of a node page.
        (data.agents || []).forEach(a => {
          if (a.status === "degraded") out.push({
            kind: "agent-degraded",
            tag: "docker unreachable",
            icon: "plug-zap",
            sev: "warn",
            title: a.hostname,
            detail: "docker daemon unreachable" + (a.lastError ? ": " + a.lastError : ""),
            view: a.node ? "node" : "settings",
            id: a.node
          });
        });
        (data.resources?.images || []).forEach(image => {
          if (image.update === "registry-auth") out.push({
            kind: "registry-auth-failed",
            icon: "image-off",
            sev: "warn",
            title: image.ref,
            detail: "registry authentication failed",
            view: "images"
          });
        });
        (data.maintenance || []).forEach(job => {
          const run = job.history && job.history[0];
          if (job.category === "prune" && run && (run.outcome === "fail" || run.outcome === "warn")) {
            const failedTargets = (run.targets || []).filter(target => target.result === "fail").length;
            out.push({
              kind: "prune-failure",
              icon: "trash-2",
              sev: run.outcome === "fail" ? "danger" : "warn",
              title: job.id,
              detail: `prune ${run.outcome === "fail" ? "failed" : "partial"}` + (failedTargets ? ` · ${failedTargets} target${failedTargets === 1 ? "" : "s"} failed` : "") + ` · ${run.age || run.at}`,
              view: "maintenance"
            });
          }
        });
        return out;
      }

      /* Inventory tiles double as entry points: each one navigates to the list view
   that owns that resource. Agents have no page of their own; Settings > Agents is
   the one list with a row for every enrolled agent — including one that never
   bound to a node, which Nodes cannot show — so that tile lands there. */
      function InventoryStrip({
                                data,
                                onNav
                              }) {
        const running = data.containers.filter(c => c.state === "running").length;
        const total = data.containers.length;
        // Counted from enrolled agents, not nodes: an agent bound to no node still counts. Only online
        // counts as online: a degraded agent is connected but cannot reach Docker.
        const onlineAgents = data.agents.filter(a => a.status === "online").length;
        const items = [["Nodes", data.nodes.length, "server", "nodes", "View all nodes"], ["Workloads", data.workloads.length, "boxes", "workloads", "View all workloads"],
          // Exception-first: surface healthy/total, not a bare running count (review 2.4).
          ["Containers", running + " / " + total, "container", "containers", "View all containers"], ["Agents", onlineAgents + " / " + data.agents.length, "radio", "settings", "View all agents", "agents"]];
        return /*#__PURE__*/React.createElement("div", {
          className: "inv-strip",
          "aria-label": "Inventory"
        }, items.map(([k, v, ic, dest, hint, section]) => /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "inv-item",
          key: k,
          onClick: () => onNav(dest, section),
          "aria-label": k + ": " + v + " · " + hint,
          title: hint
        }, /*#__PURE__*/React.createElement("span", {
          className: "ik"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: ic,
          size: 13,
          className: "faint"
        }), k, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-right",
          size: 12,
          className: "inv-go"
        })), /*#__PURE__*/React.createElement("span", {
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
        const pruneJobs = (data.maintenance || []).filter(job => job.category === "prune" && job.enabled);
        const maintenanceCount = digestRefreshes.length + pruneJobs.length + majors.length;
        const go = p => p.view === "node" ? onOpenNode(p.id) : p.view === "settings" ? onNav("settings", "agents") : p.view === "images" ? onNav("resources") : p.view === "maintenance" ? onNav("maintenance") : onOpenWorkload(p.id);
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Dashboard"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "What needs your attention \xB7 last checked 4m ago"))), /*#__PURE__*/React.createElement(InventoryStrip, {
          data: data,
          onNav: onNav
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
          body: "No replica deficits, active rollbacks, offline or degraded agents, image failures, or failed maintenance runs."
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
        }, p.tag || p.kind.replace(/-/g, " ")), /*#__PURE__*/React.createElement(Icon, {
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
        }, "Available maintenance")), maintenanceCount === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "calendar-clock",
          title: "No maintenance opportunities right now.",
          body: "Digest refreshes and enabled prune previews will appear here."
        }) : /*#__PURE__*/React.createElement("div", {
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
        }, "Same reference, new digest \u2014 Runhold can apply this.")), /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          onClick: () => onRefresh(w)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 14
        }), "Refresh digest"))), pruneJobs.map(job => /*#__PURE__*/React.createElement("div", {
          key: job.id,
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
        }, job.id, " \xB7 Prune preview available"), /*#__PURE__*/React.createElement("span", {
          className: "dt"
        }, "Review configured targets and protected resources before running prune.")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => onNav("maintenance")
        }, "Preview & run prune", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 14
        })))), majors.map(w => /*#__PURE__*/React.createElement("div", {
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
        }, "Future informational signal: Runhold will not upgrade. Update your IaC to adopt.")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => onReleaseInfo ? onReleaseInfo(w) : onOpenWorkload(w.id)
        }, "How to adopt", /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-circle",
          size: 14
        })))))), /*#__PURE__*/React.createElement("section", {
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
   <Calendar> + <DatePicker> — Runhold design-system date components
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

// ui_kits/console/DetailParts.jsx
  try {
    (() => {
      /* DetailParts — shared building blocks for the Workload Detail and Container
   Detail screens (single-scroll, sectioned layout). These are the reusable
   components introduced by the detail redesign; both screens compose them so
   spec sections, state signals, and the canonical action bar read identically.

   Exports (window):
     <DetailActionBar>   sticky canonical action bar (safe actions + ⋯)
     <ActionBtn>         one action; disabled-with-reason tooltip variant
     <Section>           titled card section (icon · title · right slot · body)
     <KV>                label/value spec grid (values may be nodes)
     <CopyableId>        monospace id + copy affordance
     <Signal>            state-specific troubleshooting banner (4 variants)
     <PortsTable> <MountsTable> <NetworksTable>   compact spec tables
     <ChipList>          env-name / label chips (with redaction note)
     <LogsSupport>       logging-driver / API-read support block
     <SiblingList>       sibling-instance link row
     ownerType()         "Swarm" | "Compose" | "Standalone" from owner string */

      /* Canonical action bar. Common safe actions stay visible; destructive/rare
   actions live in the ⋯ menu and open the preflight (actions-and-edge-cases.md).
   Sticky so it stays reachable while the operator scrolls a long detail page. */
      function DetailActionBar({
                                 label,
                                 children
                               }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "detail-actionbar",
          role: "toolbar",
          "aria-label": label
        }, children);
      }

      /* One action button. `disabled` + `reason` renders the greyed button with a
   tooltip that explains why (agent offline, already current, policy…) — shown
   on hover AND keyboard focus, mirrored via aria-describedby (review 3.4). */
      function ActionBtn({
                           icon,
                           label,
                           onClick,
                           primary,
                           danger,
                           disabled,
                           reason,
                           tipSide
                         }) {
        const cls = "btn " + (primary ? "primary" : danger ? "danger" : "secondary");
        if (disabled) {
          return /*#__PURE__*/React.createElement(BlockedBtn, {
            className: cls,
            icon: icon,
            label: label,
            reason: reason,
            tipEnd: tipSide === "end"
          });
        }
        return /*#__PURE__*/React.createElement("button", {
          className: cls,
          onClick: onClick
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 15
        }), label);
      }

      /* Inline action progress (states.md): [Run now] → [Running…] → [Done ✓].
   Routine job/action progress is NEVER a modal; the button itself carries the
   state. The caller owns the state machine ("idle" | "running" | "done") and
   resets to idle after ~3s. Supports the disabled-with-reason tooltip like
   <ActionBtn>. Added by the Maintenance pass — the only DetailParts extension. */
      function ProgressBtn({
                             icon,
                             label,
                             runningLabel = "Running…",
                             doneLabel = "Done",
                             state = "idle",
                             onClick,
                             primary = true,
                             sm,
                             disabled,
                             reason
                           }) {
        const base = "btn " + (primary ? "primary" : "secondary") + (sm ? " sm" : "");
        const isz = sm ? 13 : 15;
        if (state === "running") {
          return /*#__PURE__*/React.createElement("button", {
            className: base + " is-running",
            disabled: true,
            "aria-live": "polite"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "loader",
            size: isz,
            className: "m-spin"
          }), runningLabel);
        }
        if (state === "done") {
          return /*#__PURE__*/React.createElement("button", {
            className: base + " is-done",
            disabled: true,
            "aria-live": "polite"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "check",
            size: isz
          }), doneLabel, " \u2713");
        }
        if (disabled) {
          return /*#__PURE__*/React.createElement(BlockedBtn, {
            className: base,
            icon: icon,
            iconSize: isz,
            label: label,
            reason: reason
          });
        }
        return /*#__PURE__*/React.createElement("button", {
          className: base,
          onClick: onClick
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: isz
        }), label);
      }

      /* Titled section — same card vocabulary as the rest of the console. */
      function Section({
                         icon,
                         title,
                         right,
                         children,
                         count,
                         pad = true,
                         className
                       }) {
        return /*#__PURE__*/React.createElement("section", {
          className: "card" + (className ? " " + className : ""),
          style: {
            overflow: "hidden"
          }
        }, title && /*#__PURE__*/React.createElement("div", {
          className: "card-h"
        }, icon && /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "t"
        }, title), count != null && /*#__PURE__*/React.createElement("span", {
          className: "faint mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, count), right && /*#__PURE__*/React.createElement("span", {
          className: "right"
        }, right)), pad ? /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, children) : children);
      }

      /* Spec grid — label : value. rows = [{ k, v, mono, full, copy }]. `v` may be a
   React node. `full` spans the value across both columns (long refs). Fields
   that are unknown ("—") render muted, never guessed. */
      function KV({
                    rows
                  }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "kv"
        }, rows.filter(Boolean).map((r, i) => /*#__PURE__*/React.createElement(React.Fragment, {
          key: i
        }, /*#__PURE__*/React.createElement("span", {
          className: "k"
        }, r.k), /*#__PURE__*/React.createElement("span", {
          className: "v" + (r.mono ? " mono" : "") + (r.v === "—" || r.muted ? " muted" : "")
        }, r.v == null || r.v === "" ? "—" : r.v))));
      }

      /* Copyable monospace identifier (container/service/task ID). */
      function CopyableId({
                            value,
                            short,
                            onCopy,
                            what
                          }) {
        if (!value || value === "—") return /*#__PURE__*/React.createElement("span", {
          className: "faint mono"
        }, "\u2014");
        return /*#__PURE__*/React.createElement("button", {
          className: "idline",
          onClick: () => onCopy && onCopy(value, what || "ID"),
          title: "Copy " + (what || "ID")
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, short || value), /*#__PURE__*/React.createElement(Icon, {
          name: "copy",
          size: 13
        }));
      }

      /* State-specific troubleshooting signal. Variants: danger / warn / info / ok.
   icon + title + body + optional action — color is never the only signal. */
      function Signal({
                        variant = "info",
                        icon,
                        title,
                        children,
                        action
                      }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "signal " + variant,
          role: variant === "danger" ? "alert" : "status"
        }, /*#__PURE__*/React.createElement("span", {
          className: "si"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: icon || (variant === "danger" ? "circle-x" : variant === "warn" ? "triangle-alert" : variant === "ok" ? "circle-check" : "info"),
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "body"
        }, title && /*#__PURE__*/React.createElement("div", {
          className: "st"
        }, title), children && /*#__PURE__*/React.createElement("div", {
          className: "sb"
        }, children)), action && /*#__PURE__*/React.createElement("div", {
          className: "sa"
        }, action));
      }

      function PortsTable({
                            ports
                          }) {
        if (!ports || ports.length === 0) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No published ports.");
        return /*#__PURE__*/React.createElement("table", {
          className: "spectbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Published"), /*#__PURE__*/React.createElement("th", null, "Target"), /*#__PURE__*/React.createElement("th", null, "Proto"))), /*#__PURE__*/React.createElement("tbody", null, ports.map((p, i) => /*#__PURE__*/React.createElement("tr", {
          key: i
        }, /*#__PURE__*/React.createElement("td", {
          className: "mono"
        }, p.published), /*#__PURE__*/React.createElement("td", {
          className: "mono"
        }, p.target), /*#__PURE__*/React.createElement("td", {
          className: "mono"
        }, p.proto)))));
      }

      function NetworksTable({
                               networks
                             }) {
        if (!networks || networks.length === 0) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No attached networks.");
        const hasIp = networks.some(n => n.ip);
        return /*#__PURE__*/React.createElement("table", {
          className: "spectbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Network"), hasIp && /*#__PURE__*/React.createElement("th", null, "IP"))), /*#__PURE__*/React.createElement("tbody", null, networks.map((n, i) => /*#__PURE__*/React.createElement("tr", {
          key: i
        }, /*#__PURE__*/React.createElement("td", {
          className: "mono"
        }, n.name || n), hasIp && /*#__PURE__*/React.createElement("td", {
          className: "mono"
        }, n.ip || "—")))));
      }

      function MountsTable({
                             mounts
                           }) {
        if (!mounts || mounts.length === 0) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No mounts.");
        return /*#__PURE__*/React.createElement("table", {
          className: "spectbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Type"), /*#__PURE__*/React.createElement("th", null, "Source"), /*#__PURE__*/React.createElement("th", null, "Destination"), /*#__PURE__*/React.createElement("th", null, "Mode"))), /*#__PURE__*/React.createElement("tbody", null, mounts.map((m, i) => /*#__PURE__*/React.createElement("tr", {
          key: i
        }, /*#__PURE__*/React.createElement("td", null, m.type), /*#__PURE__*/React.createElement("td", {
          className: "mono wrap"
        }, m.src), /*#__PURE__*/React.createElement("td", {
          className: "mono wrap"
        }, m.dest), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
          className: "rwflag " + (m.ro ? "ro" : "rw")
        }, m.ro ? "ro" : "rw"))))));
      }

      /* Chip list — environment-variable NAMES (values redacted) or label entries.
   Spec rule: env values and secret values are never shown. */
      function ChipList({
                          items,
                          redacted,
                          empty,
                          kind
                        }) {
        if (!items || (Array.isArray(items) ? items.length === 0 : Object.keys(items).length === 0)) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, empty || "None.");
        const entries = Array.isArray(items) ? items.map(x => [x, null]) : Object.entries(items);
        return /*#__PURE__*/React.createElement("div", {
          className: "chiplist"
        }, entries.map(([k, v], i) => /*#__PURE__*/React.createElement("span", {
          className: "speckip" + (kind === "label" ? " label" : ""),
          key: i
        }, /*#__PURE__*/React.createElement("span", {
          className: "ck"
        }, k), redacted ? /*#__PURE__*/React.createElement("span", {
          className: "cv redacted",
          title: "Value redacted by Runhold"
        }, "\u2022\u2022\u2022\u2022") : v != null && /*#__PURE__*/React.createElement("span", {
          className: "cv mono"
        }, v))));
      }

      /* Logging driver / API-read support. Renders a clear unsupported-driver state
   rather than implying logs simply don't exist (containers.md state handling). */
      function LogsSupport({
                             driver,
                             available,
                             onOpenLogs,
                             blocked
                           }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "logsupport" + (available ? " ok" : " warn")
        }, /*#__PURE__*/React.createElement("div", {
          className: "ls-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ls-k"
        }, "Logging driver"), /*#__PURE__*/React.createElement("span", {
          className: "ls-v mono"
        }, driver || "json-file")), /*#__PURE__*/React.createElement("div", {
          className: "ls-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ls-k"
        }, "Docker API log reads"), /*#__PURE__*/React.createElement("span", {
          className: "ls-v"
        }, available ? /*#__PURE__*/React.createElement("span", {
          className: "ls-yes"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 13
        }), "Supported") : /*#__PURE__*/React.createElement("span", {
          className: "ls-no"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-x",
          size: 13
        }), "Not supported by this driver"))), !available && /*#__PURE__*/React.createElement("div", {
          className: "ls-note"
        }, "The ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, driver), " driver doesn\u2019t expose container logs to the Docker API. Historical lines may be rotated or shipped elsewhere \u2014 switch the driver in your IaC to read logs here. This is not a Runhold failure."), available && onOpenLogs && /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "scroll-text",
          label: "Open logs",
          onClick: onOpenLogs,
          disabled: blocked,
          reason: "Agent offline \u2014 log stream unavailable"
        }));
      }

      /* Sibling instances — other containers/tasks of the same parent workload. */
      function SiblingList({
                             siblings,
                             currentId,
                             onOpen,
                             onOpenTask
                           }) {
        if (!siblings || siblings.length === 0) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "This is the only instance of its workload.");
        return /*#__PURE__*/React.createElement("div", {
          className: "sib-list"
        }, siblings.map(s => {
          const isCur = s.id === currentId;
          const failedPre = s.kind === "task" && !s.containerId;
          return /*#__PURE__*/React.createElement("button", {
            key: s.id,
            className: "sib" + (isCur ? " current" : ""),
            disabled: isCur,
            onClick: () => isCur ? null : failedPre ? onOpenTask && onOpenTask(s) : onOpen && onOpen(s.id),
            "aria-current": isCur ? "true" : undefined
          }, /*#__PURE__*/React.createElement(StatusBadge, {
            status: s.state
          }), /*#__PURE__*/React.createElement("span", {
            className: "sib-id mono"
          }, s.label || s.id), /*#__PURE__*/React.createElement("span", {
            className: "nodechip"
          }, s.node), isCur ? /*#__PURE__*/React.createElement("span", {
            className: "sib-tag"
          }, "this instance") : failedPre ? /*#__PURE__*/React.createElement("span", {
            className: "sib-go"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "file-json",
            size: 13
          }), "task") : /*#__PURE__*/React.createElement("span", {
            className: "sib-go"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "arrow-right",
            size: 13
          })));
        }));
      }

      function ownerType(owner) {
        if (!owner) return "Standalone";
        if (owner.indexOf("Swarm") === 0) return "Swarm";
        if (owner.indexOf("Compose") === 0) return "Compose";
        return "Standalone";
      }

      Object.assign(window, {
        DetailActionBar,
        ActionBtn,
        ProgressBtn,
        Section,
        KV,
        CopyableId,
        Signal,
        PortsTable,
        NetworksTable,
        MountsTable,
        ChipList,
        LogsSupport,
        SiblingList,
        ownerType
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/DetailParts.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/Maintenance.jsx
  try {
    (() => {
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
        },
        would: {
          icon: "circle-dashed",
          cls: "info",
          label: "Would change"
        }
      };

      function RunOutcome({
                            outcome,
                            label
                          }) {
        const o = RUN_OUTCOME[outcome] || RUN_OUTCOME.ok;
        return /*#__PURE__*/React.createElement("span", {
          className: "run-outcome " + o.cls
        }, /*#__PURE__*/React.createElement(Icon, {
          name: o.icon,
          size: 13
        }), label || o.label);
      }

      const MAINT_GROUPS = [{
        cat: "digest-refresh",
        title: "Image digest refresh jobs",
        icon: "git-compare",
        empty: "No digest refresh jobs configured. Create one to refresh workloads whose declared reference resolves to a new digest — same reference only, never a version upgrade."
      }, {
        cat: "scan",
        title: "Image scan / monitor-only jobs",
        icon: "scan-search",
        empty: "No scan jobs configured. Create one to check registries on a schedule and report what it finds — a scan never changes anything."
      }, {
        cat: "prune",
        title: "Prune jobs",
        icon: "trash-2",
        empty: "No prune jobs configured. Create one to reclaim disk from stopped containers, dangling images, and build cache. Running resources are never touched."
      }];
      const JOB_TYPE_LABEL = {
        "digest-refresh": "Digest refresh",
        scan: "Image scan",
        prune: "Prune"
      };
      const JOB_TYPE_ICON = {
        "digest-refresh": "git-compare",
        scan: "scan-search",
        prune: "trash-2"
      };

      /* Nodes this job targets whose agent is offline — drives the per-row marker and
   the detail signal. The job stays runnable while ANY targeted node is online;
   offline targets are skipped and reported, never silently hidden. */
      function offlineTargets(m, data) {
        const nodes = m.nodes || [];
        return data.nodes.filter(n => nodes.includes(n.id) && n.agent === "offline");
      }

      /* Per-target run results — Target · Node · Result · Detail, monospace.
   Used by the last-run section, expanded history rows, and the dry-run sheet. */
      function TargetResults({
                               rows,
                               more,
                               wouldLabel
                             }) {
        if ((!rows || rows.length === 0) && !more) return /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No per-target results recorded.");
        return /*#__PURE__*/React.createElement("div", {
          className: "tgt-wrap"
        }, /*#__PURE__*/React.createElement("table", {
          className: "tgt-tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Target"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "Result"), /*#__PURE__*/React.createElement("th", null, "Detail"))), /*#__PURE__*/React.createElement("tbody", null, (rows || []).map((r, i) => /*#__PURE__*/React.createElement("tr", {
          key: i
        }, /*#__PURE__*/React.createElement("td", {
          className: "mono tg"
        }, r.target), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
          className: "nodechip"
        }, r.node)), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement(RunOutcome, {
          outcome: r.result,
          label: r.result === "would" ? wouldLabel || "Would change" : undefined
        })), /*#__PURE__*/React.createElement("td", {
          className: "mono dt"
        }, r.detail))))), more && /*#__PURE__*/React.createElement("div", {
          className: "tgt-more mono"
        }, more));
      }

      function MaintRow({
                          m,
                          data,
                          runState,
                          onOpen,
                          onRun,
                          onDryRun
                        }) {
        const last = m.history && m.history[0];
        const o = last && (RUN_OUTCOME[last.outcome] || RUN_OUTCOME.ok);
        const offline = offlineTargets(m, data);
        const allOffline = (m.nodes || []).length > 0 && offline.length === (m.nodes || []).length;
        const open = () => onOpen(m.id);
        // Schedule state and last-run outcome stay distinct (review 9.1): the pill is
        // the schedule state; the result line is the run's terminal outcome.
        return /*#__PURE__*/React.createElement("div", {
          className: "maint-row rowlink",
          role: "button",
          tabIndex: 0,
          "aria-label": "Open job " + m.name,
          onClick: open,
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              open();
            }
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "mic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: JOB_TYPE_ICON[m.category] || "calendar-clock",
          size: 17
        })), /*#__PURE__*/React.createElement("div", {
          className: "m-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm"
        }, m.name), /*#__PURE__*/React.createElement("div", {
          className: "sc"
        }, m.cron && /*#__PURE__*/React.createElement("span", {
          className: "mono",
          title: "Cron expression — " + m.schedule
        }, m.cron, " \xB7 "), m.schedule, " \xB7 ", m.scope)), m.enabled ? /*#__PURE__*/React.createElement(Pill, {
          variant: "ok"
        }, "Enabled") : /*#__PURE__*/React.createElement(Pill, {
          variant: "neutral"
        }, "Disabled"), offline.length > 0 && /*#__PURE__*/React.createElement("span", {
          className: "m-off",
          title: offline.map(n => n.id).join(", ") + " unreachable — " + (allOffline ? "the job cannot run" : "offline targets are skipped and reported")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "wifi-off",
          size: 12
        }), offline.length, " ", offline.length === 1 ? "target" : "targets", " offline"), /*#__PURE__*/React.createElement("div", {
          className: "res",
          style: {
            flex: 1
          },
          title: last ? (RUN_OUTCOME[last.outcome] ? RUN_OUTCOME[last.outcome].label : last.outcome) + " · last run " + last.at + " · " + last.detail : undefined
        }, last ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(RunOutcome, {
          outcome: last.outcome
        }), /*#__PURE__*/React.createElement("span", {
          className: "res-dt"
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "last run ", last.at, " \xB7 "), last.detail)) : /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "No runs yet \u2014 first run ", m.next, ".")), /*#__PURE__*/React.createElement("div", {
          className: "next"
        }, m.enabled ? "next " + m.next : "paused"), /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + m.name,
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement(ProgressBtn, {
          icon: "play",
          label: "Run now",
          runningLabel: "Running\u2026",
          doneLabel: "Done",
          sm: true,
          state: runState,
          onClick: () => onRun(m),
          disabled: allOffline,
          reason: "All targeted agents are offline \u2014 nothing to run against"
        }), m.dryRun ? /*#__PURE__*/React.createElement("button", {
          className: "btn secondary sm",
          onClick: () => onDryRun(m)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "flask-conical",
          size: 13
        }), "Dry run") : /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "btn secondary sm",
          icon: "flask-conical",
          iconSize: 13,
          label: "Dry run",
          reason: "Monitor-only \u2014 every scan run is already non-mutating"
        })), /*#__PURE__*/React.createElement("span", {
          className: "m-chev",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 15
        })));
      }

      function Maintenance({
                             data,
                             runStates,
                             onOpenJob,
                             onRunJob,
                             onDryRun,
                             onNewJob,
                             onNav
                           }) {
        const runs = data.maintenanceRuns || [];
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Maintenance"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Scheduled image digest refresh, image scans, and prune \xB7 runtime-only, auditable jobs")), /*#__PURE__*/React.createElement("div", {
          className: "actions"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: () => onNewJob()
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "plus",
          size: 15
        }), "New job"))), MAINT_GROUPS.map(g => {
          const jobs = data.maintenance.filter(m => m.category === g.cat);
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
          }, g.title), jobs.length > 0 && /*#__PURE__*/React.createElement("span", {
            className: "faint mono",
            style: {
              fontSize: "var(--text-caption)"
            }
          }, jobs.length)), jobs.length === 0 ?
              /*#__PURE__*/
              /* Empty group — invites creating a job; Runhold never edits IaC. */
              React.createElement("div", {
                className: "maint-empty"
              }, /*#__PURE__*/React.createElement("span", {
                className: "me-ic"
              }, /*#__PURE__*/React.createElement(Icon, {
                name: g.icon,
                size: 16
              })), /*#__PURE__*/React.createElement("span", {
                className: "me-msg"
              }, g.empty), /*#__PURE__*/React.createElement("button", {
                className: "btn secondary sm",
                onClick: () => onNewJob(g.cat)
              }, /*#__PURE__*/React.createElement(Icon, {
                name: "plus",
                size: 13
              }), "New ", JOB_TYPE_LABEL[g.cat].toLowerCase(), " job")) : jobs.map(m => /*#__PURE__*/React.createElement(MaintRow, {
                key: m.id,
                m: m,
                data: data,
                runState: runStates[m.id] || "idle",
                onOpen: onOpenJob,
                onRun: onRunJob,
                onDryRun: onDryRun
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
        }, "Duration"), /*#__PURE__*/React.createElement("th", {
          "aria-label": "Links"
        }))), /*#__PURE__*/React.createElement("tbody", null, runs.map((rn, i) => /*#__PURE__*/React.createElement("tr", {
          key: i,
          className: rn.jobId ? "rowlink" : "",
          tabIndex: rn.jobId ? 0 : undefined,
          role: rn.jobId ? "button" : undefined,
          "aria-label": rn.jobId ? "Open job " + rn.job : undefined,
          onClick: rn.jobId ? () => onOpenJob(rn.jobId) : undefined,
          onKeyDown: rn.jobId ? e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenJob(rn.jobId);
            }
          } : undefined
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
        }, /*#__PURE__*/React.createElement(RunOutcome, {
          outcome: rn.outcome
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Detail",
          className: "subtle"
        }, rn.detail), /*#__PURE__*/React.createElement("td", {
          "data-label": "Duration",
          className: "num mono"
        }, rn.duration), /*#__PURE__*/React.createElement("td", {
          "data-label": "",
          className: "num",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("button", {
          className: "act-jump",
          title: "View audit entries in Activity",
          "aria-label": "View audit entries for this run of " + rn.job,
          onClick: () => onNav("activity")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-right",
          size: 13
        }))))))))));
      }

      Object.assign(window, {
        Maintenance,
        MaintRow,
        TargetResults,
        RunOutcome,
        RUN_OUTCOME,
        MAINT_GROUPS,
        JOB_TYPE_LABEL,
        JOB_TYPE_ICON,
        offlineTargets
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Maintenance.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/MaintenanceDetail.jsx
  try {
    (() => {
      /* MaintenanceDetail — the job-level detail page (maintenance.md § Job detail).
   Adopts the detail-redesign pattern (REDESIGN-NOTES.md): a single scrollable
   page — sticky identity + canonical action band, state signals most-urgent
   first, then grouped sections (Scope & targets · Schedule · Last run · Run
   history). Composes the shared DetailParts; per-target run results are
   monospace via <TargetResults>. */
      const {
        useState: _useStateMd
      } = React;

      /* Plain-language gloss for the prune policy keys — the raw key stays mono. */
      function PrunePolicyRows({
                                 policy
                               }) {
        return [{
          k: "Age filter",
          v: /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, "until=", policy.until), /*#__PURE__*/React.createElement("span", {
            className: "subtle"
          }, " \u2014 only objects unused for 7+ days"))
        }, {
          k: "Volumes",
          v: /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, "volumes=", String(policy.volumes)), /*#__PURE__*/React.createElement("span", {
            className: "subtle"
          }, " \u2014 named volumes are never pruned by this job"))
        }, {
          k: "Images",
          v: /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, "all_images=", String(policy.allImages)), /*#__PURE__*/React.createElement("span", {
            className: "subtle"
          }, " \u2014 dangling only; tagged images are kept"))
        }];
      }

      /* One run-history row — collapsed line, expandable to per-target results. */
      function RunHistoryRow({
                               run,
                               wouldLabel,
                               onNav
                             }) {
        const [open, setOpen] = _useStateMd(false);
        const hasTargets = run.targets && run.targets.length > 0 || run.more;
        return /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("tr", {
          className: hasTargets ? "rowlink rh-row" : "rh-row",
          tabIndex: hasTargets ? 0 : undefined,
          role: hasTargets ? "button" : undefined,
          "aria-expanded": hasTargets ? open : undefined,
          "aria-label": hasTargets ? (open ? "Collapse" : "Expand") + " per-target results for the run at " + run.at : undefined,
          onClick: hasTargets ? () => setOpen(v => !v) : undefined,
          onKeyDown: hasTargets ? e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              setOpen(v => !v);
            }
          } : undefined
        }, /*#__PURE__*/React.createElement("td", {
          "data-label": "When",
          className: "mono subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, run.at), /*#__PURE__*/React.createElement("td", {
          "data-label": "Trigger",
          className: "subtle"
        }, run.trigger), /*#__PURE__*/React.createElement("td", {
          "data-label": "Result"
        }, /*#__PURE__*/React.createElement(RunOutcome, {
          outcome: run.outcome
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Summary",
          className: "mono rh-sum"
        }, run.summary), /*#__PURE__*/React.createElement("td", {
          "data-label": "Duration",
          className: "num mono"
        }, run.duration), /*#__PURE__*/React.createElement("td", {
          "data-label": "",
          className: "num",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("span", {
          className: "rh-links"
        }, /*#__PURE__*/React.createElement("button", {
          className: "act-jump",
          title: "View audit entries in Activity",
          "aria-label": "View audit entries for the run at " + run.at,
          onClick: () => onNav("activity")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-right",
          size: 13
        })), hasTargets && /*#__PURE__*/React.createElement("span", {
          className: "rh-chev",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: open ? "chevron-up" : "chevron-down",
          size: 14
        }))))), open && hasTargets && /*#__PURE__*/React.createElement("tr", {
          className: "rh-expand"
        }, /*#__PURE__*/React.createElement("td", {
          colSpan: 6
        }, /*#__PURE__*/React.createElement(TargetResults, {
          rows: run.targets,
          more: run.more,
          wouldLabel: wouldLabel
        }))));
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
        const fileReason = "Configured by file " + (m.configSource || "") + " — UI editing disabled. The file is the source of truth.";
        const isScan = m.category === "scan";

        /* State signals, most-urgent first: failed run → registry auth → offline
     target → disabled schedule. Icon + title + body, never colour alone. */
        const signals = [];
        if (last && last.outcome === "fail") signals.push({
          v: "danger",
          icon: "circle-x",
          title: "Last run failed.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "The run at ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, last.at), " finished with failures \u2014 ", last.detail, ". Per-target results are in the last-run outcome below.")
        });
        if (m.registryAuth) signals.push({
          v: "danger",
          icon: "lock",
          title: "Registry authentication is failing.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Runhold can\u2019t authenticate to ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, m.registryAuth.registry), " (", m.registryAuth.error, "), so ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, m.registryAuth.target), " can\u2019t be checked or refreshed. Runs will keep reporting it as failed until the token is rotated in Settings \u2192 Registries.")
        });
        if (offline.length > 0) signals.push({
          v: "warn",
          icon: "wifi-off",
          title: allOffline ? "All targeted nodes are unreachable." : "A targeted node is unreachable.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, offline.map((n, i) => /*#__PURE__*/React.createElement(React.Fragment, {
            key: n.id
          }, i > 0 && ", ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, n.id), " \u2014 last contact ", n.lastSeen)), ". ", allOffline ? "The job has nothing to run against until an agent reconnects." : "Offline targets are skipped on the next run and reported in the run result — never silently hidden."),
          action: /*#__PURE__*/React.createElement(ActionBtn, {
            icon: "server",
            label: "View node",
            onClick: () => onOpenNode && onOpenNode(offline[0].id)
          })
        });
        if (!m.enabled) signals.push({
          v: "info",
          icon: "pause",
          title: "This job is disabled.",
          body: "Scheduled runs are paused. Run now and Dry run still work; enabling resumes the schedule."
        });
        const scopeRows = m.category === "prune" ? [{
          k: "Targets",
          v: m.scope
        }, {
          k: "Nodes",
          v: /*#__PURE__*/React.createElement("span", {
            className: "nodechips"
          }, (m.nodes || []).map(n => {
            const off = offline.some(o => o.id === n);
            return /*#__PURE__*/React.createElement("button", {
              key: n,
              className: "nodechip clickable",
              onClick: () => onOpenNode && onOpenNode(n)
            }, n, off && /*#__PURE__*/React.createElement(Icon, {
              name: "wifi-off",
              size: 11,
              style: {
                color: "var(--warn-fg)",
                marginLeft: 4
              }
            }));
          }))
        }, ...PrunePolicyRows({
          policy: m.policy || {
            until: "—",
            volumes: false,
            allImages: false
          }
        }), {
          k: "Never touched",
          v: "Running containers, named volumes, tagged images"
        }] : [{
          k: "Scope",
          v: m.scope
        }, {
          k: "Workloads",
          v: /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, "42 across ", (m.nodes || []).length, " nodes")
        }, {
          k: "Nodes",
          v: /*#__PURE__*/React.createElement("span", {
            className: "nodechips"
          }, (m.nodes || []).map(n => {
            const off = offline.some(o => o.id === n);
            return /*#__PURE__*/React.createElement("button", {
              key: n,
              className: "nodechip clickable",
              onClick: () => onOpenNode && onOpenNode(n)
            }, n, off && /*#__PURE__*/React.createElement(Icon, {
              name: "wifi-off",
              size: 11,
              style: {
                color: "var(--warn-fg)",
                marginLeft: 4
              }
            }));
          }))
        }, {
          k: "Policy exclusions",
          v: isScan ? "None — a scan only reads registries and reports" : "Pinned and monitor-only workloads are skipped (2 currently)"
        }, {
          k: isScan ? "What a run does" : "What a refresh is",
          v: isScan ? "Checks each declared reference against its registry and records what it finds. A scan never changes runtime state." : "Pulls the new digest for the same declared reference and rolls affected tasks. Never a version upgrade — majors are informational and adopted via IaC."
        }];
        const schedRows = [/* Cron + human form together — cron literacy varies across operators (§7.5). */
          {
            k: "Cadence",
            v: m.cron ? /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("span", {
              className: "mono"
            }, m.cron), /*#__PURE__*/React.createElement("span", {
              className: "subtle"
            }, " \u2014 ", m.schedule)) : m.schedule,
            mono: !m.cron
          }, {
            k: "Next run",
            v: m.enabled ? m.nextAt || m.next : "paused — job disabled",
            mono: m.enabled
          }, {
            k: "Overlap",
            v: "Skip if the previous run is still active"
          }, {
            k: "On failure",
            v: "Notify and record in Activity"
          }, {
            k: "Config source",
            v: fileManaged ? /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement(CopyableId, {
              value: m.configSource,
              onCopy: onCopy,
              what: "config path"
            }), /*#__PURE__*/React.createElement("span", {
              className: "subtle",
              style: {
                display: "block",
                marginTop: "var(--space-1)"
              }
            }, "UI editing disabled \u2014 this file is the source of truth.")) : /*#__PURE__*/React.createElement("span", null, "Created in Runhold", m.createdBy ? /*#__PURE__*/React.createElement("span", null, " by ", /*#__PURE__*/React.createElement("span", {
              className: "mono"
            }, m.createdBy)) : null, m.created ? /*#__PURE__*/React.createElement("span", {
              className: "mono"
            }, " \xB7 ", m.created) : null)
          }];
        return /*#__PURE__*/React.createElement("div", {
          className: "detail-page"
        }, /*#__PURE__*/React.createElement("div", {
          className: "detail-band"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: onBack,
          style: {
            marginBottom: "var(--space-2)",
            paddingLeft: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        }), "Maintenance"), /*#__PURE__*/React.createElement("div", {
          className: "detail-head"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dh-main"
        }, /*#__PURE__*/React.createElement("h1", null, m.name, /*#__PURE__*/React.createElement("span", {
          className: "typechip lg"
        }, JOB_TYPE_LABEL[m.category] || "Job")), /*#__PURE__*/React.createElement("div", {
          className: "wl-substatus"
        }, m.enabled ? /*#__PURE__*/React.createElement(Pill, {
          variant: "ok"
        }, "Enabled") : /*#__PURE__*/React.createElement(Pill, {
          variant: "neutral"
        }, "Disabled"), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, m.schedule), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, m.enabled ? "next " + m.next : "schedule paused"), last && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement(RunOutcome, {
          outcome: last.outcome
        }), /*#__PURE__*/React.createElement("span", {
          className: "faint mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, "last run ", last.at)))), /*#__PURE__*/React.createElement(DetailActionBar, {
          label: "Actions for " + m.name
        }, /*#__PURE__*/React.createElement(ProgressBtn, {
          icon: "play",
          label: "Run now",
          runningLabel: "Running\u2026",
          doneLabel: "Done",
          state: runState,
          onClick: () => onRun(m),
          disabled: allOffline,
          reason: "All targeted agents are offline \u2014 nothing to run against"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "flask-conical",
          label: "Dry run",
          onClick: () => onDryRun(m),
          disabled: isScan || allOffline,
          reason: isScan ? "Monitor-only — every scan run is already non-mutating" : "All targeted agents are offline — nothing to preview against"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: m.enabled ? "pause" : "play",
          label: m.enabled ? "Disable" : "Enable",
          onClick: () => onToggleEnabled(m),
          disabled: fileManaged,
          reason: fileReason
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "calendar-cog",
          label: "Edit schedule",
          onClick: () => onEditSchedule(m),
          disabled: fileManaged,
          reason: fileReason
        }), /*#__PURE__*/React.createElement(OverflowMenu, {
          label: "More actions for " + m.name,
          btnClass: "btn secondary icon",
          items: [{
            icon: "copy",
            label: "Copy job ID",
            onClick: () => onCopy && onCopy(m.id, "job ID")
          }, {
            divider: true
          }, {
            icon: "trash-2",
            label: "Delete job",
            danger: true,
            disabled: fileManaged,
            hint: fileManaged ? "Configured by file" : undefined,
            onClick: () => onDelete(m)
          }]
        })))), signals.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "signal-stack"
        }, signals.map((s, i) => /*#__PURE__*/React.createElement(Signal, {
          key: i,
          variant: s.v,
          icon: s.icon,
          title: s.title,
          action: s.action
        }, s.body))), /*#__PURE__*/React.createElement("div", {
          className: "wd-grid"
        }, /*#__PURE__*/React.createElement("div", {
          className: "col-8"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "crosshair",
          title: "Scope & targets"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: scopeRows
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "calendar-clock",
          title: "Schedule"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: schedRows
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-12"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "clipboard-check",
          title: "Last run outcome",
          right: last && /*#__PURE__*/React.createElement("span", {
            className: "lr-meta"
          }, /*#__PURE__*/React.createElement(RunOutcome, {
            outcome: last.outcome
          }), /*#__PURE__*/React.createElement("span", {
            className: "faint mono",
            style: {
              fontSize: "var(--text-caption)"
            }
          }, last.at, " \xB7 ", last.trigger, " \xB7 ", last.duration))
        }, last ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "lr-summary mono"
        }, last.summary), /*#__PURE__*/React.createElement(TargetResults, {
          rows: last.targets,
          more: last.more
        }), /*#__PURE__*/React.createElement("div", {
          className: "lr-foot"
        }, /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, "Every run writes audit entries with actor, target, and result."), /*#__PURE__*/React.createElement("button", {
          className: "dash-link",
          onClick: () => onNav("activity")
        }, "View audit entries", /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-right",
          size: 13
        })))) : /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "This job hasn\u2019t run yet. Run it now, or wait for the schedule (", m.next, ")."))), /*#__PURE__*/React.createElement("div", {
          className: "col-12"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "history",
          title: "Run history",
          count: (m.history || []).length,
          pad: false
        }, (m.history || []).length === 0 ? /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No runs recorded for this job.")) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap"
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl flip runhist-tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "When"), /*#__PURE__*/React.createElement("th", null, "Trigger"), /*#__PURE__*/React.createElement("th", null, "Result"), /*#__PURE__*/React.createElement("th", null, "Summary"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Duration"), /*#__PURE__*/React.createElement("th", {
          "aria-label": "Links"
        }))), /*#__PURE__*/React.createElement("tbody", null, m.history.slice(histPage * HIST_PAGE, histPage * HIST_PAGE + HIST_PAGE).map((run, i) => /*#__PURE__*/React.createElement(RunHistoryRow, {
          key: histPage * HIST_PAGE + i,
          run: run,
          onNav: onNav,
          wouldLabel: m.dryRun && m.dryRun.wouldLabel
        }))))), m.history.length > HIST_PAGE && /*#__PURE__*/React.createElement(Pager, {
          page: histPage,
          pageSize: HIST_PAGE,
          total: m.history.length,
          onPage: setHistPage
        }))))));
      }

      Object.assign(window, {
        MaintenanceDetail
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/MaintenanceDetail.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/MaintenanceOverlays.jsx
  try {
    (() => {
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
      const {
        useState: _useStateMo,
        useEffect: _useEffectMo
      } = React;

      function DryRunSheet({
                             job,
                             data,
                             onClose,
                             onRunNow
                           }) {
        // Brief simulated check so the sheet reads as "computed against live state",
        // then the result. Esc closes (panels-and-overlays.md).
        const [phase, setPhase] = _useStateMo("running");
        _useEffectMo(() => {
          const t = setTimeout(() => setPhase("done"), 900);
          const h = e => {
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
        return /*#__PURE__*/React.createElement("div", {
          className: "modal-wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onClose
        }), /*#__PURE__*/React.createElement("div", {
          className: "modal dryrun",
          role: "dialog",
          "aria-modal": "true",
          "aria-label": "Dry run — " + job.name
        }, /*#__PURE__*/React.createElement("div", {
          className: "dr-head"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dr-ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "flask-conical",
          size: 18
        })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "mt"
        }, "Dry run \u2014 ", job.name), /*#__PURE__*/React.createElement("div", {
          className: "dr-sub"
        }, "Preview only \xB7 nothing has run \xB7 nothing will change until you confirm")), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: onClose,
          "aria-label": "Close",
          style: {
            marginLeft: "auto"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 16
        }))), phase === "running" ? /*#__PURE__*/React.createElement("div", {
          className: "dr-running",
          role: "status"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dr-bar",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "Computing against live runtime state \xB7 ", (job.nodes || []).length, " nodes", offline.length > 0 ? /*#__PURE__*/React.createElement("span", null, " \xB7 ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, offline.map(n => n.id).join(", ")), " unreachable") : null, "\u2026")) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "dr-blast",
          role: "status"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dr-blast-ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "crosshair",
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "dr-blast-t"
        }, dr.summary)), job.policy && /*#__PURE__*/React.createElement("div", {
          className: "dr-policy"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "funnel",
          size: 13
        }), "Policy: only objects unused \u2265 ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, job.policy.until), " \xB7 named volumes ", job.policy.volumes ? "included" : "excluded", " \xB7 ", job.policy.allImages ? "all unused images" : "dangling images only"), /*#__PURE__*/React.createElement("div", {
          className: "dr-body"
        }, /*#__PURE__*/React.createElement(TargetResults, {
          rows: dr.rows,
          more: dr.more,
          wouldLabel: dr.wouldLabel
        }), dr.notes && /*#__PURE__*/React.createElement("ul", {
          className: "dr-notes"
        }, dr.notes.map((n, i) => /*#__PURE__*/React.createElement("li", {
          key: i
        }, /*#__PURE__*/React.createElement(Icon, {
          name: /IaC/.test(n) ? "shield-check" : "info",
          size: 13
        }), n)))), /*#__PURE__*/React.createElement("div", {
          className: "mf"
        }, /*#__PURE__*/React.createElement("span", {
          className: "scope",
          style: {
            margin: 0,
            flex: 1
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield-check",
          size: 14
        })), "Runtime only \u2014 your declared IaC is the source of truth and is not edited."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: onClose
        }, "Close"), /*#__PURE__*/React.createElement("button", {
          className: "btn " + (job.category === "prune" ? "danger-solid" : "primary"),
          onClick: onRunNow
        }, /*#__PURE__*/React.createElement(Icon, {
          name: job.category === "prune" ? "trash-2" : "play",
          size: 14
        }), "Run now\u2026")))));
      }

      /* ---- Job creation / edit-schedule ---------------------------------------- */

      const JOB_TYPE_CARDS = [{
        cat: "digest-refresh",
        icon: "git-compare",
        title: "Image digest refresh",
        body: "Re-resolves each declared reference and refreshes workloads whose tag points at a new digest. Same reference only — never a version upgrade."
      }, {
        cat: "scan",
        icon: "scan-search",
        title: "Image scan",
        body: "Checks registries on a schedule and reports new digests and releases. Monitor-only — a scan never changes anything."
      }, {
        cat: "prune",
        icon: "trash-2",
        title: "Prune",
        body: "Removes stopped containers, dangling images, and build cache on a schedule. Running resources are never touched."
      }];
      const JE_DEFAULT_NAME = {
        "digest-refresh": "Nightly digest refresh",
        scan: "Daily image scan",
        prune: "Weekly prune"
      };

      /* Cron form of the editor's cadence — always shown next to the human form
   (§7.5: cron literacy varies across operators). */
      const JE_DOW = {
        Mon: 1,
        Tue: 2,
        Wed: 3,
        Thu: 4,
        Fri: 5,
        Sat: 6,
        Sun: 0
      };

      function cronOf(cadence, day, time) {
        const parts = (time || "02:00").split(":");
        return String(+parts[1]) + " " + String(+parts[0]) + " * * " + (cadence === "weekly" ? JE_DOW[day] : "*");
      }

      /* mode: "new" (two steps — pick type, then configure) or "edit" (schedule only). */
      function JobEditor({
                           mode,
                           category: presetCat,
                           job,
                           onClose,
                           onCreate,
                           onSave
                         }) {
        const editing = mode === "edit";
        const [cat, setCat] = _useStateMo(presetCat || (editing ? job.category : null));
        const [name, setName] = _useStateMo(editing ? job.name : "");
        const [cadence, setCadence] = _useStateMo(editing && /Weekly/.test(job.schedule) ? "weekly" : "daily");
        const [day, setDay] = _useStateMo("Sun");
        const [time, setTime] = _useStateMo(editing ? (job.schedule.match(/(\d{2}:\d{2})/) || [])[1] || "02:00" : "02:00");
        const [scopeAll, setScopeAll] = _useStateMo(true);
        const [pruneVolumes, setPruneVolumes] = _useStateMo(false);
        const [until, setUntil] = _useStateMo("168");
        _useEffectMo(() => {
          const h = e => {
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
          name: name.trim() || JE_DEFAULT_NAME[cat],
          schedule: scheduleStr,
          cron: cronStr,
          scope: cat === "prune" ? scopeAll ? "All nodes" : "Selected nodes" : scopeAll ? "All workloads" : "Selected workloads",
          policy: cat === "prune" ? {
            until: until + "h",
            volumes: pruneVolumes,
            allImages: false
          } : undefined
        });
        return /*#__PURE__*/React.createElement("div", {
          className: "modal-wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onClose
        }), /*#__PURE__*/React.createElement("div", {
          className: "modal jobedit",
          role: "dialog",
          "aria-modal": "true",
          "aria-label": editing ? "Edit schedule" : "New maintenance job"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dr-head"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dr-ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: editing ? "calendar-cog" : "plus",
          size: 18
        })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "mt"
        }, editing ? "Edit schedule — " + job.name : "New maintenance job"), /*#__PURE__*/React.createElement("div", {
          className: "dr-sub"
        }, editing ? "Changes apply from the next scheduled run" : "Schedules a runtime action — Runhold never edits your IaC")), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: onClose,
          "aria-label": "Close",
          style: {
            marginLeft: "auto"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 16
        }))), /*#__PURE__*/React.createElement("div", {
          className: "je-body"
        }, !editing && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "je-label"
        }, "Job type"), /*#__PURE__*/React.createElement("div", {
          className: "je-types",
          role: "radiogroup",
          "aria-label": "Job type"
        }, JOB_TYPE_CARDS.map(t => /*#__PURE__*/React.createElement("button", {
          key: t.cat,
          className: "je-type" + (cat === t.cat ? " on" : ""),
          role: "radio",
          "aria-checked": cat === t.cat,
          onClick: () => setCat(t.cat)
        }, /*#__PURE__*/React.createElement("span", {
          className: "jt-ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: t.icon,
          size: 16
        })), /*#__PURE__*/React.createElement("span", {
          className: "jt-t"
        }, t.title), /*#__PURE__*/React.createElement("span", {
          className: "jt-b"
        }, t.body))))), (cat || editing) && /*#__PURE__*/React.createElement(React.Fragment, null, !editing && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "je-label"
        }, "Name"), /*#__PURE__*/React.createElement("input", {
          className: "je-input",
          value: name,
          placeholder: JE_DEFAULT_NAME[cat],
          onChange: e => setName(e.target.value),
          "aria-label": "Job name"
        }), /*#__PURE__*/React.createElement("div", {
          className: "je-label"
        }, "Scope"), /*#__PURE__*/React.createElement("div", {
          className: "seg",
          role: "group",
          "aria-label": "Scope"
        }, /*#__PURE__*/React.createElement("button", {
          className: "seg-btn" + (scopeAll ? " on" : ""),
          "aria-pressed": scopeAll,
          onClick: () => setScopeAll(true)
        }, cat === "prune" ? "All nodes" : "All workloads"), /*#__PURE__*/React.createElement("button", {
          className: "seg-btn" + (!scopeAll ? " on" : ""),
          "aria-pressed": !scopeAll,
          onClick: () => setScopeAll(false)
        }, cat === "prune" ? "Select nodes" : "Select workloads"))), /*#__PURE__*/React.createElement("div", {
          className: "je-label"
        }, "Schedule"), /*#__PURE__*/React.createElement("div", {
          className: "je-row"
        }, /*#__PURE__*/React.createElement("select", {
          className: "je-input",
          value: cadence,
          onChange: e => setCadence(e.target.value),
          "aria-label": "Cadence"
        }, /*#__PURE__*/React.createElement("option", {
          value: "daily"
        }, "Daily"), /*#__PURE__*/React.createElement("option", {
          value: "weekly"
        }, "Weekly")), cadence === "weekly" && /*#__PURE__*/React.createElement("select", {
          className: "je-input",
          value: day,
          onChange: e => setDay(e.target.value),
          "aria-label": "Day of week"
        }, ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map(d => /*#__PURE__*/React.createElement("option", {
          key: d,
          value: d
        }, d))), /*#__PURE__*/React.createElement("input", {
          className: "je-input",
          type: "time",
          value: time,
          onChange: e => setTime(e.target.value),
          "aria-label": "Time (UTC)"
        }), /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, "UTC")), /*#__PURE__*/React.createElement("div", {
          className: "je-hint"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, cronStr), /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, " \u2014 ", scheduleStr)), !editing && cat === "prune" && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "je-label"
        }, "Prune policy"), /*#__PURE__*/React.createElement("div", {
          className: "je-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, "Only objects unused for"), /*#__PURE__*/React.createElement("input", {
          className: "je-input je-num" + (untilBad ? " invalid" : ""),
          type: "number",
          min: "24",
          step: "24",
          value: until,
          onChange: e => setUntil(e.target.value),
          "aria-label": "Age filter in hours",
          "aria-invalid": untilBad || undefined,
          "aria-describedby": untilBad ? "je-until-msg" : undefined
        }), /*#__PURE__*/React.createElement("span", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, "hours")), untilBad && /*#__PURE__*/React.createElement("div", {
          className: "fmsg",
          id: "je-until-msg",
          role: "alert"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-alert",
          size: 12
        }), "Minimum age filter is 24 hours \u2014 shorter windows risk pruning objects that are only briefly unused."), /*#__PURE__*/React.createElement("label", {
          className: "je-check"
        }, /*#__PURE__*/React.createElement("input", {
          type: "checkbox",
          checked: pruneVolumes,
          onChange: e => setPruneVolumes(e.target.checked)
        }), /*#__PURE__*/React.createElement("span", null, "Also prune unused named volumes ", /*#__PURE__*/React.createElement("span", {
          className: "je-warn"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "triangle-alert",
          size: 12
        }), "deletes data permanently \u2014 off by default")))), !editing && cat === "digest-refresh" && /*#__PURE__*/React.createElement("div", {
          className: "je-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 13
        }), "Update policies always apply: pinned and monitor-only workloads are skipped, and majors are never adopted \u2014 they stay informational."), !editing && cat === "scan" && /*#__PURE__*/React.createElement("div", {
          className: "je-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 13
        }), "Scans read registries and report. They take no action of any kind."))), /*#__PURE__*/React.createElement("div", {
          className: "mf"
        }, /*#__PURE__*/React.createElement("span", {
          className: "scope",
          style: {
            margin: 0,
            flex: 1
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield-check",
          size: 14
        })), "Runtime only \u2014 this never edits Compose files, service definitions, or image tags."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: onClose
        }, "Cancel"), editing ? /*#__PURE__*/React.createElement("button", {
          className: "btn primary",
          onClick: () => onSave({
            schedule: scheduleStr,
            cron: cronStr
          })
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 14
        }), "Save schedule") : /*#__PURE__*/React.createElement("button", {
          className: "btn primary",
          disabled: !cat || untilBad,
          onClick: create
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "plus",
          size: 14
        }), "Create job"))));
      }

      Object.assign(window, {
        DryRunSheet,
        JobEditor
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/MaintenanceOverlays.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/MiscViews.jsx
  try {
    (() => {
      /* Nodes and Activity views (Maintenance moved to Maintenance.jsx /
   MaintenanceDetail.jsx in the maintenance design pass) */

      /* Node as a card: agent health, role, a disk-usage gauge with the reclaimable
   amount, and service/container counts. The grid reflows from a 3-up wall on
   desktop to a single column on phones (viewports.md). */
      function NodeCard({
                          n,
                          onOpenNode,
                          onInspect
                        }) {
        const offline = n.agent === "offline";
        // Disk gauge — used vs total when known; greyed/empty while the agent is offline.
        const usedPct = !offline && n.disk.total && n.disk.used && n.disk.used !== "—" ? Math.min(100, Math.round(parseFloat(n.disk.used) / parseFloat(n.disk.total) * 100)) : 0;
        const reclaimPct = !offline && n.disk.total && n.disk.reclaimable && n.disk.reclaimable !== "—" ? Math.min(100 - usedPct, Math.round(parseFloat(n.disk.reclaimable) / parseFloat(n.disk.total) * 100)) : 0;
        const pressure = !offline && nodePressure(n);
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
        }, n.cpus), " vCPU"), /*#__PURE__*/React.createElement("span", {
          className: "nstat"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "memory-stick",
          size: 14,
          className: "faint"
        }), /*#__PURE__*/React.createElement("b", {
          className: "mono"
        }, n.memTotal), " RAM")), /*#__PURE__*/React.createElement("div", {
          className: "ncard-foot",
          onClick: e => e.stopPropagation()
        }, /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + n.id
        }, /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Inspect",
          "aria-label": "Inspect " + n.id,
          onClick: e => {
            e.stopPropagation();
            onInspect(n);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 16
        })), offline ? /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "cardact",
          icon: "trash-2",
          iconSize: 16,
          ariaLabel: "Prune",
          reason: "Agent offline \u2014 prune disabled"
        }) : /*#__PURE__*/React.createElement("button", {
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

      /* Nodes are few, so ordering matters less here than consistency with the other
   grids — but an offline agent should still never sit below a healthy node.
   Disk pressure reuses NodeCard's own >5 GB reclaimable threshold. */
      /* The pressure tier reads the SAME verdict NodeCard's pressure tag renders, so
   a card's position always agrees with the badge it shows. Both are the
   fixture stand-in for the controller's `node_disk_pressure` projection
   (nodes.md § Disk section) — they must not drift into two thresholds. */
      const nodePressure = n => !!n.disk && parseFloat(n.disk.reclaimable) > 5;
      const N_TIER = n => n.agent === "offline" ? 0 : n.agent !== "online" ? 1 : nodePressure(n) ? 2 : 3;
      /* An offline node's disk reading is frozen, not zero — it sorts last. */
      const nodeDiskPct = n => n.agent === "offline" || !n.disk.total || n.disk.used === "\u2014" ? -1 : parseFloat(n.disk.used) / parseFloat(n.disk.total) * 100;
      const N_SORT = {
        attention: {
          label: "Attention first",
          tier: N_TIER
        },
        name: {
          label: "Name A\u2013Z"
        },
        disk: {
          label: "Disk used high\u2013low",
          key: nodeDiskPct,
          dir: -1
        },
        reclaim: {
          label: "Reclaimable high\u2013low",
          key: n => sizeMiB(n.disk.reclaimable),
          dir: -1
        },
        containers: {
          label: "Containers high\u2013low",
          key: n => n.containers || 0,
          dir: -1
        }
      };

      function Nodes({
                       data,
                       onOpenNode,
                       onInspect
                     }) {
        const [agent, setAgent] = React.useState("all");
        const [role, setRole] = React.useState("all");
        const [q, setQ] = React.useState("");
        const [sort, setSort] = React.useState("attention");
        const ql = q.trim().toLowerCase();
        const byQuery = n => !ql || (n.id + " " + n.addr + " " + n.role + (n.leader ? " leader" : "")).toLowerCase().includes(ql);
        const byAgent = n => agent === "all" ? true : agent === "online" ? n.agent === "online" : n.agent !== "online";
        const byRole = n => role === "all" || n.role === role;
        const forState = data.nodes.filter(n => byRole(n) && byQuery(n));
        const agentOptions = [{
          value: "all",
          label: "All",
          n: forState.length
        }, {
          value: "online",
          label: "Online",
          n: forState.filter(n => n.agent === "online").length
        }, {
          value: "offline",
          label: "Offline / degraded",
          n: forState.filter(n => n.agent !== "online").length
        }];
        const shown = sortCards(data.nodes.filter(n => byAgent(n) && byRole(n) && byQuery(n)), N_SORT[sort], n => n.id);
        const dirty = agent !== "all" || role !== "all" || q !== "";
        const clearAll = () => {
          setAgent("all");
          setRole("all");
          setQ("");
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Nodes"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Swarm node health & agent connectivity \xB7 multi-node is first-class"))), /*#__PURE__*/React.createElement(FilterBar, {
          label: "Filter nodes",
          shown: shown.length,
          total: data.nodes.length,
          dirty: dirty,
          onClear: clearAll,
          sort: /*#__PURE__*/React.createElement(SortChip, {
            label: "Sort nodes",
            value: sort,
            onChange: setSort,
            options: sortOptions(N_SORT)
          })
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by node, address, role\u2026"
        }), /*#__PURE__*/React.createElement(QuickFilters, {
          label: "Agent connectivity",
          value: agent,
          onChange: setAgent,
          options: agentOptions
        }), /*#__PURE__*/React.createElement("span", {
          className: "fb-sep",
          "aria-hidden": "true"
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Role",
          allLabel: "All roles",
          value: role,
          onChange: setRole,
          options: facetOptions(data.nodes.filter(n => byAgent(n) && byQuery(n)), n => n.role)
        })), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No nodes match these filters.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement("div", {
          className: "cardgrid narrow",
          role: "list",
          "aria-label": "Nodes"
        }, shown.map(n => /*#__PURE__*/React.createElement(NodeCard, {
          key: n.id,
          n: n,
          onOpenNode: onOpenNode,
          onInspect: onInspect
        }))));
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
   Carries a column header so the stream reads like the Recent-runs table.
   The trailing arrow opens the row's subject: on the Dashboard it jumps to the
   full log; on the Activity log it opens the affected resource, and is omitted
   when the target has no detail route (review: no dead affordances). */
      function ActivityRows({
                              rows,
                              compact,
                              onNav,
                              onOpenTarget,
                              resolveTarget
                            }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "act-list"
        }, /*#__PURE__*/React.createElement("div", {
          className: "act-head",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("span", null, "When"), /*#__PURE__*/React.createElement("span", null), /*#__PURE__*/React.createElement("span", null, "Actor"), /*#__PURE__*/React.createElement("span", null, "Action"), /*#__PURE__*/React.createElement("span", null, "Target"), /*#__PURE__*/React.createElement("span", null, "Detail"), !compact && /*#__PURE__*/React.createElement("span", null)), rows.map((a, i) => {
          const dest = !compact && resolveTarget ? resolveTarget(a) : null;
          return /*#__PURE__*/React.createElement("div", {
            key: i,
            className: "act-row"
          }, /*#__PURE__*/React.createElement(RelTime, {
            className: "act-t",
            rel: a.rel,
            abs: a.t + " UTC",
            dateTime: a.t.replace(" ", "T") + "Z"
          }), /*#__PURE__*/React.createElement("span", {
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
          }, a.detail), !compact && (dest ? /*#__PURE__*/React.createElement("button", {
            className: "act-jump",
            title: dest.label,
            "aria-label": dest.label,
            onClick: () => onOpenTarget && onOpenTarget(dest)
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "arrow-up-right",
            size: 13
          })) : /*#__PURE__*/React.createElement("span", null)));
        }));
      }

      /* Activity facets. Each chip is a real single-select filter over one row field;
   "resource" is the acted-on target. Relative age is parsed from the row's rel
   string so the range chip needs no clock. */
      const REL_UNIT = {
        m: 1,
        h: 60,
        d: 1440,
        w: 10080
      };

      function relMinutes(rel) {
        const m = /^(\d+)\s*([mhdw])/.exec(rel || "");
        return m ? Number(m[1]) * REL_UNIT[m[2]] : Infinity;
      }

      const ACT_RANGES = [{
        value: "1h",
        label: "Last hour",
        max: 60
      }, {
        value: "24h",
        label: "Last 24h",
        max: 1440
      }, {
        value: "7d",
        label: "Last 7 days",
        max: 10080
      }];
      const RESULT_LABEL = {
        ok: "OK",
        warn: "Warning",
        fail: "Failed",
        skip: "Skipped"
      };
      const prettyAction = a => a.replace(/_/g, " ");

      /* Time direction — the ONLY ordering axis the audit log offers. See the
   Activity section of activity-settings.md: column sorting is deliberately
   absent because chronology is itself data here, and every column the header
   shows is already a facet. Reversing time is the one reorder that adds
   something filtering cannot. */
      const ACT_DIR = {
        newest: {
          label: "Newest first"
        },
        oldest: {
          label: "Oldest first"
        }
      };

      function Activity({
                          data,
                          onOpenWorkload,
                          onOpenNode,
                          onOpenContainer
                        }) {
        const PAGE = 8;
        const [q, setQ] = React.useState("");
        const [dir, setDir] = React.useState("newest");
        const [f, setF] = React.useState({
          target: "all",
          node: "all",
          action: "all",
          result: "all",
          trigger: "all",
          range: "all"
        });
        // Load-older pagination (review 4.1): the audit log is unbounded; the list
        // grows in pages from a footer button. Loading keeps existing rows and shows
        // the slim top progress bar; the end state names the first entry.
        const [shown, setShown] = React.useState(PAGE);
        const [loadingOlder, setLoadingOlder] = React.useState(false);
        /* Row → its subject's detail route. Targets are workload ids, container slots,
     or node ids; anything else (a maintenance job, a registry) has no route. */
        const resolveTarget = a => {
          const w = (data.workloads || []).find(x => x.id === a.target);
          if (w) return {
            kind: "workload",
            id: w.id,
            label: "Open workload " + w.id
          };
          const c = (data.containers || []).find(x => x.slot === a.target || x.name === a.target || x.id === a.target);
          if (c) return {
            kind: "container",
            id: c.id,
            label: "Open container " + (c.name || c.id)
          };
          const n = (data.nodes || []).find(x => x.id === a.target);
          if (n) return {
            kind: "node",
            id: n.id,
            label: "Open node " + n.id
          };
          return null;
        };
        const openTarget = d => {
          if (d.kind === "workload") onOpenWorkload && onOpenWorkload(d.id); else if (d.kind === "container") onOpenContainer && onOpenContainer(d.id); else if (d.kind === "node") onOpenNode && onOpenNode(d.id);
        };
        const facet = (key, label) => {
          const seen = [];
          data.activity.forEach(a => {
            if (!seen.includes(a[key])) seen.push(a[key]);
          });
          return seen.sort().map(v => ({
            value: v,
            label: label ? label(v) : v,
            n: data.activity.filter(a => a[key] === v).length
          }));
        };
        const range = ACT_RANGES.find(r => r.value === f.range);
        const matched = data.activity.filter(a => (!q || (a.actor + a.action + a.target + a.detail).toLowerCase().includes(q.toLowerCase())) && (f.target === "all" || a.target === f.target) && (f.node === "all" || a.node === f.node) && (f.action === "all" || a.action === f.action) && (f.result === "all" || a.result === f.result) && (f.trigger === "all" || a.trigger === f.trigger) && (!range || relMinutes(a.rel) <= range.max));
        /* The fixture is authored newest-first, so oldest-first is a reversal rather
     than a key sort — the rel strings are not a sortable timestamp. */
        const all = dir === "oldest" ? [...matched].reverse() : matched;
        const oldestFirst = dir === "oldest";
        const dirty = q !== "" || Object.keys(f).some(k => f[k] !== "all");
        const setFacet = k => v => {
          setF(p => Object.assign({}, p, {
            [k]: v
          }));
          setShown(PAGE);
        };
        const clearAll = () => {
          setQ("");
          setF({
            target: "all",
            node: "all",
            action: "all",
            result: "all",
            trigger: "all",
            range: "all"
          });
          setShown(PAGE);
        };
        const rows = all.slice(0, shown);
        const atEnd = shown >= all.length;
        const loadOlder = () => {
          setLoadingOlder(true);
          setTimeout(() => {
            setShown(s => s + PAGE);
            setLoadingOlder(false);
          }, 650);
        };
        const setQuery = v => {
          setQ(v);
          setShown(PAGE);
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Activity"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "The audit/event log \u2014 who did what, when, and the result. Runhold has privileged access to Docker, so every action lands here.")), /*#__PURE__*/React.createElement("div", {
          className: "actions"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn secondary"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "download",
          size: 15
        }), "Export"))), /*#__PURE__*/React.createElement(FilterBar, {
          label: "Filter activity",
          shown: all.length,
          total: data.activity.length,
          unit: "events",
          dirty: dirty,
          onClear: clearAll,
          sort: /*#__PURE__*/React.createElement(SortChip, {
            label: "Time direction",
            value: dir,
            onChange: v => {
              setDir(v);
              setShown(PAGE);
            },
            options: sortOptions(ACT_DIR)
          })
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQuery,
          placeholder: "Filter by actor, action, target\u2026",
          width: 260
        }), /*#__PURE__*/React.createElement("span", {
          className: "fb-sep",
          "aria-hidden": "true"
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Resource",
          allLabel: "All resources",
          value: f.target,
          onChange: setFacet("target"),
          options: facet("target")
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Node",
          allLabel: "All nodes",
          value: f.node,
          onChange: setFacet("node"),
          options: facet("node")
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Action type",
          allLabel: "All action types",
          value: f.action,
          onChange: setFacet("action"),
          options: facet("action", prettyAction)
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Result",
          allLabel: "All results",
          value: f.result,
          onChange: setFacet("result"),
          options: facet("result", v => RESULT_LABEL[v] || v)
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Trigger",
          allLabel: "All triggers",
          value: f.trigger,
          onChange: setFacet("trigger"),
          options: facet("trigger")
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Time range",
          allLabel: "Any time",
          value: f.range,
          onChange: setFacet("range"),
          options: ACT_RANGES.map(r => ({
            value: r.value,
            label: r.label,
            n: data.activity.filter(a => relMinutes(a.rel) <= r.max).length
          }))
        })), /*#__PURE__*/React.createElement("div", {
          className: "card",
          style: {
            overflow: "hidden"
          }
        }, all.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "history",
          title: "No activity matches these filters.",
          cta: "Clear filters",
          onCta: clearAll
        }) : /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement(ActivityRows, {
          rows: rows,
          resolveTarget: resolveTarget,
          onOpenTarget: openTarget
        }), /*#__PURE__*/React.createElement("div", {
          className: "pager stream",
          "aria-live": "polite"
        }, loadingOlder && /*#__PURE__*/React.createElement("div", {
          className: "progress-top",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
          className: "pg-range"
        }, "1\u2013", rows.length, " of ", all.length), atEnd ? /*#__PURE__*/React.createElement("span", {
          className: "pg-end"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "flag",
          size: 12
        }), oldestFirst ? "End of log · latest entry " + all[all.length - 1].t + " UTC" : "Beginning of log · first entry " + all[all.length - 1].t + " UTC") : /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          disabled: loadingOlder,
          onClick: loadOlder
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "history",
          size: 14
        }), loadingOlder ? "Loading…" : oldestFirst ? "Load newer" : "Load older")))));
      }

      Object.assign(window, {
        Nodes,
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
        return /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "btn secondary",
          icon: icon,
          label: label,
          reason: reason
        });
      }

      function PrunePreview({
                              node,
                              ranAt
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
        }, node.id), ", ran at ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, ranAt), ". Running resources are never touched. Review before you run."), /*#__PURE__*/React.createElement("div", {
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

      /* Prune preview is a dry run against the engine, not a disclosure: it is
   admin-only, needs a reachable agent, and is specced as an action that
   "requires a result page". So the card has run / not-run states rather than
   shown / hidden — it previously rendered pre-populated and expanded, which
   showed an engine result nobody had asked the engine for, and carried a
   Show/Hide that duplicated the action-bar button. */
      function PruneNotRun({
                             node,
                             onRun
                           }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, /*#__PURE__*/React.createElement("div", {
          className: "subtle",
          style: {
            fontSize: "var(--text-sm)",
            lineHeight: 1.5,
            marginBottom: "var(--space-3)"
          }
        }, "No preview yet. Runhold asks ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.id), "\u2019s agent for a dry run of", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, " docker system prune"), " \u2014 nothing is deleted, and running resources are never touched."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: onRun
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "search",
          size: 15
        }), "Run prune preview"));
      }

      function NodeDetail({
                            node,
                            data,
                            onBack,
                            onRunPrune,
                            onViewContainers,
                            onOpenAgentLogs,
                            onOpenWorkload,
                            onInspect
                          }) {
        const [preview, setPreview] = _useStateNode(null);
        /* A dry run is a query, so its result carries the time it was taken — a
     reclaimable figure with no timestamp cannot be judged stale. */
        const runPreview = () => setPreview({
          at: new Date().toLocaleTimeString()
        });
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
          className: "btn secondary",
          onClick: () => onInspect(node)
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
          onClick: runPreview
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
          className: "btn secondary",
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
        }, "Capacity"), /*#__PURE__*/React.createElement("div", {
          className: "v mono",
          style: {
            fontSize: "var(--text-base)"
          }
        }, node.cpus, " vCPU"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, node.memTotal), " RAM")), /*#__PURE__*/React.createElement("div", {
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
        }, offline ? "unknown · stale" : parseFloat(node.disk.used) + " of " + node.disk.total + " used"))), /*#__PURE__*/React.createElement("div", {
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
          className: "rowlink",
          tabIndex: 0,
          role: "button",
          "aria-label": "Open workload " + s.id,
          onClick: () => onOpenWorkload(s.id),
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenWorkload(s.id);
            }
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
        }, "Prune preview")), offline ? /*#__PURE__*/React.createElement(PrunePreview, {
          node: node
        }) : preview ? /*#__PURE__*/React.createElement(PrunePreview, {
          node: node,
          ranAt: preview.at
        }) : /*#__PURE__*/React.createElement(PruneNotRun, {
          node: node,
          onRun: runPreview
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
                               onOpenContainer,
                               onLogs,
                               onTerminal,
                               onRestart
                             }) {
        const target = {
          id: c.name || c.id,
          image: c.image,
          type: "Standalone",
          replicas: [1, 1],
          nodes: [c.node],
          logsAvailable: wl ? wl.logsAvailable !== false : true,
          logDriver: wl ? wl.logDriver : "json-file"
        };
        const Act = ({
                       icon,
                       label,
                       on
                     }) => stale ? /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "cardact",
          icon: icon,
          iconSize: 16,
          ariaLabel: label,
          reason: "Agent offline \u2014 action unavailable"
        }) : /*#__PURE__*/React.createElement("button", {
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
          "aria-label": "Open container detail for " + (c.name || c.id),
          onClick: () => onOpenContainer(c.id),
          onKeyDown: e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              onOpenContainer(c.id);
            }
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "ccard-h"
        }, /*#__PURE__*/React.createElement("div", {
          className: "ccard-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "nm mono"
        }, c.name || c.id), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, c.workload, " \xB7 Uptime ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, c.since))), /*#__PURE__*/React.createElement("span", {
          className: "typechip"
        }, wl ? typeLabel(wl.type) : c.owner)), /*#__PURE__*/React.createElement("div", {
          className: "ccard-status"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: c.state
        }), stale && /*#__PURE__*/React.createElement(ConditionBadge, {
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
          "aria-label": "Actions for " + (c.name || c.id)
        }, /*#__PURE__*/React.createElement(Act, {
          icon: "scroll-text",
          label: "Logs",
          on: () => onLogs && onLogs(target)
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "terminal-square",
          label: "Terminal",
          on: () => onTerminal && onTerminal(target)
        }), /*#__PURE__*/React.createElement(Act, {
          icon: "rotate-cw",
          label: "Restart",
          on: () => onRestart && onRestart(c)
        }), /*#__PURE__*/React.createElement("button", {
          className: "cardact",
          title: "Inspect",
          "aria-label": "Inspect",
          onClick: e => {
            e.stopPropagation();
            onOpenContainer(c.id);
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 16
        })))));
      }

      /* Container attention tiers. A finished job (desired shutdown + complete) is a
   normal end state, not a fault, so only genuinely stopped-when-wanted-running
   instances take tier 0; restarts and a stale reading are the "look at this"
   middle. */
      const C_TIER = c => {
        if (c.state === "failed" || c.state === "rejected") return 0;
        if ((c.restartCount || 0) > 0 || c.health === "stale" || c.health === "unhealthy") return 1;
        if (c.state === "starting") return 2;
        return 3;
      };
      const C_SORT = {
        attention: {
          label: "Attention first",
          tier: C_TIER
        },
        name: {
          label: "Name A\u2013Z"
        },
        workload: {
          label: "Workload",
          key: c => c.workload || "\uffff"
        },
        node: {
          label: "Node",
          key: c => c.node || "\uffff"
        },
        restarts: {
          label: "Restarts high\u2013low",
          key: c => c.restartCount || 0,
          dir: -1
        },
        newest: {
          label: "Newest first",
          key: c => agoMinutes(c.since)
        }
      };

      function Containers({
                            data,
                            onOpenContainer,
                            onOpenWorkload,
                            onLogs,
                            onTerminal,
                            onRestart
                          }) {
        const [status, setStatus] = React.useState("all");
        const [q, setQ] = React.useState("");
        const [sort, setSort] = React.useState("attention");
        const offlineNodes = new Set(data.nodes.filter(n => n.agent === "offline").map(n => n.id));
        const wlOf = id => data.workloads.find(w => w.id === id);
        const [node, setNode] = React.useState("all");
        const ql = q.trim().toLowerCase();
        const byQuery = c => !ql || (c.id + " " + c.workload + " " + c.image + " " + c.node + " " + c.owner).toLowerCase().includes(ql);
        const byStatus = c => status === "all" ? true : status === "running" ? c.state === "running" : c.state !== "running";
        const byNode = c => node === "all" || c.node === node;
        const forState = data.containers.filter(c => byNode(c) && byQuery(c));
        const statusOptions = [{
          value: "all",
          label: "All",
          n: forState.length
        }, {
          value: "running",
          label: "Running",
          n: forState.filter(c => c.state === "running").length
        }, {
          value: "failed",
          label: "Not running",
          n: forState.filter(c => c.state !== "running").length
        }];
        const shown = sortCards(data.containers.filter(c => byStatus(c) && byNode(c) && byQuery(c)), C_SORT[sort], c => c.name || c.id);
        const dirty = status !== "all" || node !== "all" || q !== "";
        const clearAll = () => {
          setStatus("all");
          setNode("all");
          setQ("");
        };
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Containers"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Raw runtime instances behind the workloads \xB7 reach for this when an instance-level concern surfaces"))), /*#__PURE__*/React.createElement(FilterBar, {
          label: "Filter containers",
          shown: shown.length,
          total: data.containers.length,
          dirty: dirty,
          onClear: clearAll,
          sort: /*#__PURE__*/React.createElement(SortChip, {
            label: "Sort containers",
            value: sort,
            onChange: setSort,
            options: sortOptions(C_SORT)
          })
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by container, workload, node, image\u2026"
        }), /*#__PURE__*/React.createElement(QuickFilters, {
          label: "Container state",
          value: status,
          onChange: setStatus,
          options: statusOptions
        }), /*#__PURE__*/React.createElement("span", {
          className: "fb-sep",
          "aria-hidden": "true"
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Node",
          allLabel: "All nodes",
          value: node,
          onChange: setNode,
          options: facetOptions(data.containers.filter(c => byStatus(c) && byQuery(c)), c => c.node)
        })), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No containers match these filters.",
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
          onOpenContainer: onOpenContainer,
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

      /* Overlays: confirmation modal, bottom runtime panel (logs / terminal / inspect), toasts */
      const {
        useState: _useStateOv,
        useEffect: _useEffectOv,
        useRef: _useRefOv
      } = React;

      /* The two canonical scope lines (layout.md § Alert dialogs · Copy). Context
   that is specific to one action goes in the body or note, never here. */
      const SCOPE_RUNTIME = "Runtime action — Runhold won't change your Compose files or IaC.";
      const SCOPE_RUNHOLD = "Runhold-side change — your Compose files, IaC and running workloads are not touched.";

      /* ConfirmModal — the ONE alert dialog. Variant follows from the config
   (components/layout.md § Alert dialogs):
     confirm       kind:"primary"                        reversible runtime action
     review        kind:"primary", preflight (+diff)      replaces runtime state, recommended path
     destroy       kind:"danger"                         Runhold-side deletion, no runtime blast radius
     preflight     kind:"danger", preflight              removes / replaces / halts runtime state
     consequences  kind:"danger", steps + note, wide     withdraws trust or ends a session
   States: blocked:{reason, remedy} (verdict = Yes, confirm unavailable) ·
   override:{label, detail} (admin switch that lifts a protect-label block) ·
   noteKind:"warn" (discouraged — steer to the better action).
   `icon` is the verb glyph; the confirm button repeats it. Danger dialogs
   take initial focus on Cancel so Enter never destroys. */
      function ConfirmModal({
                              config,
                              onCancel,
                              onConfirm
                            }) {
        if (!config) return null;
        const c = config;
        const danger = c.kind === "danger";
        const [overridden, setOverridden] = _useStateOv(false);
        const blocked = !!c.blocked && !(c.override && overridden);
        _useEffectOv(() => {
          /* Capture phase + stop: Esc belongs to the dialog only — the surface behind it
       (runtime panel, App shortcuts) must not also close (keyboard-shortcuts.md). */
          const h = e => {
            if (e.key === "Escape") {
              e.stopPropagation();
              onCancel();
            }
          };
          window.addEventListener("keydown", h, true);
          return () => window.removeEventListener("keydown", h, true);
        }, []);
        return /*#__PURE__*/React.createElement("div", {
          className: "modal-wrap"
        }, /*#__PURE__*/React.createElement("div", {
          className: "scrim",
          onClick: onCancel
        }), /*#__PURE__*/React.createElement("div", {
          className: "modal" + (c.wide ? " wide" : ""),
          role: danger ? "alertdialog" : "dialog",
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
        }, c.lastSeen)), c.diff ? /*#__PURE__*/React.createElement("div", {
          className: "pf-diff"
        }, /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Running"), /*#__PURE__*/React.createElement("span", {
          className: "hash declared"
        }, c.diff.from)), /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Resolved", /*#__PURE__*/React.createElement("span", {
          className: "arrow"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-right",
          size: 14
        }))), /*#__PURE__*/React.createElement("span", {
          className: "hash diff"
        }, c.diff.to)), c.diff.ref && /*#__PURE__*/React.createElement("div", {
          className: "pf-diff-ref"
        }, "reference ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, c.diff.ref), " \u2014 unchanged")) : c.newDigest && /*#__PURE__*/React.createElement("div", {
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
        }, c.willHappen)), c.blocked ? /*#__PURE__*/React.createElement("div", {
          className: "pf-row" + (blocked ? " is-blocked" : "")
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Blocked?"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v " + (blocked ? "bad" : "ok")
        }, blocked ? "Yes — " + c.blocked.reason : "Overridden for this action — allowed with confirmation", blocked && c.blocked.remedy && /*#__PURE__*/React.createElement("span", {
          className: "pf-remedy"
        }, c.blocked.remedy))) : /*#__PURE__*/React.createElement("div", {
          className: "pf-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "pf-k"
        }, "Blocked?"), /*#__PURE__*/React.createElement("span", {
          className: "pf-v ok"
        }, "No \u2014 allowed with confirmation")), c.blocked && c.override && /*#__PURE__*/React.createElement("label", {
          className: "pf-override"
        }, /*#__PURE__*/React.createElement("input", {
          type: "checkbox",
          checked: overridden,
          onChange: e => setOverridden(e.target.checked)
        }), /*#__PURE__*/React.createElement("span", null, /*#__PURE__*/React.createElement("b", null, c.override.label), /*#__PURE__*/React.createElement("span", {
          className: "pf-audit"
        }, c.override.detail || "Admin only · recorded in the audit log")))), c.steps && /*#__PURE__*/React.createElement("div", {
          className: "md-steps"
        }, /*#__PURE__*/React.createElement("div", {
          className: "md-steps-k"
        }, c.stepsTitle || "What will happen"), /*#__PURE__*/React.createElement("ul", null, c.steps.map((s, i) => /*#__PURE__*/React.createElement("li", {
          key: i,
          dangerouslySetInnerHTML: {
            __html: s
          }
        })))), c.note && /*#__PURE__*/React.createElement("div", {
          className: "md-note" + (c.noteKind === "warn" ? " warn" : "")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: c.noteKind === "warn" ? "triangle-alert" : "info",
          size: 14
        }), /*#__PURE__*/React.createElement("span", {
          dangerouslySetInnerHTML: {
            __html: c.note
          }
        })), /*#__PURE__*/React.createElement("div", {
          className: "scope"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ico"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "shield-check",
          size: 14
        })), c.scope || SCOPE_RUNTIME), /*#__PURE__*/React.createElement("div", {
          className: "mf"
        }, blocked && /*#__PURE__*/React.createElement("span", {
          className: "mf-hint",
          id: "mf-why"
        }, c.override ? "Blocked — an admin can override above." : "Blocked — resolve the verdict above to continue."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary",
          onClick: onCancel,
          autoFocus: danger
        }, "Cancel"), /*#__PURE__*/React.createElement("button", {
          className: "btn " + (danger ? "danger-solid" : "primary"),
          autoFocus: !danger,
          "aria-disabled": blocked || undefined,
          "aria-describedby": blocked ? "mf-why" : undefined,
          onClick: () => {
            if (!blocked) onConfirm();
          }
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
        // Sort order: "asc" = oldest first (terminal-style, live lines append at the
        // bottom); "desc" = newest first (live lines arrive at the top).
        const [order, setOrder] = _useStateOv("asc");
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
        const desc = order === "desc";
        const shown = lines.slice().sort((a, b) => (desc ? -1 : 1) * String(a.t).localeCompare(String(b.t)));
        const liveCaret = live && lines.length > 0 && /*#__PURE__*/React.createElement("div", {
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
        })));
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
        }), "Live tail"), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm logs-ovf",
          onClick: () => setOrder(o => o === "asc" ? "desc" : "asc"),
          "aria-label": desc ? "Sorted newest first — switch to oldest first" : "Sorted oldest first — switch to newest first",
          title: desc ? "Newest first — click for oldest first" : "Oldest first — click for newest first"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: desc ? "arrow-down-wide-narrow" : "arrow-down-narrow-wide",
          size: 16
        })), /*#__PURE__*/React.createElement("div", {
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
        })), /*#__PURE__*/React.createElement("span", {
          className: "tz-badge",
          title: "Log timestamps are shown in UTC"
        }, "UTC"), /*#__PURE__*/React.createElement("label", {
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
        }, "# streaming ", task, " on ", (tasks.find(t => t.slot === task) || {}).node || service.nodes[0], " \xB7 ", rangeLabel, " \xB7 ", limit === "all" ? "all lines" : limit + " line cap", " \xB7 ", desc ? "newest first" : "oldest first")), desc && liveCaret, shown.map((l, i) => /*#__PURE__*/React.createElement("div", {
          className: "ln",
          key: i
        }, showTs && /*#__PURE__*/React.createElement("span", {
          className: "ts"
        }, l.t), /*#__PURE__*/React.createElement("span", {
          className: "lv " + l.lvl
        }, l.lvl), /*#__PURE__*/React.createElement("span", {
          className: "mg"
        }, highlight(l.msg, q))))), !desc && liveCaret));
      }

      /* Shell attach is AUTOMATIC: the agent probes the image for the policy-defined
   shell candidates in order (Settings → Terminal policy) and attaches the first
   one that exists. The operator never picks from a dropdown — they see what was
   found, and may override it with a custom command when they want another shell
   or a one-off program. `probeMode` is UI-kit scaffolding (Demo state) that
   selects which outcome to render: first candidate hit, fallback hit, or none. */
      function probeShell(candidates, mode) {
        const list = (candidates && candidates.length ? candidates : ["/bin/bash", "/bin/sh"]).slice(0, 3);
        if (mode === "none") return {
          found: null,
          tried: list.map(p => ({
            path: p,
            ok: false
          }))
        };
        const hit = mode === "fallback" ? Math.min(1, list.length - 1) : 0;
        return {
          found: list[hit],
          tried: list.slice(0, hit + 1).map((p, i) => ({
            path: p,
            ok: i === hit
          }))
        };
      }

      function TerminalView({
                              service,
                              data,
                              probeMode
                            }) {
        const replicas = service.replicas[1];
        const [task, setTask] = _useStateOv(service.id + ".1");
        const [ended, setEnded] = _useStateOv(false);
        /* End session goes through the SAME consequence-list confirm as Settings → Terminal
     (activity-settings.md) — never a one-click end. */
        const [confirmEnd, setConfirmEnd] = _useStateOv(false);
        const taskOpts = Array.from({
          length: replicas
        }, (_, i) => service.id + "." + (i + 1));
        /* A distroless image can never resolve a shell, whatever the demo knob says. */
        const mode = service.noShell ? "none" : probeMode || "auto";
        const probe = probeShell(data.shells, mode);
        /* Custom command: set from the override row (shell found) or from the recovery
     input (nothing found). Null = run whatever the probe attached. */
        const [custom, setCustom] = _useStateOv(null);
        const [editing, setEditing] = _useStateOv(false);
        const [draft, setDraft] = _useStateOv("");
        const attached = custom || probe.found;
        const openOverride = () => {
          setDraft(custom || probe.found || "");
          setEditing(true);
        };
        const commit = e => {
          e && e.preventDefault();
          const v = draft.trim();
          if (!v) return;
          setCustom(v);
          setEditing(false);
          setEnded(false);
        };
        const triedLabel = probe.tried.map(t => t.path + (t.ok ? " (found)" : " (shell not found)")).join(", ");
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
        }, t)))), attached ? /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("span", {
          className: "sess-shell",
          title: "Probed in policy order — " + triedLabel
        }, /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "shell"), /*#__PURE__*/React.createElement("span", {
          className: "path"
        }, attached), /*#__PURE__*/React.createElement("span", {
          className: "how" + (custom ? " custom" : "")
        }, custom ? "custom" : "auto-detected")), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: openOverride,
          disabled: editing
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "terminal",
          size: 13
        }), custom ? "Change command" : "Override…"), custom && probe.found && /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: () => setCustom(null)
        }, "Use auto-detected")) : /*#__PURE__*/React.createElement("span", {
          className: "sess-shell bad"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-x",
          size: 13
        }), "no shell attached"), attached && /*#__PURE__*/React.createElement("span", {
          className: "faint",
          style: {
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "clock",
          size: 13
        }), "idle timeout 30m \xB7 resumable"), /*#__PURE__*/React.createElement("span", {
          className: "faint",
          style: {
            display: "inline-flex",
            alignItems: "center",
            gap: "var(--space-1-5)"
          },
          title: "Start, attach, detach and end are written to the Activity audit log"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-dot",
          size: 13
        }), "session recorded to the audit log"), !attached ? null : !ended ? /*#__PURE__*/React.createElement("span", {
          className: "live"
        }, /*#__PURE__*/React.createElement("span", {
          className: "led"
        }), "session live") : /*#__PURE__*/React.createElement("span", {
          className: "warn-fg",
          style: {
            color: "var(--warn-fg)"
          }
        }, "session closed"), /*#__PURE__*/React.createElement("button", {
          className: "btn danger sm end-session",
          onClick: () => setConfirmEnd(true),
          disabled: ended || !attached
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "log-out",
          size: 13
        }), "End session")), editing && attached && /*#__PURE__*/React.createElement("form", {
          className: "sess-override",
          onSubmit: commit
        }, /*#__PURE__*/React.createElement("label", {
          htmlFor: "sess-cmd",
          className: "faint"
        }, "custom command"), /*#__PURE__*/React.createElement("input", {
          id: "sess-cmd",
          autoFocus: true,
          value: draft,
          onChange: e => setDraft(e.target.value),
          placeholder: "/bin/zsh",
          spellCheck: false,
          autoComplete: "off"
        }), /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          type: "submit",
          disabled: !draft.trim()
        }, "Attach"), /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          type: "button",
          onClick: () => setEditing(false)
        }, "Cancel"), /*#__PURE__*/React.createElement("span", {
          className: "hint"
        }, "Starts a new session with this command instead of ", probe.found, ". A non-interactive command exits immediately.")), confirmEnd && /*#__PURE__*/React.createElement(ConfirmModal, {
          onCancel: () => setConfirmEnd(false),
          onConfirm: () => {
            setConfirmEnd(false);
            setEnded(true);
          },
          config: {
            kind: "danger",
            icon: "log-out",
            wide: true,
            title: "End this terminal session?",
            body: `Runhold stops managing your session in <span class="mono">${task}</span> on <b>${service.nodes[0]}</b> and asks its node agent to detach.`,
            steps: ["Ends the Runhold session and asks the node agent to detach. A shell exits on end-of-input; a program still running in the foreground may keep running.", "<b>Declared configuration is untouched.</b> The container keeps running exactly as declared.", "The end is recorded in the audit log."],
            note: `<b>Session-scoped:</b> this ends your session on <span class="mono">${task}</span> only. Other sessions are unaffected.`,
            scope: SCOPE_RUNHOLD,
            confirmLabel: "End session",
            confirmIcon: "log-out"
          }
        }), !attached ? /*#__PURE__*/React.createElement("div", {
          className: "term",
          style: {
            display: "flex",
            alignItems: "center",
            justifyContent: "center"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "empty",
          style: {
            padding: "var(--space-8) var(--space-6)",
            maxWidth: 520
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "eg",
          style: {
            color: "var(--danger-fg)",
            background: "var(--danger-bg)",
            borderColor: "var(--danger-border)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-x",
          size: 20
        })), /*#__PURE__*/React.createElement("div", {
          className: "et"
        }, "No shell could be attached"), /*#__PURE__*/React.createElement("div", {
          className: "em"
        }, "Runhold probed ", task, " for the shell candidates in Terminal policy, in order. None of them exist in this image", service.noShell ? " — it is distroless" : "", ". This is an image property, not a Runhold or agent failure."), /*#__PURE__*/React.createElement("ul", {
          className: "probe-list"
        }, probe.tried.map(t => /*#__PURE__*/React.createElement("li", {
          key: t.path
        }, /*#__PURE__*/React.createElement("span", {
          className: "p"
        }, t.path), /*#__PURE__*/React.createElement("span", {
          className: "r"
        }, "shell not found")))), /*#__PURE__*/React.createElement("form", {
          className: "sess-recover",
          onSubmit: commit
        }, /*#__PURE__*/React.createElement("label", {
          htmlFor: "sess-cmd-recover",
          className: "faint"
        }, "custom command"), /*#__PURE__*/React.createElement("div", {
          className: "row"
        }, /*#__PURE__*/React.createElement("input", {
          id: "sess-cmd-recover",
          value: draft,
          onChange: e => setDraft(e.target.value),
          placeholder: "/app/bin/debug",
          spellCheck: false,
          autoComplete: "off"
        }), /*#__PURE__*/React.createElement("button", {
          className: "btn primary sm",
          type: "submit",
          disabled: !draft.trim()
        }, "Attach")), /*#__PURE__*/React.createElement("span", {
          className: "hint"
        }, "Run any binary this image does ship \u2014 a static shell at a non-standard path, a debug entrypoint, or a one-off command. Exec still runs as the container user, and the attempt is audited.")))) : ended ? /*#__PURE__*/React.createElement("div", {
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
        }, "Runhold stopped managing this session and asked the node agent to detach; start, attach, detach and end are in the audit log. A shell exits on end-of-input, but a program still running in the foreground may keep running \u2014 Docker does not terminate an exec on detach. Reopen the terminal to start a new session."), /*#__PURE__*/React.createElement("button", {
          className: "btn secondary sm",
          style: {
            marginTop: "var(--space-1)"
          },
          onClick: () => setEnded(false)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "terminal-square",
          size: 14
        }), "New session"))) : /*#__PURE__*/React.createElement("div", {
          className: "term"
        }, /*#__PURE__*/React.createElement("div", {
          className: "ln"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mg subtle"
        }, "# attached to ", task, " on ", service.nodes[0], " \xB7 ", attached, custom ? " (custom command)" : " (auto-detected)")), /*#__PURE__*/React.createElement("div", {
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

      /* Container-shaped inspect (docker container inspect) — used when Inspect is
   opened from Container Detail so the JSON matches the instance fields shown on
   the page, not a service/task object. */
      function buildContainerInspect(c) {
        const running = c.state === "running";
        const netObj = {};
        (c.networks || []).forEach(n => {
          netObj[n.name || n] = {
            IPAddress: n.ip || "",
            NetworkID: _hex((n.name || n) + c.id, 64)
          };
        });
        const portObj = {};
        (c.exposedPorts || []).forEach(p => {
          const binding = (c.publishedPorts || []).find(b => b.target + "/" + b.proto === p);
          portObj[p] = binding ? [{
            HostIp: "0.0.0.0",
            HostPort: String(binding.published)
          }] : null;
        });
        return {
          Id: c.fullId,
          Created: (c.created || "").replace(" ", "T") + (c.created ? "Z" : ""),
          Name: "/" + (c.name || c.id),
          Image: c.imageId,
          State: {
            Status: c.state,
            Running: running,
            Paused: false,
            Restarting: c.state === "restarting",
            OOMKilled: /OOMKilled/i.test(c.taskErr || ""),
            Dead: false,
            Pid: running ? 14 : 0,
            ExitCode: c.exitCode == null ? 0 : c.exitCode,
            Error: c.taskErr || "",
            StartedAt: (c.started || "").replace(" ", "T") + (c.started ? "Z" : ""),
            FinishedAt: c.finished ? c.finished.replace(" ", "T") + "Z" : "0001-01-01T00:00:00Z",
            Health: c.health ? {
              Status: c.health
            } : undefined
          },
          RestartCount: c.restartCount || 0,
          Platform: c.platform,
          Config: {
            Image: c.image,
            Entrypoint: c.entrypoint === "—" ? null : [c.entrypoint],
            Cmd: c.command === "—" ? null : c.command.split(" "),
            WorkingDir: c.workdir,
            Env: (c.envNames || []).map(n => n + "=********"),
            Labels: c.labels || {},
            ExposedPorts: (c.exposedPorts || []).reduce((o, p) => (o[p] = {}, o), {})
          },
          Image_RepoDigests: c.repoDigests || [],
          HostConfig: {
            LogConfig: {
              Type: c.logDriver || "json-file"
            },
            NanoCpus: c.cpuLimit && c.cpuLimit !== "—" ? Math.round(parseFloat(c.cpuLimit) * 1e9) : 0,
            Memory: c.memLimit || "—",
            RestartPolicy: {
              Name: "on-failure",
              MaximumRetryCount: 0
            }
          },
          Mounts: (c.mounts || []).map(m => ({
            Type: m.type,
            Source: m.src,
            Destination: m.dest,
            RW: !m.ro,
            Mode: m.ro ? "ro" : "rw"
          })),
          NetworkSettings: {
            Ports: portObj,
            Networks: netObj
          }
        };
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

      /* Node inspect — `docker info` shaped (engine info, labels, version data per
   nodes.md § Operational Actions), NOT a service or container inspect. A node
   is not a runtime object, so reusing buildServiceInspect here would print a
   plausible-looking document describing something that does not exist. */
      function buildNodeInspect(n) {
        const bytes = s => Math.round((typeof sizeMiB === "function" ? sizeMiB(s) : 0) * 1048576);
        return {
          ID: _uuid(n.id),
          Name: n.id,
          ServerVersion: n.engine,
          OSType: "linux",
          Architecture: "x86_64",
          NCPU: n.cpus,
          MemTotal: bytes(n.memTotal),
          Driver: "overlay2",
          DockerRootDir: "/var/lib/docker",
          Containers: n.containers,
          Labels: [],
          Swarm: {
            LocalNodeState: "active",
            ControlAvailable: n.role === "manager",
            NodeAvailability: "active",
            NodeStatus: n.swarm,
            NodeAddr: n.addr,
            Managers: n.role === "manager" ? 1 : undefined
          },
          /* Runhold's own view of the host, kept in a namespaced block so it is never
       mistaken for something the Docker API returned. */
          Runhold: {
            agent: n.agent,
            lastSeen: n.lastSeen,
            leader: !!n.leader,
            note: n.agent === "offline" ? "Agent unreachable — these values are the last reported reading, not current." : undefined
          }
        };
      }

      function InspectView({
                             service,
                             data
                           }) {
        const w = service;
        const standalone = w.type === "Standalone";
        const tasks = w._node ? [] : resolveTasks(w, data);
        const targets = w._node ? [{
          key: "node",
          label: "Node",
          obj: buildNodeInspect(w._node)
        }] : w._container ? [{
          key: "container",
          label: "Container",
          obj: buildContainerInspect(w._container)
        }] : standalone ? [{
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

      /* ---- Resource panel mode (Resources actions) -----------------------------
   Inspect and Show consumers are two tabs on ONE surface — the same panel the
   workload actions already use — so every Resources tab answers the same two
   questions the same way: “what exactly is this object” (docker inspect JSON)
   and “what breaks if I remove it” (who declares it). Neither action mutates. */
      const RES_KIND = {
        network: {
          icon: "network",
          label: "Network",
          cmd: "docker network inspect"
        },
        volume: {
          icon: "hard-drive",
          label: "Volume",
          cmd: "docker volume inspect"
        },
        config: {
          icon: "file-cog",
          label: "Config",
          cmd: "docker config inspect"
        },
        secret: {
          icon: "key-round",
          label: "Secret",
          cmd: "docker secret inspect"
        },
        image: {
          icon: "layers",
          label: "Image",
          cmd: "docker image inspect"
        }
      };

      /* Consumers come from data.consumersOf — the SAME derivation that produces the
   “Used by” counts and removability in the Resources tables, so the panel can
   never disagree with the row that opened it. */
      function resolveConsumers(kind, obj, data) {
        return data.consumersOf ? data.consumersOf(kind, obj.name || obj.ref) : [];
      }

      function buildResourceInspect(kind, obj, data) {
        const name = obj.name || obj.ref;
        const cons = resolveConsumers(kind, obj, data);
        if (kind === "network") return {
          Name: name,
          Id: _hex(name, 64),
          Created: "2026-01-04T09:12:44.221084300Z",
          Scope: obj.scope,
          Driver: obj.driver,
          EnableIPv6: false,
          IPAM: {
            Driver: "default",
            Options: null,
            Config: [{
              Subnet: "10.0.9.0/24",
              Gateway: "10.0.9.1"
            }]
          },
          Internal: !!obj.internal,
          Attachable: !!obj.attachable,
          Ingress: name === "ingress",
          Endpoints: obj.usedBy,
          Options: obj.driver === "overlay" ? {
            "com.docker.network.driver.overlay.vxlanid_list": "4097"
          } : {},
          Labels: {}
        };
        if (kind === "volume") return {
          Name: name,
          Driver: obj.driver,
          Mountpoint: obj.mountpoint,
          CreatedAt: "2026-01-04T09:13:02Z",
          Scope: "local",
          Status: null,
          Options: {},
          Labels: obj.protected ? {
            "runhold.protected": "true"
          } : {},
          UsageData: {
            Size: -1,
            RefCount: obj.usedBy
          }
        };
        if (kind === "config") return {
          ID: _hex(name, 25),
          Version: {
            Index: 431
          },
          CreatedAt: "2026-02-11T18:04:11.512200Z",
          UpdatedAt: "2026-02-11T18:04:11.512200Z",
          Spec: {
            Name: name,
            Labels: (obj.labels || []).reduce((a, l) => {
              a[l] = "";
              return a;
            }, {}),
            Data: "<base64 payload>"
          },
          UsedBy: cons.map(c => c.w.id)
        };
        if (kind === "secret") return {
          ID: _hex(name, 25),
          Version: {
            Index: 512
          },
          CreatedAt: "2026-05-04T07:41:55.901000Z",
          UpdatedAt: "2026-05-04T07:41:55.901000Z",
          Spec: {
            Name: name,
            Labels: {}
          },
          UsedBy: cons.map(c => c.w.id)
        };
        return {
          Id: obj.running || "—",
          RepoTags: [name],
          RepoDigests: obj.running && obj.running !== "—" ? [name + "@" + obj.running] : [],
          Created: "2026-05-29T02:14:36.104Z",
          Size: obj.size,
          Architecture: (obj.platform || "/").split("/")[1] || "—",
          Os: (obj.platform || "").split("/")[0] || "—",
          Config: {
            Entrypoint: ["/entrypoint.sh"],
            Cmd: null,
            Labels: {
              "org.opencontainers.image.source": obj.registry || "—"
            }
          },
          Runhold: {
            Policy: obj.policy,
            LastChecked: obj.lastChecked,
            RemoteDigest: obj.remote || null,
            CheckError: obj.checkError || null
          }
        };
      }

      /* “What breaks if I remove this” — the same question the removal preflight asks,
   answerable before you reach for Remove. Rows open the workload. */
      function ResourceConsumers({
                                   res,
                                   data,
                                   onOpenWorkload
                                 }) {
        const cons = resolveConsumers(res.kind, res.obj, data);
        const name = res.obj.name || res.obj.ref;
        if (!cons.length) {
          return /*#__PURE__*/React.createElement("div", {
            className: "rescon-empty"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "check",
            size: 16
          }), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
            className: "t"
          }, "No consumers."), /*#__PURE__*/React.createElement("div", {
            className: "m"
          }, "No workload declares ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, name), ". Removing it affects nothing that is running.")));
        }
        return /*#__PURE__*/React.createElement("div", {
          className: "rescon"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rescon-h"
        }, cons.length, " workload", cons.length === 1 ? "" : "s", " declare this ", RES_KIND[res.kind].label.toLowerCase()), cons.map(({
                                                                                                                                          w,
                                                                                                                                          how
                                                                                                                                        }) => /*#__PURE__*/React.createElement("button", {
          key: w.id,
          className: "rescon-row",
          onClick: () => onOpenWorkload && onOpenWorkload(w)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "box",
          size: 15,
          className: "subtle"
        }), /*#__PURE__*/React.createElement("span", {
          className: "nm"
        }, w.id), /*#__PURE__*/React.createElement("span", {
          className: "ty"
        }, typeLabel(w.type)), /*#__PURE__*/React.createElement("span", {
          className: "how"
        }, how), /*#__PURE__*/React.createElement("span", {
          className: "nd mono"
        }, (w.nodes || []).join(", ") || "—"), /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-right",
          size: 14,
          className: "faint"
        }))), /*#__PURE__*/React.createElement("div", {
          className: "rescon-f"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 13
        }), "Derived from the declared workload specs \u2014 removal stays blocked while any consumer exists."));
      }

      function ResourceInspectView({
                                     res,
                                     data
                                   }) {
        const obj = buildResourceInspect(res.kind, res.obj, data);
        const name = res.obj.name || res.obj.ref;
        const [pretty, setPretty] = _useStateOv(true);
        const [copied, setCopied] = _useStateOv(false);
        const text = pretty ? JSON.stringify(obj, null, 2) : JSON.stringify(obj);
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
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono faint",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, RES_KIND[res.kind].cmd, " ", name), /*#__PURE__*/React.createElement("div", {
          className: "seg seg-sm",
          role: "group",
          "aria-label": "JSON format",
          style: {
            marginLeft: "var(--space-3)"
          }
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
        }), copied ? "Copied" : "Copy JSON")), res.kind === "secret" && /*#__PURE__*/React.createElement("div", {
          className: "res-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "eye-off",
          size: 14
        }), "Metadata only \u2014 Docker never returns a secret\u2019s value, so there is nothing here to leak."), /*#__PURE__*/React.createElement("div", {
          className: "json-view" + (pretty ? "" : " raw")
        }, /*#__PURE__*/React.createElement("pre", {
          dangerouslySetInnerHTML: {
            __html: highlightJSON(text)
          }
        })));
      }

      /* ---- Runtime panel (bottom dock) -----------------------------------------
   ONE surface for every logs / terminal / inspect / consumers use — workload,
   container, resource and node. It docks at the BOTTOM of the workspace, below
   the top bar and any banners, and PUSHES the page: the page above keeps its
   full width and stays scrollable and interactive, so there is no scrim and no
   blur (an operator reads a log line and clicks a row on the same screen).

   Geometry rules — the same everywhere the panel is used:
     · drag the top edge to resize; double-click (or Home on the handle) resets
       to the default height; the last height is remembered for the session.
     · the panel never shrinks below PANEL_H_MIN and never starves the page of
       PANEL_PAGE_MIN — below the sum of the two there IS no usable split, so
       the panel goes full screen automatically, the toggle is disabled with a
       reason, and the header says why.
     · a smartphone (≤768px) is always full screen. */
      const PANEL_H_DEFAULT = 380; // resting height, px
      const PANEL_H_MIN = 200; // smallest usable panel, px
      const PANEL_PAGE_MIN = 240; // the page above must keep at least this, px
      let _panelHeightMemo = PANEL_H_DEFAULT; // survives close → reopen within the session

      function RuntimePanel({
                              panel,
                              data,
                              onClose,
                              onOpenWorkload,
                              probeMode,
                              boundsRef
                            }) {
        const isRes = !!panel.resource;
        /* A node panel has no container to attach to, so it offers Agent logs +
     Inspect only — a Terminal tab here would be a dead affordance. */
        const isNode = !isRes && !!panel.service._node;
        const [tab, setTab] = _useStateOv(panel.mode || (isRes ? "consumers" : "logs"));
        const [full, setFull] = _useStateOv(false);
        const [height, setHeight] = _useStateOv(_panelHeightMemo);
        const [dragging, setDragging] = _useStateOv(false);
        const [room, setRoom] = _useStateOv(() => ({
          h: window.innerHeight,
          w: window.innerWidth
        }));
        const [phone, setPhone] = _useStateOv(() => window.matchMedia("(max-width: 768px)").matches);
        const selfRef = _useRefOv(null);
        _useEffectOv(() => {
          setTab(panel.mode || (panel.resource ? "consumers" : "logs"));
        }, [panel]);
        _useEffectOv(() => {
          _panelHeightMemo = height;
        }, [height]);
        /* Measure the live workspace box the page and the panel share, so the clamp
     below reacts to window resize, sidebar reflow and banners appearing. */
        _useEffectOv(() => {
          const el = boundsRef && boundsRef.current;
          if (!el) return;
          const upd = () => {
            const r = el.getBoundingClientRect();
            setRoom({
              h: r.height,
              w: r.width
            });
          };
          upd();
          const ro = new ResizeObserver(upd);
          ro.observe(el);
          return () => ro.disconnect();
        }, [boundsRef]);
        _useEffectOv(() => {
          const mq = window.matchMedia("(max-width: 768px)");
          const h = () => setPhone(mq.matches);
          mq.addEventListener("change", h);
          return () => mq.removeEventListener("change", h);
        }, []);
        /* Focus moves to the panel on open (accessibility.md § Focus management). */
        _useEffectOv(() => {
          selfRef.current && selfRef.current.focus({
            preventScroll: true
          });
        }, []);
        const forcedFull = phone || room.h < PANEL_H_MIN + PANEL_PAGE_MIN;
        const isFull = full || forcedFull;
        const maxH = Math.max(PANEL_H_MIN, Math.round(room.h - PANEL_PAGE_MIN));
        const applied = Math.round(Math.min(Math.max(PANEL_H_MIN, height), maxH));
        const fullWhy = phone ? "Small screen — the panel always fills the viewport here" : "Not enough height to show the page and the panel together — a split needs " + (PANEL_H_MIN + PANEL_PAGE_MIN) + "px";
        const fullWhyShort = phone ? "small screen" : "window too short to split";

        /* Esc exits full screen first, then closes — but an AUTOMATIC full screen is
     not a state the operator can exit, so there Esc closes straight away.
     `F` toggles full screen (keyboard-shortcuts.md § Pane control). */
        _useEffectOv(() => {
          const inField = t => !t || /^(input|textarea|select)$/i.test(t.tagName) || t.isContentEditable;
          const h = e => {
            if (e.key === "Escape") {
              if (full && !forcedFull) setFull(false); else onClose();
              return;
            }
            if ((e.key === "f" || e.key === "F") && !e.metaKey && !e.ctrlKey && !e.altKey && !forcedFull && !inField(e.target)) {
              e.preventDefault();
              setFull(f => !f);
            }
          };
          window.addEventListener("keydown", h);
          return () => window.removeEventListener("keydown", h);
        }, [full, forcedFull, onClose]);
        const clamp = v => Math.round(Math.min(maxH, Math.max(PANEL_H_MIN, v)));
        const startDrag = e => {
          e.preventDefault();
          const startY = e.clientY,
              startH = applied,
              max = maxH;
          setDragging(true);
          const move = ev => setHeight(Math.round(Math.min(max, Math.max(PANEL_H_MIN, startH + (startY - ev.clientY)))));
          const up = () => {
            setDragging(false);
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", up);
          };
          window.addEventListener("pointermove", move);
          window.addEventListener("pointerup", up);
        };
        const handleKeys = e => {
          if (e.key === "ArrowUp") {
            e.preventDefault();
            setHeight(clamp(applied + 24));
          } else if (e.key === "ArrowDown") {
            e.preventDefault();
            setHeight(clamp(applied - 24));
          } else if (e.key === "Home" || e.key === "Enter") {
            e.preventDefault();
            setHeight(clamp(PANEL_H_DEFAULT));
          }
        };
        const res = isRes ? panel.resource : null;
        const k = res ? RES_KIND[res.kind] : null;
        const title = res ? res.obj.name || res.obj.ref : panel.service.id;
        const sub = res ? k.label + (res.obj.driver ? " · " + res.obj.driver : res.obj.registry ? " · " + res.obj.registry : "") : panel.service.image;
        const leadIcon = res ? k.icon : tab === "logs" ? "scroll-text" : tab === "terminal" ? "terminal-square" : "file-json";
        const tabs = res ? [{
          id: "consumers",
          label: "Consumers"
        }, {
          id: "inspect",
          label: "Inspect"
        }] : isNode ? [{
          id: "logs",
          label: "Agent logs"
        }, {
          id: "inspect",
          label: "Inspect"
        }] : [{
          id: "logs",
          label: "Logs"
        }, {
          id: "terminal",
          label: "Terminal"
        }, {
          id: "inspect",
          label: "Inspect"
        }];
        const body = res ? tab === "consumers" ? /*#__PURE__*/React.createElement(ResourceConsumers, {
          res: res,
          data: data,
          onOpenWorkload: w => {
            onClose();
            onOpenWorkload && onOpenWorkload(w);
          }
        }) : /*#__PURE__*/React.createElement(ResourceInspectView, {
          res: res,
          data: data
        }) : tab === "logs" ? /*#__PURE__*/React.createElement(LogsView, {
          service: panel.service,
          data: data
        }) : tab === "terminal" ? /*#__PURE__*/React.createElement(TerminalView, {
          service: panel.service,
          data: data,
          probeMode: probeMode
        }) : /*#__PURE__*/React.createElement(InspectView, {
          service: panel.service,
          data: data
        });
        return /*#__PURE__*/React.createElement("section", {
          ref: selfRef,
          tabIndex: -1,
          role: "complementary",
          "aria-label": title + " runtime panel",
          className: "rpanel" + (isFull ? " full" : "") + (dragging ? " dragging" : ""),
          style: isFull ? undefined : {
            height: applied
          }
        }, !isFull && /*#__PURE__*/React.createElement("div", {
          className: "rp-handle",
          role: "separator",
          "aria-orientation": "horizontal",
          tabIndex: 0,
          "aria-label": "Resize panel",
          "aria-valuenow": applied,
          "aria-valuemin": PANEL_H_MIN,
          "aria-valuemax": maxH,
          onPointerDown: startDrag,
          onKeyDown: handleKeys,
          onDoubleClick: () => setHeight(clamp(PANEL_H_DEFAULT)),
          title: "Drag to resize \xB7 double-click to reset"
        }, /*#__PURE__*/React.createElement("span", {
          className: "rp-grip"
        })), /*#__PURE__*/React.createElement("div", {
          className: "drawer-h"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: leadIcon,
          size: 17,
          className: "subtle dh-lead"
        }), /*#__PURE__*/React.createElement("div", {
          className: "dh-id"
        }, /*#__PURE__*/React.createElement("div", {
          className: "t",
          title: title
        }, title), /*#__PURE__*/React.createElement("div", {
          className: "sub",
          title: sub
        }, sub)), /*#__PURE__*/React.createElement("div", {
          className: "dh-ctl"
        }, tabs.map(t => /*#__PURE__*/React.createElement("button", {
          key: t.id,
          className: "tab" + (tab === t.id ? " active" : ""),
          onClick: () => setTab(t.id),
          style: {
            height: 32
          }
        }, t.label)), forcedFull && /*#__PURE__*/React.createElement("span", {
          className: "dh-note",
          title: fullWhy
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "maximize-2",
          size: 12
        }), "full screen", /*#__PURE__*/React.createElement("span", {
          className: "why"
        }, " \xB7 ", fullWhyShort)), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: () => setFull(f => !f),
          disabled: forcedFull,
          title: forcedFull ? fullWhy : full ? "Exit full screen" : "Full screen",
          "aria-label": isFull ? "Exit full screen" : "Full screen",
          "aria-pressed": isFull,
          style: {
            marginLeft: "var(--space-1)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: isFull ? "minimize-2" : "maximize-2",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "icon-btn",
          onClick: onClose,
          "aria-label": "Close panel"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 16
        })))), body);
      }

      function Toasts({
                        toasts,
                        onDismiss
                      }) {
        return (
            /*#__PURE__*/
            /* Polite live region — toast confirmations (incl. "Copied …") are announced
       to assistive tech, not just flashed visually (review 3.5). */
            React.createElement("div", {
              className: "toasts",
              role: "status",
              "aria-live": "polite"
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
            })))))
        );
      }

      Object.assign(window, {
        SCOPE_RUNTIME,
        SCOPE_RUNHOLD,
        ConfirmModal,
        CommandPalette,
        RuntimePanel,
        Toasts,
        LogsView,
        TerminalView,
        InspectView
      });
    })();
  } catch (e) {
    __ds_ns.__errors.push({ path: "ui_kits/console/Overlays.jsx", error: String((e && e.message) || e) });
  }

// ui_kits/console/RangePicker.jsx
  try {
    (() => {
      /* ============================================================================
   <RangePicker> — Runhold design-system range component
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
      const {
        useState: _useStateRes,
        useEffect: _useEffectRes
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

      /* Three states, not two. `safe` and `in-use` are decided answers; `unknown` means the consumer
   inventory needed to decide was stale, incomplete, or from an offline or degraded agent. It must
   never be rendered as either of the other two — showing it as "safe" is precisely the falsely-safe
   answer the consumer model exists to prevent. Pass `state` as "safe" | "in-use" | "unknown". */
      function SafeCell({
                          state
                        }) {
        if (state === "safe") {
          return /*#__PURE__*/React.createElement("span", {
            className: "safe yes"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "check",
            size: 13
          }), "Safe to remove");
        }
        if (state === "in-use") {
          return /*#__PURE__*/React.createElement("span", {
            className: "safe no"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "lock",
            size: 13
          }), "In use");
        }
        return /*#__PURE__*/React.createElement("span", {
          className: "safe unknown"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-help",
          size: 13
        }), "Unknown");
      }

      function Bool({
                      v
                    }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, v ? "Yes" : "No");
      }

      /* Observation + actions stay together (resources.md). Inspect and Show consumers
   are the same pair on every tab — both open the runtime panel in resource mode (Consumers |
   Inspect), both read-only; Remove is gated on “safe to remove” and routes
   through the dangerous-action preflight. */
      function ResActions({
                            removable,
                            onRemove,
                            onOpen,
                            label,
                            safety
                          }) {
        /* A blocked Remove has to say WHICH refusal it is. "In use" is a decided answer;
     "unknown" means the evidence never arrived, and telling an operator a resource
     is in use when Runhold does not know is the falsely-confident answer the
     consumer model exists to prevent. */
        const blockedReason = safety === "unknown" ? "Consumer inventory incomplete — Runhold can't tell what uses this, so removal stays blocked" : "In use — removal blocked";
        return /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + label
        }, /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Inspect JSON",
          "aria-label": "Inspect JSON",
          onClick: () => onOpen("inspect")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Show consumers",
          "aria-label": "Show consumers",
          onClick: () => onOpen("consumers")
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
        })) : /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "iconact",
          icon: "trash-2",
          iconSize: 15,
          ariaLabel: "Remove",
          reason: blockedReason
        }));
      }

      /* Per-image update re-check. A check is monitor-only — it reads the registry and
   mutates nothing — so it needs no confirmation; progress is INLINE on the
   button (states.md: idle → checking… → done ✓), never a modal. A failed check
   returns to idle so it can be retried, and reports why via toast. */
      function CheckBtn({
                          state,
                          onClick,
                          title
                        }) {
        if (state === "running") {
          return /*#__PURE__*/React.createElement("button", {
            className: "iconact is-running",
            disabled: true,
            "aria-live": "polite",
            title: "Checking registry\u2026",
            "aria-label": "Checking registry"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "loader",
            size: 15,
            className: "m-spin"
          }));
        }
        if (state === "done") {
          return /*#__PURE__*/React.createElement("button", {
            className: "iconact is-done",
            disabled: true,
            title: "Check complete",
            "aria-label": "Check complete"
          }, /*#__PURE__*/React.createElement(Icon, {
            name: "check",
            size: 15
          }));
        }
        return /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          onClick: onClick,
          title: title,
          "aria-label": "Re-check for updates"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "refresh-cw",
          size: 15
        }));
      }

      /* Remote digest cell — the evidence behind the Update verdict. Same-as-running
   is deliberately quiet; a differing digest carries the warn tone the forensics
   vocabulary uses (forensics.css .hash.diff), and “no answer” (policy skipped
   the check, or it failed) reads as absent rather than as “same”. */
      function RemoteDigest({
                              im
                            }) {
        const none = !im.remote || im.remote === "—";
        if (none) {
          return /*#__PURE__*/React.createElement("span", {
            className: "dg none",
            title: im.checkError ? "No answer — " + im.checkError : im.checkNote || "Not resolved"
          }, "\u2014");
        }
        const diff = fmtDigest(im.remote) !== fmtDigest(im.running);
        return /*#__PURE__*/React.createElement("span", {
          className: "dg" + (diff ? " diff" : ""),
          title: diff ? "Registry resolves this reference to a different digest — a refresh would move to it." : "Registry resolves to the digest already running."
        }, diff ? fmtDigest(im.remote) : "same");
      }

      function Resources({
                           data,
                           onPreflight,
                           onToast,
                           onNav,
                           onOpenResource
                         }) {
        const [tab, setTab] = _useStateRes("networks");
        const [q, setQ] = _useStateRes("");
        const [safeOnly, setSafeOnly] = _useStateRes(false);
        const [failedOnly, setFailedOnly] = _useStateRes(false);
        // Re-check state machine + the per-row result it writes back.
        const [checks, setChecks] = _useStateRes({});
        const [rechecked, setRechecked] = _useStateRes({});
        // Sortable headers (review 4.2): unsorted → asc → desc → unsorted.
        const [sort, setSort] = _useStateRes({
          key: null,
          dir: 1
        });
        const onSort = k => setSort(s => s.key !== k ? {
          key: k,
          dir: 1
        } : s.dir === 1 ? {
          key: k,
          dir: -1
        } : {
          key: null,
          dir: 1
        });
        const r = data.resources;

        /* The images table is the first Resources table wide enough to overflow, so the
     pinned-Actions edge shadow must be re-evaluated when the tab changes (App's
     scan only re-runs per view). One post-commit resize tick is all the existing
     handler needs — without it the pinned column clips digits with no affordance. */
        _useEffectRes(() => {
          const raf = requestAnimationFrame(() => window.dispatchEvent(new Event("resize")));
          return () => cancelAnimationFrame(raf);
        }, [tab, q, safeOnly, failedOnly]);
        const runCheck = im => {
          if (checks[im.ref]) return;
          setChecks(s => ({
            ...s,
            [im.ref]: "running"
          }));
          setTimeout(() => {
            const failed = !!im.failureClass;
            setRechecked(s => ({
              ...s,
              [im.ref]: failed ? {
                lastChecked: "failed just now",
                checkedAgo: 0
              } : {
                lastChecked: "just now",
                checkedAgo: 0,
                checkNote: null,
                remote: im.remote && im.remote !== "—" ? im.remote : im.running
              }
            }));
            if (failed) {
              setChecks(s => {
                const n = {
                  ...s
                };
                delete n[im.ref];
                return n;
              });
              onToast && onToast({
                kind: "danger",
                icon: "lock",
                title: "Check failed for " + im.ref,
                msg: (im.checkError || "Registry authentication failed") + " — Runhold can’t see whether an update exists.",
                actions: onNav ? [{
                  label: "Registry settings",
                  icon: "arrow-up-right",
                  onClick: () => onNav("settings")
                }] : undefined
              });
            } else {
              setChecks(s => ({
                ...s,
                [im.ref]: "done"
              }));
              setTimeout(() => setChecks(s => {
                const n = {
                  ...s
                };
                delete n[im.ref];
                return n;
              }), 2600);
            }
          }, 1100);
        };
        const open = (kind, obj) => mode => onOpenResource && onOpenResource(kind, obj, mode);
        const ql = q.trim().toLowerCase();
        const nameOf = x => x.name || x.ref || "";
        const isRemovable = (t, x) => t === "volumes" ? x.reclaim && !x.protected : t === "images" ? false : !!x.removable;
        const filterRows = (t, arr) => arr.filter(x => (!ql || (nameOf(x) + " " + (x.driver || "") + " " + (x.scope || "") + " " + (x.registry || "") + " " + (x.platform || "") + " " + (x.policy || "")).toLowerCase().includes(ql)) && (!safeOnly || isRemovable(t, x)) && (!failedOnly || t !== "images" || !!x.failureClass));

        // Re-check results are merged before filter + sort so “Last checked” sorts on
        // what the row actually shows.
        const source = tab === "images" ? r.images.map(im => ({
          ...im,
          ...(rechecked[im.ref] || {})
        })) : r[tab];
        const rows = sortRows(filterRows(tab, source), sort);
        const isEmpty = rows.length === 0;
        const supportsSafe = tab !== "images";
        const failedCount = r.images.filter(im => !!im.failureClass).length;
        const changeTab = id => {
          setTab(id);
          setSafeOnly(false);
          setFailedOnly(false);
          setSort({
            key: null,
            dir: 1
          });
        };
        const clearAll = () => {
          setQ("");
          setSafeOnly(false);
          setFailedOnly(false);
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
        }, r[t.id].length)))), /*#__PURE__*/React.createElement(FilterBar, {
          label: "Filter " + tab,
          shown: rows.length,
          total: r[tab].length,
          dirty: q !== "" || safeOnly || failedOnly,
          onClear: clearAll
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
        }, r[tab].filter(x => isRemovable(tab, x)).length)), tab === "images" && failedCount > 0 && /*#__PURE__*/React.createElement("button", {
          className: "chip" + (failedOnly ? " on" : ""),
          "aria-pressed": failedOnly,
          onClick: () => setFailedOnly(v => !v)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "lock",
          size: 13
        }), "Check failed", /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, failedCount))), isEmpty ? /*#__PURE__*/React.createElement(Empty, {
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
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement(SortTh, {
          label: "Name",
          k: "name",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement(SortTh, {
          label: "Driver",
          k: "driver",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Scope"), /*#__PURE__*/React.createElement("th", null, "Attachable"), /*#__PURE__*/React.createElement("th", null, "Internal"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Used by",
          k: "usedBy",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(n => /*#__PURE__*/React.createElement("tr", {
          key: n.name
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
        }, n.usedBy == null ? /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "?") : n.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Safe to remove?"
        }, /*#__PURE__*/React.createElement(SafeCell, {
          state: n.safety
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          label: n.name,
          safety: n.safety,
          removable: n.removable,
          onOpen: open("network", n),
          onRemove: () => onPreflight({
            kind: "network",
            name: n.name
          })
        })))))), tab === "volumes" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement(SortTh, {
          label: "Name",
          k: "name",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Driver"), /*#__PURE__*/React.createElement("th", null, "Mountpoint"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Used by",
          k: "usedBy",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Last seen used"), /*#__PURE__*/React.createElement("th", null, "Protected?"), /*#__PURE__*/React.createElement("th", null, "Reclaim candidate?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(v => /*#__PURE__*/React.createElement("tr", {
          key: v.name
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
          label: v.name,
          safety: v.safety,
          removable: v.reclaim || v.protectedRemovable,
          onOpen: open("volume", v),
          onRemove: () => onPreflight({
            kind: "volume",
            name: v.name,
            protected: v.protected
          })
        })))))), tab === "configs" && /*#__PURE__*/React.createElement("table", {
          className: "tbl flip"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement(SortTh, {
          label: "Name",
          k: "name",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Created"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Used by services",
          k: "usedBy",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Labels"), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(c => /*#__PURE__*/React.createElement("tr", {
          key: c.name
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
          state: c.safety
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          label: c.name,
          safety: c.safety,
          removable: c.removable,
          onOpen: open("config", c),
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
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement(SortTh, {
          label: "Name",
          k: "name",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Created"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Used by services",
          k: "usedBy",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Labels"), /*#__PURE__*/React.createElement("th", null, "Safe to remove?"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(s => /*#__PURE__*/React.createElement("tr", {
          key: s.name
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, s.name), /*#__PURE__*/React.createElement("td", {
          "data-label": "Created",
          className: "subtle"
        }, s.created), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by services",
          className: "num"
        }, s.usedBy == null ? /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "?") : s.usedBy), /*#__PURE__*/React.createElement("td", {
          "data-label": "Labels"
        }, /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Safe to remove?"
        }, /*#__PURE__*/React.createElement(SafeCell, {
          state: s.safety
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement(ResActions, {
          label: s.name,
          safety: s.safety,
          removable: s.removable,
          onOpen: open("secret", s),
          onRemove: () => onPreflight({
            kind: "secret",
            name: s.name
          })
        }))))))), tab === "images" && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "res-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "eye",
          size: 14
        }), "Checks are monitor-only \u2014 re-checking reads the registry and never changes what is running."), /*#__PURE__*/React.createElement("table", {
          className: "tbl flip imgtbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement(SortTh, {
          label: "Reference",
          k: "ref",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement(SortTh, {
          label: "Registry",
          k: "registry",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Update state"), /*#__PURE__*/React.createElement("th", null, "Release"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Size",
          k: "size",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", null, "Failure"), /*#__PURE__*/React.createElement("th", null, "Policy source"), /*#__PURE__*/React.createElement("th", null, "Running digest"), /*#__PURE__*/React.createElement("th", null, "Remote digest"), /*#__PURE__*/React.createElement(SortTh, {
          label: "Last checked",
          k: "checkedAgo",
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement(SortTh, {
          label: "Used by",
          k: "usedBy",
          num: true,
          sort: sort,
          onSort: onSort
        }), /*#__PURE__*/React.createElement("th", {
          className: "col-actions",
          style: {
            width: 132
          }
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, rows.map(im => /*#__PURE__*/React.createElement("tr", {
          key: im.ref
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead mono",
          style: {
            fontSize: "var(--text-sm)"
          }
        }, im.ref, im.platform && /*#__PURE__*/React.createElement("span", {
          className: "im-plat mono"
        }, im.platform)), /*#__PURE__*/React.createElement("td", {
          "data-label": "Registry",
          className: "subtle mono",
          style: {
            fontSize: "var(--text-caption)"
          }
        }, im.registry || "—"), /*#__PURE__*/React.createElement("td", {
          "data-label": "Update state"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: im.update,
          from: im.from,
          to: im.to
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Release"
        }, /*#__PURE__*/React.createElement(ReleasePill, {
          release: im.release
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Size",
          className: "num"
        }, im.size), /*#__PURE__*/React.createElement("td", {
          "data-label": "Failure"
        }, im.failureClass ? /*#__PURE__*/React.createElement("span", {
          className: "failure-chip mono",
          title: im.release && im.release.failureDetail || im.checkError || undefined
        }, im.failureClass) : /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Policy source",
          className: "subtle"
        }, im.policySource || "—"), /*#__PURE__*/React.createElement("td", {
          "data-label": "Running digest"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dg"
        }, fmtDigest(im.running))), /*#__PURE__*/React.createElement("td", {
          "data-label": "Remote digest"
        }, /*#__PURE__*/React.createElement(RemoteDigest, {
          im: im
        })), /*#__PURE__*/React.createElement("td", {
          "data-label": "Last checked"
        }, checks[im.ref] === "running" ? /*#__PURE__*/React.createElement("span", {
          className: "lc checking",
          "aria-live": "polite"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "loader",
          size: 12,
          className: "m-spin"
        }), "checking\u2026") : /*#__PURE__*/React.createElement("span", {
          className: "lc" + (im.checkError ? " fail" : "") + (im.checkedAgo == null ? " none" : ""),
          title: im.checkError || im.checkNote || undefined
        }, im.lastChecked || "—")), /*#__PURE__*/React.createElement("td", {
          "data-label": "Used by",
          className: "num"
        }, im.usedBy), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, /*#__PURE__*/React.createElement("div", {
          className: "qa",
          role: "toolbar",
          "aria-label": "Actions for " + im.ref
        }, /*#__PURE__*/React.createElement(CheckBtn, {
          state: checks[im.ref],
          onClick: () => runCheck(im),
          title: im.update === "pinned" ? "Re-check for updates — policy skips this tag; a check still reports what it resolves to" : "Re-check for updates"
        }), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Inspect JSON",
          "aria-label": "Inspect JSON",
          onClick: () => open("image", im)("inspect")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-json",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          title: "Show consumers",
          "aria-label": "Show consumers",
          onClick: () => open("image", im)("consumers")
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "share-2",
          size: 15
        }))))))))))));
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

      /* Settings — "boring and not used daily" (activity-settings.md). Sections:
   Authentication / RBAC / Agents / Registries / Notifications / Maintenance
   config source / Terminal policy / Audit sinks / Appearance. Appearance owns
   the theme selector (theming-and-i18n.md → "lives under Settings → Appearance").

   The panel height is content-driven: sections carry different amounts of
   configuration, so each renders at its own natural height. Appearance is
   fully interactive; Registries shows a real-shaped read-only surface (no
   in-console editor — config is file-defined). Notifications, Terminal
   policy, and Audit sinks demonstrate the in-panel empty state for
   file-defined or deferred config; the remainder are honest placeholders. */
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

      /* Section header: title + description on the left, optional action on the right. */
      function SecHead({
                         title,
                         desc,
                         action
                       }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "set-sechead"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "h"
        }, title), desc && /*#__PURE__*/React.createElement("div", {
          className: "d"
        }, desc)), action && /*#__PURE__*/React.createElement("div", {
          className: "right"
        }, action));
      }

      /* A single labelled control row (label + help on the left, control on the right). */
      function SetRow({
                        label,
                        help,
                        children
                      }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "set-row"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "set-label"
        }, label), help && /*#__PURE__*/React.createElement("div", {
          className: "set-help"
        }, help)), children);
      }

      function Seg({
                     options,
                     value,
                     onChange,
                     ariaLabel
                   }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "seg",
          role: "radiogroup",
          "aria-label": ariaLabel
        }, options.map(([v, lbl, ic]) => /*#__PURE__*/React.createElement("button", {
          key: v,
          role: "radio",
          "aria-checked": value === v,
          className: "seg-btn" + (value === v ? " on" : ""),
          onClick: () => onChange(v)
        }, ic && /*#__PURE__*/React.createElement(Icon, {
          name: ic,
          size: 14
        }), lbl)));
      }

      function Switch({
                        checked,
                        onChange,
                        label
                      }) {
        return /*#__PURE__*/React.createElement("button", {
          role: "switch",
          "aria-checked": checked,
          "aria-label": label,
          className: "switch" + (checked ? " on" : ""),
          onClick: () => onChange(!checked)
        }, /*#__PURE__*/React.createElement("span", {
          className: "knob"
        }));
      }

      /* ---- Appearance ---------------------------------------------------------- */
      function AppearanceSection({
                                   theme,
                                   onTheme,
                                   reducedMotion,
                                   onReducedMotion,
                                   density,
                                   onDensity
                                 }) {
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
          title: "Appearance",
          desc: "Personal display preferences, stored per browser \u2014 they never change cluster configuration."
        }), /*#__PURE__*/React.createElement(SetRow, {
          label: "Theme",
          help: "System follows your device appearance; Light and Dark override it."
        }, /*#__PURE__*/React.createElement(Seg, {
          ariaLabel: "Theme",
          value: theme,
          onChange: onTheme,
          options: [["system", "System", "monitor"], ["light", "Light", "sun"], ["dark", "Dark", "moon"]]
        })), /*#__PURE__*/React.createElement(SetRow, {
          label: "Reduce motion",
          help: "Skeleton shimmer and transitions degrade to fades; the runtime panel appears instantly. Defaults to your system preference."
        }, /*#__PURE__*/React.createElement(Switch, {
          label: "Reduce motion",
          checked: reducedMotion,
          onChange: onReducedMotion
        })), /*#__PURE__*/React.createElement(SetRow, {
          label: "Density",
          help: "Comfortable spacing suits most operators; compact fits more rows on screen."
        }, /*#__PURE__*/React.createElement(Seg, {
          ariaLabel: "Density",
          value: density,
          onChange: onDensity,
          options: [["comfortable", "Comfortable"], ["compact", "Compact"]]
        })));
      }

      /* ---- Registries — content-rich table surface ----------------------------- */
      const REGISTRIES = [{
        host: "docker.io",
        auth: "Anonymous",
        scope: "Library + public",
        images: 3,
        status: "ok"
      }, {
        host: "dhi.io",
        auth: "Token",
        scope: "Hardened base images",
        images: 1,
        status: "ok"
      }, {
        host: "ghcr.io/acme",
        auth: "PAT",
        scope: "acme private",
        images: 1,
        status: "danger",
        note: "401 — token expired"
      }];

      function RegistriesSection() {
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
          title: "Registries",
          desc: "Registries Runhold pulls from to check for digest updates, configured via the controller's config file \u2014 there is no in-console editor. Anonymous registries need no secret; private ones authenticate with a token or PAT stored as a cluster secret."
        }), /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap",
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Registry"), /*#__PURE__*/React.createElement("th", null, "Auth"), /*#__PURE__*/React.createElement("th", null, "Scope"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Images"), /*#__PURE__*/React.createElement("th", null, "Status"))), /*#__PURE__*/React.createElement("tbody", null, REGISTRIES.map(r => /*#__PURE__*/React.createElement("tr", {
          key: r.host
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            fontFamily: "var(--font-mono)"
          }
        }, r.host)), /*#__PURE__*/React.createElement("td", null, r.auth), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, r.scope), /*#__PURE__*/React.createElement("td", {
          className: "num"
        }, r.images), /*#__PURE__*/React.createElement("td", null, r.status === "danger" ? /*#__PURE__*/React.createElement(Pill, {
          variant: "danger"
        }, r.note) : /*#__PURE__*/React.createElement(Pill, {
          variant: "ok"
        }, "Connected"))))))), /*#__PURE__*/React.createElement("div", {
          className: "card-b scope",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 14
        }), /*#__PURE__*/React.createElement("span", null, "Tokens are stored as cluster secrets and never displayed. A failing registry only blocks update checks for its own images.")));
      }

      /* ---- Terminal policy — policy is file-defined, so what this section offers
   is the live sessions it produced plus the one intervention over them.
   Session contents are never recorded, permanently, not just "not yet
   implemented" — see AGENTS.md "Never log/store/export ... terminal session
   contents." No recording-level control is ever offered here. */
      const TERMINAL_SESSIONS = [{
        id: "4f1c0a2e",
        container: "jellyfin",
        node: "castor",
        owner: "roberto",
        shell: "/bin/bash",
        state: "attached",
        started: "18m ago",
        lastInput: "40s ago"
      }, {
        id: "7b2d5e14",
        container: "qbittorrent",
        node: "pollux",
        owner: "roberto",
        shell: "/bin/sh",
        state: "detached",
        started: "2h ago",
        lastInput: "26m ago"
      }];

      function TerminalSection({
                                 onEndSession
                               }) {
        const [ended, setEnded] = React.useState({});
        const end = t => onEndSession && onEndSession(t, () => setEnded(e => ({
          ...e,
          [t.id]: true
        })));
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
          title: "Terminal policy",
          desc: "Governs in-browser shell access to containers. Admin-only."
        }), /*#__PURE__*/React.createElement("div", {
          className: "set-help",
          style: {
            marginTop: "var(--space-2)"
          }
        }, "Session policy \u2014 shell candidates, idle timeout, lifetime and limits \u2014 is file-defined and read at startup. This page lists what is running now."), /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap",
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Container"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "Owner"), /*#__PURE__*/React.createElement("th", null, "Shell"), /*#__PURE__*/React.createElement("th", null, "State"), /*#__PURE__*/React.createElement("th", null, "Started"), /*#__PURE__*/React.createElement("th", null, "Last input"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions"
        }, "Actions"))), /*#__PURE__*/React.createElement("tbody", null, TERMINAL_SESSIONS.map(s => /*#__PURE__*/React.createElement("tr", {
          key: s.id
        }, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead"
        }, s.container), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, s.node), /*#__PURE__*/React.createElement("td", null, s.owner), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            fontFamily: "var(--font-mono)"
          }
        }, s.shell)), /*#__PURE__*/React.createElement("td", null, ended[s.id] ? /*#__PURE__*/React.createElement(Pill, {
          variant: "danger"
        }, "ended") : s.state === "attached" ? /*#__PURE__*/React.createElement(Pill, {
          variant: "ok"
        }, "attached") : /*#__PURE__*/React.createElement(Pill, {
          variant: "neutral"
        }, "detached")), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, s.started), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, s.lastInput), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, ended[s.id] ? /*#__PURE__*/React.createElement("span", {
          style: {
            color: "var(--fg-faint)",
            fontSize: "var(--text-caption)"
          }
        }, "Session ended") : /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "btn danger sm",
          onClick: () => end(s),
          "aria-label": "End session on " + s.container
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "log-out",
          size: 13
        }), "End session"))))))), /*#__PURE__*/React.createElement("div", {
          className: "card-b scope",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 14
        }), /*#__PURE__*/React.createElement("span", null, "Only the identity that started a session may attach to it; any admin may see one here and end it. Ending stops Runhold managing the session and asks the node agent to detach \u2014 it does not terminate the container process. Session contents are never recorded.")));
      }

      /* ---- Agents — the enrolment / fleet surface ------------------------------
   Deliberately NOT a second agent-health page: Nodes is where an operator reads
   whether a node's agent is reachable. This list is keyed by ENROLLED AGENT, so
   it is the only surface that can show an agent bound to no node (`tethys`) —
   the Nodes page is keyed by node and hides that row entirely. The topbar
   diagnostics roll-up counts the same list, so the two always agree.

   The agent build target comes from the controller build; skew against it is
   only visible on a fleet view, which is why it is a column here. */
      const AGENT_TARGET_VERSION = "0.9.0";

      /* Last error is a verbatim command/transport message of arbitrary length, so it
   is a click-to-expand disclosure rather than a tooltip: .has-tip is
   white-space: nowrap and would run a daemon-socket error off the viewport.
   Expanding also lets the message be copied, which is what an operator
   actually does with it. */
      function AgentError({
                            agent,
                            open,
                            onToggle
                          }) {
        if (!agent.lastError) return /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\u2014");
        return /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "agent-err",
          "aria-expanded": open,
          onClick: onToggle,
          "aria-label": (open ? "Hide" : "Show") + " last error for " + agent.hostname
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-alert",
          size: 13
        }), /*#__PURE__*/React.createElement("span", {
          className: "agent-err-t"
        }, agent.lastError), /*#__PURE__*/React.createElement(Icon, {
          name: open ? "chevron-up" : "chevron-down",
          size: 13
        }));
      }

      function AgentsSection({
                               data,
                               onRevokeAgent
                             }) {
        const agents = data && data.agents || [];
        const [open, setOpen] = React.useState(null);
        const [revoked, setRevoked] = React.useState({});
        const revoke = a => onRevokeAgent && onRevokeAgent(a, () => setRevoked(r => ({
          ...r,
          [a.id]: true
        })));
        const unbound = agents.filter(a => !a.node).length;
        const skewed = agents.filter(a => a.version !== AGENT_TARGET_VERSION).length;
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
          title: "Agents",
          desc: "Enrolment and lifecycle for the node agents. " + agents.length + " enrolled · target build " + AGENT_TARGET_VERSION + "."
        }), /*#__PURE__*/React.createElement("div", {
          className: "set-help",
          style: {
            marginTop: "var(--space-2)"
          }
        }, "Agent ", /*#__PURE__*/React.createElement("b", null, "health"), " is read on ", /*#__PURE__*/React.createElement("b", null, "Nodes"), " \u2014 this page is the fleet: who is enrolled, on what build, and bound to which node. The heartbeat threshold that turns an agent Offline is defined here and only here, so the threshold this page configures is the one Nodes renders."), (unbound > 0 || skewed > 0) && /*#__PURE__*/React.createElement("div", {
          className: "card-b scope",
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 14
        }), /*#__PURE__*/React.createElement("span", null, unbound > 0 && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("b", null, unbound, " enrolled agent", unbound > 1 ? "s" : "", " bound to no node."), " An agent can be enrolled before it joins the Swarm, or outlive the node it ran on \u2014 either way it still holds a credential, so it is counted and listed here rather than hidden. "), skewed > 0 && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("b", null, skewed, " on an older build than the controller."), " Version skew is not an error; it is an upgrade Runhold has not been told to make."))), /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap",
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Hostname"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "Status"), /*#__PURE__*/React.createElement("th", null, "Build"), /*#__PURE__*/React.createElement("th", null, "Enrolled"), /*#__PURE__*/React.createElement("th", null, "Last seen"), /*#__PURE__*/React.createElement("th", null, "Last error"), /*#__PURE__*/React.createElement("th", {
          className: "col-actions"
        }, "Action"))), /*#__PURE__*/React.createElement("tbody", null, agents.map(a => /*#__PURE__*/React.createElement(React.Fragment, {
          key: a.id
        }, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", {
          scope: "row",
          className: "rowhead mono"
        }, a.hostname), /*#__PURE__*/React.createElement("td", null, a.node ? /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            color: "var(--fg-muted)"
          }
        }, a.node) : /*#__PURE__*/React.createElement(Pill, {
          variant: "warn"
        }, "not bound")), /*#__PURE__*/React.createElement("td", null, revoked[a.id] ? /*#__PURE__*/React.createElement(Pill, {
          variant: "danger"
        }, "Revoked") : /*#__PURE__*/React.createElement(AgentPill, {
          status: a.status
        })), /*#__PURE__*/React.createElement("td", null, /*#__PURE__*/React.createElement("span", {
          className: "mono",
          style: {
            color: "var(--fg-muted)"
          }
        }, a.version), a.version !== AGENT_TARGET_VERSION && /*#__PURE__*/React.createElement("span", {
          className: "agent-skew",
          title: "Controller build is " + AGENT_TARGET_VERSION
        }, "outdated")), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, a.enrolled), /*#__PURE__*/React.createElement("td", {
          style: {
            color: "var(--fg-muted)"
          }
        }, a.lastSeen), /*#__PURE__*/React.createElement("td", {
          className: "agent-err-cell"
        }, /*#__PURE__*/React.createElement(AgentError, {
          agent: a,
          open: open === a.id,
          onToggle: () => setOpen(o => o === a.id ? null : a.id)
        })), /*#__PURE__*/React.createElement("td", {
          className: "col-actions"
        }, revoked[a.id] ? /*#__PURE__*/React.createElement("span", {
          style: {
            color: "var(--fg-faint)",
            fontSize: "var(--text-caption)"
          }
        }, "Credential revoked") : /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "btn danger sm",
          onClick: () => revoke(a),
          "aria-label": "Revoke credential for " + a.hostname
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "key-round",
          size: 13
        }), "Revoke"))), open === a.id && a.lastError && /*#__PURE__*/React.createElement("tr", {
          className: "agent-err-row"
        }, /*#__PURE__*/React.createElement("td", {
          colSpan: 8
        }, /*#__PURE__*/React.createElement("div", {
          className: "agent-err-full"
        }, /*#__PURE__*/React.createElement("div", {
          className: "k"
        }, "Last error reported by ", /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, a.hostname)), /*#__PURE__*/React.createElement("pre", {
          className: "agent-err-pre"
        }, a.lastError), /*#__PURE__*/React.createElement(Copyable, {
          value: a.lastError,
          what: "Error message"
        }))))))))), /*#__PURE__*/React.createElement("div", {
          className: "card-b scope",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 14
        }), /*#__PURE__*/React.createElement("span", null, "Errors are reported verbatim as the agent received them \u2014 Runhold does not rewrite a daemon or transport message, because the exact text is the diagnostic. Revoking an agent's credential is an admin action behind a confirmation; re-enrolling the same hostname issues a new token.")));
      }

      /* ---- Notifications — file-defined config, no in-console editor ----------- */
      function NotificationsSection() {
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
          title: "Notifications",
          desc: "Where Runhold sends operational alerts. Channels and routing are file-defined configuration \u2014 there is no in-console editor."
        }), /*#__PURE__*/React.createElement(SetEmpty, {
          icon: "bell",
          title: "File-defined configuration",
          body: "Configured via the controller's notifications: YAML \u2014 Email, Webhook, Gotify, and Apprise channels, with dedup and per-job routing."
        }));
      }

      /* ---- In-panel empty state ------------------------------------------------- */
      function SetEmpty({
                          icon,
                          title,
                          body,
                          cta
                        }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "set-empty"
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
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "plus",
          size: 14
        }), cta));
      }

      function Settings({
                          data,
                          initialSection,
                          theme,
                          onTheme,
                          reducedMotion,
                          onReducedMotion,
                          density,
                          onDensity,
                          onRevokeAgent,
                          onEndSession
                        }) {
        const [section, setSection] = React.useState(initialSection || "appearance");
        const meta = SETTINGS_SECTIONS.find(s => s.id === section);

        function renderSection() {
          switch (section) {
            case "appearance":
              return /*#__PURE__*/React.createElement(AppearanceSection, {
                theme,
                onTheme,
                reducedMotion,
                onReducedMotion,
                density,
                onDensity
              });
            case "registries":
              return /*#__PURE__*/React.createElement(RegistriesSection, null);
            case "agents":
              return /*#__PURE__*/React.createElement(AgentsSection, {
                data: data,
                onRevokeAgent: onRevokeAgent
              });
            case "terminal":
              return /*#__PURE__*/React.createElement(TerminalSection, {
                onEndSession: onEndSession
              });
            case "notifications":
              return /*#__PURE__*/React.createElement(NotificationsSection, null);
            case "audit":
              return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
                title: "Audit sinks",
                desc: "Forward the audit log to an external system for retention and compliance. The in-console log is always available regardless of sinks."
              }), /*#__PURE__*/React.createElement(SetEmpty, {
                icon: "archive",
                title: "No audit sinks configured",
                body: "Every privileged action is still recorded in the console audit log. Add a sink to stream those events to syslog, an S3 bucket, or an HTTP endpoint.",
                cta: "Add sink"
              }));
            default:
              return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement(SecHead, {
                title: meta.label,
                desc: "Part of the settings information architecture from the spec."
              }), /*#__PURE__*/React.createElement(SetEmpty, {
                icon: meta.icon,
                title: meta.label,
                body: "Part of the settings information architecture from the spec \u2014 a placeholder for the real configuration surface."
              }));
          }
        }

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
        }, /*#__PURE__*/React.createElement("div", {
          className: "card-b"
        }, renderSection()))));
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

      /* Sidebar + Topbar for the Runhold console.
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

      /* Shared dismiss behaviour for the dropdowns below: outside click, Escape and
   resize all close. */
      function usePopoverDismiss(open, close, refs) {
        React.useEffect(() => {
          if (!open) return;
          const inside = t => refs.some(r => r.current && r.current.contains(t));
          const onDoc = e => {
            if (!inside(e.target)) close();
          };
          const onKey = e => {
            if (e.key === "Escape") close();
          };
          document.addEventListener("mousedown", onDoc);
          document.addEventListener("keydown", onKey, true);
          window.addEventListener("resize", close);
          return () => {
            document.removeEventListener("mousedown", onDoc);
            document.removeEventListener("keydown", onKey, true);
            window.removeEventListener("resize", close);
          };
        }, [open, close, refs]);
      }

      /* ═══ DEBUG ONLY — NOT PART OF THE PRODUCT ════════════════════════════════
   Sidebar demo-state switch: it fakes controller connectivity so this UI kit
   can be driven without a controller behind it (it keeps the connection-loss
   simulation that used to live on the health pill's click, now that the pill
   opens the real diagnostics menu). Do NOT ship this in production — no
   operator-facing control may fake connectivity.
   ════════════════════════════════════════════════════════════════════════ */
      const SHELL_MODES = [["auto", "Shell found (/bin/bash)", "First policy candidate exists — the normal path."], ["fallback", "Fallback (/bin/sh)", "bash missing, sh found — attach falls through the probe order."], ["none", "No shell found", "Every candidate missing — recovery state with a custom command."]];

      function DemoStatePanel({
                                connLost,
                                onToggleConn,
                                shellMode,
                                onSetShellMode
                              }) {
        const [open, setOpen] = React.useState(false);
        const btnRef = React.useRef(null);
        const popRef = React.useRef(null);
        const close = React.useCallback(() => setOpen(false), []);
        usePopoverDismiss(open, close, React.useMemo(() => [btnRef, popRef], []));
        const pick = lost => {
          if (lost !== connLost) onToggleConn();
          setOpen(false);
        };
        return /*#__PURE__*/React.createElement("div", {
          className: "demo-wrap"
        }, /*#__PURE__*/React.createElement("button", {
          ref: btnRef,
          className: "demo-btn" + (open ? " open" : ""),
          onClick: () => setOpen(o => !o),
          "aria-haspopup": "menu",
          "aria-expanded": open,
          title: "Demo state \u2014 UI-kit only"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "flask-conical",
          size: 16
        }), /*#__PURE__*/React.createElement("span", {
          className: "lbl"
        }, "Demo state"), /*#__PURE__*/React.createElement("span", {
          className: "demo-dot" + (connLost ? " bad" : "")
        })), open && /*#__PURE__*/React.createElement("div", {
          ref: popRef,
          className: "demo-menu",
          role: "menu",
          "aria-label": "Demo state"
        }, /*#__PURE__*/React.createElement("div", {
          className: "demo-hd"
        }, "Controller connectivity"), /*#__PURE__*/React.createElement("button", {
          role: "menuitemradio",
          "aria-checked": !connLost,
          className: "demo-item" + (!connLost ? " on" : ""),
          onClick: () => pick(false)
        }, /*#__PURE__*/React.createElement("span", {
          className: "demo-dot"
        }), "Connected", /*#__PURE__*/React.createElement("span", {
          className: "demo-check"
        }, !connLost && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 15
        }))), /*#__PURE__*/React.createElement("button", {
          role: "menuitemradio",
          "aria-checked": connLost,
          className: "demo-item" + (connLost ? " on" : ""),
          onClick: () => pick(true)
        }, /*#__PURE__*/React.createElement("span", {
          className: "demo-dot bad"
        }), "Controller unreachable", /*#__PURE__*/React.createElement("span", {
          className: "demo-check"
        }, connLost && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 15
        }))), /*#__PURE__*/React.createElement("div", {
          className: "demo-hd",
          style: {
            marginTop: "var(--space-2)"
          }
        }, "Terminal shell detection"), SHELL_MODES.map(([id, label, desc]) => /*#__PURE__*/React.createElement("button", {
          key: id,
          role: "menuitemradio",
          "aria-checked": shellMode === id,
          title: desc,
          className: "demo-item" + (shellMode === id ? " on" : ""),
          onClick: () => {
            onSetShellMode(id);
            setOpen(false);
          }
        }, /*#__PURE__*/React.createElement("span", {
          className: "demo-dot" + (id === "none" ? " bad" : id === "fallback" ? " warn" : "")
        }), label, /*#__PURE__*/React.createElement("span", {
          className: "demo-check"
        }, shellMode === id && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 15
        })))), /*#__PURE__*/React.createElement("div", {
          className: "demo-foot"
        }, "Simulates the offline path (banner, cached data, disabled mutations) and what the terminal's automatic shell probe finds. Kit-only control.")));
      }

      function Sidebar({
                         view,
                         onNav,
                         problemCount,
                         navOpen,
                         onClose,
                         connLost,
                         onToggleConn,
                         shellMode,
                         onSetShellMode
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
          alt: "Runhold"
        }), /*#__PURE__*/React.createElement("span", {
          className: "wm"
        }, "Run", /*#__PURE__*/React.createElement("b", null, "hold")), /*#__PURE__*/React.createElement("button", {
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
        }), /*#__PURE__*/React.createElement(DemoStatePanel, {
          connLost: connLost,
          onToggleConn: onToggleConn,
          shellMode: shellMode,
          onSetShellMode: onSetShellMode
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

      /* Diagnostics dropdown on the health pill — read-only detail behind the
   one-word connectivity summary: controller readiness, event-stream state,
   how stale the cached data is, agent roll-up, last scan. No actions: it
   explains the pill, it never changes state. */
      function HealthMenu({
                            connLost,
                            freshness,
                            agentSummary
                          }) {
        const sections = [{
          title: "Controller readiness",
          rows: [["Database", connLost ? "unreachable" : "answering · 0.8 ms"], ["Version", "v0.7.0-demo"], ["Uptime", "6h"], ["Audit sinks", "1 delivering"]]
        }, {
          title: "Event stream",
          rows: [["State", connLost ? "reconnecting" : "connected"], ["Last heartbeat", connLost ? "38s ago" : "just now"]]
        }, {
          title: "Cached data",
          note: "Updated " + freshness
        }, {
          title: "Agents",
          note: agentSummary
        }, {
          title: "Last scan",
          note: "partial · 12m ago"
        }];
        return /*#__PURE__*/React.createElement("div", {
          className: "hm-menu",
          role: "dialog",
          "aria-label": "Controller diagnostics"
        }, sections.map((s, i) => /*#__PURE__*/React.createElement("div", {
          className: "hm-sec",
          key: s.title
        }, i > 0 && /*#__PURE__*/React.createElement("div", {
          className: "hm-sep",
          role: "separator"
        }), /*#__PURE__*/React.createElement("div", {
          className: "hm-hd"
        }, s.title), s.rows ? s.rows.map(([k, v]) => /*#__PURE__*/React.createElement("div", {
          className: "hm-row",
          key: k
        }, /*#__PURE__*/React.createElement("span", {
          className: "hm-k"
        }, k), /*#__PURE__*/React.createElement("span", {
          className: "hm-v"
        }, v))) : /*#__PURE__*/React.createElement("div", {
          className: "hm-note"
        }, s.note))));
      }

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
                        agentSummary,
                        onRefreshData
                      }) {
        const [healthOpen, setHealthOpen] = React.useState(false);
        const healthBtnRef = React.useRef(null);
        const healthPopRef = React.useRef(null);
        const closeHealth = React.useCallback(() => setHealthOpen(false), []);
        usePopoverDismiss(healthOpen, closeHealth, React.useMemo(() => [healthBtnRef, healthPopRef], []));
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
        })), /*#__PURE__*/React.createElement("div", {
          className: "health-wrap"
        }, /*#__PURE__*/React.createElement("button", {
          ref: healthBtnRef,
          className: "health" + (connLost ? " bad" : ""),
          onClick: () => setHealthOpen(o => !o),
          "aria-haspopup": "dialog",
          "aria-expanded": healthOpen,
          title: "Controller connectivity \u2014 click for diagnostics",
          "aria-label": connLost ? "Controller unreachable" : "Controller connected"
        }, /*#__PURE__*/React.createElement("span", {
          className: "dot"
        }), connLost ? "Controller unreachable" : "Connected", /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13,
          className: "faint"
        })), healthOpen && /*#__PURE__*/React.createElement("div", {
          ref: healthPopRef
        }, /*#__PURE__*/React.createElement(HealthMenu, {
          connLost: connLost,
          freshness: freshness,
          agentSummary: agentSummary
        }))), /*#__PURE__*/React.createElement("div", {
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
   <TimePicker> — Runhold design-system time component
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

      /* Workload Detail — the service/application-level view (workloads.md § Workload
   Detail). Redesigned as a single scrollable page: a sticky identity + action
   band, then state-specific troubleshooting signals, then grouped spec sections
   (Image & update · Identity · Placement · Runtime · Configuration · Instances ·
   Activity · Timeline). Layout/grouping is the design pass's; the product rules
   (observe-not-author, agent-offline safety, instances→Container Detail) are the
   spec's. */
      const {
        useState: _useStateDet
      } = React;

      function modeLabel(w) {
        if (w.mode === "job") return "Job (run-to-completion)";
        if (w.mode === "global") return "Global";
        return "Replicated";
      }

      /* Unified instance rows for the workload — Swarm tasks when present, otherwise
   the backing containers. ≤6 columns (workloads.md § Instances). */
      function instancesOf(w, data) {
        if (w.type === "Swarm" && data.tasks[w.id]) {
          return data.tasks[w.id].map(t => ({
            kind: "task",
            label: t.slot,
            node: t.node,
            state: t.state,
            desired: t.desired,
            err: t.err,
            exitCode: t.exitCode,
            age: t.since,
            digest: t.digest,
            containerId: t.containerId,
            taskId: t.taskId
          }));
        }
        const cs = data.containers.filter(c => c.workload === w.id);
        if (cs.length) return cs.map(c => ({
          kind: "container",
          label: c.name || c.id,
          node: c.node,
          state: c.state,
          desired: c.desiredState,
          err: c.taskErr,
          exitCode: c.exitCode,
          age: c.since,
          health: c.health,
          digest: (c.repoDigests[0] || "").split("@")[1] || c.imageId,
          containerId: c.id
        }));
        return Array.from({
          length: w.replicas[1]
        }, (_, i) => ({
          kind: "task",
          label: w.id + "." + (i + 1),
          node: w.nodes[i % w.nodes.length],
          state: i < w.replicas[0] ? "running" : "failed",
          age: "—",
          digest: w.running || "—",
          containerId: null
        }));
      }

      /* Image & update — why an image can or cannot update is first-class
   (workloads.md § Image and Update + actions-and-edge-cases § Update framing). */
      function ImagePanel({
                            w,
                            onRefresh,
                            blocked,
                            inFlight
                          }) {
        const U = UPDATE_BADGE[w.update];
        const digestPinned = w.update === "pinned" && w.pinKind === "digest";
        return /*#__PURE__*/React.createElement("div", {
          className: "digest"
        }, /*#__PURE__*/React.createElement("div", {
          className: "digline"
        }, /*#__PURE__*/React.createElement("span", {
          className: "tag"
        }, "Declared"), /*#__PURE__*/React.createElement("span", {
          className: "hash declared"
        }, w.declared === "—" ? "— (no declared reference)" : w.image)), /*#__PURE__*/React.createElement("div", {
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
        }, w.remote)), /*#__PURE__*/React.createElement("div", {
          className: "updnote"
        }, /*#__PURE__*/React.createElement("div", {
          className: "us"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: w.update,
          from: w.major && w.major[0],
          to: w.major && w.major[1],
          stale: w.stale
        })), /*#__PURE__*/React.createElement("div", {
          className: "um"
        }, digestPinned ? "Immutable digest-pinned image — there is no same-reference digest to refresh to. Change the pinned digest in your IaC to move it." : w.update === "registry-auth" ? w.registryError || "Couldn’t authenticate to the registry to check for updates." : U ? U.tip : ""), w.update === "pinned" && w.releases && /*#__PURE__*/React.createElement("div", {
          className: "rel-list"
        }, /*#__PURE__*/React.createElement("div", {
          className: "faint",
          style: {
            fontSize: "var(--text-micro)",
            marginBottom: "var(--space-1)"
          }
        }, "Newer releases visible (informational \u2014 adopt via IaC):"), /*#__PURE__*/React.createElement("div", {
          className: "badge-row"
        }, w.releases.map(r => /*#__PURE__*/React.createElement("span", {
          key: r,
          className: "rel-chip"
        }, r)))), w.update === "major" && /*#__PURE__*/React.createElement("div", {
          className: "rel-list"
        }, /*#__PURE__*/React.createElement("span", {
          className: "rel-chip"
        }, w.major[1], " available \u2014 major upgrade needs an IaC change")), w.update !== "major" && hasNewRelease(w) && /*#__PURE__*/React.createElement("div", {
          className: "rel-list"
        }, /*#__PURE__*/React.createElement(ReleaseBadge, {
          release: w.release
        }), /*#__PURE__*/React.createElement("span", {
          className: "faint",
          style: {
            fontSize: "var(--text-micro)"
          }
        }, "Upstream published ", releaseLatest(w.release), " \xB7 running ", w.release.runningTag || "—", " \u2014 informational; adopt it in your IaC."))), w.update === "available" && /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "refresh-cw",
          label: "Refresh digest",
          primary: true,
          onClick: () => onRefresh(w),
          disabled: blocked || inFlight,
          reason: blocked ? "Agent offline — runtime actions disabled" : "Update in progress — let it settle first"
        }));
      }

      function ForensicsPanel({
                                f,
                                onCopy
                              }) {
        const phase = f.rollbackPhase;
        return /*#__PURE__*/React.createElement(React.Fragment, null, f.rollback && /*#__PURE__*/React.createElement("div", {
          className: "badge-row",
          style: {
            marginBottom: "var(--space-3-5)"
          }
        }, /*#__PURE__*/React.createElement(ConditionBadge, {
          kind: "rollback-detected"
        }), phase && /*#__PURE__*/React.createElement("span", {
          className: "typechip lg"
        }, "rollback ", phase)), /*#__PURE__*/React.createElement("div", {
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
          status: f.rollback ? phase === "completed" ? "running" : "update-paused" : "updating"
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
        }), "Observability, not deployment authoring. Runhold surfaces the update/rollback record \u2014 it exposes no arbitrary service-update controls and does not change your IaC."));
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
                                onCopy,
                                onOpenContainer,
                                onOpenTask,
                                onOpenNode
                              }) {
        const blocked = !!w.stale; // agent offline
        const inFlight = w.status === "updating" || w.status === "update-paused";
        const instances = instancesOf(w, data);
        const tl = data.timeline[w.id];
        const acts = data.activity.filter(a => a.target === w.id).slice(0, 5);

        // Refresh digest reason matrix (stays visible but greyed for any non-available outcome).
        const refreshTip = blocked ? "Agent offline — runtime actions disabled" : inFlight ? "Update in progress — let it settle before refreshing" : w.update === "current" ? "Already current — running the declared digest." : w.update === "pinned" ? w.pinKind === "digest" ? "Immutable digest-pinned image — no same-reference refresh exists." : "Refresh disabled by policy — semver-pinned tag." : w.update === "monitor" ? "Monitor-only — Runhold will not act on this workload." : w.update === "major" ? "A major upgrade needs an IaC change — digest refresh won’t adopt it." : w.update === "registry-auth" ? "Can’t check — registry authentication failed." : "Digest refresh is unavailable.";

        // State-specific troubleshooting signals, most-urgent first.
        const signals = [];
        if (blocked) signals.push({
          v: "warn",
          icon: "wifi-off",
          title: "This workload runs on a node whose agent is unreachable.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "Last contact ", /*#__PURE__*/React.createElement("b", null, w.lastSeen), ". The state below is last-known and may be stale \u2014 logs, terminal, restart, refresh, stop, and remove are unavailable until the agent reconnects. Read-only inventory stays visible."),
          action: /*#__PURE__*/React.createElement(ActionBtn, {
            icon: "server",
            label: "View node",
            onClick: () => onOpenNode && onOpenNode(w.nodes[0])
          })
        });
        if (w.status === "failed") signals.push({
          v: "danger",
          icon: "circle-x",
          title: "Workload is failed.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, w.health || "One or more tasks are not running.", " Review the failed instances and the timeline below to diagnose without opening raw JSON.")
        });
        if (w.status === "updating") signals.push({
          v: "info",
          icon: "loader",
          title: "Update in progress.",
          body: "A rolling task recreation is underway. Avoid triggering another restart or refresh until it settles — runtime mutating actions are paused below."
        });
        if (w.forensics && w.forensics.rollback) signals.push({
          v: w.forensics.rollbackPhase === "completed" ? "warn" : "danger",
          icon: "undo-2",
          title: "Rollback " + (w.forensics.rollbackPhase || "detected") + ".",
          body: w.forensics.updateMsg
        });
        if (w.update === "registry-auth") signals.push({
          v: "danger",
          icon: "lock",
          title: "Image check failed — registry authentication.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, w.registryError || "Couldn’t authenticate to the registry.", " Runhold can\u2019t determine whether an update exists, so the update state is shown as ", /*#__PURE__*/React.createElement("b", null, "registry auth failed"), " rather than a misleading \u201Ccurrent\u201D. Platform: ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, w.platform), ".")
        });
        if (w.mode === "job" && w.status === "complete") signals.push({
          v: "info",
          icon: "square-check",
          title: "Job completed.",
          body: "This is a Swarm job (run-to-completion). Runhold will not automatically restart or update it; re-running is an explicit action."
        });
        if (w.noShell) signals.push({
          v: "info",
          icon: "terminal",
          title: "Distroless image — no interactive shell.",
          body: "Terminal cannot attach because the image ships no shell (distroless). This is expected, not a Runhold failure."
        });
        if (w.logsAvailable === false) signals.push({
          v: "warn",
          icon: "file-x",
          title: "Unsupported logging driver.",
          body: /*#__PURE__*/React.createElement(React.Fragment, null, "The ", /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, w.logDriver), " driver doesn\u2019t expose logs to the Docker API. Opening Logs explains this rather than showing an empty stream.")
        });
        const idRows = [{
          k: w.type === "Standalone" ? "Container name" : "Service name",
          v: w.id
        }, w.type !== "Standalone" && {
          k: w.type === "Compose" ? "Compose service" : "Service ID",
          v: /*#__PURE__*/React.createElement(CopyableId, {
            value: w.type === "Compose" ? w.composeService : w.serviceId,
            onCopy: onCopy,
            what: w.type === "Compose" ? "Compose service" : "service ID"
          }),
          mono: true
        }, w.compose && {
          k: "Compose project",
          v: w.compose,
          mono: true
        }, w.stack && {
          k: "Stack",
          v: w.stack,
          mono: true
        }, {
          k: "Source",
          v: /*#__PURE__*/React.createElement("span", {
            className: "typechip"
          }, typeLabel(w.type), w.type === "Swarm" ? " service" : w.type === "Compose" ? " service" : " container")
        }, {
          k: "Created",
          v: w.created,
          mono: true
        }];
        return /*#__PURE__*/React.createElement("div", {
          className: "detail-page"
        }, /*#__PURE__*/React.createElement("div", {
          className: "detail-band"
        }, /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: onBack,
          style: {
            marginBottom: "var(--space-2)",
            paddingLeft: "var(--space-1-5)"
          }
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        }), "Workloads"), /*#__PURE__*/React.createElement("div", {
          className: "detail-head"
        }, /*#__PURE__*/React.createElement("div", {
          className: "dh-main"
        }, /*#__PURE__*/React.createElement("h1", null, w.id, /*#__PURE__*/React.createElement("span", {
          className: "typechip lg"
        }, typeLabel(w.type))), /*#__PURE__*/React.createElement("div", {
          className: "wl-substatus"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: w.status,
          pulse: w.status === "running" || w.status === "updating"
        }), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, w.mode === "job" ? "job" : w.replicas[0] + "/" + w.replicas[1]), /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7"), /*#__PURE__*/React.createElement("span", {
          className: "mono img"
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
        }, w.flags.map(b => /*#__PURE__*/React.createElement(ConditionBadge, {
          key: b,
          kind: b
        })))), /*#__PURE__*/React.createElement(DetailActionBar, {
          label: "Actions for " + w.id
        }, /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "scroll-text",
          label: "Logs",
          onClick: () => onOpenLogs(w),
          disabled: blocked,
          reason: "Agent offline \u2014 log stream unavailable"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "terminal-square",
          label: "Terminal",
          onClick: () => onOpenTerminal(w),
          disabled: blocked || w.noShell || w.status === "complete" || w.status === "failed",
          reason: blocked ? "Agent offline — terminal unavailable" : w.noShell ? "Distroless image — no shell to attach" : "No running task to attach to"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "rotate-cw",
          label: "Restart",
          onClick: () => onRestart(w),
          disabled: blocked || inFlight,
          reason: blocked ? "Agent offline — runtime actions disabled" : "Update in progress — let it settle first"
        }), /*#__PURE__*/React.createElement(ActionBtn, {
          icon: "refresh-cw",
          label: "Refresh digest",
          primary: true,
          onClick: () => onRefresh(w),
          disabled: w.update !== "available" || blocked || inFlight,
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
            label: "Copy " + (w.type === "Standalone" ? "container" : "service") + " name",
            onClick: () => onCopy && onCopy(w.id, "name")
          }, forceRefreshEligible(w) && {
            icon: "refresh-cw",
            label: "Force refresh against policy",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onForceRefresh && onForceRefresh(w)
          }, (w.type === "Standalone" || w.type === "Compose") && {
            icon: "square",
            label: "Stop",
            disabled: blocked,
            hint: blocked ? "Agent offline" : undefined,
            onClick: () => onStop && onStop(w)
          }, {
            divider: true
          }, {
            icon: "trash-2",
            label: w.type === "Swarm" ? "Remove service" : "Remove",
            danger: true,
            disabled: blocked,
            hint: blocked ? "Agent offline — disabled" : undefined,
            onClick: () => onMore(w)
          }]
        })))), signals.length > 0 && /*#__PURE__*/React.createElement("div", {
          className: "signal-stack"
        }, signals.map((s, i) => /*#__PURE__*/React.createElement(Signal, {
          key: i,
          variant: s.v,
          icon: s.icon,
          title: s.title,
          action: s.action
        }, s.body))), /*#__PURE__*/React.createElement("div", {
          className: "wd-grid"
        }, /*#__PURE__*/React.createElement("div", {
          className: "col-8"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "layers",
          title: "Image & update",
          right: /*#__PURE__*/React.createElement(UpdateBadge, {
            update: w.update,
            from: w.major && w.major[0],
            to: w.major && w.major[1],
            stale: w.stale
          })
        }, /*#__PURE__*/React.createElement(ImagePanel, {
          w: w,
          onRefresh: onRefresh,
          blocked: blocked,
          inFlight: inFlight
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "id-card",
          title: "Identity & ownership"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: idRows
        }))), w.forensics && /*#__PURE__*/React.createElement("div", {
          className: "col-12"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "undo-2",
          title: "Update & rollback forensics"
        }, /*#__PURE__*/React.createElement(ForensicsPanel, {
          f: w.forensics,
          onCopy: onCopy
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-4"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "map-pin",
          title: "Placement"
        }, /*#__PURE__*/React.createElement(KV, {
          rows: [{
            k: "Mode",
            v: modeLabel(w)
          }, {
            k: "Nodes",
            v: /*#__PURE__*/React.createElement("span", {
              className: "nodechips"
            }, w.nodes.map(n => /*#__PURE__*/React.createElement("button", {
              key: n,
              className: "nodechip clickable",
              onClick: () => onOpenNode && onOpenNode(n)
            }, n)))
          }, {
            k: "Replicas",
            v: w.mode === "job" ? "run-to-completion" : w.replicas[0] + " / " + w.replicas[1],
            mono: w.mode !== "job"
          }, {
            k: "Platform",
            v: w.platform,
            mono: true
          }]
        }), w.constraints && w.constraints.length > 0 && /*#__PURE__*/React.createElement("div", {
          style: {
            marginTop: "var(--space-3)"
          }
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Placement constraints"), /*#__PURE__*/React.createElement("div", {
          className: "chiplist"
        }, w.constraints.map(c => /*#__PURE__*/React.createElement("span", {
          key: c,
          className: "speckip"
        }, /*#__PURE__*/React.createElement("span", {
          className: "ck mono"
        }, c))))))), /*#__PURE__*/React.createElement("div", {
          className: "col-8"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "cpu",
          title: "Runtime resources"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rt-summary"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rt-stat"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rk"
        }, "CPU"), /*#__PURE__*/React.createElement("div", {
          className: "rv mono"
        }, w.cpu ? (w.cpu * 100).toFixed(1) + "%" : "—")), /*#__PURE__*/React.createElement("div", {
          className: "rt-stat"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rk"
        }, "Memory"), /*#__PURE__*/React.createElement("div", {
          className: "rv mono"
        }, w.mem)), /*#__PURE__*/React.createElement("div", {
          className: "rt-stat"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rk"
        }, "Ports"), /*#__PURE__*/React.createElement("div", {
          className: "rv mono"
        }, w.ports.length || "—")), /*#__PURE__*/React.createElement("div", {
          className: "rt-stat"
        }, /*#__PURE__*/React.createElement("div", {
          className: "rk"
        }, "Mounts"), /*#__PURE__*/React.createElement("div", {
          className: "rv mono"
        }, w.mounts.length || "—"))), /*#__PURE__*/React.createElement("div", {
          className: "rt-grid"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Published ports"), /*#__PURE__*/React.createElement(PortsTable, {
          ports: w.ports
        })), /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Networks"), /*#__PURE__*/React.createElement(NetworksTable, {
          networks: w.networks
        })), /*#__PURE__*/React.createElement("div", {
          className: "rt-wide"
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Mounts"), /*#__PURE__*/React.createElement(MountsTable, {
          mounts: w.mounts
        }))), !w.cpu && /*#__PURE__*/React.createElement("div", {
          className: "spec-note"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "info",
          size: 13
        }), "CPU / memory figures populate once the metrics endpoint reports for this workload."))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "tags",
          title: "Configuration metadata"
        }, /*#__PURE__*/React.createElement("div", {
          className: "section-title"
        }, "Labels"), /*#__PURE__*/React.createElement(ChipList, {
          items: w.labels,
          kind: "label",
          empty: "No labels."
        }), /*#__PURE__*/React.createElement("div", {
          className: "section-title",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, "Environment variables ", /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7 values redacted")), /*#__PURE__*/React.createElement(ChipList, {
          items: w.envNames,
          redacted: true,
          empty: "No environment variables."
        }), (w.configs.length > 0 || w.secrets.length > 0) && /*#__PURE__*/React.createElement(React.Fragment, null, /*#__PURE__*/React.createElement("div", {
          className: "section-title",
          style: {
            marginTop: "var(--space-3-5)"
          }
        }, "Configs & secrets ", /*#__PURE__*/React.createElement("span", {
          className: "faint"
        }, "\xB7 name / ID only")), /*#__PURE__*/React.createElement("div", {
          className: "chiplist"
        }, w.configs.map(c => /*#__PURE__*/React.createElement("span", {
          key: c,
          className: "speckip"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "file-cog",
          size: 12
        }), /*#__PURE__*/React.createElement("span", {
          className: "ck mono"
        }, c))), w.secrets.map(s => /*#__PURE__*/React.createElement("span", {
          key: s,
          className: "speckip"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "key-round",
          size: 12
        }), /*#__PURE__*/React.createElement("span", {
          className: "ck mono"
        }, s))))))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "scroll-text",
          title: "Logs support"
        }, /*#__PURE__*/React.createElement(LogsSupport, {
          driver: w.logDriver,
          available: w.logsAvailable !== false,
          onOpenLogs: () => onOpenLogs(w),
          blocked: blocked
        }))), /*#__PURE__*/React.createElement("div", {
          className: "col-12"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "boxes",
          title: "Instances",
          count: instances.length,
          pad: false,
          right: /*#__PURE__*/React.createElement("span", {
            className: "faint",
            style: {
              fontSize: "var(--text-caption)"
            }
          }, "open an instance for full runtime detail \u2192")
        }, /*#__PURE__*/React.createElement("div", {
          className: "tbl-wrap"
        }, /*#__PURE__*/React.createElement("table", {
          className: "tbl flip instances-tbl"
        }, /*#__PURE__*/React.createElement("thead", null, /*#__PURE__*/React.createElement("tr", null, /*#__PURE__*/React.createElement("th", null, "Instance"), /*#__PURE__*/React.createElement("th", null, "Node"), /*#__PURE__*/React.createElement("th", null, "State"), /*#__PURE__*/React.createElement("th", null, "Health / error"), /*#__PURE__*/React.createElement("th", {
          className: "num"
        }, "Age"), /*#__PURE__*/React.createElement("th", null, "Digest"))), /*#__PURE__*/React.createElement("tbody", null, instances.map(t => {
          const openable = !!t.containerId || t.kind === "task";
          const go = () => t.containerId ? onOpenContainer(t.containerId) : onOpenTask && onOpenTask(w, t);
          const desiredDiff = t.desired && t.desired !== t.state && !(t.state === "running" && t.desired === "running");
          return /*#__PURE__*/React.createElement("tr", {
            key: t.label,
            className: openable ? "rowlink" : "",
            tabIndex: openable ? 0 : undefined,
            role: openable ? "button" : undefined,
            "aria-label": openable ? t.containerId ? "Open container detail for " + t.label : "Open task details for " + t.label : undefined,
            onClick: openable ? go : undefined,
            onKeyDown: openable ? e => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                go();
              }
            } : undefined
          }, /*#__PURE__*/React.createElement("th", {
            scope: "row",
            className: "rowhead mono",
            style: {
              fontSize: "var(--text-sm)"
            }
          }, t.label, !t.containerId && t.kind === "task" && /*#__PURE__*/React.createElement("span", {
            className: "inst-tag",
            title: "No container exists yet \u2014 opens task inspect"
          }, "task")), /*#__PURE__*/React.createElement("td", {
            "data-label": "Node"
          }, /*#__PURE__*/React.createElement("span", {
            className: "nodechip"
          }, t.node)), /*#__PURE__*/React.createElement("td", {
            "data-label": "State"
          }, /*#__PURE__*/React.createElement(StatusBadge, {
            status: t.state,
            pulse: t.state === "running"
          }), desiredDiff && /*#__PURE__*/React.createElement("span", {
            className: "desired-diff",
            title: "Desired state: " + t.desired
          }, "\u2192 ", t.desired)), /*#__PURE__*/React.createElement("td", {
            "data-label": "Health / error"
          }, t.err ? /*#__PURE__*/React.createElement("span", {
            className: "mono err-text"
          }, t.err) : t.exitCode != null ? /*#__PURE__*/React.createElement("span", {
            className: "mono"
          }, "exit ", t.exitCode) : t.health ? /*#__PURE__*/React.createElement("span", {
            className: "subtle",
            style: {
              fontSize: "var(--text-caption)"
            }
          }, t.health) : /*#__PURE__*/React.createElement("span", {
            className: "faint"
          }, "\u2014")), /*#__PURE__*/React.createElement("td", {
            "data-label": "Age",
            className: "num"
          }, t.age), /*#__PURE__*/React.createElement("td", {
            "data-label": "Digest",
            className: "mono",
            style: {
              fontSize: "var(--text-caption)",
              color: "var(--fg-muted)"
            }
          }, fmtDigest(t.digest)));
        })))))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "history",
          title: "Recent activity",
          right: /*#__PURE__*/React.createElement("button", {
            className: "dash-link",
            onClick: onBack && (() => {
            }),
            style: {
              display: "none"
            }
          })
        }, /*#__PURE__*/React.createElement("div", {
          className: "last-action"
        }, /*#__PURE__*/React.createElement("span", {
          className: "la-k"
        }, "Last action"), /*#__PURE__*/React.createElement("span", {
          className: "la-v"
        }, w.lastAction && w.lastAction !== "—" ? w.lastAction : "No Runhold actions recorded.")), acts.length > 0 ? /*#__PURE__*/React.createElement("div", {
          className: "act-mini"
        }, acts.map((a, i) => /*#__PURE__*/React.createElement("div", {
          key: i,
          className: "am-row"
        }, /*#__PURE__*/React.createElement("span", {
          className: "am-dot " + (a.result === "ok" ? "ok" : a.result === "warn" ? "warn" : a.result === "fail" ? "danger" : "info")
        }), /*#__PURE__*/React.createElement("span", {
          className: "am-t mono"
        }, a.t.slice(11)), /*#__PURE__*/React.createElement("span", {
          className: "am-action mono"
        }, a.action), /*#__PURE__*/React.createElement("span", {
          className: "am-detail subtle"
        }, a.detail)))) : /*#__PURE__*/React.createElement("div", {
          className: "spec-empty"
        }, "No Runhold actions or audit entries for this workload yet."))), /*#__PURE__*/React.createElement("div", {
          className: "col-6"
        }, /*#__PURE__*/React.createElement(Section, {
          icon: "git-commit-horizontal",
          title: "Event timeline"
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
          className: "spec-empty"
        }, "No Docker events, task changes, or notifications in this window.")))));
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
                     }) => blocked ? /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "cardact",
          icon: icon,
          iconSize: 16,
          ariaLabel: label,
          reason: "Agent offline \u2014 action unavailable"
        }) : /*#__PURE__*/React.createElement("button", {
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
          }, forceRefreshEligible(w) && {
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
        })), w.update === "available" && (blocked ? /*#__PURE__*/React.createElement(BlockedBtn, {
          className: "btn primary sm",
          icon: "refresh-cw",
          iconSize: 14,
          label: "Refresh digest",
          reason: "Agent offline \u2014 action unavailable"
        }) : /*#__PURE__*/React.createElement("button", {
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
        }, projectOf(w) && /*#__PURE__*/React.createElement("span", {
          className: "proj",
          title: projectOf(w)
        }, projectOf(w), /*#__PURE__*/React.createElement("span", {
          className: "psep",
          "aria-hidden": "true"
        }, "/")), /*#__PURE__*/React.createElement("span", {
          className: "nmt"
        }, w.id)), /*#__PURE__*/React.createElement("div", {
          className: "faint mono sub"
        }, w.replicas[0], "/", w.replicas[1], " replicas")), /*#__PURE__*/React.createElement("span", {
          className: "typechip"
        }, typeLabel(w.type))), /*#__PURE__*/React.createElement("div", {
          className: "wcard-status"
        }, /*#__PURE__*/React.createElement(StatusBadge, {
          status: w.status,
          pulse: true
        }), w.stale && !(w.flags || []).includes("agent-offline") && /*#__PURE__*/React.createElement(ConditionBadge, {
          kind: "agent-offline"
        }), (w.flags || []).map(b => /*#__PURE__*/React.createElement(ConditionBadge, {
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
          className: "fv badge-row"
        }, /*#__PURE__*/React.createElement(UpdateBadge, {
          update: w.update,
          from: w.major && w.major[0],
          to: w.major && w.major[1],
          stale: w.stale
        }), w.update !== "major" && /*#__PURE__*/React.createElement(ReleaseBadge, {
          release: w.release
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
        attention: w => w.status === "failed" || hasActiveRollback(w),
        updates: w => w.update === "available",
        releases: w => hasNewRelease(w)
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
      const WL_TIER = w => {
        if (w.status === "failed") return 0;
        if (hasActiveRollback(w)) return 1;
        /* Runhold cannot clear these by itself — they wait on a human. */
        if (w.status === "update-paused" || w.update === "registry-auth") return 2;
        /* Standing conditions: drift, a past rollback, unmanaged, offline agent.
     Above in-flight work because `updating` is transient and self-resolving
     while these persist until someone looks. */
        if ((w.flags || []).length || w.stale) return 3;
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
        attention: {
          label: "Attention first",
          tier: WL_TIER
        },
        name: {
          label: "Name A\u2013Z"
        },
        project: {
          label: "Project",
          key: w => projectOf(w) || "\uffff"
        },
        action: {
          label: "Last action",
          key: w => agoMinutes(w.lastAction)
        }
      };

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
        const [state, setState] = _useStateWl("all");
        const [type, setType] = _useStateWl("all");
        const [project, setProject] = _useStateWl("all");
        const [group, setGroup] = _useStateWl("all");
        const [q, setQ] = _useStateWl("");
        const [sort, setSort] = _useStateWl("attention");
        const all = data.workloads;
        const ql = q.trim().toLowerCase();
        const byQuery = w => !ql || (w.id + " " + w.image + " " + w.type + " " + (projectOf(w) || "") + " " + w.nodes.join(" ")).toLowerCase().includes(ql);
        const byType = w => type === "all" || w.type === type;
        const byProject = w => project === "all" || (project === "none" ? !projectOf(w) : projectOf(w) === project);
        /* runhold.group is a catalog label read exactly — it is opaque to Runhold, which
     never writes one (labels.md). A group can span projects and workload kinds,
     which is the point of having it, so it filters independently of both. */
        const groupOf = w => w.labels && w.labels["runhold.group"] || null;
        const byGroup = w => group === "all" || groupOf(w) === group;

        /* Facet counts are computed against the OTHER active filters, so a menu never
     offers a value that would return an empty list from where you stand. */
        const forState = all.filter(w => byType(w) && byProject(w) && byGroup(w) && byQuery(w));
        const forFacets = all.filter(w => WL_STATE[state](w) && byQuery(w));
        const count = (rows, pred) => rows.filter(pred).length;
        const stateOptions = [{
          value: "all",
          label: "All",
          n: forState.length
        }, {
          value: "attention",
          label: "Needs attention",
          n: count(forState, WL_STATE.attention)
        }, {
          value: "updates",
          label: "Updates available",
          n: count(forState, WL_STATE.updates)
        }, {
          value: "releases",
          label: "New releases",
          n: count(forState, WL_STATE.releases)
        }];
        const typeOptions = ["Swarm", "Compose", "Standalone"].map(t => ({
          value: t,
          label: typeLabel(t),
          n: count(forFacets.filter(byProject).filter(byGroup), w => w.type === t)
        })).filter(o => o.n > 0);
        const projectRows = forFacets.filter(byType).filter(byGroup);
        const projectOptions = facetOptions(projectRows, projectOf).concat(count(projectRows, w => !projectOf(w)) ? [{
          value: "none",
          label: "No project · standalone",
          n: count(projectRows, w => !projectOf(w))
        }] : []);
        /* Absent entirely when nothing declares a group: an empty picker filters nothing. */
        const groupOptions = facetOptions(forFacets.filter(byType).filter(byProject), groupOf);
        const shown = sortCards(all.filter(w => WL_STATE[state](w) && byType(w) && byProject(w) && byGroup(w) && byQuery(w)), WL_SORT[sort], w => w.id);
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
        return /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("div", {
          className: "page-head"
        }, /*#__PURE__*/React.createElement("div", null, /*#__PURE__*/React.createElement("h1", null, "Workloads"), /*#__PURE__*/React.createElement("div", {
          className: "sub"
        }, "Applications running across the cluster \xB7 grouped from Swarm services, Compose services, and standalone containers"))), /*#__PURE__*/React.createElement(FilterBar, {
          label: "Filter workloads",
          shown: shown.length,
          total: all.length,
          dirty: dirty,
          onClear: clearAll,
          sort: /*#__PURE__*/React.createElement(SortChip, {
            label: "Sort workloads",
            value: sort,
            onChange: setSort,
            options: sortOptions(WL_SORT)
          })
        }, /*#__PURE__*/React.createElement(SearchInput, {
          value: q,
          onChange: setQ,
          placeholder: "Filter by name, image, node\u2026"
        }), /*#__PURE__*/React.createElement(QuickFilters, {
          label: "Workload state",
          value: state,
          onChange: setState,
          options: stateOptions
        }), /*#__PURE__*/React.createElement("span", {
          className: "fb-sep",
          "aria-hidden": "true"
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Type",
          allLabel: "All types",
          value: type,
          onChange: setType,
          options: typeOptions
        }), /*#__PURE__*/React.createElement(FilterChip, {
          label: "Project",
          allLabel: "All projects",
          value: project,
          onChange: setProject,
          options: projectOptions
        }), groupOptions.length > 0 && /*#__PURE__*/React.createElement(FilterChip, {
          label: "Group",
          allLabel: "All groups",
          value: group,
          onChange: setGroup,
          options: groupOptions
        })), shown.length === 0 ? /*#__PURE__*/React.createElement(Empty, {
          icon: "filter-x",
          title: "No workloads match these filters.",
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

      /* Shared primitives for the Runhold console kit */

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
   Glyph vocabulary per accessibility.md (● Running / ✕ Failed / ⏸ Paused / … Pending).
   `paused` = intentionally paused (docker pause) — neutral, no failure implied.
   `update-paused` = a Swarm update/rollback stopped mid-flight (failure ratio
   hit) — warn, because it needs operator attention. Keep the two distinct. */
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
        healthy: {
          cls: "ok",
          icon: "circle-check",
          label: "Healthy"
        },
        complete: {
          cls: "neutral",
          icon: "check",
          label: "Complete"
        },
        failed: {
          cls: "danger",
          icon: "circle-x",
          label: "Failed"
        },
        exited: {
          cls: "danger",
          icon: "circle-x",
          label: "Exited"
        },
        rejected: {
          cls: "danger",
          icon: "circle-x",
          label: "Rejected"
        },
        paused: {
          cls: "neutral",
          icon: "pause",
          label: "Paused"
        },
        "update-paused": {
          cls: "warn",
          icon: "pause",
          label: "Update paused"
        },
        updating: {
          cls: "info",
          icon: "loader",
          label: "Updating"
        },
        starting: {
          cls: "info",
          icon: "loader",
          label: "Starting"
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
          tip: "Digest refresh available · same reference, new digest. Runhold can apply this."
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
          tip: "Runhold observes this workload but will not act on it."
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

      /* Release badge — the repository publishes a newer version TAG than the one
   running. Informational only (principles.md § 2.4): Runhold never re-tags, so
   this wears the violet --release family and never amber, and it sits BESIDE
   the update badge rather than replacing it — `update` is what Runhold may do
   to the declared reference, `release` is only what upstream published. */
      /* Shape is the API's ReleaseInfo (api/openapi.yaml): { status, runningTag,
   latestPatch, latestMinor, latestMajor, candidates[], policySource, … }. The
   three *-available statuses are the only ones that name a newer version; every
   other status (none, scheme-not-understood, check-failed, digest-pinned,
   disabled) is an answer the detail panel explains, not a badge. */
      const RELEASE_BADGE = {
        "patch-available": {
          label: "Patch",
          tip: "newer patch release",
          pick: r => r.latestPatch
        },
        "minor-available": {
          label: "Minor",
          tip: "newer minor release",
          pick: r => r.latestMinor || r.latestPatch
        },
        "major-available": {
          label: "Major",
          tip: "newer major release",
          pick: r => r.latestMajor || r.latestMinor || r.latestPatch
        }
      };

      /* Single predicate behind the "New releases" quick filter — one definition so
   the list count, the badge, and the Dashboard tile can never disagree. */
      function hasNewRelease(w) {
        return !!w && !!w.release && Object.prototype.hasOwnProperty.call(RELEASE_BADGE, w.release.status);
      }

      /* The newest tag this status names, read from the field that status refers to
   rather than from a single "latest" — the API reports one per kind. */
      function releaseLatest(release) {
        const m = release && RELEASE_BADGE[release.status];
        return m ? m.pick(release) || null : null;
      }

      function ReleaseBadge({
                              release
                            }) {
        const m = release && RELEASE_BADGE[release.status];
        if (!m) return null;
        const latest = releaseLatest(release);
        return /*#__PURE__*/React.createElement("span", {
          className: "relbadge",
          title: "Upstream " + m.tip + (latest ? " (" + latest + ")" : "") + " is published. Informational only — adopt it in your IaC; Runhold will not change the tag."
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "arrow-up-circle",
          size: 12
        }), m.label, latest && /*#__PURE__*/React.createElement("span", {
          className: "v"
        }, latest));
      }

      /* Release pill for the Images tab — every ReleaseInfo status, not only the three
   that name a newer version, because that column has to answer for a reference
   Runhold could not check as well as one it could. Violet --release only when a
   newer version actually exists; every explanatory answer (nothing newer, a tag
   scheme this does not read, a failed check, a digest-pinned reference, detection
   turned off) is neutral — the colour means "there is something newer", never
   "something is wrong" (principles.md § 2.4). */
      const RELEASE_STATUS_LABEL = {
        "none": "Current",
        "patch-available": "Patch available",
        "minor-available": "Minor available",
        "major-available": "Major available",
        "scheme-not-understood": "Not versioned",
        "check-failed": "Check failed",
        "digest-pinned": "Digest-pinned",
        "disabled": "Detection off"
      };

      function ReleasePill({
                             release
                           }) {
        if (!release || !RELEASE_STATUS_LABEL[release.status]) return /*#__PURE__*/React.createElement("span", {
          className: "subtle"
        }, "\u2014");
        const newer = hasNewRelease({
          release: release
        });
        const latest = releaseLatest(release);
        return /*#__PURE__*/React.createElement("span", {
          className: "pill " + (newer ? "release" : "neutral"),
          title: newer ? "Upstream published " + latest + " — informational; adopt it in your IaC. Runhold will not change the tag." : release.failureDetail || "Release detection is informational only; Runhold never re-tags."
        }, /*#__PURE__*/React.createElement("span", {
          className: "d"
        }), RELEASE_STATUS_LABEL[release.status], newer && latest ? " · " + latest : "");
      }

      /* Canonical project of a workload — the Compose project, else the Swarm stack
   namespace. Standalone containers belong to no project. */
      function projectOf(w) {
        return w && (w.compose || w.stack) || null;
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

      /* Runtime condition badges — the named operational vocabulary. A rounded pill in
   condensed caps with an icon and a readable label — same family as the status
   pill but lower-key: these describe a condition, they are not the headline
   status. Canonical CSS: ui_kits/console/badges.css (.badge). */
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
          tip: "Not declared in IaC — Runhold observes but does not manage it."
        },
        "orphaned-compose-container": {
          cls: "orphaned",
          icon: "unplug",
          label: "Orphaned container",
          tip: "The container's configured Compose project no longer declares its service."
        },
        "agent-offline": {
          cls: "agent",
          icon: "wifi-off",
          label: "Agent offline",
          tip: "The node's agent is unreachable; state may be stale."
        }
        // "manual-runtime-action" removed — a past operator action is an Activity-log
        // event, not a current runtime condition (review 3.2 / 10.2).
      };

      /* Runtime condition badge — one badge vocabulary with the status family: same chip
   shape, same casing, readable labels (review 2.3, accessibility.md). */
      function ConditionBadge({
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
        })), open && pos && ReactDOM.createPortal(/*#__PURE__*/React.createElement("div", {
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
        }))))), document.body));
      }

      /* Filter chip with a value menu — the canonical filter-bar control for
   single-select facets (activity log and other audit surfaces). The chip shows
   the facet name while unset and the chosen value once set, and turns selected
   so an active filter is never invisible. Same popover vocabulary as ⋯. */
      function MenuChip({
                          chipClass,
                          chipLabel,
                          srLabel,
                          menuLabel,
                          icon,
                          items,
                          value,
                          onChange
                        }) {
        const [open, setOpen] = React.useState(false);
        const [pos, setPos] = React.useState(null);
        const menuRef = React.useRef(null);
        const btnRef = React.useRef(null);
        React.useEffect(() => {
          if (!open) return;
          const b = btnRef.current;
          if (b) {
            const r = b.getBoundingClientRect();
            setPos({
              top: Math.round(r.bottom + 6),
              left: Math.round(r.left)
            });
          }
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
        return /*#__PURE__*/React.createElement("span", {
          className: "ovf"
        }, /*#__PURE__*/React.createElement("button", {
          ref: btnRef,
          className: chipClass,
          "aria-haspopup": "menu",
          "aria-expanded": open,
          "aria-label": srLabel,
          onClick: () => setOpen(o => !o)
        }, icon && /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: 13
        }), chipLabel, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-down",
          size: 13
        })), open && pos && /*#__PURE__*/React.createElement("div", {
          ref: menuRef,
          className: "ovf-menu fc-menu",
          role: "menu",
          "aria-label": menuLabel,
          style: {
            position: "fixed",
            top: pos.top,
            left: pos.left
          }
        }, items.map(o => /*#__PURE__*/React.createElement("button", {
          key: o.value,
          role: "menuitemradio",
          "aria-checked": o.value === value,
          className: "ovf-item",
          onClick: () => {
            setOpen(false);
            onChange && onChange(o.value);
          }
        }, o.label, typeof o.n === "number" && /*#__PURE__*/React.createElement("span", {
          className: "fc-n"
        }, o.n), /*#__PURE__*/React.createElement("span", {
          className: "ovf-check"
        }, o.value === value && /*#__PURE__*/React.createElement(Icon, {
          name: "check",
          size: 15
        }))))));
      }

      function FilterChip({
                            label,
                            value = "all",
                            options,
                            onChange,
                            allLabel
                          }) {
        const items = [{
          value: "all",
          label: allLabel || label
        }].concat((options || []).filter(Boolean));
        const sel = items.find(o => o.value === value) || items[0];
        return /*#__PURE__*/React.createElement(MenuChip, {
          chipClass: "chip filter" + (value !== "all" ? " on" : ""),
          chipLabel: sel.label,
          srLabel: label + ": " + sel.label,
          menuLabel: label,
          items: items,
          value: value,
          onChange: onChange
        });
      }

      /* Sort chip — presentation ORDER, not narrowing. There is no "unsorted" state,
   so it never takes the .on treatment that marks an active filter, and it
   renders in the bar's tail rather than in the facet run. */
      function SortChip({
                          label = "Sort",
                          value,
                          options,
                          onChange
                        }) {
        const items = (options || []).filter(Boolean);
        const sel = items.find(o => o.value === value) || items[0];
        return /*#__PURE__*/React.createElement(MenuChip, {
          chipClass: "chip sort",
          icon: "arrow-up-down",
          chipLabel: sel ? sel.label : label,
          srLabel: label + ": " + (sel ? sel.label : "default"),
          menuLabel: label,
          items: items,
          value: value,
          onChange: onChange
        });
      }

      /* ---- Filter bar ----------------------------------------------------------
   ONE bar shape for every list view, four control roles in a fixed order:
     1. <SearchInput>    free text
     2. <QuickFilters>   the ONE exclusive axis for the page — segmented and
                         counted, so "pick one of these" reads differently from
                         a facet menu
     3. <FilterChip>     single-select facet with many values (Type, Project…)
     4. .chip toggle     independent boolean narrowing ("Safe to remove")
   then Clear filters + the "X of Y" tally, pinned right. A page uses only the
   roles it needs, but never invents a fifth one. */
      function QuickFilters({
                              label = "Quick filter",
                              value,
                              onChange,
                              options
                            }) {
        return /*#__PURE__*/React.createElement("span", {
          className: "fb-seg",
          role: "radiogroup",
          "aria-label": label
        }, (options || []).filter(Boolean).map(o => /*#__PURE__*/React.createElement("button", {
          key: o.value,
          type: "button",
          role: "radio",
          className: "seg",
          "aria-checked": value === o.value,
          onClick: () => onChange && onChange(o.value)
        }, o.icon && /*#__PURE__*/React.createElement(Icon, {
          name: o.icon,
          size: 13
        }), o.label, typeof o.n === "number" && /*#__PURE__*/React.createElement("span", {
          className: "n"
        }, o.n))));
      }

      function FilterBar({
                           label,
                           children,
                           dirty,
                           onClear,
                           shown,
                           total,
                           unit,
                           sort
                         }) {
        return /*#__PURE__*/React.createElement("div", {
          className: "filterbar",
          role: "group",
          "aria-label": label
        }, children, /*#__PURE__*/React.createElement("span", {
          className: "fb-tail"
        }, sort, dirty && onClear && /*#__PURE__*/React.createElement("button", {
          className: "btn ghost sm",
          onClick: onClear
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "x",
          size: 14
        }), "Clear filters"), /*#__PURE__*/React.createElement("span", {
          className: "fb-count",
          "aria-live": "polite"
        }, shown, " of ", total, unit ? " " + unit : "")));
      }

      /* Facet option list built from rows — value + label + count, "all" excluded
   (FilterChip prepends it). Values with no rows are dropped, so a menu never
   offers a filter that can only return nothing. */
      function facetOptions(rows, get, label) {
        const seen = [];
        const n = {};
        (rows || []).forEach(r => {
          const v = get(r);
          if (v == null || v === "") return;
          if (!(v in n)) {
            n[v] = 0;
            seen.push(v);
          }
          n[v]++;
        });
        return seen.sort().map(v => ({
          value: v,
          label: label ? label(v) : v,
          n: n[v]
        }));
      }

      /* ---- Presentation order (sort) --------------------------------------------
   The card grids had no defined order at all — they rendered in whatever order
   the projection returned, which reads as random. Sort is NOT a filter: it
   never changes WHICH cards you see, so it sits outside the filter bar's
   dirty/clear contract (Clear filters must not silently reorder the grid) and
   lives in .fb-tail, visually apart from the facet chips.

   Every grid defaults to "attention first", and that default is bucketed by
   health tier rather than finely ranked: a card only moves when it crosses a
   tier, which is exactly when a jump is informative. A fine-grained ranking
   would reshuffle the grid under the pointer on every poll. Name breaks ties
   inside a tier, so positions stay predictable. */
      function cmpName(a, b) {
        return String(a == null ? "" : a).localeCompare(String(b == null ? "" : b), undefined, {
          numeric: true,
          sensitivity: "base"
        });
      }

      /* "40s ago" / "6h" / "2d" / "—" → minutes; unknown sorts last. A real
   projection orders on the timestamp behind these strings — the fixtures only
   carry the human form, so the sort key is parsed back out of it. */
      const AGO_UNIT = {
        s: 1 / 60,
        m: 1,
        h: 60,
        d: 1440,
        w: 10080
      };

      function agoMinutes(s) {
        const m = /(\d+(?:\.\d+)?)\s*([smhdw])/.exec(String(s == null ? "" : s));
        return m ? parseFloat(m[1]) * AGO_UNIT[m[2]] : Infinity;
      }

      /* "164 MiB" / "1.2 GB" → MiB. Unit-aware, so 900 MiB never outranks 2 GiB. */
      const SIZE_UNIT = {
        k: 1 / 1024,
        m: 1,
        g: 1024,
        t: 1048576
      };

      function sizeMiB(s) {
        const m = /(\d+(?:\.\d+)?)\s*([kmgt])/i.exec(String(s == null ? "" : s));
        return m ? parseFloat(m[1]) * SIZE_UNIT[m[2].toLowerCase()] : -1;
      }

      /* Apply a sort spec — { label, tier?, key?, dir? } — with name as the stable
   final tiebreak so equal keys never reorder between renders. */
      function sortCards(rows, spec, name) {
        if (!spec) return rows;
        return [...rows].sort((a, b) => {
          if (spec.tier) {
            const t = spec.tier(a) - spec.tier(b);
            if (t) return t;
          }
          if (spec.key) {
            const va = spec.key(a),
                vb = spec.key(b);
            const c = typeof va === "number" && typeof vb === "number" ? va - vb : cmpName(va, vb);
            if (c) return (spec.dir || 1) * c;
          }
          return cmpName(name(a), name(b));
        });
      }

      /* Menu options straight off a sort map, in declaration order. */
      function sortOptions(map) {
        return Object.keys(map).map(k => ({
          value: k,
          label: map[k].label
        }));
      }

      /* Force-refresh-against-policy eligibility — ONE definition, because the card
   overflow and the detail overflow must offer the same action for the same
   reasons (workloads.md § Progressive enrichment: "hidden until a Semver-pinned
   or Monitor state is present … digest-only pinned is not override-eligible").

   It was written as `update !== "available" && update !== "current"`, which also
   offered the override on states where forcing cannot do anything:
     - digest-pinned — the reference IS a digest, so there is no other digest to
       move to; overriding the policy changes nothing.
     - major — adopting a newer major is an IaC change, not a digest refresh.
     - registry-auth — the check itself failed to authenticate; forcing the
       dispatch cannot resolve a digest it was never able to read.
   Offering an override that provably no-ops is worse than hiding it: it invites
   an operator to bypass a policy for nothing. */
      function forceRefreshEligible(w) {
        if (!w) return false;
        if (w.update === "monitor") return true;
        return w.update === "pinned" && w.pinKind !== "digest";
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

      /* Blocked action with an accessible reason (review 3.4). Renders aria-disabled
   (NOT disabled) so the control stays in the tab order: the reason tooltip
   shows on hover AND :focus-within, and is mirrored to assistive tech via
   aria-describedby. Use for every disabled-with-reason control. */
      let _tipSeq = 0;

      function BlockedBtn({
                            className = "btn secondary",
                            icon,
                            iconSize = 15,
                            label,
                            ariaLabel,
                            reason,
                            tipEnd
                          }) {
        const idRef = React.useRef(null);
        if (!idRef.current) idRef.current = "blocked-tip-" + ++_tipSeq;
        return /*#__PURE__*/React.createElement("span", {
          className: "has-tip" + (tipEnd ? " tip-end" : "")
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: className,
          "aria-disabled": "true",
          "aria-describedby": reason ? idRef.current : undefined,
          "aria-label": ariaLabel,
          onClick: e => {
            e.preventDefault();
            e.stopPropagation();
          }
        }, icon && /*#__PURE__*/React.createElement(Icon, {
          name: icon,
          size: iconSize
        }), label), reason && /*#__PURE__*/React.createElement("span", {
          className: "tip",
          role: "tooltip",
          id: idRef.current
        }, reason));
      }

      /* Copy affordance — a real button in the tab order (review 3.5): announced
   label, copies the FULL value (never a truncated display string — §7.2), and
   confirms with a glyph swap + polite live region. */
      function Copyable({
                          text,
                          value,
                          what
                        }) {
        const [copied, setCopied] = React.useState(false);
        const doCopy = () => {
          try {
            navigator.clipboard && navigator.clipboard.writeText(String(value != null ? value : text));
          } catch (e) {
          }
          setCopied(true);
          setTimeout(() => setCopied(false), 1400);
        };
        return /*#__PURE__*/React.createElement("span", {
          className: "mono"
        }, text, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "copybtn" + (copied ? " copied" : ""),
          "aria-label": "Copy " + (what || "value"),
          onClick: doCopy
        }, /*#__PURE__*/React.createElement(Icon, {
          name: copied ? "check" : "copy",
          size: 13
        })), /*#__PURE__*/React.createElement("span", {
          className: "sr-only",
          role: "status",
          "aria-live": "polite"
        }, copied ? "Copied " + (what || "value") : ""));
      }

      /* Relative timestamp — "4m ago" displayed, absolute on hover + a machine
   datetime (review 4.5). One component so the rel↔abs convention can't drift. */
      function RelTime({
                         rel,
                         abs,
                         dateTime,
                         className
                       }) {
        return /*#__PURE__*/React.createElement("time", {
          className: "reltime mono" + (className ? " " + className : ""),
          dateTime: dateTime || (abs || "").replace(" ", "T"),
          title: abs
        }, rel || abs);
      }

      /* Pagination footer — table variant (review 4.1): range label + prev/next.
   For stream-style lists use the .pager.stream / load-older pattern instead
   (see Activity in MiscViews.jsx). */
      function Pager({
                       page,
                       pageSize,
                       total,
                       onPage,
                       loading
                     }) {
        const start = total === 0 ? 0 : page * pageSize + 1;
        const end = Math.min(total, (page + 1) * pageSize);
        return /*#__PURE__*/React.createElement("div", {
          className: "pager"
        }, loading && /*#__PURE__*/React.createElement("div", {
          className: "progress-top",
          "aria-hidden": "true"
        }, /*#__PURE__*/React.createElement("i", null)), /*#__PURE__*/React.createElement("span", {
          className: "pg-range",
          "aria-live": "polite"
        }, start, "\u2013", end, " of ", total), /*#__PURE__*/React.createElement("span", {
          className: "pg-ctl"
        }, /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          "aria-label": "Previous page",
          disabled: page === 0,
          onClick: () => onPage(page - 1)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-left",
          size: 15
        })), /*#__PURE__*/React.createElement("button", {
          className: "iconact",
          "aria-label": "Next page",
          disabled: end >= total,
          onClick: () => onPage(page + 1)
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "chevron-right",
          size: 15
        }))));
      }

      /* Sortable column header (review 4.2) — aria-sort on the th, whole content is
   the toggle button. Cycle: unsorted → asc → desc → unsorted. */
      function SortTh({
                        label,
                        k,
                        sort,
                        onSort,
                        num,
                        width
                      }) {
        const active = sort && sort.key === k;
        const dirWord = active ? sort.dir === 1 ? "ascending" : "descending" : "none";
        return /*#__PURE__*/React.createElement("th", {
          className: "sortable" + (num ? " num" : ""),
          "aria-sort": dirWord,
          style: width ? {
            width
          } : undefined
        }, /*#__PURE__*/React.createElement("button", {
          type: "button",
          className: "th-sort",
          onClick: () => onSort(k),
          title: active ? "Sorted " + dirWord + " — click to " + (sort.dir === 1 ? "reverse" : "clear") : "Sort by " + label
        }, label, /*#__PURE__*/React.createElement(Icon, {
          name: active ? sort.dir === 1 ? "arrow-up" : "arrow-down" : "arrow-up-down",
          size: 12
        })));
      }

      function sortRows(rows, sort) {
        if (!sort || !sort.key) return rows;
        return [...rows].sort((a, b) => {
          const va = a[sort.key],
              vb = b[sort.key];
          const na = parseFloat(va),
              nb = parseFloat(vb);
          const bothNum = !isNaN(na) && !isNaN(nb);
          const c = bothNum ? na - nb : String(va == null ? "" : va).localeCompare(String(vb == null ? "" : vb));
          return sort.dir * c;
        });
      }

      /* Reconnect countdown — honest about backoff (review §7.6): "retry in 4s ·
   attempt 3", mono/tabular. Backoff doubles per attempt, capped at 16s. */
      function RetryCountdown({
                                initial = 4,
                                attempt: a0 = 3
                              }) {
        const [left, setLeft] = React.useState(initial);
        const [attempt, setAttempt] = React.useState(a0);
        const delayRef = React.useRef(initial);
        React.useEffect(() => {
          const id = setInterval(() => {
            setLeft(s => {
              if (s > 1) return s - 1;
              delayRef.current = Math.min(16, delayRef.current * 2);
              setAttempt(a => a + 1);
              return delayRef.current;
            });
          }, 1000);
          return () => clearInterval(id);
        }, []);
        return /*#__PURE__*/React.createElement("span", {
          className: "mono tnum"
        }, "retry in ", left, "s \xB7 attempt ", attempt);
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
            borderRadius: "var(--radius-sm)"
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
            borderRadius: "var(--radius-full)"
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
            borderRadius: "var(--radius-sm)"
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
            borderRadius: "var(--radius-full)"
          }
        })))));
      }

      /* Empty state — invites the next action, never implies Runhold authors IaC. */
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
        ReleaseBadge,
        ReleasePill,
        hasNewRelease,
        releaseLatest,
        projectOf,
        QuickFilters,
        FilterBar,
        facetOptions
      });
      Object.assign(window, {
        Pill,
        StatusPill,
        StatusBadge,
        UpdateBadge,
        AgentPill,
        ConditionBadge,
        Stale,
        Skeleton,
        Empty,
        SearchInput,
        Copyable,
        OverflowMenu,
        FilterChip,
        BlockedBtn,
        RelTime,
        Pager,
        SortTh,
        sortRows,
        MenuChip,
        SortChip,
        forceRefreshEligible,
        sortCards,
        sortOptions,
        cmpName,
        agoMinutes,
        sizeMiB,
        RetryCountdown,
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

      /* Runhold console — mock data (attached to window.DL)
   Aligned to the canonical UI specs (navigation / workloads / dashboard /
   activity / nodes / resources / containers). "Workload" is the user-facing
   unit; it groups the underlying Swarm service / task / container observability
   objects. The Workload Detail + Container Detail redesign added the full
   instance-level field set (network / storage / process / limits / timing /
   image identity / logs support) and edge-case fixtures for state coverage. */
      window.DL = function() {
        const nodes = [{
          id: "castor",
          role: "manager",
          swarm: "ready",
          agent: "online",
          lastSeen: "now",
          cpus: 8,
          memTotal: "32 GiB",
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
          cpus: 8,
          memTotal: "32 GiB",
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
        },
          /* Degraded — agent connected but cannot reach its local Docker daemon. Node-local
     actions blocked, same as offline (nodes.md § Agent status); inventory is frozen. */
          {
            id: "rhea",
            role: "worker",
            swarm: "ready",
            agent: "degraded",
            lastSeen: "40s ago",
            cpus: 4,
            memTotal: "16 GiB",
            services: 1,
            containers: 3,
            leader: false,
            addr: "10.0.1.14",
            engine: "27.2",
            note: "Agent cannot reach the Docker daemon — inventory below is last-known.",
            disk: {
              total: "120 GB",
              used: "51 GB",
              reclaimable: "3.4 GB"
            },
            prune: {
              containers: [2, "0.2 GB"],
              images: [5, "0.9 GB"],
              buildcache: [0, "0.1 GB"],
              networks: [1, "—"],
              volumes: [1, "0.05 GB"],
              total: "1.2 GB"
            }
          }, {
            id: "helios",
            role: "worker",
            swarm: "ready",
            agent: "offline",
            lastSeen: "6m ago",
            cpus: 4,
            memTotal: "16 GiB",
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

        /* ---- Agents ----------------------------------------------------------------
     Enrolled agents, which are not the same set as nodes: an agent whose Docker
     daemon was unreachable from its first start never binds to a node, so it has
     no row on Nodes. The Agents inventory tile counts this list, not nodes.
       status    : online | degraded | offline
       node      : bound node id, or null when the agent never bound to one
       lastError : last Docker error the agent reported, or null               */
        /* Agents are enrolled independently of nodes — `agent-tethys` is enrolled but
     bound to no node, which is why this list is not simply derived from `nodes`
     and why Settings → Agents is the only surface that can show it at all (the
     Nodes page is keyed by node). `enrolled` is the join date; `lastSeen`
     mirrors the node heartbeat for bound agents. `version` carries the agent
     build, so controller/agent skew is visible on the fleet view. */
        const AGENT_META = {
          castor: {
            enrolled: "2025-11-04",
            version: "0.9.0"
          },
          pollux: {
            enrolled: "2025-11-04",
            version: "0.9.0"
          },
          rhea: {
            enrolled: "2026-01-19",
            version: "0.8.1"
          },
          helios: {
            enrolled: "2026-02-08",
            version: "0.9.0"
          }
        };
        const DAEMON_UNREACHABLE = "docker info: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?";
        const agents = [...nodes.map(n => ({
          id: "agent-" + n.id,
          hostname: n.id,
          node: n.id,
          status: n.agent,
          version: AGENT_META[n.id].version,
          enrolled: AGENT_META[n.id].enrolled,
          lastSeen: n.lastSeen,
          lastError: n.agent === "degraded" ? DAEMON_UNREACHABLE : n.agent === "offline" ? "heartbeat timeout: no session for 6m · last transport error: read tcp 10.0.1.14:51820: connection reset by peer" : null
        })), {
          id: "agent-tethys",
          hostname: "tethys",
          node: null,
          status: "degraded",
          version: "0.9.0",
          enrolled: "2026-05-29",
          lastSeen: "2h ago",
          lastError: DAEMON_UNREACHABLE
        }];

        /* ---- Workloads -----------------------------------------------------------
     Top-level (list) fields are unchanged; detail fields were added for the
     redesign. wl() fills sane defaults so every workload carries the full set
     the detail screen reads (no undefined access, no guessed values).
       type    : Swarm | Compose | Standalone
       status  : running | failed | paused | update-paused | pending | updating | complete
       update  : current | available | major | pinned | monitor | registry-auth
       release : ReleaseInfo (api/openapi.yaml), ABSENT unless the fixture states one —
                 no release object and status "none" are different claims: one is
                 "Runhold has no answer for this reference", the other is "the
                 repository publishes nothing newer". Release DETECTION, informational
                 only (principles.md 2.4). { status, runningTag, latestPatch,
                 latestMinor, latestMajor, candidates[], policySource,
                 failureClass?, failureDetail? }. status: none | patch-available |
                 minor-available | major-available | scheme-not-understood |
                 check-failed | digest-pinned | disabled.
                 Distinct from `update`: `update` is what Runhold may DO to the
                 declared reference; `release` is only what the repository has
                 published. project = compose || stack (null for standalone).
       mode    : replicated | global | job        (Swarm task mode)
       flags   : runtime condition badge keys
       pinKind : "semver" | "digest"              (how an image is pinned)
       noShell : true → distroless image, terminal has no shell             */
        const wl = o => Object.assign({
          serviceId: "—",
          stack: null,
          mode: "replicated",
          constraints: [],
          ports: [],
          networks: [],
          mounts: [],
          envNames: [],
          labels: {},
          configs: [],
          secrets: [],
          imageId: "—",
          platform: "linux/amd64",
          created: "—",
          logDriver: "json-file",
          logsAvailable: true,
          flags: [],
          cpu: 0,
          mem: "—",
          lastAction: "—"
        }, o);
        const workloads = [wl({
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
          serviceId: "x7k2p9d4m1qa",
          stack: "edge",
          mode: "replicated",
          created: "2026-04-02",
          imageId: "sha256:a91e7c…",
          platform: "linux/amd64",
          constraints: ["node.role == worker", "node.labels.tier == edge"],
          ports: [{
            published: 80,
            target: 80,
            proto: "tcp"
          }, {
            published: 443,
            target: 443,
            proto: "tcp"
          }],
          networks: ["ingress", "edge_proxy"],
          mounts: [{
            type: "bind",
            src: "/var/run/docker.sock",
            dest: "/var/run/docker.sock",
            ro: true
          }, {
            type: "volume",
            src: "traefik_acme",
            dest: "/acme",
            ro: false
          }],
          envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
          configs: ["traefik_static"],
          secrets: ["cf_dns_token"],
          labels: {
            "com.docker.stack.namespace": "edge",
            "traefik.enable": "true",
            "runhold.group": "edge",
            "runhold.description": "Public entrypoint — TLS termination and routing"
          },
          forensics: {
            declaredRef: "dhi.io/traefik:3",
            resolvedDigest: "sha256:e21097bb4…44a8",
            previousImage: "sha256:8be4471aa…d9c2",
            updateState: "rollback completed",
            updateMsg: "Update paused after task failures, then rolled back to the previous spec",
            lastStart: "2026-05-31 13:46:02 UTC",
            lastEnd: "2026-05-31 13:47:51 UTC",
            rollback: true,
            rollbackPhase: "completed",
            failures: [{
              task: "traefik.2",
              node: "pollux",
              reason: "task rejected · health check failed"
            }]
          }
        }), wl({
          id: "prometheus",
          release: {
            status: "patch-available",
            runningTag: "v3.0.0",
            latestPatch: "v3.0.4",
            candidates: [{
              tag: "v3.0.4",
              kind: "patch"
            }],
            policySource: "default"
          },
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
          compose: "monitoring",
          composeService: "prometheus",
          created: "2026-03-18",
          imageId: "sha256:3d9b41…",
          ports: [{
            published: 9090,
            target: 9090,
            proto: "tcp"
          }],
          networks: ["monitoring_default"],
          mounts: [{
            type: "volume",
            src: "prom_data",
            dest: "/prometheus",
            ro: false
          }, {
            type: "bind",
            src: "./prometheus.yml",
            dest: "/etc/prometheus/prometheus.yml",
            ro: true
          }],
          envNames: ["TZ"],
          labels: {
            "com.docker.compose.project": "monitoring",
            "com.docker.compose.service": "prometheus"
          }
        }), wl({
          id: "qbittorrent",
          release: {
            status: "minor-available",
            runningTag: "5.1.4",
            latestPatch: "5.1.5",
            latestMinor: "5.2.0",
            candidates: [{
              tag: "5.2.0",
              kind: "minor"
            }, {
              tag: "5.1.5",
              kind: "patch"
            }],
            policySource: "default"
          },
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
          serviceId: "q8b3t7r1n5xy",
          pinKind: "semver",
          created: "2026-02-09",
          imageId: "sha256:7c4a02…",
          ports: [{
            published: 8080,
            target: 8080,
            proto: "tcp"
          }, {
            published: 6881,
            target: 6881,
            proto: "tcp"
          }],
          networks: ["media_default"],
          mounts: [{
            type: "volume",
            src: "qbt_config",
            dest: "/config",
            ro: false
          }, {
            type: "volume",
            src: "downloads",
            dest: "/downloads",
            ro: false
          }],
          releases: ["5.1.5 available", "5.2.0 available"]
        }), wl({
          id: "jellyfin",
          type: "Compose",
          status: "running",
          update: "available",
          image: "jellyfin/jellyfin:10.9",
          replicas: [1, 1],
          nodes: ["pollux"],
          declared: "sha256:7d10ba22c…91fe",
          running: "sha256:7d10ba22c…91fe",
          remote: "sha256:0c4ee81fa…35b7",
          cpu: 0.087,
          mem: "164 MiB",
          lastAction: "shell opened 31m ago",
          compose: "media",
          composeService: "jellyfin",
          created: "2026-01-22",
          imageId: "sha256:b1d7e9…",
          ports: [{
            published: 8096,
            target: 8096,
            proto: "tcp"
          }],
          networks: ["media_default"],
          mounts: [{
            type: "volume",
            src: "jellyfin_config",
            dest: "/config",
            ro: false
          }, {
            type: "bind",
            src: "/srv/media",
            dest: "/media",
            ro: true
          }],
          envNames: ["JELLYFIN_PublishedServerUrl"],
          labels: {
            "com.docker.compose.project": "media",
            "com.docker.compose.service": "jellyfin"
          },
          release: {
            status: "check-failed",
            runningTag: "10.9",
            candidates: [],
            policySource: "default",
            failureClass: "rate_limited",
            failureDetail: "registry asked for a backoff before the tag list could be read"
          }
        }), wl({
          id: "postgres",
          release: {
            status: "major-available",
            runningTag: "16.2",
            latestMajor: "17.0",
            candidates: [{
              tag: "17.0",
              kind: "major"
            }],
            policySource: "default"
          },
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
          serviceId: "p5g1s9q2l8db",
          stack: "core",
          created: "2026-01-04",
          imageId: "sha256:2e88af…",
          networks: ["core_default"],
          mounts: [{
            type: "volume",
            src: "pg_data",
            dest: "/var/lib/postgresql/data",
            ro: false
          }],
          envNames: ["POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD"],
          secrets: ["pg_password"],
          labels: {
            "com.docker.stack.namespace": "core"
          }
        }), wl({
          id: "redis-cache",
          release: {
            status: "major-available",
            runningTag: "7.2",
            latestMajor: "7.4",
            candidates: [{
              tag: "7.4",
              kind: "major"
            }],
            policySource: "default"
          },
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
          health: "task exited · OOMKilled",
          forensics: {
            declaredRef: "redis:7.2",
            resolvedDigest: "—",
            previousImage: "—",
            updateState: "failed",
            updateMsg: "Task exited before reaching running state",
            lastStart: "2026-06-03 13:58:11 UTC",
            lastEnd: "2026-06-03 13:58:13 UTC",
            rollback: false,
            rollbackPhase: null,
            failures: [{
              task: "redis-cache.1",
              node: "helios",
              reason: "task exited · OOMKilled"
            }]
          },
          serviceId: "r3d1s5c9a2ch",
          stack: "core",
          created: "2026-01-04",
          imageId: "sha256:c4e881…",
          networks: ["core_default"],
          mounts: [{
            type: "volume",
            src: "redis_data",
            dest: "/data",
            ro: false
          }],
          envNames: ["REDIS_MAXMEMORY"],
          labels: {
            "com.docker.stack.namespace": "core"
          }
        }), wl({
          id: "rabbitmq",
          release: {
            status: "minor-available",
            runningTag: "3.13",
            latestMinor: "4.1",
            candidates: [{
              tag: "4.1",
              kind: "minor"
            }],
            policySource: "default"
          },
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
          logDriver: "syslog",
          logsAvailable: false,
          compose: "messaging",
          composeService: "rabbitmq",
          created: "2026-02-28",
          imageId: "sha256:5af0c2…",
          ports: [{
            published: 5672,
            target: 5672,
            proto: "tcp"
          }, {
            published: 15672,
            target: 15672,
            proto: "tcp"
          }],
          networks: ["messaging_default"],
          mounts: [{
            type: "volume",
            src: "rabbit_data",
            dest: "/var/lib/rabbitmq",
            ro: false
          }],
          envNames: ["RABBITMQ_DEFAULT_USER", "RABBITMQ_DEFAULT_PASS"],
          labels: {
            "com.docker.compose.project": "messaging",
            "com.docker.compose.service": "rabbitmq"
          }
        }), wl({
          id: "speedtest",
          release: {
            status: "scheme-not-understood",
            runningTag: "latest",
            candidates: [],
            policySource: "default"
          },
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
          created: "2026-05-20",
          imageId: "sha256:1c0ab7…",
          ports: [{
            published: 3000,
            target: 3000,
            proto: "tcp"
          }],
          networks: ["bridge"],
          mounts: [],
          envNames: [],
          labels: {}
        }), /* ---- Edge-case fixtures (state coverage) ---- */
          /* Updating — a rolling update in flight. One task is on the new spec, one is
     still starting → desired state (running) differs from current (starting). */
          wl({
            id: "api-gateway",
            release: {
              status: "minor-available",
              runningTag: "1.8",
              latestMinor: "1.9",
              candidates: [{
                tag: "1.9",
                kind: "minor"
              }],
              policySource: "default"
            },
            type: "Swarm",
            status: "updating",
            update: "current",
            image: "ghcr.io/acme/gateway:1.8",
            replicas: [2, 3],
            nodes: ["castor", "pollux"],
            declared: "sha256:0a44ee19c…7b2c",
            running: "sha256:0a44ee19c…7b2c",
            cpu: 0.211,
            mem: "340 MiB",
            lastAction: "rolling update started 40s ago",
            serviceId: "g4w9y2a7e3tk",
            stack: "edge",
            created: "2026-04-30",
            imageId: "sha256:0a44ee…",
            constraints: ["node.role == worker"],
            ports: [{
              published: 8088,
              target: 8088,
              proto: "tcp"
            }],
            networks: ["ingress", "edge_proxy"],
            mounts: [{
              type: "volume",
              src: "gw_cache",
              dest: "/var/cache/gw",
              ro: false
            }],
            envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
            configs: ["gateway_routes"],
            labels: {
              "com.docker.stack.namespace": "edge"
            },
            forensics: {
              declaredRef: "ghcr.io/acme/gateway:1.8",
              resolvedDigest: "sha256:0a44ee19c…7b2c",
              previousImage: "sha256:f1c0d8a44…9e7a",
              updateState: "updating",
              updateMsg: "Rolling task recreation in progress · 2 of 3 tasks on the new spec",
              lastStart: "2026-06-03 14:00:31 UTC",
              lastEnd: "—",
              rollback: false,
              rollbackPhase: null,
              failures: []
            }
          }),
          /* Rollback paused — Swarm stopped mid-rollback after the failure ratio was hit.
     `update-paused` (warn) is distinct from `paused` (neutral · docker pause). */
          wl({
            id: "payments",
            type: "Swarm",
            status: "update-paused",
            update: "available",
            image: "ghcr.io/acme/payments:4",
            replicas: [1, 2],
            nodes: ["castor", "pollux"],
            declared: "sha256:b7790aa12…3f4d",
            running: "sha256:c2218bd55…8a01",
            remote: "sha256:e90fa1c77…22bd",
            cpu: 0.064,
            mem: "190 MiB",
            lastAction: "rollback paused 5m ago",
            flags: ["rollback-detected"],
            serviceId: "p2y8m4e1n7ts",
            stack: "core",
            created: "2026-03-11",
            imageId: "sha256:c2218b…",
            constraints: [],
            ports: [{
              published: 9100,
              target: 9100,
              proto: "tcp"
            }],
            networks: ["core_default"],
            mounts: [],
            envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
            secrets: ["pay_webhook_secret"],
            labels: {
              "com.docker.stack.namespace": "core"
            },
            forensics: {
              declaredRef: "ghcr.io/acme/payments:4",
              resolvedDigest: "sha256:c2218bd55…8a01",
              previousImage: "sha256:b7790aa12…3f4d",
              updateState: "rollback paused",
              updateMsg: "Rollback paused — max failure ratio exceeded before all tasks reverted. 1 task still on the failed spec.",
              lastStart: "2026-06-03 13:55:10 UTC",
              lastEnd: "—",
              rollback: true,
              rollbackPhase: "paused",
              failures: [{
                task: "payments.2",
                node: "pollux",
                reason: "task failed · exit 1 · migrations error"
              }]
            }
          }),
          /* Registry auth/platform failure — image check could not authenticate; the
     declared image is arm64 while the cluster runs amd64. */
          wl({
            id: "internal-api",
            release: {
              status: "check-failed",
              runningTag: "2.4",
              candidates: [],
              policySource: "default",
              failureClass: "auth",
              failureDetail: "registry rejected the credential before the tag list could be read"
            },
            type: "Swarm",
            status: "running",
            update: "registry-auth",
            image: "ghcr.io/acme/internal-api:2.4",
            replicas: [1, 1],
            nodes: ["castor"],
            declared: "sha256:6612da09f…0c5e",
            running: "sha256:6612da09f…0c5e",
            cpu: 0.038,
            mem: "126 MiB",
            lastAction: "image check failed 6h ago",
            serviceId: "i9n2t5e8r1ap",
            stack: "core",
            created: "2026-05-02",
            platform: "linux/arm64",
            imageId: "sha256:6612da…",
            registryError: "401 Unauthorized — token expired for ghcr.io/acme",
            networks: ["core_default"],
            envNames: ["API_BASE_URL"],
            secrets: ["registry_token"],
            labels: {
              "com.docker.stack.namespace": "core"
            }
          }),
          /* Digest-pinned (immutable) — the declared reference is a digest, so no
     same-reference refresh is even possible. */
          wl({
            id: "vault",
            release: {
              status: "digest-pinned",
              runningTag: "—",
              candidates: [],
              policySource: "default"
            },
            type: "Swarm",
            status: "running",
            update: "pinned",
            image: "hashicorp/vault@sha256:44e1c9…f0",
            replicas: [1, 1],
            nodes: ["castor"],
            declared: "sha256:44e1c90bb…a3f0",
            running: "sha256:44e1c90bb…a3f0",
            cpu: 0.021,
            mem: "88 MiB",
            lastAction: "—",
            serviceId: "v4u1l7t9s2ec",
            stack: "core",
            pinKind: "digest",
            created: "2026-01-04",
            imageId: "sha256:44e1c9…",
            ports: [{
              published: 8200,
              target: 8200,
              proto: "tcp"
            }],
            networks: ["core_default"],
            mounts: [{
              type: "volume",
              src: "vault_data",
              dest: "/vault/data",
              ro: false
            }],
            envNames: ["VAULT_ADDR"],
            secrets: ["vault_unseal_key"],
            labels: {
              "com.docker.stack.namespace": "core"
            }
          }), /* Swarm job mode — run-to-completion, not a long-lived service. */
          wl({
            id: "backup-runner",
            type: "Swarm",
            status: "complete",
            update: "current",
            image: "ghcr.io/acme/backup:2.1",
            replicas: [0, 1],
            nodes: ["castor"],
            declared: "sha256:3ab77c01e…9d22",
            running: "sha256:3ab77c01e…9d22",
            cpu: 0,
            mem: "—",
            lastAction: "job completed 1h ago",
            serviceId: "b8a2c5k7r1un",
            stack: "core",
            mode: "job",
            created: "2026-05-28",
            imageId: "sha256:3ab77c…",
            networks: ["core_default"],
            mounts: [{
              type: "volume",
              src: "pg_data",
              dest: "/backup/pg",
              ro: true
            }],
            envNames: ["BACKUP_TARGET", "BACKUP_RETENTION"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.stack.job": "true"
            }
          }),
          /* Distroless / no-shell — terminal cannot attach a shell; not a failure. On
     the degraded node so degraded telemetry shows too. */
          wl({
            id: "coredns",
            release: {
              status: "patch-available",
              runningTag: "1.11",
              latestPatch: "1.11.3",
              candidates: [{
                tag: "1.11.3",
                kind: "patch"
              }],
              policySource: "default"
            },
            type: "Compose",
            status: "running",
            update: "current",
            image: "gcr.io/coredns/coredns:1.11",
            replicas: [1, 1],
            nodes: ["rhea"],
            declared: "sha256:91be40dd2…7c08",
            running: "sha256:91be40dd2…7c08",
            cpu: 0.009,
            mem: "24 MiB",
            lastAction: "—",
            compose: "infra",
            composeService: "coredns",
            noShell: true,
            created: "2026-04-14",
            imageId: "sha256:91be40…",
            ports: [{
              published: 53,
              target: 53,
              proto: "udp"
            }],
            networks: ["infra_default"],
            mounts: [{
              type: "bind",
              src: "./Corefile",
              dest: "/Corefile",
              ro: true
            }],
            envNames: [],
            labels: {
              "com.docker.compose.project": "infra",
              "com.docker.compose.service": "coredns"
            }
          })];

        /* ---- Swarm tasks (per service) -------------------------------------------
     Each task carries the observability fields tasks.md requires: id, slot,
     node, desired vs current state, error, exit code, image digest, container
     id when one exists, and timestamps. A task that failed *before* a container
     existed has containerId:null → Workload Detail opens task inspect, not
     Container Detail. */
        const tasks = {
          traefik: [{
            slot: "traefik.1",
            taskId: "z9d4f2a1",
            node: "castor",
            desired: "running",
            state: "running",
            since: "14m",
            digest: "sha256:e21097bb4…44a8",
            containerId: "traefik.1.x8d4f2"
          }, {
            slot: "traefik.2",
            taskId: "k1m9c7b3",
            node: "pollux",
            desired: "running",
            state: "running",
            since: "14m",
            digest: "sha256:e21097bb4…44a8",
            containerId: "traefik.2.k1m9c7"
          }],
          "redis-cache": [{
            slot: "redis-cache.1",
            taskId: "b3f0aa12",
            node: "helios",
            desired: "running",
            state: "failed",
            since: "2m",
            digest: "—",
            containerId: "redis-cache.1.b3f0aa",
            err: "exit 1 · OOMKilled",
            exitCode: 137
          }],
          "api-gateway": [{
            slot: "api-gateway.1",
            taskId: "g1a7e3",
            node: "castor",
            desired: "running",
            state: "running",
            since: "9d",
            digest: "sha256:0a44ee19c…7b2c",
            containerId: "api-gateway.1.g1a7e3"
          }, {
            slot: "api-gateway.2",
            taskId: "g2b8f4",
            node: "pollux",
            desired: "running",
            state: "starting",
            since: "38s",
            digest: "sha256:0a44ee19c…7b2c",
            containerId: "api-gateway.2.g2b8f4"
          }, /* Failed before a container existed — scheduler rejected the task; opens task inspect. */
            {
              slot: "api-gateway.3",
              taskId: "g3c9a5",
              node: "pollux",
              desired: "running",
              state: "rejected",
              since: "—",
              digest: "sha256:0a44ee19c…7b2c",
              containerId: null,
              err: "no suitable node (scheduling constraints not satisfiable)"
            }],
          payments: [{
            slot: "payments.1",
            taskId: "p1d2e3",
            node: "castor",
            desired: "running",
            state: "running",
            since: "5m",
            digest: "sha256:c2218bd55…8a01",
            containerId: "payments.1.p1d2e3"
          }, {
            slot: "payments.2",
            taskId: "p2f4a6",
            node: "pollux",
            desired: "shutdown",
            state: "failed",
            since: "5m",
            digest: "sha256:b7790aa12…3f4d",
            containerId: "payments.2.p2f4a6",
            err: "exit 1 · migrations error",
            exitCode: 1
          }],
          "internal-api": [{
            slot: "internal-api.1",
            taskId: "i1n2a3",
            node: "castor",
            desired: "running",
            state: "running",
            since: "6h",
            digest: "sha256:6612da09f…0c5e",
            containerId: "internal-api.1.i1n2a3"
          }],
          vault: [{
            slot: "vault.1",
            taskId: "v1a2u3",
            node: "castor",
            desired: "running",
            state: "running",
            since: "21d",
            digest: "sha256:44e1c90bb…a3f0",
            containerId: "vault.1.v1a2u3"
          }],
          "backup-runner": [{
            slot: "backup-runner.1",
            taskId: "b1k2u3",
            node: "castor",
            desired: "shutdown",
            state: "complete",
            since: "1h",
            digest: "sha256:3ab77c01e…9d22",
            containerId: "backup-runner.1.b1k2u3",
            exitCode: 0
          }],
          postgres: [{
            slot: "postgres.1",
            taskId: "p9g1s2",
            node: "castor",
            desired: "running",
            state: "running",
            since: "20d",
            digest: "sha256:5f0d7c93b…aa10",
            containerId: "postgres.1.p9g1s2"
          }],
          qbittorrent: [{
            slot: "qbittorrent.1",
            taskId: "q8b3t7",
            node: "castor",
            desired: "running",
            state: "running",
            since: "12d",
            digest: "sha256:9f2a1c7b4e…e4a0",
            containerId: "qbittorrent.1.q8b3t7"
          }]
        };

        /* ---- Containers — instance-scoped, the escape hatch behind Workloads -------
     mk() applies the full Container-Detail field set (containers.md § Required
     Information) so every container resolves to a complete detail page; values
     unknown from the Docker API are left as "—" rather than invented. */
        const mk = o => Object.assign({
          health: null,
          restartCount: 0,
          exitCode: null,
          desiredState: "running",
          taskErr: null,
          taskId: null,
          slot: null,
          created: "—",
          started: "—",
          finished: null,
          imageId: "—",
          repoDigests: [],
          platform: "linux/amd64",
          networks: [],
          exposedPorts: [],
          publishedPorts: [],
          mounts: [],
          entrypoint: "—",
          command: "—",
          workdir: "/",
          cpuLimit: "—",
          memLimit: "—",
          cpuReservation: "—",
          memReservation: "—",
          labels: {},
          envNames: [],
          logDriver: "json-file",
          logsAvailable: true,
          noShell: false,
          composeProject: null,
          composeService: null,
          engine: "27.3"
        }, o);
        const containers = [mk({
          id: "traefik.1.x8d4f2",
          name: "traefik.1.x8d4f2",
          shortId: "9f2a1c7b4e8d",
          fullId: "9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f0d7c93baa105f0d7c93b",
          workload: "traefik",
          owner: "Swarm service",
          node: "castor",
          state: "running",
          health: "healthy",
          image: "dhi.io/traefik:3",
          since: "14m",
          taskId: "z9d4f2a1",
          slot: "traefik.1",
          restartCount: 0,
          created: "2026-05-31 13:46:02",
          started: "2026-05-31 13:46:05",
          imageId: "sha256:a91e7c…",
          repoDigests: ["dhi.io/traefik@sha256:e21097bb4…44a8"],
          platform: "linux/amd64",
          networks: [{
            name: "ingress",
            ip: "10.0.9.4"
          }, {
            name: "edge_proxy",
            ip: "172.18.0.4"
          }],
          exposedPorts: ["80/tcp", "443/tcp", "8080/tcp"],
          publishedPorts: [{
            published: 80,
            target: 80,
            proto: "tcp"
          }, {
            published: 443,
            target: 443,
            proto: "tcp"
          }],
          mounts: [{
            type: "bind",
            src: "/var/run/docker.sock",
            dest: "/var/run/docker.sock",
            ro: true
          }, {
            type: "volume",
            src: "traefik_acme",
            dest: "/acme",
            ro: false
          }],
          entrypoint: "/entrypoint.sh",
          command: "traefik --configFile=/etc/traefik/traefik.yml",
          workdir: "/",
          cpuLimit: "1.0",
          memLimit: "256 MiB",
          cpuReservation: "0.25",
          memReservation: "64 MiB",
          envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
          labels: {
            "com.docker.stack.namespace": "edge",
            "com.docker.swarm.service.name": "traefik",
            "com.docker.swarm.task.id": "z9d4f2a1"
          }
        }), mk({
          id: "traefik.2.k1m9c7",
          name: "traefik.2.k1m9c7",
          shortId: "k1m9c7b3aa44",
          fullId: "k1m9c7b3aa4408e44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de",
          workload: "traefik",
          owner: "Swarm service",
          node: "pollux",
          state: "running",
          health: "healthy",
          image: "dhi.io/traefik:3",
          since: "14m",
          taskId: "k1m9c7b3",
          slot: "traefik.2",
          restartCount: 1,
          created: "2026-05-31 13:46:02",
          started: "2026-05-31 13:47:51",
          imageId: "sha256:a91e7c…",
          repoDigests: ["dhi.io/traefik@sha256:e21097bb4…44a8"],
          platform: "linux/amd64",
          networks: [{
            name: "ingress",
            ip: "10.0.9.5"
          }, {
            name: "edge_proxy",
            ip: "172.18.0.5"
          }],
          exposedPorts: ["80/tcp", "443/tcp", "8080/tcp"],
          publishedPorts: [{
            published: 80,
            target: 80,
            proto: "tcp"
          }, {
            published: 443,
            target: 443,
            proto: "tcp"
          }],
          mounts: [{
            type: "bind",
            src: "/var/run/docker.sock",
            dest: "/var/run/docker.sock",
            ro: true
          }, {
            type: "volume",
            src: "traefik_acme",
            dest: "/acme",
            ro: false
          }],
          entrypoint: "/entrypoint.sh",
          command: "traefik --configFile=/etc/traefik/traefik.yml",
          workdir: "/",
          cpuLimit: "1.0",
          memLimit: "256 MiB",
          cpuReservation: "0.25",
          memReservation: "64 MiB",
          envNames: ["TRAEFIK_API_DASHBOARD", "TRAEFIK_LOG_LEVEL", "CF_DNS_API_TOKEN"],
          labels: {
            "com.docker.stack.namespace": "edge",
            "com.docker.swarm.service.name": "traefik",
            "com.docker.swarm.task.id": "k1m9c7b3"
          }
        }), mk({
          id: "prometheus-server.1",
          name: "monitoring-prometheus-1",
          shortId: "3d9b41c8e7a2",
          fullId: "3d9b41c8e7a25f0d7c93baa10aa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44",
          workload: "prometheus",
          owner: "Compose service",
          node: "pollux",
          state: "running",
          health: "healthy",
          image: "prom/prometheus:v3",
          since: "3h",
          composeProject: "monitoring",
          composeService: "prometheus",
          restartCount: 0,
          created: "2026-06-03 11:02:14",
          started: "2026-06-03 11:02:16",
          imageId: "sha256:3d9b41…",
          repoDigests: ["prom/prometheus@sha256:5f0d7c93b…aa10"],
          networks: [{
            name: "monitoring_default",
            ip: "172.20.0.2"
          }],
          exposedPorts: ["9090/tcp"],
          publishedPorts: [{
            published: 9090,
            target: 9090,
            proto: "tcp"
          }],
          mounts: [{
            type: "volume",
            src: "prom_data",
            dest: "/prometheus",
            ro: false
          }, {
            type: "bind",
            src: "./prometheus.yml",
            dest: "/etc/prometheus/prometheus.yml",
            ro: true
          }],
          entrypoint: "/bin/prometheus",
          command: "--config.file=/etc/prometheus/prometheus.yml",
          workdir: "/prometheus",
          cpuLimit: "—",
          memLimit: "1 GiB",
          envNames: ["TZ"],
          labels: {
            "com.docker.compose.project": "monitoring",
            "com.docker.compose.service": "prometheus",
            "runhold.group": "observability",
            "runhold.description": "Metrics store for the cluster dashboards"
          }
        }), mk({
          id: "jellyfin.1",
          name: "media-jellyfin-1",
          shortId: "b1d7e9f4c0a8",
          fullId: "b1d7e9f4c0a891fe7d10ba22c91fe7d10ba22c9f2a1c7b4e8d3c1a77de9c2a1b8e44a8",
          workload: "jellyfin",
          owner: "Compose service",
          node: "pollux",
          state: "running",
          health: "healthy",
          image: "jellyfin/jellyfin:10.9",
          since: "2d",
          composeProject: "media",
          composeService: "jellyfin",
          restartCount: 0,
          created: "2026-06-01 09:14:00",
          started: "2026-06-01 09:14:03",
          imageId: "sha256:b1d7e9…",
          repoDigests: ["jellyfin/jellyfin@sha256:7d10ba22c…91fe"],
          networks: [{
            name: "media_default",
            ip: "172.19.0.3"
          }],
          exposedPorts: ["8096/tcp"],
          publishedPorts: [{
            published: 8096,
            target: 8096,
            proto: "tcp"
          }],
          mounts: [{
            type: "volume",
            src: "jellyfin_config",
            dest: "/config",
            ro: false
          }, {
            type: "bind",
            src: "/srv/media",
            dest: "/media",
            ro: true
          }],
          entrypoint: "/jellyfin/jellyfin",
          command: "—",
          workdir: "/",
          memLimit: "2 GiB",
          envNames: ["JELLYFIN_PublishedServerUrl"],
          labels: {
            "com.docker.compose.project": "media",
            "com.docker.compose.service": "jellyfin"
          }
        }), mk({
          id: "postgres.1.p9g1s2",
          name: "postgres.1.p9g1s2",
          shortId: "2e88af0d7c93",
          fullId: "2e88af0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f",
          workload: "postgres",
          owner: "Swarm service",
          node: "castor",
          state: "running",
          health: "healthy",
          image: "postgres:16.2",
          since: "20d",
          taskId: "p9g1s2",
          slot: "postgres.1",
          restartCount: 0,
          created: "2026-05-14 02:10:00",
          started: "2026-05-14 02:10:04",
          imageId: "sha256:2e88af…",
          repoDigests: ["postgres@sha256:5f0d7c93b…aa10"],
          networks: [{
            name: "core_default",
            ip: "10.0.7.2"
          }],
          exposedPorts: ["5432/tcp"],
          publishedPorts: [],
          mounts: [{
            type: "volume",
            src: "pg_data",
            dest: "/var/lib/postgresql/data",
            ro: false
          }],
          entrypoint: "docker-entrypoint.sh",
          command: "postgres",
          workdir: "/",
          memLimit: "1 GiB",
          envNames: ["POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD"],
          labels: {
            "com.docker.stack.namespace": "core",
            "com.docker.swarm.service.name": "postgres"
          }
        }), mk({
          id: "redis-cache.1.b3f0aa",
          name: "redis-cache.1.b3f0aa",
          shortId: "c4e8810ff2a3",
          fullId: "c4e8810ff2a31aa105f0d7c93b9f2a1c7b4e8d3c1a77de9c2a1b8e44a8e21097bb4f",
          workload: "redis-cache",
          owner: "Swarm service",
          node: "helios",
          state: "failed",
          health: null,
          image: "redis:7.2",
          since: "—",
          taskId: "b3f0aa12",
          slot: "redis-cache.1",
          desiredState: "running",
          restartCount: 4,
          exitCode: 137,
          taskErr: "task: non-zero exit (137) · OOMKilled",
          created: "2026-06-03 13:50:11",
          started: "2026-06-03 13:51:00",
          finished: "2026-06-03 14:00:11",
          imageId: "sha256:c4e881…",
          repoDigests: ["redis@sha256:c4e8810ff…2a31"],
          networks: [{
            name: "core_default",
            ip: "10.0.7.9"
          }],
          exposedPorts: ["6379/tcp"],
          publishedPorts: [],
          mounts: [{
            type: "volume",
            src: "redis_data",
            dest: "/data",
            ro: false
          }],
          entrypoint: "docker-entrypoint.sh",
          command: "redis-server --maxmemory 256mb",
          workdir: "/data",
          cpuLimit: "0.5",
          memLimit: "256 MiB",
          envNames: ["REDIS_MAXMEMORY"],
          labels: {
            "com.docker.stack.namespace": "core",
            "com.docker.swarm.service.name": "redis-cache"
          }
        }), mk({
          id: "rabbitmq.1",
          name: "messaging-rabbitmq-1",
          shortId: "5af0c2e70b8d",
          fullId: "5af0c2e70b8d42cc9f5e70b8d42cc9f5e70b8d9f2a1c7b4e8d3c1a77de9c2a1b8e44",
          workload: "rabbitmq",
          owner: "Compose service",
          node: "helios",
          state: "running",
          health: "stale",
          image: "rabbitmq:3.13-management",
          since: "—",
          composeProject: "messaging",
          composeService: "rabbitmq",
          restartCount: 0,
          created: "2026-05-28 18:00:00",
          started: "2026-05-28 18:00:09",
          imageId: "sha256:5af0c2…",
          repoDigests: ["rabbitmq@sha256:2cc9f5e70…b8d4"],
          networks: [{
            name: "messaging_default",
            ip: "172.21.0.2"
          }],
          exposedPorts: ["5672/tcp", "15672/tcp"],
          publishedPorts: [{
            published: 5672,
            target: 5672,
            proto: "tcp"
          }, {
            published: 15672,
            target: 15672,
            proto: "tcp"
          }],
          mounts: [{
            type: "volume",
            src: "rabbit_data",
            dest: "/var/lib/rabbitmq",
            ro: false
          }],
          entrypoint: "docker-entrypoint.sh",
          command: "rabbitmq-server",
          workdir: "/",
          logDriver: "syslog",
          logsAvailable: false,
          envNames: ["RABBITMQ_DEFAULT_USER", "RABBITMQ_DEFAULT_PASS"],
          labels: {
            "com.docker.compose.project": "messaging",
            "com.docker.compose.service": "rabbitmq"
          }
        }), mk({
          id: "open-speed-test",
          name: "open-speed-test",
          shortId: "1c0ab771177d",
          fullId: "1c0ab771177de9c2a1b8e44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c",
          workload: "speedtest",
          owner: "Standalone container",
          node: "castor",
          state: "running",
          health: "healthy",
          image: "openspeedtest/latest",
          since: "9d",
          restartCount: 0,
          created: "2026-05-31 08:00:00",
          started: "2026-05-31 08:00:02",
          imageId: "sha256:1c0ab7…",
          repoDigests: ["openspeedtest@sha256:1c0ab7711…77de"],
          networks: [{
            name: "bridge",
            ip: "172.17.0.6"
          }],
          exposedPorts: ["3000/tcp"],
          publishedPorts: [{
            published: 3000,
            target: 3000,
            proto: "tcp"
          }],
          mounts: [],
          entrypoint: "/bin/sh",
          command: "-c /start.sh",
          workdir: "/",
          envNames: [],
          labels: {}
        }), /* Edge-case container fixtures */
          mk({
            id: "api-gateway.1.g1a7e3",
            name: "api-gateway.1.g1a7e3",
            shortId: "0a44ee19c7b2",
            fullId: "0a44ee19c7b2ce44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77de9c",
            workload: "api-gateway",
            owner: "Swarm service",
            node: "castor",
            state: "running",
            health: "healthy",
            image: "ghcr.io/acme/gateway:1.8",
            since: "9d",
            taskId: "g1a7e3",
            slot: "api-gateway.1",
            restartCount: 0,
            created: "2026-05-25 10:00:00",
            started: "2026-05-25 10:00:03",
            imageId: "sha256:0a44ee…",
            repoDigests: ["ghcr.io/acme/gateway@sha256:0a44ee19c…7b2c"],
            networks: [{
              name: "ingress",
              ip: "10.0.9.8"
            }, {
              name: "edge_proxy",
              ip: "172.18.0.8"
            }],
            exposedPorts: ["8088/tcp"],
            publishedPorts: [{
              published: 8088,
              target: 8088,
              proto: "tcp"
            }],
            mounts: [{
              type: "volume",
              src: "gw_cache",
              dest: "/var/cache/gw",
              ro: false
            }],
            entrypoint: "/gateway",
            command: "serve --config /etc/gw/config.yml",
            workdir: "/",
            cpuLimit: "2.0",
            memLimit: "512 MiB",
            envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
            labels: {
              "com.docker.stack.namespace": "edge",
              "com.docker.swarm.service.name": "api-gateway"
            }
          }), mk({
            id: "api-gateway.2.g2b8f4",
            name: "api-gateway.2.g2b8f4",
            shortId: "0a44ee19c7b2",
            fullId: "0a44ee19c7b2ce44a8e21097bb4f0d7c93baa105f0d7c93b9f2a1c7b4e8d3c1a77df0",
            workload: "api-gateway",
            owner: "Swarm service",
            node: "pollux",
            state: "starting",
            health: "starting",
            image: "ghcr.io/acme/gateway:1.8",
            since: "38s",
            taskId: "g2b8f4",
            slot: "api-gateway.2",
            desiredState: "running",
            restartCount: 0,
            created: "2026-06-03 14:00:31",
            started: "2026-06-03 14:00:33",
            imageId: "sha256:0a44ee…",
            repoDigests: ["ghcr.io/acme/gateway@sha256:0a44ee19c…7b2c"],
            networks: [{
              name: "ingress",
              ip: "10.0.9.9"
            }, {
              name: "edge_proxy",
              ip: "172.18.0.9"
            }],
            exposedPorts: ["8088/tcp"],
            publishedPorts: [{
              published: 8088,
              target: 8088,
              proto: "tcp"
            }],
            mounts: [{
              type: "volume",
              src: "gw_cache",
              dest: "/var/cache/gw",
              ro: false
            }],
            entrypoint: "/gateway",
            command: "serve --config /etc/gw/config.yml",
            workdir: "/",
            cpuLimit: "2.0",
            memLimit: "512 MiB",
            envNames: ["GW_UPSTREAMS", "GW_LOG_FORMAT"],
            labels: {
              "com.docker.stack.namespace": "edge",
              "com.docker.swarm.service.name": "api-gateway"
            }
          }), mk({
            id: "payments.1.p1d2e3",
            name: "payments.1.p1d2e3",
            shortId: "c2218bd558a0",
            fullId: "c2218bd558a01e90fa1c7722bd3f4db7790aa123f4dc2218bd558a01e90fa1c7722bd",
            workload: "payments",
            owner: "Swarm service",
            node: "castor",
            state: "running",
            health: "healthy",
            image: "ghcr.io/acme/payments:4",
            since: "5m",
            taskId: "p1d2e3",
            slot: "payments.1",
            restartCount: 0,
            created: "2026-06-03 13:55:10",
            started: "2026-06-03 13:55:13",
            imageId: "sha256:c2218b…",
            repoDigests: ["ghcr.io/acme/payments@sha256:c2218bd55…8a01"],
            networks: [{
              name: "core_default",
              ip: "10.0.7.20"
            }],
            exposedPorts: ["9100/tcp"],
            publishedPorts: [{
              published: 9100,
              target: 9100,
              proto: "tcp"
            }],
            mounts: [],
            entrypoint: "/payments",
            command: "serve",
            workdir: "/",
            cpuLimit: "1.0",
            memLimit: "256 MiB",
            envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.swarm.service.name": "payments"
            }
          }), mk({
            id: "payments.2.p2f4a6",
            name: "payments.2.p2f4a6",
            shortId: "b7790aa123f4",
            fullId: "b7790aa123f4dc2218bd558a01e90fa1c7722bdb7790aa123f4dc2218bd558a01e90fa",
            workload: "payments",
            owner: "Swarm service",
            node: "pollux",
            state: "failed",
            health: null,
            image: "ghcr.io/acme/payments:4",
            since: "—",
            taskId: "p2f4a6",
            slot: "payments.2",
            desiredState: "shutdown",
            restartCount: 2,
            exitCode: 1,
            taskErr: "task: non-zero exit (1) · migrations error",
            created: "2026-06-03 13:55:10",
            started: "2026-06-03 13:55:14",
            finished: "2026-06-03 13:56:02",
            imageId: "sha256:b7790a…",
            repoDigests: ["ghcr.io/acme/payments@sha256:b7790aa12…3f4d"],
            networks: [{
              name: "core_default",
              ip: "10.0.7.21"
            }],
            exposedPorts: ["9100/tcp"],
            publishedPorts: [],
            mounts: [],
            entrypoint: "/payments",
            command: "serve",
            workdir: "/",
            cpuLimit: "1.0",
            memLimit: "256 MiB",
            envNames: ["PAY_PROVIDER", "PAY_WEBHOOK_SECRET"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.swarm.service.name": "payments"
            }
          }), mk({
            id: "internal-api.1.i1n2a3",
            name: "internal-api.1.i1n2a3",
            shortId: "6612da09f0c5",
            fullId: "6612da09f0c5e6612da09f0c5e6612da09f0c5e9f2a1c7b4e8d3c1a77de9c2a1b8e44",
            workload: "internal-api",
            owner: "Swarm service",
            node: "castor",
            state: "running",
            health: "healthy",
            image: "ghcr.io/acme/internal-api:2.4",
            since: "6h",
            taskId: "i1n2a3",
            slot: "internal-api.1",
            restartCount: 0,
            created: "2026-06-03 08:00:00",
            started: "2026-06-03 08:00:04",
            imageId: "sha256:6612da…",
            repoDigests: ["ghcr.io/acme/internal-api@sha256:6612da09f…0c5e"],
            platform: "linux/arm64",
            networks: [{
              name: "core_default",
              ip: "10.0.7.30"
            }],
            exposedPorts: ["8080/tcp"],
            publishedPorts: [],
            mounts: [],
            entrypoint: "/api",
            command: "serve",
            workdir: "/",
            cpuLimit: "1.0",
            memLimit: "256 MiB",
            envNames: ["API_BASE_URL"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.swarm.service.name": "internal-api"
            }
          }), mk({
            id: "vault.1.v1a2u3",
            name: "vault.1.v1a2u3",
            shortId: "44e1c90bba3f",
            fullId: "44e1c90bba3f044e1c90bba3f044e1c90bba3f09f2a1c7b4e8d3c1a77de9c2a1b8e44a",
            workload: "vault",
            owner: "Swarm service",
            node: "castor",
            state: "running",
            health: "healthy",
            image: "hashicorp/vault@sha256:44e1c9…f0",
            since: "21d",
            taskId: "v1a2u3",
            slot: "vault.1",
            restartCount: 0,
            created: "2026-05-13 00:00:00",
            started: "2026-05-13 00:00:05",
            imageId: "sha256:44e1c9…",
            repoDigests: ["hashicorp/vault@sha256:44e1c90bb…a3f0"],
            networks: [{
              name: "core_default",
              ip: "10.0.7.40"
            }],
            exposedPorts: ["8200/tcp"],
            publishedPorts: [{
              published: 8200,
              target: 8200,
              proto: "tcp"
            }],
            mounts: [{
              type: "volume",
              src: "vault_data",
              dest: "/vault/data",
              ro: false
            }],
            entrypoint: "/usr/local/bin/docker-entrypoint.sh",
            command: "vault server -config=/vault/config",
            workdir: "/",
            memLimit: "128 MiB",
            envNames: ["VAULT_ADDR"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.swarm.service.name": "vault"
            }
          }), mk({
            id: "backup-runner.1.b1k2u3",
            name: "backup-runner.1.b1k2u3",
            shortId: "3ab77c01e9d2",
            fullId: "3ab77c01e9d223ab77c01e9d223ab77c01e9d229f2a1c7b4e8d3c1a77de9c2a1b8e44",
            workload: "backup-runner",
            owner: "Swarm service",
            node: "castor",
            state: "complete",
            health: null,
            image: "ghcr.io/acme/backup:2.1",
            since: "1h",
            taskId: "b1k2u3",
            slot: "backup-runner.1",
            desiredState: "shutdown",
            restartCount: 0,
            exitCode: 0,
            created: "2026-06-03 13:00:00",
            started: "2026-06-03 13:00:05",
            finished: "2026-06-03 13:04:41",
            imageId: "sha256:3ab77c…",
            repoDigests: ["ghcr.io/acme/backup@sha256:3ab77c01e…9d22"],
            networks: [{
              name: "core_default",
              ip: "10.0.7.50"
            }],
            exposedPorts: [],
            publishedPorts: [],
            mounts: [{
              type: "volume",
              src: "pg_data",
              dest: "/backup/pg",
              ro: true
            }],
            entrypoint: "/backup.sh",
            command: "--target s3://acme-backups",
            workdir: "/",
            envNames: ["BACKUP_TARGET", "BACKUP_RETENTION"],
            labels: {
              "com.docker.stack.namespace": "core",
              "com.docker.stack.job": "true"
            }
          }), mk({
            id: "coredns.1",
            name: "infra-coredns-1",
            shortId: "91be40dd27c0",
            fullId: "91be40dd27c0891be40dd27c0891be40dd27c089f2a1c7b4e8d3c1a77de9c2a1b8e44",
            workload: "coredns",
            owner: "Compose service",
            node: "rhea",
            state: "running",
            health: "healthy",
            image: "gcr.io/coredns/coredns:1.11",
            since: "26d",
            composeProject: "infra",
            composeService: "coredns",
            restartCount: 0,
            created: "2026-05-08 12:00:00",
            started: "2026-05-08 12:00:01",
            imageId: "sha256:91be40…",
            repoDigests: ["gcr.io/coredns/coredns@sha256:91be40dd2…7c08"],
            networks: [{
              name: "infra_default",
              ip: "172.22.0.2"
            }],
            exposedPorts: ["53/udp", "53/tcp"],
            publishedPorts: [{
              published: 53,
              target: 53,
              proto: "udp"
            }],
            mounts: [{
              type: "bind",
              src: "./Corefile",
              dest: "/Corefile",
              ro: true
            }],
            entrypoint: "/coredns",
            command: "-conf /Corefile",
            workdir: "/",
            noShell: true,
            memLimit: "64 MiB",
            envNames: [],
            labels: {
              "com.docker.compose.project": "infra",
              "com.docker.compose.service": "coredns"
            }
          })];

        /* ---- Resources — non-primary Docker objects, grouped per resources.md. */
        const resources = {
          networks: [{
            name: "ingress",
            driver: "overlay",
            scope: "swarm",
            attachable: false,
            internal: false,
            system: true
          }, {
            name: "core_default",
            driver: "overlay",
            scope: "swarm",
            attachable: true,
            internal: false
          }, {
            name: "media_default",
            driver: "bridge",
            scope: "local",
            attachable: true,
            internal: false
          }, {
            name: "tmp_buildx",
            driver: "bridge",
            scope: "local",
            attachable: true,
            internal: false
          },
            /* Evidence-incomplete: this network lives on `helios`, whose agent is offline, so the
       consumer projection cannot establish either answer and must report unknown — never safe
       (resources.md, data-model.md). `evidence: "offline"` is what a real projection derives
       from the owning agent's state; here it is authored so the state has a fixture at all. */
            {
              name: "helios_default",
              driver: "bridge",
              scope: "local",
              attachable: true,
              internal: false,
              evidence: "offline",
              node: "helios"
            }],
          volumes: [{
            name: "pg_data",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/pg_data/_data",
            lastUsed: "now",
            protected: true
          }, {
            name: "jellyfin_config",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/jellyfin_config/_data",
            lastUsed: "now",
            protected: false
          }, {
            name: "old_cache_2024",
            driver: "local",
            mountpoint: "/var/lib/docker/volumes/old_cache_2024/_data",
            lastUsed: "94d ago",
            protected: false
          }, /* Protected AND unused — Remove is offered, and the protect label blocks INSIDE the preflight (resources.md). */
            {
              name: "pg_backup_2025",
              driver: "local",
              mountpoint: "/var/lib/docker/volumes/pg_backup_2025/_data",
              lastUsed: "212d ago",
              protected: true
            }],
          configs: [{
            name: "traefik_static",
            created: "12d ago",
            labels: ["com.docker.stack.namespace=edge"]
          }, {
            name: "gateway_routes",
            created: "34d ago",
            labels: ["com.docker.stack.namespace=edge"]
          }, {
            name: "promtail_legacy",
            created: "210d ago",
            labels: []
          }],
          /* Every secret a workload declares has a row here, so the derived "Used by
       services" count and the consumers panel describe the same cluster the
       workload list does. `smtp_password` is declared by nothing on purpose — it
       is the unused, safe-to-remove case. */
          secrets: [{
            name: "pg_password",
            created: "30d ago"
          }, {
            name: "cf_dns_token",
            created: "30d ago"
          }, {
            name: "registry_token",
            created: "30d ago"
          }, {
            name: "pay_webhook_secret",
            created: "62d ago"
          }, {
            name: "vault_unseal_key",
            created: "150d ago"
          }, {
            name: "smtp_password",
            created: "30d ago"
          }],
          /* `running` is the digest the node actually runs (known locally, always
       present); `remote` is what the reference resolves to at the registry — it
       is absent when policy skips the check (pinned) or the check failed
       (registry auth). Splitting them is what makes an auth failure legible:
       running is known, remote is not. `checkedAgo` (minutes) is the sort key
       behind the human `lastChecked` string. */
          images: [{
            ref: "dhi.io/traefik:3",
            registry: "dhi.io",
            running: "sha256:e21097bb4…44a8",
            remote: "sha256:7c1d40a9f…b0e2",
            lastChecked: "4m ago",
            checkedAgo: 4,
            size: "184 MB",
            platform: "linux/amd64",
            update: "available",
            policy: "Auto-refresh",
            policySource: "config",
            release: {
              status: "none",
              runningTag: "3",
              candidates: [],
              policySource: "config"
            }
          }, {
            ref: "redis:7.2",
            registry: "docker.io",
            running: "sha256:c4e8810ff…2a31",
            remote: "sha256:c4e8810ff…2a31",
            lastChecked: "4m ago",
            checkedAgo: 4,
            size: "41 MB",
            platform: "linux/amd64",
            update: "major",
            from: "7.2",
            to: "7.4",
            policy: "Auto-refresh",
            policySource: "default",
            release: {
              status: "major-available",
              runningTag: "7.2",
              latestMajor: "7.4",
              candidates: [{
                tag: "7.4",
                kind: "major"
              }],
              policySource: "default"
            }
          }, {
            ref: "postgres:16.2",
            registry: "docker.io",
            running: "sha256:5f0d7c93b…aa10",
            remote: "sha256:5f0d7c93b…aa10",
            lastChecked: "4m ago",
            checkedAgo: 4,
            size: "438 MB",
            platform: "linux/amd64",
            update: "current",
            policy: "Auto-refresh",
            policySource: "default",
            release: {
              status: "major-available",
              runningTag: "16.2",
              latestMajor: "17.0",
              candidates: [{
                tag: "17.0",
                kind: "major"
              }],
              policySource: "default"
            }
          }, {
            ref: "qbittorrent:5.1.4",
            registry: "docker.io",
            running: "sha256:9f2a1c7b4…e4a0",
            remote: "—",
            lastChecked: "not checked",
            checkedAgo: null,
            checkNote: "Pinned tag — policy skips the registry check. Re-check anyway to see what the tag resolves to.",
            size: "122 MB",
            platform: "linux/amd64",
            update: "pinned",
            policy: "Pinned",
            policySource: "default",
            release: {
              status: "minor-available",
              runningTag: "5.1.4",
              latestPatch: "5.1.5",
              latestMinor: "5.2.0",
              candidates: [{
                tag: "5.2.0",
                kind: "minor"
              }, {
                tag: "5.1.5",
                kind: "patch"
              }],
              policySource: "default"
            }
          },
            /* Digests here MUST match the workload that declares the reference — the
       Images row and the workload forensics panel are the same fact. */
            {
              ref: "ghcr.io/acme/internal-api:2.4",
              registry: "ghcr.io/acme",
              running: "sha256:6612da09f…0c5e",
              remote: "—",
              lastChecked: "failed 6m ago",
              checkedAgo: 6,
              checkError: "401 — token expired for ghcr.io/acme",
              size: "96 MB",
              platform: "linux/arm64",
              update: "registry-auth",
              policy: "Auto-refresh",
              policySource: "default",
              failureClass: "auth",
              release: {
                status: "check-failed",
                runningTag: "2.4",
                candidates: [],
                policySource: "default",
                failureClass: "auth",
                failureDetail: "registry rejected the credential before the tag list could be read"
              }
            }]
        };

        /* Event timeline — merges Docker events, task state changes, Runhold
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
          }],
          "api-gateway": [{
            t: "14:00:33",
            kind: "info",
            src: "task",
            text: "Task api-gateway.2 starting on pollux"
          }, {
            t: "14:00:31",
            kind: "info",
            src: "event",
            text: "Service update started · order stop-first · parallelism 1"
          }, {
            t: "14:00:30",
            kind: "warn",
            src: "task",
            text: "Task api-gateway.3 rejected · no suitable node"
          }, {
            t: "14:00:29",
            kind: "info",
            src: "audit",
            text: "image_digest_refresh recorded · actor scheduler"
          }],
          payments: [{
            t: "13:56:02",
            kind: "warn",
            src: "event",
            text: "Rollback paused · max failure ratio exceeded"
          }, {
            t: "13:55:48",
            kind: "danger",
            src: "task",
            text: "Task payments.2 failed on pollux · exit 1 · migrations error"
          }, {
            t: "13:55:10",
            kind: "info",
            src: "event",
            text: "Service update started"
          }],
          "internal-api": [{
            t: "08:00:12",
            kind: "warn",
            src: "op",
            text: "Image check failed · 401 Unauthorized (ghcr.io/acme)"
          }, {
            t: "08:00:04",
            kind: "info",
            src: "task",
            text: "Task internal-api.1 running on castor"
          }],
          "backup-runner": [{
            t: "13:04:41",
            kind: "ok",
            src: "task",
            text: "Job task completed · exit 0 · 1.2 GB written"
          }, {
            t: "13:00:05",
            kind: "info",
            src: "event",
            text: "Job started · run-to-completion mode"
          }]
        };

        /* Maintenance jobs — runtime-only scheduled actions, grouped per maintenance.md
     (digest-refresh / scan / prune).
       source   : "ui" — created and managed in Runhold (schedule editable, deletable)
                  "file" — declared in a config file; the file is the source of truth
                  and UI editing is disabled with a reason (maintenance.md § Schedule).
       history  : newest first; history[0] is the last run. Per-target results are
                  machine-truthful → monospace. Fixture coverage: a FAILED run
                  (registry auth), a PARTIALLY-SKIPPED run (pinned / monitor-only),
                  and an OFFLINE-AGENT target (helios).
       dryRun   : the precomputed preflight — names the blast radius before anything
                  runs and never implies IaC will change.
       runToast : what a manual "Run now" reports on completion in this kit. */
        const maintenance = [{
          id: "image-check",
          category: "digest-refresh",
          name: "Nightly image digest refresh",
          schedule: "Daily · 02:00 UTC",
          cron: "0 2 * * *",
          scope: "All workloads",
          nodes: ["castor", "pollux", "rhea", "helios"],
          enabled: true,
          next: "in 12h",
          nextAt: "2026-06-04 02:00 UTC",
          source: "ui",
          createdBy: "roberto",
          created: "2026-03-02",
          registryAuth: {
            target: "internal-api",
            registry: "ghcr.io/acme",
            error: "401 Unauthorized · registry token expired"
          },
          history: [{
            at: "2026-06-03 02:00",
            trigger: "scheduled",
            outcome: "fail",
            duration: "0:47",
            summary: "42 checked · 2 refreshed · 2 skipped · 1 failed · 1 unreachable",
            detail: "registry auth failed for internal-api",
            targets: [{
              target: "traefik",
              node: "castor",
              result: "ok",
              detail: "refreshed sha256:8be4471aa…d9c2 → sha256:e21097bb4…44a8"
            }, {
              target: "payments",
              node: "pollux",
              result: "ok",
              detail: "refreshed sha256:b7790aa12…3f4d → sha256:c2218bd55…8a01"
            }, {
              target: "qbittorrent",
              node: "castor",
              result: "skip",
              detail: "skipped: pinned tag (5.1.4)"
            }, {
              target: "speedtest",
              node: "castor",
              result: "skip",
              detail: "skipped: monitor-only"
            }, {
              target: "internal-api",
              node: "castor",
              result: "fail",
              detail: "401 Unauthorized · registry token expired"
            }, {
              target: "redis-cache",
              node: "helios",
              result: "warn",
              detail: "skipped: agent offline at run time"
            }],
            more: "36 more targets · digest current · no change"
          }, {
            at: "2026-06-02 02:00",
            trigger: "scheduled",
            outcome: "ok",
            duration: "0:42",
            summary: "42 checked · 1 refreshed · 2 skipped · 39 current",
            detail: "partially skipped — pinned and monitor-only policies",
            targets: [{
              target: "traefik",
              node: "castor",
              result: "ok",
              detail: "refreshed sha256:31f09ca12…77b0 → sha256:8be4471aa…d9c2"
            }, {
              target: "qbittorrent",
              node: "castor",
              result: "skip",
              detail: "skipped: pinned tag (5.1.4)"
            }, {
              target: "speedtest",
              node: "castor",
              result: "skip",
              detail: "skipped: monitor-only"
            }],
            more: "39 more targets · digest current · no change"
          }, {
            at: "2026-06-01 02:00",
            trigger: "scheduled",
            outcome: "ok",
            duration: "0:40",
            summary: "42 checked · 0 refreshed · 2 skipped · 40 current",
            detail: "no change",
            targets: [{
              target: "qbittorrent",
              node: "castor",
              result: "skip",
              detail: "skipped: pinned tag (5.1.4)"
            }, {
              target: "speedtest",
              node: "castor",
              result: "skip",
              detail: "skipped: monitor-only"
            }],
            more: "40 more targets · digest current · no change"
          }, {
            at: "2026-05-31 14:05",
            trigger: "manual · roberto",
            outcome: "ok",
            duration: "0:09",
            summary: "1 checked · 1 refreshed",
            detail: "scoped to traefik",
            targets: [{
              target: "traefik",
              node: "castor",
              result: "ok",
              detail: "refreshed sha256:8be4471aa…d9c2 → sha256:e21097bb4…44a8"
            }]
          }],
          dryRun: {
            summary: "Would refresh 2 workloads on castor and pollux · 2 skipped: pinned tag, monitor-only · 1 check failed: registry auth · 1 unreachable: helios.",
            wouldLabel: "Would refresh",
            rows: [{
              target: "traefik",
              node: "castor",
              result: "would",
              detail: "sha256:e21097bb4…44a8 → sha256:7af3320dd…11ac"
            }, {
              target: "payments",
              node: "pollux",
              result: "would",
              detail: "sha256:c2218bd55…8a01 → sha256:e90fa1c77…22bd"
            }, {
              target: "qbittorrent",
              node: "castor",
              result: "skip",
              detail: "skipped: pinned tag (5.1.4) — policy"
            }, {
              target: "speedtest",
              node: "castor",
              result: "skip",
              detail: "skipped: monitor-only — policy"
            }, {
              target: "internal-api",
              node: "castor",
              result: "fail",
              detail: "can’t check: 401 Unauthorized · registry token expired"
            }, {
              target: "redis-cache",
              node: "helios",
              result: "warn",
              detail: "unreachable: agent offline · would be skipped"
            }],
            more: "36 more targets · digest current · no change",
            notes: ["Same-reference digest refresh only — a refresh is never a version upgrade.", "Pinned and monitor-only workloads are skipped by policy.", "IaC will not be affected."]
          },
          runToast: {
            kind: "warn",
            icon: "triangle-alert",
            sticky: true,
            title: "Digest refresh finished with problems",
            msg: "2 refreshed · <span class=\"mono\">internal-api</span> still fails registry auth · <span class=\"mono\">helios</span> skipped (agent offline)."
          }
        }, {
          id: "image-scan",
          category: "scan",
          name: "Scan images (monitor-only)",
          schedule: "Daily · 08:30 UTC",
          cron: "30 8 * * *",
          scope: "All workloads",
          nodes: ["castor", "pollux", "rhea", "helios"],
          enabled: true,
          next: "in 18h",
          nextAt: "2026-06-04 08:30 UTC",
          source: "file",
          configSource: "/config/runhold.yaml",
          history: [{
            at: "2026-06-03 08:31",
            trigger: "scheduled",
            outcome: "warn",
            duration: "0:12",
            summary: "37 of 42 checked · 1 newer digest seen · 2 newer releases seen · 5 unreachable",
            detail: "partial — helios unreachable; its workloads were skipped",
            targets: [{
              target: "traefik",
              node: "castor",
              result: "ok",
              detail: "newer digest published · reported only — a scan never acts"
            }, {
              target: "qbittorrent",
              node: "castor",
              result: "ok",
              detail: "5.1.5 and 5.2.0 published · informational — adopt via IaC"
            }, {
              target: "redis-cache",
              node: "helios",
              result: "warn",
              detail: "unreachable: agent offline"
            }, {
              target: "rabbitmq",
              node: "helios",
              result: "warn",
              detail: "unreachable: agent offline"
            }],
            more: "33 more targets · no change"
          }, {
            at: "2026-06-02 08:30",
            trigger: "scheduled",
            outcome: "ok",
            duration: "0:11",
            summary: "42 checked · 0 changes",
            detail: "no change (monitor-only)",
            targets: [],
            more: "42 targets · no change"
          }],
          runToast: {
            kind: "ok",
            icon: "circle-check",
            title: "Scan complete",
            msg: "37 of 42 checked · nothing new since 08:31 · <span class=\"mono\">helios</span> still unreachable."
          }
        }, {
          id: "prune",
          category: "prune",
          name: "Weekly prune",
          schedule: "Weekly · Sun 04:30 UTC",
          cron: "30 4 * * 0",
          scope: "All nodes",
          nodes: ["castor", "pollux", "rhea", "helios"],
          enabled: true,
          next: "in 4d",
          nextAt: "2026-06-07 04:30 UTC",
          source: "ui",
          createdBy: "ada",
          created: "2026-01-12",
          policy: {
            until: "168h",
            volumes: false,
            allImages: false
          },
          history: [{
            at: "2026-06-03 04:30",
            age: "10h ago",
            trigger: "scheduled",
            outcome: "fail",
            duration: "0:18",
            summary: "Prune failed on pollux",
            detail: "Docker daemon returned an I/O error",
            targets: [{
              target: "pollux",
              node: "pollux",
              result: "fail",
              detail: "prune failed: input/output error"
            }]
          }, {
            at: "2026-05-31 04:30",
            trigger: "scheduled",
            outcome: "ok",
            duration: "1:07",
            summary: "Reclaimed 1.84 GB · 12 containers · 31 images · helios skipped",
            detail: "helios skipped: agent offline",
            targets: [{
              target: "castor",
              node: "castor",
              result: "ok",
              detail: "reclaimed 1.12 GB · 7 stopped containers · 19 dangling images · 0.3 GB build cache"
            }, {
              target: "pollux",
              node: "pollux",
              result: "ok",
              detail: "reclaimed 0.51 GB · 3 stopped containers · 8 dangling images"
            }, {
              target: "rhea",
              node: "rhea",
              result: "ok",
              detail: "reclaimed 0.21 GB · 2 stopped containers · 4 dangling images"
            }, {
              target: "helios",
              node: "helios",
              result: "warn",
              detail: "skipped: agent offline · last contact 2026-05-31 04:12"
            }]
          }, {
            at: "2026-05-24 04:30",
            trigger: "scheduled",
            outcome: "ok",
            duration: "0:58",
            summary: "Reclaimed 0.92 GB · 9 containers · 17 images",
            detail: "all nodes pruned",
            targets: [{
              target: "castor",
              node: "castor",
              result: "ok",
              detail: "reclaimed 0.46 GB · 4 stopped containers · 9 dangling images"
            }, {
              target: "pollux",
              node: "pollux",
              result: "ok",
              detail: "reclaimed 0.31 GB · 3 stopped containers · 5 dangling images"
            }, {
              target: "rhea",
              node: "rhea",
              result: "ok",
              detail: "reclaimed 0.15 GB · 2 stopped containers · 3 dangling images"
            }, {
              target: "helios",
              node: "helios",
              result: "ok",
              detail: "reclaimed 0.0 GB · nothing to prune"
            }]
          }],
          dryRun: {
            summary: "Would delete 11 stopped containers, 34 dangling images, and 1.8 GB of build cache across castor, pollux, and rhea · ~11.1 GB reclaimable · helios skipped: agent offline.",
            wouldLabel: "Would delete",
            rows: [{
              target: "castor",
              node: "castor",
              result: "would",
              detail: "6 stopped containers (0.4 GB) · 21 dangling images (6.1 GB) · build cache 1.4 GB"
            }, {
              target: "pollux",
              node: "pollux",
              result: "would",
              detail: "3 stopped containers (0.2 GB) · 8 dangling images (1.5 GB) · build cache 0.3 GB"
            }, {
              target: "rhea",
              node: "rhea",
              result: "would",
              detail: "2 stopped containers (0.2 GB) · 5 dangling images (0.9 GB) · build cache 0.1 GB"
            }, {
              target: "helios",
              node: "helios",
              result: "warn",
              detail: "unreachable: agent offline · would be skipped"
            }],
            notes: ["Named volumes are excluded (volumes=false) and tagged images are kept (all_images=false).", "Running resources are never touched.", "Deletion is permanent for the runtime objects listed. IaC will not be affected."]
          },
          runToast: {
            kind: "ok",
            icon: "circle-check",
            title: "Prune complete",
            msg: "Reclaimed <span class=\"mono\">9.3 GB</span> across 3 nodes · <span class=\"mono\">helios</span> skipped (agent offline)."
          }
        }];

        /* Recent runs — cross-job execution history (maintenance.md § Recent runs).
     jobId links each row to its job detail; every run also has audit entries. */
        const maintenanceRuns = [{
          t: "2026-06-03 08:31",
          jobId: "image-scan",
          job: "Scan images (monitor-only)",
          outcome: "warn",
          detail: "Partial — helios unreachable; 5 workloads skipped",
          duration: "0:12"
        }, {
          t: "2026-06-03 02:00",
          jobId: "image-check",
          job: "Nightly image digest refresh",
          outcome: "fail",
          detail: "2 refreshed · 1 failed: registry auth (internal-api)",
          duration: "0:47"
        }, {
          t: "2026-06-02 08:30",
          jobId: "image-scan",
          job: "Scan images (monitor-only)",
          outcome: "ok",
          detail: "42 checked · 0 changes (monitor-only)",
          duration: "0:11"
        }, {
          t: "2026-06-02 02:00",
          jobId: "image-check",
          job: "Nightly image digest refresh",
          outcome: "ok",
          detail: "1 refreshed · 2 skipped: pinned tag, monitor-only",
          duration: "0:42"
        }, {
          t: "2026-05-31 04:30",
          jobId: "prune",
          job: "Weekly prune",
          outcome: "ok",
          detail: "Reclaimed 1.84 GB · helios skipped: agent offline",
          duration: "1:07"
        }];

        /* Activity (audit/event log). Canonical format: YYYY-MM-DD HH:MM · actor ·
     action_type (snake_case) · target · result detail — the timestamp matches
     the Recent-runs table so the two surfaces read identically. Each row links
     to its entry. */
        const activity = [{
          t: "2026-06-03 14:01",
          rel: "4m ago",
          actor: "roberto",
          action: "image_digest_refresh",
          target: "traefik",
          node: "castor",
          trigger: "manual",
          result: "ok",
          detail: "updated sha256:8be4… → sha256:e210…"
        }, {
          t: "2026-06-03 14:00",
          rel: "5m ago",
          actor: "scheduler",
          action: "service_update",
          target: "api-gateway",
          node: "castor",
          trigger: "scheduled",
          result: "ok",
          detail: "rolling update started · 3 tasks"
        }, {
          t: "2026-06-03 13:56",
          rel: "9m ago",
          actor: "scheduler",
          action: "service_rollback",
          target: "payments",
          node: "pollux",
          trigger: "auto",
          result: "warn",
          detail: "rollback paused · failure ratio exceeded"
        }, {
          t: "2026-06-03 13:46",
          rel: "19m ago",
          actor: "roberto",
          action: "service_restart",
          target: "traefik",
          node: "castor",
          trigger: "manual",
          result: "ok",
          detail: "rolling · 2 tasks"
        }, {
          t: "2026-06-03 13:04",
          rel: "1h ago",
          actor: "scheduler",
          action: "job_run",
          target: "backup-runner",
          node: "castor",
          trigger: "scheduled",
          result: "ok",
          detail: "completed · exit 0 · 1.2 GB"
        }, {
          t: "2026-06-03 11:20",
          rel: "3h ago",
          actor: "scheduler",
          action: "node_prune",
          target: "pollux",
          node: "pollux",
          trigger: "scheduled",
          result: "ok",
          detail: "reclaimed 1.84 GB"
        }, {
          t: "2026-06-03 10:58",
          rel: "3h ago",
          actor: "ada",
          action: "container_remove",
          target: "redis-cache.1",
          node: "helios",
          trigger: "manual",
          result: "ok",
          detail: "removed stopped container"
        }, {
          t: "2026-06-03 08:31",
          rel: "6h ago",
          actor: "scheduler",
          action: "image_scan",
          target: "helios",
          node: "helios",
          trigger: "scheduled",
          result: "warn",
          detail: "partial · agent offline · 1 skipped"
        }, {
          t: "2026-06-03 08:00",
          rel: "6h ago",
          actor: "scheduler",
          action: "image_digest_refresh",
          target: "internal-api",
          node: "castor",
          trigger: "scheduled",
          result: "fail",
          detail: "401 Unauthorized · token expired"
        }, {
          t: "2026-06-03 03:30",
          rel: "11h ago",
          actor: "roberto",
          action: "terminal_session",
          target: "jellyfin",
          node: "pollux",
          trigger: "manual",
          result: "ok",
          detail: "opened shell on pollux"
        }, {
          t: "2026-06-03 03:01",
          rel: "11h ago",
          actor: "scheduler",
          action: "image_digest_refresh",
          target: "qbittorrent",
          node: "castor",
          trigger: "scheduled",
          result: "skip",
          detail: "skipped: pinned tag"
        }, {
          t: "2026-06-03 03:00",
          rel: "11h ago",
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

        /* Shell candidates in PROBE ORDER — Terminal policy (file-defined, read at
     startup). The agent attaches the first one that exists; operators never
     pick from this list, they see what was found. */
        const shells = ["/bin/bash", "/bin/sh", "/busybox/sh"];

        /* ---- Consumers — ONE derivation, used by both the Resources tables and the
     resource panel. A resource's “used by” count and its consumers list can no
     longer disagree, because they are the same function. Consumers are read out
     of the declared workload specs (networks / volume mounts / configs /
     secrets / image reference), never authored a second time. */
        function consumersOf(kind, name) {
          const out = [];
          workloads.forEach(w => {
            let how = null;
            if (kind === "network" && (w.networks || []).indexOf(name) >= 0) how = "attached"; else if (kind === "volume") {
              const m = (w.mounts || []).find(x => x.type === "volume" && x.src === name);
              if (m) how = "mounted at " + m.dest + (m.ro ? " · read-only" : " · read-write");
            } else if (kind === "config" && (w.configs || []).indexOf(name) >= 0) how = "config source"; else if (kind === "secret" && (w.secrets || []).indexOf(name) >= 0) how = "secret source"; else if (kind === "image" && w.image === name) how = "declared reference";
            if (how) out.push({
              w: w,
              how: how
            });
          });
          return out;
        }

        /* Counts and removability are DERIVED from consumersOf, so “Used by”, “Safe to
     remove?”, the blocked Remove tooltip, and the panel always agree. Authored
     flags survive only where they encode something consumers can't express:
     `system` (predefined Docker networks are never removable) and `protected`
     (operator-marked, keeps data even at zero consumers). */
        [["network", resources.networks], ["volume", resources.volumes], ["config", resources.configs], ["secret", resources.secrets], ["image", resources.images]].forEach(([kind, arr]) => arr.forEach(x => {
          const n = consumersOf(kind, x.name || x.ref).length;
          /* Incomplete evidence answers "unknown" for BOTH the count and the verdict: a zero
       consumer count read off inventory that never arrived is not an observation of zero. */
          const decided = !x.evidence;
          x.usedBy = decided ? n : null;
          x.safety = decided ? n === 0 && !x.system && !x.protected ? "safe" : "in-use" : "unknown";
          if (kind === "volume") {
            x.reclaim = decided && n === 0 && !x.protected;
            /* Unused but protect-labelled: removable only through the blocked preflight + admin override. */
            x.protectedRemovable = decided && n === 0 && !!x.protected;
          } else if (kind !== "image") {
            x.removable = decided && n === 0 && !x.system && !x.protected;
          }
        }));
        return {
          nodes,
          agents,
          workloads,
          tasks,
          containers,
          resources,
          consumersOf,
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
   Runhold pickers — shared date/time utilities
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
      /* Runhold open-source site — single-file React landing */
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
        }, "Run", /*#__PURE__*/React.createElement("b", null, "hold"))), /*#__PURE__*/React.createElement("div", {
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
        const cmd = "docker run -d ghcr.io/runhold/console";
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
        }, "Runhold is an IaC-safe runtime console. See what's actually running across your swarm, then inspect, maintain, and recover it with safe, auditable actions \u2014 without ever touching your declared state."), /*#__PURE__*/React.createElement("div", {
          className: "cta"
        }, /*#__PURE__*/React.createElement("a", {
          className: "btn primary lg",
          href: "#"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "book-open",
          size: 16
        }), " Get started"), /*#__PURE__*/React.createElement("a", {
          className: "btn secondary lg",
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
        }, "console.runhold.local / workloads")), /*#__PURE__*/React.createElement("div", {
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
        }), "Run", /*#__PURE__*/React.createElement("b", null, "hold")), /*#__PURE__*/React.createElement("div", {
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
          className: "sbadge ok"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: "circle-check",
          size: 12
        }), "Running"), r.drift && /*#__PURE__*/React.createElement("span", {
          className: "badge drift"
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
        t: "Logs & terminals in context",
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
        }, "Built for operators"), /*#__PURE__*/React.createElement("h2", null, "Observability and safe actions, together"), /*#__PURE__*/React.createElement("p", null, "Most tools split \"look at it\" from \"do something about it.\" Runhold blends them \u2014 so you understand runtime state and act on it from the same place.")), /*#__PURE__*/React.createElement("div", {
          className: "feat-grid"
        }, FEATURES.map(f => /*#__PURE__*/React.createElement("div", {
          className: "feat",
          key: f.t
        }, /*#__PURE__*/React.createElement("div", {
          className: "ic"
        }, /*#__PURE__*/React.createElement(Icon, {
          name: f.icon,
          size: 19
        })), /*#__PURE__*/React.createElement("h3", null, f.t), /*#__PURE__*/React.createElement("p", null, f.d))))));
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
        }, "Honest by design"), /*#__PURE__*/React.createElement("h2", null, "What Runhold is \u2014 and isn't"), /*#__PURE__*/React.createElement("p", null, "Infrastructure as Code stays the source of truth. Runhold manages runtime state; it never authors deployments.")), /*#__PURE__*/React.createElement("div", {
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
        }, "Run", /*#__PURE__*/React.createElement("b", null, "hold"))), /*#__PURE__*/React.createElement("div", {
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

  __ds_ns.ConditionBadge = __ds_scope.ConditionBadge;

  __ds_ns.Icon = __ds_scope.Icon;

  __ds_ns.StatusBadge = __ds_scope.StatusBadge;

  __ds_ns.StatusPill = __ds_scope.StatusPill;

  __ds_ns.TypeChip = __ds_scope.TypeChip;

  __ds_ns.UpdateBadge = __ds_scope.UpdateBadge;

  __ds_ns.WorkloadCard = __ds_scope.WorkloadCard;

})();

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

package services

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/redact"
)

// Timeline lanes (observability/services.md §7.3.2). The lane tells the operator where a fact
// came from, which is what makes a merged feed trustworthy: a Runhold audit entry is our own
// record, a Docker event is the daemon's.
const (
	sourceAudit  = "audit"
	sourceTask   = "task"
	sourceDocker = "docker"
	sourceSwarm  = "swarm"
	sourceNotify = "notify"
)

// Severity of a timeline dot.
const (
	kindOK     = "ok"
	kindInfo   = "info"
	kindWarn   = "warn"
	kindDanger = "danger"
)

// outcomeSuccess is the shared "success" outcome literal for audit results and notification
// dispatch outcomes.
const outcomeSuccess = "success"

// notifyTargetTypeService is the notification_dispatches.target_type value the notifier records
// for service-scoped notifications (internal/notify's resourceTypeService). target_id alone is
// not unique across resource types, so every lookup must also scope by target_type.
const notifyTargetTypeService = "service"

// auditTargetTypeService mirrors audit.TargetService. target_id alone is not unique across
// resource types (a node ID or agent ID can collide with a service ID), so the audit lane must
// scope by target_type too or a same-ID event for a different resource can leak into this
// service's timeline.
const auditTargetTypeService = "service"

const (
	// defaultTimelineLimit is the number of merged entries returned when ?limit is absent.
	defaultTimelineLimit = 50
	// maxTimelineLimit caps ?limit: the merge loads each lane fully before sorting, so an
	// unbounded limit would pull the whole retained Docker event history into memory.
	maxTimelineLimit = 200
	// maxTimelineSummary truncates free-form detail (task errors, Swarm update messages),
	// which Docker can report as multi-line text.
	maxTimelineSummary = 200
)

// timelineEntryJSON is one row of the combined service event timeline.
type timelineEntryJSON struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Source  string `json:"source"`
	Kind    string `json:"kind"`
	Action  string `json:"action"`
	Summary string `json:"summary,omitempty"`
	Node    string `json:"node,omitempty"`
	// Result is the audit result this entry settled with, and is empty on every other lane. It
	// travels with the outcome because the phrase depends on it: the codes timeout and canceled
	// mean "nobody knows whether the mutation took effect" on an indeterminate row and "the agent
	// reported one" on a failed one, and the console renders those differently.
	Result string `json:"result,omitempty"`
	// Outcome is the structured phrase the console renders for an audit row, read back through
	// audit.ParseOutcome like every other reader: one it cannot name is omitted, never returned
	// and never allowed to fail the response.
	Outcome *audit.Outcome `json:"outcome,omitempty"`
}

// timelineEntry is the internal form carrying a parsed timestamp so the lanes can be merged
// into one time-ordered feed before being serialized.
type timelineEntry struct {
	at      time.Time
	id      string
	source  string
	kind    string
	action  string
	summary string
	node    string
	result  string
	outcome *audit.Outcome
}

// Timeline handles GET /api/services/{id}/timeline: the combined event feed described in
// observability/services.md §7.3.2. It merges five lanes — Runhold audit entries, task state
// transitions, persisted raw Docker daemon events, Swarm rollout milestones and dispatched
// notifications — newest first.
func (hdl *Handler) Timeline(resp http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	serviceID := chi.URLParam(req, "id")
	limit := parseTimelineLimit(req)

	svc, err := hdl.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	entries, err := hdl.collectTimeline(ctx, svc, limit)
	if err != nil {
		apierr.WriteInternal(resp, "build service timeline", err)

		return
	}

	// Newest first; ties broken on the entry ID so the order is stable across requests.
	slices.SortFunc(entries, func(lhs, rhs timelineEntry) int {
		if !lhs.at.Equal(rhs.at) {
			return rhs.at.Compare(lhs.at)
		}

		return strings.Compare(rhs.id, lhs.id)
	})

	if len(entries) > limit {
		entries = entries[:limit]
	}

	items := make([]timelineEntryJSON, 0, len(entries))
	for idx := range entries {
		items = append(items, timelineEntryToJSON(&entries[idx]))
	}

	apierr.WriteList(resp, "encode service timeline", items, len(items))
}

// collectTimeline gathers every lane for one service. Each lane is capped at limit in the
// query, so a chatty lane (Docker events, a service with a long task history) neither starves a
// quiet one out of the merged head nor makes a small request read a whole retention window.
//

func (hdl *Handler) collectTimeline(
	ctx context.Context,
	svc *db.Service,
	limit int,
) ([]timelineEntry, error) {
	hostnames, err := hdl.timelineHostnames(ctx)
	if err != nil {
		return nil, err
	}

	auditRows, err := hdl.queries.ListAuditEventsFiltered(ctx, &db.AuditFilterParams{
		TargetType: auditTargetTypeService,
		TargetID:   svc.ServiceID,
		Limit:      int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}

	tasks, err := hdl.queries.ListRecentTasksByService(ctx, svc.ServiceID, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	dockerEvents, err := hdl.queries.ListDockerEventsByService(ctx, svc.ServiceID, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list docker events: %w", err)
	}

	dispatches, err := hdl.queries.ListNotificationDispatchesByTarget(
		ctx,
		notifyTargetTypeService,
		svc.ServiceID,
		int64(limit),
	)
	if err != nil {
		return nil, fmt.Errorf("list notification dispatches: %w", err)
	}

	transitions, err := hdl.queries.ListServiceUpdateTransitionsByService(
		ctx,
		svc.ServiceID,
		int64(limit),
	)
	if err != nil {
		return nil, fmt.Errorf("list service update transitions: %w", err)
	}

	entries := auditTimelineEntries(auditRows, hostnames.nodes)
	entries = append(entries, taskTimelineEntries(svc, tasks, hostnames.nodes)...)
	entries = append(entries, dockerTimelineEntries(dockerEvents, hostnames.agents)...)
	entries = append(entries, swarmTimelineEntries(svc, transitions)...)
	entries = append(entries, notifyTimelineEntries(dispatches)...)

	return entries, nil
}

// timelineHostnames holds the ID → hostname lookups used to answer the "where" question:
// audit entries and tasks carry a Swarm node ID, Docker events carry the forwarding agent ID.
type timelineHostnames struct {
	nodes  map[string]string
	agents map[string]string
}

func (hdl *Handler) timelineHostnames(ctx context.Context) (timelineHostnames, error) {
	nodes, err := hdl.queries.ListNodes(ctx)
	if err != nil {
		return timelineHostnames{}, fmt.Errorf("list nodes: %w", err)
	}

	agents, err := hdl.queries.ListAgents(ctx)
	if err != nil {
		return timelineHostnames{}, fmt.Errorf("list agents: %w", err)
	}

	lookups := timelineHostnames{
		nodes:  make(map[string]string, len(nodes)),
		agents: make(map[string]string, len(agents)),
	}

	for idx := range nodes {
		lookups.nodes[nodes[idx].NodeID] = nodes[idx].Hostname
	}

	for idx := range agents {
		lookups.agents[agents[idx].AgentID] = agents[idx].Hostname
	}

	return lookups, nil
}

// auditTimelineEntries turns Runhold's own operation records into timeline rows. The summary
// is the actor, so the feed reads "service_restart · roberto".
func auditTimelineEntries(rows []db.AuditEvent, nodeHostnames map[string]string) []timelineEntry {
	entries := make([]timelineEntry, 0, len(rows))

	for idx := range rows {
		row := &rows[idx]

		node := ""
		if row.NodeID.Valid {
			node = hostnameOr(nodeHostnames, row.NodeID.String)
		}

		outcome := timelineOutcome(row)

		// Rows written before the insert site redacted still hold raw text, so the lane redacts
		// again on the way out (security.md §5.7).
		//
		// The error is appended only when there is no outcome to render. With one, the client shows
		// the phrase, and appending the raw error beside it would say the same thing twice — the
		// second time in the agent's own words.
		summary := row.Actor
		if outcome == nil && row.ErrorDetails.Valid && row.ErrorDetails.String != "" {
			summary = joinSummary(summary, redact.Credentials(row.ErrorDetails.String))
		}

		entries = append(entries, timelineEntry{
			at:      row.StartedAt,
			id:      sourceAudit + ":" + row.OperationID,
			source:  sourceAudit,
			kind:    auditKind(row.Result),
			action:  row.Action,
			summary: summary,
			node:    node,
			result:  row.Result,
			outcome: outcome,
		})
	}

	return entries
}

// timelineOutcome reads a stored outcome back, or nil when there is none this build can name.
//
// Part of an outcome originates in an agent's answer, so the same total validator every other
// reader uses runs here too: an outcome that does not validate is omitted rather than returned,
// and never fails the response.
func timelineOutcome(row *db.AuditEvent) *audit.Outcome {
	if !row.Outcome.Valid || row.Outcome.String == "" {
		return nil
	}

	outcome, ok := audit.ParseOutcome([]byte(row.Outcome.String))
	if !ok {
		return nil
	}

	return outcome
}

// taskTimelineEntries emits up to two rows per task: when it started running, and when it
// reached a terminal state. Together those answer "which task failed, on which node, when".
func taskTimelineEntries(
	svc *db.Service,
	tasks []db.Task,
	nodeHostnames map[string]string,
) []timelineEntry {
	var entries []timelineEntry

	for idx := range tasks {
		task := &tasks[idx]

		node := ""
		if task.NodeID.Valid {
			node = hostnameOr(nodeHostnames, task.NodeID.String)
		}

		name := taskDisplayName(svc, task)

		startedAt, hasStart := parseTimelineTime(task.StartedAt.String, task.StartedAt.Valid)
		if hasStart {
			entries = append(entries, timelineEntry{
				at:      startedAt,
				id:      sourceTask + ":" + task.TaskID + ":started",
				source:  sourceTask,
				kind:    kindOK,
				action:  "started",
				summary: name,
				node:    node,
			})
		}

		finishedAt, hasFinish := parseTimelineTime(task.FinishedAt.String, task.FinishedAt.Valid)
		if !hasFinish {
			continue
		}

		summary := name
		if task.Error.Valid && task.Error.String != "" {
			summary = joinSummary(summary, task.Error.String)
		}

		entries = append(entries, timelineEntry{
			at:      finishedAt,
			id:      sourceTask + ":" + task.TaskID + ":" + task.CurrentState,
			source:  sourceTask,
			kind:    taskStateKind(task.CurrentState),
			action:  task.CurrentState,
			summary: summary,
			node:    node,
		})
	}

	return entries
}

// dockerTimelineEntries turns persisted raw daemon events into timeline rows. Only the
// allow-listed attributes the agent forwarded are available here, so the summary is limited to
// the actor name plus an exit code when the daemon reported one.
func dockerTimelineEntries(
	events []db.DockerEvent,
	agentHostnames map[string]string,
) []timelineEntry {
	entries := make([]timelineEntry, 0, len(events))

	for idx := range events {
		evt := &events[idx]

		summary := evt.ActorName
		if code, ok := evt.Attributes["exitCode"]; ok && code != "" {
			summary = joinSummary(summary, "exit "+code)
		}

		entries = append(entries, timelineEntry{
			at:      evt.OccurredAt,
			id:      sourceDocker + ":" + strconv.FormatInt(evt.ID, 10),
			source:  sourceDocker,
			kind:    dockerActionKind(evt.Action),
			action:  evt.Type + " " + evt.Action,
			summary: summary,
			node:    hostnameOr(agentHostnames, evt.AgentID),
		})
	}

	return entries
}

// swarmTimelineEntries renders the full Swarm rollout history from service_update_transitions —
// every state the rollout actually passed through (updating -> paused -> rollback_started ->
// rollback_completed, etc), not just its start and current state. Services that transitioned
// before this table existed have no rows here yet; swarmTimelineEntriesFromCurrentState is the
// fallback for those so they still show something rather than nothing.
func swarmTimelineEntries(
	svc *db.Service,
	transitions []db.ServiceUpdateTransition,
) []timelineEntry {
	if len(transitions) == 0 {
		return swarmTimelineEntriesFromCurrentState(svc)
	}

	entries := make([]timelineEntry, 0, len(transitions))

	for idx := range transitions {
		transition := &transitions[idx]

		entries = append(entries, timelineEntry{
			at:      transition.OccurredAt,
			id:      sourceSwarm + ":" + strconv.FormatInt(transition.ID, 10),
			source:  sourceSwarm,
			kind:    updateStateKind(transition.State),
			action:  transition.State,
			summary: rolloutSummary(transition.State, transition.Message),
		})
	}

	return entries
}

// swarmTimelineEntriesFromCurrentState is the pre-history fallback: it derives at most two rows
// (update_started, current state) from the services row's single current-state columns. It
// cannot recover intermediate states a rollout already passed through before this service ever
// got a service_update_transitions row — only swarmTimelineEntries's primary path can.
func swarmTimelineEntriesFromCurrentState(svc *db.Service) []timelineEntry {
	startedAt, hasStart := parseTimelineTime(svc.UpdateStartedAt.String, svc.UpdateStartedAt.Valid)
	completedAt, hasEnd := parseTimelineTime(
		svc.UpdateCompletedAt.String,
		svc.UpdateCompletedAt.Valid,
	)

	var entries []timelineEntry

	// Only emit the "started" row when a distinct terminal row follows it; otherwise the
	// state row below already sits on the start timestamp and the two would collide.
	if hasStart && hasEnd {
		entries = append(entries, timelineEntry{
			at:     startedAt,
			id:     sourceSwarm + ":update_started",
			source: sourceSwarm,
			kind:   kindInfo,
			action: "update_started",
		})
	}

	state := ""
	if svc.UpdateState.Valid {
		state = svc.UpdateState.String
	}

	if state == "" || (!hasStart && !hasEnd) {
		return entries
	}

	stateAt := startedAt
	if hasEnd {
		stateAt = completedAt
	}

	summary := ""
	if svc.UpdateMsg.Valid {
		summary = svc.UpdateMsg.String
	}

	return append(entries, timelineEntry{
		at:      stateAt,
		id:      sourceSwarm + ":" + state,
		source:  sourceSwarm,
		kind:    updateStateKind(state),
		action:  state,
		summary: rolloutSummary(state, summary),
	})
}

// notifyTimelineEntries turns persisted notification-dispatch records into timeline rows. The
// action is the canonical event name (e.g. service.rolled_back); the summary describes the
// delivery itself — which channel, and whether it landed — since that is what this lane adds over
// the swarm/audit lanes that already carry the underlying event.
func notifyTimelineEntries(dispatches []db.NotificationDispatch) []timelineEntry {
	entries := make([]timelineEntry, 0, len(dispatches))

	for idx := range dispatches {
		dispatch := &dispatches[idx]

		summary := dispatch.Channel
		if dispatch.Outcome == outcomeSuccess {
			summary = joinSummary(summary, "sent")
		} else {
			detail := "failed"
			if dispatch.ErrorClass != "" {
				detail = "failed: " + dispatch.ErrorClass
			}

			summary = joinSummary(summary, detail)
		}

		entries = append(entries, timelineEntry{
			at:      dispatch.DispatchedAt,
			id:      sourceNotify + ":" + strconv.FormatInt(dispatch.ID, 10),
			source:  sourceNotify,
			kind:    notifyKind(dispatch.Outcome, dispatch.Severity),
			action:  dispatch.Event,
			summary: summary,
		})
	}

	return entries
}

// notifyKind maps a dispatch onto a dot severity. A failed delivery is a warning regardless of the
// underlying event; a successful one inherits the notification's own severity so a delivered
// critical notification stands out. The severity strings mirror notify.Severity's values.
func notifyKind(outcome, severity string) string {
	if outcome != outcomeSuccess {
		return kindWarn
	}

	switch severity {
	case "critical":
		return kindDanger
	case "warning":
		return kindWarn
	default:
		return kindInfo
	}
}

func timelineEntryToJSON(entry *timelineEntry) timelineEntryJSON {
	return timelineEntryJSON{
		ID:      entry.id,
		At:      entry.at.UTC().Format(time.RFC3339),
		Source:  entry.source,
		Kind:    entry.kind,
		Action:  entry.action,
		Summary: truncateSummary(entry.summary),
		Node:    entry.node,
		Result:  entry.result,
		Outcome: entry.outcome,
	}
}

// taskDisplayName renders a task as "service.slot" the way Swarm names it, falling back to the
// raw task ID for global-mode tasks, which carry no slot.
func taskDisplayName(svc *db.Service, task *db.Task) string {
	if task.Slot.Valid && task.Slot.Int64 > 0 {
		return fmt.Sprintf("%s.%d", svc.Name, task.Slot.Int64)
	}

	return task.TaskID
}

func auditKind(result string) string {
	switch result {
	case outcomeSuccess:
		return kindOK
	case "failure":
		return kindDanger
	case string(audit.ResultIndeterminate):
		// Neutral, not amber, matching ActivityRow: an unresolved outcome is an absence of
		// knowledge, and coloring it like a warning would suggest the action degraded rather than
		// that nobody knows what it did.
		return kindInfo
	default: // partial
		return kindWarn
	}
}

func taskStateKind(state string) string {
	switch state {
	case "failed", "rejected", "orphaned":
		return kindDanger
	case "running":
		return kindOK
	default:
		return kindInfo
	}
}

// dockerActionKind maps a daemon action to a dot severity. Health-status actions arrive as
// "health_status: unhealthy", so they are matched by prefix rather than by equality.
func dockerActionKind(action string) string {
	if strings.HasPrefix(action, "health_status") {
		if strings.HasSuffix(action, "unhealthy") {
			return kindDanger
		}

		return kindOK
	}

	switch action {
	case "die", "oom", "kill":
		return kindDanger
	case "start", "create", "restart":
		return kindOK
	default:
		return kindInfo
	}
}

// Swarm rollout states the timeline reads in more than one place.
const (
	rolloutPaused    = "paused"
	rolloutCompleted = "completed"
)

// rolloutRepeats are the messages Swarm writes beside each rollout state that only restate it. The
// row's label already names the state ("Update completed"), so the same words again after it say
// nothing; a message with more in it ("update paused due to failure of task …") is kept whole.
var rolloutRepeats = map[string][]string{
	"updating":           {"updating", "update started", "update in progress"},
	rolloutPaused:        {rolloutPaused, "update paused"},
	rolloutCompleted:     {rolloutCompleted, "update completed"},
	"rollback_started":   {"rollback started", "rollback in progress"},
	"rollback_paused":    {"rollback paused"},
	"rollback_completed": {"rollback completed", "update rolled back"},
}

// rolloutSummary is the message a rollout row shows after its label, or nothing when the message
// only repeats the state.
func rolloutSummary(state, message string) string {
	normalized := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(message)), ".")
	if slices.Contains(rolloutRepeats[state], normalized) {
		return ""
	}

	return message
}

func updateStateKind(state string) string {
	switch state {
	case rolloutCompleted, "rollback_completed":
		return kindOK
	case rolloutPaused, "rollback_paused":
		return kindWarn
	case "rollback_started":
		return kindDanger
	default: // updating
		return kindInfo
	}
}

func hostnameOr(hostnames map[string]string, id string) string {
	if hostname, known := hostnames[id]; known && hostname != "" {
		return hostname
	}

	return id
}

func joinSummary(head, tail string) string {
	if head == "" {
		return tail
	}

	return head + " · " + tail
}

func truncateSummary(summary string) string {
	runes := []rune(summary)
	if len(runes) <= maxTimelineSummary {
		return summary
	}

	return string(runes[:maxTimelineSummary]) + "…"
}

// parseTimelineTime parses one of the RFC 3339 timestamp columns. Invalid or absent values are
// reported as unusable rather than defaulting to the zero time, which would sort an entry to
// the bottom of the feed and claim it happened in year 1.
func parseTimelineTime(value string, valid bool) (time.Time, bool) {
	if !valid || value == "" {
		return time.Time{}, false
	}

	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, false
	}

	return parsed, true
}

func parseTimelineLimit(req *http.Request) int {
	raw := req.URL.Query().Get("limit")
	if raw == "" {
		return defaultTimelineLimit
	}

	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 {
		return defaultTimelineLimit
	}

	return min(limit, maxTimelineLimit)
}

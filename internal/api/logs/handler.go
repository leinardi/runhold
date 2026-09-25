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

// Package logs serves endpoints for starting and stopping container, service and agent log streams.
package logs

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/resourceremove"
	"github.com/leinardi/runhold/internal/api/stream"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	logParamStreamID   = "stream_id"
	logParamTail       = "tail"
	logParamFollow     = "follow"
	logParamTimestamps = "timestamps"
	logParamSince      = "since"
	logParamUntil      = "until"
	logDefaultTail     = "100"
	logDefaultFollow   = "true"
	logDefaultTS       = "true"
	logTailAll         = "all"

	logInvalidParamCode = "invalid_param"
	logInvalidBodyCode  = "invalid_body"
	logErrTail          = `tail must be "all" or a non-negative integer`
	logErrSince         = "since must be RFC3339 date-time"
	logErrUntil         = "until must be RFC3339 date-time"
	logErrRange         = "since must not be after until"

	// agentLogsDefaultTail is how many of the agent's retained lines a stream starts with when the
	// request does not say: a screenful of recent history, not the whole ring.
	agentLogsDefaultTail = 500
	logErrAgentTail      = "tail must be a non-negative integer"
)

// logsStartOptions is the optional JSON body accepted by the logs-start endpoints.
// Follow and Timestamps are pointers so an absent field falls back to the default
// rather than being interpreted as false.
type logsStartOptions struct {
	Tail       string `json:"tail,omitempty"`
	Since      string `json:"since,omitempty"`
	Until      string `json:"until,omitempty"`
	Follow     *bool  `json:"follow,omitempty"`
	Timestamps *bool  `json:"timestamps,omitempty"`
}

// agentLogsStartOptions is the optional JSON body of POST /api/agents/{agentId}/logs. The agent's
// logs are the lines it still holds in memory, so there is no since/until window and no timestamps
// switch: an unknown field is rejected rather than silently ignored.
type agentLogsStartOptions struct {
	Tail   *int  `json:"tail,omitempty"`
	Follow *bool `json:"follow,omitempty"`
}

// Handler serves log stream start/stop endpoints.
type Handler struct {
	queries  *db.Queries
	agentHub *hub.Hub
	// router picks the confirmed manager a service's logs are read from: only a manager's engine
	// serves them.
	router *dispatcher.Router
}

// New creates a logs Handler.
func New(queries *db.Queries, agentHub *hub.Hub, router *dispatcher.Router) *Handler {
	return &Handler{queries: queries, agentHub: agentHub, router: router}
}

// StartContainerLogs handles POST /api/containers/{id}/logs.
// It dispatches a logs.start action to the owning agent and returns the stream ID.
func (hdl *Handler) StartContainerLogs(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	opts, ok := parseLogsStartOptions(resp, req)
	if !ok {
		return
	}

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up container to stream logs from", err)

		return
	}

	if !cont.AgentID.Valid || cont.AgentID.String == "" {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"no agent is managing this container",
		)

		return
	}

	agentID := cont.AgentID.String
	streamID := uuid.New().String()

	env, buildErr := buildLogsStartEnvelope(wire.ActionLogsStart, streamID, containerID, opts)
	if buildErr != nil {
		apierr.WriteInternal(resp, "build container logs start request", buildErr)

		return
	}

	sendErr := hdl.agentHub.SendAndRegisterStream(streamID, agentID, hub.StreamKindContainer, &env)
	if sendErr != nil {
		apierr.WriteError(resp, http.StatusBadGateway, "agent_unavailable", "agent not connected")

		return
	}

	stream.WriteLogStreamResponse(resp, streamID)
}

// StartServiceLogs handles POST /api/services/{id}/logs.
// It dispatches a servicelogs.start action to the leader claimant — the connected agent currently
// claiming Swarm leadership, confirmed or not — because only a manager's engine serves a service's
// logs, and returns the stream ID. Read-only, so it records no audit event, and so it need not wait
// for the confirmation a removal does: the worst a stale claim does here is an error from that node.
func (hdl *Handler) StartServiceLogs(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	opts, optsOK := parseLogsStartOptions(resp, req)
	if !optsOK {
		return
	}

	_, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up service to stream logs from", err)

		return
	}

	agentID, err := hdl.router.SwarmReader()
	if err != nil {
		resourceremove.WriteRouteError(resp, "route service logs to a manager", err)

		return
	}

	streamID := uuid.New().String()

	env, buildErr := buildLogsStartEnvelope(wire.ActionServiceLogsStart, streamID, serviceID, opts)
	if buildErr != nil {
		apierr.WriteInternal(resp, "build service logs start request", buildErr)

		return
	}

	// The manager's live session decides whether it can serve the stream: an agent build older
	// than service logs would conformantly ignore the action and the browser would wait forever.
	sendErr := hdl.agentHub.SendAndRegisterStreamAtLeast(
		streamID, agentID, hub.StreamKindService, &env, wire.ProtocolVersionServiceLogs,
	)

	switch {
	case sendErr == nil:
		stream.WriteLogStreamResponse(resp, streamID)
	case errors.Is(sendErr, hub.ErrAgentUnsupported):
		apierr.WriteError(resp, http.StatusConflict, "agent_unsupported",
			"the manager agent's build cannot stream service logs; upgrade the agent")
	default:
		apierr.WriteError(resp, http.StatusBadGateway, "agent_unavailable", "agent not connected")
	}
}

// StartAgentLogs handles POST /api/agents/{agentId}/logs: a stream of the agent's own log output.
//
// Read-only, like every other log stream, so it records no audit event. The agent's live session
// decides whether it can serve the stream, not its stored row: a downgraded agent's row still says
// what the previous build spoke until its new Hello arrives.
func (hdl *Handler) StartAgentLogs(resp http.ResponseWriter, req *http.Request) {
	agentID := chi.URLParam(req, "agentId")

	opts, ok := parseAgentLogsStartOptions(resp, req)
	if !ok {
		return
	}

	_, err := hdl.queries.GetAgentByID(req.Context(), agentID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up agent to stream logs from", err)

		return
	}

	start := wire.AgentLogsStartPayload{
		StreamID: uuid.New().String(),
		Tail:     agentLogsDefaultTail,
		Follow:   true,
	}

	if opts.Tail != nil {
		start.Tail = *opts.Tail
	}

	if opts.Follow != nil {
		start.Follow = *opts.Follow
	}

	env, buildErr := buildAgentLogsStartEnvelope(agentID, &start)
	if buildErr != nil {
		apierr.WriteInternal(resp, "build agent logs start request", buildErr)

		return
	}

	sendErr := hdl.agentHub.SendAndRegisterStreamIf(
		start.StreamID, agentID, hub.StreamKindAgent, &env,
		wire.ProtocolVersionAgentLogs, hub.MaxAgentLogStreamsPerAgent,
	)

	switch {
	case sendErr == nil:
		stream.WriteLogStreamResponse(resp, start.StreamID)
	case errors.Is(sendErr, hub.ErrAgentUnsupported):
		apierr.WriteError(resp, http.StatusConflict, "agent_unsupported",
			"this agent's build cannot stream its own logs; upgrade the agent")
	case errors.Is(sendErr, hub.ErrTooManyStreams):
		apierr.WriteError(resp, http.StatusTooManyRequests, "too_many_streams",
			"too many streams of this agent's logs are open; close one and retry")
	default:
		apierr.WriteError(resp, http.StatusBadGateway, "agent_unavailable", "agent not connected")
	}
}

// StopStream handles DELETE /api/streams/{streamId}.
// It cancels the active log stream and notifies the agent.
func (hdl *Handler) StopStream(resp http.ResponseWriter, req *http.Request) {
	streamID := chi.URLParam(req, "streamId")

	agentID, ok := hdl.agentHub.StreamAgentID(streamID)
	if !ok {
		apierr.WriteNotFound(resp)

		return
	}

	hdl.agentHub.UnregisterStream(streamID)

	env, buildErr := buildLogsStopEnvelope(streamID)
	if buildErr == nil {
		_ = hdl.agentHub.Send(
			agentID,
			&env,
		)
	}

	resp.WriteHeader(http.StatusNoContent)
}

// RenewStream handles POST /api/streams/{streamId}/keepalive: it extends the stream's lease, so an
// open agent-logs view keeps its slot while an abandoned one is reclaimed.
func (hdl *Handler) RenewStream(resp http.ResponseWriter, req *http.Request) {
	if !hdl.agentHub.RenewStream(chi.URLParam(req, "streamId")) {
		apierr.WriteNotFound(resp)

		return
	}

	resp.WriteHeader(http.StatusNoContent)
}

// buildLogsStartEnvelope builds a logs.start or servicelogs.start request; the two take the same
// parameters.
func buildLogsStartEnvelope(
	action wire.ActionType,
	streamID, targetID string,
	opts logsStartOptions,
) (wire.Envelope, error) {
	params := map[string]string{
		logParamStreamID:   streamID,
		logParamTail:       logDefaultTail,
		logParamFollow:     logDefaultFollow,
		logParamTimestamps: logDefaultTS,
	}

	if opts.Tail != "" {
		params[logParamTail] = opts.Tail
	}

	if opts.Follow != nil {
		params[logParamFollow] = strconv.FormatBool(*opts.Follow)
	}

	if opts.Timestamps != nil {
		params[logParamTimestamps] = strconv.FormatBool(*opts.Timestamps)
	}

	if opts.Since != "" {
		params[logParamSince] = opts.Since
	}

	if opts.Until != "" {
		params[logParamUntil] = opts.Until
	}

	reqPayload := wire.ActionRequestPayload{
		Action:   action,
		TargetID: targetID,
		Params:   params,
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal %s: %w", action, err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

func buildAgentLogsStartEnvelope(
	agentID string,
	start *wire.AgentLogsStartPayload,
) (wire.Envelope, error) {
	startJSON, err := json.Marshal(start)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal agent logs start: %w", err)
	}

	reqPayload := wire.ActionRequestPayload{
		Action:   wire.ActionAgentLogsStart,
		TargetID: agentID,
		Params:   map[string]string{wire.AgentLogsStartParam: string(startJSON)},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal agent logs start request: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

// parseAgentLogsStartOptions decodes and validates the optional agent-logs body. On failure it
// writes the 400 response itself and returns ok=false.
func parseAgentLogsStartOptions(
	resp http.ResponseWriter,
	req *http.Request,
) (agentLogsStartOptions, bool) {
	var opts agentLogsStartOptions

	dec := json.NewDecoder(req.Body)
	dec.DisallowUnknownFields()

	err := dec.Decode(&opts)
	if (err != nil && !errors.Is(err, io.EOF)) || (err == nil && dec.More()) {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidBodyCode, "invalid request body")

		return agentLogsStartOptions{}, false
	}

	if opts.Tail != nil && *opts.Tail < 0 {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidParamCode, logErrAgentTail)

		return agentLogsStartOptions{}, false
	}

	return opts, true
}

// parseLogsStartOptions decodes and validates the optional JSON body sent with a
// logs-start request. On validation failure it writes the 400 response itself and
// returns ok=false.
func parseLogsStartOptions(resp http.ResponseWriter, req *http.Request) (logsStartOptions, bool) {
	var opts logsStartOptions

	dec := json.NewDecoder(req.Body)

	err := dec.Decode(&opts)
	if err != nil && !errors.Is(err, io.EOF) {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidBodyCode, "invalid request body")

		return logsStartOptions{}, false
	}

	// A single Decode call ignores trailing bytes after the JSON value (e.g.
	// `{}{"tail":"1"}` or `{}garbage`). Reject them rather than silently ignoring.
	if err == nil && dec.More() {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidBodyCode, "invalid request body")

		return logsStartOptions{}, false
	}

	if opts.Tail != "" && opts.Tail != logTailAll {
		tailN, convErr := strconv.Atoi(opts.Tail)
		if convErr != nil || tailN < 0 {
			apierr.WriteError(resp, http.StatusBadRequest, logInvalidParamCode, logErrTail)

			return logsStartOptions{}, false
		}
	}

	sinceTime, sinceOK := parseOptionalTime(resp, opts.Since, logErrSince)
	if !sinceOK {
		return logsStartOptions{}, false
	}

	untilTime, untilOK := parseOptionalTime(resp, opts.Until, logErrUntil)
	if !untilOK {
		return logsStartOptions{}, false
	}

	if !sinceTime.IsZero() && !untilTime.IsZero() && sinceTime.After(untilTime) {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidParamCode, logErrRange)

		return logsStartOptions{}, false
	}

	return opts, true
}

// parseOptionalTime parses raw as RFC3339 if non-empty. It writes a 400 response
// and returns ok=false on a parse failure.
func parseOptionalTime(resp http.ResponseWriter, raw, errMsg string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, true
	}

	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		apierr.WriteError(resp, http.StatusBadRequest, logInvalidParamCode, errMsg)

		return time.Time{}, false
	}

	return parsed, true
}

func buildLogsStopEnvelope(streamID string) (wire.Envelope, error) {
	reqPayload := wire.ActionRequestPayload{
		Action: wire.ActionLogsStop,
		Params: map[string]string{
			logParamStreamID: streamID,
		},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal logs stop: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

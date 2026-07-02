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

// Package logs serves endpoints for starting and stopping container/service log streams.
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
	"github.com/leinardi/runhold/internal/api/stream"
	"github.com/leinardi/runhold/internal/db"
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

// Handler serves log stream start/stop endpoints.
type Handler struct {
	queries  *db.Queries
	agentHub *hub.Hub
}

// New creates a logs Handler.
func New(queries *db.Queries, agentHub *hub.Hub) *Handler {
	return &Handler{queries: queries, agentHub: agentHub}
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

		apierr.WriteInternalError(resp, err)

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

	hdl.agentHub.RegisterStream(streamID, agentID)

	env, buildErr := buildLogsStartEnvelope(streamID, containerID, opts)
	if buildErr != nil {
		hdl.agentHub.UnregisterStream(streamID)
		apierr.WriteInternalError(resp, buildErr)

		return
	}

	sendErr := hdl.agentHub.Send(agentID, &env)
	if sendErr != nil {
		hdl.agentHub.UnregisterStream(streamID)
		apierr.WriteError(resp, http.StatusBadGateway, "agent_unavailable", "agent not connected")

		return
	}

	stream.WriteLogStreamResponse(resp, streamID)
}

// StartServiceLogs handles POST /api/services/{id}/logs.
// It dispatches a logs.start action to any available connected agent and returns the stream ID.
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

		apierr.WriteInternalError(resp, err)

		return
	}

	agentID, ok := hdl.agentHub.AnyConnectedAgentID()
	if !ok {
		apierr.WriteError(resp, http.StatusBadGateway, "no_agent", "no agent connected")

		return
	}

	streamID := uuid.New().String()

	hdl.agentHub.RegisterStream(streamID, agentID)

	env, buildErr := buildLogsStartEnvelope(streamID, serviceID, opts)
	if buildErr != nil {
		hdl.agentHub.UnregisterStream(streamID)
		apierr.WriteInternalError(resp, buildErr)

		return
	}

	sendErr := hdl.agentHub.Send(agentID, &env)
	if sendErr != nil {
		hdl.agentHub.UnregisterStream(streamID)
		apierr.WriteError(resp, http.StatusBadGateway, "agent_unavailable", "agent not connected")

		return
	}

	stream.WriteLogStreamResponse(resp, streamID)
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

func buildLogsStartEnvelope(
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
		Action:   wire.ActionLogsStart,
		TargetID: targetID,
		Params:   params,
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal logs start: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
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

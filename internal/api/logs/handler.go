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

// Package logs serves endpoints for starting and stopping container/service log streams.
package logs

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/api/stream"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/transport/hub"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const (
	logParamStreamID   = "stream_id"
	logParamTail       = "tail"
	logParamFollow     = "follow"
	logParamTimestamps = "timestamps"
	logDefaultTail     = "100"
	logDefaultFollow   = "true"
	logDefaultTS       = "true"
)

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

	env, buildErr := buildLogsStartEnvelope(streamID, containerID)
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

	env, buildErr := buildLogsStartEnvelope(streamID, serviceID)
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

func buildLogsStartEnvelope(streamID, targetID string) (wire.Envelope, error) {
	reqPayload := wire.ActionRequestPayload{
		Action:   wire.ActionLogsStart,
		TargetID: targetID,
		Params: map[string]string{
			logParamStreamID:   streamID,
			logParamTail:       logDefaultTail,
			logParamFollow:     logDefaultFollow,
			logParamTimestamps: logDefaultTS,
		},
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

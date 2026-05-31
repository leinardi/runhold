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

// Package hub manages active agent WebSocket sessions on the controller side.
package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/driftlock/internal/auth/agenttoken"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const bearerPrefix = "Bearer "

var (
	errMissingBearerPrefix  = errors.New("missing bearer prefix")
	errMalformedBearerToken = errors.New("malformed bearer token")
)

// Hub manages all connected agent sessions.
type Hub struct {
	queries  *db.Queries
	mu       sync.RWMutex
	sessions map[string]*session
}

type session struct {
	agentID string
	conn    *websocket.Conn
}

// New returns a Hub backed by queries.
func New(queries *db.Queries) *Hub {
	return &Hub{
		queries:  queries,
		sessions: make(map[string]*session),
	}
}

// ConnectHandler handles WebSocket upgrade requests from agents.
func (hub *Hub) ConnectHandler(resp http.ResponseWriter, req *http.Request) {
	agentID, rawToken, err := parseBearerToken(req.Header.Get("Authorization"))
	if err != nil {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	agentRec, err := hub.queries.GetAgentByID(req.Context(), agentID)
	if err != nil {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	if !agenttoken.Verify(rawToken, agentRec.TokenHash) {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	conn, wsErr := websocket.Accept(resp, req, nil)
	if wsErr != nil {
		logger.L().Error("websocket accept failed",
			slog.String("agent_id", agentID),
			slog.String("err", wsErr.Error()),
		)

		return
	}

	sess := &session{agentID: agentID, conn: conn}

	hub.register(sess)

	hub.runSession(req.Context(), sess)

	hub.unregister(agentID)

	conn.CloseNow() //nolint:errcheck // best-effort close on session end
}

func (hub *Hub) register(sess *session) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	hub.sessions[sess.agentID] = sess
}

func (hub *Hub) unregister(agentID string) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	delete(hub.sessions, agentID)
}

func (hub *Hub) runSession(ctx context.Context, sess *session) {
	log := logger.L().With(slog.String("agent_id", sess.agentID))
	log.Info("agent connected")

	defer log.Info("agent disconnected")

	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, sess.conn, &env)
		if err != nil {
			if ctx.Err() != nil || isClosedError(err) {
				return
			}

			log.Warn("read message error", slog.String("err", err.Error()))

			return
		}

		err = hub.handleMessage(ctx, sess, &env)
		if err != nil {
			log.Warn("handle message error",
				slog.String("type", string(env.Type)),
				slog.String("err", err.Error()),
			)
		}
	}
}

func (hub *Hub) handleMessage(ctx context.Context, sess *session, env *wire.Envelope) error {
	switch env.Type {
	case wire.TypeHeartbeat:
		err := hub.queries.UpdateAgentLastSeen(ctx, db.UpdateAgentLastSeenParams{
			AgentID:    sess.agentID,
			LastSeenAt: time.Now().UTC(),
		})
		if err != nil {
			return fmt.Errorf("update last_seen_at: %w", err)
		}
	case wire.TypeInventorySnapshot:
		err := hub.handleInventorySnapshot(ctx, sess, env)
		if err != nil {
			return fmt.Errorf("handle inventory snapshot: %w", err)
		}
	case wire.TypeHello:
		// hello acknowledged; agent_id verified via auth header
	case wire.TypeError, wire.TypePing:
		// not sent by agents in this direction; ignore
	}

	return nil
}

func (hub *Hub) handleInventorySnapshot(
	ctx context.Context,
	sess *session,
	env *wire.Envelope,
) error {
	var payload wire.InventorySnapshotPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal inventory snapshot: %w", err)
	}

	for idx := range payload.Nodes {
		err = hub.upsertNode(ctx, sess.agentID, &payload.Nodes[idx])
		if err != nil {
			return err
		}
	}

	return nil
}

func (hub *Hub) upsertNode(ctx context.Context, agentID string, nodeRec *wire.NodeRecord) error {
	labelsJSON := sql.NullString{}

	if len(nodeRec.Labels) > 0 {
		data, marshalErr := json.Marshal(nodeRec.Labels)
		if marshalErr != nil {
			return fmt.Errorf("marshal node labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	now := time.Now().UTC().Format(time.RFC3339)

	params := &db.UpsertNodeParams{
		NodeID:       nodeRec.NodeID,
		AgentID:      sql.NullString{String: agentID, Valid: true},
		Hostname:     nodeRec.Hostname,
		Role:         nodeRec.Role,
		Availability: nodeRec.Availability,
		Status:       nodeRec.Status,
		ManagerStatus: sql.NullString{
			String: nodeRec.ManagerStatus,
			Valid:  nodeRec.ManagerStatus != "",
		},
		EngineVersion: nodeRec.EngineVersion,
		OS:            nodeRec.OS,
		Arch:          nodeRec.Arch,
		Addr:          sql.NullString{String: nodeRec.Addr, Valid: nodeRec.Addr != ""},
		Labels:        labelsJSON,
		CPUCount:      sql.NullInt64{Int64: nodeRec.CPUCount, Valid: nodeRec.CPUCount > 0},
		MemBytes:      sql.NullInt64{Int64: nodeRec.MemBytes, Valid: nodeRec.MemBytes > 0},
		LastSeenAt:    sql.NullString{String: now, Valid: true},
	}

	err := hub.queries.UpsertNode(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert node %q: %w", nodeRec.NodeID, err)
	}

	return nil
}

func parseBearerToken(authorization string) (agentID, rawToken string, err error) {
	if !strings.HasPrefix(authorization, bearerPrefix) {
		return "", "", errMissingBearerPrefix
	}

	token := strings.TrimPrefix(authorization, bearerPrefix)

	parts := strings.SplitN(
		token,
		":",
		2,
	)
	if len(parts) != 2 || parts[0] == "" ||
		parts[1] == "" {
		return "", "", errMalformedBearerToken
	}

	return parts[0], parts[1], nil
}

func isClosedError(err error) bool {
	return websocket.CloseStatus(err) != -1
}

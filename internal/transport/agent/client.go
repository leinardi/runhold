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

// Package agent implements the agent-side WebSocket transport to the controller.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const (
	heartbeatInterval = 30 * time.Second
	backoffMin        = 1 * time.Second
	backoffMax        = 60 * time.Second
)

// Client dials the controller and maintains a persistent WebSocket session.
type Client struct {
	controllerURL string
	agentID       string
	rawToken      string
	hello         *wire.HelloPayload
	snapshot      *wire.InventorySnapshotPayload
}

// New creates a Client. snapshot may be nil when the agent is not a Swarm manager.
func New(
	controllerURL, agentID, rawToken string,
	hello *wire.HelloPayload,
	snapshot *wire.InventorySnapshotPayload,
) *Client {
	return &Client{
		controllerURL: controllerURL,
		agentID:       agentID,
		rawToken:      rawToken,
		hello:         hello,
		snapshot:      snapshot,
	}
}

// Run connects to the controller and reconnects on failure until ctx is canceled.
func (cli *Client) Run(ctx context.Context) {
	backoff := backoffMin

	for {
		err := cli.connect(ctx)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			logger.L().Warn("agent transport disconnected",
				slog.String("err", err.Error()),
				slog.Duration("retry_in", backoff),
			)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		if backoff < backoffMax {
			backoff = min(backoff*2, backoffMax)
		}
	}
}

func (cli *Client) connect(ctx context.Context) error {
	connectURL := cli.controllerURL + "/api/agents/connect"
	bearer := cli.agentID + ":" + cli.rawToken

	wsOpts := &websocket.DialOptions{
		HTTPHeader: map[string][]string{
			"Authorization": {"Bearer " + bearer},
		},
	}

	conn, _, err := websocket.Dial(ctx, connectURL, wsOpts)
	if err != nil {
		return fmt.Errorf("dial controller: %w", err)
	}

	defer conn.CloseNow() //nolint:errcheck // best-effort close on exit

	logger.L().Info("connected to controller", slog.String("url", connectURL))

	err = cli.sendHello(ctx, conn)
	if err != nil {
		return fmt.Errorf("send hello: %w", err)
	}

	if cli.snapshot != nil {
		err = cli.sendSnapshot(ctx, conn)
		if err != nil {
			return fmt.Errorf("send snapshot: %w", err)
		}
	}

	return heartbeatLoop(ctx, conn)
}

func (cli *Client) sendHello(ctx context.Context, conn *websocket.Conn) error {
	return sendEnvelope(ctx, conn, wire.TypeHello, cli.hello)
}

func (cli *Client) sendSnapshot(ctx context.Context, conn *websocket.Conn) error {
	return sendEnvelope(ctx, conn, wire.TypeInventorySnapshot, cli.snapshot)
}

func sendEnvelope(
	ctx context.Context,
	conn *websocket.Conn,
	msgType wire.MessageType,
	payload any,
) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	env := wire.Envelope{
		Type:    msgType,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: data,
	}

	err = wsjson.Write(ctx, conn, env)
	if err != nil {
		return fmt.Errorf("write envelope: %w", err)
	}

	return nil
}

func heartbeatLoop(ctx context.Context, conn *websocket.Conn) error {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			env := wire.Envelope{
				Type: wire.TypeHeartbeat,
				ID:   uuid.New().String(),
				TS:   time.Now().UTC(),
			}

			err := wsjson.Write(ctx, conn, env)
			if err != nil {
				return fmt.Errorf("write heartbeat: %w", err)
			}
		}
	}
}

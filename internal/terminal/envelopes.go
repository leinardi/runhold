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

package terminal

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/transport/wire"
)

func buildTerminalStartEnvelope(
	sessionID, containerID string,
	params wire.TerminalStartParams,
) (wire.Envelope, error) {
	startJSON, err := json.Marshal(params)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal start params: %w", err)
	}

	reqPayload := wire.ActionRequestPayload{
		Action:   wire.ActionTerminalStart,
		TargetID: containerID,
		Params: map[string]string{
			"session_id": sessionID,
			"start":      string(startJSON),
		},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal start action: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

func buildTerminalStopEnvelope(sessionID string) (wire.Envelope, error) {
	reqPayload := wire.ActionRequestPayload{
		Action: wire.ActionTerminalStop,
		Params: map[string]string{
			"session_id": sessionID,
		},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal stop action: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

// parseTerminalEnd decodes the agent's terminal.end payload. An undecodable payload still ends the
// session; "error" is the most the controller can honestly say about it.
func parseTerminalEnd(payload json.RawMessage) wire.TerminalEndPayload {
	var end wire.TerminalEndPayload

	err := json.Unmarshal(payload, &end)
	if err != nil {
		return wire.TerminalEndPayload{Reason: "error"}
	}

	return end
}

func buildTerminalFrameEnvelope(msgType wire.MessageType, payload any) (wire.Envelope, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal frame: %w", err)
	}

	return wire.Envelope{
		Type:    msgType,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: data,
	}, nil
}

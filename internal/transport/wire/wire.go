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

// Package wire defines the JSON message types exchanged between controller and agent.
package wire

import (
	"encoding/json"
	"time"
)

// MessageType identifies the kind of a wire message.
type MessageType string

const (
	TypeHello             MessageType = "hello"
	TypeHeartbeat         MessageType = "heartbeat"
	TypeInventorySnapshot MessageType = "inventory.snapshot"
	TypeError             MessageType = "error"
	TypePing              MessageType = "ping"
)

// Envelope is the top-level JSON wrapper for all controller↔agent messages.
type Envelope struct {
	Type    MessageType     `json:"type"`
	ID      string          `json:"id"`
	TS      time.Time       `json:"ts"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// HelloPayload carries agent identity at connect time.
type HelloPayload struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	EngineVersion string `json:"engineVersion"`
	SwarmRole     string `json:"swarmRole"`
}

// NodeRecord carries a single Swarm node's state in an inventory snapshot.
type NodeRecord struct {
	NodeID        string            `json:"nodeId"`
	Hostname      string            `json:"hostname"`
	Role          string            `json:"role"`
	Availability  string            `json:"availability"`
	Status        string            `json:"status"`
	ManagerStatus string            `json:"managerStatus"`
	EngineVersion string            `json:"engineVersion"`
	OS            string            `json:"os"`
	Arch          string            `json:"arch"`
	Addr          string            `json:"addr"`
	Labels        map[string]string `json:"labels"`
	CPUCount      int64             `json:"cpuCount"`
	MemBytes      int64             `json:"memBytes"`
}

// InventorySnapshotPayload carries a full inventory snapshot from an agent.
type InventorySnapshotPayload struct {
	Nodes []NodeRecord `json:"nodes"`
}

// ErrorPayload carries a human-readable error description.
type ErrorPayload struct {
	Message string `json:"message"`
}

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

// Package wire defines the JSON message types exchanged between controller and agent.
package wire

import (
	"encoding/json"
	"time"
)

const (
	// MaxMessageBytes is the largest JSON wire message accepted on agent websockets.
	MaxMessageBytes = 4 * 1024 * 1024
)

// MessageType identifies the kind of a wire message.
type MessageType string

const (
	TypeHello             MessageType = "hello"
	TypeHeartbeat         MessageType = "heartbeat"
	TypeInventorySnapshot MessageType = "inventory.snapshot"
	TypeInventoryDelta    MessageType = "inventory.delta"
	TypeDockerEvent       MessageType = "docker.event"
	TypeActionRequest     MessageType = "action.request"
	TypeActionResult      MessageType = "action.result"
	TypeLogsChunk         MessageType = "logs.chunk"
	TypeLogsEnd           MessageType = "logs.end"
	TypeTerminalOutput    MessageType = "terminal.output"
	TypeTerminalInput     MessageType = "terminal.input"
	TypeTerminalResize    MessageType = "terminal.resize"
	TypeTerminalStarted   MessageType = "terminal.started"
	TypeTerminalEnd       MessageType = "terminal.end"
	TypeError             MessageType = "error"
	TypePing              MessageType = "ping"
)

// ActionType identifies the target operation in an action.request envelope.
type ActionType string

const (
	ActionContainerRestart     ActionType = "container.restart"
	ActionContainerStop        ActionType = "container.stop"
	ActionContainerRemove      ActionType = "container.remove"
	ActionServiceRestart       ActionType = "service.restart"
	ActionServiceRemove        ActionType = "service.remove"
	ActionLogsStart            ActionType = "logs.start"
	ActionLogsStop             ActionType = "logs.stop"
	ActionInventoryRefresh     ActionType = "inventory.refresh"
	ActionInspectContainer     ActionType = "inspect.container"
	ActionInspectService       ActionType = "inspect.service"
	ActionInspectNode          ActionType = "inspect.node"
	ActionStatsContainers      ActionType = "stats.containers"
	ActionServiceDigestRefresh ActionType = "service.image_digest_refresh"
	ActionTerminalStart        ActionType = "terminal.start"
	ActionTerminalStop         ActionType = "terminal.stop"
	ActionNodePrune            ActionType = "node.prune"

	// ActionNetworkRemove and the three removals after it each name their object kind rather than
	// sharing one generic "resource.remove": the audit trail, the executor's switch and the agent's
	// routing all need to know which kind was removed, and a single action carrying the kind in a
	// param would hide that in a string nobody validates.
	ActionNetworkRemove ActionType = "network.remove"
	ActionVolumeRemove  ActionType = "volume.remove"
	ActionConfigRemove  ActionType = "config.remove"
	ActionSecretRemove  ActionType = "secret.remove"
)

// ActionStatus is the outcome of an action reported in action.result.
type ActionStatus string

const (
	ActionStatusSuccess ActionStatus = "success"
	ActionStatusFailure ActionStatus = "failure"
	ActionStatusPartial ActionStatus = "partial"
)

// ErrorCode classifies wire-level errors.
type ErrorCode string

const (
	ErrorCodeDockerUnavailable    ErrorCode = "docker_unavailable"
	ErrorCodeNotFound             ErrorCode = "not_found"
	ErrorCodeConflict             ErrorCode = "conflict"
	ErrorCodeInternal             ErrorCode = "internal"
	ErrorCodeLogDriverUnsupported ErrorCode = "log_driver_unsupported"
	ErrorCodeTooLarge             ErrorCode = "too_large"
	ErrorCodeTimeout              ErrorCode = "timeout"
	ErrorCodeShellNotFound        ErrorCode = "shell_not_found"
	ErrorCodeTerminalDisabled     ErrorCode = "terminal_disabled"
	// ErrorCodeRemovalUnsupported reports a resource Runhold does not support removing -- a plugin
	// driver, an unrecognized scope, one of Docker's predefined networks. Distinct from
	// ErrorCodeInternal because nothing went wrong and nothing was attempted: the answer is a
	// policy decision the UI shows verbatim, and retrying it will never help.
	ErrorCodeRemovalUnsupported ErrorCode = "removal_unsupported"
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
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	EngineVersion   string `json:"engineVersion"`
	SwarmRole       string `json:"swarmRole"`
	DockerAvailable bool   `json:"dockerAvailable"`
	DockerError     string `json:"dockerError,omitempty"`
	// SelfNodeID is this agent's own Swarm node ID (dockerclient.EngineInfo.SwarmNodeID), reported
	// so the controller can bind this agent to the node it runs on without trusting the reporting
	// agent's identity as itself an authority claim over that binding — see
	// internal/transport/hub/node_binding.go and docs/features/data-model.md "Inventory
	// completeness". "" on a non-Swarm host. Distinguishing "non-Swarm" from "Docker unavailable"
	// (and therefore node ID unknown) relies on DockerAvailable, never on SelfNodeID alone.
	SelfNodeID string `json:"selfNodeId,omitempty"`
}

// HeartbeatPayload carries the agent's current Docker engine health, plus a versioned Report of
// periodically-refreshed agent facts (see AgentReport). It is sent periodically and immediately on
// any health transition.
// NOTE: v0.3+ agents always populate DockerAvailable. Pre-v0.3 agents send
// {} which decodes as DockerAvailable=false and will be marked degraded. Pre-v0.6 agents omit
// Report entirely, which decodes as the zero AgentReport (Version 0, SelfNodeID "") — callers must
// not treat that as "confirmed non-Swarm"; it means "this agent predates node-binding reporting".
type HeartbeatPayload struct {
	DockerAvailable bool        `json:"dockerAvailable"`
	DockerError     string      `json:"dockerError,omitempty"`
	Report          AgentReport `json:"report"`
}

// AgentReport is a versioned envelope for agent facts refreshed on every heartbeat, extended over
// the milestone rather than each addition becoming its own top-level HeartbeatPayload field:
// Version 1 (v0.6 Phase 2) adds SelfNodeID; Phase 5 (5.4) adds Compose capability reporting to
// this same object. AgentReportVersion is the version this build populates.
type AgentReport struct {
	Version int `json:"version"`
	// SelfNodeID mirrors HelloPayload.SelfNodeID, refreshed every heartbeat so a mid-session
	// Swarm join/leave (or Docker recovering from unavailable) updates the binding without
	// waiting for a reconnect. See HelloPayload.SelfNodeID for the empty-string/DockerAvailable
	// interaction.
	SelfNodeID string `json:"selfNodeId,omitempty"`
}

// AgentReportVersion is the current AgentReport schema version populated by this build's agent.
const AgentReportVersion = 1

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
	CollectedAt   string            `json:"collectedAt"` // RFC 3339 UTC
	Version       int64             `json:"version"`     // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// ErrorPayload carries a structured error description.
type ErrorPayload struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

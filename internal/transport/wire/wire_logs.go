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

package wire

// LogLine carries a single log line with its timestamp and stream source.
//
// Task, Slot and Node say which Swarm task wrote the line. They are set only on a service stream,
// where one stream aggregates every task of the service and a line means nothing without them.
type LogLine struct {
	TS     string `json:"ts"`     // RFC 3339 UTC
	Stream string `json:"stream"` // "stdout" | "stderr"
	Line   string `json:"line"`
	Task   string `json:"task,omitempty"` // Swarm task ID
	Slot   int    `json:"slot,omitempty"` // replica slot (>=1); 0 = global or unresolved
	Node   string `json:"node,omitempty"` // node hostname, or node ID when unresolvable
}

const (
	swarmObjectIDLen = 25
	maxLogNodeLen    = 253
)

// ValidSwarmObjectID reports whether id has the shape SwarmKit gives task and node IDs: 25
// lowercase letters and digits. It is what LogLine.Task must be.
func ValidSwarmObjectID(id string) bool {
	if len(id) != swarmObjectIDLen {
		return false
	}

	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}

	return true
}

// ValidLogNode reports whether name is safe to show as LogLine.Node: 1 to 253 of [A-Za-z0-9._-],
// which covers both a hostname and a node ID.
func ValidLogNode(name string) bool {
	if name == "" || len(name) > maxLogNodeLen {
		return false
	}

	for _, char := range name {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
		case char == '.', char == '_', char == '-':
		default:
			return false
		}
	}

	return true
}

// LogsChunkPayload carries a batch of log lines for a given stream.
// The Docker mux 8-byte header is stripped agent-side before populating Lines.
type LogsChunkPayload struct {
	StreamID string    `json:"streamId"`
	Lines    []LogLine `json:"lines"`
}

// LogsEndPayload signals that a log stream has terminated.
type LogsEndPayload struct {
	StreamID string    `json:"streamId"`
	Reason   string    `json:"reason"`            // e.g. "eof", "stopped", "unsupported", "error"
	Code     ErrorCode `json:"code,omitempty"`    // set when Reason indicates a classified error
	Message  string    `json:"message,omitempty"` // human-readable detail for Code
}

// AgentLogsStartParam is the ActionRequestPayload.Params key carrying the JSON-encoded
// AgentLogsStartPayload of an ActionAgentLogsStart request.
const AgentLogsStartParam = "start"

// AgentLogsStartPayload is what an ActionAgentLogsStart request asks for. It is its own type rather
// than the container logs.start parameters because the agent's logs have no since/until window and
// no timestamps switch: they are the lines the agent still holds in memory.
type AgentLogsStartPayload struct {
	StreamID string `json:"streamId"`
	// Tail is how many of the retained lines to send first; 0 means all of them.
	Tail int `json:"tail"`
	// Follow keeps the stream open for lines written after the snapshot.
	Follow bool `json:"follow"`
}

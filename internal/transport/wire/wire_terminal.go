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

import "time"

// TerminalEndBudget is the longest an agent takes to answer a terminal.stop with its terminal.end:
// a four-second teardown, then at most one second for a final inspect when the teardown ran out
// before it established anything. The controller's own wait for the end is derived from it, so the
// end the agent reports is the one the audit records.
const (
	TerminalTeardownBudget     = 4 * time.Second
	TerminalFinalInspectBudget = time.Second
	TerminalEndBudget          = TerminalTeardownBudget + TerminalFinalInspectBudget
)

// TerminalStartParams describes a terminal.start action request. It is JSON-encoded into the
// ActionRequestPayload.Params["start"] entry, since Params is map[string]string and cannot hold
// the Candidates slice directly. The session ID and target container ID are carried separately,
// as ActionRequestPayload.Params["session_id"] and ActionRequestPayload.TargetID respectively
// (same convention as logs.start's stream_id/TargetID split) — they are not fields on this
// struct.
type TerminalStartParams struct {
	// Cmd is a custom command, split on whitespace and run directly with no shell (works in
	// shell-less/distroless containers); empty = probe Candidates in order instead.
	Cmd        string   `json:"cmd,omitempty"`
	Candidates []string `json:"candidates,omitempty"` // shell paths tried in order when Cmd is empty
	Cols       uint16   `json:"cols"`
	Rows       uint16   `json:"rows"`
}

// TerminalOutputPayload carries a raw chunk of exec output. TTY-mode exec combines
// stdout/stderr into a single stream, so unlike LogsChunkPayload there is no stream field.
// Data is base64-encoded automatically by encoding/json ([]byte).
type TerminalOutputPayload struct {
	SessionID string `json:"sessionId"`
	Data      []byte `json:"data"`
}

// TerminalInputPayload carries raw stdin bytes typed by the browser user.
type TerminalInputPayload struct {
	SessionID string `json:"sessionId"`
	Data      []byte `json:"data"`
}

// TerminalResizePayload requests a TTY resize for an active session.
type TerminalResizePayload struct {
	SessionID string `json:"sessionId"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
}

// TerminalShellProbe is one candidate the agent tried while negotiating a shell, in probe order.
// Found is true only for the candidate that started; every candidate before it failed to start.
type TerminalShellProbe struct {
	Path  string `json:"path"`
	Found bool   `json:"found"`
}

// TerminalStartedPayload signals that a terminal session's exec process is running.
// Shell is the candidate (or custom command) that succeeded. Tried is the probe trace that chose
// it; it is empty for a custom command, which is never probed, and omitted by an older agent.
type TerminalStartedPayload struct {
	SessionID string               `json:"sessionId"`
	Shell     string               `json:"shell"`
	Tried     []TerminalShellProbe `json:"tried,omitempty"`
}

// ProcessOutcome is what the agent established about a terminal session's process by the time it
// sent terminal.end. ExitCode alone cannot say it: a nil code covers a process that never started,
// one still running, one nobody could inspect, and every end an older agent sends.
type ProcessOutcome string

// The process outcomes. An end without one comes from an agent that predates them, and is read as
// ProcessUnknown — never as running or exited, which it did not say.
const (
	// ProcessExited means an inspect said the process is not running. ExitCode is set when known.
	ProcessExited ProcessOutcome = "exited"
	// ProcessRunning means the final inspect said the process is still running.
	ProcessRunning ProcessOutcome = "running"
	// ProcessUnknown means the final inspect failed, or the teardown ran out of time before it.
	ProcessUnknown ProcessOutcome = "unknown"
	// ProcessNotStarted means no exec process ever started: no shell was found, or the stop came
	// before one existed.
	ProcessNotStarted ProcessOutcome = "not_started"
)

// TerminalEndPayload signals that a terminal session has terminated.
type TerminalEndPayload struct {
	SessionID string    `json:"sessionId"`
	Reason    string    `json:"reason"`             // e.g. "eof", "stopped", "shell_not_found", "error"
	Code      ErrorCode `json:"code,omitempty"`     // set when Reason indicates a classified error
	Message   string    `json:"message,omitempty"`  // human-readable detail for Code
	ExitCode  *int      `json:"exitCode,omitempty"` // nil when the process never started (e.g. shell_not_found)
	// Tried is the probe trace on a shell_not_found end — every entry Found false. Empty for a
	// custom command and for every other reason.
	Tried []TerminalShellProbe `json:"tried,omitempty"`
	// ProcessOutcome is what became of the exec process. Omitted by an agent that predates it.
	ProcessOutcome ProcessOutcome `json:"processOutcome,omitempty"`
}

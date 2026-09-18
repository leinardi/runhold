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

package audit

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNewStreamEvent_OmitsPrevState pins that the browser stream never carries PrevState — which
// for terminal.* holds the command a person asked to run (security.md §5.7).
func TestNewStreamEvent_OmitsPrevState(t *testing.T) {
	t.Parallel()

	payload := NewStreamEvent(&Event{
		OperationID: "op-1",
		Action:      "terminal.start",
		PrevState:   `{"cmd":"mysql -psecret"}`,
		Result:      ResultSuccess,
	})

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	encoded := string(data)

	if strings.Contains(strings.ToLower(encoded), "prevstate") {
		t.Errorf("prev_state reached the stream payload: %s", encoded)
	}

	if strings.Contains(encoded, "mysql -psecret") {
		t.Errorf("terminal command reached the stream payload: %s", encoded)
	}
}

// TestNewStreamEvent_RedactsURLUserinfo pins the second half of the same rule: what the projection
// does carry is redacted, because the publisher holds the in-memory Event rather than the row the
// insert site already sanitized.
func TestNewStreamEvent_RedactsURLUserinfo(t *testing.T) {
	t.Parallel()

	payload := NewStreamEvent(&Event{
		Action:       "container.restart",
		ErrorDetails: `Cannot connect to the Docker daemon at tcp://user:secret@host:2376`,
	})

	if strings.Contains(payload.ErrorDetails, "secret") {
		t.Errorf("credential leaked to the stream: %q", payload.ErrorDetails)
	}

	if !strings.Contains(payload.ErrorDetails, "tcp://***@host:2376") {
		t.Errorf("ErrorDetails = %q, want the redacted host kept", payload.ErrorDetails)
	}
}

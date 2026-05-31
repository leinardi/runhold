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

// Package agentstate persists the agent's enrolled identity (agent_id + token).
package agentstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	stateFileName = "agent-state.json"
	dirPerm       = 0o700
	filePerm      = 0o600
)

// ErrNotFound is returned by Load when no state file exists (agent not yet enrolled).
var ErrNotFound = errors.New("agent state not found")

// State holds the persistent identity established during enrollment.
type State struct {
	AgentID string `json:"agentId"`
	Token   string `json:"token"`
}

// Load reads the agent state from dataDir.
// Returns ErrNotFound when no state file exists yet.
func Load(dataDir string) (*State, error) {
	path := filepath.Join(dataDir, stateFileName)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}

		return nil, fmt.Errorf("read agent state: %w", err)
	}

	var state State

	err = json.Unmarshal(data, &state)
	if err != nil {
		return nil, fmt.Errorf("parse agent state: %w", err)
	}

	return &state, nil
}

// Save writes state to dataDir, creating the directory if needed.
func Save(dataDir string, state *State) error {
	err := os.MkdirAll(dataDir, dirPerm)
	if err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal agent state: %w", err)
	}

	path := filepath.Join(dataDir, stateFileName)

	err = os.WriteFile(path, data, filePerm)
	if err != nil {
		return fmt.Errorf("write agent state: %w", err)
	}

	return nil
}

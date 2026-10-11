//go:build integration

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

package testenv

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

const agentTokenBytes = 32

// AgentToken is an opaque bearer token used by agents to authenticate with the controller.
// The raw bytes are never logged; the String() method returns a safe placeholder.
type AgentToken string

// String returns a safe placeholder preventing accidental log leakage via fmt verbs.
func (AgentToken) String() string { return "[agent-token]" }

// GoString returns the placeholder for %#v as well, which would otherwise print the token.
func (AgentToken) GoString() string { return "[agent-token]" }

// Raw returns the actual token value. Call only where the value must be
// written (e.g., creating a Swarm Secret). Never pass to loggers.
func (t AgentToken) Raw() string { return string(t) }

// GenerateAgentToken produces a cryptographically random bearer token.
// The token is base64url-encoded (no padding) for safe use in HTTP headers.
func GenerateAgentToken() (AgentToken, error) {
	buf := make([]byte, agentTokenBytes)

	_, err := rand.Read(buf)
	if err != nil {
		return "", fmt.Errorf("generate agent token: %w", err)
	}

	return AgentToken(base64.RawURLEncoding.EncodeToString(buf)), nil
}

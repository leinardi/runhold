//go:build integration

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
func (t AgentToken) String() string { return "[agent-token]" }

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

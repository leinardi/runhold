//go:build integration

package testenv

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

const (
	envIDHexBytes = 4 // 4 bytes → 8 hex chars

	// LabelEnvID is the Docker label key applied to every resource created by the harness.
	// Use it with LabelFilter to scope Docker API queries to a specific run.
	LabelEnvID = "driftlock.it.envid"
)

// GenerateEnvID returns a random 8-character hex string for namespacing test resources.
func GenerateEnvID() (string, error) {
	buf := make([]byte, envIDHexBytes)
	_, err := rand.Read(buf)
	if err != nil {
		return "", fmt.Errorf("generate env ID: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// ResourceName returns the canonical name for a test resource.
// Pattern: driftlock-it-<envID>-<base>.
func ResourceName(envID, base string) string {
	return fmt.Sprintf("driftlock-it-%s-%s", envID, base)
}

// LabelFilter returns "driftlock.it.envid=<envID>" for Docker API label filters.
func LabelFilter(envID string) string {
	return fmt.Sprintf("%s=%s", LabelEnvID, envID)
}

//go:build integration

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

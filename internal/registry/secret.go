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

package registry

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

var errEnvVarEmpty = errors.New("env var is not set or empty")

const secretRedacted = "***"

// Secret wraps a sensitive string value.  Its String() and MarshalJSON() methods
// always return the redacted placeholder so the value cannot leak through structured
// logs, JSON marshaling, or fmt.Sprintf calls.
//
// Use Value() only when the actual credential is needed (e.g. to pass to an
// HTTP authenticator).  Never log, store, or return Value() to callers.
type Secret struct {
	value string
}

// SecretFromFile loads a Secret from a file, trimming trailing whitespace.
// Returns an error if the file cannot be read.
func SecretFromFile(path string) (Secret, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Secret{}, fmt.Errorf("read secret file %q: %w", path, err)
	}

	return Secret{value: strings.TrimRight(string(data), " \t\r\n")}, nil
}

// SecretFromEnv loads a secret from an environment variable.
// The variable must be set and non-empty, otherwise an error is returned.
func SecretFromEnv(envVar string) (Secret, error) {
	val, ok := os.LookupEnv(envVar)
	if !ok || val == "" {
		return Secret{}, fmt.Errorf("env var %q: %w", envVar, errEnvVarEmpty)
	}

	return Secret{value: val}, nil
}

// Value returns the raw secret value.  Must not be logged, returned in API
// responses, written to audit records, or surfaced in UI.
func (sec Secret) Value() string {
	return sec.value
}

// String implements fmt.Stringer and always returns the redacted placeholder.
//
//nolint:revive // receiver unused by design; satisfies fmt.Stringer
func (sec Secret) String() string {
	return secretRedacted
}

// MarshalJSON implements json.Marshaler and always serializes to the redacted
// placeholder, preventing accidental JSON exposure.
//
//nolint:revive // receiver unused by design; satisfies json.Marshaler
func (sec Secret) MarshalJSON() ([]byte, error) {
	return []byte(`"` + secretRedacted + `"`), nil
}

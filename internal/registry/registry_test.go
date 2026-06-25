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

package registry_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/registry"
)

// ---------------------------------------------------------------------------
// Secret
// ---------------------------------------------------------------------------

func TestSecret_Redaction(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	secretPath := filepath.Join(tmpDir, "password")
	require.NoError(t, os.WriteFile(secretPath, []byte("hunter2\n"), 0o600))

	sec, err := registry.SecretFromFile(secretPath)
	require.NoError(t, err)

	assert.Equal(t, "hunter2", sec.Value(), "Value() returns raw content")
	assert.Equal(t, "***", sec.String(), "String() redacts")

	encoded, err := json.Marshal(sec)
	require.NoError(t, err)
	assert.Equal(t, `"***"`, string(encoded), "MarshalJSON() redacts")
}

func TestSecret_FileNotFound(t *testing.T) {
	t.Parallel()

	_, err := registry.SecretFromFile("/nonexistent/path/to/secret")
	require.Error(t, err)
}

// ---------------------------------------------------------------------------
// CredentialStore
// ---------------------------------------------------------------------------

func TestNewCredentialStore_RejectsPlaintextPassword(t *testing.T) {
	t.Parallel()

	cfgs := []config.RegistryConfig{
		{
			Host: "ghcr.io",
			Auth: config.RegistryAuthConfig{
				Type:         "file",
				UsernameFile: "/some/user",
				PasswordFile: "/some/pass",
				Password:     "secret123", // plaintext — must be rejected
			},
		},
	}

	_, err := registry.NewCredentialStore(cfgs)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "plaintext password")
}

func TestNewCredentialStore_RejectsUnsupportedAuthType(t *testing.T) {
	t.Parallel()

	cfgs := []config.RegistryConfig{
		{
			Host: "ghcr.io",
			Auth: config.RegistryAuthConfig{
				Type: "env", // not supported
			},
		},
	}

	_, err := registry.NewCredentialStore(cfgs)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported auth type")
}

func TestNewCredentialStore_LoadsCredentialsFromFiles(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	userFile := filepath.Join(tmpDir, "user")
	passFile := filepath.Join(tmpDir, "pass")

	require.NoError(t, os.WriteFile(userFile, []byte("myuser"), 0o600))
	require.NoError(
		t,
		os.WriteFile(passFile, []byte("mytoken\n"), 0o600),
	) // trailing newline trimmed

	cfgs := []config.RegistryConfig{
		{
			Host: "ghcr.io",
			Auth: config.RegistryAuthConfig{
				Type:         "file",
				UsernameFile: userFile,
				PasswordFile: passFile,
			},
		},
	}

	store, err := registry.NewCredentialStore(cfgs)
	require.NoError(t, err)
	assert.NotNil(t, store)

	// Known host returns a non-anonymous authenticator.
	auth := store.AuthFor("ghcr.io")
	assert.NotNil(t, auth)

	// Unknown host falls back to anonymous (no panic).
	anonAuth := store.AuthFor("registry.example.com")
	assert.NotNil(t, anonAuth)
}

func TestNewCredentialStore_EmptyConfig(t *testing.T) {
	t.Parallel()

	store, err := registry.NewCredentialStore(nil)
	require.NoError(t, err)
	require.NotNil(t, store)

	// Everything is anonymous when no registries are configured.
	auth := store.AuthFor("docker.io")
	assert.NotNil(t, auth)
}

// ---------------------------------------------------------------------------
// Error classification
// ---------------------------------------------------------------------------

func TestClassifyError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		sentinel   error
	}{
		{"401 maps to ErrAuthFailed", http.StatusUnauthorized, registry.ErrAuthFailed},
		{"403 maps to ErrForbidden", http.StatusForbidden, registry.ErrForbidden},
		{"404 maps to ErrNotFound", http.StatusNotFound, registry.ErrNotFound},
		{"429 maps to ErrRateLimited", http.StatusTooManyRequests, registry.ErrRateLimited},
		{"500 maps to ErrTransport", http.StatusInternalServerError, registry.ErrTransport},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := &transport.Error{StatusCode: tc.statusCode}
			classified := registry.ClassifyError(raw)
			assert.ErrorIs(t, classified, tc.sentinel,
				"errors.Is(%v, %v) should be true", classified, tc.sentinel)
		})
	}
}

// ---------------------------------------------------------------------------
// digestCache (internal, via New)
// ---------------------------------------------------------------------------

func TestDigestCache_HitWithinTTL(t *testing.T) {
	t.Parallel()

	now := time.Now()
	fakeNow := func() time.Time { return now }

	cache := registry.NewDigestCacheForTest(5*time.Minute, fakeNow)
	want := registry.RemoteDigest{Digest: "sha256:aaaa"}
	cache.Set("key", want)

	got, ok := cache.Get("key")
	assert.True(t, ok)
	assert.Equal(t, want, got)
}

func TestDigestCache_MissAfterTTL(t *testing.T) {
	t.Parallel()

	now := time.Now()
	fakeNow := func() time.Time { return now }

	cache := registry.NewDigestCacheForTest(5*time.Minute, fakeNow)
	cache.Set("key", registry.RemoteDigest{Digest: "sha256:aaaa"})

	// Advance past TTL.
	now = now.Add(6 * time.Minute)

	_, ok := cache.Get("key")
	assert.False(t, ok, "entry should be expired")
}

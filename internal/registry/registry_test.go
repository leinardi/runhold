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
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/image"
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
				Type: "oauth", // not supported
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

	// Known host returns a non-anonymous authenticator and reports matched.
	auth, matched := store.AuthFor("ghcr.io")
	assert.NotNil(t, auth)
	assert.True(t, matched)

	// Unknown host falls back to anonymous (no panic) and reports unmatched.
	anonAuth, anonMatched := store.AuthFor("registry.example.com")
	assert.NotNil(t, anonAuth)
	assert.False(t, anonMatched)
}

func TestNewCredentialStore_RejectsConflictingAliases(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	userFile := filepath.Join(tmpDir, "user")
	passFile := filepath.Join(tmpDir, "pass")

	require.NoError(t, os.WriteFile(userFile, []byte("u"), 0o600))
	require.NoError(t, os.WriteFile(passFile, []byte("p"), 0o600))

	cfgs := []config.RegistryConfig{
		{
			Host: "docker.io",
			Auth: config.RegistryAuthConfig{
				Type:         "file",
				UsernameFile: userFile,
				PasswordFile: passFile,
			},
		},
		{
			Host: "registry-1.docker.io",
			Auth: config.RegistryAuthConfig{
				Type:         "file",
				UsernameFile: userFile,
				PasswordFile: passFile,
			},
		},
	}

	_, err := registry.NewCredentialStore(cfgs)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already configured")
}

func TestNewCredentialStore_RejectsUnparseableHost(t *testing.T) {
	t.Parallel()

	cfgs := []config.RegistryConfig{
		{
			Host: "not a valid host/with spaces",
			Auth: config.RegistryAuthConfig{Type: "file"},
		},
	}

	_, err := registry.NewCredentialStore(cfgs)
	require.Error(t, err)
}

func TestNewCredentialStore_RejectsSchemeOnlyHost(t *testing.T) {
	t.Parallel()

	// "https://" strips down to an empty authority — it must be rejected, not
	// silently treated as the blank-host Docker Hub alias.
	cfgs := []config.RegistryConfig{
		{
			Host: "https://",
			Auth: config.RegistryAuthConfig{Type: "file"},
		},
	}

	_, err := registry.NewCredentialStore(cfgs)
	require.Error(t, err)
}

func TestNewCredentialStore_AliasMatchesConfiguredHost(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	userFile := filepath.Join(tmpDir, "user")
	passFile := filepath.Join(tmpDir, "pass")

	require.NoError(t, os.WriteFile(userFile, []byte("myuser"), 0o600))
	require.NoError(t, os.WriteFile(passFile, []byte("mytoken"), 0o600))

	cfgs := []config.RegistryConfig{
		{
			Host: "https://index.docker.io/v1/",
			Auth: config.RegistryAuthConfig{
				Type:         "file",
				UsernameFile: userFile,
				PasswordFile: passFile,
			},
		},
	}

	store, err := registry.NewCredentialStore(cfgs)
	require.NoError(t, err)

	// "docker.io" is what distribution/reference yields for a bare Docker Hub
	// image; it must resolve to the credential configured under the legacy
	// "https://index.docker.io/v1/" spelling.
	auth, matched := store.AuthFor("docker.io")
	require.True(t, matched)

	cfg, err := auth.Authorization()
	require.NoError(t, err)
	assert.Equal(t, "myuser", cfg.Username)
}

func TestNewCredentialStore_EmptyConfig(t *testing.T) {
	t.Parallel()

	store, err := registry.NewCredentialStore(nil)
	require.NoError(t, err)
	require.NotNil(t, store)

	// Everything is anonymous, and unmatched, when no registries are configured.
	auth, matched := store.AuthFor("docker.io")
	assert.NotNil(t, auth)
	assert.False(t, matched)
}

// ---------------------------------------------------------------------------
// Error classification
// ---------------------------------------------------------------------------

func TestClassifyError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		matched    bool
		sentinel   error
	}{
		{
			"401 with matched credential maps to ErrAuthFailed",
			http.StatusUnauthorized,
			true,
			registry.ErrAuthFailed,
		},
		{
			"403 with matched credential maps to ErrForbidden",
			http.StatusForbidden,
			true,
			registry.ErrForbidden,
		},
		{
			"401 with no matched credential maps to ErrNoCredential",
			http.StatusUnauthorized,
			false,
			registry.ErrNoCredential,
		},
		{
			"403 with no matched credential maps to ErrNoCredential",
			http.StatusForbidden,
			false,
			registry.ErrNoCredential,
		},
		{"404 maps to ErrNotFound", http.StatusNotFound, true, registry.ErrNotFound},
		{"429 maps to ErrRateLimited", http.StatusTooManyRequests, true, registry.ErrRateLimited},
		{"500 maps to ErrTransport", http.StatusInternalServerError, true, registry.ErrTransport},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := &transport.Error{StatusCode: tc.statusCode}
			classified := registry.ClassifyError(raw, tc.matched, "registry.example.com")
			assert.ErrorIs(t, classified, tc.sentinel,
				"errors.Is(%v, %v) should be true", classified, tc.sentinel)
		})
	}
}

func TestClassifyError_NoCredentialNamesHost(t *testing.T) {
	t.Parallel()

	raw := &transport.Error{StatusCode: http.StatusUnauthorized}
	classified := registry.ClassifyError(raw, false, "ghcr.io")
	assert.Contains(t, classified.Error(), "ghcr.io")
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

// ---------------------------------------------------------------------------
// ResolveDigest — digest-only reference guard
// ---------------------------------------------------------------------------

func TestResolveDigest_DigestOnlyRefRejected(t *testing.T) {
	t.Parallel()

	client := registry.New(nil, 0)

	ref, err := image.Parse(
		"nginx@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	)
	require.NoError(t, err)
	require.True(t, ref.HasDigest)
	require.False(t, ref.HasTag)

	_, resolveErr := client.ResolveDigest(
		context.Background(),
		ref,
		registry.Platform{OS: "linux", Arch: "amd64"},
	)
	require.Error(t, resolveErr)
	assert.ErrorIs(t, resolveErr, registry.ErrManifestMismatch,
		"digest-only ref should return ErrManifestMismatch, got: %v", resolveErr)
}

// ---------------------------------------------------------------------------
// platformMatches — variant-aware matching
// ---------------------------------------------------------------------------

func TestPlatformMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		entry   *v1.Platform
		want    registry.Platform
		matches bool
	}{
		{
			name:    "nil entry never matches",
			entry:   nil,
			want:    registry.Platform{OS: "linux", Arch: "amd64"},
			matches: false,
		},
		{
			name:    "exact match amd64",
			entry:   &v1.Platform{OS: "linux", Architecture: "amd64"},
			want:    registry.Platform{OS: "linux", Arch: "amd64"},
			matches: true,
		},
		{
			name:    "arch mismatch",
			entry:   &v1.Platform{OS: "linux", Architecture: "arm64"},
			want:    registry.Platform{OS: "linux", Arch: "amd64"},
			matches: false,
		},
		{
			name:    "variant required — correct variant matches",
			entry:   &v1.Platform{OS: "linux", Architecture: "arm", Variant: "v7"},
			want:    registry.Platform{OS: "linux", Arch: "arm", Variant: "v7"},
			matches: true,
		},
		{
			name:    "variant required — wrong variant rejected",
			entry:   &v1.Platform{OS: "linux", Architecture: "arm", Variant: "v8"},
			want:    registry.Platform{OS: "linux", Arch: "arm", Variant: "v7"},
			matches: false,
		},
		{
			name:    "no variant specified — entry with variant accepted",
			entry:   &v1.Platform{OS: "linux", Architecture: "arm", Variant: "v7"},
			want:    registry.Platform{OS: "linux", Arch: "arm"},
			matches: true,
		},
		{
			name:    "no variant specified — entry without variant accepted",
			entry:   &v1.Platform{OS: "linux", Architecture: "amd64"},
			want:    registry.Platform{OS: "linux", Arch: "amd64"},
			matches: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := registry.PlatformMatchesForTest(tc.entry, tc.want)
			assert.Equal(t, tc.matches, got)
		})
	}
}

// NormalizePlatform spells a node's kernel-named architecture the way image indexes do, so the
// platform it asks for is one an index lists.
func TestNormalizePlatform(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"x86_64":  "linux/amd64",
		"aarch64": "linux/arm64",
		"armv7l":  "linux/arm/v7",
		"armv6l":  "linux/arm/v6",
		"i386":    "linux/386",
		"i686":    "linux/386",
		"amd64":   "linux/amd64",
		"arm/v7":  "linux/arm/v7",
		"riscv64": "linux/riscv64",
	}

	for arch, want := range cases {
		assert.Equal(t, want, registry.NormalizePlatform("linux", arch).String(), "arch %q", arch)
	}
}

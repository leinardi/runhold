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

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/auth/apitoken"
	"github.com/leinardi/runhold/internal/auth/localadmin"
	"github.com/leinardi/runhold/internal/config"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "credential")

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write file: %v", err)
	}

	return path
}

// A controller whose credential file cannot authenticate anyone refuses to start, naming the key
// and the path but never the content. The other modes read no credential file.
func TestCheckAuthFiles(t *testing.T) {
	t.Parallel()

	hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	missing := filepath.Join(t.TempDir(), "absent")

	localAdmin := func(path string) *config.AuthConfig {
		return &config.AuthConfig{
			Mode:       config.AuthModeLocalAdmin,
			LocalAdmin: config.LocalAdminAuthConfig{PasswordFile: path},
		}
	}
	apiTokens := func(paths ...string) *config.AuthConfig {
		auth := &config.AuthConfig{Mode: config.AuthModeAPITokens}
		for idx, path := range paths {
			auth.APITokens = append(auth.APITokens, config.APITokenAuthConfig{
				Name: "token-" + string(rune('a'+idx)), Role: "viewer", TokenFile: path,
			})
		}

		return auth
	}

	cases := []struct {
		name    string
		auth    *config.AuthConfig
		wantErr error
		wantKey string
	}{
		{"local_admin_hash", localAdmin(writeFile(t, string(hash))), nil, ""},
		{
			"local_admin_missing",
			localAdmin(missing),
			os.ErrNotExist,
			"auth.local_admin.password_file",
		},
		{
			"local_admin_empty",
			localAdmin(writeFile(t, "")),
			localadmin.ErrEmptyPasswordFile,
			"auth.local_admin.password_file",
		},
		{
			"local_admin_plaintext",
			localAdmin(writeFile(t, "hunter2")),
			localadmin.ErrNotBcrypt,
			"auth.local_admin.password_file",
		},
		{"api_tokens_good", apiTokens(writeFile(t, "secret-a")), nil, ""},
		{
			"api_tokens_missing",
			apiTokens(writeFile(t, "secret-a"), missing),
			os.ErrNotExist,
			"auth.api_tokens",
		},
		{
			"api_tokens_empty",
			apiTokens(writeFile(t, "\n")),
			apitoken.ErrEmptyTokenFile,
			"auth.api_tokens",
		},
		{
			"reverse_proxy_reads_no_file",
			&config.AuthConfig{Mode: config.AuthModeReverseProxy},
			nil,
			"",
		},
		{"none_reads_no_file", &config.AuthConfig{Mode: config.AuthModeNone}, nil, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			checkErr := checkAuthFiles(tc.auth)
			if tc.wantErr == nil {
				if checkErr != nil {
					t.Fatalf("checkAuthFiles = %v, want nil", checkErr)
				}

				return
			}

			if !errors.Is(checkErr, tc.wantErr) {
				t.Fatalf("checkAuthFiles = %v, want %v", checkErr, tc.wantErr)
			}

			if !strings.HasPrefix(checkErr.Error(), tc.wantKey) {
				t.Errorf("error %q does not lead with %s", checkErr, tc.wantKey)
			}

			if strings.Contains(checkErr.Error(), "hunter2") ||
				strings.Contains(checkErr.Error(), "secret-a") {
				t.Errorf("error %q quotes a credential", checkErr)
			}
		})
	}
}

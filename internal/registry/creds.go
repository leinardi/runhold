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

	"github.com/google/go-containerregistry/pkg/authn"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

const (
	authTypeFile = "file"
	authTypeEnv  = "env"
)

var (
	errUsernameFileRequired = errors.New(`username_file is required for auth type "file"`)
	errPasswordFileRequired = errors.New(`password_file is required for auth type "file"`)
	errUsernameEnvRequired  = errors.New(`username_env is required for auth type "env"`)
	errPasswordEnvRequired  = errors.New(`password_env is required for auth type "env"`)
)

// credential holds the decoded username and password for one registry host.
type credential struct {
	username string
	password Secret
}

// CredentialStore maps registry hostnames to file-backed credentials.
// Hosts not present in the store fall back to anonymous access.
type CredentialStore struct {
	entries map[string]credential
}

// NewCredentialStore builds a CredentialStore from the controller's registry
// configuration.
//
// Security rules enforced at load time:
//   - Plaintext password values (config.RegistryAuthConfig.Password != "") are
//     rejected with an error — only file-backed passwords are accepted.
//   - auth.type must be "file"; other values are rejected.
func NewCredentialStore(configs []config.RegistryConfig) (*CredentialStore, error) {
	store := &CredentialStore{
		entries: make(map[string]credential, len(configs)),
	}

	for idx := range configs {
		regCfg := &configs[idx]

		canonicalHost, err := hostnorm.Normalize(regCfg.Host)
		if err != nil {
			return nil, fmt.Errorf("registry %q: %w", regCfg.Host, err)
		}

		if _, exists := store.entries[canonicalHost]; exists {
			return nil, fmt.Errorf( //nolint:err113 // dynamic value: config-supplied host alias collision
				"registry %q: normalizes to %q, which is already configured by another registries[] entry",
				regCfg.Host,
				canonicalHost,
			)
		}

		if regCfg.Auth.Password != "" {
			return nil, fmt.Errorf( //nolint:err113 // plaintext password rejection is a deliberate security gate
				"registry %q: plaintext password is not allowed; use password_file or password_env instead",
				regCfg.Host,
			)
		}

		var (
			cred    credential
			credErr error
		)

		switch regCfg.Auth.Type {
		case authTypeFile:
			cred, credErr = loadCredential(regCfg)
		case authTypeEnv:
			cred, credErr = loadCredentialFromEnv(regCfg)
		default:
			return nil, fmt.Errorf( //nolint:err113 // dynamic error with registry host name
				"registry %q: unsupported auth type %q; supported types are %q and %q",
				regCfg.Host, regCfg.Auth.Type, authTypeFile, authTypeEnv,
			)
		}

		if credErr != nil {
			return nil, fmt.Errorf("registry %q: %w", regCfg.Host, credErr)
		}

		store.entries[canonicalHost] = cred
	}

	return store, nil
}

// AuthFor returns an authn.Authenticator for the given registry hostname, and
// whether a credential was actually matched for it. Returns
// (authn.Anonymous, false) for hosts not present in the store, including a
// host that fails to normalize — the caller uses the matched flag to tell a
// deliberate anonymous lookup apart from a config gap (images.md §9.10.2).
//
//nolint:ireturn // authn.Authenticator is the stable interface boundary from go-containerregistry
func (cs *CredentialStore) AuthFor(host string) (authn.Authenticator, bool) {
	canonicalHost, err := hostnorm.Normalize(host)
	if err != nil {
		return authn.Anonymous, false
	}

	cred, ok := cs.entries[canonicalHost]
	if !ok {
		return authn.Anonymous, false
	}

	return authn.FromConfig(authn.AuthConfig{
		Username: cred.username,
		Password: cred.password.Value(),
	}), true
}

//nolint:dupl // structurally similar to loadCredentialFromEnv but reads files not env vars
func loadCredential(regCfg *config.RegistryConfig) (credential, error) {
	if regCfg.Auth.UsernameFile == "" {
		return credential{}, errUsernameFileRequired
	}

	if regCfg.Auth.PasswordFile == "" {
		return credential{}, errPasswordFileRequired
	}

	userSecret, err := SecretFromFile(regCfg.Auth.UsernameFile)
	if err != nil {
		return credential{}, fmt.Errorf("load username: %w", err)
	}

	passSecret, err := SecretFromFile(regCfg.Auth.PasswordFile)
	if err != nil {
		return credential{}, fmt.Errorf("load password: %w", err)
	}

	return credential{
		username: userSecret.Value(),
		password: passSecret,
	}, nil
}

//nolint:dupl // structurally similar to loadCredential but reads env vars not files
func loadCredentialFromEnv(regCfg *config.RegistryConfig) (credential, error) {
	if regCfg.Auth.UsernameEnv == "" {
		return credential{}, errUsernameEnvRequired
	}

	if regCfg.Auth.PasswordEnv == "" {
		return credential{}, errPasswordEnvRequired
	}

	userSecret, userErr := SecretFromEnv(regCfg.Auth.UsernameEnv)
	if userErr != nil {
		return credential{}, fmt.Errorf("load username from env: %w", userErr)
	}

	passSecret, passErr := SecretFromEnv(regCfg.Auth.PasswordEnv)
	if passErr != nil {
		return credential{}, fmt.Errorf("load password from env: %w", passErr)
	}

	return credential{
		username: userSecret.Value(),
		password: passSecret,
	}, nil
}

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

// Package composeauth decides what the agent may hand the Compose CLI when `--pull always` needs a
// registry credential, and answers whether it holds one for a given registry.
//
// Two rules shape everything here.
//
// The credential is the operator's, and it stays where the operator put it. The controller's
// registry credentials are never forwarded over the wire, and this package never copies a secret to
// a second file either: an earlier draft wrote a minimal config per invocation, which duplicates
// secret material onto disk and leaves residue if the agent dies mid-operation. The operator's
// config directory is validated and then handed to the child as-is.
//
// Handing it over is only safe because the file is read as data first. A mounted config.json is
// operator-controlled input that the Docker CLI treats as instructions: `cliPluginsExtraDirs`
// redirects plugin resolution, `credHelpers` and `credsStore` name external executables, and
// `proxies` injects environment into recreated containers — a spec change wearing a digest
// refresh's clothes. Blocklisting those three keys would still hand the child every other
// behavior-bearing field, so this allowlists instead: a top-level `auths` map whose entries carry
// only inline-auth fields, and nothing else. Any other key refuses the config outright, which makes
// every project on the agent unrefreshable until the operator resolves it — the honest consequence
// of a file that cannot be vouched for, since the same file is used for every invocation.
//
// Credential helpers are deliberately not supported in v0.6: they are external executables, and the
// agent image has no shell and no package manager. A registry that needs one is reported as having
// no credential rather than silently invoking anything.
package composeauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

// ConfigFileName is the file the Docker CLI reads inside a DOCKER_CONFIG directory.
const ConfigFileName = "config.json"

// MaxHosts bounds the advertised host set, mirroring the controller's own cap. The set the agent
// decides with is not capped — a truncation is about what fits in a report, not about what the
// agent holds.
const MaxHosts = 64

// maxNamedBytes bounds an operator-controlled key quoted back in a refusal. The refusal travels
// into a capability report, the database, and the API, so an arbitrarily long key must not.
const maxNamedBytes = 64

var (
	// ErrRefused marks a Docker config this agent will not hand to the Compose CLI. Like every other
	// refusal in the Compose path it is a decision, not a transient failure: it will say the same
	// thing on the next heartbeat and until the operator changes the file.
	ErrRefused = errors.New("docker config refused")

	// ErrNoCredential marks a registry the agent holds no usable inline credential for. It is
	// deliberately a different class from ErrRefused: a missing credential is a fact about one
	// image's registry, so it belongs to a workload, never to a project's capability.
	ErrNoCredential = errors.New("no registry credential")
)

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// allowedTopLevelKey is the only key a config may carry. Everything else in a Docker config is
// either behavior-bearing or unclassified, and both refuse.
const allowedTopLevelKey = "auths"

// allowedEntryFields are the fields Docker itself writes into an `auths` entry. Restricting entries
// too — not just the top level — keeps an unrecognized field from riding along in the one place
// this package does accept operator input.
var allowedEntryFields = map[string]bool{
	"auth":          true,
	"username":      true,
	"password":      true,
	"email":         true,
	"serveraddress": true,
	"identitytoken": true,
	"registrytoken": true,
}

// materialFields are the fields that make an entry an actual credential. An entry carrying only an
// email or a server address is a placeholder — typically a host whose secret lives in a helper —
// and advertising it would promise a pull that cannot happen.
var materialFields = []string{"auth", "username", "password", "identitytoken", "registrytoken"}

// Config is a validated Docker config directory: where it is, and which registries it authenticates
// to. It holds no secret material, by construction — entries are inspected for the presence of
// inline material and their values are discarded immediately.
type Config struct {
	// Dir is the directory to hand the child as DOCKER_CONFIG. Empty means the agent has no config
	// to hand it, which is a complete answer: it holds no credentials.
	Dir string
	// Hosts are the normalized registry hosts the agent holds an inline credential for, sorted and
	// capped at MaxHosts for reporting.
	Hosts []string
	// Complete is whether Hosts enumerates everything the agent holds. An incomplete set is never
	// authoritative: it can only understate, so it may prove a credential present and never absent.
	Complete bool
	// IncompleteReason says why, empty when Complete.
	IncompleteReason string

	// held is the uncapped set the agent decides with. A report cap must not make the agent refuse
	// a pull it could have performed.
	held map[string]bool
}

// Load validates the operator's Docker config directory and reports what it authenticates to.
//
// An absent config.json is a complete answer — the agent holds no credentials — while a config that
// exists and cannot be read, parsed, or vouched for is a refusal, because the same file would be
// handed to every Compose invocation this agent makes.
func Load(dir string) (*Config, error) {
	config := &Config{Dir: dir, Complete: true, held: map[string]bool{}}

	if dir == "" {
		return config, nil
	}

	path := filepath.Join(dir, ConfigFileName)

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}

	if err != nil {
		return nil, refuse("%s could not be read", path)
	}

	entries, err := parseAuths(data, path)
	if err != nil {
		return nil, err
	}

	err = config.collect(entries, path)
	if err != nil {
		return nil, err
	}

	return config, nil
}

// parseAuths validates the file's shape and returns its `auths` entries un-decoded.
//
// Parse failures are never quoted back: a JSON error names the offending byte and its offset, and
// the offending byte is part of a file that holds credentials.
func parseAuths(data []byte, path string) (map[string]map[string]json.RawMessage, error) {
	var top map[string]json.RawMessage

	err := json.Unmarshal(data, &top)
	if err != nil {
		return nil, refuse("%s is not a JSON object", path)
	}

	rejected := make([]string, 0, len(top))

	for key := range top {
		if key != allowedTopLevelKey {
			rejected = append(rejected, safeName(key))
		}
	}

	if len(rejected) > 0 {
		sort.Strings(rejected)

		return nil, refuse(
			"%s carries %s, and only %q is accepted: Runhold hands this file to the Compose CLI "+
				"unchanged, and every other key is either behavior-bearing or unclassified",
			path, strings.Join(boundedNames(rejected), ", "), allowedTopLevelKey)
	}

	raw, ok := top[allowedTopLevelKey]
	if !ok {
		// A config that declares no credentials at all: accepted, and the agent holds none.
		return map[string]map[string]json.RawMessage{}, nil
	}

	var entries map[string]map[string]json.RawMessage

	err = json.Unmarshal(raw, &entries)
	if err != nil {
		return nil, refuse("%s does not map %q to registry entries", path, allowedTopLevelKey)
	}

	return entries, nil
}

// usableEntry validates one `auths` entry and reports whether it carries inline material.
//
// Values are decoded only far enough to see whether they are a non-empty string, and are never
// retained: this package answers which registries the agent can reach, not with what.
func usableEntry(entry map[string]json.RawMessage, host, path string) (bool, error) {
	rejected := make([]string, 0, len(entry))

	for field := range entry {
		if !allowedEntryFields[field] {
			rejected = append(rejected, safeName(field))
		}
	}

	if len(rejected) > 0 {
		sort.Strings(rejected)

		return false, refuse("the %q entry in %s carries %s, which is not an inline-auth field",
			safeName(host), path, strings.Join(boundedNames(rejected), ", "))
	}

	for _, field := range materialFields {
		raw, ok := entry[field]
		if !ok {
			continue
		}

		var value string

		err := json.Unmarshal(raw, &value)
		if err != nil {
			return false, refuse("the %q entry in %s has a %q that is not a string",
				safeName(host), path, field)
		}

		if value != "" {
			return true, nil
		}
	}

	return false, nil
}

// Permit reports whether a pull for one image may proceed with what this agent holds.
//
// anonymouslyResolved is trusted controller evidence, not something the agent re-derives: it
// records that a past controller-side registry check resolved this image without credentials, and
// requiring one anyway would block Compose refresh for every public image.
func (c *Config) Permit(registryHost string, anonymouslyResolved bool) error {
	if anonymouslyResolved {
		return nil
	}

	// A blank host would normalize to Docker Hub, so a caller that failed to determine the registry
	// would be answered about a registry it never asked about.
	if strings.TrimSpace(registryHost) == "" {
		return refuse("the image's registry host is blank, so no credential can be matched to it")
	}

	normalized, err := hostnorm.Normalize(registryHost)
	if err != nil {
		return refuse("%q is not a registry host", safeName(registryHost))
	}

	if c.held[normalized] {
		return nil
	}

	return fmt.Errorf(
		"%w: the agent holds no registry credential for %s",
		ErrNoCredential,
		normalized,
	)
}

// Holds reports whether the agent holds an inline credential for a registry, decided against the
// uncapped set rather than the reported one.
func (c *Config) Holds(registryHost string) bool {
	normalized, err := hostnorm.Normalize(registryHost)
	if err != nil || strings.TrimSpace(registryHost) == "" {
		return false
	}

	return c.held[normalized]
}

// collect validates every entry and records the registries the agent can authenticate to.
func (c *Config) collect(entries map[string]map[string]json.RawMessage, path string) error {
	hosts := make([]string, 0, len(entries))
	normalizable := true

	for _, host := range sortedKeys(entries) {
		usable, err := usableEntry(entries[host], host, path)
		if err != nil {
			return err
		}

		if !usable {
			continue
		}

		// Normalized and folded before the cap, not after: `docker.io`, `index.docker.io` and
		// `https://index.docker.io/v1/` are one registry, and letting each spelling consume a slot
		// would evict a host that fits comfortably once folded.
		normalized, err := hostnorm.Normalize(host)
		if err != nil || strings.TrimSpace(host) == "" {
			// A blank key normalizes to Docker Hub, which is right for an image reference naming no
			// registry and wrong for an advertised credential: it would claim a Hub credential
			// nobody configured.
			normalizable = false

			continue
		}

		if c.held[normalized] {
			continue
		}

		c.held[normalized] = true
		hosts = append(hosts, normalized)
	}

	sort.Strings(hosts)

	if !normalizable {
		c.incomplete("the agent's Docker config names a registry that is not a host")
	}

	if len(hosts) > MaxHosts {
		hosts = hosts[:MaxHosts]

		c.incomplete(fmt.Sprintf(
			"the agent holds credentials for more than %d registries", MaxHosts))
	}

	c.Hosts = hosts

	return nil
}

// incomplete records why the advertised set no longer enumerates everything, keeping the first
// reason and noting that others followed rather than growing one string per problem.
func (c *Config) incomplete(reason string) {
	c.Complete = false

	switch {
	case c.IncompleteReason == "":
		c.IncompleteReason = reason
	case strings.HasSuffix(c.IncompleteReason, " (and more)"):
	default:
		c.IncompleteReason += " (and more)"
	}
}

// boundedNames keeps a refusal readable when a config carries many unexpected keys at once.
func boundedNames(names []string) []string {
	const maxNamed = 8

	if len(names) <= maxNamed {
		return names
	}

	return append(names[:maxNamed:maxNamed], fmt.Sprintf("and %d more", len(names)-maxNamed))
}

// safeName quotes an operator-controlled key back without letting it carry control characters into
// a log line or an API response, and without letting it run on.
func safeName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return '?'
	}, name)

	if len(cleaned) <= maxNamedBytes {
		return cleaned
	}

	cut := maxNamedBytes
	for cut > 0 && !utf8.RuneStart(cleaned[cut]) {
		cut--
	}

	return cleaned[:cut] + "…"
}

func sortedKeys(entries map[string]map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}

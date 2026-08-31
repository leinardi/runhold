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

package composeauth_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/leinardi/runhold/internal/composeauth"
)

// secret is inline material a test config carries. Nothing derived from a config may quote it.
const secret = "c3VwZXItc2VjcmV0OnBhc3N3b3Jk"

func TestLoadAdvertisesOnlyRegistriesItCanAuthenticateTo(t *testing.T) {
	t.Parallel()

	// Three spellings of Docker Hub are one registry, folded onto one entry. The helper-backed
	// entry carries no inline material: Runhold does not invoke helpers, so advertising that host
	// would promise a pull that cannot happen. The email-only entry is the same case, spelled with
	// a field that is allowed but is not credential material.
	config := load(t, `{
	  "auths": {
	    "ghcr.io": {"auth": "`+secret+`"},
	    "registry.example:5000": {"username": "u", "password": "p"},
	    "docker.io": {"auth": "`+secret+`"},
	    "index.docker.io": {"auth": "`+secret+`"},
	    "https://index.docker.io/v1/": {"auth": "`+secret+`"},
	    "helper-only.example": {},
	    "email-only.example": {"email": "ops@example.com"}
	  }
	}`)

	want := []string{"ghcr.io", "index.docker.io", "registry.example:5000"}
	if !slices.Equal(config.Hosts, want) {
		t.Errorf("hosts = %v, want %v", config.Hosts, want)
	}

	if !config.Complete || config.IncompleteReason != "" {
		t.Errorf("complete = %v reason = %q, want a whole answer",
			config.Complete, config.IncompleteReason)
	}

	// Every spelling of a registry answers for the registry, which is the point of normalizing.
	for _, host := range []string{"docker.io", "index.docker.io", "https://index.docker.io/v1/"} {
		if !config.Holds(host) {
			t.Errorf("Holds(%q) = false, want true", host)
		}
	}

	if config.Holds("helper-only.example") || config.Holds("email-only.example") {
		t.Error("a placeholder entry was counted as a credential")
	}
}

func TestLoadKeepsNoSecretMaterial(t *testing.T) {
	t.Parallel()

	config := load(t, `{"auths": {"ghcr.io": {"auth": "`+secret+`", "password": "hunter2"}}}`)

	// The whole value, printed: the config answers which registries the agent can reach, and must
	// carry nothing of what it reaches them with. Anything retained here would travel into a log
	// line the moment someone printed it.
	rendered := fmt.Sprintf("%+v", *config)
	for _, material := range []string{secret, "hunter2"} {
		if strings.Contains(rendered, material) {
			t.Errorf("the loaded config carries secret material: %s", rendered)
		}
	}
}

func TestLoadRefusesAnythingButInlineAuths(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		config string
		named  string
	}{
		{
			// The hazard the allowlist exists for: the Docker CLI runs the binary this names,
			// as root, with the Docker socket.
			name:   "a plugin directory the operator's file chooses",
			config: `{"auths": {}, "cliPluginsExtraDirs": ["/tmp/plugins"]}`,
			named:  "cliPluginsExtraDirs",
		},
		{
			name:   "a credential store",
			config: `{"auths": {}, "credsStore": "desktop"}`,
			named:  "credsStore",
		},
		{
			name:   "per-registry credential helpers",
			config: `{"auths": {}, "credHelpers": {"ghcr.io": "gcloud"}}`,
			named:  "credHelpers",
		},
		{
			// Environment injected into every recreated container — a spec change wearing a digest
			// refresh's clothes, and exactly what blocklisting the three helper keys lets through.
			name:   "proxy environment",
			config: `{"auths": {}, "proxies": {"default": {"httpProxy": "http://p:3128"}}}`,
			named:  "proxies",
		},
		{
			name:   "headers added to every daemon request",
			config: `{"auths": {}, "HttpHeaders": {"X-Whatever": "1"}}`,
			named:  "HttpHeaders",
		},
		{
			// Unclassified is refused too: the allowlist is what makes an unrecognized key safe to
			// meet, and a config Runhold cannot vouch for is not one it hands to the CLI.
			name:   "a key this build has never heard of",
			config: `{"auths": {}, "somethingNew": true}`,
			named:  "somethingNew",
		},
		{
			name:   "a field inside an entry that is not an inline credential",
			config: `{"auths": {"ghcr.io": {"auth": "` + secret + `", "helper": "gcloud"}}}`,
			named:  "helper",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, err := composeauth.Load(dirWith(t, testCase.config))

			if !errors.Is(err, composeauth.ErrRefused) {
				t.Fatalf("err = %v, want a refusal", err)
			}

			// Named, because "your Docker config is wrong" is not something an operator can act on.
			if !strings.Contains(err.Error(), testCase.named) {
				t.Errorf("refusal %q does not name %q", err, testCase.named)
			}

			if strings.Contains(err.Error(), secret) {
				t.Errorf("the refusal quotes the config's contents: %v", err)
			}
		})
	}
}

func TestLoadRefusesAConfigItCannotValidate(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		// Truncated: the parse error would name the offending byte, and the offending byte is part
		// of a file that holds credentials.
		"a truncated file":               `{"auths": {"ghcr.io": {"auth": "` + secret + `"}`,
		"a JSON document that is a list": `["` + secret + `"]`,
		"auths that is not a map":        `{"auths": "` + secret + `"}`,
		"an entry that is not a map":     `{"auths": {"ghcr.io": "` + secret + `"}}`,
		"material that is not a string":  `{"auths": {"ghcr.io": {"auth": 42}}}`,
	}

	for name, config := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := composeauth.Load(dirWith(t, config))

			if !errors.Is(err, composeauth.ErrRefused) {
				t.Fatalf("err = %v, want a refusal", err)
			}

			if strings.Contains(err.Error(), secret) {
				t.Errorf("the refusal quotes the config's contents: %v", err)
			}
		})
	}
}

func TestLoadRefusesAConfigItCannotRead(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-0 file, so there is nothing to observe")
	}

	dir := dirWith(t, `{"auths": {"ghcr.io": {"auth": "`+secret+`"}}}`)

	err := os.Chmod(filepath.Join(dir, composeauth.ConfigFileName), 0o000)
	if err != nil {
		t.Fatalf("chmod: %v", err)
	}

	// A file that exists and cannot be read is not "no credentials": the Compose CLI would be
	// handed the same unreadable file, so the honest answer is that nothing can be refreshed here
	// until the operator fixes it.
	_, err = composeauth.Load(dir)
	if !errors.Is(err, composeauth.ErrRefused) {
		t.Fatalf("err = %v, want a refusal", err)
	}
}

func TestLoadTreatsAnAbsentConfigAsACompleteAnswer(t *testing.T) {
	t.Parallel()

	t.Run("no directory configured", func(t *testing.T) {
		t.Parallel()

		config, err := composeauth.Load("")
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		// Nothing to hand a child as DOCKER_CONFIG, and nothing held — both true, and both
		// complete: the agent is not guessing, it knows it has no credentials.
		if config.Dir != "" || len(config.Hosts) != 0 || !config.Complete {
			t.Errorf("config = %+v, want an empty complete answer", *config)
		}
	})

	t.Run("a config that declares no auths at all", func(t *testing.T) {
		t.Parallel()

		// An accepted config, not a refused one: it carries nothing behavior-bearing, and the
		// agent holding no credentials is a fine answer.
		config := load(t, `{}`)

		if len(config.Hosts) != 0 || !config.Complete {
			t.Errorf("config = %+v, want an empty complete answer", *config)
		}
	})

	t.Run("a directory with no config.json", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()

		config, err := composeauth.Load(dir)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		// The directory is still what a child gets: the operator mounted it, and a config.json can
		// appear in it later without the agent having to be told twice.
		if config.Dir != dir || len(config.Hosts) != 0 || !config.Complete {
			t.Errorf("config = %+v, want an empty complete answer at %s", *config, dir)
		}
	})
}

func TestLoadStopsBeingAuthoritativeRatherThanDroppingAHostSilently(t *testing.T) {
	t.Parallel()

	// "https://" strips to an empty authority: it is not a host, and folding it onto Docker Hub
	// would bind a credential to a registry nobody configured.
	config := load(t, `{
	  "auths": {
	    "ghcr.io": {"auth": "`+secret+`"},
	    "https://": {"auth": "`+secret+`"}
	  }
	}`)

	if !slices.Equal(config.Hosts, []string{"ghcr.io"}) {
		t.Errorf("hosts = %v, want the one host that is a host", config.Hosts)
	}

	// Dropping it silently would understate what the agent holds while still reading as
	// authoritative, which is how a refresh gets denied for a registry the agent can reach.
	if config.Complete || config.IncompleteReason == "" {
		t.Errorf("complete = %v reason = %q, want an incomplete set with a reason",
			config.Complete, config.IncompleteReason)
	}

	if config.Holds("docker.io") {
		t.Error("an unparseable host key was folded onto Docker Hub")
	}
}

func TestLoadCapsWhatItAdvertisesWithoutCappingWhatItDecidesWith(t *testing.T) {
	t.Parallel()

	var builder strings.Builder

	builder.WriteString(`{"auths": {`)

	for idx := range composeauth.MaxHosts + 10 {
		if idx > 0 {
			builder.WriteString(",")
		}

		// Zero-padded so the sorted order is the numeric order, which is what makes "the last host
		// is past the cap" a fact rather than a hope.
		fmt.Fprintf(&builder, `"r%03d.example": {"auth": %q}`, idx, secret)
	}

	builder.WriteString("}}")

	config := load(t, builder.String())

	if len(config.Hosts) != composeauth.MaxHosts {
		t.Errorf("advertised %d hosts, want the cap of %d", len(config.Hosts), composeauth.MaxHosts)
	}

	if config.Complete ||
		!strings.Contains(config.IncompleteReason, strconv.Itoa(composeauth.MaxHosts)) {
		t.Errorf("complete = %v reason = %q, want an incomplete set naming the cap",
			config.Complete, config.IncompleteReason)
	}

	// The cap is about what fits in a report, not about what the agent holds: a host past it must
	// still be pulled for, or a report bound would silently become a refusal.
	beyond := fmt.Sprintf("r%03d.example", composeauth.MaxHosts+5)
	if !config.Holds(beyond) {
		t.Errorf(
			"Holds(%q) = false; the report cap decided a pull it has no business deciding",
			beyond,
		)
	}

	err := config.Permit(beyond, false)
	if err != nil {
		t.Errorf("Permit(%q) = %v, want it permitted", beyond, err)
	}
}

func TestPermitRequiresACredentialOnlyWhereOneIsNeeded(t *testing.T) {
	t.Parallel()

	config := load(t, `{"auths": {"ghcr.io": {"auth": "`+secret+`"}}}`)

	cases := []struct {
		name                string
		host                string
		anonymouslyResolved bool
		want                error
	}{
		{
			// The common case: a public image needs nothing, and requiring a credential would deny
			// Compose refresh to most of what people run.
			name:                "a registry the controller resolved anonymously",
			host:                "docker.io",
			anonymouslyResolved: true,
		},
		{
			name: "a registry the agent holds an inline credential for",
			host: "ghcr.io",
		},
		{
			name: "the same registry spelled differently",
			host: "https://ghcr.io/",
		},
		{
			name: "a registry the agent holds nothing for",
			host: "registry.example",
			want: composeauth.ErrNoCredential,
		},
		{
			// A blank host normalizes to Docker Hub, so answering it would answer about a registry
			// the caller never asked about.
			name: "a target whose registry was never determined",
			host: "  ",
			want: composeauth.ErrRefused,
		},
		{
			name: "a target whose registry is not a host",
			host: "https://",
			want: composeauth.ErrRefused,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := config.Permit(testCase.host, testCase.anonymouslyResolved)

			if testCase.want == nil {
				if err != nil {
					t.Fatalf("Permit(%q, %v) = %v, want it permitted",
						testCase.host, testCase.anonymouslyResolved, err)
				}

				return
			}

			if !errors.Is(err, testCase.want) {
				t.Fatalf("Permit(%q, %v) = %v, want %v",
					testCase.host, testCase.anonymouslyResolved, err, testCase.want)
			}
		})
	}
}

func TestPermitNamesTheRegistryAnOperatorHasToConfigure(t *testing.T) {
	t.Parallel()

	config := load(t, `{"auths": {}}`)

	err := config.Permit("https://index.docker.io/v1/", false)
	if !errors.Is(err, composeauth.ErrNoCredential) {
		t.Fatalf("err = %v, want a missing credential", err)
	}

	// Normalized, so the reason names one registry however the image spelled it.
	if !strings.Contains(err.Error(), "index.docker.io") {
		t.Errorf("reason %q does not name the registry", err)
	}
}

func TestRefusalsQuoteOperatorKeysWithoutLettingThemRunOn(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("k", 500)

	_, err := composeauth.Load(dirWith(t, `{"auths": {}, "`+long+"\\u0007"+`": 1}`))
	if !errors.Is(err, composeauth.ErrRefused) {
		t.Fatalf("err = %v, want a refusal", err)
	}

	// The refusal travels into a capability report, the database, and the API, so an
	// operator-controlled key must arrive bounded and printable.
	if strings.Contains(err.Error(), long) {
		t.Errorf("an unbounded key was quoted in full: %v", err)
	}

	for _, char := range err.Error() {
		if !unicode.IsPrint(char) && char != ' ' {
			t.Errorf("the refusal carries a control character: %q", err.Error())

			break
		}
	}
}

// load reads a config that is expected to be accepted.
func load(t *testing.T, config string) *composeauth.Config {
	t.Helper()

	loaded, err := composeauth.Load(dirWith(t, config))
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	return loaded
}

// dirWith writes a config.json into a fresh directory and returns the directory, which is what a
// DOCKER_CONFIG names.
func dirWith(t *testing.T, config string) string {
	t.Helper()

	dir := t.TempDir()

	err := os.WriteFile(filepath.Join(dir, composeauth.ConfigFileName), []byte(config), 0o600)
	if err != nil {
		t.Fatalf("write config: %v", err)
	}

	return dir
}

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

package composescan_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/leinardi/runhold/internal/composescan"
)

// dockerfilePath is where the pinned plugin actually comes from. The manifest names a version and a
// digest; this file is what installs one.
const dockerfilePath = "../../deployments/docker/agent-compose.Dockerfile"

// acceptFixtures exercise each `accept` key and say what reading it must produce: either a
// project-relative path the scan is expected to have proven, or an image it is expected to name.
var acceptFixtures = map[string]struct {
	compose   string
	wantPath  string
	wantImage string
	// wantExternal is what an external network or volume declaration must have produced. Networks
	// and volumes name no path and no image: what the scanner takes from them is which resources
	// Compose will not create, and what they are really called.
	wantExternal *externalWant
}{
	"topLevel.services": {compose: baseCompose, wantImage: "nginx:1.29"},
	"topLevel.configs": {
		compose:  baseCompose + "configs:\n  app:\n    file: web.env\n",
		wantPath: "web.env",
	},
	"topLevel.secrets": {
		compose:  baseCompose + "secrets:\n  app:\n    file: web.env\n",
		wantPath: "web.env",
	},
	"service.image":      {compose: baseCompose, wantImage: "nginx:1.29"},
	"service.env_file":   {compose: baseCompose + "    env_file: web.env\n", wantPath: "web.env"},
	"service.label_file": {compose: baseCompose + "    label_file: web.env\n", wantPath: "web.env"},
	"service.volumes": {
		compose:  baseCompose + "    volumes:\n      - ./web.env:/etc/app.env\n",
		wantPath: "web.env",
	},
	"topLevel.networks": {
		compose: baseCompose + "networks:\n  shared:\n    external: true\n    name: proxy\n",
		wantExternal: &externalWant{
			kind: "network", key: "shared", name: "proxy",
		},
	},
	"topLevel.volumes": {
		compose: baseCompose + "volumes:\n  data:\n    external: true\n",
		// No `name:` override, so the key is the name — which is what Compose itself looks for.
		wantExternal: &externalWant{kind: "volume", key: "data", name: "data"},
	},
}

// externalWant is one expected external declaration: which kind, the model key the project uses,
// and the real Docker name that key resolves to.
type externalWant struct {
	kind string
	key  string
	name string
}

// denyFixtures exercise each `deny` key: its presence alone must refuse the project.
var denyFixtures = map[string]string{
	"topLevel.include": "include:\n  - other.yaml\n" + baseCompose,
	"service.extends":  baseCompose + "    extends:\n      file: other.yaml\n      service: base\n",
	"service.build":    baseCompose + "    build:\n      context: .\n",
	"service.provider": "services:\n  db:\n    provider:\n      type: awesomecloud\n",
	"topLevel.models":  "models:\n  llm:\n    model: ai/smollm2\n" + baseCompose,
	"topLevel.jobs": "jobs:\n  migrate:\n    image: busybox:1.37\n    triggers:\n      manual: true\n" +
		baseCompose,
	"service.models": baseCompose + "    models:\n      - llm\n",
	"service.pre_start": baseCompose +
		"    pre_start:\n      - image: busybox:1.37\n        command: [\"true\"]\n",
}

// schemaPath is the checked-in key list of the pinned plugin's schema — the other half of the
// classification contract, which the manifest is diffed against.
const schemaPath = "testdata/plugin-schema-v5.6.0.yaml"

// TestManifestClassifiesEveryKeyOfThePinnedSchema is the test that makes "every other key is
// inert" an assertion rather than an assumption.
//
// Without it the manifest only ever grows by hand, and a key nobody thought about is silently
// treated as inert — which is exactly how `models:` would have got in: it is a second image source
// that neither the deny set nor the image-backed-mount check would have caught, and no test that
// only reads the scanner's own switches could notice it was missing.
func TestManifestClassifiesEveryKeyOfThePinnedSchema(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read %s: %v", schemaPath, err)
	}

	var schema struct {
		TopLevel []string `yaml:"topLevel"`
		Service  []string `yaml:"service"`
	}

	err = yaml.Unmarshal(data, &schema)
	if err != nil {
		t.Fatalf("parse %s: %v", schemaPath, err)
	}

	manifest := loadManifest(t)

	for scope, keys := range map[string][]string{
		"topLevel": schema.TopLevel,
		"service":  schema.Service,
	} {
		classified := manifest.TopLevel
		if scope == "service" {
			classified = manifest.Service
		}

		for _, key := range keys {
			if _, known := classified[key]; !known {
				t.Errorf("the pinned plugin has %s key %q, which the manifest does not classify; "+
					"it would be treated as inert without anyone having decided that", scope, key)
			}
		}

		// The other direction too: a manifest entry for a key the plugin does not have is a stale
		// classification, and stale entries are how a reader comes to trust a list that is wrong.
		for key := range classified {
			if !slices.Contains(keys, key) {
				t.Errorf("the manifest classifies %s key %q, which %s does not list",
					scope, key, schemaPath)
			}
		}
	}
}

func TestManifestClassifiesEveryKeyTheScannerActsOn(t *testing.T) {
	t.Parallel()

	manifest := loadManifest(t)

	// Read the scanner's own switch statements rather than a second hand-written list: adding a
	// `case "foo":` without classifying it is exactly the drift this test exists to catch, and a
	// duplicated list would drift alongside it.
	for scope, function := range map[string]string{
		"topLevel": "inspectTopLevel",
		"service":  "inspectService",
	} {
		classified := manifest.TopLevel
		if scope == "service" {
			classified = manifest.Service
		}

		for _, key := range switchCaseKeys(t, function) {
			class, known := classified[key]
			if !known {
				t.Errorf("the scanner acts on %s key %q, which the manifest does not classify",
					scope, key)

				continue
			}

			if class == composescan.ClassInert {
				t.Errorf("the scanner acts on %s key %q, so classifying it inert is false",
					scope, key)
			}
		}
	}
}

func TestManifestAcceptKeysAreActuallyRead(t *testing.T) {
	t.Parallel()

	// The other direction: a key classified `accept` that the scanner does not read would claim
	// coverage the project never gets.
	for scope, keys := range manifestScopes(t) {
		for key, class := range keys {
			if class != composescan.ClassAccept {
				continue
			}

			name := scope + "." + key

			fixture, ok := acceptFixtures[name]
			if !ok {
				t.Errorf("%s is classified accept but no fixture proves the scanner reads it", name)

				continue
			}

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				project := newProject(t, map[string]string{
					"compose.yaml": fixture.compose,
					"web.env":      "TZ=UTC\n",
				})

				result := mustScan(t, project)

				if fixture.wantPath != "" {
					wantPaths(t, project, result, "compose.yaml", fixture.wantPath)
				}

				if fixture.wantImage != "" && result.Images["web"] != fixture.wantImage {
					t.Errorf("image = %q, want %q", result.Images["web"], fixture.wantImage)
				}

				if fixture.wantExternal != nil {
					wantExternal(t, result, fixture.wantExternal)
				}
			})
		}
	}
}

// wantExternal asserts one external declaration reached the result under the right kind.
func wantExternal(t *testing.T, result *composescan.Result, want *externalWant) {
	t.Helper()

	declared := result.ExternalNetworks
	if want.kind == "volume" {
		declared = result.ExternalVolumes
	}

	got, ok := declared[want.key]
	if !ok {
		t.Fatalf("external %s %q was not recorded (%v)", want.kind, want.key, declared)
	}

	if got != want.name {
		t.Errorf("external %s %q resolves to %q, want %q", want.kind, want.key, got, want.name)
	}
}

func TestManifestDenyKeysAreActuallyRefused(t *testing.T) {
	t.Parallel()

	for scope, keys := range manifestScopes(t) {
		for key, class := range keys {
			if class != composescan.ClassDeny {
				continue
			}

			name := scope + "." + key

			compose, ok := denyFixtures[name]
			if !ok {
				t.Errorf("%s is classified deny but no fixture proves the scanner refuses it", name)

				continue
			}

			t.Run(name, func(t *testing.T) {
				t.Parallel()

				project := newProject(t, map[string]string{
					"compose.yaml": compose,
					"other.yaml":   baseCompose,
				})

				wantRefusal(t, project, "")
			})
		}
	}
}

// TestManifestInertKeysAreIgnoredEvenWhenTheyLookLikePaths gives every inert key a value that
// would be read as a path if the scanner read that key at all, and asserts nothing changes.
//
// This proves what a test can prove: that the scanner ignores the key. It does not prove the other
// half of the inert claim — that Compose gives the key no path- or image-bearing meaning — which is
// a reading of the pinned plugin's schema recorded in the manifest for a human to re-check.
func TestManifestInertKeysAreIgnoredEvenWhenTheyLookLikePaths(t *testing.T) {
	t.Parallel()

	for scope, keys := range manifestScopes(t) {
		for key, class := range keys {
			if class != composescan.ClassInert {
				continue
			}

			t.Run(scope+"."+key, func(t *testing.T) {
				t.Parallel()

				compose := baseCompose + "    " + key + ": ./probe.env\n"
				if scope == "topLevel" {
					compose = baseCompose + key + ": ./probe.env\n"
				}

				project := newProject(t, map[string]string{
					"compose.yaml": compose,
					"probe.env":    "TZ=UTC\n",
				})

				result := mustScan(t, project)

				// Only the compose file itself: the probe path must not have been picked up, and no
				// second image may have appeared from a key nobody reads.
				wantPaths(t, project, result, "compose.yaml")

				if len(result.Images) != 1 || result.Images["web"] != "nginx:1.29" {
					t.Errorf("images = %v, want only web's own image", result.Images)
				}
			})
		}
	}
}

func TestManifestPinsThePluginTheDockerfileInstalls(t *testing.T) {
	t.Parallel()

	manifest := loadManifest(t)

	dockerfile, err := os.ReadFile(dockerfilePath)
	if err != nil {
		t.Fatalf("read %s: %v", dockerfilePath, err)
	}

	// A plugin bump changes this line, and this test is what makes the bump fail until every key of
	// the new schema has been re-classified in the manifest.
	pin := regexp.MustCompile(`(?m)^FROM\s+(\S+?):(\S+?)@(sha256:[0-9a-f]{64})\s`)

	var found bool

	for _, match := range pin.FindAllStringSubmatch(string(dockerfile), -1) {
		if match[1] != manifest.Plugin.Image {
			continue
		}

		found = true

		if match[2] != manifest.Plugin.Version {
			t.Errorf("the Dockerfile installs %s %s, the manifest classifies %s",
				match[1], match[2], manifest.Plugin.Version)
		}

		if match[3] != manifest.Plugin.Digest {
			t.Errorf("the Dockerfile installs %s@%s, the manifest classifies %s",
				match[1], match[3], manifest.Plugin.Digest)
		}
	}

	if !found {
		t.Errorf("%s installs no image named %q; the manifest classifies a plugin nothing ships",
			dockerfilePath, manifest.Plugin.Image)
	}
}

func TestParseManifestRejectsAClassItCannotAct(t *testing.T) {
	t.Parallel()

	// A typo'd class is worse than a missing key: the key looks classified, and every behavior
	// test above skips it because it matches neither accept, deny, nor inert.
	_, err := composescan.ParseManifest([]byte(
		"plugin:\n  version: v2.40.0\ntopLevel:\n  services: acccept\n"))
	if !errors.Is(err, composescan.ErrManifest) {
		t.Fatalf("ParseManifest = %v, want a manifest error", err)
	}

	if !strings.Contains(err.Error(), "acccept") {
		t.Errorf("error %q does not name the class it could not act on", err)
	}

	_, err = composescan.ParseManifest([]byte("plugin:\n  version: [not, a, string]\n"))
	if err == nil {
		t.Error("ParseManifest accepted a manifest that is not one")
	}
}

// TestShippedManifestIsWellFormed asserts the file this binary embeds, as opposed to
// TestParseManifestRejectsAClassItCannotAct, which asserts what happens to one that is not.
func TestShippedManifestIsWellFormed(t *testing.T) {
	t.Parallel()

	manifest := loadManifest(t)

	for scope, keys := range manifestScopes(t) {
		for key, class := range keys {
			if !slices.Contains(
				[]composescan.Class{
					composescan.ClassAccept, composescan.ClassDeny, composescan.ClassInert,
				},
				class,
			) {
				t.Errorf("%s.%s has class %q", scope, key, class)
			}
		}
	}

	if manifest.Plugin.Digest == "" {
		t.Error("the manifest names no plugin digest, so it classifies no particular build")
	}
}

func loadManifest(t *testing.T) *composescan.Manifest {
	t.Helper()

	manifest, err := composescan.LoadManifest()
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	return manifest
}

func manifestScopes(t *testing.T) map[string]map[string]composescan.Class {
	t.Helper()

	manifest := loadManifest(t)

	return map[string]map[string]composescan.Class{
		"topLevel": manifest.TopLevel,
		"service":  manifest.Service,
	}
}

// switchCaseKeys returns every string literal a switch in the named function branches on.
func switchCaseKeys(t *testing.T, function string) []string {
	t.Helper()

	const source = "yamlwalk.go"

	file, err := parser.ParseFile(token.NewFileSet(), source, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", source, err)
	}

	var keys []string

	ast.Inspect(file, func(node ast.Node) bool {
		decl, ok := node.(*ast.FuncDecl)
		if !ok || decl.Name.Name != function {
			return true
		}

		ast.Inspect(decl, func(inner ast.Node) bool {
			clause, ok := inner.(*ast.CaseClause)
			if !ok {
				return true
			}

			for _, expr := range clause.List {
				literal, ok := expr.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					continue
				}

				value, err := strconv.Unquote(literal.Value)
				if err == nil {
					keys = append(keys, value)
				}
			}

			return true
		})

		return false
	})

	if len(keys) == 0 {
		t.Fatalf("%s has no switch cases in %s; this test is no longer reading the scanner",
			function, source)
	}

	return keys
}

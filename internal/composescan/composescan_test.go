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
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composescan"
)

// baseCompose is the smallest project this scanner accepts: one service, one image, nothing else.
const baseCompose = `services:
  web:
    image: nginx:1.29
`

func TestScanCollectsTheConfiguredFilesThemselves(t *testing.T) {
	t.Parallel()

	project := newProject(t, map[string]string{
		"compose.yaml": baseCompose,
		".env":         "TZ=UTC\n",
	})
	project.EnvFiles = []string{".env"}

	result := mustScan(t, project)

	// The configured files are paths the daemon reads too, so they are proven like any other. An
	// agent that proved only what it discovered would leave its own inputs unproven.
	wantPaths(t, project, result, "compose.yaml", ".env")

	if got := result.Images["web"]; got != "nginx:1.29" {
		t.Errorf("web image = %q, want nginx:1.29", got)
	}
}

func TestScanReadsEveryAcceptedPathForm(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		service string
		top     string
		want    string
	}{
		{
			name:    "env_file as a string",
			service: "    env_file: web.env\n",
			want:    "web.env",
		},
		{
			name:    "env_file as a list",
			service: "    env_file:\n      - web.env\n",
			want:    "web.env",
		},
		{
			// The {path, required} form: `required: false` says Compose tolerates the file being
			// absent, which says nothing about whether the agent and the daemon agree on where it is.
			name:    "env_file as path/required mappings",
			service: "    env_file:\n      - path: web.env\n        required: false\n",
			want:    "web.env",
		},
		{
			name:    "label_file as a string",
			service: "    label_file: web.env\n",
			want:    "web.env",
		},
		{
			name:    "label_file as a list",
			service: "    label_file:\n      - web.env\n",
			want:    "web.env",
		},
		{
			name:    "short syntax bind mount",
			service: "    volumes:\n      - ./web.env:/etc/app.env:ro\n",
			want:    "web.env",
		},
		{
			name:    "long syntax bind mount",
			service: "    volumes:\n      - type: bind\n        source: web.env\n        target: /etc/app.env\n",
			want:    "web.env",
		},
		{
			// `type` is optional and Compose infers it from the source. Inferring it the same way
			// here is the difference between proving this path and silently skipping it.
			name:    "long syntax mount with the type left out",
			service: "    volumes:\n      - source: ./web.env\n        target: /etc/app.env\n",
			want:    "web.env",
		},
		{
			name: "file-backed top level config",
			top:  "configs:\n  app:\n    file: web.env\n",
			want: "web.env",
		},
		{
			name: "file-backed top level secret",
			top:  "secrets:\n  app:\n    file: web.env\n",
			want: "web.env",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, map[string]string{
				"compose.yaml": baseCompose + testCase.service + testCase.top,
				"web.env":      "TZ=UTC\n",
			})

			result := mustScan(t, project)

			wantPaths(t, project, result, "compose.yaml", testCase.want)
		})
	}
}

func TestScanRefusesShapesItCannotFollow(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		compose  string
		contains string
	}{
		{
			name:     "include names files this scanner never reads",
			compose:  "include:\n  - other.yaml\n" + baseCompose,
			contains: "`include:`",
		},
		{
			name:     "extends names a service defined elsewhere",
			compose:  baseCompose + "    extends:\n      file: other.yaml\n      service: base\n",
			contains: "`extends:`",
		},
		{
			// --no-build stops a build context being used; its presence still means the project's
			// source model contains one this scanner does not follow.
			name:     "build declares a context",
			compose:  baseCompose + "    build:\n      context: .\n",
			contains: "`build:`",
		},
		{
			name:     "a provider service is materialized by an external binary",
			compose:  "services:\n  db:\n    provider:\n      type: awesomecloud\n",
			contains: "provider-backed",
		},
		{
			// The one that would otherwise pass every gate: `--pull always` refreshes all of a
			// service's image sources, so this mount's content would change while the dispatch
			// binding, the credential check and the postcondition all reasoned about Config.Image.
			name: "an image-backed mount introduces a second image",
			compose: baseCompose +
				"    volumes:\n      - type: image\n        source: registry.example/data:1\n" +
				"        target: /data\n",
			contains: "mounts an image",
		},
		{
			name:     "a service with no image resolves to nothing to refresh",
			compose:  "services:\n  web:\n    container_name: web\n",
			contains: "names no image",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, map[string]string{
				"compose.yaml": testCase.compose,
				"other.yaml":   baseCompose,
			})

			wantRefusal(t, project, testCase.contains)
		})
	}
}

func TestScanRefusesAmbiguousYAML(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		compose  string
		contains string
	}{
		{
			// Refused anywhere in the document, not only in path positions: partial rejection cannot
			// bound how much an alias expands to.
			name:     "an anchor in a position the scanner never reads",
			compose:  "x-shared: &shared\n  restart: always\n" + baseCompose,
			contains: "anchors",
		},
		{
			name:     "an alias",
			compose:  "x-shared: &shared\n  restart: always\nservices:\n  web:\n    image: nginx:1.29\n    <<: *shared\n",
			contains: "anchors",
		},
		{
			name:     "a merge key",
			compose:  "services:\n  web:\n    image: nginx:1.29\n    <<:\n      restart: always\n",
			contains: "merge keys",
		},
		{
			// Whichever value wins, the scanner would be guessing about the file the daemon reads.
			name:     "a duplicate mapping key",
			compose:  "services:\n  web:\n    image: nginx:1.29\n    env_file: a.env\n    env_file: b.env\n",
			contains: "duplicate mapping key",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, map[string]string{
				"compose.yaml": testCase.compose,
				"a.env":        "",
				"b.env":        "",
			})

			wantRefusal(t, project, testCase.contains)
		})
	}
}

func TestScanEnforcesTheOnePathRootPolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// setup builds whatever the case needs outside the project and returns the env_file value
		// the compose file will carry.
		setup    func(t *testing.T, root, work string) string
		contains string
	}{
		{
			// No "canonicalize it and check whether it escapes" branch exists for absolute paths;
			// they are refused outright.
			name: "an absolute path",
			setup: func(t *testing.T, root, _ string) string {
				t.Helper()

				return escapedFile(t, root)
			},
			contains: "is absolute",
		},
		{
			name: "a relative path that climbs out",
			setup: func(t *testing.T, root, _ string) string {
				t.Helper()
				escapedFile(t, root)

				return "../outside/escaped.env"
			},
			contains: "outside working_dir",
		},
		{
			// The reason canonicalization happens before the containment check: this path never
			// mentions the directory it lands in.
			name: "a symlink that resolves out",
			setup: func(t *testing.T, root, work string) string {
				t.Helper()

				err := os.Symlink(escapedFile(t, root), filepath.Join(work, "link.env"))
				if err != nil {
					t.Fatalf("symlink: %v", err)
				}

				return "link.env"
			},
			contains: "outside working_dir",
		},
		{
			// `~` expands against whoever runs Compose, which the agent and the operator need not
			// share.
			name: "a home-relative path",
			setup: func(t *testing.T, _, _ string) string {
				t.Helper()

				return "~/escaped.env"
			},
			contains: "home-relative",
		},
		{
			name: "a path that does not exist",
			setup: func(t *testing.T, _, _ string) string {
				t.Helper()

				return "absent.env"
			},
			contains: "cannot be resolved",
		},
		{
			// Rendering the project is exactly what this scanner refuses to do, so a path it cannot
			// read literally is a path it cannot prove.
			name: "an interpolated path",
			setup: func(t *testing.T, _, _ string) string {
				t.Helper()

				return "${CONFIG_DIR}/web.env"
			},
			contains: "interpolated",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			// The project sits one level down so that a case has somewhere outside it to escape to.
			root := t.TempDir()
			work := filepath.Join(root, "work")
			mustMkdir(t, work)
			mustWrite(t, filepath.Join(work, "web.env"), "TZ=UTC\n")

			value := testCase.setup(t, root, work)

			mustWrite(t, filepath.Join(work, "compose.yaml"),
				baseCompose+"    env_file: "+quoted(value)+"\n")

			wantRefusal(t,
				composescan.Project{WorkingDir: work, ConfigFiles: []string{"compose.yaml"}},
				testCase.contains)
		})
	}
}

// escapedFile creates a readable file outside the project and returns its absolute path. Readable
// on purpose: a refusal must come from where the path lands, not from the file being missing.
func escapedFile(t *testing.T, root string) string {
	t.Helper()

	outside := filepath.Join(root, "outside")
	mustMkdir(t, outside)

	path := filepath.Join(outside, "escaped.env")
	mustWrite(t, path, "TZ=UTC\n")

	return path
}

func TestScanRefusesADirectoryEscapeThroughASymlinkedWorkingDir(t *testing.T) {
	t.Parallel()

	// working_dir itself is canonicalized before anything is measured against it. Without that, a
	// project reached through a symlinked root would compare resolved paths against an unresolved
	// prefix and every path would look like an escape.
	root := t.TempDir()
	actual := filepath.Join(root, "real")
	mustMkdir(t, actual)
	mustWrite(t, filepath.Join(actual, "compose.yaml"), baseCompose+"    env_file: web.env\n")
	mustWrite(t, filepath.Join(actual, "web.env"), "TZ=UTC\n")

	link := filepath.Join(root, "link")

	err := os.Symlink(actual, link)
	if err != nil {
		t.Fatalf("symlink: %v", err)
	}

	result, err := composescan.Scan(t.Context(),
		composescan.Project{WorkingDir: link, ConfigFiles: []string{"compose.yaml"}},
		composescan.DefaultLimits())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	if len(result.Paths) != 2 {
		t.Fatalf("paths = %v, want the compose file and the env file", result.Paths)
	}

	for _, path := range result.Paths {
		if !strings.HasPrefix(path, mustResolve(t, actual)) {
			t.Errorf("path %q was not canonicalized beneath the real working_dir", path)
		}
	}
}

func TestEveryAcceptedServiceResolvesToExactlyOneImage(t *testing.T) {
	t.Parallel()

	// The invariant the rest of the Compose refresh design rests on. Every downstream step — the
	// dispatch binding, the registry credential check, the audit record, the postcondition — names
	// one image per service. If a future Compose version adds another way to name one, this fails
	// rather than the guarantee quietly weakening.
	cases := []struct {
		name   string
		files  map[string]string
		config []string
	}{
		{
			name: "one file",
			files: map[string]string{
				"compose.yaml": `services:
  web:
    image: nginx:1.29
  api:
    image: registry.example/api@sha256:` + strings.Repeat("a", 64) + `
  worker:
    image: registry.example/worker:2
    volumes:
      - ./web.env:/etc/app.env
`,
				"web.env": "TZ=UTC\n",
			},
		},
		{
			// The project shape the plan documents. The invariant is a property of the merged
			// project: an override that redeclares a service without naming an image again has not
			// created a second service, and has not left the first one imageless.
			name: "a base file and an override",
			files: map[string]string{
				"compose.yaml": "services:\n  web:\n    image: nginx:1.29\n",
				"compose.prod.yaml": "services:\n  web:\n    environment:\n      TZ: UTC\n" +
					"  api:\n    image: registry.example/api:3\n",
			},
			config: []string{"compose.yaml", "compose.prod.yaml"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, testCase.files)
			if testCase.config != nil {
				project.ConfigFiles = testCase.config
			}

			result := mustScan(t, project)

			if len(result.Services) != len(result.Images) {
				t.Fatalf("%d services resolved to %d images: %v vs %v",
					len(result.Services), len(result.Images), result.Services, result.Images)
			}

			for _, service := range result.Services {
				if result.Images[service] == "" {
					t.Errorf("service %q resolved to no image", service)
				}
			}
		})
	}
}

func TestScanTreatsAServiceRedeclaredByAnOverrideAsOneService(t *testing.T) {
	t.Parallel()

	// The plan's own project shape is two files, and an override routinely redeclares a service to
	// change its environment without naming an image again. Counting that as a second service
	// would break the one-image-per-service invariant on the ordinary project, and requiring the
	// override to name an image would refuse a project Compose considers perfectly valid.
	project := newProject(t, map[string]string{
		"compose.yaml": `services:
  web:
    image: nginx:1.29
  api:
    image: registry.example/api:3
`,
		"compose.prod.yaml": `services:
  web:
    environment:
      TZ: UTC
  api:
    image: registry.example/api:4
`,
	})
	project.ConfigFiles = []string{"compose.yaml", "compose.prod.yaml"}

	result := mustScan(t, project)

	if !slices.Equal(result.Services, []string{"api", "web"}) {
		t.Errorf("services = %v, want each named once", result.Services)
	}

	if len(result.Services) != len(result.Images) {
		t.Errorf("%d services resolved to %d images: %v vs %v",
			len(result.Services), len(result.Images), result.Services, result.Images)
	}

	// Later file wins, which is Compose's own override order.
	if result.Images["api"] != "registry.example/api:4" {
		t.Errorf("api image = %q, want the override's", result.Images["api"])
	}
}

func TestScanProvesAnOptionalEnvFileOnlyWhenItIsThere(t *testing.T) {
	t.Parallel()

	optional := func(name string) string {
		return baseCompose + "    env_file:\n      - path: " + name + "\n        required: false\n"
	}

	t.Run("absent", func(t *testing.T) {
		t.Parallel()

		// Compose carries on without it, so nothing reads it and there is nothing to prove.
		// Refusing here would make a project Compose considers valid permanently unrefreshable.
		project := newProject(t, map[string]string{"compose.yaml": optional("absent.env")})

		wantPaths(t, project, mustScan(t, project), "compose.yaml")
	})

	t.Run("present", func(t *testing.T) {
		t.Parallel()

		// Present, it is read, and where it resolves matters exactly as much as for a required one.
		project := newProject(t, map[string]string{
			"compose.yaml": optional("web.env"),
			"web.env":      "TZ=UTC\n",
		})

		wantPaths(t, project, mustScan(t, project), "compose.yaml", "web.env")
	})

	t.Run("present but outside the project", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		work := filepath.Join(root, "work")
		mustMkdir(t, work)
		escapedFile(t, root)
		mustWrite(t, filepath.Join(work, "compose.yaml"), optional("../outside/escaped.env"))

		wantRefusal(t,
			composescan.Project{WorkingDir: work, ConfigFiles: []string{"compose.yaml"}},
			"outside working_dir")
	})
}

// TestScanReadsBooleansAsYAMLDoes: the written spelling is not the value.
//
// yaml.v3 resolves `true`, `True` and `TRUE` all to !!bool while keeping whichever was written, and
// compose-go decodes the same file with the same library — so a raw text compare against "true"
// would agree with Compose for one spelling of three. The consequence is not cosmetic: an
// `external: True` network read as Compose-managed makes the refresh's existence gate demand a
// Compose label on a resource Compose never creates or labels, refusing the project permanently
// with a reason that is untrue.
func TestScanReadsBooleansAsYAMLDoes(t *testing.T) {
	t.Parallel()

	for _, spelling := range []string{"true", "True", "TRUE"} {
		t.Run("external "+spelling, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, map[string]string{
				"compose.yaml": baseCompose +
					"networks:\n  shared:\n    external: " + spelling + "\n",
			})

			result := mustScan(t, project)

			if result.ExternalNetworks["shared"] != "shared" {
				t.Errorf("external networks = %v, want the declaration recorded",
					result.ExternalNetworks)
			}
		})
	}

	for _, spelling := range []string{"false", "False", "FALSE"} {
		t.Run("required "+spelling, func(t *testing.T) {
			t.Parallel()

			// Compose carries on without the file, so an absent one must not refuse the project.
			project := newProject(t, map[string]string{
				"compose.yaml": baseCompose +
					"    env_file:\n      - path: absent.env\n        required: " + spelling + "\n",
			})

			wantPaths(t, project, mustScan(t, project), "compose.yaml")
		})
	}

	t.Run("a value that is not a boolean at all", func(t *testing.T) {
		t.Parallel()

		project := newProject(t, map[string]string{
			"compose.yaml": baseCompose + "networks:\n  shared:\n    external: yes-please\n",
		})

		wantRefusal(t, project, "does not accept")
	})
}

func TestScanReportsACallerGoingAwayAsInterruptedRatherThanRefused(t *testing.T) {
	t.Parallel()

	// A refusal is documented as permanent — the caller records it as the project's reason for
	// being unrefreshable and stops asking. An agent shutting down mid-scan is not that.
	project := newProject(t, map[string]string{"compose.yaml": baseCompose})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := composescan.Scan(ctx, project, composescan.DefaultLimits())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Scan = %v, want the cancellation", err)
	}

	if errors.Is(err, composescan.ErrRefused) {
		t.Errorf("a canceled scan was reported as a refusal (%v), which the caller records as "+
			"permanent", err)
	}
}

func TestDefaultLimitsAreTheOnesTheMilestoneFixed(t *testing.T) {
	t.Parallel()

	limits := composescan.DefaultLimits()

	checks := []struct {
		name string
		got  int64
		want int64
	}{
		{"MaxFiles", int64(limits.MaxFiles), 16},
		{"MaxBytesPerFile", limits.MaxBytesPerFile, 1 << 20},
		{"MaxBytesAggregate", limits.MaxBytesAggregate, 4 << 20},
		{"MaxDepth", int64(limits.MaxDepth), 32},
		{"MaxNodesPerFile", int64(limits.MaxNodesPerFile), 20_000},
		{"MaxNodesAggregate", int64(limits.MaxNodesAggregate), 100_000},
		{"MaxPaths", int64(limits.MaxPaths), 256},
		{"MaxPathBytes", int64(limits.MaxPathBytes), 4096},
		{"Deadline", int64(limits.Deadline), int64(2 * time.Second)},
	}

	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s = %d, want %d", check.name, check.got, check.want)
		}
	}
}

// TestEveryLimitRefusesAtItsBoundary walks each limit down until the scan refuses.
//
// The boundary is found rather than hardcoded: asserting "a 1 MiB file is refused" would only prove
// the scanner refuses something, not that it accepts everything below the line. Each case finds the
// smallest limit that still passes and then asserts one less refuses — which is the same statement
// as "the limit is inclusive and it is enforced", for whatever the fixture's real size happens to be.
func TestEveryLimitRefusesAtItsBoundary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		files  map[string]string
		config []string
		search int
		set    func(limits *composescan.Limits, value int)
	}{
		{
			name: "config files scanned",
			files: map[string]string{
				"compose.yaml":  baseCompose,
				"compose.2yaml": baseCompose,
			},
			config: []string{"compose.yaml", "compose.2yaml"},
			search: 4,
			set:    func(l *composescan.Limits, v int) { l.MaxFiles = v },
		},
		{
			name:   "bytes per file",
			files:  map[string]string{"compose.yaml": baseCompose},
			search: 512,
			set:    func(l *composescan.Limits, v int) { l.MaxBytesPerFile = int64(v) },
		},
		{
			name: "bytes aggregate",
			files: map[string]string{
				"compose.yaml":  baseCompose,
				"compose.2yaml": baseCompose,
			},
			config: []string{"compose.yaml", "compose.2yaml"},
			search: 512,
			set:    func(l *composescan.Limits, v int) { l.MaxBytesAggregate = int64(v) },
		},
		{
			name:   "YAML nesting depth",
			files:  map[string]string{"compose.yaml": baseCompose},
			search: 32,
			set:    func(l *composescan.Limits, v int) { l.MaxDepth = v },
		},
		{
			name:   "YAML nodes per file",
			files:  map[string]string{"compose.yaml": baseCompose},
			search: 64,
			set:    func(l *composescan.Limits, v int) { l.MaxNodesPerFile = v },
		},
		{
			name: "YAML nodes aggregate",
			files: map[string]string{
				"compose.yaml":  baseCompose,
				"compose.2yaml": baseCompose,
			},
			config: []string{"compose.yaml", "compose.2yaml"},
			search: 64,
			set:    func(l *composescan.Limits, v int) { l.MaxNodesAggregate = v },
		},
		{
			name: "discovered paths",
			files: map[string]string{
				"compose.yaml": baseCompose + "    env_file:\n      - a.env\n      - b.env\n",
				"a.env":        "",
				"b.env":        "",
			},
			search: 8,
			set:    func(l *composescan.Limits, v int) { l.MaxPaths = v },
		},
		{
			name: "bytes per path",
			files: map[string]string{
				"compose.yaml": baseCompose + "    env_file: web.env\n",
				"web.env":      "",
			},
			search: 32,
			set:    func(l *composescan.Limits, v int) { l.MaxPathBytes = v },
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			project := newProject(t, testCase.files)
			if testCase.config != nil {
				project.ConfigFiles = testCase.config
			}

			boundary := smallestPassingLimit(t, project, testCase.search, testCase.set)

			limits := composescan.DefaultLimits()
			testCase.set(&limits, boundary-1)

			_, err := composescan.Scan(t.Context(), project, limits)
			if !errors.Is(err, composescan.ErrRefused) {
				t.Fatalf("a limit of %d (one below the passing %d) gave %v, want a refusal",
					boundary-1, boundary, err)
			}
		})
	}
}

func TestScanRefusesWhenItRunsOutOfTime(t *testing.T) {
	t.Parallel()

	project := newProject(t, map[string]string{"compose.yaml": baseCompose})

	limits := composescan.DefaultLimits()
	limits.Deadline = time.Nanosecond

	_, err := composescan.Scan(t.Context(), project, limits)
	if !errors.Is(err, composescan.ErrRefused) {
		t.Fatalf("Scan with an expired deadline = %v, want a refusal", err)
	}

	if !strings.Contains(err.Error(), "deadline") {
		t.Errorf("refusal %q does not say the deadline was the reason", err)
	}
}

// smallestPassingLimit returns the lowest value of one limit at which the project still scans.
func smallestPassingLimit(
	t *testing.T,
	project composescan.Project,
	search int,
	set func(limits *composescan.Limits, value int),
) int {
	t.Helper()

	for value := 1; value <= search; value++ {
		limits := composescan.DefaultLimits()
		set(&limits, value)

		_, err := composescan.Scan(t.Context(), project, limits)
		if err == nil {
			if value == 1 {
				t.Fatalf(
					"the fixture passes at a limit of 1, so there is no boundary below it to test",
				)
			}

			return value
		}

		if !errors.Is(err, composescan.ErrRefused) {
			t.Fatalf("Scan at a limit of %d failed for an unrelated reason: %v", value, err)
		}
	}

	t.Fatalf("the fixture never passed, up to a limit of %d", search)

	return 0
}

func newProject(t *testing.T, files map[string]string) composescan.Project {
	t.Helper()

	dir := t.TempDir()

	for name, content := range files {
		mustWrite(t, filepath.Join(dir, name), content)
	}

	return composescan.Project{WorkingDir: dir, ConfigFiles: []string{"compose.yaml"}}
}

func mustScan(t *testing.T, project composescan.Project) *composescan.Result {
	t.Helper()

	result, err := composescan.Scan(t.Context(), project, composescan.DefaultLimits())
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	return result
}

func wantRefusal(t *testing.T, project composescan.Project, contains string) {
	t.Helper()

	_, err := composescan.Scan(t.Context(), project, composescan.DefaultLimits())
	if !errors.Is(err, composescan.ErrRefused) {
		t.Fatalf("Scan = %v, want a refusal", err)
	}

	// A refusal quotes the path it refused, and t.TempDir() builds that path out of the test's own
	// name — so a case named "a home-relative path" would match a message that only mentioned its
	// own directory. Redact the project root before asserting on the wording.
	message := err.Error()
	for _, dir := range []string{project.WorkingDir, filepath.Dir(project.WorkingDir)} {
		message = strings.ReplaceAll(message, dir, "<project>")
	}

	if !strings.Contains(message, contains) {
		t.Errorf("refusal %q does not mention %q, so an operator is not told what to change",
			message, contains)
	}
}

// wantPaths asserts the scan found exactly these project-relative paths.
func wantPaths(
	t *testing.T,
	project composescan.Project,
	result *composescan.Result,
	want ...string,
) {
	t.Helper()

	root := mustResolve(t, project.WorkingDir)

	got := make([]string, 0, len(result.Paths))

	for _, path := range result.Paths {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("path %q is not beneath %q", path, root)
		}

		got = append(got, rel)
	}

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("paths = %v, want %v", got, want)
	}
}

func mustResolve(t *testing.T, path string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %q: %v", path, err)
	}

	return resolved
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()

	err := os.MkdirAll(path, 0o750)
	if err != nil {
		t.Fatalf("mkdir %q: %v", path, err)
	}
}

// quoted keeps a fixture value that YAML would otherwise reinterpret — `${…}`, a leading `~` — as
// the literal string the scanner is meant to see.
func quoted(value string) string {
	return `"` + value + `"`
}

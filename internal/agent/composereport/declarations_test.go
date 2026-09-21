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

package composereport_test

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// listingCLI answers each name-list subcommand with what a project of that shape declares, and
// records the argv it was invoked with.
func listingCLI(recorded *[][]string) func(context.Context, string, ...string) ([]byte, error) {
	return func(_ context.Context, _ string, args ...string) ([]byte, error) {
		*recorded = append(*recorded, args)

		switch args[len(args)-1] {
		case "--services":
			return []byte("web\napi\n"), nil
		case "--networks":
			return []byte("default\nbackend\n"), nil
		case "--volumes":
			return []byte("data\n"), nil
		default:
			return []byte("2.40.0\n"), nil
		}
	}
}

func TestDeclarationsReportsWhatEachProjectDeclares(t *testing.T) {
	t.Parallel()

	var recorded [][]string

	_, projects := workingProject(t)

	snapshot := declare(t, &composereport.Options{
		Projects: projects,
		Run:      listingCLI(&recorded),
	}, 3)

	if snapshot.Version != wire.ComposeProjectsSnapshotVersion || snapshot.Generation != 3 {
		t.Errorf("version = %d generation = %d, want this build's schema and the caller's counter",
			snapshot.Version, snapshot.Generation)
	}

	if !snapshot.Complete || snapshot.IncompleteReason != "" {
		t.Errorf("complete = %v reason = %q, want a whole answer",
			snapshot.Complete, snapshot.IncompleteReason)
	}

	if len(snapshot.Projects) != 1 {
		t.Fatalf("projects = %+v, want the configured one", snapshot.Projects)
	}

	declared := snapshot.Projects[0]
	if declared.Project != "media" ||
		!slices.Equal(declared.Services, []string{"web", "api"}) ||
		!slices.Equal(declared.NetworkKeys, []string{"default", "backend"}) ||
		!slices.Equal(declared.VolumeKeys, []string{"data"}) {
		t.Errorf("declared = %+v, want what the CLI listed", declared)
	}

	// Only the name-list forms are ever run. Full `config` renders the project, which resolves
	// every environment value and every file-backed secret it names — none of it Runhold's to read.
	for _, argv := range recorded {
		joined := strings.Join(argv, " ")
		if !strings.Contains(joined, "config --services") &&
			!strings.Contains(joined, "config --networks") &&
			!strings.Contains(joined, "config --volumes") {
			t.Errorf("ran %q, which is not one of the three name-list subcommands", joined)
		}
	}
}

func TestDeclarationsArgvCarriesTheProjectsOwnIdentity(t *testing.T) {
	t.Parallel()

	dir, _ := workingProject(t)

	var recorded [][]string

	declare(t, &composereport.Options{
		Projects: map[string]config.ComposeProjectConfig{
			"media": {
				ProjectName: "media",
				WorkingDir:  dir,
				ConfigFiles: []string{"compose.yaml"},
				EnvFiles:    []string{"web.env"},
				Profiles:    []string{"heavy"},
			},
		},
		Run: listingCLI(&recorded),
	}, 1)

	if len(recorded) == 0 {
		t.Fatal("nothing was invoked")
	}

	argv := strings.Join(recorded[0], " ")

	// The profiles especially: a service behind a profile is *absent* from the project without it,
	// so the enumeration enables every profile the project defines — not the configured ones. An
	// operator who started a profile the agent entry does not list would otherwise leave a running
	// service undeclared, and both readers of this set treat absence as a fact: its network and
	// volume would read as unused, and its containers as orphans safe to delete.
	// The files are absolute, and that is not cosmetic: Compose resolves --file and --env-file
	// against the *process* working directory, which for a containerized agent is `/` and never the
	// project's. A relative "--file compose.yaml" would read `/compose.yaml` and every project would
	// report as unenumerable.
	for _, want := range []string{
		"--project-name media", "--project-directory " + dir,
		"--file " + filepath.Join(dir, "compose.yaml"),
		"--env-file " + filepath.Join(dir, "web.env"),
		`--profile *`,
	} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv %q is missing %q", argv, want)
		}
	}

	// And specifically not the configured subset, which would be the smaller-than-reality answer.
	if strings.Contains(argv, "--profile heavy") {
		t.Errorf("argv %q enumerates the configured profiles rather than every profile", argv)
	}
}

func TestDeclarationsFromAnAgentWithNoProjectsIsCompleteAndEmpty(t *testing.T) {
	t.Parallel()

	// The default agent image ships no Compose plugin, and most agents configure no projects.
	// Reporting that as incomplete coverage would turn every network and volume on every such node
	// unknown over a question nobody asked — so "I declare nothing" is a complete answer, and it is
	// also what retracts a project after an operator removes it from the configuration.
	snapshot := declare(t, &composereport.Options{
		Run: func(context.Context, string, ...string) ([]byte, error) {
			t.Error("the CLI was invoked for an agent with no projects")

			return nil, nil
		},
	}, 1)

	if !snapshot.Complete || len(snapshot.Projects) != 0 {
		t.Errorf("snapshot = %+v, want a complete empty set", snapshot)
	}
}

func TestDeclarationsNeverPassesOffAFailureAsAnEmptyProject(t *testing.T) {
	t.Parallel()

	_, projects := workingProject(t)

	cases := map[string]composereport.Options{
		"a subcommand that failed": {
			Projects: projects,
			Run: func(context.Context, string, ...string) ([]byte, error) {
				return nil, errNoPlugin
			},
		},
		"more names than one project may declare": {
			Projects: projects,
			Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if args[len(args)-1] != "--volumes" {
					return []byte("web\n"), nil
				}

				var builder strings.Builder
				for idx := range composedecl.MaxVolumeKeys + 5 {
					builder.WriteString("volume-" + strconv.Itoa(idx) + "\n")
				}

				return []byte(builder.String()), nil
			},
		},
	}

	for name, options := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			snapshot := declare(t, &options, 1)

			// The project is omitted and the set is marked incomplete, rather than reported as
			// declaring nothing: an empty list is a real answer, and standing it in for "we could
			// not ask" is what turns a lost invocation into a volume reported as unused.
			if len(snapshot.Projects) != 0 {
				t.Errorf("projects = %+v, want the unenumerable project omitted", snapshot.Projects)
			}

			if snapshot.Complete {
				t.Error("a set that lost a project was reported complete")
			}

			// Named, so an operator knows which project to look at.
			if !strings.Contains(snapshot.IncompleteReason, "media") {
				t.Errorf("reason %q does not name the project", snapshot.IncompleteReason)
			}
		})
	}
}

func TestDeclarationsRefusesToSendMoreThanTheWireAllows(t *testing.T) {
	t.Parallel()

	dir, _ := workingProject(t)

	projects := map[string]config.ComposeProjectConfig{}

	for idx := range composedecl.MaxProjects {
		key := "project-" + strconv.Itoa(idx)
		projects[key] = config.ComposeProjectConfig{
			ProjectName: key,
			WorkingDir:  dir,
			ConfigFiles: []string{"compose.yaml"},
		}
	}

	// Every project declaring the maximum number of maximum-length names: within every per-item
	// cap, and far past what one envelope may carry.
	long := strings.Repeat("v", composedecl.MaxNameBytes-4)

	snapshot := declare(t, &composereport.Options{
		Projects: projects,
		Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[len(args)-1] == "--services" {
				return []byte("web\n"), nil
			}

			var builder strings.Builder
			for idx := range composedecl.MaxVolumeKeys {
				builder.WriteString(long + strconv.Itoa(idx) + "\n")
			}

			return []byte(builder.String()), nil
		},
	}, 1)

	// Both ends read-limit at wire.MaxMessageBytes, so an oversized envelope does not arrive
	// truncated — it drops the connection, and one that is always oversized reconnects forever.
	// Emptied and marked incomplete instead, which changes nothing about what is already stored.
	if len(snapshot.Projects) != 0 || snapshot.Complete {
		t.Errorf("snapshot carried %d projects with complete = %v, want an empty incomplete set",
			len(snapshot.Projects), snapshot.Complete)
	}

	fits, _ := composedecl.FitsWire(snapshot)
	if !fits {
		t.Error("the snapshot that was sent still does not fit the wire budget")
	}
}

func declare(
	t *testing.T,
	options *composereport.Options,
	generation int64,
) *wire.ComposeProjectsSnapshot {
	t.Helper()

	if options.PluginPath == "" {
		options.PluginPath = pluginFixture(t)
	}

	if options.Root == "" {
		options.Root = nativeRoot(t)
	}

	return composereport.New(options).Declarations(t.Context(), generation)
}

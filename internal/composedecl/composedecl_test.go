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

package composedecl_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestSanitizeRefusesASchemaItCannotRead(t *testing.T) {
	t.Parallel()

	cases := map[string]*wire.ComposeProjectsSnapshot{
		"nothing at all":       nil,
		"no version":           {},
		"a version from later": {Version: wire.ComposeProjectsSnapshotVersion + 1},
	}

	for name, snapshot := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Refused rather than reinterpreted: a newer agent's meaning is not something to guess
			// at, and guessing changes which resources read as in use.
			_, ok := composedecl.Sanitize(snapshot)
			if ok {
				t.Error("a snapshot this build cannot read was accepted")
			}
		})
	}
}

func TestSanitizeKeepsWhatItCanAndSortsIt(t *testing.T) {
	t.Parallel()

	snapshot, ok := composedecl.Sanitize(&wire.ComposeProjectsSnapshot{
		Version:     wire.ComposeProjectsSnapshotVersion,
		Generation:  7,
		CollectedAt: time.Unix(1700000000, 0).UTC(),
		Complete:    true,
		Projects: []wire.ComposeProjectDeclarations{
			{
				Project:     "media",
				Services:    []string{"web", "api", "web"},
				NetworkKeys: []string{"backend", "default"},
				VolumeKeys:  []string{"data"},
			},
			{Project: "blog", Services: []string{"site"}},
		},
	})
	if !ok {
		t.Fatal("a well-formed snapshot was refused")
	}

	if !snapshot.Complete || snapshot.IncompleteReason != "" {
		t.Errorf("complete = %v reason = %q, want a whole answer",
			snapshot.Complete, snapshot.IncompleteReason)
	}

	if snapshot.Generation != 7 {
		t.Errorf("generation = %d, want the one the agent sent", snapshot.Generation)
	}

	// Sorted and deduplicated, so two snapshots describing the same thing compare equal and a
	// repeated name cannot make a project look larger than it is.
	if len(snapshot.Projects) != 2 || snapshot.Projects[0].Project != "blog" {
		t.Fatalf("projects = %+v, want them sorted", snapshot.Projects)
	}

	if !slices.Equal(snapshot.Projects[1].Services, []string{"api", "web"}) {
		t.Errorf("services = %v, want them sorted and deduplicated", snapshot.Projects[1].Services)
	}
}

func TestSanitizeDegradesToUnknownRatherThanTruncatingQuietly(t *testing.T) {
	t.Parallel()

	t.Run("more projects than fit", func(t *testing.T) {
		t.Parallel()

		projects := make([]wire.ComposeProjectDeclarations, 0, composedecl.MaxProjects+5)
		for idx := range composedecl.MaxProjects + 5 {
			projects = append(projects, wire.ComposeProjectDeclarations{
				Project: "project-" + strconv.Itoa(idx),
			})
		}

		snapshot := sanitize(t, &wire.ComposeProjectsSnapshot{
			Version:  wire.ComposeProjectsSnapshotVersion,
			Complete: true,
			Projects: projects,
		})

		if len(snapshot.Projects) != composedecl.MaxProjects {
			t.Errorf("kept %d projects, want the cap of %d",
				len(snapshot.Projects), composedecl.MaxProjects)
		}

		// The point of the cap is not the truncation but the flag: a shortened set that still read
		// as complete would report the resources of the projects it dropped as unused.
		if snapshot.Complete || snapshot.IncompleteReason == "" {
			t.Errorf("complete = %v reason = %q, want an incomplete set with a reason",
				snapshot.Complete, snapshot.IncompleteReason)
		}
	})

	t.Run("more names than fit", func(t *testing.T) {
		t.Parallel()

		volumes := make([]string, 0, composedecl.MaxVolumeKeys+3)
		for idx := range composedecl.MaxVolumeKeys + 3 {
			volumes = append(volumes, "volume-"+strconv.Itoa(idx))
		}

		snapshot := sanitize(t, &wire.ComposeProjectsSnapshot{
			Version:  wire.ComposeProjectsSnapshotVersion,
			Complete: true,
			Projects: []wire.ComposeProjectDeclarations{{Project: "media", VolumeKeys: volumes}},
		})

		if len(snapshot.Projects[0].VolumeKeys) != composedecl.MaxVolumeKeys {
			t.Errorf("kept %d volume keys, want the cap of %d",
				len(snapshot.Projects[0].VolumeKeys), composedecl.MaxVolumeKeys)
		}

		if snapshot.Complete {
			t.Error("a project whose declarations were cut short was reported complete")
		}
	})

	t.Run("a name nothing could match", func(t *testing.T) {
		t.Parallel()

		snapshot := sanitize(t, &wire.ComposeProjectsSnapshot{
			Version:  wire.ComposeProjectsSnapshotVersion,
			Complete: true,
			Projects: []wire.ComposeProjectDeclarations{
				{Project: "media", NetworkKeys: []string{"backend", "  "}},
				{Project: "  "},
				{Project: strings.Repeat("p", composedecl.MaxNameBytes+1)},
			},
		})

		if len(snapshot.Projects) != 1 || snapshot.Projects[0].Project != "media" {
			t.Fatalf("projects = %+v, want only the usable one", snapshot.Projects)
		}

		if !slices.Equal(snapshot.Projects[0].NetworkKeys, []string{"backend"}) {
			t.Errorf("network keys = %v, want only the usable one",
				snapshot.Projects[0].NetworkKeys)
		}

		// Dropping a name silently would understate what a project declares, which is the direction
		// that ends with a resource being called safe to remove.
		if snapshot.Complete {
			t.Error("a snapshot that lost a name was reported complete")
		}
	})

	t.Run("the same project twice", func(t *testing.T) {
		t.Parallel()

		snapshot := sanitize(t, &wire.ComposeProjectsSnapshot{
			Version:  wire.ComposeProjectsSnapshotVersion,
			Complete: true,
			Projects: []wire.ComposeProjectDeclarations{
				{Project: "media", VolumeKeys: []string{"data"}},
				{Project: "media", VolumeKeys: []string{"other"}},
			},
		})

		// Two answers to one question with nothing to choose between them: one is kept and the set
		// stops being authoritative, rather than one silently overwriting the other.
		if len(snapshot.Projects) != 1 || snapshot.Complete {
			t.Errorf("projects = %+v complete = %v, want one project and an incomplete set",
				snapshot.Projects, snapshot.Complete)
		}
	})
}

func TestSanitizeNeverUpgradesAnIncompleteSnapshot(t *testing.T) {
	t.Parallel()

	snapshot := sanitize(t, &wire.ComposeProjectsSnapshot{
		Version:          wire.ComposeProjectsSnapshotVersion,
		Complete:         false,
		IncompleteReason: "one project could not be enumerated",
		Projects:         []wire.ComposeProjectDeclarations{{Project: "media"}},
	})

	// The agent is the one that knows its acquisition failed; nothing on this side may decide
	// otherwise because the part that did arrive looks fine.
	if snapshot.Complete {
		t.Error("an agent's incomplete snapshot was stored as complete")
	}

	if snapshot.IncompleteReason == "" {
		t.Error("the agent's reason was dropped")
	}
}

func TestFitsWireGuardsTheConnectionItself(t *testing.T) {
	t.Parallel()

	small := &wire.ComposeProjectsSnapshot{
		Version:  wire.ComposeProjectsSnapshotVersion,
		Projects: []wire.ComposeProjectDeclarations{{Project: "media"}},
	}

	fits, size := composedecl.FitsWire(small)
	if !fits || size == 0 {
		t.Errorf("FitsWire = (%v, %d), want an ordinary snapshot to fit", fits, size)
	}

	// Both ends of the websocket read-limit at wire.MaxMessageBytes, so an oversized envelope does
	// not arrive truncated — it drops the connection, and one that is always oversized reconnects
	// forever. That is why the producer checks before sending rather than after.
	huge := &wire.ComposeProjectsSnapshot{Version: wire.ComposeProjectsSnapshotVersion}

	for idx := range composedecl.MaxProjects {
		project := wire.ComposeProjectDeclarations{Project: "project-" + strconv.Itoa(idx)}

		for keyIdx := range composedecl.MaxVolumeKeys {
			project.VolumeKeys = append(project.VolumeKeys,
				strings.Repeat("v", composedecl.MaxNameBytes)+strconv.Itoa(keyIdx))
		}

		huge.Projects = append(huge.Projects, project)
	}

	fits, size = composedecl.FitsWire(huge)
	if fits {
		t.Errorf("a %d-byte snapshot was reported as fitting the %d-byte budget",
			size, composedecl.MaxEncodedBytes)
	}
}

func sanitize(t *testing.T, snapshot *wire.ComposeProjectsSnapshot) *composedecl.Snapshot {
	t.Helper()

	result, ok := composedecl.Sanitize(snapshot)
	if !ok {
		t.Fatal("the snapshot was refused")
	}

	return result
}

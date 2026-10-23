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

package consumers_test

import (
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// The gap these close: a Compose project whose containers are all stopped has no live attachment
// and declares nothing Swarm knows about, so before this its network and volume read as unused —
// and removing either would break the project the moment it came back up.

func TestProject_ComposeDeclarationKeepsAStoppedProjectsResourcesInUse(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// The real objects Compose created, identified the only way that proves identity: its labels.
	w.addLabeledNetwork("net-backend", "media_backend", agentA, "local", map[string]string{
		composelabels.Project: "media",
		composelabels.Network: "backend",
	})
	w.addLabeledVolume("media_data", agentA, map[string]string{
		composelabels.Project: "media",
		composelabels.Volume:  "data",
	})

	// No containers at all: the project is stopped, which is exactly the case that used to read
	// as unused.
	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
		VolumeKeys:  []string{"data"},
	})

	projection := w.project()

	network := projection.Networks["net-backend"]
	if network.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("network = %+v, want in-use from the project's declaration", network)
	}

	if len(network.UsedBy) != 1 || network.UsedBy[0].Type != consumers.ConsumerComposeProject {
		t.Errorf("network consumers = %+v, want the project itself named", network.UsedBy)
	}

	if network.UsedBy[0].Name != "media" {
		t.Errorf("consumer name = %q, want the project name", network.UsedBy[0].Name)
	}

	volume := projection.Volumes[consumers.VolumeKey{VolumeName: "media_data", AgentID: agentA}]
	if volume.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("volume = %+v, want in-use from the project's declaration", volume)
	}
}

// QA-67: a running project's containers already list what the project declares, so the project is
// not counted a second time beside them. Its row stands only for a resource none of its containers
// lists — and another project's container does not hide it.
func TestProject_ARunningProjectIsNotCountedBesideItsContainers(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	w.addLabeledNetwork("net-backend", "media_backend", agentA, "local", map[string]string{
		composelabels.Project: "media",
		composelabels.Network: "backend",
	})
	w.addLabeledNetwork("net-cache", "media_cache", agentA, "local", map[string]string{
		composelabels.Project: "media",
		composelabels.Network: "cache",
	})
	w.addLabeledVolume("media_data", agentA, map[string]string{
		composelabels.Project: "media",
		composelabels.Volume:  "data",
	})

	w.addComposeContainer(
		"ctr-web",
		"media",
		[]wire.ObjectRef{
			{ID: "net-backend"},
		},
		[]wire.MountRef{{Type: "volume", Name: "media_data"}},
	)
	// Another project's container on the cache network says nothing about media's own use of it.
	w.addComposeContainer("ctr-other", "other", []wire.ObjectRef{{ID: "net-cache"}}, nil)

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend", "cache"},
		VolumeKeys:  []string{"data"},
	})

	projection := w.project()

	types := func(used []consumers.Consumer) []consumers.ConsumerType {
		out := make([]consumers.ConsumerType, 0, len(used))
		for _, consumer := range used {
			out = append(out, consumer.Type)
		}

		return out
	}

	if got := types(
		projection.Networks["net-backend"].UsedBy,
	); len(got) != 1 ||
		got[0] != consumers.ConsumerContainer {
		t.Errorf("backend consumers = %v, want the container alone", got)
	}

	volume := projection.Volumes[consumers.VolumeKey{VolumeName: "media_data", AgentID: agentA}]
	if got := types(volume.UsedBy); len(got) != 1 || got[0] != consumers.ConsumerContainer {
		t.Errorf("volume consumers = %v, want the container alone", got)
	}

	if got := types(projection.Networks["net-cache"].UsedBy); len(got) != 2 {
		t.Errorf("cache consumers = %v, want the other project's container and media itself", got)
	}
}

func TestProject_ComposeDeclarationsMatchLabelsAndNeverNames(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// Named exactly as Compose would have named it, and carrying none of Compose's labels: an
	// unrelated network someone created by hand, or the `external:` one a project adopts. Guessing
	// "<project>_<key>" would mark it in use and pin it as unremovable forever, on the strength of
	// a naming convention.
	w.addScopedNetwork("net-lookalike", "media_backend", agentA, "local")
	w.addLabeledVolume("media_data", agentA, nil)

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
		VolumeKeys:  []string{"data"},
	})

	projection := w.project()

	network := projection.Networks["net-lookalike"]

	// Not in use: nothing proves this object is the one the project declared.
	for _, consumer := range network.UsedBy {
		if consumer.Type == consumers.ConsumerComposeProject {
			t.Errorf("the project was attributed by name: %+v", network.UsedBy)
		}
	}

	// And not safe either. A declared key that matches no labeled object is the `external:` case,
	// where Compose never labels what it did not create — so what the project uses cannot be
	// established, and answering "nothing uses this" would be answering a failure as a fact.
	if network.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("network = %+v, want unknown", network)
	}

	if !strings.Contains(network.UnknownReason, "media") {
		t.Errorf("reason %q does not name the project whose declaration went unresolved",
			network.UnknownReason)
	}

	key := consumers.VolumeKey{VolumeName: "media_data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetyUnknown {
		t.Errorf("volume = %q, want unknown", got)
	}
}

func TestProject_ComposeDeclarationsMatchASwarmScopedNetworkClusterWide(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "online", sessB)
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume, wire.KindService,
		wire.KindConfig, wire.KindSecret, wire.KindNode, wire.KindTask)
	w.cover(agentB, sessB, wire.KindNetwork, wire.KindContainer, wire.KindVolume)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-a",
		Hostname:      "node-a.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	w.bind(agentA, "node-a")

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.Authority = agentA

	// An `overlay` network a Compose project created on a Swarm host: swarm-scoped, so its agent
	// column names only the last agent to report it — here the worker, which has nothing to do with
	// the project. Scoping the match by agent would silently fail exactly then.
	w.addLabeledNetwork("net-overlay", "media_backend", agentB, "swarm", map[string]string{
		composelabels.Project: "media",
		composelabels.Network: "backend",
	})

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
	})
	w.declareCompose(agentB, sessB, 1, true)

	network := w.project().Networks["net-overlay"]
	if network.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("network = %+v, want in-use from the project on the other agent", network)
	}

	if len(network.UsedBy) != 1 || network.UsedBy[0].Name != "media" {
		t.Errorf("consumers = %+v, want the declaring project", network.UsedBy)
	}
}

func TestProject_AnUnresolvedDeclarationOnlyCloudsWhatItCouldBe(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// The unresolvable declaration: an `external:` network Compose lists but never labels, because
	// it did not create it. It is the ordinary case, not an exotic one — which is why the penalty
	// it carries has to be narrow, or a whole node reads unknown forever with nothing an operator
	// can do about it.
	w.declareCompose(agentA, sessA, 1, true,
		db.ComposeProjectDeclaration{
			AgentID:     agentA,
			Project:     "media",
			NetworkKeys: []string{"shared-proxy"},
		},
		db.ComposeProjectDeclaration{
			AgentID:     agentA,
			Project:     "blog",
			NetworkKeys: []string{"backend"},
		},
	)

	// Could be the one: unlabeled and used by nothing.
	w.addScopedNetwork("net-candidate", "proxy", agentA, "local")

	// Could be the one, despite its labels: they name a project that declares nothing here, which
	// is exactly the shape an `external:` key adopting another project's network has. Matching is
	// keyed on the declaring project's name, so a label naming some other project proves nothing.
	w.addLabeledNetwork("net-adopted", "infra_proxy", agentA, "local", map[string]string{
		composelabels.Project: "infra",
		composelabels.Network: "proxy",
	})

	// Accounted for by being used: `blog` declares this key, so its own declaration matched it.
	w.addLabeledNetwork("net-other-project", "blog_backend", agentA, "local", map[string]string{
		composelabels.Project: "blog",
		composelabels.Network: "backend",
	})

	// A leftover of a declaring project: `blog` no longer declares `oldnet`, so nothing matches it,
	// and its labels prove nothing about whether another project's `external:` key adopted it. This
	// is the case that must not be excluded on the strength of carrying Compose labels.
	w.addLabeledNetwork("net-leftover", "blog_oldnet", agentA, "local", map[string]string{
		composelabels.Project: "blog",
		composelabels.Network: "oldnet",
	})

	// Cannot be unused whatever the declaration says: something is attached to it.
	w.addScopedNetwork("net-in-use", "attached", agentA, "local")
	w.addContainer("ctr-1", "app", agentA,
		[]wire.ObjectRef{{ID: "net-in-use"}}, nil)

	// A volume is a different question entirely: an unresolved *network* key says nothing about it.
	w.addLabeledVolume("data", agentA, nil)

	projection := w.project()

	if got := projection.Networks["net-candidate"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("candidate network = %+v, want unknown", got)
	}

	if got := projection.Networks["net-adopted"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("adopted network = %+v, want unknown: nothing here declares the project it names",
			got)
	}

	// In use by the project that declares it, and therefore accounted for — not clouded by another
	// project's unresolved key.
	if got := projection.Networks["net-other-project"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("the declaring project's own network = %q, want in-use", got.SafeToRemove)
	}

	if got := projection.Networks["net-leftover"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("a declaring project's unmatched leftover = %+v, want unknown: its labels do not "+
			"say whether an external: key adopted it", got)
	}

	if got := projection.Networks["net-in-use"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("attached network = %q, want in-use", got.SafeToRemove)
	}

	key := consumers.VolumeKey{VolumeName: "data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("volume = %q, want safe: an unresolved network key is not about volumes", got)
	}
}

func TestProject_ComposeDeclarationsAreScopedToTheDeclaringAgent(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "online", sessB)
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.cover(agentB, sessB, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// Another node's project of the same name is a different project: its network is unreachable
	// from this one, and attributing it would report a resource as held by something that cannot
	// use it.
	w.addLabeledNetwork("net-b", "media_backend", agentB, "local", map[string]string{
		composelabels.Project: "media",
		composelabels.Network: "backend",
	})

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
	})
	w.declareCompose(agentB, sessB, 1, true)

	if got := w.project().Networks["net-b"].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("network = %q, want safe: agent A's project cannot hold agent B's network", got)
	}
}

func TestProject_UnusableComposeDeclarationsYieldUnknownRatherThanSafe(t *testing.T) {
	t.Parallel()

	cases := map[string]func(w *world){
		"the agent could not enumerate everything": func(w *world) {
			w.declareCompose(agentA, sessA, 1, false)
		},
		"the set is older than the freshness window": func(w *world) {
			w.declareComposeAt(agentA, sessA, 1, true, w.now.Add(-2*testStaleAfter))
		},
		"the set belongs to a session that has been replaced": func(w *world) {
			w.declareCompose(agentA, "sess-old", 1, true)
		},
		"the agent publishes declarations but has sent none": func(*world) {},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.addAgent(agentA, "online", sessA)
			w.publishesDeclarations(agentA)
			w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
			w.bindNonSwarm(agentA)

			w.addScopedNetwork("net-local", "backend", agentA, "local")
			w.addLabeledVolume("data", agentA, nil)

			setup(w)

			projection := w.project()

			// Nothing here can tell "this project declares nothing" from "we could not ask", and
			// answering safe would be answering the second as if it were the first.
			network := projection.Networks["net-local"]
			if network.SafeToRemove != consumers.SafetyUnknown {
				t.Errorf("network = %+v, want unknown", network)
			}

			if !strings.Contains(network.UnknownReason, "Compose") {
				t.Errorf("reason %q does not say what is missing", network.UnknownReason)
			}

			volume := projection.Volumes[consumers.VolumeKey{VolumeName: "data", AgentID: agentA}]
			if volume.SafeToRemove != consumers.SafetyUnknown {
				t.Errorf("volume = %+v, want unknown", volume)
			}
		})
	}
}

func TestProject_ADepartedNodesAgentDoesNotPinSwarmNetworksToUnknown(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume, wire.KindService,
		wire.KindConfig, wire.KindSecret, wire.KindNode, wire.KindTask)

	for _, nodeID := range []string{"node-a", "node-gone"} {
		err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "manager",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   w.now.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	w.bind(agentA, "node-a")
	w.bind(agentB, "node-gone")

	// The leader's authoritative membership list no longer includes node-gone. Its agent row stays,
	// and stays offline — requiring a current declaration set from it would pin every swarm-scoped
	// network to unknown forever after any node removal, with nothing an operator could do short of
	// deleting the agent row.
	err := w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.Authority = agentA
	w.addNetwork("net-overlay", "idle", agentA)
	w.declareCompose(agentA, sessA, 1, true)

	if got := w.project().Networks["net-overlay"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf(
			"network = %+v, want safe: the departed node's agent is not required evidence",
			got,
		)
	}
}

func TestProject_AnAgentThatNeverPublishesDeclarationsIsUnaffected(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	// Protocol version left at 0: an agent that predates declaration publishing never had anything
	// to say, so requiring a statement from it would turn every resource on every older agent
	// unknown with no new evidence behind it.
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	w.addScopedNetwork("net-local", "backend", agentA, "local")
	w.addLabeledVolume("data", agentA, nil)

	projection := w.project()

	if got := projection.Networks["net-local"].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("network = %q, want the pre-v0.6 answer unchanged", got)
	}

	key := consumers.VolumeKey{VolumeName: "data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("volume = %q, want the pre-v0.6 answer unchanged", got)
	}
}

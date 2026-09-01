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

package containers_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
)

// The badge these tests guard says "this container is a leftover, safe to delete". Every case here
// is really one question: what does Runhold have to have proved before it says that?

const orphanFlag = "orphaned-compose-container"

// TestOrphanFlag_ServiceRemovedFromConfiguredProject is the one case that earns the badge: the
// project is configured on the node the container runs on, that node's declarations are current,
// and the project no longer declares this container's service.
func TestOrphanFlag_ServiceRemovedFromConfiguredProject(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-old", "media_cache", "media", "cache", "running")
	world.declare("agent-1", &declaration{
		complete: true,
		projects: map[string][]string{"media": {"web", "db"}},
	})

	if !slices.Contains(world.flags("ctr-old"), orphanFlag) {
		t.Errorf(
			"a service the configured project no longer declares must be reported orphaned: %v",
			world.flags("ctr-old"),
		)
	}
}

// TestOrphanFlag_StoppedProjectStillDeclaredIsNotOrphaned is the v0.5 defect, now answered from
// evidence rather than suppressed. `docker compose stop` leaves every container exited; the project
// still declares them, and nothing about their state says otherwise.
func TestOrphanFlag_StoppedProjectStillDeclaredIsNotOrphaned(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-stopped", "media_web", "media", "web", "exited")
	world.declare("agent-1", &declaration{
		complete: true,
		projects: map[string][]string{"media": {"web", "db"}},
	})

	if slices.Contains(world.flags("ctr-stopped"), orphanFlag) {
		t.Errorf(
			"a deliberately stopped but still-declared service must not be orphaned: %v",
			world.flags("ctr-stopped"),
		)
	}
}

// TestOrphanFlag_UnconfiguredProjectIsNeverFlagged: an explicit compose_projects entry is the
// authoritative gate (docs/features/environments.md §3.2). A project Runhold was never told about
// is one it knows nothing about, not one that is gone — and the agent here has a perfectly current
// envelope for a different project, so absence is not a coverage failure either.
func TestOrphanFlag_UnconfiguredProjectIsNeverFlagged(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-unconfigured", "shop_web", "shop", "web", "exited")
	world.declare("agent-1", &declaration{
		complete: true,
		projects: map[string][]string{"media": {"web"}},
	})

	if slices.Contains(world.flags("ctr-unconfigured"), orphanFlag) {
		t.Errorf(
			"an unconfigured project must not produce an orphan flag: %v",
			world.flags("ctr-unconfigured"),
		)
	}
}

// TestOrphanFlag_AuthorityIsPerNode: two nodes each running a project called "media" are running
// two unrelated projects. agent-2's declarations must not classify agent-1's containers, however
// confidently they say the service is gone.
func TestOrphanFlag_AuthorityIsPerNode(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-a", "media_cache", "media", "cache", "running")
	world.addComposeContainer("agent-2", "ctr-b", "media_cache", "media", "cache", "running")
	world.declare("agent-2", &declaration{
		complete: true,
		projects: map[string][]string{"media": {"web"}},
	})

	if slices.Contains(world.flags("ctr-a"), orphanFlag) {
		t.Errorf("another node's declarations must not classify this one: %v", world.flags("ctr-a"))
	}

	if !slices.Contains(world.flags("ctr-b"), orphanFlag) {
		t.Errorf("the declaring node's own container is orphaned: %v", world.flags("ctr-b"))
	}
}

// TestOrphanFlag_ProjectLabelWithoutServiceLabel: the project label alone can be set by anything,
// `docker run --label` included, so it does not mean Compose owns the container. There is no
// service to look up, and inventing one would delete somebody's hand-started container.
func TestOrphanFlag_ProjectLabelWithoutServiceLabel(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-labeled", "hand-run", "media", "", "running")
	world.declare("agent-1", &declaration{
		complete: true,
		projects: map[string][]string{"media": {"web"}},
	})

	if slices.Contains(world.flags("ctr-labeled"), orphanFlag) {
		t.Errorf(
			"a project-label-only container is standalone, not an orphan: %v",
			world.flags("ctr-labeled"),
		)
	}
}

// TestOrphanFlag_ProfiledServiceIsDeclaredAndNotOrphaned pins the coupling this classification has
// to how the agent enumerates a project.
//
// A service behind a Compose profile is *absent* from `config --services` unless that profile is
// enabled, so the publisher enumerates with every profile on rather than with the agent's
// configured subset (internal/agent/composereport.allProfiles, measured against the pinned plugin
// in test/integration). If it ever narrowed back to the configured profiles, a service an operator
// started under a profile the agent entry does not list would arrive here undeclared — and this
// badge would tell someone to delete a live deployment's containers. The controller cannot detect
// that on its own: an under-reported set is indistinguishable from a genuine removal, which is
// exactly why the publisher, not this code, has to be the one that never under-reports.
func TestOrphanFlag_ProfiledServiceIsDeclaredAndNotOrphaned(t *testing.T) {
	t.Parallel()

	world := newOrphanWorld(t)
	world.addComposeContainer("agent-1", "ctr-gpu", "media_gpu", "media", "gpu-worker", "running")
	world.declare("agent-1", &declaration{
		complete: true,
		// What an all-profiles enumeration yields: the profiled service included.
		projects: map[string][]string{"media": {"gpu-worker", "web"}},
	})

	if slices.Contains(world.flags("ctr-gpu"), orphanFlag) {
		t.Errorf(
			"a running service behind a profile is declared, not an orphan: %v",
			world.flags("ctr-gpu"),
		)
	}
}

// TestOrphanFlag_UnusableEnvelopesProveNothing covers every way an agent's statement can fail to be
// current evidence. In each, the service is absent from what the agent last said — and in each, the
// honest answer is that Runhold could not ask, not that the container is a leftover.
func TestOrphanFlag_UnusableEnvelopesProveNothing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		apply func(world *orphanWorld)
	}{{
		name: "no declarations at all",
		apply: func(_ *orphanWorld) {
			// The agent published nothing: a v0.6 agent that has not reported yet, or an older one
			// that never will.
		},
	}, {
		name: "incomplete envelope",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: false,
				projects: map[string][]string{"media": {"web"}},
			})
		},
	}, {
		name: "envelope from a superseded session",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: true,
				projects: map[string][]string{"media": {"web"}},
			})
			world.sessions.current["agent-1"] = "session-reconnected"
		},
	}, {
		name: "agent has no live session",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: true,
				projects: map[string][]string{"media": {"web"}},
			})
			delete(world.sessions.current, "agent-1")
		},
	}, {
		name: "agent offline",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: true,
				projects: map[string][]string{"media": {"web"}},
			})
			world.setStatus("agent-1", "offline")
		},
	}, {
		name: "agent degraded",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: true,
				projects: map[string][]string{"media": {"web"}},
			})
			world.setStatus("agent-1", "degraded")
		},
	}, {
		name: "stale envelope",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete:    true,
				collectedAt: time.Now().UTC().Add(-time.Hour),
				projects:    map[string][]string{"media": {"web"}},
			})
		},
	}, {
		name: "project declaring no services at all",
		apply: func(world *orphanWorld) {
			world.declare("agent-1", &declaration{
				complete: true,
				projects: map[string][]string{"media": {}},
			})
		},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			world := newOrphanWorld(t)
			world.addComposeContainer(
				"agent-1", "ctr-cache", "media_cache", "media", "cache", "running")
			tc.apply(world)

			if slices.Contains(world.flags("ctr-cache"), orphanFlag) {
				t.Errorf(
					"%s: unusable evidence must not produce an orphan flag: %v",
					tc.name, world.flags("ctr-cache"),
				)
			}
		})
	}
}

// Freshness and reclaim windows for the projector under test. The stale window is the configured
// default (inventory.completeness_stale_after); the reclaim one is irrelevant here and only has to
// be positive.
const (
	testStaleAfter   = 15 * time.Minute
	testReclaimAfter = 30 * 24 * time.Hour
)

// fakeSessions stands in for the hub's live connection state — the facts the freshness rules cannot
// read from the database (see consumers.SessionSource).
type fakeSessions struct {
	current map[string]string
}

func (f *fakeSessions) CurrentSessionID(agentID string) (string, bool) {
	sessionID, ok := f.current[agentID]

	return sessionID, ok
}

// No test here needs a cluster authority: orphan classification is per node, and the leader-only
// evidence that method serves belongs to the resource projection.
func (*fakeSessions) ClusterAuthorityAgentID() (string, bool) {
	return "", false
}

// declaration is one Compose declaration envelope, as an agent would publish it.
type declaration struct {
	complete bool
	// collectedAt defaults to now; a test sets it to backdate the envelope past the stale window.
	collectedAt time.Time
	projects    map[string][]string
}

type orphanWorld struct {
	t        *testing.T
	ctx      context.Context //nolint:containedctx // one test's context, held for the helpers
	queries  *db.Queries
	sessions *fakeSessions
}

func newOrphanWorld(t *testing.T) *orphanWorld {
	t.Helper()

	return &orphanWorld{
		t:        t,
		ctx:      context.Background(),
		queries:  openTestDB(t),
		sessions: &fakeSessions{current: map[string]string{}},
	}
}

// addComposeContainer seeds a container and brings its agent online with a live session, which is
// the state every "the declarations are usable" case starts from.
func (w *orphanWorld) addComposeContainer(
	agentID, containerID, name, project, service, status string,
) {
	w.t.Helper()

	seedComposeContainer(w.t, w.queries, &composeSeed{
		agentID:   agentID,
		id:        containerID,
		name:      name,
		project:   project,
		service:   service,
		status:    status,
		createdAt: time.Now().UTC(),
	})

	w.setStatus(agentID, "online")
	w.sessions.current[agentID] = sessionFor(agentID)
}

func (w *orphanWorld) setStatus(agentID, status string) {
	w.t.Helper()

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentID,
		Status:  status,
	})
	if err != nil {
		w.t.Fatalf("set agent %q status: %v", agentID, err)
	}
}

// declare applies one envelope for an agent, under the session that agent is currently connected on.
func (w *orphanWorld) declare(agentID string, decl *declaration) {
	w.t.Helper()

	collectedAt := decl.collectedAt
	if collectedAt.IsZero() {
		collectedAt = time.Now().UTC()
	}

	projects := make([]db.ComposeProjectDeclaration, 0, len(decl.projects))
	for project, services := range decl.projects {
		projects = append(projects, db.ComposeProjectDeclaration{
			AgentID:     agentID,
			Project:     project,
			Services:    services,
			CollectedAt: collectedAt.Format(time.RFC3339),
		})
	}

	applied, err := w.queries.ApplyComposeDeclarations(w.ctx, &db.ComposeDeclarationSnapshot{
		AgentID:     agentID,
		SessionID:   sessionFor(agentID),
		Generation:  1,
		Complete:    decl.complete,
		CollectedAt: collectedAt.Format(time.RFC3339),
		Projects:    projects,
	}, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		w.t.Fatalf("apply declarations for %q: %v", agentID, err)
	}

	if !applied {
		w.t.Fatalf("declarations for %q were rejected as stale", agentID)
	}
}

// flags reads one container's condition badges back through the list endpoint, which is where they
// are computed.
func (w *orphanWorld) flags(containerID string) []string {
	w.t.Helper()

	return containerFlagsFor(
		w.t,
		w.queries,
		consumers.New(w.queries, w.sessions, testStaleAfter, testReclaimAfter),
		containerID,
	)
}

func sessionFor(agentID string) string {
	return "session-" + agentID
}
